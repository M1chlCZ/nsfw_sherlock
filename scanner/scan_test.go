package scanner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"nsfw_sherlock/engine"
)

type fakeScannerAnalyzer struct {
	verdicts map[string]string
	fail     map[string]error
	calls    atomic.Int64
}

func (f *fakeScannerAnalyzer) AnalyzeWith(
	_ context.Context,
	data []byte,
	_ engine.AnalyzeOptions,
) (engine.Analysis, error) {
	f.calls.Add(1)
	if err, ok := f.fail[string(data)]; ok {
		return engine.Analysis{}, err
	}
	verdict := f.verdicts[string(data)]
	analysis := engine.Analysis{
		Verdict: verdict,
		NSFW:    0.8,
		Labels:  engine.Labels{Porn: 0.8},
		Detections: []engine.Detection{{
			Label: "EXPOSED",
			Score: 0.8,
			Box:   engine.Box{X: 1, Y: 1, W: 4, H: 4},
		}},
	}
	if verdict == engine.VerdictExplicit {
		analysis.Reasons = []engine.Reason{{
			Rule: engine.RuleLabel, Label: "porn", Score: 0.8, Threshold: 0.5, Verdict: verdict,
		}}
	}
	return analysis, nil
}

func pngBytes(t *testing.T, width, height int, shade uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.Set(x, y, color.RGBA{R: shade, G: shade, B: shade, A: 255})
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buffer.Bytes()
}

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func fixtures(t *testing.T) (string, map[string]string) {
	t.Helper()
	directory := t.TempDir()
	safe := pngBytes(t, 8, 8, 10)
	explicit := pngBytes(t, 9, 9, 20)
	suggestive := pngBytes(t, 10, 10, 30)
	writeTestFile(t, filepath.Join(directory, "safe.png"), safe)
	writeTestFile(t, filepath.Join(directory, "explicit.png"), explicit)
	writeTestFile(t, filepath.Join(directory, "notes.txt"), []byte("not an image"))
	writeTestFile(t, filepath.Join(directory, "sub", "suggestive.png"), suggestive)
	return directory, map[string]string{
		string(safe):       engine.VerdictSFW,
		string(explicit):   engine.VerdictExplicit,
		string(suggestive): engine.VerdictSuggestive,
	}
}

