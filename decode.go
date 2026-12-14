package plist

import (
	"bytes"
	"encoding"
	"io"
	"math"
	"reflect"
	"strconv"
	"time"
)

// A Decoder reads a property list from an input stream.
type Decoder struct {
	reader        io.Reader
	format        Format
	coerceStrings bool
	callbacks     int // UnmarshalPlist callbacks that have not returned
}

// NewDecoder returns a Decoder that reads from r.
func NewDecoder(r io.Reader) *Decoder {
	return &Decoder{reader: r}
}

// Decode reads the input stream from its current position to its end, parses what it read as one
// property list and stores the result in the value pointed to by v, following the rules of Unmarshal.
// If the stream holds no more input, Decode returns io.EOF.
//
// Decode holds the whole document in memory while it parses it. To read a property list that is
// part of a larger stream, give NewDecoder a reader limited to that part, as io.LimitReader and
// io.SectionReader are.
func (d *Decoder) Decode(v any) error {
	data, err := io.ReadAll(d.reader)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return io.EOF
	}
	return d.decode(data, v)
}

// Format returns the format of the property list that Decode parsed most recently, or zero before
// the first one. A Decode that fails to parse its input leaves it unchanged.
func (d *Decoder) Format() Format {
	return d.format
}

func (d *Decoder) decode(data []byte, v any) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = recovered(r)
		}
	}()

	root, format, err := parse(data)
	if err != nil {
		return err
	}
	d.format = format
	// OpenStep property lists can only store strings, so numbers, booleans and dates are parsed out of them.
	d.coerceStrings = format == FormatOpenStep
	d.unmarshalInto(root, v)
	return nil
}

func parse(data []byte) (cfValue, Format, error) {
	switch {
	case bytes.HasPrefix(data, binaryMagic):
		root, err := newBinaryParser(data).parseDocument()
		return root, FormatBinary, err
	case startsWithTag(data):
		root, err := newXMLParser(data).parseDocument()
		if _, notXML := err.(notXMLError); !notXML {
			return root, FormatXML, err
		}
	}
	p := newTextParser(data)
	root, err := p.parseDocument()
	return root, p.format, err
}

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// XML is tried only for documents that start with '<': a text plist may hold XML tags inside its strings.
func startsWithTag(data []byte) bool {
	data = bytes.TrimLeft(bytes.TrimPrefix(data, utf8BOM), " \t\r\n")
	return len(data) > 0 && data[0] == '<'
}

