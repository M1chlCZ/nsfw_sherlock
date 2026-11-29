package scanner

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"strings"
	"testing"
	"time"

	"nsfw_sherlock/engine"
)

func sampleReport() Report {
	return Report{
		GeneratedAt: time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC),
		Profile:     "balanced",
		Version:     "1.5.0",
		Roots:       []string{"/data/pictures"},
		Summary:     Summary{Total: 2, SFW: 1, Explicit: 1},
		DurationMs:  1200,
		Items: []Item{
			{
				Path:      "/data/pictures/safe.png",
				Verdict:   engine.VerdictSFW,
				Score:     0.02,
				NSFW:      0.02,
				Labels:    engine.Labels{Neutral: 0.98},
				ElapsedMs: 40,
			},
			{
				Path:    "/data/pictures/<script>alert(1)</script>.png",
				Verdict: engine.VerdictExplicit,
				Score:   0.91,
				NSFW:    0.91,
				Labels:  engine.Labels{Porn: 0.91},
				Detections: []engine.Detection{{
					Label: "EXPOSED", Score: 0.9,
				}},
				Reasons: []engine.Reason{{
					Rule: engine.RuleLabel, Label: "porn", Score: 0.91,
					Threshold: 0.5, Verdict: engine.VerdictExplicit,
				}},
				ElapsedMs: 55,
				Thumbnail: []byte{0xFF, 0xD8, 0xFF},
			},
		},
	}
}

func TestWriteHTMLSummarizesAndEscapes(t *testing.T) {
	var buffer bytes.Buffer
	if err := WriteHTML(&buffer, sampleReport()); err != nil {
		t.Fatalf("WriteHTML: %v", err)
	}
	document := buffer.String()
	if strings.Contains(document, "<script>alert(1)</script>") {
		t.Error("the report contains an unescaped script")
	}
	if !strings.Contains(document, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Error("the report does not escape the path")
	}
	if !strings.Contains(document, "data:image/jpeg;base64,") {
		t.Error("the report has no embedded thumbnail")
	}
	for _, want := range []string{
		"/data/pictures",
		"1.5.0",
		"balanced",
		"Needs review",
		"porn 0.91 is at or above 0.50",
		"no image left this machine",
	} {
		if !strings.Contains(document, want) {
			t.Errorf("the report is missing %q", want)
		}
	}
	if strings.Contains(document, "<script") || strings.Contains(document, "src=\"http") {
		t.Error("the report loads a script or an external asset")
	}
}

func TestWriteHTMLShowsTheTriggeringScore(t *testing.T) {
	report := Report{
		GeneratedAt: time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC),
		Summary:     Summary{Total: 1, Suggestive: 1},
		Items: []Item{{
			Path:    "suggestive.png",
			Verdict: engine.VerdictSuggestive,
			Score:   0.7,
			NSFW:    0.01,
			Reasons: []engine.Reason{{
				Rule: engine.RuleLabel, Label: "sexy", Score: 0.7,
				Threshold: 0.5, Verdict: engine.VerdictSuggestive,
			}},
		}},
	}
	var buffer bytes.Buffer
	if err := WriteHTML(&buffer, report); err != nil {
		t.Fatalf("WriteHTML: %v", err)
	}
	if !strings.Contains(buffer.String(), "score 0.70") {
		t.Error("the report does not show the triggering score")
	}
}

func TestWriteHTMLWithoutFindings(t *testing.T) {
	report := sampleReport()
	report.Items = report.Items[:1]
	report.Summary = Summary{Total: 1, SFW: 1}
	var buffer bytes.Buffer
	if err := WriteHTML(&buffer, report); err != nil {
		t.Fatalf("WriteHTML: %v", err)
	}
	if !strings.Contains(buffer.String(), "No images need review.") {
		t.Error("the report does not show the empty state")
	}
	if strings.Contains(buffer.String(), "data:image/jpeg;base64,") {
		t.Error("the report embeds a thumbnail for a safe file")
	}
}

func TestParseOptionsDefaults(t *testing.T) {
	options, err := parseOptions([]string{"pictures"}, io.Discard)
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if options.out != "nsfw-report.html" || options.workers != 2 || !options.recursive ||
		options.failOn != "off" || options.noThumbnails || options.maxThumbnails != 200 {
		t.Fatalf("options = %+v", options)
	}
}

func TestParseOptionsCustom(t *testing.T) {
	options, err := parseOptions([]string{
		"a.png", "b/",
		"--out", "report.html",
		"--jsonl", "results.jsonl",
		"--workers", "4",
		"--recursive=false",
		"--fail-on", "suggestive",
		"--no-thumbnails",
		"--max-thumbnails", "10",
		"--sensitivity", "1.5",
		"--profile", "fast",
		"--policy", "strict",
		"--provider", "cuda",
		"--device-id", "1",
	}, io.Discard)
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if len(options.paths) != 2 || options.out != "report.html" || options.jsonl != "results.jsonl" ||
		options.workers != 4 || options.recursive || options.failOn != "suggestive" ||
		!options.noThumbnails || options.maxThumbnails != 10 || options.sensitivity != 1.5 ||
		options.profile != "fast" || options.provider != "cuda" || options.deviceID != 1 || options.policy != "strict" {
		t.Fatalf("options = %+v", options)
	}
}

func TestParseOptionsRejectsInvalidValues(t *testing.T) {
	cases := [][]string{
		{},
		{"a.png", "--out", ""},
		{"a.png", "--workers", "0"},
		{"a.png", "--workers", "33"},
		{"a.png", "--sensitivity", "0.05"},
		{"a.png", "--sensitivity", "11"},
		{"a.png", "--fail-on", "maybe"},
		{"a.png", "--max-thumbnails", "-1"},
		{"a.png", "--device-id", "-2"},
		{"a.png", "--out", "same", "--jsonl", "same"},
	}
	for _, args := range cases {
		if _, err := parseOptions(args, io.Discard); err == nil {
			t.Errorf("parseOptions(%v) accepted invalid values", args)
		}
	}
}

func TestParseOptionsHelp(t *testing.T) {
	if _, err := parseOptions([]string{"-h"}, io.Discard); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("error = %v, want flag.ErrHelp", err)
	}
}

func TestFailOnCode(t *testing.T) {
	cases := []struct {
		summary Summary
		failOn  string
		want    int
	}{
		{Summary{Explicit: 1}, "explicit", 1},
		{Summary{Suggestive: 1}, "explicit", 0},
		{Summary{Suggestive: 1}, "suggestive", 1},
		{Summary{Explicit: 1}, "suggestive", 1},
		{Summary{SFW: 3}, "suggestive", 0},
		{Summary{Errors: 1}, "error", 1},
		{Summary{Explicit: 1}, "off", 0},
		{Summary{Errors: 1}, "off", 0},
	}
	for _, testCase := range cases {
		if got := failOnCode(testCase.summary, testCase.failOn); got != testCase.want {
			t.Errorf("failOnCode(%+v, %q) = %d, want %d", testCase.summary, testCase.failOn, got, testCase.want)
		}
	}
}
