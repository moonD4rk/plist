// Package plist implements encoding and decoding of Apple's property list format.
//
// Property lists come in four formats: XML, binary, and the two plain text formats OpenStep and
// GNUstep. plist reads and writes all of them. The documentation of Marshal and Unmarshal describes
// how property list values map to Go values.
//
// # Untrusted input
//
// Unmarshal and Decoder.Decode are meant for documents from any source. Whatever the input, they
// return a result or an error without panicking, and the work they do is bounded by the size of the
// input, or by a fixed allowance where that is larger: the nesting depth and the number of values
// that shared references expand to are limited. The error for a document over a limit wraps
// ErrLimitExceeded. That there are limits is part of the API; their values are not, and may change.
// A document that breaks one of these promises is a security bug in this package.
//
// The promises cover this package's own work. It does not limit the size of its input, so limit it
// with io.LimitReader or http.MaxBytesReader. The memory a result takes depends on the Go value as
// well: each value of the document takes the size of the Go type it is stored in, which is large for
// a type such as [4096]byte. The UnmarshalPlist and UnmarshalText methods of the caller's types run
// for every value that reaches them, which in a binary property list includes every reference to a
// shared value.
// A panic in a method of the caller's types, or in the caller's io.Reader or io.Writer, is not recovered.
//
// # Differences from CoreFoundation
//
// The package aims to read a document the way CoreFoundation does, which plutil shows, and GNUstep
// text the way GNUstep does. The README lists the known differences, and says which of the documents
// that are read today a later release may reject.
package plist
