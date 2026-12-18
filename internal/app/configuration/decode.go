package configuration

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

// FieldError is one validation problem: where and why.
type FieldError struct {
	Path   string
	Reason string
}

// decodeStrict decodes JSON into v rejecting unknown fields (CONV-5).
// Problems are returned as FieldErrors; the path is "$" when unknown.
func decodeStrict(data []byte, v any) []FieldError {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil {
		if _, err2 := dec.Token(); err2 != io.EOF {
			return []FieldError{{"$", "unexpected content after the JSON object"}}
		}
		return nil
	}
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syn):
		return []FieldError{{"$", fmt.Sprintf("invalid JSON at byte %d: %s", syn.Offset, syn.Error())}}
	case errors.As(err, &typ):
		// A map key may come back escaped as in a JSON pointer.
		path := strings.NewReplacer("~1", "/", "~0", "~").Replace(typ.Field)
		if path == "" {
			path = "$"
		}
		return []FieldError{{hideKeys(data, path), fmt.Sprintf("expected %s, got %s", typ.Type, typ.Value)}}
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		name := strings.TrimPrefix(err.Error(), "json: unknown field ")
		if plain, err := strconv.Unquote(name); err == nil {
			name = plain // compare the key as written, not as quoted
		}
		return []FieldError{{hideKeys(data, name), "unknown field"}}
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return []FieldError{{"$", "file is empty or truncated JSON"}}
	}
	return []FieldError{{"$", err.Error()}}
}

// hideKeys replaces any apiKey of the file that appears in a field name or path,
// for example a key pasted where a name belongs (SEC-1), and drops control
// characters. Short keys would match
// ordinary text (as CFG-21).
func hideKeys(data []byte, path string) string {
	var f struct {
		Providers map[string]struct {
			APIKey any `json:"apiKey"`
		} `json:"providers"`
	}
	_ = json.Unmarshal(data, &f) // best effort: other files have no providers
	for _, p := range f.Providers {
		if k, ok := p.APIKey.(string); ok && utf8.RuneCountInString(k) >= minGuardedKey {
			path = strings.ReplaceAll(path, k, "[redacted]")
		}
	}
	return printable(path)
}