func TestScanBuildsReport(t *testing.T) {
	directory, verdicts := fixtures(t)
	analyzer := &fakeScannerAnalyzer{verdicts: verdicts}
	report, err := Scan(context.Background(), analyzer, Options{
		Roots:      []string{directory},
		Recursive:  true,
		Workers:    2,
		Thumbnails: true,
		Profile:    "fast",
		MaxBytes:   1 << 20,
		MaxPixels:  1 << 20,
		Version:    "test",
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if report.Summary.Total != 3 || report.Summary.SFW != 1 ||
		report.Summary.Explicit != 1 || report.Summary.Suggestive != 1 {
		t.Fatalf("Summary = %+v, want 1/1/1 of 3", report.Summary)
	}
	if report.Profile != "fast" || report.Version != "test" {
		t.Errorf("metadata = %q/%q, want fast/test", report.Profile, report.Version)
	}
	if !report.HasThumbnails() {
		t.Error("HasThumbnails = false, want true")
	}
	for _, item := range report.Items {
		if item.Path == "" {
			t.Error("empty item path")
		}
		if strings.HasSuffix(item.Path, ".txt") {
			t.Errorf("scan included %s", item.Path)
		}
	}
	var explicit Item
	for _, item := range report.Items {
		if item.Verdict == engine.VerdictExplicit {
			explicit = item
		}
	}
	if len(explicit.Reasons) != 1 || len(explicit.Thumbnail) == 0 {
		t.Fatalf("explicit item = %+v, want reasons and a thumbnail", explicit)
	}
	if _, err := jpeg.Decode(bytes.NewReader(explicit.Thumbnail)); err != nil {
		t.Errorf("thumbnail is not a JPEG: %v", err)
	}
}

func TestScanNonRecursiveSkipsSubdirectories(t *testing.T) {
	directory, verdicts := fixtures(t)
	report, err := Scan(context.Background(), &fakeScannerAnalyzer{verdicts: verdicts}, Options{
		Roots: []string{directory}, Recursive: false, Workers: 1, MaxBytes: 1 << 20,
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if report.Summary.Total != 2 {
		t.Fatalf("Total = %d, want 2", report.Summary.Total)
	}
}

func TestScanKeepsAnalyzerErrors(t *testing.T) {
	directory := t.TempDir()
	good := pngBytes(t, 8, 8, 10)
	bad := pngBytes(t, 8, 8, 20)
	writeTestFile(t, filepath.Join(directory, "good.png"), good)
	writeTestFile(t, filepath.Join(directory, "bad.png"), bad)
	analyzer := &fakeScannerAnalyzer{
		verdicts: map[string]string{string(good): engine.VerdictSFW},
		fail:     map[string]error{string(bad): errors.New("model failed")},
	}
	report, err := Scan(context.Background(), analyzer, Options{
		Roots: []string{directory}, Recursive: true, Workers: 2, MaxBytes: 1 << 20,
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if report.Summary.Errors != 1 || report.Summary.SFW != 1 {
		t.Fatalf("Summary = %+v, want 1 error and 1 safe", report.Summary)
	}
}

func TestScanRejectsOversizedFiles(t *testing.T) {
	directory := t.TempDir()
	writeTestFile(t, filepath.Join(directory, "big.png"), pngBytes(t, 8, 8, 10))
	analyzer := &fakeScannerAnalyzer{}
	report, err := Scan(context.Background(), analyzer, Options{
		Roots: []string{directory}, Recursive: true, Workers: 1, MaxBytes: 4,
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if report.Summary.Errors != 1 || analyzer.calls.Load() != 0 {
		t.Fatalf("Summary = %+v, calls = %d, want an error and no model call", report.Summary, analyzer.calls.Load())
	}
}

func TestCollectPathsKeepsExplicitFiles(t *testing.T) {
	directory := t.TempDir()
	explicit := filepath.Join(directory, "drawing.dat")
	writeTestFile(t, explicit, []byte("data"))
	paths, err := CollectPaths([]string{explicit}, false)
	if err != nil {
		t.Fatalf("CollectPaths: %v", err)
	}
	if len(paths) != 1 || paths[0] != explicit {
		t.Fatalf("paths = %v, want %s", paths, explicit)
	}
	if _, err := CollectPaths([]string{filepath.Join(directory, "missing")}, false); err == nil {
		t.Fatal("CollectPaths accepted a missing root")
	}
}

func TestScanReportsProgress(t *testing.T) {
	directory, verdicts := fixtures(t)
	var calls []int
	report, err := Scan(context.Background(), &fakeScannerAnalyzer{verdicts: verdicts}, Options{
		Roots: []string{directory}, Recursive: true, Workers: 2, MaxBytes: 1 << 20,
		Progress: func(done, total int, _ Item) {
			if total != 3 {
				t.Errorf("total = %d, want 3", total)
			}
			calls = append(calls, done)
		},
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(calls) != report.Summary.Total {
		t.Errorf("progress calls = %d, want %d", len(calls), report.Summary.Total)
	}
}

func TestWriteJSONL(t *testing.T) {
	items := []Item{
		{Path: "a.png", Verdict: engine.VerdictSFW, Score: 0.1, NSFW: 0.1},
		{Path: "b.png", Verdict: engine.VerdictExplicit, Score: 0.9, NSFW: 0.9, Thumbnail: []byte("ignored")},
	}
	var buffer bytes.Buffer
	if err := WriteJSONL(&buffer, items); err != nil {
		t.Fatalf("WriteJSONL: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(buffer.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %d, want 2", len(lines))
	}
	var decoded Item
	if err := json.Unmarshal([]byte(lines[1]), &decoded); err != nil {
		t.Fatalf("decode line: %v", err)
	}
	if decoded.Path != "b.png" || decoded.Verdict != engine.VerdictExplicit ||
		decoded.Score != 0.9 || decoded.Thumbnail != nil {
		t.Errorf("decoded = %+v", decoded)
	}
}

func TestScanThumbnailOptions(t *testing.T) {
	directory := t.TempDir()
	one := pngBytes(t, 8, 8, 10)
	two := pngBytes(t, 9, 9, 20)
	writeTestFile(t, filepath.Join(directory, "one.png"), one)
	writeTestFile(t, filepath.Join(directory, "two.png"), two)
	verdicts := map[string]string{
		string(one): engine.VerdictExplicit,
		string(two): engine.VerdictSuggestive,
	}

	without, err := Scan(context.Background(), &fakeScannerAnalyzer{verdicts: verdicts}, Options{
		Roots: []string{directory}, Recursive: true, Workers: 1, MaxBytes: 1 << 20,
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if without.HasThumbnails() {
		t.Error("HasThumbnails = true with thumbnails disabled")
	}

	capped, err := Scan(context.Background(), &fakeScannerAnalyzer{verdicts: verdicts}, Options{
		Roots: []string{directory}, Recursive: true, Workers: 1, MaxBytes: 1 << 20,
		Thumbnails: true, MaxThumbnails: 1,
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	count := 0
	for _, item := range capped.Items {
		if len(item.Thumbnail) > 0 {
			count++
		}
	}
	if count != 1 {
		t.Errorf("thumbnails = %d, want 1", count)
	}
}
