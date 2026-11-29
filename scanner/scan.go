// Package scanner implements the offline folder scan and its report.
package scanner

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"nsfw_sherlock/engine"
	"nsfw_sherlock/internal/annotate"
)

// Analyzer is the engine surface the scanner needs.
type Analyzer interface {
	AnalyzeWith(ctx context.Context, data []byte, opts engine.AnalyzeOptions) (engine.Analysis, error)
}

// Options controls one scan.
type Options struct {
	Roots           []string
	Recursive       bool
	Workers         int
	Sensitivity     float64
	Policy          string
	ComparePolicies []string
	LabelsFile      string
	MaxBytes        int64
	MaxPixels       int64
	Thumbnails      bool
	MaxThumbnails   int
	ThumbnailWidth  int
	Profile         string
	Version         string
	Progress        func(done, total int, item Item)
}

// Summary counts the verdicts in a report.
type Summary struct {
	Total      int `json:"total"`
	SFW        int `json:"sfw"`
	Suggestive int `json:"suggestive"`
	Explicit   int `json:"explicit"`
	Errors     int `json:"errors"`
}

// Item is the result for one file.
type Item struct {
	Path       string                  `json:"path"`
	Bytes      int64                   `json:"bytes"`
	Verdict    string                  `json:"verdict,omitempty"`
	Policy     string                  `json:"policy,omitempty"`
	Score      float32                 `json:"score"`
	NSFW       float32                 `json:"nsfw"`
	Labels     engine.Labels           `json:"labels"`
	Detections []engine.Detection      `json:"detections,omitempty"`
	Reasons    []engine.Reason         `json:"reasons,omitempty"`
	Policies   map[string]PolicyResult `json:"policies,omitempty"`
	Frames     int                     `json:"frames,omitempty"`
	Frame      int                     `json:"frame,omitempty"`
	Error      string                  `json:"error,omitempty"`
	ElapsedMs  int64                   `json:"elapsedMs"`
	Thumbnail  []byte                  `json:"-"`
}

// Report is one completed scan.
type Report struct {
	GeneratedAt time.Time   `json:"generatedAt"`
	Profile     string      `json:"profile"`
	Policy      string      `json:"policy"`
	Version     string      `json:"version"`
	Roots       []string    `json:"roots"`
	PolicyNames []string    `json:"policyNames,omitempty"`
	Comparison  *Comparison `json:"comparison,omitempty"`
	Items       []Item      `json:"items"`
	Summary     Summary     `json:"summary"`
	DurationMs  int64       `json:"durationMs"`
}

// HasThumbnails reports whether any item carries an embedded preview.
func (r Report) HasThumbnails() bool {
	for _, item := range r.Items {
		if len(item.Thumbnail) > 0 {
			return true
		}
	}
	return false
}

const (
	defaultProfileName   = "balanced"
	defaultWorkers       = 2
	maxWorkers           = 32
	defaultMaxThumbnails = 200
	thumbnailWidth       = 480
)

var imageExtensions = map[string]struct{}{
	".jpg": {}, ".jpeg": {}, ".png": {}, ".gif": {},
	".webp": {}, ".bmp": {}, ".tif": {}, ".tiff": {},
}

// CollectPaths returns the image files under roots in sorted order. Explicit
// files are kept even with an unknown extension; directory walks use the
// image extension list. Non-recursive walks skip subdirectories.
func CollectPaths(roots []string, recursive bool) ([]string, error) {
	if len(roots) == 0 {
		return nil, fmt.Errorf("scan: no paths")
	}
	seen := make(map[string]struct{})
	var paths []string
	add := func(path string) {
		absolute, err := filepath.Abs(path)
		if err != nil {
			absolute = filepath.Clean(path)
		}
		if _, ok := seen[absolute]; ok {
			return
		}
		seen[absolute] = struct{}{}
		paths = append(paths, filepath.Clean(path))
	}
	for _, root := range roots {
		info, err := os.Stat(root)
		if err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		if !info.IsDir() {
			add(root)
			continue
		}
		walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if path != root && !recursive {
					return fs.SkipDir
				}
				return nil
			}
			if _, ok := imageExtensions[filepath.Ext(path)]; ok {
				add(path)
			}
			return nil
		})
		if walkErr != nil {
			return nil, fmt.Errorf("scan: %w", walkErr)
		}
	}
	sort.Strings(paths)
	return paths, nil
}

