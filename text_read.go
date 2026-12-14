// Parser for text plist formats.
// @see https://github.com/apple/swift-corelibs-foundation/blob/master/CoreFoundation/Parsing.subproj/CFOldStylePList.c
// @see https://github.com/gnustep/libs-base/blob/master/Source/NSPropertyList.m
// This parser also handles strings files.

package plist

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	textDateLayout = "2006-01-02 15:04:05 -0700"

	eof rune = -1
)

// byteSet is a bitmap of the bytes 0-255, byte 0 being the lowest bit of the first word.
type byteSet [4]uint64

func (s *byteSet) contains(r rune) bool {
	return r >= 0 && r <= 255 && s.containsByte(byte(r))
}

func (s *byteSet) containsByte(b byte) bool {
	return s[b/64]&(1<<(b%64)) != 0
}

// filter is for strings.Map: it drops the runes that are not in the set.
func (s *byteSet) filter(r rune) rune {
	if s.contains(r) {
		return r
	}
	return -1
}

// gnustepQuoted holds the bytes that end an unquoted string. GNUstep text quotes the strings that contain them.
var gnustepQuoted = byteSet{
	0x78001385ffffffff,
	0xa800000138000000,
	0xffffffffffffffff,
	0xffffffffffffffff,
}

// isSpace reports the white space of CoreFoundation's parser: tab to carriage return, space, and the
// Unicode line and paragraph separators.
func isSpace(r rune) bool {
	return r >= '\t' && r <= '\r' || r == ' ' || isLineEnd(r)
}

func isLineEnd(r rune) bool {
	return r == '\n' || r == '\r' || r == '\u2028' || r == '\u2029'
}

var base64Set = byteSet{
	0x23ff880000000000,
	0x07fffffe07fffffe,
	0x0000000000000000,
	0x0000000000000000,
}

type textParser struct {
	data   []byte
	format Format

	input string
	start int
	pos   int
	width int
	depth int // containers being read

	// Octal and \u escapes mean one thing in an OpenStep document and another in a GNUstep one, and only
	// a GNUstep value, which can come after them, tells the two apart. So a document is read as OpenStep,
	// and read once more if it turns out to be GNUstep and has such an escape.
	gnustepEscapes bool
	formatEscapes  bool  // an escape was read that GNUstep reads differently
	escapeError    error // the first escape that only OpenStep rejects
}

func newTextParser(data []byte) *textParser {
	return &textParser{
		data:   data,
		format: FormatOpenStep,
	}
}

func decodeUTF16(b []byte, order binary.ByteOrder) (string, error) {
	if len(b)%2 != 0 {
		return "", errors.New("truncated utf16")
	}

	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = order.Uint16(b[2*i:])
	}
	return string(utf16.Decode(units)), nil
}

func decodeTextInput(b []byte) (string, error) {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		b = b[3:]
	} else if len(b) >= 2 {
		switch {
		// Big-endian: the byte order mark FE FF, or a first character below U+0100.
		case b[0] == 0xFE && b[1] == 0xFF:
			return decodeUTF16(b[2:], binary.BigEndian)
		case b[0] == 0 && b[1] != 0:
			return decodeUTF16(b, binary.BigEndian)
		// Little-endian: the byte order mark FF FE, or a first character below U+0100.
		case b[0] == 0xFF && b[1] == 0xFE:
			return decodeUTF16(b[2:], binary.LittleEndian)
		case b[0] != 0 && b[1] == 0:
			return decodeUTF16(b, binary.LittleEndian)
		}
	}
	if !utf8.Valid(b) {
		return "", errors.New("invalid UTF-8")
	}
	return string(b), nil
}

func (p *textParser) parseDocument() (root cfValue, parseError error) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(runtime.Error); ok {
				panic(r)
			}
			err, ok := r.(error)
			if !ok {
				panic(r)
			}
			parseError = wrapSyntaxError(p.format, err)
		}
	}()

	input, err := decodeTextInput(p.data)
	if err != nil {
		panic(err)
	}
	// White space or a comment alone is an empty dictionary, as it is for CoreFoundation; no input at all is not.
	if input == "" {
		panic(errors.New("empty document"))
	}
	p.input = input

	value := p.parseRoot()
	if p.format == FormatGNUstep && p.formatEscapes {
		*p = textParser{data: p.data, format: FormatOpenStep, input: input, gnustepEscapes: true}
		value = p.parseRoot()
	}
	if p.escapeError != nil {
		panic(p.escapeError)
	}
	return value, nil
}

