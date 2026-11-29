package scanner

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"nsfw_sherlock/engine"
)

type fakeMultiAnalyzer struct {
	verdicts map[string]map[string]string
	calls    atomic.Int64
}

func (f *fakeMultiAnalyzer) AnalyzeWith(
	_ context.Context,
	data []byte,
	opts engine.AnalyzeOptions,
) (engine.Analysis, error) {
	f.calls.Add(1)
	return f.analysis(string(data), opts.Policy), nil
}

func (f *fakeMultiAnalyzer) AnalyzePolicies(
	_ context.Context,
	data []byte,
	policies []string,
	_ engine.AnalyzeOptions,
) (map[string]engine.Analysis, error) {
	f.calls.Add(1)
	results := make(map[string]engine.Analysis, len(policies))
	for _, policy := range policies {
		results[policy] = f.analysis(string(data), policy)
	}
	return results, nil
}

func (f *fakeMultiAnalyzer) analysis(data, policy string) engine.Analysis {
	verdict := f.verdicts[data][policy]
	if verdict == "" {
		verdict = engine.VerdictSFW
	}
	score := float32(0.1)
	if verdict == engine.VerdictSuggestive {
		score = 0.6
	}
	if verdict == engine.VerdictExplicit {
		score = 0.9
	}
	return engine.Analysis{
		Verdict: verdict,
		Policy:  policy,
		NSFW:    score,
		Labels:  engine.Labels{Porn: score},
		Reasons: []engine.Reason{{
			Rule: engine.RuleLabel, Label: "porn", Score: score, Threshold: 0.5, Verdict: verdict,
		}},
	}
}

func comparisonFixture(t *testing.T) (string, *fakeMultiAnalyzer) {
	t.Helper()
	directory := t.TempDir()
	same := pngBytes(t, 8, 8, 10)
	changed := pngBytes(t, 9, 9, 20)
	writeTestFile(t, filepath.Join(directory, "same.png"), same)
	writeTestFile(t, filepath.Join(directory, "changed.png"), changed)
	analyzer := &fakeMultiAnalyzer{verdicts: map[string]map[string]string{
		string(same):    {"strict": engine.VerdictSFW, "lenient": engine.VerdictSFW},
		string(changed): {"strict": engine.VerdictExplicit, "lenient": engine.VerdictSFW},
	}}
	return directory, analyzer
}

