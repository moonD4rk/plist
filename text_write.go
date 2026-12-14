package plist

import (
	"encoding/hex"
	"io"
	"strconv"
	"strings"
	"time"
)

type textWriter struct {
	out    io.Writer
	format int

	quoted *byteSet

	indent string
	depth  int

	keyValueSep, entrySep, elementSep []byte
}

var (
	textDateLayout = "2006-01-02 15:04:05 -0700"
	padding        = "0000"
)

func (w *textWriter) writeDocument(pval cfValue) {
	w.writeValue(pval)
}

func (w *textWriter) quote(str string) string {
	if str == "" {
		return `""`
	}
	var b strings.Builder
	b.Grow(len(str))
	// Unquoted, either prefix would start a comment.
	quot := strings.HasPrefix(str, "//") || strings.HasPrefix(str, "/*")
	for _, r := range str {
		switch {
		case r > 0xFF:
			quot = true
			b.WriteString(`\U`)
			us := strconv.FormatInt(int64(r), 16)
			// Pad to >=4 hex digits without slicing a fixed-width string (the old
			// padding[len(us):] panicked on astral runes >= U+10000). NB: a single
			// 5-6 digit \U is not a faithful OpenStep/GNUStep escape — that format
			// encodes UTF-16 code units, so astral runes need a surrogate pair, and
			// this package's text parser reads only 4 hex digits. Such runes do NOT
			// round-trip through OpenStep/GNUStep (they do through XML/Binary); this
			// branch only guarantees Marshal no longer panics. See TestAstralRuneMarshal.
			for i := len(us); i < 4; i++ {
				b.WriteByte('0')
			}
			b.WriteString(us)
		case r > 0x7F:
			quot = true
			b.WriteByte('\\')
			us := strconv.FormatInt(int64(r), 8)
			b.WriteString(padding[1+len(us):])
			b.WriteString(us)
		default:
			c := uint8(r)
			if w.quoted.containsByte(c) {
				quot = true
			}

			switch c {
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
			case '\t', '\r', '\n':
				fallthrough
			default:
				b.WriteByte(c)
			}
		}
	}
	if quot {
		return `"` + b.String() + `"`
	}
	return b.String()
}

func (w *textWriter) deltaIndent(depthDelta int) {
	if depthDelta < 0 {
		w.depth--
	} else if depthDelta > 0 {
		w.depth++
	}
}

func (w *textWriter) writeIndent() {
	if len(w.indent) == 0 {
		return
	}
	if len(w.indent) > 0 {
		w.out.Write([]byte("\n"))
		for i := 0; i < w.depth; i++ {
			io.WriteString(w.out, w.indent)
		}
	}
}

func (w *textWriter) writeValue(pval cfValue) {
	if pval == nil {
		return
	}

	switch pval := pval.(type) {
	case *cfDict:
		pval.sort()
		w.out.Write([]byte(`{`))
		w.deltaIndent(1)
		for i, k := range pval.keys {
			w.writeIndent()
			io.WriteString(w.out, w.quote(k))
			w.out.Write(w.keyValueSep)
			w.writeValue(pval.values[i])
			w.out.Write(w.entrySep)
		}
		w.deltaIndent(-1)
		w.writeIndent()
		w.out.Write([]byte(`}`))
	case *cfArray:
		w.out.Write([]byte(`(`))
		w.deltaIndent(1)
		for _, v := range pval.values {
			w.writeIndent()
			w.writeValue(v)
			w.out.Write(w.elementSep)
		}
		w.deltaIndent(-1)
		w.writeIndent()
		w.out.Write([]byte(`)`))
	case cfString:
		io.WriteString(w.out, w.quote(string(pval)))
	case *cfInteger:
		if w.format == GNUStepFormat {
			w.out.Write([]byte(`<*I`))
		}
		if pval.signed {
			io.WriteString(w.out, strconv.FormatInt(int64(pval.value), 10))
		} else {
			io.WriteString(w.out, strconv.FormatUint(pval.value, 10))
		}
		if w.format == GNUStepFormat {
			w.out.Write([]byte(`>`))
		}
	case *cfReal:
		// GNUstep does not differentiate between 32/64-bit floats.
		num := strconv.FormatFloat(pval.value, 'g', -1, 64)
		switch {
		case w.format == GNUStepFormat:
			io.WriteString(w.out, `<*R`+num+`>`)
		case strings.Contains(num, "+"):
			// CoreFoundation does not read + in an unquoted string.
			io.WriteString(w.out, `"`+num+`"`)
		default:
			io.WriteString(w.out, num)
		}
	case cfBool:
		if w.format == GNUStepFormat {
			if pval {
				w.out.Write([]byte(`<*BY>`))
			} else {
				w.out.Write([]byte(`<*BN>`))
			}
		} else {
			if pval {
				w.out.Write([]byte(`1`))
			} else {
				w.out.Write([]byte(`0`))
			}
		}
	case cfData:
		var hexencoded [9]byte
		var l int
		asc := 9
		hexencoded[8] = ' '

		w.out.Write([]byte(`<`))
		b := []byte(pval)
		for i := 0; i < len(b); i += 4 {
			l = i + 4
			if l >= len(b) {
				l = len(b)
				// We no longer need the space - or the rest of the buffer.
				// (we used >= above to get this part without another conditional :P)
				asc = (l - i) * 2
			}
			// Fill the buffer (only up to 8 characters, to preserve the space we implicitly include
			// at the end of every encode)
			hex.Encode(hexencoded[:8], b[i:l])
			w.out.Write(hexencoded[:asc])
		}
		w.out.Write([]byte(`>`))
	case cfDate:
		if w.format == GNUStepFormat {
			w.out.Write([]byte(`<*D`))
			io.WriteString(w.out, time.Time(pval).In(time.UTC).Format(textDateLayout))
			w.out.Write([]byte(`>`))
		} else {
			io.WriteString(w.out, w.quote(time.Time(pval).In(time.UTC).Format(textDateLayout)))
		}
	case cfUID:
		w.writeValue(pval.toDict())
	}
}

func (w *textWriter) Indent(i string) {
	w.indent = i
	if i == "" {
		w.keyValueSep = []byte(`=`)
	} else {
		// For pretty-printing
		w.keyValueSep = []byte(` = `)
	}
}

func newTextWriter(w io.Writer, format int) *textWriter {
	table := &openstepQuoted
	if format == GNUStepFormat {
		table = &gnustepQuoted
	}
	return &textWriter{
		out:         mustWriter{w},
		format:      format,
		quoted:      table,
		keyValueSep: []byte(`=`),
		elementSep:  []byte(`,`),
		entrySep:    []byte(`;`),
	}
}

// 7f instead of 3f in the top line: CFOldStylePlist.c says . is valid, but they quote it.
// ef instead of 6f in the top line: ' will be quoted
var openstepQuoted = byteSet{
	0xfc007fefffffffff,
	0xf8000001f8000001,
	0xffffffffffffffff,
	0xffffffffffffffff,
}

type mustWriter struct {
	io.Writer
}

func (w mustWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	if err != nil {
		panic(err)
	}
	return n, nil
}
