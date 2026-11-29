package video

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("write script: %v", err)
	}
	return path
}

const frameScript = `out=""
for arg in "$@"; do out="$arg"; done
dir=$(dirname "$out")
printf 'frame-one' > "$dir/frame-0001.png"
printf 'frame-two' > "$dir/frame-0002.png"
`

func TestExtractReadsFramesInOrder(t *testing.T) {
	extractor := New(writeScript(t, frameScript))
	frames, err := extractor.Extract(context.Background(), "clip.mp4", Limits{FPS: 2, MaxFrames: 10})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if len(frames) != 2 {
		t.Fatalf("frames = %d, want 2", len(frames))
	}
	if frames[0].Index != 1 || frames[1].Index != 2 {
		t.Fatalf("indices = %d, %d; want 1, 2", frames[0].Index, frames[1].Index)
	}
	if frames[0].TimeMs != 0 || frames[1].TimeMs != 500 {
		t.Fatalf("times = %d, %d; want 0, 500", frames[0].TimeMs, frames[1].TimeMs)
	}
	if string(frames[0].Data) != "frame-one" || string(frames[1].Data) != "frame-two" {
		t.Fatalf("data = %q, %q", frames[0].Data, frames[1].Data)
	}
}

func TestExtractReportsMissingFFmpeg(t *testing.T) {
	extractor := New(filepath.Join(t.TempDir(), "missing-ffmpeg"))
	_, err := extractor.Extract(context.Background(), "clip.mp4", Limits{})
	if !errors.Is(err, ErrFFmpegMissing) {
		t.Fatalf("err = %v, want ErrFFmpegMissing", err)
	}
}

func TestExtractReportsFFmpegFailure(t *testing.T) {
	extractor := New(writeScript(t, "echo boom >&2\nexit 1\n"))
	_, err := extractor.Extract(context.Background(), "clip.mp4", Limits{})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v, want the stderr text", err)
	}
	if errors.Is(err, ErrFFmpegMissing) {
		t.Fatalf("failure reported as a missing ffmpeg")
	}
}

func TestExtractReportsNoFrames(t *testing.T) {
	extractor := New(writeScript(t, "exit 0\n"))
	_, err := extractor.Extract(context.Background(), "clip.mp4", Limits{})
	if !errors.Is(err, ErrNoFrames) {
		t.Fatalf("err = %v, want ErrNoFrames", err)
	}
}

func TestNormalizeFillsDefaults(t *testing.T) {
	limits := normalize(Limits{})
	if limits.FPS != 1 || limits.MaxFrames != 24 || limits.MaxWidth != 1280 {
		t.Fatalf("normalize = %+v", limits)
	}
}

func TestExtractRunsRealFFmpeg(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	clip := filepath.Join(t.TempDir(), "clip.mp4")
	command := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i",
		"testsrc=duration=2:size=320x240:rate=5", "-pix_fmt", "yuv420p", clip)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("create clip: %v: %s", err, output)
	}
	frames, err := New(ffmpeg).Extract(context.Background(), clip, Limits{FPS: 1, MaxFrames: 4})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if len(frames) == 0 || len(frames) > 4 {
		t.Fatalf("frames = %d, want 1..4", len(frames))
	}
	if len(frames[0].Data) == 0 {
		t.Fatal("the first frame is empty")
	}
	if frames[0].TimeMs != 0 {
		t.Fatalf("first frame time = %d, want 0", frames[0].TimeMs)
	}
}

func TestEffectiveFPS(t *testing.T) {
	cases := []struct {
		duration float64
		fps      float64
		max      int
		want     float64
	}{
		{300, 1, 24, 0.08},
		{10, 1, 24, 1},
		{0, 1, 24, 1},
		{300, 2, 24, 0.08},
		{0.5, 1, 24, 1},
	}
	for _, testCase := range cases {
		got := effectiveFPS(testCase.duration, testCase.fps, testCase.max)
		if got != testCase.want {
			t.Errorf("effectiveFPS(%v, %v, %d) = %v, want %v",
				testCase.duration, testCase.fps, testCase.max, got, testCase.want)
		}
	}
}

func TestExtractUsesProbedDuration(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	t.Setenv("ARGS_FILE", argsFile)
	ffmpeg := writeScript(t, `out=""
for arg in "$@"; do out="$arg"; done
printf '%s\n' "$@" > "$ARGS_FILE"
dir=$(dirname "$out")
printf 'frame' > "$dir/frame-0001.png"
`)
	probe := writeScript(t, "printf '100'\n")
	extractor := NewWithProbe(ffmpeg, probe)
	if _, err := extractor.Extract(context.Background(), "clip.mp4", Limits{FPS: 1, MaxFrames: 4}); err != nil {
		t.Fatalf("Extract: %v", err)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read args: %v", err)
	}
	if !strings.Contains(string(args), "fps=0.04") {
		t.Fatalf("ffmpeg args = %s, want fps=0.04", args)
	}
}
