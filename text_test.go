package plist

import (
	"bytes"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
)

// The valid text test cases have been merged into the common/global test cases.

var textFormats = []Format{FormatOpenStep, FormatGNUstep}

func TestTextStringsThatNeedQuotes(t *testing.T) {
	want := []string{"a;b", ";", "//line", "/*block", "/* block */", "//", "/*", "a//b", "a/*b", "/", "/a"}

	for _, format := range textFormats {
		t.Run(format.String(), func(t *testing.T) {
			var list []string
			marshalThenUnmarshal(t, want, format, &list)
			if !reflect.DeepEqual(list, want) {
				t.Errorf("array decoded as %q, want %q", list, want)
			}

			for _, s := range want {
				var root string
				marshalThenUnmarshal(t, s, format, &root)
				if root != s {
					t.Errorf("root %q decoded as %q", s, root)
				}

				var dict map[string]string
				marshalThenUnmarshal(t, map[string]string{s: s}, format, &dict)
				if len(dict) != 1 || dict[s] != s {
					t.Errorf("dictionary of %q decoded as %q", s, dict)
				}
			}
		})
	}
}

func TestTextQuotedOutput(t *testing.T) {
	tests := []struct {
		value  any
		format Format
		want   string
	}{
		{map[string]string{"k": "a;b"}, FormatOpenStep, `{k="a;b";}`},
		{map[string]string{"k": "a;b"}, FormatGNUstep, `{k="a;b";}`},
		{[]string{"//x", "/*x", "a//b"}, FormatOpenStep, `("//x","/*x",a//b,)`},
		{[]string{"//x", "/*x", "a//b"}, FormatGNUstep, `("//x","/*x",a//b,)`},
		{[]float64{1e6, 999999, 1.5, -2, 1e-7, 1e21}, FormatOpenStep, `("1e+06",999999,1.5,-2,1e-07,"1e+21",)`},
		{[]float64{1e6, 999999, 1.5, -2, 1e-7, 1e21}, FormatGNUstep, `(<*R1e+06>,<*R999999>,<*R1.5>,<*R-2>,<*R1e-07>,<*R1e+21>,)`},
		{math.Inf(1), FormatOpenStep, `"+Inf"`},
	}
	for _, tc := range tests {
		data, err := Marshal(tc.value, tc.format)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != tc.want {
			t.Errorf("%s: encoded %s, want %s", tc.format.String(), data, tc.want)
		}
	}
}

func TestTextRealsRoundTrip(t *testing.T) {
	want := []float64{1e6, 123456789, 1e21, 1.7976931348623157e308, math.Inf(1), math.Inf(-1), 999999, 1.5, -2, 1e-7}

	for _, format := range textFormats {
		var got []float64
		marshalThenUnmarshal(t, want, format, &got)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: decoded %v, want %v", format.String(), got, want)
		}
	}
}

func TestTextArrayKeepsEmptyStrings(t *testing.T) {
	documents := map[string][]string{
		`(a, "", b)`: {"a", "", "b"},
		`("")`:       {""},
		`("", "")`:   {"", ""},
		`(a,"",b,)`:  {"a", "", "b"},
		`()`:         {},
	}
	for document, want := range documents {
		var got []string
		if err := Unmarshal([]byte(document), &got); err != nil {
			t.Fatalf("%s: %v", document, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s decoded as %q, want %q", document, got, want)
		}
	}

	want := []string{"a", "", "b"}
	for _, format := range allFormats {
		var got []string
		marshalThenUnmarshal(t, want, format, &got)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: decoded %q, want %q", format.String(), got, want)
		}
	}
}

