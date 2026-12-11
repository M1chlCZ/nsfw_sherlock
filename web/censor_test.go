package web

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"io"
	"maps"
	"net/http"
	"testing"
	"time"

	"nsfw_sherlock/config"
	"nsfw_sherlock/engine"

	"github.com/gofiber/fiber/v3"
)

func censorBody(t *testing.T, payload string, extra map[string]any) string {
	t.Helper()
	body := map[string]any{"base64": payload}
	maps.Copy(body, extra)
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("encode request: %v", err)
	}
	return string(raw)
}

func censorApp(t *testing.T, analysis engine.Analysis) *fiber.App {
	t.Helper()
	return NewApp(
		config.Config{MaxImageBytes: 1 << 20},
		&fakeAnalyzer{analysis: analysis},
		nil,
		testLogger(),
	)
}

func sendCensor(t *testing.T, app *fiber.App, body string) (*http.Response, []byte) {
	t.Helper()
	response, err := app.Test(
		newJSONRequest(http.MethodPost, "/pic/censor", body),
		fiber.TestConfig{Timeout: 5 * time.Second},
	)
	if err != nil {
		t.Fatalf("censor: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read censor response: %v", err)
	}
	return response, data
}

func decodeCensored(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode censored image: %v", err)
	}
	return img
}

func rgbaAt(img image.Image, x, y int) color.RGBA {
	return color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
}

func isBlack(pixel color.Color) bool {
	red, green, blue, alpha := pixel.RGBA()
	return red == 0 && green == 0 && blue == 0 && alpha == 0xffff
}

func TestCensorRedactsDetectedRegion(t *testing.T) {
	app := censorApp(t, annotatedAnalysis())
	payload := base64.StdEncoding.EncodeToString(testImage(t, 200, 100))
	response, data := sendCensor(t, app, censorBody(t, payload, map[string]any{
		"mode":    "black",
		"padding": 0,
	}))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", response.StatusCode, data)
	}
	if contentType := response.Header.Get("Content-Type"); contentType != "image/png" {
		t.Errorf("content type = %q, want image/png", contentType)
	}
	if verdict := response.Header.Get("X-Nsfw-Verdict"); verdict != engine.VerdictExplicit {
		t.Errorf("verdict header = %q, want %q", verdict, engine.VerdictExplicit)
	}
	if detections := response.Header.Get("X-Nsfw-Detections"); detections != "1" {
		t.Errorf("detections header = %q, want 1", detections)
	}
	if cache := response.Header.Get("Cache-Control"); cache != "no-store" {
		t.Errorf("cache control = %q, want no-store", cache)
	}
	img := decodeCensored(t, data)
	if pixel := img.At(80, 40); !isBlack(pixel) {
		t.Errorf("box center = %v, want black", pixel)
	}
	source := decodeCensored(t, testImage(t, 200, 100))
	if pixel := img.At(5, 5); pixel != source.At(5, 5) {
		t.Errorf("outside = %v, want %v", pixel, source.At(5, 5))
	}
}

func TestCensorAutoRedactsExplicitFrameWithoutDetections(t *testing.T) {
	app := censorApp(t, engine.Analysis{Verdict: engine.VerdictExplicit})
	payload := base64.StdEncoding.EncodeToString(testImage(t, 100, 100))
	response, data := sendCensor(t, app, censorBody(t, payload, map[string]any{
		"mode": "black",
	}))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", response.StatusCode, data)
	}
	img := decodeCensored(t, data)
	if pixel := img.At(0, 0); !isBlack(pixel) {
		t.Errorf("corner = %v, want black", pixel)
	}
	if detections := response.Header.Get("X-Nsfw-Detections"); detections != "0" {
		t.Errorf("detections header = %q, want 0", detections)
	}
}

func TestCensorAutoLeavesSfwWithoutDetections(t *testing.T) {
	app := censorApp(t, engine.Analysis{Verdict: engine.VerdictSFW})
	payload := base64.StdEncoding.EncodeToString(testImage(t, 64, 64))
	response, data := sendCensor(t, app, censorBody(t, payload, nil))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", response.StatusCode, data)
	}
	img := decodeCensored(t, data)
	source := decodeCensored(t, testImage(t, 64, 64))
	if pixel := img.At(10, 10); pixel != source.At(10, 10) {
		t.Errorf("pixel = %v, want %v", pixel, source.At(10, 10))
	}
}

