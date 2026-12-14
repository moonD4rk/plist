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

var errCallerPanic = errors.New("a panic in the caller's code")

type panickingMarshaler struct{}

func (panickingMarshaler) MarshalPlist() (any, error) { panic(errCallerPanic) }

type panickingTextMarshaler struct{}

func (panickingTextMarshaler) MarshalText() ([]byte, error) { panic(errCallerPanic) }

type panickingUnmarshaler struct{}

func (*panickingUnmarshaler) UnmarshalPlist(func(any) error) error { panic(errCallerPanic) }

type panickingTextUnmarshaler struct{}

func (*panickingTextUnmarshaler) UnmarshalText([]byte) error { panic(errCallerPanic) }

type unmarshalerOfPanickingText struct{}

func (*unmarshalerOfPanickingText) UnmarshalPlist(unmarshal func(any) error) error {
	return unmarshal(new(panickingTextUnmarshaler))
}

type panickingWriter struct{}

func (panickingWriter) Write([]byte) (int, error) { panic(errCallerPanic) }

func TestPanicsInCallerCodeAreNotRecovered(t *testing.T) {
	document := []byte(`<plist version="1.0"><string>x</string></plist>`)
	tests := map[string]func(){
		"MarshalPlist":       func() { _, _ = Marshal(panickingMarshaler{}, FormatXML) },
		"MarshalText":        func() { _, _ = Marshal(panickingTextMarshaler{}, FormatBinary) },
		"UnmarshalPlist":     func() { _ = Unmarshal(document, new(panickingUnmarshaler)) },
		"UnmarshalText":      func() { _ = Unmarshal(document, new(panickingTextUnmarshaler)) },
		"unmarshal callback": func() { _ = Unmarshal(document, new(unmarshalerOfPanickingText)) },
		"Writer":             func() { _ = NewEncoder(panickingWriter{}, FormatGNUstep).Encode("x") },
	}
	for name, run := range tests {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if err, _ := recover().(error); !errors.Is(err, errCallerPanic) {
					t.Errorf("recovered %v, want the caller's panic", err)
				}
			}()
			run()
		})
	}
}
