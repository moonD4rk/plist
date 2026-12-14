package plist

import (
	"errors"
	"reflect"
	"strings"
	"testing"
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
