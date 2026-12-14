package plist

import (
	"bytes"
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
	document := `"a\nb\t\"c\"\\d\101\x41\u0041e"`
	want := "a\nb\t\"c\"\\dAAAe"

	var got string
	if err := Unmarshal([]byte(document), &got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("decoded %q, want %q", got, want)
	}
}

func TestTextOctalEscapes(t *testing.T) {
	tests := []struct {
		document string
		want     string
	}{
		{`"\101\012"`, "A\n"},
		{`"\351"`, "\u00D8"},
		{`"\200\244\256"`, "\u00A0\u2044\uFB01"},
		{`"\374\375\376\377"`, "\u00FE\u00FF\uFFFD\uFFFD"},
		{`"x\401y\751"`, "x\x01y\u00D8"},
	}
	for _, tc := range tests {
		var got string
		if err := Unmarshal([]byte(tc.document), &got); err != nil || got != tc.want {
			t.Errorf("%s: decoded %q with error %v, want %q", tc.document, got, err, tc.want)
		}
	}
}

func TestTextSurrogatePairEscapes(t *testing.T) {
	tests := []struct {
		document string
		want     string
	}{
		{`"\UD83D\UDE00"`, "\U0001F600"},
		{`"\ud83d\ude00"`, "\U0001F600"},
		{`"a\UD83Db"`, "a\uFFFDb"},
		{`"\UD83D\U0041"`, "\uFFFDA"},
		{`"\UDE00\UD83D"`, "\uFFFD\uFFFD"},
	}
	for _, tc := range tests {
		var got string
		if err := Unmarshal([]byte(tc.document), &got); err != nil || got != tc.want {
			t.Errorf("%s: decoded %q with error %v, want %q", tc.document, got, err, tc.want)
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
