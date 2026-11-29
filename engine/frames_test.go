package engine

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"testing"
)

type frameClassifier struct{}

func (f *frameClassifier) run(_ context.Context, img image.Image) (map[string]float32, error) {
	red, _, _, _ := img.At(1, 1).RGBA()
	if red > 0x8000 {
		return map[string]float32{"high": 0.95, "neutral": 0.05}, nil
	}
	return map[string]float32{"high": 0.05, "neutral": 0.95}, nil
}

func animatedGIF(t *testing.T) []byte {
	t.Helper()
	palette := color.Palette{color.Black, color.White}
	first := image.NewPaletted(image.Rect(0, 0, 2, 2), palette)
	second := image.NewPaletted(image.Rect(0, 0, 2, 2), palette)
	for y := range 2 {
		for x := range 2 {
			second.SetColorIndex(x, y, 1)
		}
	}
	animation := &gif.GIF{
		Image: []*image.Paletted{first, second},
		Delay: []int{10, 10},
	}
	var buffer bytes.Buffer
	if err := gif.EncodeAll(&buffer, animation); err != nil {
		t.Fatalf("encode gif: %v", err)
	}
	return buffer.Bytes()
}

func TestAnalyzeSamplesAnimatedGIFFrames(t *testing.T) {
	eng := newEngineFromEntries([]modelEntry{{
		model:      Model{ID: "photo", Kind: KindClassifier, Role: RolePhoto},
		classifier: &frameClassifier{},
	}}, "balanced", Options{})
	data := animatedGIF(t)
	analysis, err := eng.AnalyzeWith(context.Background(), data, AnalyzeOptions{})
	if err != nil {
		t.Fatalf("AnalyzeWith: %v", err)
	}
	if analysis.Verdict != VerdictExplicit {
		t.Fatalf("verdict = %q, want explicit from the second frame", analysis.Verdict)
	}
	if analysis.Frames != 2 || analysis.Frame != 2 {
		t.Errorf("frames = %d/%d, want 2/2", analysis.Frames, analysis.Frame)
	}
	if analysis.Labels.Porn < 0.9 {
		t.Errorf("porn = %v, want the second frame score", analysis.Labels.Porn)
	}
	frame, err := DecodeFrame(data, analysis.Frame, Limits{})
	if err != nil {
		t.Fatalf("DecodeFrame: %v", err)
	}
	red, _, _, _ := frame.At(1, 1).RGBA()
	if red <= 0x8000 {
		t.Error("DecodeFrame did not return the white second frame")
	}
}
