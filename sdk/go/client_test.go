package nsfwsherlock

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func newTestClient(t *testing.T, handler http.HandlerFunc, opts ...Option) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	options := []Option{WithHTTPClient(server.Client()), WithRetries(0)}
	options = append(options, opts...)
	return NewClient(server.URL, options...)
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func TestCheckSendsURLAndAPIKey(t *testing.T) {
	var got map[string]any
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/pic/check" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Header.Get("X-Api-Key") != "secret" {
			t.Errorf("api key = %q", r.Header.Get("X-Api-Key"))
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode body: %v", err)
		}
		writeJSON(w, map[string]any{
			"status": "ok", "message": "success", "nsfwPic": true, "nsfwText": false,
		})
	}, WithAPIKey("secret"))

	result, err := client.Check(
		context.Background(),
		FromURL("https://example.com/a.jpg"),
		WithSensitivity(1.5),
		WithPolicy("strict"),
	)
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if !result.NSFWPic || result.NSFWText {
		t.Fatalf("result = %+v", result)
	}
	want := map[string]any{
		"url":         "https://example.com/a.jpg",
		"sensitivity": 1.5,
		"policy":      "strict",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("body = %#v, want %#v", got, want)
	}
}

func TestAnalyzeParsesReasons(t *testing.T) {
	var got map[string]any
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode body: %v", err)
		}
		writeJSON(w, map[string]any{
			"verdict": "explicit",
			"nsfw":    0.91,
			"policy":  "strict",
			"labels": map[string]any{
				"drawings": 0.0, "hentai": 0.0, "neutral": 0.1, "porn": 0.91, "sexy": 0.2,
			},
			"detections": []any{
				map[string]any{
					"label": "EXPOSED", "score": 0.9,
					"box": map[string]any{"x": 1, "y": 2, "w": 3, "h": 4},
				},
			},
			"reasons": []any{
				map[string]any{
					"rule": "label", "label": "porn", "score": 0.91,
					"threshold": 0.5, "verdict": "explicit",
				},
			},
			"elapsedMs": 42,
		})
	})

	image := FromBytes([]byte{1, 2, 3})
	image.Filename = "a.jpg"
	analysis, err := client.Analyze(context.Background(), image, WithPolicy("strict"))
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if analysis.Verdict != "explicit" || len(analysis.Reasons) != 1 {
		t.Fatalf("analysis = %+v", analysis)
	}
	if analysis.Reasons[0].Rule != "label" || analysis.Reasons[0].Threshold != 0.5 {
		t.Fatalf("reason = %+v", analysis.Reasons[0])
	}
	if analysis.Models != nil {
		t.Fatalf("models = %+v, want nil", analysis.Models)
	}
	if got["base64"] != "AQID" || got["filename"] != "a.jpg" || got["policy"] != "strict" {
		t.Fatalf("body = %#v", got)
	}
}

func TestUploadSendsRawBytesAndQuery(t *testing.T) {
	var body []byte
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/pic/upload" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("sensitivity") != "2" || r.URL.Query().Get("policy") != "lenient" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		body, _ = io.ReadAll(r.Body)
		writeJSON(w, map[string]any{
			"status": "ok", "message": "success", "nsfwPic": false, "nsfwText": false,
		})
	})

	if _, err := client.Upload(
		context.Background(),
		[]byte{9, 8},
		WithSensitivity(2),
		WithPolicy("lenient"),
	); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}
	if !reflect.DeepEqual(body, []byte{9, 8}) {
		t.Fatalf("body = %v", body)
	}
}

func TestAnnotateReturnsBytes(t *testing.T) {
	var got map[string]any
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte{137, 80, 78, 71})
	})

	bytes, err := client.Annotate(
		context.Background(),
		FromURL("https://example.com/a.jpg"),
		WithMaxWidth(640),
		WithImageFormat("jpeg"),
	)
	if err != nil {
		t.Fatalf("Annotate() error = %v", err)
	}
	if !reflect.DeepEqual(bytes, []byte{137, 80, 78, 71}) {
		t.Fatalf("bytes = %v", bytes)
	}
	if got["maxWidth"] != float64(640) || got["format"] != "jpeg" {
		t.Fatalf("body = %#v", got)
	}
}

func TestAnnotateRejectsWidth(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("request should not reach the server")
	})
	if _, err := client.Annotate(
		context.Background(),
		FromURL("https://example.com/a.jpg"),
		WithMaxWidth(100),
	); err == nil {
		t.Fatal("Annotate() error = nil, want a width error")
	}
}

