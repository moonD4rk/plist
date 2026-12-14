package plist

import "strconv"

// A Format is one of the four encodings of a property list. The zero value is not a valid format.
type Format uint8

const (
	// FormatXML is Apple's XML property list format.
	FormatXML Format = iota + 1
	// FormatBinary is Apple's binary property list format, version 00.
	FormatBinary
	// FormatOpenStep is the plain text format of NeXTSTEP and OpenStep, also used by .strings files.
	// It has no numbers, booleans or dates: every scalar is a string.
	FormatOpenStep
	// FormatGNUstep is the OpenStep format with GNUstep's typed integers, reals, booleans and dates.
	// A text document that uses none of those is reported as FormatOpenStep.
	FormatGNUstep
)

// String returns the name of the format, such as "XML", or "Format(N)" for a value that is not a format.
func (f Format) String() string {
	switch f {
	case FormatXML:
		return "XML"
	case FormatBinary:
		return "binary"
	case FormatOpenStep:
		return "OpenStep"
	case FormatGNUstep:
		return "GNUstep"
	}
	return "Format(" + strconv.Itoa(int(f)) + ")"
}

// A UID is an object reference as used by keyed archives (NSKeyedArchiver).
// The binary format has a UID type of its own; the other formats write a UID as a dictionary
// with the single key CF$UID, and Unmarshal reads such a dictionary back as a UID. So a map or a
// struct that is encoded as such a dictionary comes back from those formats as a UID.
//
// When decoding, a UID may be stored in an integer type and an integer in a UID.
//
// CoreFoundation keeps a UID in 32 bits. A larger one cannot be encoded, a document that holds one is
// malformed, and a larger integer cannot be decoded into a UID.
type UID uint64

// Marshaler is the interface implemented by types that can marshal themselves into valid
// property list objects. The returned value is marshaled in place of the original value
// implementing Marshaler. A nil result is treated as Marshal treats a nil pointer.
//
// If an error is returned by MarshalPlist, marshaling stops and the error is returned.
type Marshaler interface {
	MarshalPlist() (any, error)
}

// Unmarshaler is the interface implemented by types that can unmarshal themselves from
// property list objects. The UnmarshalPlist method receives a function that may
// be called to unmarshal the original property list value into a field or variable.
// The function takes the same kinds of target as Unmarshal, so it needs a non-nil pointer.
//
// It is safe to call the unmarshal function more than once. Passing it the receiver itself
// calls UnmarshalPlist again, without end; the function returns an error once such calls nest too deeply.
type Unmarshaler interface {
	UnmarshalPlist(unmarshal func(any) error) error
}