// Unmarshal parses the property list in data and stores the result in the value pointed to by v.
// It detects the format from the document itself; a Decoder reports which format it found.
//
// If v is nil or not a pointer, Unmarshal returns an error.
//
// Unmarshal uses the inverse of the type encodings that Marshal uses, allocating maps, slices and
// pointers as necessary:
//
//   - A dictionary is stored in a struct or in a map whose key type is a string type. Keys are matched
//     to struct fields by the names Marshal would write, case-sensitively, and a key without a field
//     is ignored. A nil embedded pointer is allocated for a key that needs it, which is an error if
//     its struct type is unexported. Entries are added to a map that already has some.
//   - An array is stored in a slice or an array. Either is replaced by one that holds just its elements:
//     an empty array gives an empty slice that is not nil, and the elements of a Go array past them are
//     zero. A Go array that is too short for them is an error.
//   - Data is stored in a slice or an array of bytes, and the bytes of a Go array past it are zero.
//     A binary property list can store equal data once and refer to it from several places; the
//     slices decoded from it then share memory, so copy such a slice before changing its bytes.
//   - A date is stored in a time.Time.
//   - A string is stored in a string, or passed to UnmarshalText if the value implements
//     encoding.TextUnmarshaler. A binary property list can store a string once and refer to it from
//     several places; UnmarshalText is then given the same bytes each time, and must not change them.
//
// To decode into an interface value that holds a non-nil pointer, Unmarshal decodes into the value
// the pointer points to. Into any other empty interface value, it stores one of the following:
//
//	string, bool
//	int64, or uint64 for integers above math.MaxInt64
//	float64
//	time.Time, for dates
//	plist.UID for "CoreFoundation Keyed Archiver UIDs" (convertible to uint64)
//	[]byte, for plist data
//	[]any, for plist arrays
//	map[string]any, for plist dictionaries
//
// If a property list value is not appropriate for the Go value it is stored in, Unmarshal stops and
// returns an error. So does a number outside the range of its target type; a real stored in a float32
// is rounded to float32 precision.
//
// A binary property list can hold a 128-bit integer, which is how CoreFoundation writes the numbers from
// 2^63 to 2^64-1. Go has no such type, so a 128-bit integer outside the range -2^63 to 2^64-1 makes the
// document malformed.
//
// An OpenStep property list stores every value as a string. Unmarshal parses such a string as the
// number, boolean or date that the Go value it is stored in needs: integers in decimal and in the range
// of the target type, reals with strconv.ParseFloat, booleans with strconv.ParseBool, and dates in the
// layout "2006-01-02 15:04:05 -0700".
//
// If a dictionary has a key twice, Unmarshal keeps the value CoreFoundation keeps: the last one in an XML
// or a text document, and the first one in a binary document.
//
// Unmarshal recognizes a binary property list by its magic number. It reads a document as XML if the
// first character after an optional byte order mark and white space is '<', and as OpenStep or GNUstep
// text otherwise, or if the first XML element is not one a property list has. Empty input, or a byte order
// mark alone, is not a property list, while white space or a comment alone is an empty dictionary. An XML document is not
// well-formed if it ends before its root element closes, if its plist element holds more than one value,
// if a key in a dictionary has no value, if anything but white space, comments and processing
// instructions stands between its elements, or if an element that holds a value has more in it than text.
// A date has the form 2006-01-02T15:04:05Z, and a real is a decimal number, "nan", or "inf" or "infinity"
// with an optional sign. An element name with a namespace prefix is not a property list element.
//
// In OpenStep and GNUstep strings, a \U escape stands for a UTF-16 code unit, so a character above
// U+FFFF takes two of them. Two escapes are read as the format of the document has them, and a text
// document is a GNUstep one if a GNUstep value such as <*I5> stands anywhere in it. In an OpenStep
// document an octal escape stands for a byte in the NeXTSTEP encoding, as in CoreFoundation: \351 is Ø,
// and \376 and \377 stand for nothing and are malformed. In a GNUstep document it stands for the
// character of that number, so \351 is é, and \u is read like \U.
//
// Unmarshal returns a *SyntaxError for a document that is not a well-formed property list, and an
// *UnmarshalTypeError for a value that does not fit the Go value that takes its place: a value of
// another type, a number out of its range, an array longer than a Go array, a dictionary for a map
// whose keys are not strings, or an OpenStep string that does not parse as the value it is stored in.
// An error of an UnmarshalPlist or UnmarshalText method is returned so that errors.Is and errors.As find
// it, and a panic in one is not recovered. An UnmarshalPlist method must not pass its own receiver to the callback it is given, which
// would call the method again without end; the callback returns an error once such calls nest too deeply.
//
// Unmarshal limits the work a document can ask for, and the error for a document over a limit wraps
// ErrLimitExceeded. Arrays and dictionaries may be nested only so deep, in every format. A binary property
// list has a budget, the larger of its size in bytes and a fixed allowance. It is over the limit if reading
// its objects takes more object references and bytes of strings and data than the budget, which happens
// only when objects overlap, or if it expands to more values than the budget once every reference to a
// shared object is followed. A binary property list that shares no containers stays within the budget
// whatever its size. Today the depth is 128 and the allowance 524288; neither number is part of the API.
func Unmarshal(data []byte, v any) error {
	var d Decoder
	return d.decode(data, v)
}