// Scan analyzes every file and builds a report. A file that cannot be read or
// analyzed becomes an item with an error and does not stop the scan.
func Scan(ctx context.Context, analyzer Analyzer, opts Options) (Report, error) {
	if analyzer == nil {
		return Report{}, fmt.Errorf("scan: nil analyzer")
	}
	if len(opts.ComparePolicies) > 0 {
		return scanComparison(ctx, analyzer, opts)
	}
	started := time.Now()
	paths, err := CollectPaths(opts.Roots, opts.Recursive)
	if err != nil {
		return Report{}, err
	}
	workers := opts.Workers
	if workers < 1 {
		workers = defaultWorkers
	}
	if workers > maxWorkers {
		workers = maxWorkers
	}
	items := make([]Item, len(paths))
	jobs := make(chan int)
	var wait sync.WaitGroup
	var progressMu sync.Mutex
	done := 0
	for range workers {
		wait.Go(func() {
			for index := range jobs {
				items[index] = analyzeFile(ctx, paths[index], analyzer, opts)
				progressMu.Lock()
				done++
				if opts.Progress != nil {
					opts.Progress(done, len(paths), items[index])
				}
				progressMu.Unlock()
			}
		})
	}
	for index := range paths {
		select {
		case jobs <- index:
		case <-ctx.Done():
			close(jobs)
			wait.Wait()
			return Report{}, fmt.Errorf("scan: %w", ctx.Err())
		}
	}
	close(jobs)
	wait.Wait()
	if err := ctx.Err(); err != nil {
		return Report{}, fmt.Errorf("scan: %w", err)
	}

	report := Report{
		GeneratedAt: time.Now(),
		Profile:     opts.Profile,
		Policy:      reportPolicy(opts.Policy, items),
		Version:     opts.Version,
		Roots:       append([]string(nil), opts.Roots...),
		Items:       items,
		Summary:     summarize(items),
		DurationMs:  time.Since(started).Milliseconds(),
	}
	attachThumbnails(&report, opts)
	return report, nil
}

func analyzeFile(ctx context.Context, path string, analyzer Analyzer, opts Options) Item {
	item := Item{Path: path}
	info, err := os.Stat(path)
	if err != nil {
		item.Error = err.Error()
		return item
	}
	item.Bytes = info.Size()
	if opts.MaxBytes > 0 && info.Size() > opts.MaxBytes {
		item.Error = fmt.Sprintf("file is larger than %d bytes", opts.MaxBytes)
		return item
	}
	data, err := os.ReadFile(path)
	if err != nil {
		item.Error = err.Error()
		return item
	}
	started := time.Now()
	analysis, err := analyzer.AnalyzeWith(ctx, data, engine.AnalyzeOptions{
		Sensitivity: opts.Sensitivity,
		Policy:      opts.Policy,
	})
	item.ElapsedMs = time.Since(started).Milliseconds()
	if err != nil {
		item.Error = err.Error()
		return item
	}
	item.Verdict = analysis.Verdict
	item.Policy = analysis.Policy
	item.Score = analysis.NSFW
	if len(analysis.Reasons) > 0 {
		item.Score = analysis.Reasons[0].Score
	}
	item.NSFW = analysis.NSFW
	item.Labels = analysis.Labels
	item.Detections = analysis.Detections
	item.Reasons = analysis.Reasons
	item.Frames = analysis.Frames
	item.Frame = analysis.Frame
	return item
}

func reportPolicy(requested string, items []Item) string {
	if requested != "" {
		return requested
	}
	for _, item := range items {
		if item.Policy != "" {
			return item.Policy
		}
	}
	return engine.PolicyBalanced
}

func summarize(items []Item) Summary {
	summary := Summary{Total: len(items)}
	for _, item := range items {
		if item.Error != "" {
			summary.Errors++
			continue
		}
		switch item.Verdict {
		case engine.VerdictExplicit:
			summary.Explicit++
		case engine.VerdictSuggestive:
			summary.Suggestive++
		default:
			summary.SFW++
		}
	}
	return summary
}

func attachThumbnails(report *Report, opts Options) {
	if !opts.Thumbnails {
		return
	}
	limit := opts.MaxThumbnails
	if limit <= 0 {
		limit = defaultMaxThumbnails
	}
	width := opts.ThumbnailWidth
	if width <= 0 {
		width = thumbnailWidth
	}
	count := 0
	for index := range report.Items {
		if count >= limit {
			return
		}
		item := &report.Items[index]
		if item.Error != "" || item.Verdict == "" || item.Verdict == engine.VerdictSFW {
			continue
		}
		thumbnail, err := thumbnailFor(*item, opts, width)
		if err != nil {
			continue
		}
		item.Thumbnail = thumbnail
		count++
	}
}

func thumbnailFor(item Item, opts Options, width int) ([]byte, error) {
	data, err := os.ReadFile(item.Path)
	if err != nil {
		return nil, err
	}
	source, err := engine.DecodeImage(data, engine.Limits{MaxBytes: opts.MaxBytes, MaxPixels: opts.MaxPixels})
	if err != nil {
		return nil, err
	}
	analysis := engine.Analysis{
		Verdict:    item.Verdict,
		NSFW:       item.NSFW,
		Labels:     item.Labels,
		Detections: item.Detections,
	}
	rendered := annotate.Render(source, analysis, annotate.Options{MaxWidth: width})
	if rendered == nil {
		return nil, fmt.Errorf("scan: empty thumbnail")
	}
	return annotate.Encode(rendered, "jpeg")
}