func (p *textParser) parseRoot() cfValue {
	value := p.parseValue()

	p.skipWhitespaceAndComments()
	if p.peek() != eof {
		if _, ok := value.(cfString); !ok {
			p.failf("garbage after end of document")
		}

		// A .strings file is a dictionary without braces; see -[NSDictionary propertyListFromStringsFileFormat:].
		p.start = 0
		p.pos = 0
		p.enter()
		defer p.leave()
		value = p.parseDict(true)
	}
	return value
}

func (p *textParser) errorf(format string, args ...any) error {
	line := strings.Count(p.input[:p.pos], "\n")
	char := p.pos - strings.LastIndex(p.input[:p.pos], "\n") - 1
	return fmt.Errorf("%s at line %d character %d", fmt.Sprintf(format, args...), line, char)
}

func (p *textParser) failf(format string, args ...any) {
	panic(p.errorf(format, args...))
}

func (p *textParser) next() rune {
	if p.pos >= len(p.input) {
		p.width = 0
		return eof
	}
	r, w := utf8.DecodeRuneInString(p.input[p.pos:])
	p.width = w
	p.pos += p.width
	return r
}

func (p *textParser) backup() {
	p.pos -= p.width
}

func (p *textParser) peek() rune {
	r := p.next()
	p.backup()
	return r
}

func (p *textParser) emit() string {
	s := p.input[p.start:p.pos]
	p.start = p.pos
	return s
}

func (p *textParser) ignore() {
	p.start = p.pos
}

func (p *textParser) empty() bool {
	return p.start == p.pos
}

func (p *textParser) scanUntil(r rune) {
	if x := strings.IndexRune(p.input[p.pos:], r); x >= 0 {
		p.pos += x
		return
	}
	p.pos = len(p.input)
}

func (p *textParser) scanUntilAny(chars string) {
	if x := strings.IndexAny(p.input[p.pos:], chars); x >= 0 {
		p.pos += x
		return
	}
	p.pos = len(p.input)
}

func (p *textParser) skipWhitespaceAndComments() {
	for {
		for isSpace(p.next()) {
		}
		p.backup()
		switch {
		case strings.HasPrefix(p.input[p.pos:], "//"):
			for r := p.next(); r != eof && !isLineEnd(r); r = p.next() {
			}
			p.backup()
		case strings.HasPrefix(p.input[p.pos:], "/*"):
			// The search starts past the opening, whose * does not close the comment in "/*/".
			body := p.pos + len("/*")
			x := strings.Index(p.input[body:], "*/")
			if x < 0 {
				p.failf("unexpected eof in block comment")
			}
			p.pos = body + x + len("*/")
		default:
			p.ignore()
			return
		}
	}
}

func hexDigit(r rune) (uint64, bool) {
	switch {
	case r >= '0' && r <= '9':
		return uint64(r - '0'), true
	case r >= 'a' && r <= 'f':
		return uint64(r-'a') + 10, true
	case r >= 'A' && r <= 'F':
		return uint64(r-'A') + 10, true
	}
	return 0, false
}

func (p *textParser) parseOctalDigits(maxDigits int) uint64 {
	var value uint64
	for i := 0; i < maxDigits; i++ {
		r := p.next()
		if r < '0' || r > '7' {
			p.backup()
			break
		}
		value = value<<3 | uint64(r-'0')
	}
	return value
}

func (p *textParser) parseHexDigits(maxDigits int) (value uint64, digits int) {
	for ; digits < maxDigits; digits++ {
		digit, ok := hexDigit(p.next())
		if !ok {
			p.backup()
			break
		}
		value = value<<4 | digit
	}
	return value, digits
}

