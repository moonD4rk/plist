package plist

import (
	"errors"
	"reflect"
)

type unsupportedTypeError struct {
	typ reflect.Type
}

func (u *unsupportedTypeError) Error() string {
	return "plist: can't marshal value of type " + u.typ.String()
}

var (
	errNilArrayElement = errors.New("plist: cannot encode a nil array element")
	errNilMapValue     = errors.New("plist: cannot encode a nil map value")
	errValueCycle      = errors.New("plist: cannot encode a value that leads back to itself")
	errInvalidUTF8     = errors.New("plist: cannot encode a string that is not valid UTF-8")
	errTooDeep         = errors.New("plist: cannot encode a value that nests too deeply or contains itself")
)

// A SyntaxError reports a document that is not a well-formed property list.
type SyntaxError struct {
	// Format is the format the document was read as. A text document is read as FormatOpenStep
	// until a GNUstep extension turns up in it.
	Format Format
	// Err describes what is wrong with the document. Its type and its text are not part of the API:
	// they can come from another package, and may change.
	Err error
}

func (e *SyntaxError) Error() string {
	s := "plist: error parsing " + e.Format.String() + " property list"
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

func (e *SyntaxError) Unwrap() error {
	return e.Err
}

// An UnmarshalTypeError reports a property list value that cannot be stored in the Go value that takes its place.
type UnmarshalTypeError struct {
	// Value is the kind of property list value: "string", "integer", "real", "boolean", "date", "data",
	// "array", "dictionary" or "UID".
	Value string
	// Type is the type of the Go value.
	Type reflect.Type
}

func (e *UnmarshalTypeError) Error() string {
	return "plist: cannot unmarshal " + e.Value + " into Go value of type " + e.Type.String()
}

// ErrLimitExceeded is wrapped by the error that Unmarshal and Decoder.Decode return for a document that nests
// containers too deeply or expands to too many values. That error is not a SyntaxError.
var ErrLimitExceeded = errors.New("plist: document exceeds the decoder's limits")

// The parsers pass on limit errors as they are, and notXMLError for parse to act on.
func wrapSyntaxError(format Format, err error) error {
	switch err.(type) {
	case limitError, notXMLError:
		return err
	}
	return &SyntaxError{Format: format, Err: err}
}

type invalidTargetError struct {
	typ reflect.Type // nil for an untyped nil target
}

func (e *invalidTargetError) Error() string {
	switch {
	case e.typ == nil:
		return "plist: cannot decode into nil"
	case e.typ.Kind() == reflect.Ptr:
		return "plist: cannot decode into nil " + e.typ.String()
	default:
		return "plist: cannot decode into non-pointer " + e.typ.String()
	}
}

var (
	errNotSettable      = errors.New("plist: decode target cannot be set")
	errUnmarshalerCycle = errors.New("plist: UnmarshalPlist calls nest too deeply: a method may decode into its own receiver")
)

// notXMLError makes parse read a document that only looked like XML as text.
type notXMLError struct{}

func (notXMLError) Error() string {
	return "plist: not an XML property list"
}

// plistError marks a panic raised by this package, so that recovering it leaves every other panic alone.
type plistError struct{ err error }

// recovered returns the error a panic of this package carries and panics again with any other value.
func recovered(r any) error {
	e, ok := r.(plistError)
	if !ok {
		panic(r)
	}
	return e.err
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}
