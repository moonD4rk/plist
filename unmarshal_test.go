package plist

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type CustomDate struct{}

func (cd *CustomDate) UnmarshalPlist(unmarshal func(any) error) error { return nil }

func TestCustomDateUnmarshal(t *testing.T) {
	input := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
    <date>2003-02-03T09:00:00Z</date>
</plist>`

	var custom CustomDate
	if err := Unmarshal([]byte(input), &custom); err != nil {
		t.Error(err)
	}
}

func TestInvalidMapKeyTypeUnmarshal(t *testing.T) {
	m := make(map[int]string)
	dict := &cfDict{
		keys: []string{"1", "2"},
		values: []cfValue{
			cfString("first"),
			cfString("second"),
		},
	}

	var caught bool
	{
		defer func() {
			if e := recover(); e != nil {
				t.Log("error:", e)
				caught = true
			}
		}()

		d := &Decoder{}
		d.unmarshalDict(dict, reflect.ValueOf(m))
	}

	if !caught {
		t.Fail()
	}
}

func TestValidButAliasedMapKeyTypeUnmarshal(t *testing.T) {
	type sortaString string
	m := make(map[sortaString]string)
	dict := &cfDict{
		keys: []string{"1", "2"},
		values: []cfValue{
			cfString("first"),
			cfString("second"),
		},
	}

	var caught bool
	{
		defer func() {
			if e := recover(); e != nil {
				t.Error("error:", e)
				caught = true
			}
		}()

		d := &Decoder{}
		d.unmarshalDict(dict, reflect.ValueOf(m))
	}

	if caught {
		t.Fail()
	}
}

type valueSink struct{ dst *string }

func (s valueSink) UnmarshalPlist(unmarshal func(any) error) error { return unmarshal(s.dst) }

type badCallback struct{ arg any }

type EmbeddedName struct{ Name string }

type embedsName struct{ *EmbeddedName }

func (b *badCallback) UnmarshalPlist(unmarshal func(any) error) error { return unmarshal(b.arg) }

func TestUnmarshalInvalidTarget(t *testing.T) {
	type record struct{ Name string }
	var nilMap map[string]string
	var nilPointer *record

	tests := []struct {
		document string
		target   any
		want     string
	}{
		{`{Name=n;}`, nil, "plist: cannot decode into nil"},
		{`{Name=n;}`, record{}, "plist: cannot decode into non-pointer plist.record"},
		{`{Name=n;}`, nilMap, "plist: cannot decode into non-pointer map[string]string"},
		{`{Name=n;}`, map[string]string{}, "plist: cannot decode into non-pointer map[string]string"},
		{`{Name=n;}`, struct{ Name *string }{new(string)}, "plist: cannot decode into non-pointer struct { Name *string }"},
		{`{Name=n;}`, struct{ Other string }{}, "plist: cannot decode into non-pointer struct { Other string }"},
		{`<string>s</string>`, valueSink{new(string)}, "plist: cannot decode into non-pointer plist.valueSink"},
		{`{Name=n;}`, nilPointer, "plist: cannot decode into nil *plist.record"},
		{`{Name=n;}`, struct{ Name *string }{}, "plist: cannot decode into non-pointer struct { Name *string }"},
		{`{Name=n;}`, embedsName{}, "plist: cannot decode into non-pointer plist.embedsName"},
		{`{Name=n;}`, &badCallback{}, "plist: cannot decode into nil"},
		{`{Name=n;}`, &badCallback{record{}}, "plist: cannot decode into non-pointer plist.record"},
		{`{Name=n;}`, &badCallback{nilPointer}, "plist: cannot decode into nil *plist.record"},
		{`<string>s</string>`, "", "plist: cannot decode into non-pointer string"},
		{`<integer>1</integer>`, 0, "plist: cannot decode into non-pointer int"},
		{`<real>1</real>`, 0.5, "plist: cannot decode into non-pointer float64"},
		{`<true/>`, false, "plist: cannot decode into non-pointer bool"},
		{`<array><string>s</string></array>`, []string{"a", "b"}, "plist: cannot decode into non-pointer []string"},
		{`<array><string>s</string></array>`, [2]string{}, "plist: cannot decode into non-pointer [2]string"},
		{`<data>AQI=</data>`, []byte{0, 0}, "plist: cannot decode into non-pointer []uint8"},
		{`<data>AQI=</data>`, [2]byte{}, "plist: cannot decode into non-pointer [2]uint8"},
		{`<date>2020-01-01T00:00:00Z</date>`, time.Time{}, "plist: cannot decode into non-pointer time.Time"},
		{`<dict><key>CF$UID</key><integer>1</integer></dict>`, UID(0), "plist: cannot decode into non-pointer plist.UID"},
	}
	for _, tc := range tests {
		for _, format := range allFormats {
			var value any
			if err := Unmarshal([]byte(tc.document), &value); err != nil {
				t.Fatal(err)
			}
			document, err := Marshal(value, format)
			if err != nil {
				t.Fatal(err)
			}
			if err := Unmarshal(document, tc.target); err == nil || err.Error() != tc.want {
				t.Errorf("%s into %#v: error = %v, want %s", document, tc.target, err, tc.want)
			}
		}
	}
}

func TestDecoderReportsFormatForNilTarget(t *testing.T) {
	format, err := unmarshalFormat([]byte(`<dict><key>Name</key><string>n</string></dict>`), nil)
	if format != FormatXML || err == nil {
		t.Errorf("nil target: format %s with error %v, want XML and an error", format.String(), err)
	}
}

func TestUnmarshalNamedByteElements(t *testing.T) {
	want := []namedByte{1, 2, 3}

	for _, format := range allFormats {
		t.Run(format.String(), func(t *testing.T) {
			var slice []namedByte
			marshalThenUnmarshal(t, want, format, &slice)
			if !reflect.DeepEqual(slice, want) {
				t.Errorf("slice decoded as %v, want %v", slice, want)
			}

			var array [4]namedByte
			marshalThenUnmarshal(t, want, format, &array)
			if array != [4]namedByte{1, 2, 3, 0} {
				t.Errorf("array decoded as %v, want [1 2 3 0]", array)
			}

			var field struct{ Colors [3]namedByte }
			marshalThenUnmarshal(t, map[string]any{"Colors": want}, format, &field)
			if field.Colors != [3]namedByte{1, 2, 3} {
				t.Errorf("field decoded as %v, want [1 2 3]", field.Colors)
			}
		})
	}
}

type concurrentCallback struct{ first, second string }

func (c *concurrentCallback) UnmarshalPlist(unmarshal func(any) error) error {
	targets := []*string{&c.first, &c.second}
	errs := make([]error, len(targets))

	var wg sync.WaitGroup
	for i, target := range targets {
		wg.Add(1)
		go func(i int, target *string) {
			defer wg.Done()
			errs[i] = unmarshal(target)
		}(i, target)
	}
	wg.Wait()

	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func TestUnmarshalCallbackFromGoroutines(t *testing.T) {
	var got concurrentCallback
	if err := Unmarshal([]byte(`<string>s</string>`), &got); err != nil {
		t.Fatal(err)
	}
	if got.first != "s" || got.second != "s" {
		t.Errorf("decoded %q and %q, want \"s\" twice", got.first, got.second)
	}
}

func TestUnmarshalNumbersIntoAny(t *testing.T) {
	document := xmlPreamble + `<plist version="1.0"><array><integer>1</integer><integer>-1</integer>` +
		`<integer>9223372036854775807</integer><integer>9223372036854775808</integer><real>1.5</real></array></plist>`
	var got any
	if err := Unmarshal([]byte(document), &got); err != nil {
		t.Fatal(err)
	}
	want := []any{int64(1), int64(-1), int64(math.MaxInt64), uint64(math.MaxInt64 + 1), 1.5}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("decoded %#v, want %#v", got, want)
	}
}

func TestUnmarshalNumberOutOfRange(t *testing.T) {
	tests := []struct {
		value  string
		target any
	}{
		{"<integer>128</integer>", new(int8)},
		{"<integer>-129</integer>", new(int8)},
		{"<integer>9223372036854775808</integer>", new(int64)},
		{"<integer>256</integer>", new(uint8)},
		{"<integer>-1</integer>", new(uint64)},
		{"<real>1e39</real>", new(float32)},
		{"<real>-1e39</real>", new(float32)},
		{"<real>3.4028235677973366e+38</real>", new(float32)},
		{"<dict><key>CF$UID</key><integer>300</integer></dict>", new(int8)},
	}
	for _, tc := range tests {
		document := xmlPreamble + `<plist version="1.0">` + tc.value + `</plist>`
		err := Unmarshal([]byte(document), tc.target)
		var typeErr *UnmarshalTypeError
		if !errors.As(err, &typeErr) || typeErr.Type != reflect.TypeOf(tc.target).Elem() {
			t.Errorf("%s into %T: error %v with value %v, want an UnmarshalTypeError", tc.value, tc.target, err, reflect.ValueOf(tc.target).Elem())
		}
	}

	var limits struct {
		I8  int8
		U8  uint8
		F32 float32
		Max float32
		Inf float32
	}
	document := xmlPreamble + `<plist version="1.0"><dict><key>I8</key><integer>-128</integer><key>U8</key><integer>255</integer>` +
		`<key>F32</key><real>3.4e38</real><key>Max</key><real>3.4028235e+38</real><key>Inf</key><real>-inf</real></dict></plist>`
	if err := Unmarshal([]byte(document), &limits); err != nil || limits.I8 != -128 || limits.U8 != 255 || limits.F32 != 3.4e38 ||
		limits.Max != math.MaxFloat32 || !math.IsInf(float64(limits.Inf), -1) {
		t.Errorf("values at the limits decoded as %+v with error %v", limits, err)
	}

	var coerced struct{ I8 int8 }
	if err := Unmarshal([]byte(`{I8 = 128;}`), &coerced); err == nil || coerced.I8 != 0 {
		t.Errorf("OpenStep 128 into int8: got %d with error %v, want an error", coerced.I8, err)
	}
}

func TestUnmarshalNonNegativeSignedIntoUnsigned(t *testing.T) {
	tests := []struct {
		document string
		want     uint64
	}{
		{xmlPreamble + `<plist version="1.0"><integer>-0</integer></plist>`, 0},
		{`<*I-0>`, 0},
	}
	for _, tc := range tests {
		var got uint64
		if err := Unmarshal([]byte(tc.document), &got); err != nil || got != tc.want {
			t.Errorf("%q: decoded %d with error %v, want %d", tc.document, got, err, tc.want)
		}
	}
}

func TestUnmarshalReplacesSlice(t *testing.T) {
	backing := []string{"old0", "old1", "old2", "old3"}
	got := backing[:1]
	document := xmlPreamble + `<plist version="1.0"><array><string>a</string><string>b</string></array></plist>`
	if err := Unmarshal([]byte(document), &got); err != nil || !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("decoded %q with error %v, want [a b]", got, err)
	}
	if !reflect.DeepEqual(backing, []string{"old0", "old1", "old2", "old3"}) {
		t.Errorf("the old backing array changed to %q", backing)
	}

	type pair struct{ A, B int }
	pairs := []pair{{1, 2}}
	document = xmlPreamble + `<plist version="1.0"><array><dict><key>A</key><integer>5</integer></dict></array></plist>`
	if err := Unmarshal([]byte(document), &pairs); err != nil || !reflect.DeepEqual(pairs, []pair{{5, 0}}) {
		t.Errorf("decoded %+v with error %v, want [{5 0}]", pairs, err)
	}

	var empty []int
	if err := Unmarshal([]byte(xmlPreamble+`<plist version="1.0"><array/></plist>`), &empty); err != nil || empty == nil || len(empty) != 0 {
		t.Errorf("empty array decoded as %#v with error %v, want an empty slice that is not nil", empty, err)
	}
}

func TestUnmarshalReplacesArray(t *testing.T) {
	numbers := [4]int{9, 9, 9, 9}
	document := xmlPreamble + `<plist version="1.0"><array><integer>1</integer></array></plist>`
	if err := Unmarshal([]byte(document), &numbers); err != nil || numbers != [4]int{1, 0, 0, 0} {
		t.Errorf("decoded %v with error %v, want [1 0 0 0]", numbers, err)
	}

	bytes := [4]byte{9, 9, 9, 9}
	document = xmlPreamble + `<plist version="1.0"><data>AQ==</data></plist>`
	if err := Unmarshal([]byte(document), &bytes); err != nil || bytes != [4]byte{1, 0, 0, 0} {
		t.Errorf("decoded %v with error %v, want [1 0 0 0]", bytes, err)
	}

	short := [1]int{9}
	document = xmlPreamble + `<plist version="1.0"><array><integer>1</integer><integer>2</integer></array></plist>`
	if err := Unmarshal([]byte(document), &short); err == nil || short != [1]int{9} {
		t.Errorf("two elements into [1]int: got %v with error %v, want an error and no change", short, err)
	}
}

func TestUnmarshalIntoPointerInInterface(t *testing.T) {
	type record struct {
		Name  string
		Count int
	}
	document := []byte(xmlPreamble + `<plist version="1.0"><dict><key>Name</key><string>n</string></dict></plist>`)
	decoded := map[string]any{"Name": "n"}

	existing := &record{Count: 7}
	var held any = existing
	if err := Unmarshal(document, &held); err != nil || held != any(existing) || *existing != (record{Name: "n", Count: 7}) {
		t.Errorf("interface holding a pointer: holds %#v with error %v, want the same pointer to {n 7}", held, err)
	}

	field := struct{ Value any }{Value: &record{Count: 7}}
	nested := []byte(xmlPreamble + `<plist version="1.0"><dict><key>Value</key><dict><key>Name</key><string>n</string></dict></dict></plist>`)
	err := Unmarshal(nested, &field)
	if got, ok := field.Value.(*record); err != nil || !ok || *got != (record{Name: "n", Count: 7}) {
		t.Errorf("field holding a pointer: holds %#v with error %v, want a pointer to {n 7}", field.Value, err)
	}

	var value any = record{Count: 7}
	if err := Unmarshal(document, &value); err != nil || !reflect.DeepEqual(value, decoded) {
		t.Errorf("interface holding a struct: holds %#v with error %v, want %v", value, err, decoded)
	}

	var self any
	self = &self
	if err := Unmarshal(document, &self); err != nil || !reflect.DeepEqual(self, decoded) {
		t.Errorf("interface holding a pointer to itself: holds %#v with error %v, want %v", self, err, decoded)
	}

	var a, b any
	a, b = &b, &a
	if err := Unmarshal(document, &a); err != nil || !reflect.DeepEqual(a, decoded) || b != any(&a) {
		t.Errorf("two interfaces holding pointers to each other: hold %#v and %#v with error %v", a, b, err)
	}
}

type keyName string

func TestUnmarshalMapKeyTypes(t *testing.T) {
	document := []byte(xmlPreamble + `<plist version="1.0"><dict><key>a</key><integer>1</integer></dict></plist>`)

	var named map[keyName]int
	if err := Unmarshal(document, &named); err != nil || !reflect.DeepEqual(named, map[keyName]int{"a": 1}) {
		t.Errorf("map with a named string key: decoded %v with error %v", named, err)
	}

	for _, target := range []any{new(map[any]int), new(map[int]int), new(map[fmt.Stringer]int), new(map[[1]byte]int)} {
		err := Unmarshal(document, target)
		var typeErr *UnmarshalTypeError
		if !errors.As(err, &typeErr) || typeErr.Value != "dictionary" || typeErr.Type != reflect.TypeOf(target).Elem() {
			t.Errorf("%T: error %v, want an UnmarshalTypeError for a dictionary", target, err)
		}
		if _, err := Marshal(reflect.MakeMap(reflect.TypeOf(target).Elem()).Interface(), FormatXML); err == nil {
			t.Errorf("%T: Marshal accepts a map that Unmarshal rejects", target)
		}
	}
}

type selfUnmarshaler struct{ calls int }

func (s *selfUnmarshaler) UnmarshalPlist(unmarshal func(any) error) error {
	s.calls++
	return unmarshal(s)
}

type aliasUnmarshaler struct{ Name string }

func (a *aliasUnmarshaler) UnmarshalPlist(unmarshal func(any) error) error {
	type plain aliasUnmarshaler
	return unmarshal((*plain)(a))
}

func TestUnmarshalPlistIntoItsOwnReceiver(t *testing.T) {
	for _, document := range []string{`{Name = n;}`, `<plist><dict><key>Name</key><string>n</string></dict></plist>`} {
		var self selfUnmarshaler
		if err := Unmarshal([]byte(document), &self); !errors.Is(err, errUnmarshalerCycle) {
			t.Errorf("%s: error %v after %d calls, want %v", document, err, self.calls, errUnmarshalerCycle)
		}

		var alias aliasUnmarshaler
		if err := Unmarshal([]byte(document), &alias); err != nil || alias.Name != "n" {
			t.Errorf("%s into a type that decodes into an alias of itself: %+v with error %v", document, alias, err)
		}
	}

	// The count is of calls that have not returned, not of calls made.
	list := `(` + strings.Repeat(`{Name = n;},`, 3*maxIndirections) + `)`
	var many []aliasUnmarshaler
	dec := NewDecoder(strings.NewReader(list))
	if err := dec.Decode(&many); err != nil || len(many) != 3*maxIndirections {
		t.Errorf("a list of %d values with UnmarshalPlist: decoded %d with error %v", 3*maxIndirections, len(many), err)
	}
}