// parseEscape reads an escape sequence after its backslash.
func (p *textParser) parseEscape() string {
	var s string
	switch p.next() {
	case 'a':
		s = "\a"
	case 'b':
		s = "\b"
	case 'v':
		s = "\v"
	case 'f':
		s = "\f"
	case 't':
		s = "\t"
	case 'r':
		s = "\r"
	case 'n':
		s = "\n"
	case '\\':
		s = `\`
	case '"':
		s = `"`
	case 'U':
		s = string(p.parseUnicodeEscape())
	case 'u':
		// Only GNUstep has this escape. In CoreFoundation the u stands for itself, like the x of \x41.
		if p.gnustepEscapes {
			s = string(p.parseUnicodeEscape())
		} else {
			p.formatEscapes = true
			p.backup()
		}
	case '0', '1', '2', '3', '4', '5', '6', '7':
		p.backup()
		s = string(p.parseOctalEscape())
	default:
		// Any other escaped character stands for itself.
		p.backup()
	}
	p.ignore()
	return s
}

// parseOctalEscape reads the one to three digits of an octal escape. GNUstep reads them as the number of
// a character. CoreFoundation keeps the low byte and reads it as NeXTSTEP text, in which the last two
// bytes stand for nothing.
func (p *textParser) parseOctalEscape() rune {
	value := p.parseOctalDigits(3)
	if p.gnustepEscapes {
		return rune(value)
	}
	if value < utf8.RuneSelf {
		return rune(value)
	}
	p.formatEscapes = true
	b := byte(value)
	if b >= nextstepUnassigned && p.escapeError == nil {
		p.escapeError = p.errorf("octal escape \\%o is not a NeXTSTEP character", b)
	}
	return nextstepRune(b)
}

// parseUnicodeEscape reads the one to four digits of a \U escape, which name a UTF-16 code unit, and the
// low surrogate escape that must follow a high one.
func (p *textParser) parseUnicodeEscape() rune {
	unit, digits := p.parseHexDigits(4)
	if digits == 0 {
		p.failf("missing hex digits in \\U escape")
	}
	r := rune(unit)
	if !utf16.IsSurrogate(r) {
		return r
	}
	start := p.pos
	if p.next() == '\\' {
		if u := p.next(); u == 'U' || u == 'u' && p.gnustepEscapes {
			low, _ := p.parseHexDigits(4)
			if pair := utf16.DecodeRune(r, rune(low)); pair != unicode.ReplacementChar {
				return pair
			}
		}
	}
	p.pos = start
	return unicode.ReplacementChar
}

