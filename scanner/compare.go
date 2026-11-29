package scanner

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nsfw_sherlock/engine"
)

// PolicyResult is one policy's verdict for a file in a comparison scan.
type PolicyResult struct {
	Verdict    string             `json:"verdict"`
	Score      float32            `json:"score"`
	NSFW       float32            `json:"nsfw"`
	Labels     engine.Labels      `json:"labels"`
	Detections []engine.Detection `json:"detections,omitempty"`
	Reasons    []engine.Reason    `json:"reasons,omitempty"`
	Frames     int                `json:"frames,omitempty"`
	Frame      int                `json:"frame,omitempty"`
	ElapsedMs  int64              `json:"elapsedMs"`
}

// PolicySummary counts the verdicts of one policy.
type PolicySummary struct {
	Name    string  `json:"name"`
	Summary Summary `json:"summary"`
}

// ClassMetrics is the precision, recall and F1 for one verdict class.
type ClassMetrics struct {
	Label     string  `json:"label"`
	Precision float64 `json:"precision"`
	Recall    float64 `json:"recall"`
	F1        float64 `json:"f1"`
	Support   int     `json:"support"`
}

// Evaluation compares one policy with human labels.
type Evaluation struct {
	Policy    string         `json:"policy"`
	Labels    int            `json:"labels"`
	Accuracy  float64        `json:"accuracy"`
	Confusion [3][3]int      `json:"confusion"`
	Classes   []ClassMetrics `json:"classes"`
}

// Comparison is the extra section of a comparison report.
type Comparison struct {
	Policies    []PolicySummary `json:"policies"`
	Evaluations []Evaluation    `json:"evaluations,omitempty"`
}

// MultiAnalyzer is the engine surface used to combine one image under several
// policies without running the models again.
type MultiAnalyzer interface {
	AnalyzePolicies(
		ctx context.Context,
		data []byte,
		policies []string,
		opts engine.AnalyzeOptions,
	) (map[string]engine.Analysis, error)
}

func scanComparison(ctx context.Context, analyzer Analyzer, opts Options) (Report, error) {
	if len(opts.ComparePolicies) < 2 {
		return Report{}, fmt.Errorf("scan: --compare-policies needs at least two policies")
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
				items[index] = compareFile(ctx, paths[index], analyzer, opts)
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

	comparison := Comparison{Policies: make([]PolicySummary, 0, len(opts.ComparePolicies))}
	for _, policy := range opts.ComparePolicies {
		summary := Summary{Total: len(items)}
		for _, item := range items {
			verdict := item.Verdict
			if result, ok := item.Policies[policy]; ok {
				verdict = result.Verdict
			}
			if item.Error != "" {
				summary.Errors++
				continue
			}
			switch verdict {
			case engine.VerdictExplicit:
				summary.Explicit++
			case engine.VerdictSuggestive:
				summary.Suggestive++
			default:
				summary.SFW++
			}
		}
		comparison.Policies = append(comparison.Policies, PolicySummary{Name: policy, Summary: summary})
	}
	if opts.LabelsFile != "" {
		labels, err := LoadLabels(opts.LabelsFile)
		if err != nil {
			return Report{}, err
		}
		for _, policy := range opts.ComparePolicies {
			comparison.Evaluations = append(comparison.Evaluations, Evaluate(items, labels, policy))
		}
	}
	return Report{
		GeneratedAt: started,
		Profile:     opts.Profile,
		Policy:      strings.Join(opts.ComparePolicies, ", "),
		Version:     opts.Version,
		Roots:       append([]string(nil), opts.Roots...),
		Items:       items,
		PolicyNames: append([]string(nil), opts.ComparePolicies...),
		Comparison:  &comparison,
		DurationMs:  time.Since(started).Milliseconds(),
	}, nil
}

func compareFile(ctx context.Context, path string, analyzer Analyzer, opts Options) Item {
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
	results, err := analyzeUnderPolicies(ctx, analyzer, data, opts)
	item.ElapsedMs = time.Since(started).Milliseconds()
	if err != nil {
		item.Error = err.Error()
		return item
	}
	item.Policies = make(map[string]PolicyResult, len(results))
	var worst engine.Analysis
	var worstName string
	for name, analysis := range results {
		item.Policies[name] = PolicyResult{
			Verdict:    analysis.Verdict,
			Score:      scoreForAnalysis(analysis),
			NSFW:       analysis.NSFW,
			Labels:     analysis.Labels,
			Detections: analysis.Detections,
			Reasons:    analysis.Reasons,
			Frames:     analysis.Frames,
			Frame:      analysis.Frame,
			ElapsedMs:  analysis.ElapsedMs,
		}
		if worstName == "" || worseVerdict(analysis, worst) {
			worst = analysis
			worstName = name
		}
	}
	if worstName != "" {
		item.Verdict = worst.Verdict
		item.Policy = worstName
		item.Score = scoreForAnalysis(worst)
		item.NSFW = worst.NSFW
		item.Labels = worst.Labels
		item.Detections = worst.Detections
		item.Reasons = worst.Reasons
		item.Frame = worst.Frame
		item.Frames = worst.Frames
	}
	return item
}

func analyzeUnderPolicies(
	ctx context.Context,
	analyzer Analyzer,
	data []byte,
	opts Options,
) (map[string]engine.Analysis, error) {
	multi, ok := analyzer.(MultiAnalyzer)
	if !ok {
		results := make(map[string]engine.Analysis, len(opts.ComparePolicies))
		for _, policy := range opts.ComparePolicies {
			analysis, err := analyzer.AnalyzeWith(ctx, data, engine.AnalyzeOptions{
				Sensitivity: opts.Sensitivity,
				Policy:      policy,
			})
			if err != nil {
				return nil, err
			}
			results[policy] = analysis
		}
		return results, nil
	}
	return multi.AnalyzePolicies(ctx, data, opts.ComparePolicies, engine.AnalyzeOptions{
		Sensitivity: opts.Sensitivity,
	})
}

func scoreForAnalysis(analysis engine.Analysis) float32 {
	if len(analysis.Reasons) > 0 {
		return analysis.Reasons[0].Score
	}
	return analysis.NSFW
}

func worseVerdict(candidate, current engine.Analysis) bool {
	candidateRank := verdictOrder(candidate.Verdict)
	currentRank := verdictOrder(current.Verdict)
	if candidateRank != currentRank {
		return candidateRank > currentRank
	}
	return scoreForAnalysis(candidate) > scoreForAnalysis(current)
}

func verdictOrder(verdict string) int {
	switch verdict {
	case engine.VerdictExplicit:
		return 2
	case engine.VerdictSuggestive:
		return 1
	default:
		return 0
	}
}

// LoadLabels reads a CSV file with "path,label" rows. Labels are sfw,
// suggestive or explicit; allow and block map to sfw and explicit. Paths are
// resolved relative to the labels file and matched by absolute path.
func LoadLabels(path string) (map[string]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("scan: read labels: %w", err)
	}
	defer func() { _ = file.Close() }()
	directory := filepath.Dir(path)
	reader := csv.NewReader(file)
	reader.FieldsPerRecord = -1
	labels := make(map[string]string)
	for {
		record, err := reader.Read()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("scan: parse labels: %w", err)
		}
		if len(record) < 2 {
			continue
		}
		name := strings.TrimSpace(record[0])
		label := normalizeLabel(strings.TrimSpace(record[1]))
		if name == "" || name == "path" || label == "" {
			continue
		}
		target := name
		if !filepath.IsAbs(target) {
			target = filepath.Join(directory, target)
		}
		absolute, err := filepath.Abs(target)
		if err != nil {
			return nil, fmt.Errorf("scan: label path %q: %w", name, err)
		}
		labels[absolute] = label
	}
	return labels, nil
}