func TestCensorScopeDetectionsLeavesExplicitWithoutDetections(t *testing.T) {
	app := censorApp(t, engine.Analysis{Verdict: engine.VerdictExplicit})
	payload := base64.StdEncoding.EncodeToString(testImage(t, 64, 64))
	response, data := sendCensor(t, app, censorBody(t, payload, map[string]any{
		"scope": "detections",
	}))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", response.StatusCode, data)
	}
	img := decodeCensored(t, data)
	source := decodeCensored(t, testImage(t, 64, 64))
	if pixel := img.At(10, 10); pixel != source.At(10, 10) {
		t.Errorf("pixel = %v, want %v", pixel, source.At(10, 10))
	}
}

func TestCensorScopeImageRedactsSfw(t *testing.T) {
	app := censorApp(t, engine.Analysis{Verdict: engine.VerdictSFW})
	payload := base64.StdEncoding.EncodeToString(testImage(t, 64, 64))
	response, data := sendCensor(t, app, censorBody(t, payload, map[string]any{
		"scope": "image",
		"mode":  "black",
	}))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", response.StatusCode, data)
	}
	img := decodeCensored(t, data)
	if pixel := img.At(63, 63); !isBlack(pixel) {
		t.Errorf("corner = %v, want black", pixel)
	}
}

func censorGIF(t *testing.T) []byte {
	t.Helper()
	palette := color.Palette{
		color.RGBA{R: 255, G: 255, B: 255, A: 255},
		color.RGBA{R: 255, G: 0, B: 0, A: 255},
	}
	first := image.NewPaletted(image.Rect(0, 0, 64, 64), palette)
	second := image.NewPaletted(image.Rect(0, 0, 64, 64), palette)
	for index := range first.Pix {
		first.Pix[index] = 0
		second.Pix[index] = 1
	}
	var buffer bytes.Buffer
	if err := gif.EncodeAll(&buffer, &gif.GIF{
		Image: []*image.Paletted{first, second},
		Delay: []int{0, 0},
	}); err != nil {
		t.Fatalf("encode GIF: %v", err)
	}
	return buffer.Bytes()
}

func offsetCensorGIF(t *testing.T) []byte {
	t.Helper()
	palette := color.Palette{
		color.RGBA{R: 0, G: 0, B: 0, A: 255},
		color.RGBA{R: 255, G: 255, B: 255, A: 255},
	}
	first := image.NewPaletted(image.Rect(0, 0, 64, 64), palette)
	second := image.NewPaletted(image.Rect(32, 32, 48, 48), palette)
	for index := range second.Pix {
		second.Pix[index] = 1
	}
	var buffer bytes.Buffer
	if err := gif.EncodeAll(&buffer, &gif.GIF{
		Image:    []*image.Paletted{first, second},
		Delay:    []int{0, 0},
		Disposal: []byte{gif.DisposalNone, gif.DisposalNone},
		Config:   image.Config{ColorModel: palette, Width: 64, Height: 64},
	}); err != nil {
		t.Fatalf("encode GIF: %v", err)
	}
	return buffer.Bytes()
}

func TestCensorRedactsTheWorstGIFrame(t *testing.T) {
	analysis := engine.Analysis{
		Verdict: engine.VerdictExplicit,
		Frame:   2,
		Detections: []engine.Detection{{
			Label: "TEST",
			Score: 1,
			Box:   engine.Box{X: 32, Y: 32, W: 16, H: 16},
		}},
	}
	app := censorApp(t, analysis)
	payload := base64.StdEncoding.EncodeToString(censorGIF(t))
	response, data := sendCensor(t, app, censorBody(t, payload, map[string]any{
		"mode":    "black",
		"padding": 0,
	}))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", response.StatusCode, data)
	}
	img := decodeCensored(t, data)
	if bounds := img.Bounds(); bounds.Dx() != 64 || bounds.Dy() != 64 {
		t.Fatalf("bounds = %v, want 64x64", bounds)
	}
	if pixel := img.At(40, 40); !isBlack(pixel) {
		t.Errorf("box center = %v, want black", pixel)
	}
	if pixel := rgbaAt(img, 5, 5); pixel != (color.RGBA{R: 255, G: 0, B: 0, A: 255}) {
		t.Errorf("outside = %v, want the second frame red", pixel)
	}
}