func TestTextQuotedStringEscapes(t *testing.T) {
	tests := []struct {
		document string
		want     string
	}{
		{`"a\nb\t\"c\"\\d\101e"`, "a\nb\t\"c\"\\dAe"},
		{`"\a\b\f\r\v"`, "\a\b\f\r\v"},
		{`"\x41"`, "x41"},
		{`"\q\e\'\8\9"`, "qe'89"},
		{`"\7\77\1011\0"`, "\a?A1\x00"},
		{"\"a\\\nb\"", "a\nb"},
		{`"\u0041"`, "u0041"},
		{`(<*I1>, "\u0041\x41")`, "Ax41"},
	}
	for _, tc := range tests {
		var got any
		if err := Unmarshal([]byte(tc.document), &got); err != nil {
			t.Errorf("%s: %v", tc.document, err)
			continue
		}
		if list, ok := got.([]any); ok {
			got = list[len(list)-1]
		}
		if got != tc.want {
			t.Errorf("%s: decoded %q, want %q", tc.document, got, tc.want)
		}
	}
}

func TestTextOctalEscapes(t *testing.T) {
	tests := []struct {
		escapes  string
		openStep string // "" for a malformed document
		gnustep  string
	}{
		{`\101\012`, "A\n", "A\n"},
		{`\351`, "\u00D8", "\u00E9"},
		{`\200\244\256`, "\u00A0\u2044\uFB01", "\u0080\u00A4\u00AE"},
		{`\374\375`, "\u00FE\u00FF", "\u00FC\u00FD"},
		{`\376`, "", "\u00FE"},
		{`\377`, "", "\u00FF"},
		{`x\401y\751`, "x\x01y\u00D8", "x\u0101y\u01E9"},
		{`\400`, "\x00", "\u0100"},
		{`\777`, "", "\u01FF"},
	}
	for _, tc := range tests {
		var got string
		err := Unmarshal([]byte(`"`+tc.escapes+`"`), &got)
		if tc.openStep == "" {
			var syntaxErr *SyntaxError
			if !errors.As(err, &syntaxErr) || syntaxErr.Format != FormatOpenStep {
				t.Errorf("%s in OpenStep: decoded %q with error %v, want an OpenStep syntax error", tc.escapes, got, err)
			}
		} else if err != nil || got != tc.openStep {
			t.Errorf("%s in OpenStep: decoded %q with error %v, want %q", tc.escapes, got, err, tc.openStep)
		}

		// The reading of a string does not depend on where in the document the GNUstep value stands.
		for _, document := range []string{`("%s", <*I1>)`, `(<*I1>, "%s")`, `{a = "%s"; b = <[AAEC]>;}`} {
			document = strings.Replace(document, "%s", tc.escapes, 1)
			var value any
			dec := NewDecoder(strings.NewReader(document))
			if err := dec.Decode(&value); err != nil || dec.Format() != FormatGNUstep {
				t.Errorf("%s: format %v, error %v", document, dec.Format(), err)
				continue
			}
			var text any
			switch value := value.(type) {
			case []any:
				text = value[0]
				if _, ok := text.(string); !ok {
					text = value[1]
				}
			case map[string]any:
				text = value["a"]
			}
			if text != tc.gnustep {
				t.Errorf("%s: decoded %q, want %q", document, text, tc.gnustep)
			}
		}
	}
}

func TestTextEscapeErrorsWaitForTheFormat(t *testing.T) {
	// The missing comma is an error in both formats and comes first in the document.
	err := Unmarshal([]byte(`("a" "\377")`), new(any))
	if err == nil || !strings.Contains(err.Error(), "missing , in array") {
		t.Errorf("error %v, want the missing comma reported", err)
	}

	err = Unmarshal([]byte(`("\377", "\376")`), new(any))
	if err == nil || !strings.Contains(err.Error(), `\377 is not a NeXTSTEP character at line 0 character 6`) {
		t.Errorf("error %v, want the first escape reported with its position", err)
	}

	var strs map[string]string
	if err := Unmarshal([]byte("\"k\" = \"\\351\";\n"), &strs); err != nil || strs["k"] != "\u00D8" {
		t.Errorf(".strings file: decoded %q with error %v", strs, err)
	}
}

