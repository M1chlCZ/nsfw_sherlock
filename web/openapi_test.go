package web

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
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
		"/pic/censor",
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

func TestOpenAPIDeclaresCensorOptions(t *testing.T) {
	var document struct {
		Info struct {
			Version string `json:"version"`
		} `json:"info"`
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(openAPIDocument, &document); err != nil {
		t.Fatalf("OpenAPI document is not valid JSON: %v", err)
	}
	expectedVersion, err := os.ReadFile("../VERSION")
	if err != nil {
		t.Fatalf("read VERSION: %v", err)
	}
	wantVersion := strings.TrimSpace(string(expectedVersion))
	if document.Info.Version != wantVersion {
		t.Errorf("info.version = %q, want %s", document.Info.Version, wantVersion)
	}
	raw, ok := document.Components.Schemas["CensorRequest"]
	if !ok {
		t.Fatal("CensorRequest schema is missing")
	}
	var schema struct {
		AllOf []struct {
			Ref        string `json:"$ref"`
			Properties map[string]struct {
				Type    string   `json:"type"`
				Enum    []string `json:"enum"`
				Default any      `json:"default"`
				Minimum *float64 `json:"minimum"`
				Maximum *float64 `json:"maximum"`
			} `json:"properties"`
		} `json:"allOf"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("CensorRequest is not valid JSON: %v", err)
	}
	if len(schema.AllOf) != 2 {
		t.Fatalf("CensorRequest.allOf has %d entries, want 2", len(schema.AllOf))
	}
	if schema.AllOf[0].Ref != "#/components/schemas/PicRequest" {
		t.Errorf("CensorRequest base = %q, want the PicRequest oneOf", schema.AllOf[0].Ref)
	}
	properties := schema.AllOf[1].Properties
	cases := []struct {
		name         string
		kind         string
		enum         string
		minimum      float64
		maximum      float64
		hasMin       bool
		defaultValue any
	}{
		{"mode", "string", "blur,pixelate,black", 0, 0, false, "blur"},
		{"scope", "string", "auto,detections,image", 0, 0, false, "auto"},
		{"strength", "integer", "", 1, 100, true, float64(50)},
		{"padding", "integer", "", 0, 50, true, float64(10)},
		{"maxWidth", "integer", "", 320, 4096, true, float64(1280)},
		{"format", "string", "png,jpeg", 0, 0, false, "png"},
	}
	for _, want := range cases {
		property, ok := properties[want.name]
		if !ok {
			t.Errorf("%s is missing", want.name)
			continue
		}
		if property.Type != want.kind {
			t.Errorf("%s type = %q, want %q", want.name, property.Type, want.kind)
		}
		if want.enum != "" {
			joined := strings.Join(property.Enum, ",")
			if joined != want.enum {
				t.Errorf("%s enum = %q, want %q", want.name, joined, want.enum)
			}
		}
		if want.hasMin {
			if property.Minimum == nil || *property.Minimum != want.minimum {
				t.Errorf("%s minimum = %v, want %v", want.name, property.Minimum, want.minimum)
			}
			if property.Maximum == nil || *property.Maximum != want.maximum {
				t.Errorf("%s maximum = %v, want %v", want.name, property.Maximum, want.maximum)
			}
		}
		if property.Default != want.defaultValue {
			t.Errorf("%s default = %v, want %v", want.name, property.Default, want.defaultValue)
		}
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

func TestOpenAPIUploadDocumentsSensitivityAndTimeout(t *testing.T) {
	var document openAPIView
	if err := json.Unmarshal(openAPIDocument, &document); err != nil {
		t.Fatalf("OpenAPI document is not valid JSON: %v", err)
	}
	var upload struct {
		Post struct {
			Parameters []struct {
				Name string `json:"name"`
			} `json:"parameters"`
			Responses map[string]json.RawMessage `json:"responses"`
		} `json:"post"`
	}
	if err := json.Unmarshal(document.Paths["/pic/upload"], &upload); err != nil {
		t.Fatalf("upload path is not valid JSON: %v", err)
	}
	parameters := make(map[string]bool, len(upload.Post.Parameters))
	for _, parameter := range upload.Post.Parameters {
		parameters[parameter.Name] = true
	}
	if !parameters["sensitivity"] || !parameters["policy"] {
		t.Errorf("upload parameters = %v, want sensitivity and policy", parameters)
	}
	if upload.Post.Responses["504"] == nil {
		t.Error("upload responses have no 504")
	}
}
