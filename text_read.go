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
	"io"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

type textParser struct {
	reader io.Reader
	format int

	input string
	start int
	pos   int
	width int
	depth int // runzero patch: current container-nesting depth
}

func decodeUTF16(buffer []byte, bo binary.ByteOrder) (string, error) {
	if len(buffer)%2 != 0 {
		return "", errors.New("truncated utf16")
	}

	tmp := make([]uint16, len(buffer)/2)
	for i := 0; i < len(buffer); i += 2 {
		tmp[i/2] = bo.Uint16(buffer[i : i+2])
	}
	return string(utf16.Decode(tmp)), nil
}

func decodeTextInput(buffer []byte) (string, error) {
	if len(buffer) >= 3 && buffer[0] == 0xEF && buffer[1] == 0xBB && buffer[2] == 0xBF {
		// UTF-8 BOM
		return zeroCopy8BitString(buffer, 3, len(buffer)-3), nil
	} else if len(buffer) >= 2 {
		// UTF-16 guesses

		switch {
		// stream is big-endian (BOM is FE FF or head is 00 XX)
		case (buffer[0] == 0xFE && buffer[1] == 0xFF):
			return decodeUTF16(buffer[2:], binary.BigEndian)
		case (buffer[0] == 0 && buffer[1] != 0):
			return decodeUTF16(buffer, binary.BigEndian)

		// stream is little-endian (BOM is FF FE or head is XX 00)
		case (buffer[0] == 0xFF && buffer[1] == 0xFE):
			return decodeUTF16(buffer[2:], binary.LittleEndian)
		case (buffer[0] != 0 && buffer[1] == 0):
			return decodeUTF16(buffer, binary.LittleEndian)
		}
	}

	// fallback: assume ASCII (not great!)
	return zeroCopy8BitString(buffer, 0, len(buffer)), nil
}

func (p *textParser) parseDocument() (pval cfValue, parseError error) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(runtime.Error); ok {
				panic(r)
			}
			err, ok := r.(error)
			if !ok {
				panic(r)
			}
			parseError = syntaxError{"text", err}
		}
	}()

	buffer, err := io.ReadAll(p.reader)
	if err != nil {
		panic(err)
	}

	p.input, err = decodeTextInput(buffer)
	if err != nil {
		panic(err)
	}

	val := p.parseValue()

	p.skipWhitespaceAndComments()
	if p.peek() != eof {
		if _, ok := val.(cfString); !ok {
			p.failf("garbage after end of document")
		}

		// Try parsing as .strings.
		// See -[NSDictionary propertyListFromStringsFileFormat:].
		p.start = 0
		p.pos = 0
		val = p.parseDict(true)
	}

	pval = val
	return pval, parseError
}

const eof rune = -1

func (p *textParser) failf(e string, args ...any) {
	line := strings.Count(p.input[:p.pos], "\n")
	char := p.pos - strings.LastIndex(p.input[:p.pos], "\n") - 1
	panic(fmt.Errorf("%s at line %d character %d", fmt.Sprintf(e, args...), line, char))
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

func (p *textParser) scanUntil(ch rune) {
	if x := strings.IndexRune(p.input[p.pos:], ch); x >= 0 {
		p.pos += x
		return
	}
	p.pos = len(p.input)
}

func (p *textParser) scanUntilAny(chs string) {
	if x := strings.IndexAny(p.input[p.pos:], chs); x >= 0 {
		p.pos += x
		return
	}
	p.pos = len(p.input)
}

func (p *textParser) scanWhileIn(ch *byteSet) {
	for ch.contains(p.next()) {
	}
	p.backup()
}

func (p *textParser) scanUntilIn(ch *byteSet) {
	var r rune
	for {
		r = p.next()
		if r == eof || ch.contains(r) {
			break
		}
	}
	p.backup()
}

func (p *textParser) skipWhitespaceAndComments() {
loop:
	for {
		p.scanWhileIn(&whitespaceSet)
		switch {
		case strings.HasPrefix(p.input[p.pos:], "//"):
			p.scanUntilIn(&newlineSet)
		case strings.HasPrefix(p.input[p.pos:], "/*"):
			if x := strings.Index(p.input[p.pos:], "*/"); x >= 0 {
				p.pos += x + 2 // skip the */ as well
				continue       // consume more whitespace
			}
			p.failf("unexpected eof in block comment")
		default:
			break loop
		}
	}
	p.ignore()
}

func (p *textParser) parseOctalDigits(maxDigits int) uint64 {
	var val uint64

	for i := 0; i < maxDigits; i++ {
		r := p.next()

		if r >= '0' && r <= '7' {
			val <<= 3
			val |= uint64((r - '0'))
		} else {
			p.backup()
			break
		}
	}
	return val
}

func (p *textParser) parseHexDigits(maxDigits int) uint64 {
	var val uint64

	for i := 0; i < maxDigits; i++ {
		r := p.next()

		switch {
		case r >= 'a' && r <= 'f':
			val <<= 4
			val |= 10 + uint64((r - 'a'))
		case r >= 'A' && r <= 'F':
			val <<= 4
			val |= 10 + uint64((r - 'A'))
		case r >= '0' && r <= '9':
			val <<= 4
			val |= uint64((r - '0'))
		default:
			p.backup()
			return val
		}
	}
	return val
}

// the \ has already been consumed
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
	case 'x': // This is our extension.
		s = string(rune(p.parseHexDigits(2)))
	case 'u', 'U': // 'u' is a GNUstep extension.
		s = string(rune(p.parseHexDigits(4)))
	case '0', '1', '2', '3', '4', '5', '6', '7':
		p.backup() // we've already consumed one of the digits
		s = string(rune(p.parseOctalDigits(3)))
	default:
		p.backup() // everything else should be accepted
	}
	p.ignore() // skip the entire escape sequence
	return s
}