func settable(dst reflect.Value) reflect.Value {
	if !dst.CanSet() {
		panic(plistError{errNotSettable})
	}
	return dst
}

func (d *Decoder) unmarshalInto(src cfValue, v any) {
	target := reflect.ValueOf(v)
	if target.Kind() != reflect.Ptr || target.IsNil() {
		panic(plistError{&invalidTargetError{typ: reflect.TypeOf(v)}})
	}
	d.unmarshal(src, target)
}

var (
	uidType    = reflect.TypeOf(UID(0))
	stringType = reflect.TypeOf("")
)

func isEmptyInterface(v reflect.Value) bool {
	return v.Kind() == reflect.Interface && v.NumMethod() == 0
}

func (d *Decoder) unmarshalUnmarshaler(src cfValue, u Unmarshaler) {
	err := u.UnmarshalPlist(func(i any) (err error) {
		defer func() {
			d.callbacks--
			if r := recover(); r != nil {
				err = recovered(r)
			}
		}()
		// A method that hands its own receiver to the callback would otherwise recurse until the stack overflows.
		d.callbacks++
		if d.callbacks > maxIndirections {
			panic(plistError{errUnmarshalerCycle})
		}
		d.unmarshalInto(src, i)
		return err
	})
	if err != nil {
		panic(plistError{err})
	}
}

func (d *Decoder) unmarshalTextUnmarshaler(text []byte, tu encoding.TextUnmarshaler) {
	err := tu.UnmarshalText(text)
	if err != nil {
		panic(plistError{err})
	}
}

func (d *Decoder) unmarshalTime(date cfDate, dst reflect.Value) {
	settable(dst).Set(reflect.ValueOf(time.Time(date)))
}

func (d *Decoder) unmarshalCoerced(s string, dst reflect.Value) {
	check := func(err error) {
		if err != nil {
			panic(plistError{&UnmarshalTypeError{Value: "string", Type: dst.Type()}})
		}
	}
	switch dst.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		i, err := strconv.ParseInt(s, 10, dst.Type().Bits())
		check(err)
		settable(dst).SetInt(i)
		return
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		i, err := strconv.ParseUint(s, 10, dst.Type().Bits())
		check(err)
		settable(dst).SetUint(i)
		return
	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(s, dst.Type().Bits())
		check(err)
		settable(dst).SetFloat(f)
		return
	case reflect.Bool:
		b, err := strconv.ParseBool(s)
		check(err)
		settable(dst).SetBool(b)
		return
	case reflect.Struct:
		if dst.Type() == timeType {
			t, err := time.Parse(textDateLayout, s)
			check(err)
			settable(dst).Set(reflect.ValueOf(t.In(time.UTC)))
			return
		}
		fallthrough
	default:
		panic(plistError{&UnmarshalTypeError{Value: "string", Type: dst.Type()}})
	}
}

// openStepUID returns the UID that a dictionary of an OpenStep document stands for. Only the decoder
// can tell: a text document shows its format once it is read to the end.
func (d *Decoder) openStepUID(src cfValue) cfValue {
	if dict, ok := src.(*cfDict); ok && d.coerceStrings {
		if uid, ok := dict.stringUID(); ok {
			return uid
		}
	}
	return src
}

// indirect follows pointers, allocating nil ones, and the non-nil pointer an interface holds.
// It follows each such pointer once, so that an interface that leads back to itself is replaced.
func indirect(dst reflect.Value) reflect.Value {
	var followed []reflect.Value
	for {
		if dst.Kind() == reflect.Interface && !dst.IsNil() {
			if held := dst.Elem(); held.Kind() == reflect.Ptr && !held.IsNil() && !containsPointer(followed, held) {
				followed = append(followed, held)
				dst = held
				continue
			}
		}
		if dst.Kind() != reflect.Ptr {
			return dst
		}
		if dst.IsNil() {
			settable(dst).Set(reflect.New(dst.Type().Elem()))
		}
		dst = dst.Elem()
	}
}

