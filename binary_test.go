package plist

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"math"
	"reflect"
	"testing"
	"time"
	"unicode/utf8"
)

func int128Bplist(hi, lo uint64) []byte {
	object := make([]byte, 17)
	object[0] = markerInt | 4
	binary.BigEndian.PutUint64(object[1:], hi)
	binary.BigEndian.PutUint64(object[9:], lo)
	return singleObjectBplist(object...)
}

func TestBplistInt128(t *testing.T) {
	const ones = math.MaxUint64
	values := []struct {
		hi, lo uint64
		want   any
	}{
		{0, 5, int64(5)},
		{0, math.MaxInt64, int64(math.MaxInt64)},
		{0, 1 << 63, uint64(1 << 63)},
		{0, ones, uint64(ones)},
		{ones, ones, int64(-1)},
		{ones, 1 << 63, int64(math.MinInt64)},
	}
	for _, tc := range values {
		var got any
		if err := Unmarshal(int128Bplist(tc.hi, tc.lo), &got); err != nil || got != tc.want {
			t.Errorf("%#x:%#x: decoded %#v with error %v, want %#v", tc.hi, tc.lo, got, err, tc.want)
		}
	}

	tooLarge := [][2]uint64{{1, 5}, {0x0102030405060708, 0x090a0b0c0d0e0f10}, {ones, 5}, {ones, math.MaxInt64}, {1 << 63, 0}, {ones - 1, ones}}
	for _, tc := range tooLarge {
		var got any
		err := Unmarshal(int128Bplist(tc[0], tc[1]), &got)
		var syntaxErr *SyntaxError
		if !errors.As(err, &syntaxErr) || syntaxErr.Format != FormatBinary {
			t.Errorf("%#x:%#x: decoded %#v with error %v, want a binary syntax error", tc[0], tc[1], got, err)
		}
	}

	for _, value := range []uint64{1 << 63, ones} {
		var got uint64
		marshalThenUnmarshal(t, value, FormatBinary, &got)
		if got != value {
			t.Errorf("decoded %d, want %d", got, value)
		}
	}
}

func TestBplistSignedIntValues(t *testing.T) {
	bplist := []byte{
		'b', 'p', 'l', 'i', 's', 't', '0', '0',

		// Array (8 entries)
		0xA8,
		0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08,

		// 0xFFFFFFFFFFFFFF80 (MinInt8, sign extended)
		0x13, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x80,

		// 0x7F (MaxInt8)
		0x10, 0x7f,

		// 0xFFFFFFFFFFFF8000 (MinInt16, sign extended)
		0x13, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x80, 0x00,

		// 0x7FFF (MaxInt16)
		0x11, 0x7f, 0xff,

		// 0xFFFFFFFF80000000 (MinInt32, sign extended)
		0x13, 0xff, 0xff, 0xff, 0xff, 0x80, 0x00, 0x00, 0x00,

		// 0x7FFFFFFF (MaxInt32)
		0x12, 0x7f, 0xff, 0xff, 0xff,

		// 0x8000000000000000 (MinInt64)
		0x13, 0x80, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,

		// 0x7FFFFFFFFFFFFFFF (MaxInt64)
		0x13, 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,

		// Offset table
		0x08, 0x11, 0x1a, 0x1c, 0x25, 0x28, 0x31, 0x36, 0x3f,

		// Trailer
		0x00, 0x00, 0x00, 0x00, 0x00,
		0x00,
		0x01,
		0x01,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x09,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x48,
	}

	expectedValues := []int64{
		math.MinInt8,
		math.MaxInt8,
		math.MinInt16,
		math.MaxInt16,
		math.MinInt32,
		math.MaxInt32,
		math.MinInt64,
		math.MaxInt64,
	}

	d := newBinaryParser(bplist)
	pval, _ := d.parseDocument()
	parsedValues := pval.(*cfArray).values
	for i, cfv := range parsedValues {
		value := int64(cfv.(*cfInteger).value)
		if value != expectedValues[i] {
			t.Error("Expected", expectedValues[i], "received", value)
		}
	}
}

