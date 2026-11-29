package scanner

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"nsfw_sherlock/config"
	"nsfw_sherlock/engine"
)

const usage = `usage: nsfw-sherlock scan <path...> [flags]

Analyze images and directories and write a self-contained HTML report.

Flags:`

type cliOptions struct {
	paths         []string
	out           string
	jsonl         string
	workers       int
	recursive     bool
	failOn        string
	noThumbnails  bool
	maxThumbnails int
	sensitivity   float64
	policy        string
	compare       string
	labels        string
	profile       string
	provider      string
	deviceID      int
	progress      bool
}

// Main runs the scan command and returns the process exit code.
func Main(args []string, version string) int {
	options, err := parseOptions(args, os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "scan:", err)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	report, err := runScan(ctx, options, version, os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "scan:", err)
		return 2
	}
	return failOnCode(report.Summary, options.failOn)
}

func parseOptions(args []string, output io.Writer) (cliOptions, error) {
	options := cliOptions{
		out:           "nsfw-report.html",
		workers:       defaultWorkers,
		recursive:     true,
		failOn:        "off",
		maxThumbnails: defaultMaxThumbnails,
		deviceID:      -1,
	}
	flags := flag.NewFlagSet("scan", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.Usage = func() {
		_, _ = fmt.Fprintln(output, usage)
		flags.PrintDefaults()
	}
	flags.StringVar(&options.out, "out", options.out, "HTML report path")
	flags.StringVar(&options.jsonl, "jsonl", "", "JSONL results path (optional)")
	flags.IntVar(&options.workers, "workers", options.workers, "concurrent analyses (1..32)")
	flags.BoolVar(&options.recursive, "recursive", options.recursive, "walk directories")
	flags.StringVar(&options.failOn, "fail-on", options.failOn, "exit 1 on off, explicit, suggestive or error")
	flags.BoolVar(&options.noThumbnails, "no-thumbnails", false, "omit annotated thumbnails")
	flags.BoolVar(&options.progress, "progress", false, "print every file to stderr")
	flags.IntVar(
		&options.maxThumbnails,
		"max-thumbnails",
		options.maxThumbnails,
		"largest number of embedded thumbnails (0 uses the default)",
	)
	flags.Float64Var(&options.sensitivity, "sensitivity", 0, "threshold scale between 0.1 and 10")
	flags.StringVar(&options.policy, "policy", "", "decision policy (default from NSFW_POLICY)")
	flags.StringVar(&options.compare, "compare-policies", "", "comma-separated policies for a comparison report")
	flags.StringVar(&options.labels, "labels", "", "CSV of path,label for a comparison evaluation")
	flags.StringVar(&options.profile, "profile", "", "model profile (default from NSFW_PROFILE)")
	flags.StringVar(&options.provider, "provider", "", "execution provider (default from ORT_PROVIDER)")
	flags.IntVar(&options.deviceID, "device-id", options.deviceID, "GPU device index")
	if err := flags.Parse(reorderArgs(flags, args)); err != nil {
		return cliOptions{}, err
	}
	options.paths = flags.Args()
	if err := options.validate(); err != nil {
		return cliOptions{}, err
	}
	return options, nil
}

func splitPolicies(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if policy := strings.TrimSpace(part); policy != "" {
			out = append(out, policy)
		}
	}
	return out
}

func reorderArgs(flags *flag.FlagSet, args []string) []string {
	flagArgs := make([]string, 0, len(args))
	positionals := make([]string, 0, len(args))
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if arg == "--" {
			positionals = append(positionals, args[index+1:]...)
			break
		}
		if len(arg) > 1 && arg[0] == '-' {
			flagArgs = append(flagArgs, arg)
			name := strings.TrimLeft(arg, "-")
			if before, _, ok := strings.Cut(name, "="); ok {
				name = before
			}
			definition := flags.Lookup(name)
			if definition == nil {
				continue
			}
			if boolean, ok := definition.Value.(interface{ IsBoolFlag() bool }); ok && boolean.IsBoolFlag() {
				continue
			}
			if !strings.Contains(arg, "=") && index+1 < len(args) {
				index++
				flagArgs = append(flagArgs, args[index])
			}
			continue
		}
		positionals = append(positionals, arg)
	}
	return append(flagArgs, positionals...)
}

func (o cliOptions) validate() error {
	if len(o.paths) == 0 {
		return errors.New("at least one path is required")
	}
	if o.out == "" {
		return errors.New("--out must not be empty")
	}
	if o.jsonl == o.out && o.jsonl != "" {
		return errors.New("--out and --jsonl must differ")
	}
	if o.workers < 1 || o.workers > maxWorkers {
		return fmt.Errorf("--workers must be between 1 and %d", maxWorkers)
	}
	if o.sensitivity != 0 && (o.sensitivity < 0.1 || o.sensitivity > 10) {
		return errors.New("--sensitivity must be between 0.1 and 10")
	}
	compare := splitPolicies(o.compare)
	if o.policy != "" && len(compare) > 0 {
		return errors.New("--policy and --compare-policies cannot be combined")
	}
	if len(compare) == 1 {
		return errors.New("--compare-policies needs at least two policies")
	}
	if o.labels != "" && len(compare) == 0 {
		return errors.New("--labels requires --compare-policies")
	}
	switch o.failOn {
	case failOff, failExplicit, failSuggestive, failError:
	default:
		return errors.New("--fail-on must be off, explicit, suggestive or error")
	}
	if o.maxThumbnails < 0 {
		return errors.New("--max-thumbnails must not be negative")
	}
	if o.deviceID < -1 {
		return errors.New("--device-id must not be negative")
	}
	return nil
}

