# plist - A pure Go property list transcoder

[![Tests](https://github.com/moonD4rk/plist/actions/workflows/test.yml/badge.svg)](https://github.com/moonD4rk/plist/actions/workflows/test.yml) [![Lint](https://github.com/moonD4rk/plist/actions/workflows/lint.yml/badge.svg)](https://github.com/moonD4rk/plist/actions/workflows/lint.yml) [![Go Reference](https://pkg.go.dev/badge/github.com/moond4rk/plist/v2.svg)](https://pkg.go.dev/github.com/moond4rk/plist/v2) [![Go Report Card](https://goreportcard.com/badge/github.com/moond4rk/plist/v2)](https://goreportcard.com/report/github.com/moond4rk/plist/v2)

A modern Go library for encoding and decoding Apple property list files.

This is a modernized fork of [howett.net/plist](https://pkg.go.dev/howett.net/plist), updated for idiomatic Go 1.20+ development. See [Changes from upstream](#changes-from-upstream) for details.

> **v2 is the current version.** [MIGRATION.md](MIGRATION.md) lists every change from v1. v1 stays available as `github.com/moond4rk/plist`, on the [`v1` branch](https://github.com/moonD4rk/plist/tree/v1), and receives security fixes only.

## Install

```
go get github.com/moond4rk/plist/v2
```

```go
import "github.com/moond4rk/plist/v2"
```

The package name is `plist`.

## Features

- Encode and decode property lists from/to Go structs, maps, slices and basic types
- Supports all four formats: **XML**, **Binary**, **OpenStep**, and **GNUstep**
- Automatic format detection on decode
- Struct tags (`plist:"name,omitempty"`) for field customization
- Custom marshaler/unmarshaler interfaces
- Meant for untrusted input: no panics, and work bounded by the size of the input
- Zero third-party dependencies

## Usage

### Encode a struct to XML plist

```go
type SparseBundleHeader struct {
    InfoDictionaryVersion string `plist:"CFBundleInfoDictionaryVersion"`
    BandSize              uint64 `plist:"band-size"`
    BackingStoreVersion   int    `plist:"bundle-backingstore-version"`
    DiskImageBundleType   string `plist:"diskimage-bundle-type"`
    Size                  uint64 `plist:"size"`
}

data := &SparseBundleHeader{
    InfoDictionaryVersion: "6.0",
    BandSize:              8388608,
    Size:                  4 * 1048576 * 1024 * 1024,
    DiskImageBundleType:   "com.apple.diskimage.sparsebundle",
    BackingStoreVersion:   1,
}

// Encode to XML with indentation
out, err := plist.MarshalIndent(data, plist.FormatXML, "\t")
```

### Decode a plist file

```go
f, _ := os.Open("Info.plist")
defer f.Close()

var config map[string]any
decoder := plist.NewDecoder(f)
err := decoder.Decode(&config)
// decoder.Format() reports the detected format (plist.FormatXML, plist.FormatBinary, ...)
```

### Marshal to different formats

```go
value := map[string]any{
    "name":    "example",
    "count":   42,
    "enabled": true,
    "tags":    []string{"go", "plist"},
}

xmlBytes, _    := plist.Marshal(value, plist.FormatXML)
binaryBytes, _ := plist.Marshal(value, plist.FormatBinary)
```

### Unmarshal from bytes

```go
xmlData := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>name</key>
    <string>example</string>
    <key>count</key>
    <integer>42</integer>
</dict>
</plist>`)

var result map[string]any
err := plist.Unmarshal(xmlData, &result)
```

### Stream encoding

```go
encoder := plist.NewEncoder(os.Stdout, plist.FormatXML)
encoder.SetIndent("\t")
err := encoder.Encode(value)
```

## Supported formats

| Constant         | Format       | Description                                |
| ---------------- | ------------ | ------------------------------------------ |
| `FormatXML`      | Apple XML    | Standard `.plist` files used by macOS/iOS  |
| `FormatBinary`   | Apple Binary | Compact binary representation (`bplist00`) |
| `FormatOpenStep` | OpenStep     | Legacy NeXTSTEP text format                |
| `FormatGNUstep`  | GNUstep      | Extended ASCII format with typed values    |

## Struct tags

```go
type Example struct {
    Name    string `plist:"display_name"`         // custom key name
    Count   int    `plist:"count,omitempty"`       // omit if empty: false, 0, nil or zero length
    Ignored string `plist:"-"`                     // skip this field
}
```

## Errors

```go
var syntaxErr *plist.SyntaxError
var typeErr *plist.UnmarshalTypeError
switch {
case errors.As(err, &syntaxErr):
    // A malformed document; syntaxErr.Format is the format it was read as.
case errors.As(err, &typeErr):
    // A value that does not fit its Go type, such as a string decoded into an int.
case errors.Is(err, plist.ErrLimitExceeded):
    // A document that nests too deeply or expands to too many values.
}
```

## Untrusted input

`Unmarshal` and `Decoder.Decode` are meant for documents from any source. Whatever the input, they return a result or an error without panicking, and the work they do is bounded by the size of the input, or by a fixed allowance where that is larger: nesting and the expansion of shared references are limited (see [Decoding limits](#decoding-limits)). A document that breaks one of these promises is a security bug.

Left to the caller:

- **Input size.** The package does not limit it. Wrap the reader in `io.LimitReader`, or a request body in `http.MaxBytesReader`.
- **The size of your Go types.** Each value of a document takes the size of the Go type it is stored in, so a small document decoded into a type such as `[][4096]byte` takes far more memory than the same document decoded into `any`.
- **Panics in your own code.** A panic in a `MarshalPlist`, `UnmarshalPlist`, `MarshalText` or `UnmarshalText` method, or in an `io.Reader` or `io.Writer`, is not recovered. When you decode in a goroutine of your own, recover there if such a panic must not end the program.
- **Methods called for shared values.** A binary property list can refer to one value from many places. `UnmarshalPlist` and `UnmarshalText` run for every reference, so the cost of what they do can grow beyond the size of the document. The package itself copies a shared string once: every `UnmarshalText` call for it gets the same bytes, which the method must not change.
- **Telling errors apart.** `errors.Is(err, plist.ErrLimitExceeded)` reports a document over a limit, and a `*plist.SyntaxError` a malformed one (see [Errors](#errors)).

## Decoding limits

`Unmarshal` and `Decoder.Decode` return an error that wraps `plist.ErrLimitExceeded` for a document that asks for an unreasonable amount of work:

- Arrays and dictionaries nested deeper than 128 levels, counted the same way in every format. `Marshal` returns an error for a value nested deeper, or one that contains itself, so that what it writes can be read back.
- A binary property list that exceeds its budget, the larger of its size in bytes and 524,288. Reading its objects may not take more object references and bytes of strings and data than the budget, which happens only when objects overlap, and it may not expand to more values than the budget once every reference to a shared object is followed. A binary property list that shares no containers never reaches the budget.

That there are limits is part of the API. The two numbers are not, and may change.

## Differences from CoreFoundation

The package aims to read a document the way CoreFoundation does, which `plutil` shows, and GNUstep text the way GNUstep does. These differences are known:

- **Read differently.**
  - A carriage return written as such in an XML string is read as a line feed, because `encoding/xml` normalizes line ends; CoreFoundation keeps it. Written as `&#13;`, which is how `Marshal` writes it, both keep it.
  - A dictionary `{CF$UID = 5;}` in an OpenStep document is a `UID`, so that a UID written as text reads back as one; `plutil` reads a dictionary.
  - An XML dictionary whose only key is `CF$UID` stays a dictionary if its value is a `<real>`; `plutil` reads a UID.
- **Rejected here, read by `plutil`.**
  - XML: a control character in a string, an encoding other than UTF-8 or `version="1.1"` in the XML declaration, UTF-16, an attribute value without quotes, `--` inside a comment, and a `<key>` element outside a dictionary.
  - XML values: an integer with a plus sign or white space around it, a real with white space around it or outside the range of a `float64`, base64 data with stray characters or without padding, and a date with a year of more than four digits or a field out of range, such as January 32.
  - Text: strings in single quotes, a block comment that is not closed, UTF-32, and a document whose first key starts with `bplist`.
  - Any format: arrays and dictionaries nested more than 128 deep, where `plutil` reads about 512.
- **Read here, rejected by `plutil`.**
  - Kept on purpose: a text string without quotes that holds one of `! # % & * + ? @ ^ | ~`, which GNUstep allows, and an empty XML `<data/>` element, which v1 wrote up to v1.2.2.
  - May be rejected by a later release: text in UTF-16 without a byte order mark; in XML, CDATA inside `<integer>`, `<date>` or `<data>`, a character reference to a surrogate such as `&#xD800;` (read as U+FFFD), an XML declaration with an empty encoding, and a markup declaration other than `<!DOCTYPE>` before the root element; in a binary document, an entry of the offset table that no object refers to and that points past the objects.
- **Not written here, written by `plutil`.** A string with a control character that XML cannot represent, such as U+0001, is an error when encoding to XML; `plutil` writes the character as it is. The binary and text formats hold such strings.
- **OpenStep strings as other types.** An OpenStep document holds only strings. One is parsed as a boolean by `strconv.ParseBool`, so `YES` and `NO` are not booleans, and as an integer in decimal only.

## Changes from upstream

This fork modernizes [howett.net/plist](https://pkg.go.dev/howett.net/plist) for current Go development practices:

- **Go 1.20 minimum** - updated from Go 1.12
- **Zero dependencies** - removed `go-flags` and `yaml.v3` (CLI tools removed)
- **Modern Go idioms** - `any` instead of `interface{}`, `//go:build` tags, no `unsafe`
- **Deprecated APIs removed** - replaced `io/ioutil` with `io`/`os` equivalents
- **Performance improvements** - `strings.Builder` for text format encoding
- **Bug fixes** - empty `<plist/>` now correctly returns an error; stronger test assertions
- **CI/Lint** - golangci-lint v2 with comprehensive linter configuration
- **Dead code removed** - Go 1.6/1.7 compatibility shims, AppEngine build variants
- **v2** - a typed `Format`, decoding from any `io.Reader`, exported error types, decoding rules close to `encoding/json`, stricter XML and the text escapes CoreFoundation reads; see [MIGRATION.md](MIGRATION.md)

## Requirements

- Go 1.20+