func TestTextSurrogatePairEscapes(t *testing.T) {
	tests := []struct {
		document string
		want     string
	}{
		{`"\UD83D\UDE00"`, "\U0001F600"},
		{`"\ud83d\ude00"`, "ud83dude00"},
		{`"\UD83D\ude00"`, "\uFFFDude00"},
		{`"a\UD83Db"`, "a\uFFFDb"},
		{`"\UD83D\U0041"`, "\uFFFDA"},
		{`"\UDE00\UD83D"`, "\uFFFD\uFFFD"},
		{`(<*I1>, "\ud83d\ude00")`, "\U0001F600"},
		{`(<*I1>, "\UD83D\ude00")`, "\U0001F600"},
	}
	for _, tc := range tests {
		var got any
		if err := Unmarshal([]byte(tc.document), &got); err != nil {
			t.Errorf("%s: %v", tc.document, err)
			continue
		}
		if list, ok := got.([]any); ok {
			got = list[len(list)-1]
		}
		if got != tc.want {
			t.Errorf("%s: decoded %q, want %q", tc.document, got, tc.want)
		}
	}
}

func TestTextErrorsKeepPercentSigns(t *testing.T) {
	tests := []struct {
		document string
		want     string
	}{
		{`<*%5>`, "type `%'"},
		{`<*D2001-01-01 %>`, `"2001-01-01 %"`},
	}
	for _, tc := range tests {
		var v any
		if err := Unmarshal([]byte(tc.document), &v); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want one that contains %s", tc.document, err, tc.want)
		}
	}
}

func TestTextArrayCommas(t *testing.T) {
	documents := map[string][]string{
		"()":                    {},
		"( )":                   {},
		"(a)":                   {"a"},
		"(a,)":                  {"a"},
		"(a , b)":               {"a", "b"},
		"(a,b,)":                {"a", "b"},
		"(a /* c */ , /* d */)": {"a"},
		"(\"a\"\n,\n\"b\"\n)":   {"a", "b"},
	}
	for document, want := range documents {
		var got []string
		if err := Unmarshal([]byte(document), &got); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Unmarshal(%q) = %q with error %v, want %q", document, got, err, want)
		}
	}
}

func TestTextNonASCIIStrings(t *testing.T) {
	documents := map[string]string{
		"(\"caf\u00e9 \u65e5\u672c \U0001F600\")":        "caf\u00e9 \u65e5\u672c \U0001F600",
		"\xEF\xBB\xBF(\"caf\u00e9\")":                    "caf\u00e9",
		"/* \u65e5\u672c */ (a) // \u00e9":               "a",
		"\xFF\xFE(\x00\"\x00\xe5\x65\x2c\x67\"\x00)\x00": "\u65e5\u672c",
	}
	for document, want := range documents {
		var got []string
		if err := Unmarshal([]byte(document), &got); err != nil || len(got) != 1 || got[0] != want {
			t.Errorf("Unmarshal(%q) = %q with error %v, want [%q]", document, got, err, want)
		}
	}
}

func TestTextWhiteSpace(t *testing.T) {
	documents := []string{
		"(a,\u2028b)",
		"(a,\u2029b)",
		"\u2028( a , b )\u2029",
		"(a, // comment\u2028 b)",
		"(a, // comment\u2029 b)",
		"(a, // comment\r b)",
		"(a,\t\n\v\f\r b)",
	}
	for _, document := range documents {
		var got []string
		if err := Unmarshal([]byte(document), &got); err != nil || !reflect.DeepEqual(got, []string{"a", "b"}) {
			t.Errorf("Unmarshal(%q) = %q with error %v, want [a b]", document, got, err)
		}
	}
}

func TestTextDataWhiteSpace(t *testing.T) {
	for _, document := range []string{"<0a0b>", "<0a 0b>", "< 0a\n0b\t>", "<0a\u20280b>"} {
		var got []byte
		if err := Unmarshal([]byte(document), &got); err != nil || !bytes.Equal(got, []byte{0x0a, 0x0b}) {
			t.Errorf("Unmarshal(%q) = %x with error %v, want 0a0b", document, got, err)
		}
	}
}

