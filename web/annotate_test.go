package web

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"nsfw_sherlock/config"
	"nsfw_sherlock/engine"

	"github.com/gofiber/fiber/v3"
)

func testImage(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatalf("encode test image: %v", err)
	}
	return buffer.Bytes()
}

func annotatedAnalysis() engine.Analysis {
	return engine.Analysis{
		Verdict: engine.VerdictExplicit,
		NSFW:    0.91,
		Detections: []engine.Detection{{
			Label: "EXPOSED",
			Score: 0.91,
			Box:   engine.Box{X: 50, Y: 20, W: 60, H: 40},
		}},
	}
}

func annotateApp(t *testing.T, allowPrivate bool) *fiber.App {
	t.Helper()
	cfg := config.Config{MaxImageBytes: 1 << 20, BatchMaxImages: 4, URLAllowPrivate: allowPrivate}
	return NewApp(cfg, &fakeAnalyzer{analysis: annotatedAnalysis()}, nil, testLogger())
}

func TestAnnotateReturnsPNGWithEvidence(t *testing.T) {
	app := annotateApp(t, false)
	payload := base64.StdEncoding.EncodeToString(testImage(t, 200, 100))
	body, _ := json.Marshal(map[string]any{"base64": payload})
	req := newJSONRequest(http.MethodPost, "/pic/annotate", string(body))
	status, data, err := send(app, req)
	if err != nil {
		t.Fatalf("annotate: %v", err)
	}
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", status, data)
	}
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode annotated image: %v", err)
	}
	if format != "png" {
		t.Errorf("format = %q, want png", format)
	}
	if img.Bounds().Dx() != 200 || img.Bounds().Dy() != 100 {
		t.Errorf("bounds = %v, want 200x100", img.Bounds())
	}
}

func TestAnnotateHonoursMaxWidthAndJPEG(t *testing.T) {
	app := annotateApp(t, false)
	payload := base64.StdEncoding.EncodeToString(testImage(t, 400, 200))
	body, _ := json.Marshal(map[string]any{
		"base64":   payload,
		"maxWidth": 320,
		"format":   "jpeg",
	})
	request := newJSONRequest(http.MethodPost, "/pic/annotate", string(body))
	status, data, err := send(app, request)
	if err != nil {
		t.Fatalf("annotate: %v", err)
	}
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", status, data)
	}
	if len(data) < 3 || data[0] != 0xFF || data[1] != 0xD8 {
		t.Fatalf("response is not a JPEG: %x", data[:min(len(data), 3)])
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode jpeg: %v", err)
	}
	if img.Bounds().Dx() != 320 || img.Bounds().Dy() != 160 {
		t.Errorf("bounds = %v, want 320x160", img.Bounds())
	}
}

func TestAnnotateReportsTheTriggeringScore(t *testing.T) {
	analysis := engine.Analysis{
		Verdict: engine.VerdictSuggestive,
		NSFW:    0.01,
		Reasons: []engine.Reason{{
			Rule: engine.RuleLabel, Label: "sexy", Score: 0.7,
			Threshold: 0.5, Verdict: engine.VerdictSuggestive,
		}},
	}
	app := NewApp(
		config.Config{MaxImageBytes: 1 << 20},
		&fakeAnalyzer{analysis: analysis},
		nil,
		testLogger(),
	)
	payload := base64.StdEncoding.EncodeToString(testImage(t, 64, 64))
	body, _ := json.Marshal(map[string]any{"base64": payload})
	request := newJSONRequest(http.MethodPost, "/pic/annotate", string(body))
	response, err := app.Test(request, fiber.TestConfig{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("annotate: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
	if got := response.Header.Get("X-Nsfw-Score"); got != "0.700" {
		t.Errorf("X-NSFW-Score = %q, want 0.700", got)
	}
}

func TestAnnotateReadsImageURLs(t *testing.T) {
	imageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(testImage(t, 64, 64))
	}))
	defer imageServer.Close()
	app := annotateApp(t, true)
	body, _ := json.Marshal(map[string]any{"url": imageServer.URL})
	request := newJSONRequest(http.MethodPost, "/pic/annotate", string(body))
	status, data, err := send(app, request)
	if err != nil {
		t.Fatalf("annotate: %v", err)
	}
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", status, data)
	}
}

func TestAnnotateRejectsBadOptions(t *testing.T) {
	app := annotateApp(t, false)
	payload := base64.StdEncoding.EncodeToString(testImage(t, 64, 64))
	cases := []string{
		`{"base64":"` + payload + `","maxWidth":10}`,
		`{"base64":"` + payload + `","maxWidth":9000}`,
		`{"base64":"` + payload + `","format":"gif"}`,
		`{"maxWidth":1280}`,
		`{"base64":"` + payload + `","url":"https://example.com/a.jpg"}`,
	}
	for _, body := range cases {
		status, data := doRequest(t, app, http.MethodPost, "/pic/annotate", body)
		if status != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400; body: %s", body, status, data)
		}
	}
}

func TestAnalyzeIncludesReasons(t *testing.T) {
	analysis := annotatedAnalysis()
	analysis.Reasons = []engine.Reason{{
		Rule: engine.RuleLabel, Label: "porn", Score: 0.9, Threshold: 0.5, Verdict: engine.VerdictExplicit,
	}}
	app := testApp(t, &fakeAnalyzer{analysis: analysis}, func(context.Context, []byte) (bool, error) {
		return false, nil
	})
	payload := base64.StdEncoding.EncodeToString(testImage(t, 32, 32))
	status, body := postPic(t, app, "/pic/analyze", payload, "")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", status, body)
	}
	fields := decodeJSON(t, body)
	reasons, ok := fields["reasons"].([]any)
	if !ok || len(reasons) != 1 {
		t.Fatalf("reasons = %v, want one reason", fields["reasons"])
	}
	reason, ok := reasons[0].(map[string]any)
	if !ok || reason["label"] != "porn" || reason["threshold"] != 0.5 {
		t.Errorf("reason = %v", reasons[0])
	}
}