func TestScanComparison(t *testing.T) {
	directory, analyzer := comparisonFixture(t)
	report, err := Scan(context.Background(), analyzer, Options{
		Roots:           []string{directory},
		Recursive:       true,
		Workers:         1,
		ComparePolicies: []string{"strict", "lenient"},
		MaxBytes:        1 << 20,
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if report.Comparison == nil || len(report.Comparison.Policies) != 2 {
		t.Fatalf("comparison = %+v", report.Comparison)
	}
	if report.Comparison.Policies[0].Name != "strict" || report.Comparison.Policies[1].Name != "lenient" {
		t.Errorf("policies = %+v", report.Comparison.Policies)
	}
	if report.Comparison.Policies[0].Summary.Explicit != 1 ||
		report.Comparison.Policies[1].Summary.Explicit != 0 {
		t.Errorf("summaries = %+v", report.Comparison.Policies)
	}
	if len(report.Items) != 2 {
		t.Fatalf("items = %d", len(report.Items))
	}
	for _, item := range report.Items {
		if item.Policies == nil {
			t.Errorf("item %s has no policy results", item.Path)
		}
	}
	if analyzer.calls.Load() != 2 {
		t.Errorf("model calls = %d, want 2 (one per file)", analyzer.calls.Load())
	}
}

func TestComparisonHTML(t *testing.T) {
	directory, analyzer := comparisonFixture(t)
	report, err := Scan(context.Background(), analyzer, Options{
		Roots:           []string{directory},
		Recursive:       true,
		Workers:         1,
		ComparePolicies: []string{"strict", "lenient"},
		MaxBytes:        1 << 20,
		Version:         "1.6.0",
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	var buffer bytes.Buffer
	if err := WriteHTML(&buffer, report); err != nil {
		t.Fatalf("WriteHTML: %v", err)
	}
	document := buffer.String()
	for _, want := range []string{
		"Policy comparison", "strict", "lenient", "changed.png", "Verdicts that changed", "1.6.0",
	} {
		if !strings.Contains(document, want) {
			t.Errorf("comparison report is missing %q", want)
		}
	}
	if strings.Contains(document, "data:image/jpeg;base64,") {
		t.Error("comparison report embeds a thumbnail")
	}
	var jsonl bytes.Buffer
	if err := WriteJSONL(&jsonl, report.Items); err != nil {
		t.Fatalf("WriteJSONL: %v", err)
	}
	if !strings.Contains(jsonl.String(), `"policies":`) {
		t.Error("JSONL does not include policy results")
	}
}

func TestLoadLabelsAndEvaluate(t *testing.T) {
	directory := t.TempDir()
	labelsPath := filepath.Join(directory, "labels.csv")
	content := "path,label\nsame.png,sfw\nchanged.png,explicit\nmissing.png,allow\n"
	if err := os.WriteFile(labelsPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	labels, err := LoadLabels(labelsPath)
	if err != nil {
		t.Fatalf("LoadLabels: %v", err)
	}
	if len(labels) != 3 {
		t.Fatalf("labels = %v, want 3", labels)
	}
	samePath := filepath.Join(directory, "same.png")
	if labels[samePath] != engine.VerdictSFW {
		t.Errorf("same label = %q, want sfw", labels[samePath])
	}
	items := []Item{
		{Path: samePath, Policies: map[string]PolicyResult{"strict": {Verdict: engine.VerdictSFW}}},
		{
			Path:     filepath.Join(directory, "changed.png"),
			Policies: map[string]PolicyResult{"strict": {Verdict: engine.VerdictSuggestive}},
		},
		{
			Path:     filepath.Join(directory, "missing.png"),
			Policies: map[string]PolicyResult{"strict": {Verdict: engine.VerdictExplicit}},
		},
	}
	evaluation := Evaluate(items, labels, "strict")
	if evaluation.Labels != 3 {
		t.Fatalf("labels = %d, want 3", evaluation.Labels)
	}
	if evaluation.Accuracy < 0.32 || evaluation.Accuracy > 0.34 {
		t.Errorf("accuracy = %v, want 1/3", evaluation.Accuracy)
	}
	if evaluation.Confusion[2][1] != 1 {
		t.Errorf("confusion = %v, want one explicit predicted as suggestive", evaluation.Confusion)
	}
	if evaluation.Classes[0].Recall != 0.5 {
		t.Errorf("sfw recall = %v, want 0.5", evaluation.Classes[0].Recall)
	}
	if evaluation.Classes[2].Support != 1 {
		t.Errorf("explicit support = %d, want 1", evaluation.Classes[2].Support)
	}
}

func TestParseComparisonOptions(t *testing.T) {
	options, err := parseOptions([]string{
		"dir", "--compare-policies", "strict, lenient", "--labels", "labels.csv",
	}, io.Discard)
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if options.compare != "strict, lenient" || options.labels != "labels.csv" {
		t.Fatalf("options = %+v", options)
	}
	if _, err := parseOptions([]string{"dir", "--compare-policies", "strict"}, io.Discard); err == nil {
		t.Fatal("parseOptions accepted one policy")
	}
	if _, err := parseOptions(
		[]string{"dir", "--policy", "strict", "--compare-policies", "strict,lenient"},
		io.Discard,
	); err == nil {
		t.Fatal("parseOptions accepted --policy with --compare-policies")
	}
	if _, err := parseOptions([]string{"dir", "--labels", "labels.csv"}, io.Discard); err == nil {
		t.Fatal("parseOptions accepted --labels without a comparison")
	}
}