func TestCensorRedactsOffsetGIFrame(t *testing.T) {
	analysis := engine.Analysis{
		Verdict: engine.VerdictExplicit,
		Frame:   2,
		Detections: []engine.Detection{{
			Label: "TEST",
			Score: 1,
			Box:   engine.Box{X: 32, Y: 32, W: 8, H: 8},
		}},
	}
	app := censorApp(t, analysis)
	payload := base64.StdEncoding.EncodeToString(offsetCensorGIF(t))
	response, data := sendCensor(t, app, censorBody(t, payload, map[string]any{
		"mode":    "black",
		"padding": 0,
	}))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", response.StatusCode, data)
	}
	img := decodeCensored(t, data)
	if bounds := img.Bounds(); bounds.Dx() != 64 || bounds.Dy() != 64 {
		t.Fatalf("bounds = %v, want the 64x64 canvas", bounds)
	}
	if pixel := img.At(34, 34); !isBlack(pixel) {
		t.Errorf("box center = %v, want black", pixel)
	}
	if pixel := rgbaAt(img, 44, 44); pixel != (color.RGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Errorf("offset frame = %v, want the white patch", pixel)
	}
	if pixel := rgbaAt(img, 0, 0); pixel != (color.RGBA{R: 0, G: 0, B: 0, A: 255}) {
		t.Errorf("canvas origin = %v, want the first frame black", pixel)
	}
}

func TestCensorRequiresAPIKeyWhenConfigured(t *testing.T) {
	app := NewApp(
		config.Config{MaxImageBytes: 1 << 20, APIKeys: []string{"secret"}},
		&fakeAnalyzer{analysis: annotatedAnalysis()},
		nil,
		testLogger(),
	)
	payload := base64.StdEncoding.EncodeToString(testImage(t, 64, 64))
	status, data := doRequest(t, app, http.MethodPost, "/pic/censor", censorBody(t, payload, nil))
	if status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401; body: %s", status, data)
	}
}

func TestCensorMapsFrameTooLargeTo413(t *testing.T) {
	app := NewApp(
		config.Config{MaxImageBytes: 1 << 20, MaxImagePixels: 10},
		&fakeAnalyzer{analysis: annotatedAnalysis()},
		nil,
		testLogger(),
	)
	payload := base64.StdEncoding.EncodeToString(testImage(t, 64, 64))
	status, data := doRequest(t, app, http.MethodPost, "/pic/censor", censorBody(t, payload, nil))
	if status != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413; body: %s", status, data)
	}
}

func TestCensorHonoursMaxWidthAndJPEG(t *testing.T) {
	app := censorApp(t, annotatedAnalysis())
	payload := base64.StdEncoding.EncodeToString(testImage(t, 400, 200))
	response, data := sendCensor(t, app, censorBody(t, payload, map[string]any{
		"maxWidth": 320,
		"format":   "jpeg",
	}))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", response.StatusCode, data)
	}
	if contentType := response.Header.Get("Content-Type"); contentType != "image/jpeg" {
		t.Errorf("content type = %q, want image/jpeg", contentType)
	}
	img := decodeCensored(t, data)
	if bounds := img.Bounds(); bounds.Dx() != 320 || bounds.Dy() != 160 {
		t.Errorf("bounds = %v, want 320x160", bounds)
	}
}

func TestCensorRejectsBadOptions(t *testing.T) {
	app := censorApp(t, annotatedAnalysis())
	payload := base64.StdEncoding.EncodeToString(testImage(t, 64, 64))
	cases := map[string]string{
		"mode":     censorBody(t, payload, map[string]any{"mode": "gif"}),
		"scope":    censorBody(t, payload, map[string]any{"scope": "regions"}),
		"strength": censorBody(t, payload, map[string]any{"strength": 0}),
		"too strong": censorBody(t, payload, map[string]any{
			"strength": 101,
		}),
		"negative padding": censorBody(t, payload, map[string]any{"padding": -1}),
		"large padding":    censorBody(t, payload, map[string]any{"padding": 51}),
		"small width":      censorBody(t, payload, map[string]any{"maxWidth": 10}),
		"large width":      censorBody(t, payload, map[string]any{"maxWidth": 9000}),
		"format":           censorBody(t, payload, map[string]any{"format": "gif"}),
		"no image":         `{"mode":"black"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			status, data := doRequest(t, app, http.MethodPost, "/pic/censor", body)
			if status != http.StatusBadRequest {
				t.Errorf("status = %d, want 400; body: %s", status, data)
			}
		})
	}
}
