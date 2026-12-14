package plist

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
)

type unsupportedTypeError struct {
	typ reflect.Type
}

func (u *unsupportedTypeError) Error() string {
	return "plist: can't marshal value of type " + u.typ.String()
}

type invalidPlistError struct {
	format string
	err    error
}

func (e invalidPlistError) Error() string {
	s := "plist: invalid " + e.format + " property list"
	if e.err != nil {
		s += ": " + e.err.Error()
	}
	return s
}

type syntaxError struct {
	format string
	err    error
}

func (e syntaxError) Error() string {
	s := "plist: error parsing " + e.format + " property list"
	if e.err != nil {
		s += ": " + e.err.Error()
	}
	return s
}

type unmarshalTypeError struct {
	dest reflect.Type
	src  string // type name (from cfValue)
}

func (u *unmarshalTypeError) Error() string {
	return fmt.Sprintf("plist: type mismatch: tried to decode plist type `%v' into value of type `%v'", u.src, u.dest)
}

// invalidTargetError names the value given to Unmarshal, not the value inside it that could not be set.
type invalidTargetError struct {
	typ   reflect.Type // nil for an untyped nil target
	isNil bool
}

func (e *invalidTargetError) Error() string {
	switch {
	case e.typ == nil:
		return "plist: cannot decode into nil"
	case e.isNil:
		return "plist: cannot decode into nil " + e.typ.String()
	default:
		return "plist: cannot decode into non-pointer " + e.typ.String()
	}
}

var errNotSettable = errors.New("plist: decode target cannot be set")

func mustParseInt(str string, base, bits int) int64 {
	i, err := strconv.ParseInt(str, base, bits)
	if err != nil {
		panic(err)
	}
	return i
}

func mustParseUint(str string, base, bits int) uint64 {
	i, err := strconv.ParseUint(str, base, bits)
	if err != nil {
		panic(err)
	}
	return i
}

func mustParseFloat(str string, bits int) float64 {
	i, err := strconv.ParseFloat(str, bits)
	if err != nil {
		panic(err)
	}
	return i
}

func mustParseBool(str string) bool {
	i, err := strconv.ParseBool(str)
	if err != nil {
		panic(err)
	}
	return i
}
