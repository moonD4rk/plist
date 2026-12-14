package plist

import (
	"strings"
	"testing"
)

var InvalidTextPlists = []struct {
	Name string
	Data string
}{
	{"Truncated array", "("},
	{"Truncated dictionary", "{a=b;"},
	{"Truncated dictionary 2", "{"},
	{"Unclosed nested array", "{0=(/"},
	{"Unclosed dictionary", "{0=/"},
	{"Broken GNUStep data", "(<*I5>,<*I5>,<*I5>,<*I5>,*I16777215>,<*I268435455>,<*I4294967295>,<*I18446744073709551615>,)"},
	{"Truncated nested array", "{0=(((/"},
	{"Truncated dictionary with comment-like", "{/"},
	{"Truncated array with comment-like", "(/"},
	{"Truncated array with empty data", "(<>"},
	{"Bad Extended Character", "{¬=A;}"},
	{"Missing Equals in Dictionary", `{"A"A;}`},
	{"Missing Semicolon in Dictionary", `{"A"=A}`},
	{"Invalid GNUStep type", "<*F33>"},
	{"Invalid GNUStep int", "(<*I>"},
	{"Invalid GNUStep date", "<*D5>"},
	{"Truncated GNUStep value", "<*I3"},
	{"Invalid data", "<EQ>"},
	{"Truncated unicode escape", `"\u231`},
	{"Truncated hex escape", `"\x2`},
	{"Truncated octal escape", `"\02`},
	{"Truncated data", `<33`},
	{"Uneven data", `<3>`},
	{"Truncated block comment", `/* hello`},
	{"Truncated quoted string", `"hi`},
	{"Garbage after end of non-string", "<ab> cde"},
	{"Broken UTF-16", "\xFE\xFF\x01"},
	{"Truncated GNUStep data", "<"},
	{"Truncated GNUStep base64 data (missing ])", `<[33==`},
	{"Truncated GNUStep base64 data (missing >)", `<[33==]`},
	{"Invalid GNUStep base64 data", `<[3]>`}, // TODO: this is actually valid
	{"GNUStep extended value with EOF before type", "<*"},
	{"GNUStep extended value terminated before type", "<*>"},
	{"Empty GNUStep extended value", "<*I>"},
	{"Unterminated GNUStep quoted value", "<*D\"5>"},
	{"Unterminated GNUStep quoted value (EOF)", "<*D\""},
	{"Poorly-terminated GNUStep quoted value", "<*D\">"},
	{"Empty GNUStep quoted extended value", "<*D\"\">"},
	{"Invalid UTF-8 in a quoted string", "(\"\xff\")"},
	{"Truncated UTF-8 in a quoted string", "(\"a\xc3\")"},
	{"Invalid UTF-8 in a comment", "/* \xff */ a"},
	{"Invalid UTF-8 after a byte order mark", "\xEF\xBB\xBF(\"\xff\")"},
	{"Unquoted Latin-1 letter", "(caf\u00e9)"},
	{"Unquoted CJK string", "(\u65e5\u672c)"},
	{"Unquoted CJK key", "{\u65e5 = a;}"},
	{"Backspace between elements", "(a,\bb)"},
	{"Backspace before the document", "\b(a)"},
	{"White space inside a byte of data", "<0 a>"},
	{"Line break inside a byte of data", "<0a0\nb>"},
	{"Unicode escape without digits", `("\Uzz")`},
	{"Unicode escape at the end of a string", `("\U")`},
	{"Block comment opened by /*/", "(a, /*/ b)"},
	{"GNUstep boolean spelled out", "<*Btrue>"},
	{"GNUstep boolean in lower case", "<*By>"},
	{"GNUstep boolean with trailing text", "<*BYES>"},
	{"GNUstep boolean as a digit", "<*B1>"},
	{"GNUstep boolean of only a quote", `<*B">`},
	{"Array without commas", "(a b)"},
	{"Array that starts with a comma", "(,a)"},
	{"Array with two commas in a row", "(a,,b)"},
	{"Array with two trailing commas", "(a,,)"},
	{"Array of only a comma", "(,)"},
	{"Nested arrays without a comma", "((a) (b))"},
}

func TestInvalidTextPlists(t *testing.T) {
	for _, test := range InvalidTextPlists {
		t.Run(test.Name, func(t *testing.T) {
			var obj any
			buf := strings.NewReader(test.Data)
			err := NewDecoder(buf).Decode(&obj)
			if err == nil {
				t.Fatal("invalid plist failed to throw error")
			} else {
				t.Log(err)
			}
		})
	}
}