func normalizeLabel(label string) string {
	switch strings.ToLower(label) {
	case engine.VerdictSFW, "safe", "allow", "allowed":
		return engine.VerdictSFW
	case engine.VerdictSuggestive, "review":
		return engine.VerdictSuggestive
	case engine.VerdictExplicit, "block", "blocked":
		return engine.VerdictExplicit
	default:
		return ""
	}
}

// Evaluate compares the predictions of one policy with the labels.
func Evaluate(items []Item, labels map[string]string, policy string) Evaluation {
	evaluation := Evaluation{Policy: policy, Classes: []ClassMetrics{
		{Label: engine.VerdictSFW},
		{Label: engine.VerdictSuggestive},
		{Label: engine.VerdictExplicit},
	}}
	for _, item := range items {
		if item.Error != "" {
			continue
		}
		absolute, err := filepath.Abs(item.Path)
		if err != nil {
			continue
		}
		expected, ok := labels[absolute]
		if !ok {
			continue
		}
		result, ok := item.Policies[policy]
		if !ok {
			continue
		}
		actual := result.Verdict
		expectedIndex := classIndex(expected)
		actualIndex := classIndex(actual)
		if expectedIndex < 0 || actualIndex < 0 {
			continue
		}
		evaluation.Confusion[expectedIndex][actualIndex]++
		evaluation.Labels++
	}
	if evaluation.Labels > 0 {
		correct := 0
		for index := range 3 {
			correct += evaluation.Confusion[index][index]
		}
		evaluation.Accuracy = float64(correct) / float64(evaluation.Labels)
	}
	for index := range 3 {
		truePositive := evaluation.Confusion[index][index]
		predicted := 0
		actual := 0
		for other := range 3 {
			predicted += evaluation.Confusion[other][index]
			actual += evaluation.Confusion[index][other]
		}
		metrics := &evaluation.Classes[index]
		metrics.Support = actual
		if predicted > 0 {
			metrics.Precision = float64(truePositive) / float64(predicted)
		}
		if actual > 0 {
			metrics.Recall = float64(truePositive) / float64(actual)
		}
		if metrics.Precision+metrics.Recall > 0 {
			metrics.F1 = 2 * metrics.Precision * metrics.Recall / (metrics.Precision + metrics.Recall)
		}
	}
	return evaluation
}

func classIndex(label string) int {
	switch label {
	case engine.VerdictSFW:
		return 0
	case engine.VerdictSuggestive:
		return 1
	case engine.VerdictExplicit:
		return 2
	default:
		return -1
	}
}
