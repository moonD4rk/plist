package plist

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	xmlArrayTag   = "array"
	xmlDataTag    = "data"
	xmlDateTag    = "date"
	xmlDictTag    = "dict"
	xmlFalseTag   = "false"
	xmlIntegerTag = "integer"
	xmlKeyTag     = "key"
	xmlPlistTag   = "plist"
	xmlRealTag    = "real"
	xmlStringTag  = "string"
	xmlTrueTag    = "true"
)

const xmlDateLayout = "2006-01-02T15:04:05Z"

var base64Whitespace = strings.NewReplacer("\t", "", "\n", "", " ", "", "\r", "")

type xmlParser struct {
	decoder *xml.Decoder
	started bool // the root element has been read
	depth   int  // containers being read, and plist elements inside the root
}

func (p *xmlParser) enter() {
	p.depth++
	if p.depth > maxParseDepth {
		// Not notXMLError: the text parser would walk the same depth again.
		panic(errMaxDepthExceeded)
	}
}

func (p *xmlParser) leave() {
	p.depth--
}

func newXMLParser(data []byte) *xmlParser {
	return &xmlParser{decoder: xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, utf8BOM)))}
}

func (p *xmlParser) parseDocument() (root cfValue, parseError error) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(runtime.Error); ok {
				panic(r)
			}
			err, ok := r.(error)
			if !ok {
				panic(r)
			}
			parseError = wrapSyntaxError(FormatXML, err)
		}
	}()

	sawMarkup := false
	for {
		token, err := p.decoder.RawToken()
		if err != nil {
			return nil, notXMLError{}
		}
		switch token := token.(type) {
		case xml.StartElement:
			return p.parseElement(token), nil
		case xml.EndElement:
			return nil, notXMLError{}
		case xml.CharData:
			if !sawMarkup && !isWhiteSpace(token) {
				return nil, notXMLError{}
			}
			requireWhiteSpace(token)
		default:
			sawMarkup = true
		}
	}
}

// nextToken reads raw tokens, which keep the prefix of a name apart from its local part, so the readers
// below match each end tag to its start tag themselves.
func (p *xmlParser) nextToken() xml.Token {
	token, err := p.decoder.RawToken()
	if errors.Is(err, io.EOF) {
		panic(io.ErrUnexpectedEOF)
	}
	if err != nil {
		panic(err)
	}
	return token
}

func qualifiedName(name xml.Name) string {
	if name.Space == "" {
		return name.Local
	}
	return name.Space + ":" + name.Local
}

func requireEndOf(element string, end xml.EndElement) {
	if end.Name.Space != "" || end.Name.Local != element {
		panic(fmt.Errorf("element <%s> closed by </%s>", element, qualifiedName(end.Name)))
	}
}

// nextTag returns the next start or end tag. Like CoreFoundation, it lets only white space, comments and
// processing instructions stand between tags.
func (p *xmlParser) nextTag() xml.Token {
	for {
		switch token := p.nextToken().(type) {
		case xml.StartElement, xml.EndElement:
			return token
		case xml.CharData:
			requireWhiteSpace(token)
		case xml.Directive:
			panic(errors.New("unexpected directive inside an element"))
		}
	}
}

func isWhiteSpace(text []byte) bool {
	return len(bytes.Trim(text, " \t\r\n")) == 0
}

func requireWhiteSpace(text []byte) {
	if !isWhiteSpace(text) {
		panic(errors.New("unexpected text between elements"))
	}
}

// text returns the content of the element that was just opened, up to its end tag. Like CoreFoundation,
// it takes text and CDATA sections only: a comment, a processing instruction or a child element is an error.
func (p *xmlParser) text(element string) string {
	var text strings.Builder
	for {
		switch token := p.nextToken().(type) {
		case xml.CharData:
			text.Write(token)
		case xml.EndElement:
			requireEndOf(element, token)
			return text.String()
		default:
			panic(fmt.Errorf("unexpected markup in <%s>", element))
		}
	}
}

