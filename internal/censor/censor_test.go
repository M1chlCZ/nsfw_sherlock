package censor

import (
	"image"
	"image/color"
	"math"
	"testing"

	"nsfw_sherlock/engine"
)

func solidImage(width, height int, fill color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetRGBA(x, y, fill)
		}
	}
	return img
}

func gradientImage(width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(x * 255 / max(width-1, 1)),
				G: uint8(y * 255 / max(height-1, 1)),
				B: uint8((x + y) % 256),
				A: 255,
			})
		}
	}
	return img
}

func box(x, y, w, h float32) engine.Detection {
	return engine.Detection{Label: "TEST", Score: 1, Box: engine.Box{X: x, Y: y, W: w, H: h}}
}

func channelVariance(img *image.RGBA, rect image.Rectangle) float64 {
	var sum, squares float64
	count := 0
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			value := float64(img.RGBAAt(x, y).R)
			sum += value
			squares += value * value
			count++
		}
	}
	if count == 0 {
		return 0
	}
	mean := sum / float64(count)
	return squares/float64(count) - mean*mean
}

func TestRenderBlackFillsTheBox(t *testing.T) {
	src := solidImage(100, 100, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	got := Render(src, []engine.Detection{box(10, 10, 40, 40)}, Options{Mode: "black", Padding: 0})
	if got == nil {
		t.Fatal("Render returned nil")
	}
	if got.Bounds().Dx() != 100 || got.Bounds().Dy() != 100 {
		t.Fatalf("bounds = %v, want 100x100", got.Bounds())
	}
	if pixel := got.RGBAAt(30, 30); pixel != (color.RGBA{R: 0, G: 0, B: 0, A: 255}) {
		t.Errorf("center = %v, want opaque black", pixel)
	}
	if pixel := got.RGBAAt(90, 90); pixel != (color.RGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Errorf("outside = %v, want white", pixel)
	}
	if pixel := src.RGBAAt(30, 30); pixel != (color.RGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Errorf("source pixel = %v, want the source untouched", pixel)
	}
}

func TestRenderPixelatesBlocks(t *testing.T) {
	src := gradientImage(64, 64)
	got := Render(src, []engine.Detection{box(0, 0, 32, 32)}, Options{
		Mode:     "pixelate",
		Strength: 50,
		Padding:  0,
	})
	if got == nil {
		t.Fatal("Render returned nil")
	}
	first := got.RGBAAt(0, 0)
	for y := 1; y < 17; y++ {
		for x := 1; x < 17; x++ {
			if pixel := got.RGBAAt(x, y); pixel != first {
				t.Fatalf("pixel (%d,%d) = %v, want the block color %v", x, y, pixel, first)
			}
		}
	}
	if outside := got.RGBAAt(40, 40); outside != src.RGBAAt(40, 40) {
		t.Errorf("outside = %v, want %v", outside, src.RGBAAt(40, 40))
	}
}

func TestRenderBlursTheRegion(t *testing.T) {
	src := gradientImage(64, 64)
	rect := image.Rect(16, 16, 48, 48)
	before := channelVariance(src, rect)
	got := Render(src, []engine.Detection{box(16, 16, 32, 32)}, Options{
		Mode:     "blur",
		Strength: 50,
		Padding:  0,
	})
	if got == nil {
		t.Fatal("Render returned nil")
	}
	after := channelVariance(got, rect)
	if after >= before {
		t.Errorf("variance after blur = %f, want below %f", after, before)
	}
	if outside := got.RGBAAt(0, 0); outside != src.RGBAAt(0, 0) {
		t.Errorf("outside = %v, want %v", outside, src.RGBAAt(0, 0))
	}
}

func TestRenderHonoursMaxWidth(t *testing.T) {
	src := solidImage(400, 200, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	got := Render(src, []engine.Detection{box(50, 25, 100, 100)}, Options{
		Mode:     "black",
		Padding:  0,
		MaxWidth: 320,
	})
	if got == nil {
		t.Fatal("Render returned nil")
	}
	if got.Bounds().Dx() != 320 || got.Bounds().Dy() != 160 {
		t.Fatalf("bounds = %v, want 320x160", got.Bounds())
	}
	if pixel := got.RGBAAt(80, 60); pixel != (color.RGBA{R: 0, G: 0, B: 0, A: 255}) {
		t.Errorf("scaled box center = %v, want black", pixel)
	}
	if pixel := got.RGBAAt(10, 10); pixel != (color.RGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Errorf("outside = %v, want white", pixel)
	}
}

func TestRenderSkipsEmptyDetections(t *testing.T) {
	src := gradientImage(32, 32)
	got := Render(src, nil, Options{})
	if got == nil {
		t.Fatal("Render returned nil")
	}
	for y := range 32 {
		for x := range 32 {
			if pixel := got.RGBAAt(x, y); pixel != src.RGBAAt(x, y) {
				t.Fatalf("pixel (%d,%d) = %v, want %v", x, y, pixel, src.RGBAAt(x, y))
			}
		}
	}
}

func TestRenderDoesNotUpscaleNarrowImages(t *testing.T) {
	src := solidImage(1, 1000, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	got := Render(src, nil, Options{MaxWidth: 1280})
	if got == nil {
		t.Fatal("Render returned nil")
	}
	if bounds := got.Bounds(); bounds.Dx() != 1 || bounds.Dy() != 1000 {
		t.Fatalf("bounds = %v, want 1x1000", bounds)
	}
}

func TestRenderNarrowImageWithDetection(t *testing.T) {
	src := solidImage(1, 1000, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	got := Render(src, []engine.Detection{box(0, 0, 1, 500)}, Options{
		Mode:    "black",
		Padding: 0,
	})
	if got == nil {
		t.Fatal("Render returned nil")
	}
	if bounds := got.Bounds(); bounds.Dx() != 1 || bounds.Dy() != 1000 {
		t.Fatalf("bounds = %v, want 1x1000", bounds)
	}
	if pixel := got.RGBAAt(0, 250); pixel != (color.RGBA{R: 0, G: 0, B: 0, A: 255}) {
		t.Errorf("inside = %v, want black", pixel)
	}
	if pixel := got.RGBAAt(0, 750); pixel != (color.RGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Errorf("outside = %v, want white", pixel)
	}
}

func TestOutputSizeCapsPixels(t *testing.T) {
	width, height := outputSize(4096, 3907, 4096)
	if width > 4096 || height > 3907 {
		t.Fatalf("output = %dx%d, want no upscale", width, height)
	}
	if pixels := int64(width) * int64(height); pixels > maxOutputPixels {
		t.Fatalf("output pixels = %d, want at most %d", pixels, maxOutputPixels)
	}
	if width, height := outputSize(1, 50_000_000, 1280); int64(width)*int64(height) > maxOutputPixels {
		t.Fatalf("narrow output = %dx%d, want at most %d pixels", width, height, maxOutputPixels)
	}
	if width, height := outputSize(400, 200, 320); width != 320 || height != 160 {
		t.Fatalf("scaled output = %dx%d, want 320x160", width, height)
	}
}

func TestRenderClampsOutOfBoundsBoxes(t *testing.T) {
	src := solidImage(64, 64, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	got := Render(src, []engine.Detection{
		box(60, 60, 40, 40),
		box(-20, -20, 40, 40),
	}, Options{Mode: "black", Padding: 0})
	if got == nil {
		t.Fatal("Render returned nil")
	}
	if pixel := got.RGBAAt(63, 63); pixel != (color.RGBA{R: 0, G: 0, B: 0, A: 255}) {
		t.Errorf("bottom-right = %v, want black", pixel)
	}
	if pixel := got.RGBAAt(0, 0); pixel != (color.RGBA{R: 0, G: 0, B: 0, A: 255}) {
		t.Errorf("top-left = %v, want black", pixel)
	}
	if pixel := got.RGBAAt(32, 32); pixel != (color.RGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Errorf("middle = %v, want white", pixel)
	}
}

func TestRenderWholeFrameBox(t *testing.T) {
	src := gradientImage(100, 100)
	for _, mode := range []string{"blur", "pixelate"} {
		got := Render(src, []engine.Detection{box(0, 0, 100, 100)}, Options{
			Mode:     mode,
			Strength: 100,
			Padding:  10,
		})
		if got == nil {
			t.Fatalf("%s: Render returned nil", mode)
		}
		if got.Bounds().Dx() != 100 || got.Bounds().Dy() != 100 {
			t.Fatalf("%s: bounds = %v, want 100x100", mode, got.Bounds())
		}
	}
}

func TestRenderPaddingExpandsTheBox(t *testing.T) {
	src := solidImage(100, 100, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	got := Render(src, []engine.Detection{box(40, 40, 20, 20)}, Options{
		Mode:    "black",
		Padding: 50,
	})
	if got == nil {
		t.Fatal("Render returned nil")
	}
	if pixel := got.RGBAAt(35, 35); pixel != (color.RGBA{R: 0, G: 0, B: 0, A: 255}) {
		t.Errorf("padded corner = %v, want black", pixel)
	}
	if pixel := got.RGBAAt(80, 80); pixel != (color.RGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Errorf("outside = %v, want white", pixel)
	}
}

func TestRenderNil(t *testing.T) {
	if got := Render(nil, []engine.Detection{box(0, 0, 10, 10)}, Options{}); got != nil {
		t.Fatalf("Render(nil) = %v, want nil", got)
	}
}

func TestRenderStrengthFormula(t *testing.T) {
	for strength, want := range map[int]float64{
		1:   2,
		50:  16,
		100: 32,
	} {
		if got := blurRadius(strength); got != int(want) {
			t.Errorf("blurRadius(%d) = %d, want %d", strength, got, int(want))
		}
	}
	for strength, want := range map[int]int{
		1:   4,
		50:  17,
		100: 32,
	} {
		if got := pixelBlock(strength); got != want {
			t.Errorf("pixelBlock(%d) = %d, want %d", strength, got, want)
		}
	}
}

func TestRenderBlurMatchesNoise(t *testing.T) {
	src := gradientImage(64, 64)
	got := Render(src, []engine.Detection{box(20, 20, 24, 24)}, Options{
		Mode:     "blur",
		Strength: 1,
		Padding:  0,
	})
	if got == nil {
		t.Fatal("Render returned nil")
	}
	if math.IsNaN(channelVariance(got, image.Rect(20, 20, 44, 44))) {
		t.Fatal("variance is NaN")
	}
}
