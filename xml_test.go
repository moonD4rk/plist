package plist

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"
)

var InvalidXMLPlists = []struct {
	Name string
	Data string
}{
	{"hex integer with no digits", `<plist version="1.0"><integer>0x</integer></plist>`},
	{"unknown element doct", "<plist><doct><key>helo</key><string></string></doct></plist>"},
	{"dict with string instead of key", "<plist><dict><string>helo</string></dict></plist>"},
	{"dict with key but no value", "<plist><dict><key>helo</key></dict></plist>"},
	{"dict with two keys in a row", "<plist><dict><key>a</key><key>b</key><string>v</string></dict></plist>"},
	{"integer with non-numeric value", "<plist><integer>helo</integer></plist>"},
	{"empty integer", "<plist><integer></integer></plist>"},
	{"real with non-numeric value", "<plist><real>helo</real></plist>"},
	{"data with invalid base64", "<plist><data>*@&amp;%#helo</data></plist>"},
	{"date with invalid format", "<plist><date>*@&amp;%#helo</date></plist>"},
	{"unclosed integer tag", "<plist><integer>10</plist>"},
	{"unclosed real tag", "<plist><real>10</plist>"},
	{"unclosed string tag", "<plist><string>10</plist>"},
	{"unclosed dict tag", "<plist><dict>10</plist>"},
	{"unclosed key tag", "<plist><dict><key>10</plist>"},
	{"truncated plist open tag", "<plist>"},
	{"truncated data tag", "<plist><data>"},
	{"truncated date tag", "<plist><date>"},
	{"truncated array tag", "<plist><array>"},
	{"self-closing empty plist", "<plist/>"},
	{"truncated XML", "<pl"},
	{"unclosed true tag", "<plist><true>"},
	{"unclosed false tag in plist", "<plist><false></plist>"},
	{"unclosed plist tag", "<plist><true/>"},
	{"truncated plist end tag", "<plist><true/></plist"},
	{"unclosed root tag", "<true>"},
	{"two values in plist", "<plist><true/><false/></plist>"},
	{"binary plist magic as XML", "bplist00"},
	{"text before the root element", `<?xml version="1.0"?>x<plist><true/></plist>`},
	{"text before the value", "<plist>x<true/></plist>"},
	{"text after the value", "<plist><true/>x</plist>"},
	{"text in an array", "<plist><array>x<true/></array></plist>"},
	{"text before a key", "<plist><dict>x<key>a</key><true/></dict></plist>"},
	{"text after a key", "<plist><dict><key>a</key>x<true/></dict></plist>"},
	{"no-break space between elements", "<plist>\u00a0<true/></plist>"},
	{"directive in the root element", "<plist><!DOCTYPE x><true/></plist>"},
	{"comment in a string", "<plist><string>a<!--c-->b</string></plist>"},
	{"element in a string", "<plist><string>a<b>c</b>d</string></plist>"},
	{"processing instruction in a string", "<plist><string>a<?pi x?>b</string></plist>"},
	{"comment in an integer", "<plist><integer>1<!--c-->2</integer></plist>"},
	{"comment in a real", "<plist><real>1<!--c-->2</real></plist>"},
	{"comment in data", "<plist><data>AA<!--c-->EC</data></plist>"},
	{"comment in a date", "<plist><date>2020-01-02T03:04:05Z<!--c--></date></plist>"},
	{"comment in a key", "<plist><dict><key>a<!--c-->b</key><true/></dict></plist>"},
	{"element in a key", "<plist><dict><key>a<b/></key><true/></dict></plist>"},
	{"text in true", "<plist><true>x</true></plist>"},
	{"white space in true", "<plist><true> </true></plist>"},
	{"comment in true", "<plist><true><!--c--></true></plist>"},
	{"text in false", "<plist><false>0</false></plist>"},
	{"hexadecimal real", "<plist><real>0x1p4</real></plist>"},
	{"hexadecimal real in capitals", "<plist><real>0X1P4</real></plist>"},
	{"underscore in a real", "<plist><real>1_0</real></plist>"},
	{"signed not-a-number", "<plist><real>+nan</real></plist>"},
	{"white space after a real", "<plist><real>1 </real></plist>"},
	{"date with a zone offset", "<plist><date>2020-01-02T03:04:05+08:00</date></plist>"},
	{"date with a fraction of a second", "<plist><date>2020-01-02T03:04:05.5Z</date></plist>"},
	{"date with a short fraction", "<plist><date>2020-01-02T03:04:5.Z</date></plist>"},
	{"date in lower case", "<plist><date>2020-01-02t03:04:05z</date></plist>"},
	{"date without a zone", "<plist><date>2020-01-02T03:04:05</date></plist>"},
	{"date with short fields", "<plist><date>2020-1-2T3:4:5Z</date></plist>"},
	{"date with a numeric zone", "<plist><date>2020-01-02T03:04+00</date></plist>"},
	{"white space before a date", "<plist><date> 2020-01-02T03:04:05Z</date></plist>"},
	{"text after a date", "<plist><date>2020-01-02T03:04:05Zx</date></plist>"},
	{"prefixed element", "<plist><x:true/></plist>"},
	{"prefixed key", "<plist><dict><x:key>a</x:key><true/></dict></plist>"},
	{"prefixed end tag", "<plist><true></x:true></plist>"},
	{"declared prefix", `<plist xmlns:x="u"><x:true/></plist>`},
	{"array closed as dict", "<plist><array></dict></plist>"},
	{"dict closed as plist", "<plist><dict></plist>"},
	{"string closed as key", "<plist><string>a</key></plist>"},
	{"plist closed as array", "<plist><true/></array>"},
	{"empty plist closed as array", "<plist></array>"},
}

