package plist

import (
	"bytes"
	"errors"
	"runtime"
	"strings"
	"testing"
)

// Depth tests nest past maxParseDepth but not deep enough to overflow, so they check for the depth error.

func checkLimitError(t *testing.T, err error, want limitError) {
	t.Helper()
	var syntaxErr *SyntaxError
	if err == nil || err.Error() != string(want) || !errors.Is(err, ErrLimitExceeded) || errors.As(err, &syntaxErr) {
		t.Fatalf("error %v, want %q wrapping ErrLimitExceeded", err, want)
	}
}

func TestXMLPlistDepthLimit(t *testing.T) {
	const n = maxParseDepth + 50
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0">`)
	for i := 0; i < n; i++ {
		b.WriteString("<array>")
	}
	b.WriteString("<string>x</string>")
	for i := 0; i < n; i++ {
		b.WriteString("</array>")
	}
	b.WriteString("</plist>")

	var out any
	err := Unmarshal([]byte(b.String()), &out)
	checkLimitError(t, err, errMaxDepthExceeded)
}

func TestTextPlistDepthLimit(t *testing.T) {
	const n = maxParseDepth + 50
	// OpenStep nested dictionaries: {a={a={a=...;};};}
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteString("{a=")
	}
	b.WriteString("x")
	for i := 0; i < n; i++ {
		b.WriteString(";}")
	}

	var out any
	err := Unmarshal([]byte(b.String()), &out)
	checkLimitError(t, err, errMaxDepthExceeded)
}

// buildDeepBplist constructs a binary plist whose top object is a chain of
// `depth` single-element arrays terminating in an ASCII string. Each array
// references the next via the object table, so the file is small but forces the
// binary parser to recurse `depth` levels.
func buildDeepBplist(depth int) []byte {
	// Object IDs: 0..depth-1 are arrays (0 = top, references 1, ... ), object
	// `depth` is the terminal ASCII string "x".
	numObjects := depth + 1
	// 2-byte offsets and 2-byte object refs so the file can exceed 255 bytes.
	header := []byte("bplist00")
	body := append([]byte(nil), header...)

	offsets := make([]int, numObjects)
	// Arrays: tag 0xA1 (array, count 1) followed by a 2-byte object ref.
	for i := 0; i < depth; i++ {
		offsets[i] = len(body)
		body = append(body, 0xA1, byte((i+1)>>8), byte(i+1))
	}
	// Terminal string "x": tag 0x51 (ASCII string, length 1) + 'x'.
	offsets[depth] = len(body)
	body = append(body, 0x51, 'x')

	// Offset table: 2 bytes per object (big-endian).
	offsetTableOffset := len(body)
	for _, off := range offsets {
		body = append(body, byte(off>>8), byte(off))
	}

	// Trailer (32 bytes): 5 unused, sortVersion, offsetIntSize, objectRefSize,
	// numObjects(8), topObject(8), offsetTableOffset(8).
	trailer := make([]byte, 32)
	trailer[6] = 2 // OffsetIntSize
	trailer[7] = 2 // ObjectRefSize
	putUint64BE(trailer[8:16], uint64(numObjects))
	putUint64BE(trailer[16:24], 0) // top object = 0
	putUint64BE(trailer[24:32], uint64(offsetTableOffset))
	body = append(body, trailer...)
	return body
}

func putUint64BE(b []byte, v uint64) {
	for i := 7; i >= 0; i-- {
		b[i] = byte(v)
		v >>= 8
	}
}

func TestBplistDepthLimit(t *testing.T) {
	// Keep depth small enough that all object offsets fit in one byte (<256)
	// but above maxParseDepth so the depth guard fires.
	depth := maxParseDepth + 10
	data := buildDeepBplist(depth)

	var out any
	err := Unmarshal(data, &out)
	checkLimitError(t, err, errMaxDepthExceeded)
}