func TestCensorReturnsBytes(t *testing.T) {
	var got map[string]any
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/pic/censor" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte{137, 80, 78, 71})
	})

	bytes, err := client.Censor(
		context.Background(),
		FromURL("https://example.com/a.jpg"),
		WithCensorMode("black"),
		WithCensorScope("image"),
		WithCensorStrength(70),
		WithCensorPadding(5),
		WithMaxWidth(640),
		WithImageFormat("jpeg"),
	)
	if err != nil {
		t.Fatalf("Censor() error = %v", err)
	}
	if !reflect.DeepEqual(bytes, []byte{137, 80, 78, 71}) {
		t.Fatalf("bytes = %v", bytes)
	}
	want := map[string]any{
		"url":      "https://example.com/a.jpg",
		"mode":     "black",
		"scope":    "image",
		"strength": float64(70),
		"padding":  float64(5),
		"maxWidth": float64(640),
		"format":   "jpeg",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("body = %#v, want %#v", got, want)
	}
}

func TestCensorRejectsOptions(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("request should not reach the server")
	})
	cases := []struct {
		name string
		opts []CallOption
	}{
		{"mode", []CallOption{WithCensorMode("gif")}},
		{"scope", []CallOption{WithCensorScope("regions")}},
		{"strength low", []CallOption{WithCensorStrength(0)}},
		{"strength high", []CallOption{WithCensorStrength(101)}},
		{"padding low", []CallOption{WithCensorPadding(-1)}},
		{"padding high", []CallOption{WithCensorPadding(51)}},
		{"width low", []CallOption{WithMaxWidth(10)}},
		{"width high", []CallOption{WithMaxWidth(9000)}},
		{"format", []CallOption{WithImageFormat("gif")}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if _, err := client.Censor(
				context.Background(),
				FromURL("https://example.com/a.jpg"),
				test.opts...,
			); err == nil {
				t.Fatal("Censor() error = nil, want an error")
			}
		})
	}
}

func TestRetryOnRateLimit(t *testing.T) {
	calls := 0
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			writeJSON(w, map[string]any{"errorMessage": "slow down"})
			return
		}
		writeJSON(w, map[string]any{
			"status": "ok", "message": "success", "nsfwPic": true, "nsfwText": false,
		})
	}, WithRetries(1))

	if _, err := client.Check(context.Background(), FromURL("https://example.com/a.jpg")); err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}

func TestRateLimitErrorAfterRetries(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "soon")
		w.WriteHeader(http.StatusTooManyRequests)
		writeJSON(w, map[string]any{"errorMessage": "slow down"})
	}, WithRetries(1))

	_, err := client.Check(context.Background(), FromURL("https://example.com/a.jpg"))
	var rateLimit *RateLimitError
	if !errors.As(err, &rateLimit) {
		t.Fatalf("error = %v, want *RateLimitError", err)
	}
	if rateLimit.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status = %d", rateLimit.StatusCode)
	}
}

func TestNonJSONError(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("<html>bad gateway</html>"))
	})

	_, err := client.Check(context.Background(), FromURL("https://example.com/a.jpg"))
	var apiError *APIError
	if !errors.As(err, &apiError) {
		t.Fatalf("error = %v, want *APIError", err)
	}
	if apiError.StatusCode != http.StatusBadGateway || apiError.Message != "HTTP 502" {
		t.Fatalf("api error = %+v", apiError)
	}
}

func TestInvalidSensitivityReachesNoRequest(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("request should not reach the server")
	})
	if _, err := client.Check(
		context.Background(),
		FromURL("https://example.com/a.jpg"),
		WithSensitivity(0),
	); err == nil {
		t.Fatal("Check() error = nil, want a sensitivity error")
	}
}

func TestBatchKeepsSuccessesAndFailures(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"status":  "ok",
			"message": "success",
			"results": []any{
				map[string]any{
					"status": "ok", "message": "success", "nsfwPic": true, "nsfwText": false,
				},
				map[string]any{
					"status": "FAIL", "hasError": true, "errorMessage": "bad image",
				},
			},
		})
	})

	items, err := client.Batch(context.Background(), []Image{
		FromURL("https://example.com/a.jpg"),
		FromURL("https://example.com/b.jpg"),
	})
	if err != nil {
		t.Fatalf("Batch() error = %v", err)
	}
	if len(items) != 2 || items[0].Check == nil || items[1].Err == nil {
		t.Fatalf("items = %+v", items)
	}
	if items[1].Err.ErrorMessage != "bad image" {
		t.Fatalf("error item = %+v", items[1].Err)
	}
}

