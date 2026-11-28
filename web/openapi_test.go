package web

import (
	"encoding/json"
	"net/http"
	"testing"
)

type openAPIView struct {
	OpenAPI    string                       `json:"openapi"`
	Paths      map[string]json.RawMessage   `json:"paths"`
	Components map[string]json.RawMessage   `json:"components"`
	Info       map[string]json.RawMessage   `json:"info"`
	Servers    []map[string]json.RawMessage `json:"servers"`
}

func TestOpenAPIHandlerServesTheDocument(t *testing.T) {
	app := testApp(t, &fakeAnalyzer{}, nil)
	status, body := doRequest(t, app, http.MethodGet, "/openapi.json", "")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", status, body)
	}
	var document openAPIView
	if err := json.Unmarshal(body, &document); err != nil {
		t.Fatalf("OpenAPI document is not valid JSON: %v", err)
	}
	if document.OpenAPI != "3.1.0" {
		t.Errorf("openapi = %q, want 3.1.0", document.OpenAPI)
	}
	if document.Info["title"] == nil || document.Info["version"] == nil {
		t.Errorf("info = %v, want a title and a version", document.Info)
	}
	if len(document.Servers) == 0 {
		t.Error("servers is empty")
	}
}

func TestOpenAPICoversEveryRoute(t *testing.T) {
	var document openAPIView
	if err := json.Unmarshal(openAPIDocument, &document); err != nil {
		t.Fatalf("OpenAPI document is not valid JSON: %v", err)
	}
	want := []string{
		"/ping",
		"/ready",
		"/metrics",
		"/openapi.json",
		"/pic/check",
		"/pic/labels",
		"/pic/analyze",
		"/pic/annotate",
		"/pic/batch",
		"/pic/upload",
		"/video/check",
		"/jobs",
		"/jobs/{id}",
		"/jobs/{id}/events",
	}
	for _, path := range want {
		if _, ok := document.Paths[path]; !ok {
			t.Errorf("OpenAPI document is missing %s", path)
		}
	}
	if len(document.Paths) != len(want) {
		t.Errorf("OpenAPI document has %d paths, want %d", len(document.Paths), len(want))
	}
}

func TestOpenAPIDeclaresTheAPIKeyAndInputs(t *testing.T) {
	var document struct {
		Components struct {
			SecuritySchemes map[string]struct {
				Type string `json:"type"`
				In   string `json:"in"`
				Name string `json:"name"`
			} `json:"securitySchemes"`
			Schemas map[string]struct {
				Properties map[string]json.RawMessage   `json:"properties"`
				OneOf      []map[string]json.RawMessage `json:"oneOf"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(openAPIDocument, &document); err != nil {
		t.Fatalf("OpenAPI document is not valid JSON: %v", err)
	}
	key, ok := document.Components.SecuritySchemes["ApiKeyAuth"]
	if !ok || key.Type != "apiKey" || key.In != "header" || key.Name != "X-API-Key" {
		t.Errorf("ApiKeyAuth = %+v", key)
	}
	pic, ok := document.Components.Schemas["PicRequest"]
	if !ok {
		t.Fatal("PicRequest schema is missing")
	}
	if pic.Properties["base64"] == nil || pic.Properties["url"] == nil {
		t.Errorf("PicRequest properties = %v, want base64 and url", pic.Properties)
	}
	if len(pic.OneOf) != 2 {
		t.Errorf("PicRequest.oneOf has %d entries, want 2", len(pic.OneOf))
	}
	if document.Components.Schemas["Analysis"].Properties["reasons"] == nil {
		t.Error("Analysis schema has no reasons")
	}
}