func TestBplistLatin1ToUTF16(t *testing.T) {
	expectedPrefix := []byte{0x62, 0x70, 0x6c, 0x69, 0x73, 0x74, 0x30, 0x30, 0xd1, 0x01, 0x02, 0x51, 0x5f, 0x6f, 0x10, 0x80}
	expectedPostfix := []byte{0x00, 0x08, 0x00, 0x0b, 0x00, 0x0d, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x02, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x03, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x10}
	expectedBuf := bytes.NewBuffer(expectedPrefix)

	sBuf := &bytes.Buffer{}
	for i := uint16(0xc280); i <= 0xc2bf; i++ {
		binary.Write(sBuf, binary.BigEndian, i)
		binary.Write(expectedBuf, binary.BigEndian, i-0xc200)
	}

	for i := uint16(0xc380); i <= 0xc3bf; i++ {
		binary.Write(sBuf, binary.BigEndian, i)
		binary.Write(expectedBuf, binary.BigEndian, i-0xc300+0x0040)
	}

	expectedBuf.Write(expectedPostfix)

	var buf bytes.Buffer
	encoder := NewEncoder(&buf, FormatBinary)

	data := map[string]string{
		"_": sBuf.String(),
	}
	if err := encoder.Encode(data); err != nil {
		t.Error(err.Error())
	}

	if !bytes.Equal(buf.Bytes(), expectedBuf.Bytes()) {
		t.Error("Expected", expectedBuf.Bytes(), "received", buf.Bytes())
		return
	}
}

func TestBplistNonPowerOfTwoOffsetIntSizes(t *testing.T) {
	bplist := []byte{
		'b', 'p', 'l', 'i', 's', 't', '0', '0',

		// Array (2 entries)
		0xA2,
		0x01, 0x02,

		// 0xFFFFFFFFFFFFFF80 (MinInt8, sign extended)
		0x13, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x80,

		// 0x7F (MaxInt8)
		0x10, 0x7f,

		// Offset table (each entry is 3 bytes)
		0x00, 0x00, 0x08,
		0x00, 0x00, 0x0b,
		0x00, 0x00, 0x14,

		// Trailer
		0x00, 0x00, 0x00, 0x00, 0x00,
		0x00,
		0x03,
		0x01,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x03,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x16,
	}

	d := newBinaryParser(bplist)
	_, err := d.parseDocument()
	if err != nil {
		t.Error("Unexpected error", err)
	}
}

func TestBplistDecodedValuesDoNotShareMemory(t *testing.T) {
	const text = "the string that follows the data"
	data, err := Marshal(map[string]any{"a": []byte{1, 2, 3, 4}, "b": text}, FormatBinary)
	if err != nil {
		t.Fatal(err)
	}

	var out struct {
		A []byte `plist:"a"`
		B string `plist:"b"`
	}
	if err := Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}

	grown := append(out.A, bytes.Repeat([]byte{0xFF}, len(data))...)
	if out.B != text {
		t.Errorf("appending to the decoded data changed the decoded string to %q", out.B)
	}
	if !bytes.Equal(grown[:4], []byte{1, 2, 3, 4}) {
		t.Errorf("decoded data = %v, want [1 2 3 4]", grown[:4])
	}

	if data, err = Marshal([][]byte{{1, 2, 3}, {1, 2, 3}}, FormatBinary); err != nil {
		t.Fatal(err)
	}
	var equal [][]byte
	if err := Unmarshal(data, &equal); err != nil {
		t.Fatal(err)
	}
	first, second := append(equal[0], 4), append(equal[1], 5)
	if first[3] != 4 || second[3] != 5 {
		t.Errorf("appending to equal data gave %v and %v, want [1 2 3 4] and [1 2 3 5]", first, second)
	}
}

