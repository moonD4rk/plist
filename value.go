package plist

import (
	"errors"
	"math"
	"sort"
	"strconv"
	"time"
)

// magic value used in the non-binary encoding of UIDs
// (stored as a dictionary mapping CF$UID->integer)
const cfUIDMagic = "CF$UID"

// CoreFoundation keeps a UID in 32 bits.
var errUIDRange = errors.New("UID does not fit in 32 bits")

type cfValue interface {
	typeName() string
}

type cfDict struct {
	keys   sort.StringSlice
	values []cfValue
}

func (*cfDict) typeName() string {
	return "dictionary"
}

func (d *cfDict) Len() int {
	return len(d.keys)
}

func (d *cfDict) Less(i, j int) bool {
	return d.keys.Less(i, j)
}

func (d *cfDict) Swap(i, j int) {
	d.keys.Swap(i, j)
	d.values[i], d.values[j] = d.values[j], d.values[i]
}

func (d *cfDict) sort() {
	sort.Sort(d)
}

// keepFirstValues drops every entry whose key an earlier entry has. CoreFoundation keeps the first value of
// a repeated key in a binary dictionary and the last one in an XML or a text dictionary.
func (d *cfDict) keepFirstValues() {
	seen := make(map[string]struct{}, len(d.keys))
	kept := 0
	for i, key := range d.keys {
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		d.keys[kept], d.values[kept] = key, d.values[i]
		kept++
	}
	d.keys, d.values = d.keys[:kept], d.values[:kept]
}

func hasRepeatedKey(keys []string) bool {
	const linearSearchLimit = 8
	if len(keys) <= linearSearchLimit {
		for i, key := range keys {
			for _, earlier := range keys[:i] {
				if key == earlier {
					return true
				}
			}
		}
		return false
	}
	seen := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		if _, ok := seen[key]; ok {
			return true
		}
		seen[key] = struct{}{}
	}
	return false
}

// maybeUID returns the UID that d stands for, or d itself.
func (d *cfDict) maybeUID() cfValue {
	if len(d.keys) == 1 && d.keys[0] == cfUIDMagic {
		if integer, ok := d.values[0].(*cfInteger); ok {
			if integer.signed && int64(integer.value) < 0 || integer.value > math.MaxUint32 {
				panic(errUIDRange)
			}
			return cfUID(integer.value)
		}
	}
	return d
}

// stringUID returns the UID that d stands for in an OpenStep document, where the number is a string.
func (d *cfDict) stringUID() (cfUID, bool) {
	if len(d.keys) == 1 && d.keys[0] == cfUIDMagic {
		if text, ok := d.values[0].(cfString); ok {
			n, err := strconv.ParseUint(string(text), 10, 32)
			return cfUID(n), err == nil
		}
	}
	return 0, false
}

type cfArray struct {
	values []cfValue
}

func (*cfArray) typeName() string {
	return "array"
}

type cfString string

func (cfString) typeName() string {
	return "string"
}

// A cfSharedString is a string of a binary property list, which any number of containers can refer to.
type cfSharedString struct {
	value string
	text  []byte // what UnmarshalText is given, copied once for all the references
}

func (*cfSharedString) typeName() string {
	return "string"
}

func (s *cfSharedString) bytes() []byte {
	if s.text == nil {
		s.text = []byte(s.value)
	}
	return s.text
}

type cfInteger struct {
	signed bool
	value  uint64
}

func (*cfInteger) typeName() string {
	return "integer"
}

type cfReal struct {
	is32  bool
	value float64
}

func (cfReal) typeName() string {
	return "real"
}

type cfBool bool

func (cfBool) typeName() string {
	return "boolean"
}

type cfUID UID

func (cfUID) typeName() string {
	return "UID"
}

func (u cfUID) toDict() *cfDict {
	return &cfDict{
		keys: []string{cfUIDMagic},
		values: []cfValue{&cfInteger{
			signed: false,
			value:  uint64(u),
		}},
	}
}

type cfData []byte

func (cfData) typeName() string {
	return "data"
}

type cfDate time.Time

func (cfDate) typeName() string {
	return "date"
}