func runScan(ctx context.Context, options cliOptions, version string, stderr io.Writer) (Report, error) {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return Report{}, err
	}
	if options.profile != "" {
		cfg.Profile = options.profile
	}
	if options.provider != "" {
		cfg.ORTProvider = options.provider
	}
	if options.deviceID >= 0 {
		cfg.ORTDeviceID = options.deviceID
	}
	analyzer, err := newScannerAnalyzer(ctx, cfg, stderr)
	if err != nil {
		return Report{}, err
	}
	defer func() { _ = analyzer.Close() }()

	policy := options.policy
	if policy == "" {
		policy = cfg.Policy
	}
	compare := splitPolicies(options.compare)
	optionsReport, err := Scan(ctx, analyzer, Options{
		Roots:           options.paths,
		Recursive:       options.recursive,
		Workers:         options.workers,
		Sensitivity:     options.sensitivity,
		Policy:          policy,
		ComparePolicies: compare,
		LabelsFile:      options.labels,
		MaxBytes:        cfg.MaxImageBytes,
		MaxPixels:       cfg.MaxImagePixels,
		Thumbnails:      !options.noThumbnails,
		MaxThumbnails:   options.maxThumbnails,
		ThumbnailWidth:  thumbnailWidth,
		Profile:         cfg.Profile,
		Version:         version,
		Progress:        progressPrinter(options.progress, stderr),
	})
	if err != nil {
		return Report{}, err
	}
	if err := writeReport(options, optionsReport); err != nil {
		return Report{}, err
	}
	printScanSummary(stderr, optionsReport)
	_, _ = fmt.Fprintf(stderr, "report: %s\n", options.out)
	if options.jsonl != "" {
		_, _ = fmt.Fprintf(stderr, "jsonl: %s\n", options.jsonl)
	}
	if optionsReport.HasThumbnails() {
		_, _ = fmt.Fprintln(stderr, "the report embeds flagged images; store and share it accordingly")
	}
	return optionsReport, nil
}

func newScannerAnalyzer(
	ctx context.Context,
	cfg config.Config,
	stderr io.Writer,
) (*engine.Engine, error) {
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	if err := engine.InitRuntime(cfg.ORTLib); err != nil {
		return nil, fmt.Errorf(
			"onnxruntime unavailable: set ORT_LIB or run scripts/fetch-models.sh --ort-only: %w",
			err,
		)
	}
	manifest, err := engine.LoadManifest(cfg.Manifest)
	if err != nil {
		return nil, err
	}
	analyzer, err := engine.NewEngine(manifest, engine.Options{
		Profile:       cfg.Profile,
		Provider:      cfg.ORTProvider,
		DeviceID:      cfg.ORTDeviceID,
		ModelsDir:     cfg.ModelsDir,
		PoolSize:      cfg.SessionPoolSize,
		AllowDegraded: cfg.AllowDegraded,
		Limits:        engine.Limits{MaxBytes: cfg.MaxImageBytes, MaxPixels: cfg.MaxImagePixels},
		PoliciesFile:  cfg.PoliciesFile,
		DefaultPolicy: cfg.Policy,
		Log:           logger,
	})
	if err != nil {
		return nil, err
	}
	warmUpCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	warmUpErr := analyzer.WarmUp(warmUpCtx)
	cancel()
	if warmUpErr != nil {
		_ = analyzer.Close()
		return nil, warmUpErr
	}
	return analyzer, nil
}

func printScanSummary(stderr io.Writer, report Report) {
	if report.Comparison != nil {
		for _, entry := range report.Comparison.Policies {
			summary := entry.Summary
			_, _ = fmt.Fprintf(
				stderr,
				"policy %s: %d safe, %d suggestive, %d explicit, %d errors\n",
				entry.Name,
				summary.SFW,
				summary.Suggestive,
				summary.Explicit,
				summary.Errors,
			)
		}
		return
	}
	summary := report.Summary
	_, _ = fmt.Fprintf(
		stderr,
		"scanned %d files in %d ms: %d safe, %d suggestive, %d explicit, %d errors\n",
		summary.Total,
		report.DurationMs,
		summary.SFW,
		summary.Suggestive,
		summary.Explicit,
		summary.Errors,
	)
}

func writeReport(options cliOptions, report Report) error {
	var html bytes.Buffer
	if err := WriteHTML(&html, report); err != nil {
		return err
	}
	if err := writeFile(options.out, html.Bytes()); err != nil {
		return err
	}
	if options.jsonl == "" {
		return nil
	}
	var jsonl bytes.Buffer
	if err := WriteJSONL(&jsonl, report.Items); err != nil {
		return err
	}
	return writeFile(options.jsonl, jsonl.Bytes())
}

func writeFile(path string, data []byte) error {
	if directory := filepath.Dir(path); directory != "." {
		if err := os.MkdirAll(directory, 0o750); err != nil {
			return fmt.Errorf("scan: create %s: %w", directory, err)
		}
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("scan: write %s: %w", path, err)
	}
	return nil
}

func progressPrinter(enabled bool, stderr io.Writer) func(done, total int, item Item) {
	if !enabled {
		return nil
	}
	return func(done, total int, item Item) {
		state := item.Verdict
		if item.Error != "" {
			state = "error"
		}
		_, _ = fmt.Fprintf(stderr, "[%d/%d] %s: %s\n", done, total, item.Path, state)
	}
}

func failOnCode(summary Summary, failOn string) int {
	switch failOn {
	case failExplicit:
		if summary.Explicit > 0 {
			return 1
		}
	case failSuggestive:
		if summary.Explicit > 0 || summary.Suggestive > 0 {
			return 1
		}
	case failError:
		if summary.Errors > 0 {
			return 1
		}
	}
	return 0
}