func TestBplistDataWithEqualChecksums(t *testing.T) {
	first, second := []byte("plumless"), []byte("buckeroo")
	if crc32.ChecksumIEEE(first) != crc32.ChecksumIEEE(second) {
		t.Fatal("the test needs two values with one CRC-32 checksum")
	}

	want := [][]byte{first, second, first, []byte("other"), second}
	data, err := Marshal(want, FormatBinary)
	if err != nil {
		t.Fatal(err)
	}
	var got [][]byte
	if err := Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("decoded %q, want %q", got, want)
	}

	var root []byte
	if data, err = Marshal(second, FormatBinary); err != nil {
		t.Fatal(err)
	}
	if err := Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(root, second) {
		t.Errorf("decoded %q, want %q", root, second)
	}
}

func TestBplistDatesOutsideUnixNanoRange(t *testing.T) {
	dates := []time.Time{
		{},
		time.Date(1, 1, 1, 0, 0, 0, 500000000, time.UTC),
		time.Date(1600, 2, 29, 12, 30, 15, 0, time.UTC),
		time.Date(1677, 9, 21, 0, 12, 43, 0, time.UTC),
		time.Date(2262, 4, 11, 23, 47, 17, 0, time.UTC),
		time.Date(3000, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC),
	}
	for _, want := range dates {
		data, err := Marshal(want, FormatBinary)
		if err != nil {
			t.Fatal(err)
		}
		var got time.Time
		if err := Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if !got.Equal(want) {
			t.Errorf("decoded %v, want %v", got, want)
		}
	}

	data, err := Marshal(time.Time{}, FormatBinary)
	if err != nil {
		t.Fatal(err)
	}
	if seconds := math.Float64frombits(binary.BigEndian.Uint64(data[9:])); seconds != -63113904000 {
		t.Errorf("the zero time is stored as %v seconds from 2001, want -63113904000", seconds)
	}
}

func TestBplistRealsAreUniquedByBits(t *testing.T) {
	negativeZero := math.Copysign(0, -1)
	want := []any{0.0, negativeZero, math.NaN(), float32(0), float32(negativeZero), float32(math.NaN()), math.NaN(), 0.0}

	data, err := Marshal(map[string]any{"reals": want}, FormatBinary)
	if err != nil {
		t.Fatal(err)
	}
	// Decoding into any gives float64 for both widths, so the parser's own values are checked.
	root, err := newBinaryParser(data).parseDocument()
	if err != nil {
		t.Fatal(err)
	}
	got := root.(*cfDict).values[0].(*cfArray).values
	if len(got) != len(want) {
		t.Fatalf("decoded %d reals, want %d", len(got), len(want))
	}
	for i := range want {
		if realBits(got[i]) != realBits(want[i]) {
			t.Errorf("real %d decoded as %#v, want %#v", i, got[i], want[i])
		}
	}
}

func realBits(v any) string {
	switch v := v.(type) {
	case float64:
		return fmt.Sprintf("float64 %016x", math.Float64bits(v))
	case float32:
		return fmt.Sprintf("float32 %08x", math.Float32bits(v))
	case *cfReal:
		if v.is32 {
			return realBits(float32(v.value))
		}
		return realBits(v.value)
	}
	return fmt.Sprintf("%T", v)
}

func singleObjectBplist(object ...byte) []byte {
	return assembleBplist([][]byte{object}, []int{0})
}