func TestTextUnicodeEscapeDigits(t *testing.T) {
	documents := map[string]string{
		`"\U4"`:     "\x04",
		`"\U41"`:    "A",
		`"\U041"`:   "A",
		`"\U0041"`:  "A",
		`"\U00411"`: "A1",
		`"\U41g"`:   "Ag",
	}
	for document, want := range documents {
		var got string
		if err := Unmarshal([]byte(document), &got); err != nil || got != want {
			t.Errorf("Unmarshal(%s) = %q with error %v, want %q", document, got, err, want)
		}
	}
}

func TestTextBlockComments(t *testing.T) {
	documents := map[string][]string{
		"(a, /*/ b, /*/ c)":   {"a", "c"},
		"(a, /**/ b)":         {"a", "b"},
		"(a, /***/ b)":        {"a", "b"},
		"(a, /* * / */ b)":    {"a", "b"},
		"/*/ x */ (a) /*//*/": {"a"},
	}
	for document, want := range documents {
		var got []string
		if err := Unmarshal([]byte(document), &got); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Unmarshal(%q) = %q with error %v, want %q", document, got, err, want)
		}
	}
}

func TestGNUstepBooleans(t *testing.T) {
	documents := map[string]bool{"<*BY>": true, "<*BN>": false, `<*B"Y">`: true, `<*B"N">`: false}
	for document, want := range documents {
		var got any
		if err := Unmarshal([]byte(document), &got); err != nil || got != want {
			t.Errorf("Unmarshal(%s) = %v with error %v, want %v", document, got, err, want)
		}
	}
}

func TestTextUIDDoesNotDependOnPosition(t *testing.T) {
	tests := []struct {
		document string
		format   Format
		want     any
	}{
		{`{a = {CF$UID = 5;}; b = c;}`, FormatOpenStep, UID(5)},
		{`{a = {"CF$UID" = "5";}; b = c;}`, FormatOpenStep, UID(5)},
		{`{a = {CF$UID = x;}; b = c;}`, FormatOpenStep, map[string]any{"CF$UID": "x"}},
		{`{a = {CF$UID = -5;}; b = c;}`, FormatOpenStep, map[string]any{"CF$UID": "-5"}},
		{`{a = {CF$UID = 5; d = e;}; b = c;}`, FormatOpenStep, map[string]any{"CF$UID": "5", "d": "e"}},
		{`{a = {CF$UID = 5;}; b = <*I1>;}`, FormatGNUstep, map[string]any{"CF$UID": "5"}},
		{`{b = <*I1>; a = {CF$UID = 5;};}`, FormatGNUstep, map[string]any{"CF$UID": "5"}},
		{`{a = {CF$UID = <*I5>;}; b = c;}`, FormatGNUstep, UID(5)},
		{`{b = c; a = {CF$UID = <*I5>;};}`, FormatGNUstep, UID(5)},
	}
	for _, tc := range tests {
		var got map[string]any
		dec := NewDecoder(strings.NewReader(tc.document))
		if err := dec.Decode(&got); err != nil || dec.Format() != tc.format || !reflect.DeepEqual(got["a"], tc.want) {
			t.Errorf("%s: decoded %#v as %v with error %v, want %#v as %v", tc.document, got["a"], dec.Format(), err, tc.want, tc.format)
		}
	}

	var typed struct{ A UID }
	if err := Unmarshal([]byte(`{A = {CF$UID = 7;};}`), &typed); err != nil || typed.A != 7 {
		t.Errorf("OpenStep UID into a UID field: %v with error %v", typed.A, err)
	}
	var asMap struct{ A map[string]string }
	err := Unmarshal([]byte(`{A = {CF$UID = 7;};}`), &asMap)
	var typeErr *UnmarshalTypeError
	if !errors.As(err, &typeErr) || typeErr.Value != "UID" {
		t.Errorf("OpenStep UID into a map field: error %v, want an UnmarshalTypeError for a UID", err)
	}
}