// TestBplistTruncatedOffset confirms the bounds checks convert a crafted
// out-of-range read into a recoverable parse error rather than an out-of-bounds
// slice panic that would escape Decode.
func TestBplistShallowStillParses(t *testing.T) {
	// A small valid bplist (single array of one string) must still decode after
	// the hardening, guarding against an over-aggressive bounds/depth check.
	data := buildDeepBplist(2)
	var out any
	if err := Unmarshal(data, &out); err != nil {
		t.Fatalf("valid shallow bplist failed to decode: %v", err)
	}
}

func bplistCount(tag byte, n int) []byte {
	if n < 0xF {
		return []byte{tag | byte(n)}
	}
	return []byte{tag | 0xF, markerInt | 0x2, byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
}

func bplistArray(refs ...int) []byte {
	b := bplistCount(markerArray, len(refs))
	for _, ref := range refs {
		b = append(b, byte(ref>>8), byte(ref))
	}
	return b
}

var bplistLeaf = []byte{markerASCII | 1, 'x'}

func repeatRef(ref, n int) []int {
	refs := make([]int, n)
	for i := range refs {
		refs[i] = ref
	}
	return refs
}

// ids[i] is the index in objects that object ID i points to, so several IDs can share one encoding; ID 0 is the root.
func assembleBplist(objects [][]byte, ids []int) []byte {
	doc := []byte("bplist00")
	offsets := make([]int, len(objects))
	for i, object := range objects {
		offsets[i] = len(doc)
		doc = append(doc, object...)
	}

	tableOffset := len(doc)
	for _, id := range ids {
		off := offsets[id]
		doc = append(doc, byte(off>>24), byte(off>>16), byte(off>>8), byte(off))
	}

	trailer := make([]byte, 32)
	trailer[6] = 4
	trailer[7] = 2
	putUint64BE(trailer[8:16], uint64(len(ids)))
	putUint64BE(trailer[24:32], uint64(tableOffset))
	return append(doc, trailer...)
}

func sequentialIDs(n int) []int {
	ids := make([]int, n)
	for i := range ids {
		ids[i] = i
	}
	return ids
}

// doublingBplist nests levels arrays, each holding two references to the next one.
func doublingBplist(levels int) []byte {
	objects := make([][]byte, 0, levels+1)
	for i := 1; i <= levels; i++ {
		objects = append(objects, bplistArray(i, i))
	}
	objects = append(objects, bplistLeaf)
	return assembleBplist(objects, sequentialIDs(len(objects)))
}

// stagedChainBplist nests 300 arrays but lists the deepest third first, so no single descent passes 101 levels.
func stagedChainBplist() []byte {
	const links = 300
	objects := [][]byte{bplistArray(1+200, 1+100, 1)}
	for i := 0; i < links; i++ {
		objects = append(objects, bplistArray(i+2))
	}
	objects = append(objects, bplistLeaf)
	return assembleBplist(objects, sequentialIDs(len(objects)))
}

// overlappingBplist points count object IDs at the bytes of one array of count references.
func overlappingBplist(count int) []byte {
	leaf := count + 1
	objects := [][]byte{nil, bplistArray(repeatRef(leaf, count)...), bplistLeaf}
	ids := []int{0}
	refs := make([]int, count)
	for i := range refs {
		refs[i] = i + 1
		ids = append(ids, 1)
	}
	objects[0] = bplistArray(refs...)
	return assembleBplist(objects, append(ids, 2))
}

// aliasedBplist points count object IDs at the bytes of one string or data object.
func aliasedBplist(tag byte, units, unitSize, count int) []byte {
	object := append(bplistCount(tag, units), make([]byte, units*unitSize)...)
	ids := []int{0}
	refs := make([]int, count)
	for i := range refs {
		refs[i] = i + 1
		ids = append(ids, 1)
	}
	return assembleBplist([][]byte{bplistArray(refs...), object}, ids)
}

// sharedArrayBplist refers to one array of size strings from a root array, references times.
func sharedArrayBplist(references, size int) []byte {
	objects := [][]byte{
		bplistArray(repeatRef(1, references)...),
		bplistArray(repeatRef(2, size)...),
		bplistLeaf,
	}
	return assembleBplist(objects, sequentialIDs(len(objects)))
}

func TestBplistValueBudget(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want limitError
	}{
		{"two references per level", doublingBplist(21), errTooManyValues},
		{"object IDs sharing one encoding", overlappingBplist(2000), errTooManyValues},
		{"object IDs sharing one data object", aliasedBplist(markerData, 4096, 1, 2000), errTooManyValues},
		{"object IDs sharing one ASCII string", aliasedBplist(markerASCII, 4096, 1, 2000), errTooManyValues},
		{"object IDs sharing one UTF-16 string", aliasedBplist(markerUTF16, 2048, 2, 2000), errTooManyValues},
		{"shared array over the budget", sharedArrayBplist(6000, 100), errTooManyValues},
		{"depth reached through parsed objects", stagedChainBplist(), errMaxDepthExceeded},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out any
			checkLimitError(t, Unmarshal(tc.data, &out), tc.want)
		})
	}
}