// the " has already been consumed
func (p *textParser) parseQuotedString() cfString {
	p.ignore() // ignore the "

	slowPath := false
	var s strings.Builder

	for {
		p.scanUntilAny(`"\`)
		switch p.peek() {
		case eof:
			p.failf("unexpected eof in quoted string")
		case '"':
			section := p.emit()
			p.pos++ // skip "
			if !slowPath {
				return cfString(section)
			}

			s.WriteString(section)
			return cfString(s.String())
		case '\\':
			slowPath = true
			s.WriteString(p.emit())
			p.next() // consume \
			s.WriteString(p.parseEscape())
		}
	}
}

func (p *textParser) parseUnquotedString() cfString {
	p.scanUntilIn(&gnustepQuoted)
	s := p.emit()
	if s == "" {
		p.failf("invalid unquoted string (found an unquoted character that should be quoted?)")
	}

	return cfString(s)
}

// the { has already been consumed
func (p *textParser) parseDict(ignoreEOF bool) cfValue {
	var keypv cfValue
	var keys []string
	var values []cfValue
outer:
	for {
		p.skipWhitespaceAndComments()

		switch p.next() {
		case eof:
			if !ignoreEOF {
				p.failf("unexpected eof in dictionary")
			}
			fallthrough
		case '}':
			break outer
		case '"':
			keypv = p.parseQuotedString()
		default:
			p.backup()
			keypv = p.parseUnquotedString()
		}

		// INVARIANT: key can't be nil; parseQuoted and parseUnquoted
		// will panic out before they return nil.

		p.skipWhitespaceAndComments()

		var val cfValue
		switch p.next() {
		case ';':
			// This is supposed to be .strings-specific.
			// GNUstep parses this as an empty string.
			// Apple copies the key like we do.
			val = keypv
		case '=':
			// whitespace is consumed within
			val = p.parseValue()

			p.skipWhitespaceAndComments()

			if p.next() != ';' {
				p.failf("missing ; in dictionary")
			}
		default:
			p.failf("missing = in dictionary")
		}

		key, ok := keypv.(cfString)
		if !ok {
			p.failf("dictionary key is not a string")
		}

		keys = append(keys, string(key))
		values = append(values, val)
	}

	dict := &cfDict{keys: keys, values: values}
	return dict.maybeUID(p.format == OpenStepFormat)
}

// the ( has already been consumed
func (p *textParser) parseArray() *cfArray {
	var values []cfValue
outer:
	for {
		p.skipWhitespaceAndComments()

		switch p.next() {
		case eof:
			p.failf("unexpected eof in array")
		case ')':
			break outer // done here
		case ',':
			continue // restart; ,) is valid and we don't want to blow it
		default:
			p.backup()
		}

		values = append(values, p.parseValue()) // whitespace is consumed within
	}
	return &cfArray{values}
}

// the <* have already been consumed
func (p *textParser) parseGNUstepValue() cfValue {
	typ := p.next()

	if typ == '>' || typ == eof { // <*>, <*EOF
		p.failf("invalid GNUStep extended value")
	}

	if typ != 'I' && typ != 'R' && typ != 'B' && typ != 'D' {
		// early out: no need to collect the value if we'll fail to understand it
		p.failf("unknown GNUStep extended value type `" + string(typ) + "'")
	}

	if p.peek() == '"' { // <*x"
		p.next()
	}

	p.ignore()
	p.scanUntil('>')

	if p.peek() == eof { // <*xEOF or <*x"EOF
		p.failf("unterminated GNUStep extended value")
	}

	if p.empty() { // <*x>, <*x"">
		p.failf("empty GNUStep extended value")
	}

	v := p.emit()
	p.next() // consume the >

	if v[len(v)-1] == '"' {
		// GNUStep tolerates malformed quoted values, as in <*I5"> and <*I"5>
		// It purportedly does so by stripping the trailing quote
		v = v[:len(v)-1]
	}

	switch typ {
	case 'I':
		if len(v) == 0 {
			p.failf("truncated GNUStep extended value")
		}
		if v[0] == '-' {
			n := mustParseInt(v, 10, 64)
			return &cfInteger{signed: true, value: uint64(n)}
		}

		n := mustParseUint(v, 10, 64)
		return &cfInteger{signed: false, value: n}
	case 'R':
		n := mustParseFloat(v, 64)
		return &cfReal{value: n} // TODO(DH) 32/64
	case 'B':
		if len(v) == 0 {
			p.failf("truncated GNUStep extended value")
		}
		b := v[0] == 'Y'
		return cfBool(b)
	case 'D':
		t, err := time.Parse(textDateLayout, v)
		if err != nil {
			p.failf(err.Error())
		}

		return cfDate(t.In(time.UTC))
	}
	// We should never get here; we checked the type above
	return nil
}

// the <[ have already been consumed
func (p *textParser) parseGNUstepBase64() cfData {
	p.ignore()
	p.scanUntil(']')
	v := p.emit()

	if p.next() != ']' {
		p.failf("invalid GNUStep base64 data (expected ']')")
	}

	if p.next() != '>' {
		p.failf("invalid GNUStep base64 data (expected '>')")
	}

	// Emulate NSDataBase64DecodingIgnoreUnknownCharacters
	filtered := strings.Map(base64Set.filter, v)
	data, err := base64.StdEncoding.DecodeString(filtered)
	if err != nil {
		p.failf("invalid GNUStep base64 data: " + err.Error())
	}
	return cfData(data)
}

// The < has already been consumed
func (p *textParser) parseHexData() cfData {
	buf := []byte{}
	c := 0

	for {
		r := p.next()
		switch r {
		case eof:
			p.failf("unexpected eof in data")
		case '>':
			if c&1 == 1 {
				p.failf("uneven number of hex digits in data")
			}
			p.ignore()
			return cfData(buf)
		// Apple and GNUstep both want these in pairs. We are a bit more lax.
		// GS accepts comments too, but that seems like a lot of work.
		case ' ', '\t', '\n', '\r', '\u2028', '\u2029':
			continue
		}

		var nibble byte
		switch {
		case r >= 'a' && r <= 'f':
			nibble = 10 + byte((r - 'a'))
		case r >= 'A' && r <= 'F':
			nibble = 10 + byte((r - 'A'))
		case r >= '0' && r <= '9':
			nibble = byte((r - '0'))
		default:
			p.failf("unexpected hex digit `%c'", r)
		}

		if c&1 == 0 {
			buf = append(buf, nibble<<4)
		} else {
			buf[len(buf)-1] |= nibble
		}
		c++
	}
}

func (p *textParser) parseValue() cfValue {
	// runzero patch: bound recursion depth. parseDictionary and
	// parseArray recurse back into parsePlistValue once per nested value, so a
	// deeply nested text/OpenStep plist would otherwise overflow the goroutine
	// stack (an unrecoverable fatal error). Guarding here covers both.
	p.depth++
	if p.depth > maxParseDepth {
		panic(errMaxDepthExceeded)
	}
	defer func() { p.depth-- }()

	for {
		p.skipWhitespaceAndComments()

		switch p.next() {
		case eof:
			return &cfDict{}
		case '<':
			switch p.next() {
			case '*':
				p.format = GNUStepFormat
				return p.parseGNUstepValue()
			case '[':
				p.format = GNUStepFormat
				return p.parseGNUstepBase64()
			default:
				p.backup()
				return p.parseHexData()
			}
		case '"':
			return p.parseQuotedString()
		case '{':
			return p.parseDict(false)
		case '(':
			return p.parseArray()
		default:
			p.backup()
			return p.parseUnquotedString()
		}
	}
}

func newTextParser(r io.Reader) *textParser {
	return &textParser{
		reader: r,
		format: OpenStepFormat,
	}
}

type byteSet [4]uint64

func (s *byteSet) filter(ch rune) rune {
	if s.contains(ch) {
		return ch
	}
	return -1
}

func (s *byteSet) contains(ch rune) bool {
	return ch >= 0 && ch <= 255 && s.containsByte(byte(ch))
}

func (s *byteSet) containsByte(ch byte) bool {
	return (s[ch/64]&(1<<(ch%64)) > 0)
}

// Bitmap of characters that must be inside a quoted string
// when written to an old-style property list
// Low bits represent lower characters, and each uint64 represents 64 characters.
var gnustepQuoted = byteSet{
	0x78001385ffffffff,
	0xa800000138000000,
	0xffffffffffffffff,
	0xffffffffffffffff,
}

var whitespaceSet = byteSet{
	0x0000000100003f00,
	0x0000000000000000,
	0x0000000000000000,
	0x0000000000000000,
}

var newlineSet = byteSet{
	0x0000000000002400,
	0x0000000000000000,
	0x0000000000000000,
	0x0000000000000000,
}

// Bitmap of characters that are valid in base64-encoded strings.
// Used to filter out non-b64 characters to emulate NSDataBase64DecodingIgnoreUnknownCharacters
var base64Set = byteSet{
	0x23ff880000000000,
	0x07fffffe07fffffe,
	0x0000000000000000,
	0x0000000000000000,
}