func (p *xmlParser) parseElement(element xml.StartElement) cfValue {
	root := !p.started
	p.started = true

	name := element.Name.Local
	if element.Name.Space != "" {
		// CoreFoundation knows no namespaces: to it, x:dict is an element it has never heard of.
		name = ""
	}
	switch name {
	case xmlPlistTag:
		if !root {
			p.enter()
			defer p.leave()
		}
		return p.parsePlist()
	case xmlStringTag:
		return cfString(p.text(name))
	case xmlIntegerTag:
		return parseXMLInteger(p.text(name))
	case xmlRealTag:
		return parseXMLReal(p.text(name))
	case xmlTrueTag, xmlFalseTag:
		if p.text(name) != "" {
			panic(fmt.Errorf("non-empty <%s>", name))
		}
		return cfBool(name == xmlTrueTag)
	case xmlDateTag:
		return parseXMLDate(p.text(name))
	case xmlDataTag:
		return cfData(must(base64.StdEncoding.DecodeString(base64Whitespace.Replace(p.text(name)))))
	case xmlDictTag:
		p.enter()
		defer p.leave()
		return p.parseDict()
	case xmlArrayTag:
		p.enter()
		defer p.leave()
		return p.parseArray()
	}

	if root {
		// An OpenStep document can start with data that looks like an element, as in <abab>.
		panic(notXMLError{})
	}
	panic(fmt.Errorf("encountered unknown element %s", qualifiedName(element.Name)))
}

func (p *xmlParser) parsePlist() cfValue {
	for {
		switch token := p.nextTag().(type) {
		case xml.EndElement:
			requireEndOf(xmlPlistTag, token)
			panic(errors.New("invalid empty <plist/>"))
		case xml.StartElement:
			value := p.parseElement(token)
			p.parsePlistEnd()
			return value
		}
	}
}

func (p *xmlParser) parsePlistEnd() {
	for {
		switch token := p.nextTag().(type) {
		case xml.EndElement:
			requireEndOf(xmlPlistTag, token)
			return
		case xml.StartElement:
			panic(errors.New("more than one value in <plist>"))
		}
	}
}

func parseXMLInteger(text string) *cfInteger {
	if text == "" {
		panic(errors.New("invalid empty <integer/>"))
	}
	if text[0] == '-' {
		digits, base := hexOrDecimal(text[1:])
		n := must(strconv.ParseInt("-"+digits, base, 64))
		return &cfInteger{signed: true, value: uint64(n)}
	}
	digits, base := hexOrDecimal(text)
	return &cfInteger{value: must(strconv.ParseUint(digits, base, 64))}
}

// strconv.ParseFloat also reads hexadecimal mantissas and underscores between digits, which no property
// list has.
func parseXMLReal(text string) *cfReal {
	if strings.ContainsAny(text, "xXpP_") {
		panic(fmt.Errorf("invalid <real> %q", text))
	}
	return &cfReal{value: must(strconv.ParseFloat(text, 64))}
}

// A date is written as 2006-01-02T15:04:05Z and in no other way: time.Parse alone would also take a
// fraction of a second.
func parseXMLDate(text string) cfDate {
	if len(text) != len(xmlDateLayout) {
		panic(fmt.Errorf("invalid <date> %q", text))
	}
	return cfDate(must(time.Parse(xmlDateLayout, text)))
}

func hexOrDecimal(s string) (digits string, base int) {
	if len(s) > 1 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		return s[2:], 16
	}
	return s, 10
}

func (p *xmlParser) parseDict() cfValue {
	var key *string
	var keys []string
	var values []cfValue
	for {
		switch token := p.nextTag().(type) {
		case xml.EndElement:
			requireEndOf(xmlDictTag, token)
			if key != nil {
				panic(errors.New("missing value in dictionary"))
			}
			dict := &cfDict{keys: keys, values: values}
			return dict.maybeUID()
		case xml.StartElement:
			if token.Name.Space == "" && token.Name.Local == xmlKeyTag {
				if key != nil {
					panic(errors.New("missing value in dictionary"))
				}
				k := p.text(xmlKeyTag)
				key = &k
				continue
			}
			if key == nil {
				panic(errors.New("missing key in dictionary"))
			}
			keys = append(keys, *key)
			values = append(values, p.parseElement(token))
			key = nil
		}
	}
}

func (p *xmlParser) parseArray() *cfArray {
	var values []cfValue
	for {
		switch token := p.nextTag().(type) {
		case xml.EndElement:
			requireEndOf(xmlArrayTag, token)
			return &cfArray{values}
		case xml.StartElement:
			values = append(values, p.parseElement(token))
		}
	}
}