func containsPointer(pointers []reflect.Value, p reflect.Value) bool {
	for _, q := range pointers {
		if q.Type() == p.Type() && q.Pointer() == p.Pointer() {
			return true
		}
	}
	return false
}

func (d *Decoder) unmarshal(src cfValue, dst reflect.Value) {
	if src == nil {
		return
	}
	if !dst.IsValid() {
		panic(plistError{errNotSettable})
	}
	src = d.openStepUID(src)

	dst = indirect(dst)
	if isEmptyInterface(dst) {
		v := d.valueInterface(src)
		settable(dst).Set(reflect.ValueOf(v))
		return
	}

	incompatibleTypeError := &UnmarshalTypeError{Value: src.typeName(), Type: dst.Type()}

	if u, ok := implementation[Unmarshaler](dst); ok {
		d.unmarshalUnmarshaler(src, u)
		return
	}

	// A date goes into a time.Time only; it is never handed to UnmarshalText.
	if date, ok := src.(cfDate); ok {
		if dst.Type() == timeType {
			d.unmarshalTime(date, dst)
			return
		}
		panic(plistError{incompatibleTypeError})
	}

	if dst.Type() != timeType {
		if tu, ok := implementation[encoding.TextUnmarshaler](dst); ok {
			switch src := src.(type) {
			case cfString:
				d.unmarshalTextUnmarshaler([]byte(src), tu)
			case *cfSharedString:
				d.unmarshalTextUnmarshaler(src.bytes(), tu)
			default:
				panic(plistError{incompatibleTypeError})
			}
			return
		}
	}

	typ := dst.Type()

	switch src := src.(type) {
	case cfString:
		if dst.Kind() == reflect.String {
			settable(dst).SetString(string(src))
			return
		}
		if d.coerceStrings {
			d.unmarshalCoerced(string(src), dst)
			return
		}

		panic(plistError{incompatibleTypeError})
	case *cfSharedString:
		if dst.Kind() != reflect.String {
			panic(plistError{incompatibleTypeError})
		}
		settable(dst).SetString(src.value)
	case *cfInteger:
		storeInteger(dst, src.signed && int64(src.value) < 0, src.value, incompatibleTypeError)
	case *cfReal:
		if dst.Kind() != reflect.Float32 && dst.Kind() != reflect.Float64 ||
			dst.Kind() == reflect.Float32 && overflowsFloat32(src.value) {
			panic(plistError{incompatibleTypeError})
		}
		settable(dst).SetFloat(src.value)
	case cfBool:
		if dst.Kind() == reflect.Bool {
			settable(dst).SetBool(bool(src))
		} else {
			panic(plistError{incompatibleTypeError})
		}
	case cfData:
		if dst.Kind() != reflect.Slice && dst.Kind() != reflect.Array {
			panic(plistError{incompatibleTypeError})
		}

		if typ.Elem().Kind() != reflect.Uint8 {
			panic(plistError{incompatibleTypeError})
		}

		b := []byte(src)
		switch dst.Kind() {
		case reflect.Slice:
			settable(dst).SetBytes(b)
		case reflect.Array:
			if dst.Len() < len(b) {
				panic(plistError{incompatibleTypeError})
			}
			array := reflect.New(settable(dst).Type()).Elem()
			copy(array.Bytes(), b)
			dst.Set(array)
		default:
			panic(plistError{incompatibleTypeError})
		}
	case cfUID:
		storeInteger(dst, false, uint64(src), incompatibleTypeError)
	case *cfArray:
		d.unmarshalArray(src, dst)
	case *cfDict:
		d.unmarshalDict(src, dst)
	}
}

// The halfway point between math.MaxFloat32 and 2^128 is where a float64 starts to round to an infinite float32.
func overflowsFloat32(v float64) bool {
	return !math.IsInf(v, 0) && math.Abs(v) >= 0x1.ffffffp+127
}

