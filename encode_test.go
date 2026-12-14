package plist

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestEncode(t *testing.T) {
	for _, test := range tests {
		t.Run(test.Name, func(t *testing.T) {
			for fmt, doc := range test.Documents {
				if test.SkipEncode[fmt] {
					continue
				}
				t.Run(fmt.String(), func(t *testing.T) {
					encoded, err := Marshal(test.Value, fmt)
					if err != nil {
						t.Error(err)
					}

					if !bytes.Equal(doc, encoded) {
						printype := "%s"
						if fmt == FormatBinary {
							printype = "%2x"
						}
						t.Logf("Value: %#v", test.Value)
						t.Logf("Expected: "+printype+"\n", doc)
						t.Logf("Received: "+printype+"\n", encoded)
						t.Fail()
					}
				})
			}
		})
	}
}

func ExampleEncoder_Encode() {
	type sparseBundleHeader struct {
		InfoDictionaryVersion string `plist:"CFBundleInfoDictionaryVersion"`
		BandSize              uint64 `plist:"band-size"`
		BackingStoreVersion   int    `plist:"bundle-backingstore-version"`
		DiskImageBundleType   string `plist:"diskimage-bundle-type"`
		Size                  uint64 `plist:"size"`
	}
	data := &sparseBundleHeader{
		InfoDictionaryVersion: "6.0",
		BandSize:              8388608,
		Size:                  4 * 1048576 * 1024 * 1024,
		DiskImageBundleType:   "com.apple.diskimage.sparsebundle",
		BackingStoreVersion:   1,
	}

	buf := &bytes.Buffer{}
	encoder := NewEncoder(buf, FormatXML)
	err := encoder.Encode(data)
	if err != nil {
		fmt.Println(err)
	}
	fmt.Println(buf.String())

	// Output: <?xml version="1.0" encoding="UTF-8"?>
	// <!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
	// <plist version="1.0"><dict><key>CFBundleInfoDictionaryVersion</key><string>6.0</string><key>band-size</key><integer>8388608</integer><key>bundle-backingstore-version</key><integer>1</integer><key>diskimage-bundle-type</key><string>com.apple.diskimage.sparsebundle</string><key>size</key><integer>4398046511104</integer></dict></plist>
}

func ExampleMarshal_xml() {
	type sparseBundleHeader struct {
		InfoDictionaryVersion string `plist:"CFBundleInfoDictionaryVersion"`
		BandSize              uint64 `plist:"band-size"`
		BackingStoreVersion   int    `plist:"bundle-backingstore-version"`
		DiskImageBundleType   string `plist:"diskimage-bundle-type"`
		Size                  uint64 `plist:"size"`
	}
	data := &sparseBundleHeader{
		InfoDictionaryVersion: "6.0",
		BandSize:              8388608,
		Size:                  4 * 1048576 * 1024 * 1024,
		DiskImageBundleType:   "com.apple.diskimage.sparsebundle",
		BackingStoreVersion:   1,
	}

	plist, err := MarshalIndent(data, FormatXML, "\t")
	if err != nil {
		fmt.Println(err)
	}
	fmt.Println(string(plist))

	// Output: <?xml version="1.0" encoding="UTF-8"?>
	// <!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
	// <plist version="1.0">
	// 	<dict>
	// 		<key>CFBundleInfoDictionaryVersion</key>
	// 		<string>6.0</string>
	// 		<key>band-size</key>
	// 		<integer>8388608</integer>
	// 		<key>bundle-backingstore-version</key>
	// 		<integer>1</integer>
	// 		<key>diskimage-bundle-type</key>
	// 		<string>com.apple.diskimage.sparsebundle</string>
	// 		<key>size</key>
	// 		<integer>4398046511104</integer>
	// 	</dict>
	// </plist>
}

func ExampleMarshal_gnustep() {
	type sparseBundleHeader struct {
		InfoDictionaryVersion string `plist:"CFBundleInfoDictionaryVersion"`
		BandSize              uint64 `plist:"band-size"`
		BackingStoreVersion   int    `plist:"bundle-backingstore-version"`
		DiskImageBundleType   string `plist:"diskimage-bundle-type"`
		Size                  uint64 `plist:"size"`
	}
	data := &sparseBundleHeader{
		InfoDictionaryVersion: "6.0",
		BandSize:              8388608,
		Size:                  4 * 1048576 * 1024 * 1024,
		DiskImageBundleType:   "com.apple.diskimage.sparsebundle",
		BackingStoreVersion:   1,
	}

	plist, err := MarshalIndent(data, FormatGNUstep, "\t")
	if err != nil {
		fmt.Println(err)
	}
	fmt.Println(string(plist))

	// Output: {
	// 	CFBundleInfoDictionaryVersion = 6.0;
	// 	band-size = <*I8388608>;
	// 	bundle-backingstore-version = <*I1>;
	// 	diskimage-bundle-type = com.apple.diskimage.sparsebundle;
	// 	size = <*I4398046511104>;
	// }
}