func TestUIDRange(t *testing.T) {
	valid := map[string][]byte{
		"1 byte":                    singleObjectBplist(markerUID, 7),
		"4 bytes":                   singleObjectBplist(markerUID|3, 0xFF, 0xFF, 0xFF, 0xFF),
		"8 bytes":                   singleObjectBplist(markerUID|7, 0, 0, 0, 0, 0, 0, 0, 7),
		"16 bytes":                  singleObjectBplist(markerUID|15, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 7),
		"XML":                       []byte("<plist><dict><key>CF$UID</key><integer>4294967295</integer></dict></plist>"),
		"GNUstep":                   []byte("{CF$UID = <*I4294967295>;}"),
		"OpenStep":                  []byte("{CF$UID = 4294967295;}"),
		"XML integer into a UID":    []byte("<plist><integer>4294967295</integer></plist>"),
		"binary integer into a UID": singleObjectBplist(markerInt|2, 0xFF, 0xFF, 0xFF, 0xFF),
	}
	for name, document := range valid {
		var got UID
		if err := Unmarshal(document, &got); err != nil || got == 0 {
			t.Errorf("%s: decoded %d with error %v", name, got, err)
		}
	}

	malformed := map[string][]byte{
		"5 bytes":           singleObjectBplist(markerUID|7, 0, 0, 0, 1, 0, 0, 0, 0),
		"high half":         singleObjectBplist(markerUID|15, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 7),
		"XML, 33 bits":      []byte("<plist><dict><key>CF$UID</key><integer>4294967296</integer></dict></plist>"),
		"XML, negative":     []byte("<plist><dict><key>CF$UID</key><integer>-1</integer></dict></plist>"),
		"GNUstep, 33 bits":  []byte("{CF$UID = <*I4294967296>;}"),
		"GNUstep, negative": []byte("{CF$UID = <*I-1>;}"),
	}
	for name, document := range malformed {
		var got any
		err := Unmarshal(document, &got)
		var syntaxErr *SyntaxError
		if !errors.As(err, &syntaxErr) || !errors.Is(err, errUIDRange) {
			t.Errorf("%s: decoded %v with error %v, want a syntax error for the UID", name, got, err)
		}
	}

	// In OpenStep the number is a string, and the dictionary can be the caller's own.
	var kept any
	if err := Unmarshal([]byte("{CF$UID = 4294967296;}"), &kept); err != nil || !reflect.DeepEqual(kept, map[string]any{"CF$UID": "4294967296"}) {
		t.Errorf("OpenStep dictionary with a large number: decoded %#v with error %v", kept, err)
	}

	for _, document := range []string{"<plist><integer>4294967296</integer></plist>", "<plist><integer>-1</integer></plist>"} {
		var typeErr *UnmarshalTypeError
		if err := Unmarshal([]byte(document), new(UID)); !errors.As(err, &typeErr) {
			t.Errorf("%s into a UID: error %v, want an UnmarshalTypeError", document, err)
		}
	}

	for _, format := range allFormats {
		if _, err := Marshal(UID(math.MaxUint32), format); err != nil {
			t.Errorf("%s: largest UID: %v", format, err)
		}
		for _, value := range []any{UID(math.MaxUint32 + 1), []UID{1 << 40}, struct{ U UID }{math.MaxUint64}} {
			if data, err := Marshal(value, format); !errors.Is(err, errUIDRange) {
				t.Errorf("%s: Marshal(%v) = %q with error %v, want %v", format, value, data, err, errUIDRange)
			}
		}
	}
}

func TestBplistVersion(t *testing.T) {
	document := singleObjectBplist(markerTrue)
	for _, version := range []string{"00", "01"} {
		copy(document[6:], version)
		var got bool
		if err := Unmarshal(document, &got); err != nil || !got {
			t.Errorf("version %q: decoded %v with error %v", version, got, err)
		}
	}
	// In uint8 arithmetic, as v1 computed it, each of these is version 0 or 1.
	for _, version := range []string{"1&", "1'", "02", "10", "0a", "\x00\x00", "  "} {
		copy(document[6:], version)
		var syntaxErr *SyntaxError
		if err := Unmarshal(document, new(any)); !errors.As(err, &syntaxErr) || syntaxErr.Format != FormatBinary {
			t.Errorf("version %q: error %v, want a binary syntax error", version, err)
		}
	}
}

