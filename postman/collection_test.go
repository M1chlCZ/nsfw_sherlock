// Package postman keeps the checked-in Postman collection equal to the API.
package postman

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"
)

const collectionSchema = "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"

type openAPIDocument struct {
	Info struct {
		Version string `json:"version"`
	} `json:"info"`
	Paths map[string]map[string]json.RawMessage `json:"paths"`
}

type collection struct {
	Info struct {
		Name    string `json:"name"`
		Schema  string `json:"schema"`
		Version string `json:"version"`
	} `json:"info"`
	Item []collectionItem `json:"item"`
}

type collectionItem struct {
	Name    string             `json:"name"`
	Item    []collectionItem   `json:"item"`
	Request *collectionRequest `json:"request"`
}

type collectionRequest struct {
	Method string `json:"method"`
	URL    struct {
		Raw string `json:"raw"`
	} `json:"url"`
}

type environment struct {
	Values []environmentValue `json:"values"`
}

type environmentValue struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
	Type  string `json:"type"`
}

func loadJSON[T any](t *testing.T, path string) T {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return value
}

func specOperations(t *testing.T) map[string]struct{} {
	t.Helper()
	spec := loadJSON[openAPIDocument](t, "../web/openapi.json")
	operations := make(map[string]struct{})
	for path, methods := range spec.Paths {
		for method := range methods {
			switch method {
			case "get", "post", "put", "patch", "delete", "head", "options":
				operations[strings.ToUpper(method)+" "+path] = struct{}{}
			}
		}
	}
	return operations
}

func collectionOperations(t *testing.T) map[string]struct{} {
	t.Helper()
	value := loadJSON[collection](t, "nsfw-sherlock.postman_collection.json")
	if value.Info.Schema != collectionSchema {
		t.Errorf("collection schema = %q, want %q", value.Info.Schema, collectionSchema)
	}
	spec := loadJSON[openAPIDocument](t, "../web/openapi.json")
	if value.Info.Version != spec.Info.Version {
		t.Errorf("collection version = %q, want %q", value.Info.Version, spec.Info.Version)
	}
	operations := make(map[string]struct{})
	var walk func(items []collectionItem)
	walk = func(items []collectionItem) {
		for _, item := range items {
			if item.Request != nil {
				if item.Name == "" {
					t.Error("a request has no name")
				}
				operations[strings.ToUpper(item.Request.Method)+" "+normalizeURL(item.Request.URL.Raw)] = struct{}{}
			}
			walk(item.Item)
		}
	}
	walk(value.Item)
	return operations
}

func normalizeURL(raw string) string {
	path := strings.TrimSpace(raw)
	path = strings.TrimPrefix(path, "{{baseUrl}}")
	if before, _, found := strings.Cut(path, "?"); found {
		path = before
	}
	return strings.ReplaceAll(path, "{{jobId}}", "{id}")
}

func sortedKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func TestCollectionCoversEveryOperation(t *testing.T) {
	want := specOperations(t)
	got := collectionOperations(t)
	for operation := range want {
		if _, ok := got[operation]; !ok {
			t.Errorf("collection is missing %s", operation)
		}
	}
	for operation := range got {
		if _, ok := want[operation]; !ok {
			t.Errorf("collection has an unknown operation %s", operation)
		}
	}
	if t.Failed() {
		t.Logf("want: %v", sortedKeys(want))
		t.Logf("got:  %v", sortedKeys(got))
	}
}

func TestEnvironmentHasRequiredVariables(t *testing.T) {
	value := loadJSON[environment](t, "nsfw-sherlock.postman_environment.json")
	values := make(map[string]environmentValue)
	for _, entry := range value.Values {
		values[entry.Key] = entry
	}
	required := []string{"baseUrl", "apiKey", "imageBase64", "imageUrl", "jobId", "callbackUrl"}
	for _, key := range required {
		if _, ok := values[key]; !ok {
			t.Errorf("environment is missing %s", key)
		}
	}
	if values["apiKey"].Type != "secret" {
		t.Errorf("apiKey type = %q, want secret", values["apiKey"].Type)
	}
	if values["baseUrl"].Value != "http://localhost:4000" {
		t.Errorf("baseUrl = %v, want http://localhost:4000", values["baseUrl"].Value)
	}
}
