// Package recordjson reads release and review records without ambiguous keys.
package recordjson

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"unicode/utf8"
)

// A successful result contains zeros (including the process exit). A
// missing field must never acquire a passing value from Go's zero value.
func Read(path string, value any, allowExtra bool) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8<<20 {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil || !utf8.Valid(data) || !json.Valid(data) || !uniqueJSON(json.NewDecoder(bytes.NewReader(data)), 0) {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if !allowExtra {
		dec.DisallowUnknownFields()
	}
	if dec.Decode(value) != nil {
		return false
	}
	// Require every field that the schema emits for this value. Compatible
	// extra result fields are permitted. Review files are strictly versioned.
	normalized, err := json.Marshal(value)
	var expected, actual any
	return err == nil && json.Unmarshal(normalized, &expected) == nil && json.Unmarshal(data, &actual) == nil && containsFields(actual, expected)
}

func containsFields(actual, expected any) bool {
	switch e := expected.(type) {
	case map[string]any:
		a, ok := actual.(map[string]any)
		if !ok {
			return false
		}
		for k, v := range e {
			if !containsFields(a[k], v) {
				return false
			}
		}
	case []any:
		a, ok := actual.([]any)
		if !ok || len(a) != len(e) {
			return false
		}
		for i, v := range e {
			if !containsFields(a[i], v) {
				return false
			}
		}
	default:
		return actual == expected
	}
	return true
}

// encoding/json normally merges repeated and case-aliased object keys.
func uniqueJSON(dec *json.Decoder, depth int) bool {
	if depth > 64 {
		return false
	}
	token, err := dec.Token()
	if err != nil || token == nil {
		return false
	}
	if token != json.Delim('{') && token != json.Delim('[') {
		return true
	}
	seen := make(map[string]bool)
	for dec.More() {
		if token == json.Delim('{') {
			tok, err := dec.Token()
			key, ok := tok.(string)
			folded := strings.ToUpper(key)
			if err != nil || !ok || seen[folded] {
				return false
			}
			seen[folded] = true
		}
		if !uniqueJSON(dec, depth+1) {
			return false
		}
	}
	_, err = dec.Token()
	return err == nil
}