func TestBplistMalformedObjects(t *testing.T) {
	inHeader := singleObjectBplist(markerTrue)
	copy(inHeader[len(inHeader)-binaryTrailerSize-4:], []byte{0, 0, 0, 4})

	malformed := map[string][]byte{
		"object inside the header":           inHeader,
		"date marker with a 4-byte size":     singleObjectBplist(markerDate|2, 0, 0, 0, 0, 0, 0, 0, 0),
		"date marker without a size":         singleObjectBplist(markerDate, 0, 0, 0, 0, 0, 0, 0, 0),
		"count that is a string":             singleObjectBplist(markerArray|0xF, markerASCII|1, 'x'),
		"count that is a boolean":            singleObjectBplist(markerData|0xF, markerTrue),
		"count with a high half":             singleObjectBplist(markerData|0xF, markerInt|4, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0),
		"negative count":                     singleObjectBplist(markerData|0xF, markerInt|3, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF),
		"integer that runs into the table":   singleObjectBplist(markerInt|3, 1),
		"real that runs into the table":      singleObjectBplist(markerReal|3, 0, 0),
		"date that runs into the table":      singleObjectBplist(markerDate|3, 0),
		"UID that runs into the table":       singleObjectBplist(markerUID|7, 0),
		"count that runs into the table":     singleObjectBplist(markerData|0xF, markerInt|3, 0),
		"long integer that runs past it all": singleObjectBplist(markerInt | 4),
	}
	for name, document := range malformed {
		var got any
		err := Unmarshal(document, &got)
		var syntaxErr *SyntaxError
		if !errors.As(err, &syntaxErr) || syntaxErr.Format != FormatBinary {
			t.Errorf("%s: decoded %#v with error %v, want a binary syntax error", name, got, err)
		}
	}

	valid := map[string][]byte{
		"8-byte integer at the end":  singleObjectBplist(markerInt|3, 0, 0, 0, 0, 0, 0, 0, 7),
		"16-byte integer at the end": singleObjectBplist(markerInt|4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 7),
		"count as a 1-byte integer":  singleObjectBplist(append([]byte{markerData | 0xF, markerInt, 15}, make([]byte, 15)...)...),
		"count as an 8-byte integer": singleObjectBplist(append([]byte{markerData | 0xF, markerInt | 3, 0, 0, 0, 0, 0, 0, 0, 15}, make([]byte, 15)...)...),
	}
	for name, document := range valid {
		if err := Unmarshal(document, new(any)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func dateBplist(seconds float64) []byte {
	object := make([]byte, 9)
	object[0] = markerDate | 3
	binary.BigEndian.PutUint64(object[1:], math.Float64bits(seconds))
	return singleObjectBplist(object...)
}

func TestBplistDateRange(t *testing.T) {
	for _, seconds := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 1e300, -1e300, math.MaxFloat64, 1 << 63, -(1 << 63), math.Nextafter(1<<62, math.Inf(1))} {
		var got any
		err := Unmarshal(dateBplist(seconds), &got)
		var syntaxErr *SyntaxError
		if !errors.As(err, &syntaxErr) || syntaxErr.Format != FormatBinary {
			t.Errorf("date %v: decoded %v with error %v, want a binary syntax error", seconds, got, err)
		}
	}

	dates := map[float64]time.Time{
		0:            time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC),
		-63114076800: time.Date(0, 12, 30, 0, 0, 0, 0, time.UTC),
		63113904000:  time.Date(4001, 1, 1, 0, 0, 0, 0, time.UTC),
		0.5:          time.Date(2001, 1, 1, 0, 0, 0, 500000000, time.UTC),
		-0.5:         time.Date(2000, 12, 31, 23, 59, 59, 500000000, time.UTC),
		1 << 62:      time.Unix(1<<62+appleEpochOffset, 0),
		-(1 << 62):   time.Unix(-(1<<62)+appleEpochOffset, 0),
	}
	for seconds, want := range dates {
		var got time.Time
		if err := Unmarshal(dateBplist(seconds), &got); err != nil || !got.Equal(want) {
			t.Errorf("date %v: decoded %v with error %v, want %v", seconds, got, err, want)
		}
	}
}

func TestBplistDateKeepsItsFraction(t *testing.T) {
	// A float64 this size has steps of 2^-23 seconds, which adding the 1970 epoch as a float would round away.
	const step = 1.0 / (1 << 23)
	for _, steps := range []float64{1, 3, 1000001, 8388607} {
		seconds := 700000000 + steps*step
		want := time.Unix(700000000+appleEpochOffset, int64(math.Round(steps*step*1e9)))
		var got time.Time
		if err := Unmarshal(dateBplist(seconds), &got); err != nil || !got.Equal(want) {
			t.Errorf("date %v: decoded %v with error %v, want %v", seconds, got.UTC(), err, want.UTC())
		}
	}
}

func TestBplistDateRoundTrip(t *testing.T) {
	dates := []time.Time{
		time.Date(2116, 2, 21, 0, 53, 21, 0, time.UTC),
		time.Date(2200, 1, 1, 23, 47, 1, 0, time.UTC),
		time.Date(2261, 12, 31, 23, 59, 59, 0, time.UTC),
		time.Date(1700, 1, 1, 0, 0, 1, 0, time.UTC),
		time.Date(2024, 5, 6, 7, 8, 9, 500000000, time.UTC),
		time.Date(2024, 5, 6, 7, 8, 9, 250000000, time.UTC),
		time.Date(1999, 12, 31, 23, 59, 59, 750000000, time.UTC),
	}
	for _, want := range dates {
		var got time.Time
		marshalThenUnmarshal(t, want, FormatBinary, &got)
		if !got.Equal(want) {
			t.Errorf("decoded %v, want %v", got.Format(time.RFC3339Nano), want.Format(time.RFC3339Nano))
		}
	}

	// A float64 of this size has steps of 119 or 238 ns, so other fractions come back as the nearest step.
	want := time.Date(2024, 5, 6, 7, 8, 9, 123456789, time.UTC)
	var got time.Time
	marshalThenUnmarshal(t, want, FormatBinary, &got)
	if diff := got.Sub(want); diff < -120 || diff > 120 {
		t.Errorf("decoded %v, which is %v from %v", got.Format(time.RFC3339Nano), diff, want.Format(time.RFC3339Nano))
	}
}

func TestBplistASCIIStringWithHighBytes(t *testing.T) {
	tests := map[string]string{
		"caf\xe9":               "caf\u00e9",
		"\x80\xff":              "\u0080\u00ff",
		"caf\xc3\xa9":           "caf\u00c3\u00a9",
		"plain":                 "plain",
		"":                      "",
		"a\x00b":                "a\x00b",
		"\xa0 nbsp, \xd7, \xf7": "\u00a0 nbsp, \u00d7, \u00f7",
	}
	for raw, want := range tests {
		object := append([]byte{markerASCII | 0xF, markerInt, byte(len(raw))}, raw...)
		var got string
		if err := Unmarshal(singleObjectBplist(object...), &got); err != nil || got != want {
			t.Errorf("%q: decoded %q with error %v, want %q", raw, got, err, want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("%q: decoded %q, which is not valid UTF-8", raw, got)
		}
	}

	key := append([]byte{markerASCII | 2}, "k\xe9"...)
	document := assembleBplist([][]byte{{markerDict | 1, 0, 1, 0, 2}, key, {markerTrue}}, sequentialIDs(3))
	var dict map[string]bool
	if err := Unmarshal(document, &dict); err != nil || !dict["k\u00e9"] {
		t.Errorf("dictionary key: decoded %v with error %v", dict, err)
	}
}
