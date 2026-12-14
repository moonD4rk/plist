package plist

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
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

var base64Whitespace = strings.NewReplacer("\t", "", "\n", "", " ", "", "\r", "")

type xmlParser struct {
	decoder *xml.Decoder
	depth   int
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
		token, err := p.decoder.Token()
		if err != nil {
			return nil, notXMLError{}
		}
		switch token := token.(type) {
		case xml.StartElement:
			return p.parseElement(token), nil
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

func (p *xmlParser) nextToken() xml.Token {
	token, err := p.decoder.Token()
	if err != nil {
		panic(err)
	}
	return token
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
	var text string
	for {
		switch token := p.nextToken().(type) {
		case xml.CharData:
			text += string(token)
		case xml.EndElement:
			return text
		default:
			panic(fmt.Errorf("unexpected markup in <%s>", element))
		}
	}
}

func (p *xmlParser) parseElement(element xml.StartElement) cfValue {
	p.depth++
	if p.depth > maxParseDepth {
		// Not notXMLError: the text parser would walk the same depth again.
		panic(errMaxDepthExceeded)
	}
	defer func() { p.depth-- }()

	switch element.Name.Local {
	case xmlPlistTag:
		return p.parsePlist()
	case xmlStringTag:
		return cfString(p.text(element.Name.Local))
	case xmlIntegerTag:
		return parseXMLInteger(p.text(element.Name.Local))
	case xmlRealTag:
		return &cfReal{value: must(strconv.ParseFloat(p.text(element.Name.Local), 64))}
	case xmlTrueTag, xmlFalseTag:
		if p.text(element.Name.Local) != "" {
			panic(fmt.Errorf("non-empty <%s>", element.Name.Local))
		}
		return cfBool(element.Name.Local == xmlTrueTag)
	case xmlDateTag:
		return cfDate(must(time.ParseInLocation(time.RFC3339, p.text(element.Name.Local), time.UTC)))
	case xmlDataTag:
		return cfData(must(base64.StdEncoding.DecodeString(base64Whitespace.Replace(p.text(element.Name.Local)))))
	case xmlDictTag:
		return p.parseDict()
	case xmlArrayTag:
		return p.parseArray()
	}

	if p.depth == 1 {
		// An OpenStep document can start with data that looks like an element, as in <abab>.
		panic(notXMLError{})
	}
	panic(fmt.Errorf("encountered unknown element %s", element.Name.Local))
}

func (p *xmlParser) parsePlist() cfValue {
	for {
		switch token := p.nextTag().(type) {
		case xml.EndElement:
			if token.Name.Local == xmlPlistTag {
				panic(errors.New("invalid empty <plist/>"))
			}
		case xml.StartElement:
			value := p.parseElement(token)
			p.parsePlistEnd()
			return value
		}
	}
}

func (p *xmlParser) parsePlistEnd() {
	for {
		switch p.nextTag().(type) {
		case xml.EndElement:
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
			if token.Name.Local == xmlDictTag {
				if key != nil {
					panic(errors.New("missing value in dictionary"))
				}
				dict := &cfDict{keys: keys, values: values}
				return dict.maybeUID(false)
			}
		case xml.StartElement:
			if token.Name.Local == xmlKeyTag {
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
			if token.Name.Local == xmlArrayTag {
				return &cfArray{values}
			}
		case xml.StartElement:
			values = append(values, p.parseElement(token))
		}
	}
}