func TestBatchEmpty(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("request should not reach the server")
	})
	if _, err := client.Batch(context.Background(), nil); err == nil {
		t.Fatal("Batch() error = nil, want an empty batch error")
	}
}

func TestSubmitVideoSendsMultipart(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/jobs" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.FormValue("sensitivity") != "1.5" {
			t.Errorf("sensitivity = %q", r.FormValue("sensitivity"))
		}
		if r.FormValue("policy") != "strict" {
			t.Errorf("policy = %q", r.FormValue("policy"))
		}
		if r.FormValue("callbackUrl") != "https://example.com/hook" {
			t.Errorf("callbackUrl = %q", r.FormValue("callbackUrl"))
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Fatalf("FormFile() error = %v", err)
		}
		defer file.Close()
		if header.Filename != "clip.mp4" {
			t.Errorf("filename = %q", header.Filename)
		}
		data, _ := io.ReadAll(file)
		if !reflect.DeepEqual(data, []byte{1, 2, 3}) {
			t.Errorf("file = %v", data)
		}
		w.WriteHeader(http.StatusAccepted)
		writeJSON(w, map[string]any{
			"status": "ok", "message": "success",
			"job": map[string]any{
				"id": "j1", "kind": "video", "state": "queued",
				"createdAt": "2026-12-04T12:00:00Z",
			},
		})
	})

	job, err := client.SubmitVideo(
		context.Background(),
		[]byte{1, 2, 3},
		"clip.mp4",
		WithSensitivity(1.5),
		WithPolicy("strict"),
		WithCallbackURL("https://example.com/hook"),
	)
	if err != nil {
		t.Fatalf("SubmitVideo() error = %v", err)
	}
	if job.ID != "j1" || job.Kind != "video" {
		t.Fatalf("job = %+v", job)
	}
}

func TestGetJobAndListJobs(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jobs/j1":
			writeJSON(w, map[string]any{
				"status": "ok", "message": "success",
				"job": map[string]any{
					"id": "j1", "kind": "batch", "state": "done",
					"createdAt": "2026-12-04T12:00:00Z",
				},
			})
		case "/jobs":
			if r.URL.Query().Get("state") != "queued" || r.URL.Query().Get("limit") != "5" {
				t.Errorf("query = %q", r.URL.RawQuery)
			}
			writeJSON(w, map[string]any{
				"status": "ok", "message": "success",
				"jobs": []any{}, "counts": map[string]any{"queued": 1, "done": 2},
			})
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	job, err := client.GetJob(context.Background(), "j1")
	if err != nil || job.ID != "j1" {
		t.Fatalf("GetJob() = %+v, %v", job, err)
	}
	list, err := client.ListJobs(context.Background(), WithJobState("queued"), WithJobLimit(5))
	if err != nil {
		t.Fatalf("ListJobs() error = %v", err)
	}
	if list.Counts["queued"] != 1 || list.Counts["done"] != 2 {
		t.Fatalf("counts = %+v", list.Counts)
	}
}

func TestCancelJob(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/jobs/j1" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		writeJSON(w, map[string]any{"status": "ok", "message": "success"})
	})

	result, err := client.CancelJob(context.Background(), "j1")
	if err != nil {
		t.Fatalf("CancelJob() error = %v", err)
	}
	if result.Status != "ok" {
		t.Fatalf("result = %+v", result)
	}
}

func TestOpenAPI(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"openapi": "3.1.0", "info": map[string]any{"version": "1.6.8"}})
	})

	document, err := client.OpenAPI(context.Background())
	if err != nil {
		t.Fatalf("OpenAPI() error = %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(document, &parsed); err != nil {
		t.Fatalf("decode document: %v", err)
	}
	if parsed["openapi"] != "3.1.0" {
		t.Fatalf("document = %s", document)
	}
}