// parseQuotedString reads a string after its opening quote.
func (p *textParser) parseQuotedString() cfString {
	p.ignore()

	escaped := false
	var b strings.Builder
	for {
		p.scanUntilAny(`"\`)
		switch p.peek() {
		case eof:
			p.failf("unexpected eof in quoted string")
		case '"':
			section := p.emit()
			p.pos++
			if !escaped {
				return cfString(section)
			}
			b.WriteString(section)
			return cfString(b.String())
		case '\\':
			escaped = true
			b.WriteString(p.emit())
			p.next()
			b.WriteString(p.parseEscape())
		}
	}
}

// parseUnquotedString reads a string of the ASCII characters that need no quotes.
func (p *textParser) parseUnquotedString() cfString {
	for r := p.next(); r != eof && r < utf8.RuneSelf && !gnustepQuoted.containsByte(byte(r)); r = p.next() {
	}
	p.backup()
	s := p.emit()
	if s == "" {
		p.failf("invalid unquoted string (found an unquoted character that should be quoted?)")
	}
	return cfString(s)
}

// parseDict reads a dictionary after its '{'. A .strings file is a dictionary without braces that ends at EOF.
func (p *textParser) parseDict(ignoreEOF bool) cfValue {
	var keys []string
	var values []cfValue
loop:
	for {
		p.skipWhitespaceAndComments()

		var key cfString
		switch p.next() {
		case eof:
			if !ignoreEOF {
				p.failf("unexpected eof in dictionary")
			}
			break loop
		case '}':
			break loop
		case '"':
			key = p.parseQuotedString()
		default:
			p.backup()
			key = p.parseUnquotedString()
		}

		p.skipWhitespaceAndComments()

		var value cfValue
		switch p.next() {
		case ';':
			// The .strings shorthand "key;": Apple copies the key, GNUstep reads an empty string.
			value = key
		case '=':
			value = p.parseValue()
			p.skipWhitespaceAndComments()
			if p.next() != ';' {
				p.failf("missing ; in dictionary")
			}
		default:
			p.failf("missing = in dictionary")
		}

		keys = append(keys, string(key))
		values = append(values, value)
	}

	dict := &cfDict{keys: keys, values: values}
	return dict.maybeUID()
}

// parseArray reads an array after its '('. A comma stands between two elements and may follow the last one.
func (p *textParser) parseArray() *cfArray {
	var values []cfValue
	for {
		p.skipWhitespaceAndComments()

		switch p.next() {
		case eof:
			p.failf("unexpected eof in array")
		case ')':
			return &cfArray{values}
		case ',':
			p.failf("missing element before , in array")
		default:
			p.backup()
		}

		values = append(values, p.parseValue())

		p.skipWhitespaceAndComments()
		switch p.next() {
		case eof:
			p.failf("unexpected eof in array")
		case ')':
			return &cfArray{values}
		case ',':
		default:
			p.failf("missing , in array")
		}
	}
}

// parseGNUstepValue reads a typed value such as <*I5> after its "<*".
func (p *textParser) parseGNUstepValue() cfValue {
	typ := p.next()
	if typ == '>' || typ == eof {
		p.failf("invalid GNUstep extended value")
	}
	if typ != 'I' && typ != 'R' && typ != 'B' && typ != 'D' {
		p.failf("unknown GNUstep extended value type `%c'", typ)
	}

	if p.peek() == '"' {
		p.next()
	}
	p.ignore()
	p.scanUntil('>')
	if p.peek() == eof {
		p.failf("unterminated GNUstep extended value")
	}
	if p.empty() {
		p.failf("empty GNUstep extended value")
	}
	v := p.emit()
	p.next()

	// GNUstep reads malformed quoting such as <*I5"> and <*I"5> by dropping the trailing quote.
	v = strings.TrimSuffix(v, `"`)

	switch typ {
	case 'I':
		if v == "" {
			p.failf("truncated GNUstep extended value")
		}
		if v[0] == '-' {
			n := must(strconv.ParseInt(v, 10, 64))
			return &cfInteger{signed: true, value: uint64(n)}
		}
		return &cfInteger{value: must(strconv.ParseUint(v, 10, 64))}
	case 'R':
		return &cfReal{value: must(strconv.ParseFloat(v, 64))}
	case 'B':
		if v != "Y" && v != "N" {
			p.failf("invalid GNUstep boolean %q", v)
		}
		return cfBool(v == "Y")
	default: // 'D'
		t, err := time.Parse(textDateLayout, v)
		if err != nil {
			p.failf("%v", err)
		}
		return cfDate(t.In(time.UTC))
	}
}

// parseGNUstepBase64 reads data such as <[AAEC]> after its "<[".
func (p *textParser) parseGNUstepBase64() cfData {
	p.ignore()
	p.scanUntil(']')
	v := p.emit()

	if p.next() != ']' {
		p.failf("invalid GNUstep base64 data (expected ']')")
	}
	if p.next() != '>' {
		p.failf("invalid GNUstep base64 data (expected '>')")
	}

	// Dropping the other characters is what NSDataBase64DecodingIgnoreUnknownCharacters does.
	data, err := base64.StdEncoding.DecodeString(strings.Map(base64Set.filter, v))
	if err != nil {
		p.failf("invalid GNUstep base64 data: %v", err)
	}
	return cfData(data)
}

// parseHexData reads data such as <0fbd77> after its '<'.
func (p *textParser) parseHexData() cfData {
	data := []byte{}
	digits := 0
	for {
		r := p.next()
		switch r {
		case eof:
			p.failf("unexpected eof in data")
		case '>':
			if digits%2 == 1 {
				p.failf("uneven number of hex digits in data")
			}
			p.ignore()
			return cfData(data)
		case ' ', '\t', '\n', '\r', '\u2028', '\u2029':
			// Apple and GNUstep allow white space only between pairs of digits.
			if digits%2 == 1 {
				p.failf("white space between the two hex digits of a byte in data")
			}
			continue
		}

		nibble, ok := hexDigit(r)
		if !ok {
			p.failf("unexpected hex digit `%c'", r)
		}
		if digits%2 == 0 {
			data = append(data, byte(nibble)<<4)
		} else {
			data[len(data)-1] |= byte(nibble)
		}
		digits++
	}
}

func (p *textParser) enter() {
	p.depth++
	if p.depth > maxParseDepth {
		panic(errMaxDepthExceeded)
	}
}

func (p *textParser) leave() {
	p.depth--
}

func (p *textParser) parseValue() cfValue {
	p.skipWhitespaceAndComments()
	switch p.next() {
	case eof:
		return &cfDict{}
	case '<':
		switch p.next() {
		case '*':
			p.format = FormatGNUstep
			return p.parseGNUstepValue()
		case '[':
			p.format = FormatGNUstep
			return p.parseGNUstepBase64()
		default:
			p.backup()
			return p.parseHexData()
		}
	case '"':
		return p.parseQuotedString()
	case '{':
		p.enter()
		defer p.leave()
		return p.parseDict(false)
	case '(':
		p.enter()
		defer p.leave()
		return p.parseArray()
	default:
		p.backup()
		return p.parseUnquotedString()
	}
}

const nextstepUnassigned = 0xFE

// nextstepRunes maps the upper half of the NeXTSTEP encoding to Unicode. 0xFE and 0xFF are not assigned.
var nextstepRunes = [128]rune{
	0x00A0, 0x00C0, 0x00C1, 0x00C2, 0x00C3, 0x00C4, 0x00C5, 0x00C7,
	0x00C8, 0x00C9, 0x00CA, 0x00CB, 0x00CC, 0x00CD, 0x00CE, 0x00CF,
	0x00D0, 0x00D1, 0x00D2, 0x00D3, 0x00D4, 0x00D5, 0x00D6, 0x00D9,
	0x00DA, 0x00DB, 0x00DC, 0x00DD, 0x00DE, 0x00B5, 0x00D7, 0x00F7,
	0x00A9, 0x00A1, 0x00A2, 0x00A3, 0x2044, 0x00A5, 0x0192, 0x00A7,
	0x00A4, 0x2019, 0x201C, 0x00AB, 0x2039, 0x203A, 0xFB01, 0xFB02,
	0x00AE, 0x2013, 0x2020, 0x2021, 0x00B7, 0x00A6, 0x00B6, 0x2022,
	0x201A, 0x201E, 0x201D, 0x00BB, 0x2026, 0x2030, 0x00AC, 0x00BF,
	0x00B9, 0x02CB, 0x00B4, 0x02C6, 0x02DC, 0x00AF, 0x02D8, 0x02D9,
	0x00A8, 0x00B2, 0x02DA, 0x00B8, 0x00B3, 0x02DD, 0x02DB, 0x02C7,
	0x2014, 0x00B1, 0x00BC, 0x00BD, 0x00BE, 0x00E0, 0x00E1, 0x00E2,
	0x00E3, 0x00E4, 0x00E5, 0x00E7, 0x00E8, 0x00E9, 0x00EA, 0x00EB,
	0x00EC, 0x00C6, 0x00ED, 0x00AA, 0x00EE, 0x00EF, 0x00F0, 0x00F1,
	0x0141, 0x00D8, 0x0152, 0x00BA, 0x00F2, 0x00F3, 0x00F4, 0x00F5,
	0x00F6, 0x00E6, 0x00F9, 0x00FA, 0x00FB, 0x0131, 0x00FC, 0x00FD,
	0x0142, 0x00F8, 0x0153, 0x00DF, 0x00FE, 0x00FF, 0xFFFD, 0xFFFD,
}

func nextstepRune(b byte) rune {
	if b < 0x80 {
		return rune(b)
	}
	return nextstepRunes[b-0x80]
}
