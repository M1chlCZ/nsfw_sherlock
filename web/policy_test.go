package web

import (
	"encoding/base64"
	"net/http"
	"testing"

	"nsfw_sherlock/engine"
)

func TestPicAnalyzePassesThePolicy(t *testing.T) {
	analyzer := &fakeAnalyzer{analysis: engine.Analysis{Verdict: engine.VerdictSFW, Policy: "strict"}}
	app := testApp(t, analyzer, nil)
	payload := base64.StdEncoding.EncodeToString([]byte("image"))
	body := `{"base64":"` + payload + `","policy":"strict"}`
	status, data := doRequest(t, app, http.MethodPost, "/pic/analyze", body)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", status, data)
	}
	if got := analyzer.lastOptions().Policy; got != "strict" {
		t.Errorf("policy = %q, want strict", got)
	}
	fields := decodeJSON(t, data)
	if fields["policy"] != "strict" {
		t.Errorf("response policy = %v, want strict", fields["policy"])
	}
}

func TestPicAnalyzeRejectsAnUnknownPolicy(t *testing.T) {
	analyzer := &fakeAnalyzer{err: engine.ErrUnknownPolicy}
	app := testApp(t, analyzer, nil)
	payload := base64.StdEncoding.EncodeToString([]byte("image"))
	body := `{"base64":"` + payload + `","policy":"missing"}`
	status, data := doRequest(t, app, http.MethodPost, "/pic/analyze", body)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body: %s", status, data)
	}
	if fields := decodeJSON(t, data); fields["hasError"] != true {
		t.Errorf("body = %s, want an error", data)
	}
}

func TestCacheKeyIncludesThePolicy(t *testing.T) {
	same := cacheKey("/pic/check", 1, "balanced", []byte("image"))
	other := cacheKey("/pic/check", 1, "strict", []byte("image"))
	if same == other {
		t.Error("cache key ignores the policy")
	}
}