func TestBplistSharedContainersWithinBudget(t *testing.T) {
	const references, size = 5000, 100

	var out [][]string
	if err := Unmarshal(sharedArrayBplist(references, size), &out); err != nil {
		t.Fatal(err)
	}
	if len(out) != references || len(out[references-1]) != size {
		t.Fatalf("decoded %d arrays, the last of %d strings; want %d arrays of %d", len(out), len(out[len(out)-1]), references, size)
	}
}

func TestBplistValueBudgetGrowsWithDocument(t *testing.T) {
	const elements = minValueBudget + 1000

	data, err := Marshal(make([]int, elements), FormatBinary)
	if err != nil {
		t.Fatal(err)
	}
	var out []int
	if err := Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if len(out) != elements {
		t.Fatalf("decoded %d elements, want %d", len(out), elements)
	}

	large := struct {
		Data  []byte
		ASCII string
		UTF16 string
	}{make([]byte, elements), strings.Repeat("a", elements), strings.Repeat("é", elements)}
	if data, err = Marshal(large, FormatBinary); err != nil {
		t.Fatal(err)
	}
	back := large
	back.Data, back.ASCII, back.UTF16 = nil, "", ""
	if err := Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Data) != elements || back.ASCII != large.ASCII || back.UTF16 != large.UTF16 {
		t.Fatalf("decoded %d bytes of data and strings of %d and %d bytes", len(back.Data), len(back.ASCII), len(back.UTF16))
	}
}

func TestBplistSharedDataWithinBudget(t *testing.T) {
	const references = 1000
	blob := make([]byte, 100000)

	shared := make([][]byte, references)
	for i := range shared {
		shared[i] = blob
	}
	data, err := Marshal(shared, FormatBinary)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > 2*len(blob) {
		t.Fatalf("the document is %d bytes, want the data stored once", len(data))
	}
	var out [][]byte
	if err := Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if len(out) != references || len(out[references-1]) != len(blob) {
		t.Fatalf("decoded %d values, want %d of %d bytes", len(out), references, len(blob))
	}
}

func allocatedBytes(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestDecodeMemoryIsProportionalToInput(t *testing.T) {
	const repeat = 20000
	const limit = 96 // allocated bytes per input byte

	tests := []struct {
		name     string
		document string
	}{
		{"text dictionaries", "(" + strings.Repeat("{},", repeat) + ")"},
		{"text arrays", "(" + strings.Repeat("(),", repeat) + ")"},
		{"text data", "(" + strings.Repeat("<>,", repeat) + ")"},
		{"text escapes", `"` + strings.Repeat(`a\n`, 5*repeat) + `"`},
		{"XML dictionaries", "<plist><array>" + strings.Repeat("<dict/>", repeat) + "</array></plist>"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(tc.document)
			var out any
			var err error
			allocated := allocatedBytes(func() { err = Unmarshal(data, &out) })
			if err != nil {
				t.Fatal(err)
			}
			perByte := allocated / uint64(len(data))
			t.Logf("%d bytes allocated for %d bytes of input (%d per byte)", allocated, len(data), perByte)
			if perByte > limit {
				t.Errorf("allocated %d bytes per input byte, want at most %d", perByte, limit)
			}
		})
	}
}

