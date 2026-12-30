package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestResources(t *testing.T) {
	first := map[string]any{"id": "resource-001", "available": true}
	second := map[string]any{"id": "resource-002", "available": false}
	for path, want := range map[string][]any{
		"/resources":               {first, second},
		"/resources?order=reverse": {second, first},
	} {
		w := httptest.NewRecorder()
		handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		var got map[string]any
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" ||
			json.Unmarshal(w.Body.Bytes(), &got) != nil || !reflect.DeepEqual(got["resources"], want) {
			t.Fatalf("GET %s: got %d %v %s, want resources %v", path, w.Code, w.Header(), w.Body, want)
		}
	}
}
