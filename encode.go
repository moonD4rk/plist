package plist

import (
	"bytes"
	"encoding"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"
)

// An Encoder writes property lists to an output stream.
type Encoder struct {
	writer io.Writer
	format Format

	indent string
	depth  int // containers being encoded
}

// NewEncoder returns an Encoder that writes property lists to w in the given format.
// If format is not one of the four formats, Encode returns an error.
func NewEncoder(w io.Writer, format Format) *Encoder {
	return &Encoder{
		writer: w,
		format: format,
	}
}

// SetIndent turns on pretty-printing for the XML and text formats; the binary format ignores it.
// Each element begins on a new line and is preceded by one copy of indent for each level it is nested.
// indent may hold only spaces and tabs: Encode returns an error for any other, in every format, since
// what is written between the elements becomes part of the document.
func (e *Encoder) SetIndent(indent string) {
	e.indent = indent
}

// Encode writes the property list encoding of v to the stream, following the rules of Marshal.
//
// Each call writes one complete document. Documents written to the same stream run together
// and cannot be told apart when the stream is read back.
func (e *Encoder) Encode(v any) (err error) {
	if e.format < FormatXML || e.format > FormatGNUstep {
		return fmt.Errorf("plist: invalid encoding format %d", e.format)
	}
	if strings.Trim(e.indent, " \t") != "" {
		return fmt.Errorf("plist: indent %q has characters other than spaces and tabs", e.indent)
	}

	defer func() {
		if r := recover(); r != nil {
			err = recovered(r)
		}
	}()

	e.depth = 0
	root := e.marshal(reflect.ValueOf(v))
	if root == nil {
		panic(plistError{errors.New("plist: no root element to encode")})
	}

	switch e.format {
	case FormatXML:
		newXMLWriter(e.writer, e.indent).writeDocument(root)
	case FormatBinary:
		newBinaryWriter(e.writer).writeDocument(root)
	default:
		newTextWriter(e.writer, e.format, e.indent).writeDocument(root)
	}
	return err
}

// Marshal returns the property list encoding of v in the given format, which must be one of the four formats.
//
// Marshal traverses the value v recursively.
// The property list formats bear no representation for nil values: a nil pointer, a nil interface value and
// a nil result of MarshalPlist. A struct field holding one is not written. As the root value, an array
// element or a map value one is an error, in every format: leaving an element out would move those after it,
// and a map would lose a key. The MarshalPlist or MarshalText method of a nil pointer is not called.
//
// Strings, integers of varying size, floats and booleans are encoded as the property list type of the same kind.
// The OpenStep format has only strings and stores them all as such.
// Strings bearing non-ASCII runes will be encoded differently depending upon the property list format:
// UTF-8 for XML property lists and UTF-16 for binary property lists. OpenStep and GNUstep write them as
// \U escapes of UTF-16 code units, two for a rune above U+FFFF.
// A string or a key that is not valid UTF-8 is an error, and so is one with a character that XML cannot
// represent when the format is XML: U+FFFE, U+FFFF, and the control characters below U+0020 other than
// tab, line feed and carriage return.
//
// time.Time values are encoded as dates and UID values as UIDs. A UID above math.MaxUint32 is an error.
// A struct that embeds a time.Time is not a time.Time: it is encoded as the string its promoted MarshalText
// method returns, and a date cannot be decoded into it.
//
// A value that implements Marshaler is encoded as the value its MarshalPlist method returns.
// Otherwise, a value that implements encoding.TextMarshaler is encoded as the string its MarshalText method returns.
// A method with a pointer receiver is called only for a pointer or an addressable value. The methods are
// found behind any number of pointers and interface values, as a time.Time and a UID are.
//
// Slice and Array values are encoded as property list arrays, except for slices and arrays
// of bytes (of any type whose underlying type is uint8), which are encoded as data. If the element
// type or a pointer to it implements Marshaler or encoding.TextMarshaler, they are arrays as well.
//
// Map values encode as dictionaries. The map's key type must be a string type;
// there is no provision for encoding non-string dictionary keys.
//
// Struct values are encoded as dictionaries, with only exported fields being serialized.
// The keys of a dictionary are written in sorted order.
// Struct field encoding may be influenced with the use of tags.
// The tag format is:
//
//	`plist:"<key>[,flags...]"`
//
// The following flags are supported:
//
//	omitempty    Only include the field if it is not empty. The empty values are false, 0,
//	             a nil pointer, a nil interface value, and any array, slice, map or string of length zero.
//
// If the key is "-", the field is ignored.
//
// The exported fields of an embedded struct, or of the struct an embedded pointer points to, are encoded
// as if they were fields of the outer struct, also when the embedded type is unexported. A nil embedded
// pointer adds no fields. An embedded struct whose tag gives a key is not treated as embedded: it is
// encoded as one field with that key.
//
// Of several fields with the same key, only the one embedded least deeply is encoded. If several share
// that depth, the one whose tag gives the key is encoded if it is the only such field, and none otherwise.
//
// Pointer values encode as the value pointed to.
//
// Channel, complex, function and unsafe.Pointer values cannot be encoded. Neither can a value held in an
// interface type that has methods, unless it is a nil pointer or a time.Time, or implements Marshaler or
// encoding.TextMarshaler. Any attempt to do so causes Marshal to return an error. An error of a MarshalPlist
// or MarshalText method is returned so that errors.Is and errors.As find it, and a panic in one is not
// recovered.
//
// Marshal returns an error for arrays and dictionaries nested deeper than Unmarshal reads them. A value that
// contains itself is such a value, and so is a pointer, an interface value or a MarshalPlist result that
// leads back to itself: Marshal does not look for cycles, it stops at the limit.
func Marshal(v any, format Format) ([]byte, error) {
	return MarshalIndent(v, format, "")
}