type textLength int

func (l *textLength) UnmarshalText(text []byte) error {
	*l = textLength(len(text))
	return nil
}

func TestSharedStringIsCopiedOnceForUnmarshalText(t *testing.T) {
	const size, references = 4096, 4000
	text := append(bplistCount(markerASCII, size), bytes.Repeat([]byte{'x'}, size)...)
	document := assembleBplist([][]byte{bplistArray(repeatRef(1, references)...), text}, sequentialIDs(2))

	var lengths []textLength
	var err error
	allocated := allocatedBytes(func() { err = Unmarshal(document, &lengths) })
	if err != nil || len(lengths) != references {
		t.Fatalf("decoded %d values with error %v", len(lengths), err)
	}
	for i, length := range lengths {
		if length != size {
			t.Fatalf("value %d: UnmarshalText got %d bytes, want %d", i, length, size)
		}
	}
	if limit := uint64(64 * len(document)); allocated > limit {
		t.Errorf("allocated %d bytes for a document of %d, want at most %d", allocated, len(document), limit)
	}

	var texts []string
	if err := Unmarshal(document, &texts); err != nil || len(texts) != references || len(texts[references-1]) != size {
		t.Errorf("into strings: decoded %d values with error %v", len(texts), err)
	}
	var keyed map[string]textLength
	dict := assembleBplist([][]byte{{markerDict | 1, 0, 1, 0, 1}, text}, sequentialIDs(2))
	if err := Unmarshal(dict, &keyed); err != nil || len(keyed) != 1 {
		t.Errorf("a string as its own key and value: decoded %d entries with error %v", len(keyed), err)
	}
}

func nestedXML(opening, closing string, depth int) []byte {
	return []byte("<plist>" + strings.Repeat(opening, depth) + "<true/>" + strings.Repeat(closing, depth) + "</plist>")
}

func TestDepthLimitCountsContainersInEveryFormat(t *testing.T) {
	documents := map[string]func(depth int) []byte{
		"XML arrays":       func(depth int) []byte { return nestedXML("<array>", "</array>", depth) },
		"XML dictionaries": func(depth int) []byte { return nestedXML("<dict><key>k</key>", "</dict>", depth) },
		"XML without a plist element": func(depth int) []byte {
			return []byte(strings.Repeat("<array>", depth) + "<true/>" + strings.Repeat("</array>", depth))
		},
		"XML with empty innermost array": func(depth int) []byte {
			return []byte("<plist>" + strings.Repeat("<array>", depth-1) + "<array/>" + strings.Repeat("</array>", depth-1) + "</plist>")
		},
		"XML plist elements inside the root": func(depth int) []byte {
			return []byte("<plist>" + strings.Repeat("<plist>", depth) + "<true/>" + strings.Repeat("</plist>", depth) + "</plist>")
		},
		"OpenStep arrays": func(depth int) []byte { return []byte(strings.Repeat("(", depth) + "x" + strings.Repeat(")", depth)) },
		"OpenStep dictionaries": func(depth int) []byte {
			return []byte(strings.Repeat("{k=", depth) + "x" + strings.Repeat(";}", depth))
		},
		"OpenStep empty innermost array": func(depth int) []byte {
			return []byte(strings.Repeat("(", depth) + strings.Repeat(")", depth))
		},
		"GNUstep arrays": func(depth int) []byte {
			return []byte(strings.Repeat("(", depth) + "<*BY>" + strings.Repeat(")", depth))
		},
		"strings file": func(depth int) []byte {
			return []byte("k = " + strings.Repeat("(", depth-1) + "x" + strings.Repeat(")", depth-1) + "; j = x;")
		},
		"binary arrays": buildDeepBplist,
	}
	for name, document := range documents {
		var got any
		if err := Unmarshal(document(maxParseDepth), &got); err != nil {
			t.Errorf("%s nested %d deep: %v", name, maxParseDepth, err)
		}
		if err := Unmarshal(document(maxParseDepth+1), &got); !errors.Is(err, ErrLimitExceeded) {
			t.Errorf("%s nested %d deep: error %v, want one that wraps ErrLimitExceeded", name, maxParseDepth+1, err)
		}
	}
}

