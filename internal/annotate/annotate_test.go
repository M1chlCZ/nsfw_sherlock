package annotate

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"nsfw_sherlock/engine"
)

func solidImage(width, height int, fill color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.Set(x, y, fill)
		}
	}
	return img
}

func TestRenderDrawsTheBadgeAndBox(t *testing.T) {
	src := solidImage(200, 100, color.White)
	analysis := engine.Analysis{
		Verdict: engine.VerdictExplicit,
		NSFW:    0.9,
		Detections: []engine.Detection{{
			Label: "EXPOSED",
			Score: 0.91,
			Box:   engine.Box{X: 100, Y: 50, W: 50, H: 40},
		}},
	}
	dst := Render(src, analysis, Options{})
	if dst.Bounds().Dx() != 200 || dst.Bounds().Dy() != 100 {
		t.Fatalf("bounds = %v, want 200x100", dst.Bounds())
	}
	if got := dst.RGBAAt(20, 20); got != colorExplicit {
		t.Errorf("badge pixel = %v, want %v", got, colorExplicit)
	}
	if got := dst.RGBAAt(100, 50); got != colorExplicit {
		t.Errorf("box border pixel = %v, want %v", got, colorExplicit)
	}
	inside := dst.RGBAAt(120, 70)
	if inside == (color.RGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Errorf("box fill = %v, want a tinted pixel", inside)
	}
	if white := dst.RGBAAt(10, 90); white != (color.RGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Errorf("outside pixel = %v, want white", white)
	}
}

func TestRenderScalesBoxes(t *testing.T) {
	src := solidImage(400, 200, color.White)
	analysis := engine.Analysis{
		Verdict: engine.VerdictSuggestive,
		Detections: []engine.Detection{{
			Label: "COVERED",
			Score: 0.7,
			Box:   engine.Box{X: 200, Y: 100, W: 100, H: 50},
		}},
	}
	dst := Render(src, analysis, Options{MaxWidth: 100})
	if dst.Bounds().Dx() != 100 || dst.Bounds().Dy() != 50 {
		t.Fatalf("bounds = %v, want 100x50", dst.Bounds())
	}
	if got := dst.RGBAAt(50, 25); got != colorSuggestive {
		t.Errorf("scaled border = %v, want %v", got, colorSuggestive)
	}
}

func TestRenderSafeVerdict(t *testing.T) {
	dst := Render(solidImage(120, 80, color.White), engine.Analysis{Verdict: engine.VerdictSFW}, Options{})
	if got := dst.RGBAAt(20, 20); got != colorSFW {
		t.Errorf("badge pixel = %v, want %v", got, colorSFW)
	}
}

func TestRenderNilAndEmpty(t *testing.T) {
	if Render(nil, engine.Analysis{}, Options{}) != nil {
		t.Error("Render(nil) != nil")
	}
	if Render(image.NewRGBA(image.Rect(0, 0, 0, 0)), engine.Analysis{}, Options{}) != nil {
		t.Error("Render(empty) != nil")
	}
	dst := Render(solidImage(50, 50, color.White), engine.Analysis{Verdict: engine.VerdictExplicit}, Options{})
	if dst == nil {
		t.Fatal("Render without detections = nil")
	}
}

func TestRenderClampsLabelsAtTheEdge(t *testing.T) {
	src := solidImage(120, 80, color.White)
	analysis := engine.Analysis{
		Verdict: engine.VerdictExplicit,
		Detections: []engine.Detection{{
			Label: strings.Repeat("very-long-detector-class-name-", 3),
			Score: 0.99,
			Box:   engine.Box{X: 110, Y: 2, W: 10, H: 10},
		}},
	}
	dst := Render(src, analysis, Options{})
	if dst == nil {
		t.Fatal("Render = nil")
	}
	if dst.Bounds() != image.Rect(0, 0, 120, 80) {
		t.Errorf("bounds = %v", dst.Bounds())
	}
}

func TestEncodeFormats(t *testing.T) {
	src := solidImage(32, 32, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	encoded, err := Encode(src, "jpeg")
	if err != nil {
		t.Fatalf("Encode jpeg: %v", err)
	}
	if len(encoded) < 3 || encoded[0] != 0xFF || encoded[1] != 0xD8 || encoded[2] != 0xFF {
		t.Errorf("jpeg does not start with FFD8FF: %x", encoded[:3])
	}
	encoded, err = EncodeWith(src, "png", 0)
	if err != nil {
		t.Fatalf("Encode png: %v", err)
	}
	if !bytes.HasPrefix(encoded, []byte{0x89, 'P', 'N', 'G'}) {
		t.Errorf("png header = %x", encoded[:4])
	}
	if _, err := png.Decode(bytes.NewReader(encoded)); err != nil {
		t.Errorf("png does not decode: %v", err)
	}
}
