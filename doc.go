// Package plist implements encoding and decoding of Apple's property list format.
//
// Property lists come in four formats: XML, binary, and the two plain text formats OpenStep and
// GNUstep. plist reads and writes all of them. The documentation of Marshal and Unmarshal describes
// how property list values map to Go values.
//
// # Untrusted input
//
// Unmarshal and Decoder.Decode are meant for documents from any source. Whatever the input, they
// return a result or an error without panicking, their time and memory grow linearly with the size
// of the input, and the nesting depth and the number of values that shared references expand to are
// limited. The error for a document over a limit wraps ErrLimitExceeded. A document that breaks one
// of these promises is a security bug in this package.
//
// The promises cover this package's own work. It does not limit the size of its input, so limit it
// with io.LimitReader or http.MaxBytesReader. The UnmarshalPlist and UnmarshalText methods of the
// caller's types run for every value that reaches them, which in a binary property list includes
// every reference to a shared value, and each UnmarshalText call gets its own copy of the string.
// A panic in a method of the caller's types, or in the caller's io.Reader or io.Writer, is not recovered.
package plist