func TestVideoCheckSendsMultipart(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/video/check" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.FormValue("sensitivity") != "1.5" || r.FormValue("policy") != "strict" {
			t.Errorf("form = %v", r.Form)
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Fatalf("FormFile() error = %v", err)
		}
		defer file.Close()
		if header.Filename != "clip.mp4" {
			t.Errorf("filename = %q", header.Filename)
		}
		data, _ := io.ReadAll(file)
		if !reflect.DeepEqual(data, []byte{1, 2, 3}) {
			t.Errorf("file = %v", data)
		}
		writeJSON(w, map[string]any{
			"status": "ok", "message": "success",
			"summary": map[string]any{
				"verdict": "explicit", "nsfw": 0.9,
				"framesAnalyzed": 1, "explicitFrames": 1, "suggestiveFrames": 0,
				"worstFrame": map[string]any{
					"index": 1, "timeMs": 0, "verdict": "explicit", "nsfw": 0.9,
				},
				"sampledFps": 1, "earlyExit": true, "elapsedMs": 42,
			},
			"frames": []any{
				map[string]any{
					"index": 1, "timeMs": 0,
					"analysis": map[string]any{"verdict": "explicit", "nsfw": 0.9},
				},
			},
		})
	})

	result, err := client.VideoCheck(
		context.Background(),
		[]byte{1, 2, 3},
		"clip.mp4",
		WithSensitivity(1.5),
		WithPolicy("strict"),
	)
	if err != nil {
		t.Fatalf("VideoCheck() error = %v", err)
	}
	if result.Summary.Verdict != "explicit" || result.Summary.WorstFrame == nil ||
		result.Summary.WorstFrame.Index != 1 || len(result.Frames) != 1 {
		t.Fatalf("result = %+v", result)
	}
}

func TestBatchMultipartSendsLocalFiles(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/pic/batch" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("ParseMultipartForm() error = %v", err)
		}
		files := r.MultipartForm.File["file"]
		if len(files) != 2 || files[0].Filename != "a.jpg" || files[1].Filename != "image-1" {
			t.Errorf("files = %+v", files)
		}
		if r.FormValue("sensitivity") != "2" || r.FormValue("policy") != "lenient" {
			t.Errorf("form = %v", r.Form)
		}
		writeJSON(w, map[string]any{
			"status": "ok", "message": "success",
			"results": []any{
				map[string]any{"status": "ok", "message": "success", "nsfwPic": false, "nsfwText": false},
				map[string]any{"status": "FAIL", "hasError": true, "errorMessage": "bad image"},
			},
		})
	})
	first := FromBytes([]byte{1})
	first.Filename = "a.jpg"
	items, err := client.BatchMultipart(
		context.Background(),
		[]Image{first, FromBytes([]byte{2})},
		WithSensitivity(2),
		WithPolicy("lenient"),
	)
	if err != nil {
		t.Fatalf("BatchMultipart() error = %v", err)
	}
	if len(items) != 2 || items[0].Check == nil || items[1].Err == nil {
		t.Fatalf("items = %+v", items)
	}
}

func TestBatchMultipartRejectsURLs(t *testing.T) {
	client := newTestClient(t, func(http.ResponseWriter, *http.Request) {
		t.Error("request should not reach the server")
	})
	if _, err := client.BatchMultipart(
		context.Background(),
		[]Image{FromURL("https://example.com/a.jpg")},
	); err == nil {
		t.Fatal("BatchMultipart() error = nil, want a URL error")
	}
}

func TestWaitJobPollsUntilTerminalState(t *testing.T) {
	calls := 0
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		state := "queued"
		if calls > 1 {
			state = "done"
		}
		writeJSON(w, map[string]any{
			"status": "ok", "message": "success",
			"job": map[string]any{
				"id": "j1", "kind": "batch", "state": state, "createdAt": "now",
			},
		})
	})
	job, err := client.WaitJob(
		context.Background(),
		"j1",
		WithJobWaitTimeout(time.Second),
		WithJobPollInterval(time.Millisecond),
	)
	if err != nil {
		t.Fatalf("WaitJob() error = %v", err)
	}
	if job.State != "done" || calls != 2 {
		t.Fatalf("job = %+v, calls = %d", job, calls)
	}
}

func TestWaitJobTimesOut(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"status": "ok", "message": "success",
			"job": map[string]any{
				"id": "j1", "kind": "batch", "state": "queued", "createdAt": "now",
			},
		})
	})
	_, err := client.WaitJob(
		context.Background(),
		"j1",
		WithJobWaitTimeout(20*time.Millisecond),
		WithJobPollInterval(time.Millisecond),
	)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitJob() error = %v, want context.DeadlineExceeded", err)
	}
}