func TestVariousIllegalXMLPlists(t *testing.T) {
	// The XML parser leaves these to the text parser, as it finds no element in them.
	declined := map[string]bool{"truncated XML": true, "binary plist magic as XML": true}
	for _, document := range []string{"<x:plist><true/></x:plist>", "</plist>", "<html></html>"} {
		if _, err := newXMLParser([]byte(document)).parseDocument(); !errors.Is(err, notXMLError{}) {
			t.Errorf("error for %q is %v, want the XML parser to decline it", document, err)
		}
	}
	for i, tc := range InvalidXMLPlists {
		t.Run(fmt.Sprintf("%d_%s", i, tc.Name), func(t *testing.T) {
			d := newXMLParser([]byte(tc.Data))
			_, err := d.parseDocument()
			var syntaxErr *SyntaxError
			if _, notXML := err.(notXMLError); declined[tc.Name] {
				if !notXML {
					t.Errorf("error for %q is %v, want the XML parser to decline it", tc.Data, err)
				}
			} else if !errors.As(err, &syntaxErr) || syntaxErr.Format != FormatXML {
				t.Errorf("error for %q is %v, want an XML syntax error", tc.Data, err)
			}
		})
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestXMLEncoderReturnsWriteError(t *testing.T) {
	want := errors.New("disk full")
	if err := NewEncoder(failingWriter{want}, FormatXML).Encode("short document"); !errors.Is(err, want) {
		t.Errorf("Encode error = %v, want %v", err, want)
	}
}

func TestXMLEmptyData(t *testing.T) {
	type record struct {
		Empty []byte
		Nil   []byte
	}
	data, err := Marshal(record{Empty: []byte{}}, FormatXML)
	if err != nil {
		t.Fatal(err)
	}
	want := xmlPreamble + `<plist version="1.0"><dict><key>Empty</key><data></data><key>Nil</key><data></data></dict></plist>`
	if string(data) != want {
		t.Errorf("encoded %s\nwant    %s", data, want)
	}

	indented, err := MarshalIndent([][]byte{{}}, FormatXML, "\t")
	if err != nil {
		t.Fatal(err)
	}
	want = xmlPreamble + "<plist version=\"1.0\">\n\t<array>\n\t\t<data></data>\n\t</array>\n</plist>"
	if string(indented) != want {
		t.Errorf("encoded %s\nwant    %s", indented, want)
	}

	var back record
	if err := Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Empty == nil || len(back.Empty) != 0 || len(back.Nil) != 0 {
		t.Errorf("decoded %#v, want two empty values", back)
	}
}

func TestXMLBetweenElements(t *testing.T) {
	documents := []string{
		"\xEF\xBB\xBF<plist><array><true/></array></plist>",
		" \n<plist> <array>\r\n\t<true/> </array> </plist>",
		"<plist><array><!--c--><true/><!--d--></array><!--e--></plist>",
		"<plist><?pi x?><array><?pi x?><true/></array></plist>",
		"<!--c--> <plist><array><true/></array></plist>",
		"<plist><array><true/></array></plist>trailing text",
		`<plist version="1.0" xmlns="http://example.com" other="x"><array a="b"><true c="d"/></array></plist>`,
		"<plist ><array ><true /></array ></plist >",
	}
	for _, document := range documents {
		var got []bool
		if err := Unmarshal([]byte(document), &got); err != nil || len(got) != 1 || !got[0] {
			t.Errorf("Unmarshal(%q) = %v with error %v, want [true]", document, got, err)
		}
	}
}

func TestXMLScalarContent(t *testing.T) {
	documents := map[string]any{
		"<plist><string>a<![CDATA[<x>]]>b&amp;&#65;</string></plist>":              "a<x>b&A",
		"<plist><string><![CDATA[a]]><![CDATA[b]]></string></plist>":               "ab",
		"<plist><true></true></plist>":                                             true,
		"<plist><false></false></plist>":                                           false,
		"<plist><dict><key>a<![CDATA[&]]>b</key><string>v</string></dict></plist>": map[string]any{"a&b": "v"},
	}
	for document, want := range documents {
		var got any
		if err := Unmarshal([]byte(document), &got); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Unmarshal(%q) = %#v with error %v, want %#v", document, got, err, want)
		}
	}
}

func TestXMLRealAndDateSyntax(t *testing.T) {
	reals := map[string]float64{
		"1": 1, "+1": 1, "-1.5": -1.5, ".5": 0.5, "5.": 5, "1e5": 1e5, "1E-5": 1e-5,
		"inf": math.Inf(1), "+INF": math.Inf(1), "-Infinity": math.Inf(-1), "infinity": math.Inf(1),
	}
	for text, want := range reals {
		var got float64
		if err := Unmarshal([]byte("<plist><real>"+text+"</real></plist>"), &got); err != nil || got != want {
			t.Errorf("<real>%s</real> = %v with error %v, want %v", text, got, err, want)
		}
	}
	var nan float64
	if err := Unmarshal([]byte("<plist><real>NaN</real></plist>"), &nan); err != nil || !math.IsNaN(nan) {
		t.Errorf("<real>NaN</real> = %v with error %v, want NaN", nan, err)
	}

	var date time.Time
	want := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := Unmarshal([]byte("<plist><date>2020-01-02T03:04:05Z</date></plist>"), &date); err != nil || !date.Equal(want) {
		t.Errorf("date = %v with error %v, want %v", date, err, want)
	}
}
