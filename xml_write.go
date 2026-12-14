package plist

import (
	"bufio"
	"encoding/base64"
	"encoding/xml"
	"io"
	"math"
	"strconv"
	"time"
)

const (
	xmlHeader  = `<?xml version="1.0" encoding="UTF-8"?>` + "\n"
	xmlDoctype = `<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n"
)

func formatXMLFloat(f float64) string {
	switch {
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	case math.IsNaN(f):
		return "nan"
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}

type xmlWriter struct {
	out *bufio.Writer

	indent      string
	depth       int
	needNewline bool
}

func newXMLWriter(w io.Writer, indent string) *xmlWriter {
	return &xmlWriter{out: bufio.NewWriter(w), indent: indent}
}

// The bufio.Writer keeps the first error it meets, and writeDocument returns it from Flush.
func (w *xmlWriter) writeString(s string) {
	_, _ = w.out.WriteString(s)
}

func (w *xmlWriter) writeByte(b byte) {
	_ = w.out.WriteByte(b)
}

func (w *xmlWriter) writeDocument(root cfValue) {
	w.writeString(xmlHeader)
	w.writeString(xmlDoctype)

	w.openTag(`plist version="1.0"`)
	w.writeValue(root)
	w.closeTag(xmlPlistTag)
	if err := w.out.Flush(); err != nil {
		panic(plistError{err})
	}
}

func (w *xmlWriter) openTag(tag string) {
	w.writeIndent(1)
	w.writeByte('<')
	w.writeString(tag)
	w.writeByte('>')
}

func (w *xmlWriter) closeTag(tag string) {
	w.writeIndent(-1)
	w.writeString("</")
	w.writeString(tag)
	w.writeByte('>')
}

func (w *xmlWriter) writeElement(tag, text string) {
	w.writeIndent(0)
	if text == "" {
		w.writeByte('<')
		w.writeString(tag)
		w.writeString("/>")
		return
	}

	w.writeByte('<')
	w.writeString(tag)
	w.writeByte('>')
	if err := xml.EscapeText(w.out, []byte(text)); err != nil {
		panic(plistError{err})
	}
	w.writeString("</")
	w.writeString(tag)
	w.writeByte('>')
}

func (w *xmlWriter) writeValue(value cfValue) {
	switch value := value.(type) {
	case cfString:
		w.writeElement(xmlStringTag, string(value))
	case *cfInteger:
		if value.signed {
			w.writeElement(xmlIntegerTag, strconv.FormatInt(int64(value.value), 10))
		} else {
			w.writeElement(xmlIntegerTag, strconv.FormatUint(value.value, 10))
		}
	case *cfReal:
		w.writeElement(xmlRealTag, formatXMLFloat(value.value))
	case cfBool:
		if value {
			w.writeElement(xmlTrueTag, "")
		} else {
			w.writeElement(xmlFalseTag, "")
		}
	case cfData:
		if len(value) == 0 {
			// CoreFoundation rejects a document that holds <data/>.
			w.writeIndent(0)
			w.writeString("<data></data>")
			return
		}
		w.writeElement(xmlDataTag, base64.StdEncoding.EncodeToString(value))
	case cfDate:
		w.writeElement(xmlDateTag, time.Time(value).In(time.UTC).Format(xmlDateLayout))
	case *cfDict:
		w.writeDict(value)
	case *cfArray:
		w.writeArray(value.values)
	case cfUID:
		w.writeValue(value.toDict())
	}
}

func (w *xmlWriter) writeDict(dict *cfDict) {
	dict.sort()
	w.openTag(xmlDictTag)
	for i, key := range dict.keys {
		w.writeElement(xmlKeyTag, key)
		w.writeValue(dict.values[i])
	}
	w.closeTag(xmlDictTag)
}

func (w *xmlWriter) writeArray(values []cfValue) {
	w.openTag(xmlArrayTag)
	for _, value := range values {
		w.writeValue(value)
	}
	w.closeTag(xmlArrayTag)
}

func (w *xmlWriter) writeIndent(delta int) {
	if w.indent == "" {
		return
	}

	if delta < 0 {
		w.depth--
	}

	// The doctype has already ended the line before <plist>.
	if w.needNewline {
		w.writeByte('\n')
	} else {
		w.needNewline = true
	}
	for i := 0; i < w.depth; i++ {
		w.writeString(w.indent)
	}

	if delta > 0 {
		w.depth++
	}
}
