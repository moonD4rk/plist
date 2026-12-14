package plist

import (
	"encoding/hex"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// openstepQuoted holds every byte but the letters, the digits, '$' and '/', which OpenStep text leaves unquoted.
var openstepQuoted = byteSet{
	0xfc007fefffffffff,
	0xf8000001f8000001,
	0xffffffffffffffff,
	0xffffffffffffffff,
}

type textWriter struct {
	out    io.Writer
	format Format
	quoted *byteSet

	indent string
	depth  int

	keyValueSep, entrySep, elementSep []byte
}

func newTextWriter(w io.Writer, format Format, indent string) *textWriter {
	quoted := &openstepQuoted
	if format == FormatGNUstep {
		quoted = &gnustepQuoted
	}
	keyValueSep := []byte(`=`)
	if indent != "" {
		keyValueSep = []byte(` = `)
	}
	return &textWriter{
		out:         w,
		format:      format,
		quoted:      quoted,
		indent:      indent,
		keyValueSep: keyValueSep,
		entrySep:    []byte(`;`),
		elementSep:  []byte(`,`),
	}
}

func (w *textWriter) write(b []byte) {
	n, err := w.out.Write(b)
	if err == nil && n < len(b) {
		err = io.ErrShortWrite
	}
	if err != nil {
		panic(plistError{err})
	}
}

func (w *textWriter) writeString(s string) {
	w.write([]byte(s))
}

func (w *textWriter) writeDocument(root cfValue) {
	w.writeValue(root)
}

func (w *textWriter) quote(s string) string {
	if s == "" {
		return `""`
	}
	var b strings.Builder
	b.Grow(len(s))
	// Unquoted, either prefix would start a comment.
	needsQuotes := strings.HasPrefix(s, "//") || strings.HasPrefix(s, "/*")
	for _, r := range s {
		switch {
		case r > 0xFFFF:
			needsQuotes = true
			high, low := utf16.EncodeRune(r)
			writeUnicodeEscape(&b, high)
			writeUnicodeEscape(&b, low)
		case r > 0x7F:
			needsQuotes = true
			writeUnicodeEscape(&b, r)
		default:
			c := byte(r)
			if w.quoted.containsByte(c) {
				needsQuotes = true
			}

			switch c {
			case 0:
				// Raw, it would make a document that starts with a quote look like UTF-16.
				b.WriteString(`\000`)
			case '\a':
				b.WriteString(`\a`)
			case '\b':
				b.WriteString(`\b`)
			case '\v':
				b.WriteString(`\v`)
			case '\f':
				b.WriteString(`\f`)
			case '\\':
				b.WriteString(`\\`)
			case '"':
				b.WriteString(`\"`)
			default:
				b.WriteByte(c)
			}
		}
	}
	if needsQuotes {
		return `"` + b.String() + `"`
	}
	return b.String()
}

// A \U escape has four hex digits and names a UTF-16 code unit.
func writeUnicodeEscape(b *strings.Builder, unit rune) {
	b.WriteString(`\U`)
	digits := strconv.FormatInt(int64(unit), 16)
	for i := len(digits); i < 4; i++ {
		b.WriteByte('0')
	}
	b.WriteString(digits)
}

func (w *textWriter) writeIndent() {
	if w.indent == "" {
		return
	}
	w.writeString("\n")
	for i := 0; i < w.depth; i++ {
		w.writeString(w.indent)
	}
}

func (w *textWriter) writeValue(value cfValue) {
	switch value := value.(type) {
	case *cfDict:
		w.writeDict(value)
	case *cfArray:
		w.writeArray(value.values)
	case cfString:
		w.writeString(w.quote(string(value)))
	case *cfInteger:
		w.writeInteger(value)
	case *cfReal:
		w.writeReal(value.value)
	case cfBool:
		w.writeBool(bool(value))
	case cfData:
		w.writeData(value)
	case cfDate:
		w.writeDate(time.Time(value))
	case cfUID:
		w.writeValue(value.toDict())
	}
}

func (w *textWriter) writeDict(dict *cfDict) {
	dict.sort()
	w.writeString("{")
	w.depth++
	for i, key := range dict.keys {
		w.writeIndent()
		w.writeString(w.quote(key))
		w.write(w.keyValueSep)
		w.writeValue(dict.values[i])
		w.write(w.entrySep)
	}
	w.depth--
	w.writeIndent()
	w.writeString("}")
}

func (w *textWriter) writeArray(values []cfValue) {
	w.writeString("(")
	w.depth++
	for _, value := range values {
		w.writeIndent()
		w.writeValue(value)
		w.write(w.elementSep)
	}
	w.depth--
	w.writeIndent()
	w.writeString(")")
}

func (w *textWriter) writeInteger(n *cfInteger) {
	text := strconv.FormatUint(n.value, 10)
	if n.signed {
		text = strconv.FormatInt(int64(n.value), 10)
	}
	if w.format == FormatGNUstep {
		w.writeString("<*I")
	}
	w.writeString(text)
	if w.format == FormatGNUstep {
		w.writeString(">")
	}
}

func (w *textWriter) writeReal(f float64) {
	text := strconv.FormatFloat(f, 'g', -1, 64)
	switch {
	case w.format == FormatGNUstep:
		w.writeString("<*R" + text + ">")
	case strings.Contains(text, "+"):
		// CoreFoundation does not read + in an unquoted string.
		w.writeString(`"` + text + `"`)
	default:
		w.writeString(text)
	}
}

func (w *textWriter) writeBool(b bool) {
	switch {
	case w.format == FormatGNUstep && b:
		w.writeString("<*BY>")
	case w.format == FormatGNUstep:
		w.writeString("<*BN>")
	case b:
		w.writeString("1")
	default:
		w.writeString("0")
	}
}

// writeData writes groups of four bytes separated by spaces, as in <0fbd7798 8a>.
func (w *textWriter) writeData(data []byte) {
	var group [9]byte
	group[8] = ' '

	w.writeString("<")
	for i := 0; i < len(data); i += 4 {
		end := i + 4
		size := len(group)
		if end >= len(data) {
			end = len(data)
			size = (end - i) * 2
		}
		hex.Encode(group[:8], data[i:end])
		w.write(group[:size])
	}
	w.writeString(">")
}

func (w *textWriter) writeDate(t time.Time) {
	text := t.In(time.UTC).Format(textDateLayout)
	if w.format == FormatGNUstep {
		w.writeString("<*D")
		w.writeString(text)
		w.writeString(">")
		return
	}
	w.writeString(w.quote(text))
}
