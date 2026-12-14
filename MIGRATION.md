# Migrating from v1 to v2

v2 is the module `github.com/moond4rk/plist/v2`. v1 stays available and is maintained on the [`v1` branch](https://github.com/moonD4rk/plist/tree/v1). This guide compares v1.2.3, the latest v1 release, with v2.

Most code needs three kinds of change: the import path, the format constants, and the calls whose signatures changed. The behavior changes further down matter if your code depends on how v1 handled numbers, slices, nil values, malformed documents or text escapes.

## Check before upgrading

These changes compile and return no error, so look for them first:

- An integer decoded into `any` is an `int64`, where v1 gave a `uint64` for every integer that is not negative. A type assertion on `uint64` no longer matches.
- A slice target is replaced, where v1 appended to it.
- OpenStep or GNUstep text that v1 wrote with characters from U+0080 to U+00FF holds octal escapes, which v2 reads as CoreFoundation does. See [OpenStep and GNUstep text](#openstep-and-gnustep-text).
- Struct fields that share a key, fields promoted from unexported embedded structs, and embedded structs with a key in their tag are encoded and decoded differently. See [Struct fields](#struct-fields).
- A nil pointer with a `MarshalPlist` or `MarshalText` method is left out of the output, where v1 called the method.

Everything else that changed either fails to compile or returns an error.

## Import path

```
go get github.com/moond4rk/plist/v2
```

```go
import "github.com/moond4rk/plist/v2"
```

The package name is still `plist`.

## API

| v1 | v2 |
| --- | --- |
| `XMLFormat`, `BinaryFormat`, `OpenStepFormat`, `GNUStepFormat` (untyped `int`) | `FormatXML`, `FormatBinary`, `FormatOpenStep`, `FormatGNUstep` of type `Format`, with the same values 1 to 4 |
| `InvalidFormat`, `AutomaticFormat` (both 0) | removed: the zero `Format` is not a format |
| `FormatNames[f]`, which held `XML`, `Binary`, `OpenStep`, `GNUStep` and `unknown/invalid` | `f.String()`, which returns `XML`, `binary`, `OpenStep`, `GNUstep`, or `Format(N)` for other values |
| `Marshal(v, int)`, `MarshalIndent(v, int, indent)` | `Marshal(v, Format)`, `MarshalIndent(v, Format, indent)` |
| `NewEncoder(w)` (XML), `NewEncoderForFormat(w, f)`, `NewBinaryEncoder(w)` | `NewEncoder(w, f)` |
| `Encoder.Indent(s)` | `Encoder.SetIndent(s)` |
| `Unmarshal(data, v) (int, error)` | `Unmarshal(data, v) error` |
| `NewDecoder(io.ReadSeeker)` | `NewDecoder(io.Reader)` |
| `Decoder.Format` field | `Decoder.Format()` method |
| `Fuzz` (build tag `gofuzz`) | removed |

`Encode` returns `io.ErrShortWrite` when the writer takes fewer bytes than it was given and reports no error, in every format. v1 did so only for XML, and reported success for a binary or text document that was cut short.

`MarshalIndent` and `Encode` return an error for an indent that holds anything but spaces and tabs, such as `"x"` or `"\n"`. v1 wrote it between the elements, which made a document that could not be read, or one with another meaning.

`Marshal`, `MarshalIndent` and `Encode` return an error for a `Format` that is not one of the four formats, before they marshal anything. In v1, 0 wrote binary.

`Unmarshal` no longer reports the format it detected. Use a `Decoder` when you need it:

```go
// v1
format, err := plist.Unmarshal(data, &v)

// v2
dec := plist.NewDecoder(bytes.NewReader(data))
err := dec.Decode(&v)
format := dec.Format()
```

## Errors

v2 exports its error types, so you can match them with `errors.As` and `errors.Is` instead of by their text:

|  | v1 | v2 |
| --- | --- | --- |
| Malformed document | unexported type | `*SyntaxError`, whose `Format` field is the format the document was read as |
| Value that does not fit its Go type | unexported type, or an error from `strconv` or `time` | `*UnmarshalTypeError`, whose `Value` and `Type` fields name the two |
| Document over a decoding limit | a syntax error | an error that wraps `ErrLimitExceeded`; it is not a `*SyntaxError` |

Error texts changed as well:

- Type mismatches read like those of `encoding/json`: `plist: cannot unmarshal string into Go value of type int`.
- A text document reports the format it was read as, `OpenStep` or `GNUstep`, where v1 said `text`.
- Limit errors are no longer prefixed with the format, for example `plist: maximum nesting depth exceeded`.

## Decoding

### Reading from a Decoder

- `Decode` reads from the reader's current position to its end. v1 seeked to the start first.
- When no input is left, `Decode` returns `io.EOF`, as `json.Decoder` does. A second `Decode` therefore returns `io.EOF`, where v1 decoded the same document again. An empty stream also gives `io.EOF`.
- `Decode` holds the whole document in memory while it parses it. To read a property list that is part of a larger stream, give `NewDecoder` a reader limited to that part, such as an `io.LimitReader` or an `io.SectionReader`.
- A read error is returned as it is. v1 wrapped it in a syntax error unless it came before the first six bytes.

### Duplicate keys

If a binary dictionary has the same key twice, v2 keeps the first value, as CoreFoundation and `plutil` do. v1 kept the last one. In an XML or a text dictionary the last value is kept, as before and as in `plutil`.

### Strings passed to UnmarshalText

A binary property list can store a string once and refer to it from several places. `UnmarshalText` is then given the same byte slice for each reference, where v1 made a copy each time, which let a small document ask for gigabytes of copies. A method that changed the slice it was given must copy it first; `encoding.TextUnmarshaler` already asks for a copy to keep the text.

### Empty input

`Unmarshal` of input with no bytes, or with a byte order mark and nothing else, returns a `*SyntaxError`, as `plutil` rejects such a file. v1 returned an empty dictionary. Input that holds only white space or comments is still an empty OpenStep dictionary, as it is for `plutil`.

### The decode target

The target must be a non-nil pointer. Otherwise `Unmarshal` returns an error, for example `plist: cannot decode into non-pointer map[string]string`. v1 accepted a target that is not a pointer as long as nothing had to be set through it, such as a map passed by value. The same holds for the function that `UnmarshalPlist` is given.

### Values stored in Go values

|  | v1 | v2 |
| --- | --- | --- |
| Integer decoded into `any` | `uint64` if not negative, `int64` if negative | `int64`, or `uint64` above `math.MaxInt64` |
| Real decoded into `any` | `float32` for the 4-byte reals of binary documents | always `float64`, so such a real is written with 8 bytes when it is encoded again |
| Number outside the range of its target type | truncated, or ±Inf for a `float32` | `*UnmarshalTypeError`; an OpenStep string is rounded to `float32` once, so one just above `math.MaxFloat32` is that value and not +Inf |
| Slice target | the decoded elements were appended to its elements | replaced by a slice of just the decoded elements; an empty array gives an empty slice that is not nil |
| Go array target, for an array or data | each element was decoded into the one already there, and those past the decoded ones kept their values | every element is decoded into a zero value, and those past the decoded ones are zero; an array too short for the decoded elements is an `*UnmarshalTypeError` |
| Interface that holds a non-nil pointer, as the target or in a struct field | replaced by a new value | decoded into the value the pointer points to, as in `encoding/json`, which is an error if the value does not fit there |
| Dictionary decoded into a `time.Time` | no error, the time left as it was | `*UnmarshalTypeError` |
| Dictionary decoded into a `map[any]T` | a map with `string` keys in the interface | `*UnmarshalTypeError`: the key type must be a string type, as it must be for `Marshal` |
| OpenStep string that does not parse as its target type | `strconv` or `time` error | `*UnmarshalTypeError` |

If decoding into a slice or a Go array fails, the slice or array is left as it was.

### Struct fields

- The exported fields of an embedded struct are promoted also when the embedded type is unexported, for decoding and for encoding, as in `encoding/json`. v1 ignored them. A document can now set these fields. If a key needs a nil embedded pointer to an unexported struct type, decoding returns an error, because the package cannot allocate it.
- Of several fields with the same key at the same depth, the only one whose tag gives the key wins. If there is no such field, or more than one, none of them is used. In v1 the last one won. This can make a key disappear when a newly promoted field has the same name as another field at its depth.
- Put `plist:"-"` on an embedded field to keep the v1 behavior for it.
- An embedded struct whose tag gives a key, as in `Inner `plist:"inner"``, is one field with that key, holding a dictionary, as in `encoding/json`. v1 ignored the key and promoted the fields of the struct. Remove the key from the tag to keep them promoted; options such as `plist:",omitempty"` do not give a key.

### XML documents

These documents are now a `*SyntaxError`:

- a document that ends before its root element closes, such as `<plist><true>` or a missing `</plist>`;
- a `<plist>` element with more than one value;
- a `<key>` followed by another `<key>`, which v1 dropped without an error;
- text other than white space between elements, such as `<plist>x<true/></plist>`, or a `<!DOCTYPE>` inside the root element. v1 ignored both;
- a comment, a processing instruction or a child element inside a `<string>`, `<key>`, `<integer>`, `<real>`, `<date>` or `<data>` element. v1 dropped it and joined the text around it, so `<integer>1<!--c-->2</integer>` was 12;
- a `<true>` or `<false>` element with content, such as `<true>x</true>`, which v1 ignored;
- an element name with a namespace prefix, such as `<x:dict>`. v1 read it as `<dict>`. A default namespace, as in `<plist xmlns="...">`, is still accepted;
- a `<real>` in hexadecimal or with underscores, such as `0x1p4` or `1_0`;
- a `<date>` that is not written exactly as `2006-01-02T15:04:05Z`: one with a zone offset, a fraction of a second or lower-case letters.

Content after the root element is still ignored, as `plutil` ignores it. Inside the `<plist>` element, what follows the value is now read up to `</plist>`, so it has to be XML that `encoding/xml` accepts, as everything before it always had to be. For example, a comment that contains `--` there is now an error, though `plutil` accepts it.

### OpenStep and GNUstep documents

These documents are now a `*SyntaxError`, as they are for CoreFoundation and for GNUstep:

- an array whose elements are not separated by exactly one comma: `(a b)`, `(,a)` and `(a,,b)`. v1 read all three. A comma after the last element, as in `(a,b,)`, is still accepted;
- a document that is not valid UTF-8. v1 returned the invalid bytes in its strings;
- a backspace character between values, which v1 skipped as white space;
- white space between the two hex digits of a byte of data, as in `<0 a>`. Between bytes it is still accepted;
- a `\U` escape with no hex digit after it, which v1 read as U+0000;
- a GNUstep boolean other than `<*BY>` and `<*BN>`. v1 read anything that does not start with `Y` as false, `<*Btrue>` included;
- a string outside quotes that has a character above U+00FF in it, such as `(日本)`. v1 rejected only U+0080 to U+00FF there. Quoted, any character is accepted.

### OpenStep and GNUstep text

- An octal escape from `\200` to `\377` is read as the format of the document has it. A text document is a GNUstep document if a GNUstep value such as `<*I5>` or `<[AAEC]>` stands anywhere in it, and an OpenStep document otherwise.
  - In an OpenStep document the escape stands for a byte in the NeXTSTEP encoding, as CoreFoundation and `plutil` read it, so `\351` is `Ø`. v1 read it as Latin-1, giving `é`. `\376` and `\377`, which the NeXTSTEP encoding leaves unassigned, are a `*SyntaxError`, as they are for `plutil`.
  - In a GNUstep document it stands for the character with that number, as GNUstep reads it, so `\351` is `é`, as in v1.
  - v1 wrote the characters U+0080 to U+00FF as such escapes. An OpenStep file that v1 wrote with any of them reads back differently in v2, or not at all for `þ` and `ÿ`. Only U+00A1, A2, A3, A5, A7, AB, B6, BB and BF have the same code in both encodings. A GNUstep file from v1 reads back the same if it holds a GNUstep value; one that holds only strings and data cannot be told from an OpenStep document. To find such files, look for a backslash followed by three octal digits of which the first is 2 or 3: `grep -E '\\[23][0-7][0-7]'`. To convert one, decode it with v1 and encode the result with v2, which writes `\U` escapes that CoreFoundation and GNUstep read the same way.
- An octal escape above `\377` keeps its low byte in an OpenStep document, as in CoreFoundation, so `\400` is U+0000, and stands for the character with that number in a GNUstep document. v1 read `\400` as U+0100 in both.
- `\x` is not an escape: `\x41` is the three characters `x41`, as in CoreFoundation and GNUstep. v1 read it as `A`.
- `\u` is an escape in GNUstep documents only. In an OpenStep document `\u0041` is the five characters `u0041`, as in CoreFoundation. v1 read it as `A` in both. `\U` is an escape in both formats.
- The line separator U+2028 and the paragraph separator U+2029 are white space between values and end a `//` comment, as in CoreFoundation. In v1 they were neither, so they made a document malformed or stretched a comment to the next line feed.
- A block comment that starts with `/*/` runs to the next `*/`, as in CoreFoundation. v1 took `/*/` for a whole comment, so `(a, /*/ b, /*/ c)` had three elements and now has two.
- A dictionary `{CF$UID = 5;}` whose number is a string is a `UID` in an OpenStep document and a dictionary in a GNUstep document, wherever it stands. v1 decided by whether a GNUstep value came before it in the document.
- A pair of `\U` escapes that form a UTF-16 surrogate pair reads as one character. v1 gave two U+FFFD.
- An OpenStep document turns on the conversion of strings to numbers, booleans and dates for that document only. In v1 it stayed on for later documents decoded by the same `Decoder`.

### UnmarshalPlist that decodes into its receiver

An `UnmarshalPlist` method that passes its own receiver to the callback calls itself without end. The callback now returns an error once such calls nest 1000 deep, where v1 ran out of stack and ended the program. Decode into a type without the method instead, as `encoding/json` users do: `type plain T; return unmarshal((*plain)(t))`.

### Panics

A panic in an `UnmarshalPlist` or `UnmarshalText` method, or in the `io.Reader` of a `Decoder`, is not recovered. v1 returned a panic that held an `error` as the error of `Unmarshal` or `Decode`.

### Binary documents

These documents are now a `*SyntaxError`:

- a version other than `bplist00` and `bplist01`. v1 computed the version in 8 bits and took headers such as `bplist1&` for version 0;
- an object that starts inside the 8-byte header, which v1 read as a string made of the header's bytes;
- an integer, real, date or UID whose bytes run past the objects into the offset table or the trailer;
- a date whose marker byte is not `0x33`, and an array, dictionary, string or data whose extended count is not an integer object;
- a 128-bit integer outside the range -2^63 to 2^64-1. v1 kept its low 64 bits, so an integer with a high half of 1 and a low half of 5 was read as 5;
- a date that is not a number, is infinite, or lies more than 2^62 seconds from 2001. v1 returned a date that depended on the processor: 1970 on arm64 and a year 290 million years away on amd64.

A byte above 0x7F in a binary string that is marked as ASCII is read as ISO 8859-1, as CoreFoundation reads it, so the byte 0xE9 is `é`. v1 returned the bytes as they were, which made a string that is not valid UTF-8, unless the writer had put UTF-8 there against the format: such a string now reads as two characters for each of its non-ASCII ones, as it does in `plutil`.

The fraction of a second of a binary date is now read exactly as stored. v1 added the seconds between 1970 and 2001 to it first, in floating point, which could move the result by up to 119 nanoseconds.

### UIDs

CoreFoundation keeps a UID in 32 bits, and v2 holds every format to that:

- A binary UID above `math.MaxUint32` is a `*SyntaxError`, and so is a `CF$UID` dictionary in an XML or GNUstep document whose integer is negative or above that. v1 returned them as they were, where `plutil` rejects the binary file and reads `-1` as 4294967295 and 4294967296 as 0.
- An integer outside that range decoded into a `UID` is an `*UnmarshalTypeError`.
- `Marshal` returns an error for a `UID` above `math.MaxUint32`. v1 wrote it: `plutil` rejects the binary file, and reads another number from the XML one.

## Encoding

### nil values

A nil value is a nil pointer, a nil interface value or a nil result of `MarshalPlist`. Property lists have no way to write one.

- The `MarshalPlist` or `MarshalText` method of a nil pointer is not called; the pointer is treated like any other nil value, as in `encoding/json`. v1 called pointer-receiver methods on a nil pointer. As the root value, such a pointer is now the error `plist: no root element to encode`, where v1 wrote what its method returned.
- A nil struct field is left out, as in v1. That now includes a nil pointer held in an interface type that has methods, such as a field of type `error` or `fmt.Stringer`, for which v1 returned an error.
- A nil element of an array is an error, `plist: cannot encode a nil array element`. v1 dropped it from XML and binary output, which moved the elements after it, and wrote an empty element in OpenStep and GNUstep, `(a,,b,)`, which `plutil` rejects. Remove nil elements before encoding if dropping them is what you want.
- A nil value in a map is an error, `plist: cannot encode a nil map value for key "k"`. v1 left the key out. `plutil` rejects a null in both places as well.

### Marshal methods, dates and interfaces

- `MarshalPlist` and `MarshalText` are found behind any number of pointers and interface values, as in `encoding/json`. v1 looked one level deep, so a `**T` or a `*any` holding a `T` was written as the plain struct, without calling the method of `T`.
- A `time.Time` held in an interface type that has methods, such as a field of type `fmt.Stringer`, is written as a date. v1 wrote the string its `MarshalText` returns. Any other value in such an interface is still an error unless it implements `Marshaler` or `encoding.TextMarshaler`.
- A slice or array whose element type is a byte type with a `MarshalPlist` or `MarshalText` method, on the type or on a pointer to it, is written as an array with one value for each element, as in `encoding/json`. v1 wrote it as data and never called the method.
- A value that leads back to itself through pointers, interface values or `MarshalPlist` results alone is the error `plist: cannot encode a value that leads back to itself`: a `MarshalPlist` that returns its receiver, or `var x any; x = &x`. v1 ran out of stack or never returned.

### Binary dates

A binary date is a 64-bit float of seconds since 2001. v2 converts the whole seconds exactly and rounds only the fraction. v1 rounded the nanoseconds since 1970 first, so a date after the year 2116 could be written a microsecond early, `23:47:01` coming back as `23:47:00.999999046`. The bytes written for a date with a fraction of a second can differ from v1's in the last bit.

### Nesting depth and values that contain themselves

`Marshal` returns the error `plist: cannot encode a value that nests too deeply or contains itself` for arrays and dictionaries nested more than 128 deep, the depth `Unmarshal` reads. v1 wrote such a document, which neither it nor v2 could read back, and ran out of stack, ending the program, for a value that contains itself: a pointer cycle, a map or a slice that holds itself.

`Unmarshal` counts that depth the same way in every format, as arrays and dictionaries inside one another. v1 also counted the `<plist>` element and the innermost value, so an XML document could nest 126 deep, a text document 127 and a binary one 128.

### Strings that cannot be written

- A string or a dictionary key that is not valid UTF-8 is the error `plist: cannot encode a string that is not valid UTF-8`, in every format. v1 wrote U+FFFD for each invalid byte, so the string did not come back as it was, and two keys could become one.
- In XML, a string or a key with a character that XML cannot represent is an error, `plist: cannot encode the character U+0001 in an XML property list`: U+FFFE, U+FFFF, and the control characters below U+0020 other than tab, line feed and carriage return. v1 wrote U+FFFD in its place. `plutil` writes most of them as they are, which is not XML and cannot be read back by this package. The other three formats write these characters and read them back, so encode such a value in one of them, or remove the characters first.

### OpenStep and GNUstep strings

- U+0000 is written as the escape `\000`. v1 wrote the byte itself, and a document that starts with a quote and that byte is taken for UTF-16 by v1, v2 and `plutil` alike.
- U+0080 to U+00FF are written as `\U00XX` escapes. v1 wrote octal escapes, which `plutil` reads as other characters.
- A rune above U+FFFF is written as two `\U` escapes that form a UTF-16 surrogate pair. v1 wrote five or six hex digits, which no reader, v1 included, reads back correctly.

### Promoted fields

Promoting the exported fields of unexported embedded structs (see [Struct fields](#struct-fields)) can change what `Marshal` does with types that v1 encoded:

- A promoted field of a type that cannot be encoded, such as a channel, makes `Marshal` return an error.
- A promoted field that leads back to the value that holds it makes `Marshal` recurse until the program runs out of stack, since `Marshal` does not detect cycles.

### Panics

A panic in a `MarshalPlist` or `MarshalText` method, or in the `io.Writer` of an `Encoder`, is not recovered. v1 returned a panic that held an `error` as the error of `Marshal` or `Encode`.
