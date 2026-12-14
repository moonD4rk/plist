package plist

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSyntaxError(t *testing.T) {
	tests := []struct {
		document string
		format   Format
	}{
		{"<plist><string>x</plist>", FormatXML},
		{"bplist00", FormatBinary},
		{`{a = "x`, FormatOpenStep},
		{`(<*I5>, "x`, FormatGNUstep},
	}
	for _, tc := range tests {
		var v any
		err := Unmarshal([]byte(tc.document), &v)
		var syntaxErr *SyntaxError
		if !errors.As(err, &syntaxErr) || syntaxErr.Format != tc.format || syntaxErr.Err == nil {
			t.Errorf("%q: error %v, want a SyntaxError for %v", tc.document, err, tc.format)
			continue
		}
		if prefix := "plist: error parsing " + tc.format.String() + " property list: "; !strings.HasPrefix(err.Error(), prefix) {
			t.Errorf("%q: message %q, want the prefix %q", tc.document, err, prefix)
		}
		if errors.Is(err, ErrLimitExceeded) {
			t.Errorf("%q: %v wraps ErrLimitExceeded", tc.document, err)
		}
	}
}

func TestUnmarshalTypeError(t *testing.T) {
	var n int
	err := Unmarshal([]byte("<plist><string>x</string></plist>"), &n)
	var typeErr *UnmarshalTypeError
	if !errors.As(err, &typeErr) || typeErr.Value != "string" || typeErr.Type != reflect.TypeOf(n) {
		t.Fatalf("error %#v, want an UnmarshalTypeError for a string and an int", err)
	}
	if want := "plist: cannot unmarshal string into Go value of type int"; err.Error() != want {
		t.Errorf("message %q, want %q", err, want)
	}
}

func TestEveryTypeMismatchIsAnUnmarshalTypeError(t *testing.T) {
	tests := []struct {
		document string
		target   any
		value    string
	}{
		{`abc`, new(int), "string"},
		{`128`, new(int8), "string"},
		{`-1`, new(uint), "string"},
		{`1e39`, new(float32), "string"},
		{`maybe`, new(bool), "string"},
		{`"not a date"`, new(time.Time), "string"},
		{`<plist><array><string>a</string><string>b</string></array></plist>`, new([1]string), "array"},
		{`<plist><data>AQI=</data></plist>`, new([1]byte), "data"},
		{`<plist><dict><key>a</key><string>b</string></dict></plist>`, new(map[int]string), "dictionary"},
		{`<plist><dict><key>a</key><string>b</string></dict></plist>`, new(time.Time), "dictionary"},
	}
	for _, tc := range tests {
		err := Unmarshal([]byte(tc.document), tc.target)
		var typeErr *UnmarshalTypeError
		if !errors.As(err, &typeErr) || typeErr.Value != tc.value || typeErr.Type != reflect.TypeOf(tc.target).Elem() {
			t.Errorf("%s into %T: error %#v, want an UnmarshalTypeError for a %s", tc.document, tc.target, err, tc.value)
		}
	}

	var m map[int]string
	if err := Unmarshal([]byte(`<plist><dict/></plist>`), &m); err == nil || m != nil {
		t.Errorf("dictionary into map[int]string: got %#v with error %v, want an error and a nil map", m, err)
	}
}