// The zero Format is not a format, and neither is any value past FormatGNUstep.
func TestInvalidEncodeFormatReturnsError(t *testing.T) {
	for _, format := range []Format{0, FormatGNUstep + 1, 99} {
		if data, err := Marshal(map[string]any{"a": 1}, format); err == nil {
			t.Errorf("Marshal with %v: got %q, want an error", format, data)
		}
		if err := NewEncoder(io.Discard, format).Encode(nil); err == nil || !strings.Contains(err.Error(), "format") {
			t.Errorf("Encode of nil with %v: got error %v, want the invalid format reported first", format, err)
		}
	}
}

func TestFormatString(t *testing.T) {
	want := map[Format]string{
		0:              "Format(0)",
		FormatXML:      "XML",
		FormatBinary:   "binary",
		FormatOpenStep: "OpenStep",
		FormatGNUstep:  "GNUstep",
		5:              "Format(5)",
	}
	for format, name := range want {
		if got := format.String(); got != name {
			t.Errorf("Format(%d).String() = %q, want %q", uint8(format), got, name)
		}
	}
}

func TestAstralRuneMarshal(t *testing.T) {
	const value = "grin \U0001F600 end"
	for _, f := range allFormats {
		b, err := Marshal(map[string]string{"e": value}, f)
		if err != nil {
			t.Fatalf("Marshal(%s): %v", f, err)
		}
		var out map[string]string
		if err := Unmarshal(b, &out); err != nil || out["e"] != value {
			t.Errorf("%s: decoded %q with error %v, want %q", f, out["e"], err, value)
		}
	}

	for _, f := range []Format{FormatOpenStep, FormatGNUstep} {
		data, err := Marshal(value, f)
		if want := `"grin \Ud83d\Ude00 end"`; err != nil || string(data) != want {
			t.Errorf("%s: encoded %s with error %v, want %s", f, data, err, want)
		}
	}
}

func TestIndentMustBeSpacesAndTabs(t *testing.T) {
	value := map[string][]string{"k": {"a", "b"}}
	for _, format := range allFormats {
		for _, indent := range []string{"", " ", "\t", "    ", " \t "} {
			data, err := MarshalIndent(value, format, indent)
			if err != nil {
				t.Errorf("%s with indent %q: %v", format, indent, err)
				continue
			}
			var got map[string][]string
			if err := Unmarshal(data, &got); err != nil || !reflect.DeepEqual(got, value) {
				t.Errorf("%s with indent %q: read back %v with error %v", format, indent, got, err)
			}
		}
		for _, indent := range []string{"x", "<", "--", "\n", "\r", " x", "\u00a0", "\u2028", "/*", "\x00"} {
			var buf bytes.Buffer
			enc := NewEncoder(&buf, format)
			enc.SetIndent(indent)
			if err := enc.Encode(value); err == nil || buf.Len() != 0 {
				t.Errorf("%s with indent %q: Encode wrote %q with error %v, want an error and no output", format, indent, buf.Bytes(), err)
			}
			if _, err := MarshalIndent(value, format, indent); err == nil {
				t.Errorf("%s with indent %q: MarshalIndent succeeded", format, indent)
			}
		}
	}
}

// shortWriter breaks the io.Writer contract: it takes at most limit bytes of a write and reports no error.
type shortWriter struct{ limit int }

func (w shortWriter) Write(b []byte) (int, error) {
	if len(b) > w.limit {
		return w.limit, nil
	}
	return len(b), nil
}

func TestEncodeReportsShortWrites(t *testing.T) {
	value := map[string]string{"key": strings.Repeat("v", 100)}
	for _, format := range allFormats {
		for _, limit := range []int{0, 1, 7} {
			if err := NewEncoder(shortWriter{limit}, format).Encode(value); !errors.Is(err, io.ErrShortWrite) {
				t.Errorf("%s to a writer that takes %d bytes: error %v, want %v", format, limit, err, io.ErrShortWrite)
			}
		}
		if err := NewEncoder(shortWriter{1 << 20}, format).Encode(value); err != nil {
			t.Errorf("%s to a writer that takes everything: %v", format, err)
		}
	}
}