// MarshalIndent works like Marshal, but each property list element begins on a new line and is
// preceded by one copy of indent for each level it is nested, as described for Encoder.SetIndent.
// It returns an error for an indent that holds anything but spaces and tabs.
func MarshalIndent(v any, format Format, indent string) ([]byte, error) {
	buf := &bytes.Buffer{}
	enc := NewEncoder(buf, format)
	enc.SetIndent(indent)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

var (
	timeType          = reflect.TypeOf((*time.Time)(nil)).Elem()
	marshalerType     = reflect.TypeOf((*Marshaler)(nil)).Elem()
	textMarshalerType = reflect.TypeOf((*encoding.TextMarshaler)(nil)).Elem()
)

// isData reports whether a slice or array type is written as data: its elements are bytes, and their type
// has no method that says how to encode one of them.
func isData(typ reflect.Type) bool {
	elem := typ.Elem()
	if elem.Kind() != reflect.Uint8 {
		return false
	}
	pointer := reflect.PtrTo(elem)
	return !pointer.Implements(marshalerType) && !pointer.Implements(textMarshalerType)
}

// implementation returns val as a T, or a pointer to val when val is addressable and the pointer is a T.
func implementation[T any](val reflect.Value) (T, bool) {
	if val.CanInterface() {
		if impl, ok := val.Interface().(T); ok {
			return impl, true
		}
	}

	if val.CanAddr() {
		if ptr := val.Addr(); ptr.CanInterface() {
			if impl, ok := ptr.Interface().(T); ok {
				return impl, true
			}
		}
	}

	var none T
	return none, false
}

// marshalTextMarshaler marshals a TextMarshaler to a plist string.
func (e *Encoder) marshalTextMarshaler(tm encoding.TextMarshaler) cfValue {
	s, err := tm.MarshalText()
	if err != nil {
		panic(plistError{err})
	}
	return e.text(string(s))
}

// text returns s as a string value, and fails for a string that would not be read back as it is.
func (e *Encoder) text(s string) cfString {
	e.checkText(s)
	return cfString(s)
}

func (e *Encoder) checkText(s string) {
	for i := 0; i < len(s); {
		r, size := rune(s[i]), 1
		if r >= utf8.RuneSelf {
			r, size = utf8.DecodeRuneInString(s[i:])
			if r == utf8.RuneError && size == 1 {
				panic(plistError{errInvalidUTF8})
			}
		}
		if e.format == FormatXML && !isXMLChar(r) {
			panic(plistError{fmt.Errorf("plist: cannot encode the character U+%04X in an XML property list", r)})
		}
		i += size
	}
}

// isXMLChar reports whether XML 1.0 lets r stand in a document, even as a character reference.
func isXMLChar(r rune) bool {
	return r >= 0x20 && r != 0xFFFE && r != 0xFFFF || r == '\t' || r == '\n' || r == '\r'
}

// enter counts a container that is about to be encoded. Without the limit a value that contains itself
// would recurse until the stack overflows, and a deeper document could not be read back.
// Encode resets the count, so the paths that panic need not undo it.
func (e *Encoder) enter() {
	e.depth++
	if e.depth > maxParseDepth {
		panic(plistError{errTooDeep})
	}
}

// marshalStruct marshals a reflected struct value to a plist dictionary
func (e *Encoder) marshalStruct(typ reflect.Type, val reflect.Value) cfValue {
	e.enter()
	fields := cachedFields(typ)

	dict := &cfDict{
		keys:   make([]string, 0, len(fields)),
		values: make([]cfValue, 0, len(fields)),
	}
	for _, f := range fields {
		value := f.fieldForEncode(val)
		if !value.IsValid() {
			continue
		}
		encoded := e.marshal(value)
		if encoded == nil {
			continue
		}
		e.checkText(f.name)
		dict.keys = append(dict.keys, f.name)
		dict.values = append(dict.values, encoded)
	}

	e.depth--
	return dict
}

func (e *Encoder) marshalTime(val reflect.Value) cfValue {
	t, _ := val.Interface().(time.Time)
	return cfDate(t)
}

// The most pointers, interface values and MarshalPlist results that are followed to reach one value.
// A longer chain is one that leads back to itself.
const maxIndirections = 1000

// resolve follows pointers, interface values and MarshalPlist results to the value that is encoded, which
// is invalid for nil. held is the interface type with methods that the value was in, or nil.
func (e *Encoder) resolve(val reflect.Value) (resolved reflect.Value, held reflect.Type) {
	for hops := 0; hops <= maxIndirections; hops++ {
		if !val.IsValid() {
			return val, nil
		}
		if val.Kind() == reflect.Ptr || val.Kind() == reflect.Interface {
			if val.IsNil() {
				return reflect.Value{}, nil
			}
			if val.Kind() == reflect.Interface && val.NumMethod() > 0 && held == nil {
				held = val.Type()
			}
			val = val.Elem()
			continue
		}

		m, ok := implementation[Marshaler](val)
		if !ok {
			return val, held
		}
		result, err := m.MarshalPlist()
		if err != nil {
			panic(plistError{err})
		}
		val, held = reflect.ValueOf(result), nil
	}
	panic(plistError{errValueCycle})
}

func (e *Encoder) marshal(val reflect.Value) cfValue {
	val, held := e.resolve(val)
	if !val.IsValid() {
		return nil
	}
	typ := val.Type()

	// time.Time has a MarshalText method, which would make a string of the date.
	if typ == timeType {
		return e.marshalTime(val)
	}
	if tm, ok := implementation[encoding.TextMarshaler](val); ok {
		return e.marshalTextMarshaler(tm)
	}
	if held != nil {
		panic(plistError{&unsupportedTypeError{held}})
	}

	if typ == uidType {
		if val.Uint() > math.MaxUint32 {
			panic(plistError{fmt.Errorf("plist: cannot encode UID %d: %w", val.Uint(), errUIDRange)})
		}
		if e.format != FormatBinary {
			// Outside the binary format a UID is written as a dictionary.
			e.enter()
			e.depth--
		}
		return cfUID(val.Uint())
	}

	if val.Kind() == reflect.Struct {
		return e.marshalStruct(typ, val)
	}

	switch val.Kind() {
	case reflect.String:
		return e.text(val.String())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return &cfInteger{signed: true, value: uint64(val.Int())}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return &cfInteger{signed: false, value: val.Uint()}
	case reflect.Float32:
		return &cfReal{is32: true, value: val.Float()}
	case reflect.Float64:
		return &cfReal{value: val.Float()}
	case reflect.Bool:
		return cfBool(val.Bool())
	case reflect.Slice, reflect.Array:
		if isData(typ) {
			var b []byte
			if val.CanAddr() && val.Kind() == reflect.Slice {
				// arrays may be addressable but do not support .Bytes
				b = val.Bytes()
			} else {
				// reflect.Copy needs identical element types, and the element may be a named byte type.
				dst := reflect.MakeSlice(reflect.SliceOf(typ.Elem()), val.Len(), val.Len())
				reflect.Copy(dst, val)
				b = dst.Bytes()
			}
			return cfData(b)
		}
		e.enter()
		values := make([]cfValue, val.Len())
		for i := range values {
			values[i] = e.marshal(val.Index(i))
			if values[i] == nil {
				panic(plistError{errNilArrayElement})
			}
		}
		e.depth--
		return &cfArray{values}
	case reflect.Map:
		if typ.Key().Kind() != reflect.String {
			panic(plistError{&unsupportedTypeError{typ}})
		}

		e.enter()
		l := val.Len()
		dict := &cfDict{
			keys:   make([]string, 0, l),
			values: make([]cfValue, 0, l),
		}
		for _, keyv := range val.MapKeys() {
			elem := e.marshal(val.MapIndex(keyv))
			if elem == nil {
				panic(plistError{fmt.Errorf("%w for key %q", errNilMapValue, keyv.String())})
			}
			e.checkText(keyv.String())
			dict.keys = append(dict.keys, keyv.String())
			dict.values = append(dict.values, elem)
		}
		e.depth--
		return dict
	default:
		panic(plistError{&unsupportedTypeError{typ}})
	}
}