// A negative n is in two's complement, as cfInteger holds it.
func storeInteger(dst reflect.Value, negative bool, n uint64, err error) {
	switch dst.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if !negative && n > math.MaxInt64 || dst.OverflowInt(int64(n)) {
			panic(plistError{err})
		}
		settable(dst).SetInt(int64(n))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		if negative || dst.OverflowUint(n) || dst.Type() == uidType && n > math.MaxUint32 {
			panic(plistError{err})
		}
		settable(dst).SetUint(n)
	default:
		panic(plistError{err})
	}
}

func (d *Decoder) unmarshalArray(a *cfArray, dst reflect.Value) {
	switch dst.Kind() {
	case reflect.Slice:
		slice := reflect.MakeSlice(settable(dst).Type(), len(a.values), len(a.values))
		for i, value := range a.values {
			d.unmarshal(value, slice.Index(i))
		}
		dst.Set(slice)
	case reflect.Array:
		if len(a.values) > dst.Len() {
			panic(plistError{&UnmarshalTypeError{Value: a.typeName(), Type: dst.Type()}})
		}
		array := reflect.New(settable(dst).Type()).Elem()
		for i, value := range a.values {
			d.unmarshal(value, array.Index(i))
		}
		dst.Set(array)
	default:
		panic(plistError{&UnmarshalTypeError{Value: a.typeName(), Type: dst.Type()}})
	}
}

func (d *Decoder) unmarshalDict(dict *cfDict, dst reflect.Value) {
	typ := dst.Type()
	switch dst.Kind() {
	case reflect.Struct:
		if typ == timeType {
			panic(plistError{&UnmarshalTypeError{Value: dict.typeName(), Type: typ}})
		}
		entries := make(map[string]cfValue, len(dict.keys))
		for i, key := range dict.keys {
			entries[key] = dict.values[i]
		}

		for _, f := range cachedFields(typ) {
			if value, ok := entries[f.name]; ok {
				d.unmarshal(value, f.fieldForDecode(dst))
			}
		}
	case reflect.Map:
		if typ.Key().Kind() != reflect.String {
			panic(plistError{&UnmarshalTypeError{Value: dict.typeName(), Type: typ}})
		}
		if dst.IsNil() {
			settable(dst).Set(reflect.MakeMap(typ))
		}

		for i, key := range dict.keys {
			mapKey := reflect.ValueOf(key).Convert(typ.Key())
			mapElem := reflect.New(typ.Elem()).Elem()
			d.unmarshal(dict.values[i], mapElem)
			dst.SetMapIndex(mapKey, mapElem)
		}
	default:
		panic(plistError{&UnmarshalTypeError{Value: dict.typeName(), Type: typ}})
	}
}

/* *Interface is modeled after encoding/json */
func (d *Decoder) valueInterface(src cfValue) any {
	switch src := d.openStepUID(src).(type) {
	case cfString:
		return string(src)
	case *cfSharedString:
		return src.value
	case *cfInteger:
		if src.signed || src.value <= math.MaxInt64 {
			return int64(src.value)
		}
		return src.value
	case *cfReal:
		return src.value
	case cfBool:
		return bool(src)
	case *cfArray:
		return d.arrayInterface(src)
	case *cfDict:
		return d.dictInterface(src)
	case cfData:
		return []byte(src)
	case cfDate:
		return time.Time(src)
	case cfUID:
		return UID(src)
	}
	return nil
}

func (d *Decoder) arrayInterface(a *cfArray) []any {
	out := make([]any, len(a.values))
	for i, value := range a.values {
		out[i] = d.valueInterface(value)
	}
	return out
}

func (d *Decoder) dictInterface(dict *cfDict) map[string]any {
	out := make(map[string]any)
	for i, key := range dict.keys {
		out[key] = d.valueInterface(dict.values[i])
	}
	return out
}
