package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"nsfw_sherlock/config"

	"github.com/gofiber/fiber/v3"
)

func urlApp(t *testing.T, allowPrivate bool) *fiber.App {
	t.Helper()
	return NewApp(
		config.Config{MaxImageBytes: 1 << 20, BatchMaxImages: 4, URLAllowPrivate: allowPrivate},
		&fakeAnalyzer{analysis: annotatedAnalysis()},
		func(_ context.Context, _ []byte) (bool, error) { return false, nil },
		testLogger(),
	)
}

func imageServer(t *testing.T, body []byte) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestPicCheckReadsAnImageURL(t *testing.T) {
	server := imageServer(t, []byte("image"))
	app := urlApp(t, true)
	body, _ := json.Marshal(map[string]any{"url": server.URL + "/pic.png"})
	status, data := doRequest(t, app, http.MethodPost, "/pic/check", string(body))
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", status, data)
	}
	if fields := decodeJSON(t, data); fields["status"] != "ok" {
		t.Errorf("status field = %v, want ok", fields["status"])
	}
}

func TestPicAnalyzeReadsAnImageURL(t *testing.T) {
	server := imageServer(t, []byte("image"))
	app := urlApp(t, true)
	body, _ := json.Marshal(map[string]any{"url": server.URL + "/pic.png", "sensitivity": 1.5})
	status, data := doRequest(t, app, http.MethodPost, "/pic/analyze", string(body))
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", status, data)
	}
	fields := decodeJSON(t, data)
	if fields["verdict"] != "explicit" {
		t.Errorf("verdict = %v, want explicit", fields["verdict"])
	}
}

func TestPicCheckBlocksPrivateURLsByDefault(t *testing.T) {
	server := imageServer(t, []byte("image"))
	app := urlApp(t, false)
	body, _ := json.Marshal(map[string]any{"url": server.URL + "/pic.png"})
	status, data := doRequest(t, app, http.MethodPost, "/pic/check", string(body))
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body: %s", status, data)
	}
	if fields := decodeJSON(t, data); fields["hasError"] != true {
		t.Errorf("body = %s, want an error", data)
	}
}

func TestPicCheckRejectsBothInputs(t *testing.T) {
	app := urlApp(t, true)
	body := `{"base64":"` + base64.StdEncoding.EncodeToString([]byte("image")) +
		`","url":"https://example.com/pic.png"}`
	status, data := doRequest(t, app, http.MethodPost, "/pic/check", body)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body: %s", status, data)
	}
}

func TestBatchAcceptsMixedInputs(t *testing.T) {
	server := imageServer(t, []byte("image"))
	app := urlApp(t, true)
	body := `{"images":[{"url":"` + server.URL + `"},{"base64":"` +
		base64.StdEncoding.EncodeToString([]byte("image")) + `"}]}`
	status, data := doRequest(t, app, http.MethodPost, "/pic/batch", body)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", status, data)
	}
	fields := decodeJSON(t, data)
	results, ok := fields["results"].([]any)
	if !ok || len(results) != 2 {
		t.Fatalf("results = %v, want 2", fields["results"])
	}
}

func TestBatchReportsURLFailuresPerItem(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("image"))
	}))
	defer server.Close()
	app := urlApp(t, true)
	body := `{"images":[{"url":"` + server.URL + `"},{"url":"` + server.URL + `/missing"}]}`
	status, data := doRequest(t, app, http.MethodPost, "/pic/batch", body)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", status, data)
	}
	fields := decodeJSON(t, data)
	results, ok := fields["results"].([]any)
	if !ok || len(results) != 2 {
		t.Fatalf("results = %v", fields["results"])
	}
	second, ok := results[1].(map[string]any)
	if !ok || second["hasError"] != true {
		t.Errorf("second result = %v, want an error", results[1])
	}
}

func TestBatchJobReadsImageURLs(t *testing.T) {
	server := imageServer(t, []byte("image"))
	app := NewApp(
		config.Config{MaxImageBytes: 1 << 20, BatchMaxImages: 4, URLAllowPrivate: true},
		&fakeAnalyzer{analysis: annotatedAnalysis()},
		nil,
		testLogger(),
	)
	body := `{"images":[{"url":"` + server.URL + `"}]}`
	status, data := doRequest(t, app, http.MethodPost, "/jobs", body)
	if status != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; body: %s", status, data)
	}
	fields := decodeJSON(t, data)
	job, ok := fields["job"].(map[string]any)
	if !ok {
		t.Fatalf("job = %v", fields["job"])
	}
	id, _ := job["id"].(string)
	if id == "" {
		t.Fatal("job id is empty")
	}
	var finished map[string]any
	for range 50 {
		status, data = doRequest(t, app, http.MethodGet, "/jobs/"+id, "")
		if status != http.StatusOK {
			t.Fatalf("get job status = %d; body: %s", status, data)
		}
		finished = decodeJSON(t, data)
		view, _ := finished["job"].(map[string]any)
		if view["state"] == "done" || view["state"] == "failed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	view, _ := finished["job"].(map[string]any)
	if view["state"] != "done" {
		t.Fatalf("job = %v, want done", finished)
	}
}
