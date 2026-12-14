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
	xmlHeader     string = `<?xml version="1.0" encoding="UTF-8"?>` + "\n"
	xmlDoctype           = `<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n"
	xmlArrayTag          = "array"
	xmlDataTag           = "data"
	xmlDateTag           = "date"
	xmlDictTag           = "dict"
	xmlFalseTag          = "false"
	xmlIntegerTag        = "integer"
	xmlKeyTag            = "key"
	xmlPlistTag          = "plist"
	xmlRealTag           = "real"
	xmlStringTag         = "string"
	xmlTrueTag           = "true"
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
	*bufio.Writer

	indent      string
	depth       int
	needNewline bool
}

func (w *xmlWriter) writeDocument(root cfValue) {
	w.WriteString(xmlHeader)
	w.WriteString(xmlDoctype)

	w.openTag(`plist version="1.0"`)
	w.writeValue(root)
	w.closeTag(xmlPlistTag)
	if err := w.Flush(); err != nil {
		panic(err)
	}
}

func (w *xmlWriter) openTag(n string) {
	w.writeIndent(1)
	w.WriteByte('<')
	w.WriteString(n)
	w.WriteByte('>')
}

func (w *xmlWriter) closeTag(n string) {
	w.writeIndent(-1)
	w.WriteString("</")
	w.WriteString(n)
	w.WriteByte('>')
}

func (w *xmlWriter) writeElement(n, v string) {
	w.writeIndent(0)
	if len(v) == 0 {
		w.WriteByte('<')
		w.WriteString(n)
		w.WriteString("/>")
	} else {
		w.WriteByte('<')
		w.WriteString(n)
		w.WriteByte('>')

		err := xml.EscapeText(w.Writer, []byte(v))
		if err != nil {
			panic(err)
		}

		w.WriteString("</")
		w.WriteString(n)
		w.WriteByte('>')
	}
}

func (w *xmlWriter) writeDict(dict *cfDict) {
	dict.sort()
	w.openTag(xmlDictTag)
	for i, k := range dict.keys {
		w.writeElement(xmlKeyTag, k)
		w.writeValue(dict.values[i])
	}
	w.closeTag(xmlDictTag)
}

func (w *xmlWriter) writeArray(a *cfArray) {
	w.openTag(xmlArrayTag)
	for _, v := range a.values {
		w.writeValue(v)
	}
	w.closeTag(xmlArrayTag)
}

func (w *xmlWriter) writeValue(pval cfValue) {
	if pval == nil {
		return
	}

	switch pval := pval.(type) {
	case cfString:
		w.writeElement(xmlStringTag, string(pval))
	case *cfInteger:
		if pval.signed {
			w.writeElement(xmlIntegerTag, strconv.FormatInt(int64(pval.value), 10))
		} else {
			w.writeElement(xmlIntegerTag, strconv.FormatUint(pval.value, 10))
		}
	case *cfReal:
		w.writeElement(xmlRealTag, formatXMLFloat(pval.value))
	case cfBool:
		if bool(pval) {
			w.writeElement(xmlTrueTag, "")
		} else {
			w.writeElement(xmlFalseTag, "")
		}
	case cfData:
		if len(pval) == 0 {
			// CoreFoundation rejects a document that holds <data/>.
			w.writeIndent(0)
			w.WriteString("<data></data>")
			return
		}
		w.writeElement(xmlDataTag, base64.StdEncoding.EncodeToString([]byte(pval)))
	case cfDate:
		w.writeElement(xmlDateTag, time.Time(pval).In(time.UTC).Format(time.RFC3339))
	case *cfDict:
		w.writeDict(pval)
	case *cfArray:
		w.writeArray(pval)
	case cfUID:
		w.writeValue(pval.toDict())
	}
}

func (w *xmlWriter) writeIndent(delta int) {
	if len(w.indent) == 0 {
		return
	}

	if delta < 0 {
		w.depth--
	}

	if w.needNewline {
		// from encoding/xml/marshal.go; it seems to be intended
		// to suppress the first newline.
		w.WriteByte('\n')
	} else {
		w.needNewline = true
	}
	for i := 0; i < w.depth; i++ {
		w.WriteString(w.indent)
	}
	if delta > 0 {
		w.depth++
	}
}

func (w *xmlWriter) Indent(i string) {
	w.indent = i
}

func newXMLWriter(w io.Writer) *xmlWriter {
	return &xmlWriter{Writer: bufio.NewWriter(w)}
}
