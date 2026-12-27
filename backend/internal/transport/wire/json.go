package wire

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"
)

// Object checks exact field spelling and duplicates for the flat v1 request
// DTOs. encoding/json by itself also accepts case aliases and last-key-wins.
func Object(raw []byte, dst any) error {
	bad := errors.New("invalid JSON object")
	if !utf8.Valid(raw) {
		return bad
	}
	t := reflect.TypeOf(dst).Elem()
	fields := make(map[string]bool)
	for i := 0; i < t.NumField(); i++ {
		fields[strings.Split(t.Field(i).Tag.Get("json"), ",")[0]] = true
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return bad
	}
	for d.More() {
		k, err := d.Token()
		name, ok := k.(string)
		if err != nil || !ok || !fields[name] {
			return bad
		}
		delete(fields, name)
		var value json.RawMessage
		if d.Decode(&value) != nil {
			return bad
		}
	}
	if _, err := d.Token(); err != nil {
		return bad
	}
	if _, err := d.Token(); err != io.EOF {
		return bad
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(dst)
}