func nestedSlices(depth int, leaf any) any {
	value := leaf
	for i := 0; i < depth; i++ {
		value = []any{value}
	}
	return value
}

type linkedNode struct {
	Name string
	Next *linkedNode `plist:",omitempty"`
}

func TestMarshalDepthLimit(t *testing.T) {
	for _, format := range allFormats {
		for _, leaf := range []any{"x", []any{}, map[string]any{}} {
			depth := maxParseDepth
			if leaf != "x" {
				depth--
			}
			data, err := Marshal(nestedSlices(depth, leaf), format)
			if err != nil {
				t.Errorf("%s: %d containers around %#v: %v", format, depth, leaf, err)
				continue
			}
			if err := Unmarshal(data, new(any)); err != nil {
				t.Errorf("%s: reading back %d containers around %#v: %v", format, depth, leaf, err)
			}
			if _, err := Marshal(nestedSlices(depth+1, leaf), format); !errors.Is(err, errTooDeep) || errors.Is(err, ErrLimitExceeded) {
				t.Errorf("%s: %d containers around %#v: error %v, want %v", format, depth+1, leaf, err, errTooDeep)
			}
		}

		// Outside the binary format a UID is a dictionary, which is one more level.
		_, err := Marshal(nestedSlices(maxParseDepth, UID(1)), format)
		if format == FormatBinary && err != nil || format != FormatBinary && !errors.Is(err, errTooDeep) {
			t.Errorf("%s: a UID in %d containers: error %v", format, maxParseDepth, err)
		}
		data, err := Marshal(nestedSlices(maxParseDepth-1, UID(1)), format)
		if err != nil {
			t.Errorf("%s: a UID in %d containers: %v", format, maxParseDepth-1, err)
		} else if err := Unmarshal(data, new(any)); err != nil {
			t.Errorf("%s: reading back a UID in %d containers: %v", format, maxParseDepth-1, err)
		}
	}
}

func TestMarshalValueThatContainsItself(t *testing.T) {
	node := &linkedNode{Name: "a"}
	node.Next = &linkedNode{Name: "b", Next: node}
	inMap := map[string]any{}
	inMap["self"] = inMap
	inSlice := make([]any, 1)
	inSlice[0] = inSlice
	type holder struct{ Self any }
	inStruct := &holder{}
	inStruct.Self = inStruct

	values := map[string]any{"linked structs": node, "map": inMap, "slice": inSlice, "struct in its own field": inStruct}
	for name, value := range values {
		for _, format := range allFormats {
			if data, err := Marshal(value, format); !errors.Is(err, errTooDeep) {
				t.Errorf("%s in %s: Marshal = %d bytes with error %v, want %v", name, format, len(data), err, errTooDeep)
			}
		}
	}

	// An Encoder is usable again after it has hit the limit.
	var buf bytes.Buffer
	enc := NewEncoder(&buf, FormatXML)
	if err := enc.Encode(inSlice); !errors.Is(err, errTooDeep) {
		t.Fatalf("Encode of a slice that contains itself: %v", err)
	}
	if err := enc.Encode(nestedSlices(maxParseDepth, "x")); err != nil {
		t.Errorf("Encode after a failed one: %v", err)
	}

	chain := &linkedNode{Name: "0"}
	for i, last := 1, chain; i < maxParseDepth; i++ {
		last.Next = &linkedNode{Name: "n"}
		last = last.Next
	}
	if _, err := Marshal(chain, FormatBinary); err != nil {
		t.Errorf("a list of %d linked structs: %v", maxParseDepth, err)
	}
}
