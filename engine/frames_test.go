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

func offsetGIF(t *testing.T) []byte {
	t.Helper()
	palette := color.Palette{color.Black, color.White}
	first := image.NewPaletted(image.Rect(0, 0, 64, 64), palette)
	second := image.NewPaletted(image.Rect(32, 32, 48, 48), palette)
	for index := range second.Pix {
		second.Pix[index] = 1
	}
	animation := &gif.GIF{
		Image:     []*image.Paletted{first, second},
		Delay:     []int{10, 10},
		Disposal:  []byte{gif.DisposalNone, gif.DisposalNone},
		Config:    image.Config{ColorModel: palette, Width: 64, Height: 64},
		LoopCount: 0,
	}
	var buffer bytes.Buffer
	if err := gif.EncodeAll(&buffer, animation); err != nil {
		t.Fatalf("encode gif: %v", err)
	}
	return buffer.Bytes()
}

func TestDecodeFrameCompositesOffsetFrames(t *testing.T) {
	data := offsetGIF(t)
	frame, err := DecodeFrame(data, 2, Limits{})
	if err != nil {
		t.Fatalf("DecodeFrame: %v", err)
	}
	if bounds := frame.Bounds(); bounds != image.Rect(0, 0, 64, 64) {
		t.Fatalf("bounds = %v, want the 64x64 canvas", bounds)
	}
	red, _, _, _ := frame.At(0, 0).RGBA()
	if red > 0x8000 {
		t.Errorf("canvas origin = %v, want the first frame black", frame.At(0, 0))
	}
	red, _, _, _ = frame.At(40, 40).RGBA()
	if red <= 0x8000 {
		t.Errorf("offset frame = %v, want the second frame white", frame.At(40, 40))
	}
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
