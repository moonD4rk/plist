package plist

import (
	"encoding"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestInvalidMarshal(t *testing.T) {
	tests := []struct {
		Name  string
		Thing any
	}{
		{"Function", func() {}},
		{"Nil", nil},
		{"Map with integer keys", map[int]string{1: "hi"}},
		{"Channel", make(chan int)},
		{"Value in an interface with methods", struct{ S fmt.Stringer }{S: FormatXML}},
	}

	for _, v := range tests {
		t.Run(v.Name, func(t *testing.T) {
			data, err := Marshal(v.Thing, FormatOpenStep)
			if err == nil {
				t.Fatalf("expected error; got plist data: %x", data)
			} else {
				t.Log(err)
			}
		})
	}
}

type Cat struct{}

func (c *Cat) MarshalPlist() (any, error) {
	return "cat", nil
}

func TestInterfaceMarshal(t *testing.T) {
	var c Cat
	b, err := Marshal(&c, FormatXML)
	if err != nil {
		t.Log(err)
	} else if len(b) == 0 {
		t.Log("expect non-zero data")
	}
}

func TestInterfaceFieldMarshal(t *testing.T) {
	type X struct {
		C any // C's type does not implement Marshaler
	}
	x := &X{
		C: &Cat{}, // C's value implements Marshaler
	}

	b, err := Marshal(x, FormatXML)
	if err != nil {
		t.Log(err)
	} else if len(b) == 0 {
		t.Log("expect non-zero data")
	}
}

func TestMarshalInterfaceFieldPtrTime(t *testing.T) {
	type X struct {
		C any // C's type is unknown
	}

	sentinelTime := time.Date(2013, 11, 27, 0, 34, 0, 0, time.UTC)
	x := &X{
		C: &sentinelTime,
	}

	e := &Encoder{}
	rval := reflect.ValueOf(x)
	cf := e.marshal(rval)

	if dict, ok := cf.(*cfDict); ok {
		if _, ok := dict.values[0].(cfDate); !ok {
			t.Error("inner value is not a cfDate")
		}
	} else {
		t.Error("failed to marshal toplevel dictionary (?)")
	}
}

type Dog struct {
	Name string
}

type Animal any

func TestInterfaceSliceMarshal(t *testing.T) {
	x := make([]Animal, 0)
	x = append(x, &Dog{Name: "dog"})

	b, err := Marshal(x, FormatXML)
	if err != nil {
		t.Error(err)
	} else if len(b) == 0 {
		t.Error("expect non-zero data")
	}
}

func TestInterfaceGeneralSliceMarshal(t *testing.T) {
	x := make([]any, 0) // accept any type
	x = append(x, &Dog{Name: "dog"}, "a string", 1, true)

	b, err := Marshal(x, FormatXML)
	if err != nil {
		t.Error(err)
	} else if len(b) == 0 {
		t.Error("expect non-zero data")
	}
}

type valueMarshaler struct{ S string }

func (v valueMarshaler) MarshalPlist() (any, error) { return v.S, nil }

type valueTextMarshaler struct{ S string }

func (v valueTextMarshaler) MarshalText() ([]byte, error) { return []byte(v.S), nil }

type nilMarshaler struct{}

func (nilMarshaler) MarshalPlist() (any, error) { return nil, nil }

func marshalThenUnmarshal(t *testing.T, value any, format Format, out any) {
	t.Helper()
	data, err := Marshal(value, format)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if err := Unmarshal(data, out); err != nil {
		t.Fatalf("Unmarshal(%q): %v", data, err)
	}
}

func TestMarshalNilArrayElement(t *testing.T) {
	values := map[string]any{
		"nil interface":   []any{"a", nil, "b"},
		"nil pointer":     []*string{new(string), nil},
		"nil marshaler":   []any{"a", nilMarshaler{}},
		"only nil":        []any{nil},
		"nil in a field":  struct{ List []any }{[]any{nil, "a"}},
		"nil in an array": [3]*int{new(int), nil, new(int)},
		"typed nil":       []any{(*Cat)(nil)},
	}
	for name, value := range values {
		for _, format := range allFormats {
			t.Run(name+"/"+format.String(), func(t *testing.T) {
				data, err := Marshal(value, format)
				if !errors.Is(err, errNilArrayElement) {
					t.Errorf("encoded %q with error %v, want %v", data, err, errNilArrayElement)
				}
			})
		}
	}

	empty := map[string]any{"nil slice": [][]string{nil}, "nil map": []map[string]string{nil}}
	for name, value := range empty {
		for _, format := range allFormats {
			if _, err := Marshal(value, format); err != nil {
				t.Errorf("%s in %s: %v, want an empty container", name, format, err)
			}
		}
	}
}

func TestMarshalNilMapValue(t *testing.T) {
	values := map[string]any{
		"nil interface":  map[string]any{"a": 1, "b": nil},
		"nil pointer":    map[string]*string{"b": nil},
		"nil marshaler":  map[string]any{"b": nilMarshaler{}},
		"typed nil":      map[string]any{"b": (*Cat)(nil)},
		"nil in a field": struct{ M map[string]any }{map[string]any{"b": nil}},
	}
	for name, value := range values {
		for _, format := range allFormats {
			t.Run(name+"/"+format.String(), func(t *testing.T) {
				data, err := Marshal(value, format)
				if !errors.Is(err, errNilMapValue) || !strings.Contains(err.Error(), `key "b"`) {
					t.Errorf("encoded %q with error %v, want %v for key b", data, err, errNilMapValue)
				}
			})
		}
	}

	for _, format := range allFormats {
		if _, err := Marshal(map[string][]string{"a": nil}, format); err != nil {
			t.Errorf("nil slice in %s: %v, want an empty array", format, err)
		}
	}
}

func TestMarshalNilStructField(t *testing.T) {
	type record struct {
		Name      string
		Pointer   *int
		Interface any
		Time      *time.Time
		Plist     *valueMarshaler
		Text      *valueTextMarshaler
		Nothing   nilMarshaler
		PlistNil  Marshaler
		TextNil   encoding.TextMarshaler
	}
	value := record{Name: "n", PlistNil: (*valueMarshaler)(nil), TextNil: (*valueTextMarshaler)(nil)}
	want := map[string]string{"Name": "n"}

	for _, format := range allFormats {
		t.Run(format.String(), func(t *testing.T) {
			var got map[string]string
			marshalThenUnmarshal(t, value, format, &got)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("decoded %#v, want %#v", got, want)
			}
		})
	}
}

func TestMarshalNilPointerToValueReceiver(t *testing.T) {
	values := map[string]any{
		"time": struct {
			T *time.Time
		}{},
		"Marshaler": struct {
			M *valueMarshaler
		}{},
		"TextMarshaler": struct {
			T *valueTextMarshaler
		}{},
		"pointer in any": struct {
			A any
		}{(*valueMarshaler)(nil)},
		"Marshaler field": struct {
			M Marshaler
		}{(*valueMarshaler)(nil)},
		"text field": struct {
			T encoding.TextMarshaler
		}{(*valueTextMarshaler)(nil)},
	}
	for name, value := range values {
		for _, format := range allFormats {
			t.Run(name+"/"+format.String(), func(t *testing.T) {
				if _, err := Marshal(value, format); err != nil {
					t.Fatal(err)
				}
			})
		}
	}

	lists := map[string]any{
		"time list":      []*time.Time{nil},
		"Marshaler list": []Marshaler{(*valueMarshaler)(nil)},
		"text list":      []encoding.TextMarshaler{(*valueTextMarshaler)(nil)},
	}
	for name, value := range lists {
		for _, format := range allFormats {
			if _, err := Marshal(value, format); !errors.Is(err, errNilArrayElement) {
				t.Errorf("%s in %s: error %v, want %v", name, format, err, errNilArrayElement)
			}
		}
	}

	maps := map[string]any{
		"time map":      map[string]*time.Time{"a": nil},
		"Marshaler map": map[string]*valueMarshaler{"a": nil},
		"text map":      map[string]*valueTextMarshaler{"a": nil},
	}
	for name, value := range maps {
		for _, format := range allFormats {
			if _, err := Marshal(value, format); !errors.Is(err, errNilMapValue) {
				t.Errorf("%s in %s: error %v, want %v", name, format, err, errNilMapValue)
			}
		}
	}

	for _, format := range allFormats {
		if _, err := Marshal((*valueMarshaler)(nil), format); err == nil {
			t.Errorf("%s: Marshal of a nil root pointer succeeded, want an error", format.String())
		}
	}
}

type pointerText struct{}

func (*pointerText) MarshalText() ([]byte, error) { return []byte("text"), nil }

func TestMarshalNilPointerReceiverIsNotCalled(t *testing.T) {
	value := struct {
		C *Cat
		T *pointerText
		M Marshaler
		N string
	}{M: (*Cat)(nil), N: "n"}
	for _, format := range allFormats {
		var got map[string]string
		marshalThenUnmarshal(t, value, format, &got)
		if want := map[string]string{"N": "n"}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: decoded %#v, want %#v", format, got, want)
		}
	}
}

func TestMarshalNilPointerInInterfaceWithMethods(t *testing.T) {
	value := struct {
		S fmt.Stringer
		E error
		N string
	}{S: (*Format)(nil), E: (*SyntaxError)(nil), N: "n"}
	for _, format := range allFormats {
		var got map[string]string
		marshalThenUnmarshal(t, value, format, &got)
		if want := map[string]string{"N": "n"}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: decoded %#v, want %#v", format, got, want)
		}
	}
}

type SelfEmbedded struct {
	*SelfEmbedded
	Name string
}

type MutualA struct {
	*MutualB
	A string
}

type MutualB struct {
	*MutualA
	B string
}

func TestMarshalSelfEmbeddedStruct(t *testing.T) {
	for _, format := range allFormats {
		t.Run(format.String(), func(t *testing.T) {
			value := SelfEmbedded{SelfEmbedded: &SelfEmbedded{Name: "inner"}, Name: "outer"}
			var got map[string]string
			marshalThenUnmarshal(t, value, format, &got)
			if want := map[string]string{"Name": "outer"}; !reflect.DeepEqual(got, want) {
				t.Errorf("decoded %#v, want %#v", got, want)
			}

			var back SelfEmbedded
			marshalThenUnmarshal(t, value, format, &back)
			if back.Name != "outer" || back.SelfEmbedded != nil {
				t.Errorf("decoded %#v, want only Name set", back)
			}
		})
	}
}

func TestMarshalMutuallyEmbeddedStructs(t *testing.T) {
	want := map[string]string{"A": "a", "B": "b"}

	var fromA, fromB map[string]string
	marshalThenUnmarshal(t, MutualA{MutualB: &MutualB{B: "b"}, A: "a"}, FormatXML, &fromA)
	marshalThenUnmarshal(t, MutualB{MutualA: &MutualA{A: "a"}, B: "b"}, FormatXML, &fromB)
	if !reflect.DeepEqual(fromA, want) || !reflect.DeepEqual(fromB, want) {
		t.Errorf("decoded %#v and %#v, want %#v from both", fromA, fromB, want)
	}

	var back MutualB
	if err := Unmarshal([]byte(`{A=a;B=b;}`), &back); err != nil {
		t.Fatal(err)
	}
	if back.B != "b" || back.MutualA == nil || back.A != "a" {
		t.Errorf("decoded %#v, want A and B set", back)
	}
}

func TestMarshalNilEmbeddedPointer(t *testing.T) {
	type Inner struct{ I string }
	type outer struct {
		*Inner
		O string
	}
	want := map[string]string{"O": "o"}

	for _, format := range allFormats {
		t.Run(format.String(), func(t *testing.T) {
			var got map[string]string
			marshalThenUnmarshal(t, outer{O: "o"}, format, &got)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("decoded %#v, want %#v", got, want)
			}
		})
	}
}

type promoted struct {
	Name   string
	hidden string
}

func TestUnexportedEmbeddedStruct(t *testing.T) {
	type byValue struct {
		promoted
		Other string
	}
	type byPointer struct {
		*promoted
		Other string
	}
	want := map[string]string{"Name": "n", "Other": "o"}

	for _, format := range allFormats {
		t.Run(format.String(), func(t *testing.T) {
			var fromValue, fromPointer map[string]string
			marshalThenUnmarshal(t, byValue{promoted{Name: "n", hidden: "h"}, "o"}, format, &fromValue)
			marshalThenUnmarshal(t, byPointer{&promoted{Name: "n", hidden: "h"}, "o"}, format, &fromPointer)
			if !reflect.DeepEqual(fromValue, want) || !reflect.DeepEqual(fromPointer, want) {
				t.Errorf("encoded as %v and %v, want %v from both", fromValue, fromPointer, want)
			}

			var back byValue
			marshalThenUnmarshal(t, want, format, &back)
			intoPointer := byPointer{promoted: &promoted{}}
			marshalThenUnmarshal(t, want, format, &intoPointer)
			if back != (byValue{promoted{Name: "n"}, "o"}) || *intoPointer.promoted != (promoted{Name: "n"}) || intoPointer.Other != "o" {
				t.Errorf("decoded %+v and %+v, want Name and Other set in both", back, intoPointer)
			}
		})
	}

	var withoutName map[string]string
	marshalThenUnmarshal(t, byPointer{Other: "o"}, FormatXML, &withoutName)
	if !reflect.DeepEqual(withoutName, map[string]string{"Other": "o"}) {
		t.Errorf("nil embedded pointer encoded as %v, want only Other", withoutName)
	}

	var nilPointer byPointer
	err := Unmarshal([]byte(`{Name = n; Other = o;}`), &nilPointer)
	if want := "plist: cannot set embedded pointer to unexported struct type plist.promoted"; err == nil || err.Error() != want {
		t.Errorf("decoding Name through a nil embedded pointer: error %v, want %s", err, want)
	}
	if err := Unmarshal([]byte(`{Other = o;}`), &nilPointer); err != nil || nilPointer.Other != "o" {
		t.Errorf("decoding only Other: got %+v with error %v", nilPointer, err)
	}
}

type conflictLeft struct{ Name, Left string }

type conflictRight struct{ Name, Right string }

type conflictTagged struct {
	Label string `plist:"Name"`
}

type conflictDeep struct{ conflictTagged }

func TestEmbeddedFieldConflicts(t *testing.T) {
	type untagged struct {
		conflictLeft
		conflictRight
	}
	type taggedLast struct {
		conflictLeft
		conflictTagged
	}
	type taggedFirst struct {
		conflictTagged
		conflictLeft
	}
	type shallower struct {
		conflictLeft
		conflictRight
		Name string
	}
	type deeper struct {
		conflictLeft
		conflictRight
		conflictDeep
	}
	left, right, tagged := conflictLeft{"l", "l"}, conflictRight{"r", "r"}, conflictTagged{"t"}
	tests := []struct {
		value   any
		encoded map[string]string
		decoded any
	}{
		{untagged{left, right}, map[string]string{"Left": "l", "Right": "r"}, untagged{conflictLeft{Left: "x"}, conflictRight{Right: "x"}}},
		{taggedLast{left, tagged}, map[string]string{"Name": "t", "Left": "l"}, taggedLast{conflictLeft{Left: "x"}, conflictTagged{"x"}}},
		{taggedFirst{tagged, left}, map[string]string{"Name": "t", "Left": "l"}, taggedFirst{conflictTagged{"x"}, conflictLeft{Left: "x"}}},
		{shallower{left, right, "s"}, map[string]string{"Name": "s", "Left": "l", "Right": "r"}, shallower{conflictLeft{Left: "x"}, conflictRight{Right: "x"}, "x"}},
		{deeper{left, right, conflictDeep{tagged}}, map[string]string{"Left": "l", "Right": "r"}, deeper{conflictLeft{Left: "x"}, conflictRight{Right: "x"}, conflictDeep{}}},
	}
	for _, tc := range tests {
		var encoded map[string]string
		marshalThenUnmarshal(t, tc.value, FormatXML, &encoded)
		if !reflect.DeepEqual(encoded, tc.encoded) {
			t.Errorf("%T encoded as %v, want %v", tc.value, encoded, tc.encoded)
		}

		decoded := reflect.New(reflect.TypeOf(tc.value))
		if err := Unmarshal([]byte(`{Name = x; Left = x; Right = x;}`), decoded.Interface()); err != nil {
			t.Fatal(err)
		}
		if got := decoded.Elem().Interface(); got != tc.decoded {
			t.Errorf("%T decoded as %+v, want %+v", tc.value, got, tc.decoded)
		}
	}
}

type namedByte uint8

func TestMarshalNamedByteElements(t *testing.T) {
	want := []byte{1, 2, 3}
	values := map[string]any{
		"slice":              []namedByte{1, 2, 3},
		"array":              [3]namedByte{1, 2, 3},
		"pointer to slice":   &[]namedByte{1, 2, 3},
		"pointer to array":   &[3]namedByte{1, 2, 3},
		"unnamed byte array": [3]byte{1, 2, 3},
	}
	for name, value := range values {
		for _, format := range allFormats {
			t.Run(name+"/"+format.String(), func(t *testing.T) {
				var got []byte
				marshalThenUnmarshal(t, value, format, &got)
				if !reflect.DeepEqual(got, want) {
					t.Errorf("decoded %v, want %v", got, want)
				}
			})
		}
	}
}

type pointerMarshaler struct{ name string }

func (p *pointerMarshaler) MarshalPlist() (any, error) { return "plist " + p.name, nil }

type structWithText struct{ Name string }

func (s structWithText) MarshalText() ([]byte, error) { return []byte("text " + s.Name), nil }

type chainedMarshaler int

func (c chainedMarshaler) MarshalPlist() (any, error) {
	if c == 0 {
		return "end", nil
	}
	return c - 1, nil
}

func TestMarshalMethodsBehindPointersAndInterfaces(t *testing.T) {
	marshaler := &pointerMarshaler{name: "p"}
	marshalerPtr := &marshaler
	text := structWithText{Name: "s"}
	textPtr := &text
	var inAny any = &text
	when := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	whenPtr := &when

	values := map[string]struct {
		value any
		want  any
	}{
		"**T with MarshalPlist":     {marshalerPtr, "plist p"},
		"***T with MarshalPlist":    {&marshalerPtr, "plist p"},
		"*any with MarshalPlist":    {func() *any { var a any = marshaler; return &a }(), "plist p"},
		"**T with MarshalText":      {&textPtr, "text s"},
		"*any with MarshalText":     {&inAny, "text s"},
		"**time.Time":               {&whenPtr, when},
		"*any with a time":          {func() *any { var a any = when; return &a }(), when},
		"**UID":                     {func() **UID { u := UID(7); p := &u; return &p }(), UID(7)},
		"MarshalPlist of a result":  {chainedMarshaler(5), "end"},
		"MarshalPlist in a pointer": {func() *chainedMarshaler { c := chainedMarshaler(2); return &c }(), "end"},
	}
	for name, tc := range values {
		for _, format := range []Format{FormatXML, FormatBinary, FormatGNUstep} {
			var got any
			marshalThenUnmarshal(t, struct{ V any }{tc.value}, format, &got)
			if value := got.(map[string]any)["V"]; !reflect.DeepEqual(value, tc.want) {
				t.Errorf("%s in %s: decoded %#v, want %#v", name, format, value, tc.want)
			}
		}
	}

	var nilInner *pointerMarshaler
	var got map[string]string
	marshalThenUnmarshal(t, struct {
		P **pointerMarshaler
		N string
	}{&nilInner, "n"}, FormatXML, &got)
	if want := map[string]string{"N": "n"}; !reflect.DeepEqual(got, want) {
		t.Errorf("a pointer to a nil pointer: decoded %#v, want %#v", got, want)
	}
}

type namedStringer struct{ Name string }

func (namedStringer) String() string { return "stringer" }

type stringerWithText struct{ namedStringer }

func (stringerWithText) MarshalText() ([]byte, error) { return []byte("text"), nil }

type stringerWithPlist struct{ namedStringer }

func (stringerWithPlist) MarshalPlist() (any, error) { return []int{1}, nil }

func TestMarshalValueInInterfaceWithMethods(t *testing.T) {
	when := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	values := map[string]struct {
		value fmt.Stringer
		want  any
	}{
		"time.Time":        {when, when},
		"*time.Time":       {&when, when},
		"MarshalText":      {stringerWithText{}, "text"},
		"*T, MarshalText":  {&stringerWithText{}, "text"},
		"MarshalPlist":     {stringerWithPlist{}, []any{int64(1)}},
		"*T, MarshalPlist": {&stringerWithPlist{}, []any{int64(1)}},
	}
	for name, tc := range values {
		for _, format := range []Format{FormatXML, FormatBinary, FormatGNUstep} {
			var got map[string]any
			marshalThenUnmarshal(t, struct{ S fmt.Stringer }{tc.value}, format, &got)
			if !reflect.DeepEqual(got["S"], tc.want) {
				t.Errorf("%s in %s: decoded %#v, want %#v", name, format, got["S"], tc.want)
			}
		}
	}

	for name, value := range map[string]fmt.Stringer{"struct": namedStringer{}, "pointer": &namedStringer{}, "number": FormatXML} {
		_, err := Marshal(struct{ S fmt.Stringer }{value}, FormatXML)
		var typeErr *unsupportedTypeError
		if !errors.As(err, &typeErr) || typeErr.typ.String() != "fmt.Stringer" {
			t.Errorf("%s: error %v, want an unsupported type error for fmt.Stringer", name, err)
		}
	}
}

type selfMarshaler struct{}

func (s selfMarshaler) MarshalPlist() (any, error) { return s, nil }

func TestMarshalIndirectionCycles(t *testing.T) {
	var self any
	self = &self
	type loop *loop
	var pointer loop
	pointer = &pointer

	for name, value := range map[string]any{"*any that holds itself": self, "pointer to itself": pointer, "MarshalPlist returning its receiver": selfMarshaler{}} {
		for _, format := range allFormats {
			if data, err := Marshal(value, format); !errors.Is(err, errValueCycle) {
				t.Errorf("%s in %s: Marshal = %q with error %v, want %v", name, format, data, err, errValueCycle)
			}
		}
	}
}

type flagByte uint8

func (f flagByte) MarshalText() ([]byte, error) { return []byte(fmt.Sprintf("flag-%d", uint8(f))), nil }

func (f *flagByte) UnmarshalText(text []byte) error {
	_, err := fmt.Sscanf(string(text), "flag-%d", (*uint8)(f))
	return err
}

type pointerFlagByte uint8

func (f *pointerFlagByte) MarshalPlist() (any, error) { return int(*f) + 100, nil }

func TestMarshalByteElementsWithMethods(t *testing.T) {
	for _, format := range allFormats {
		var texts []string
		marshalThenUnmarshal(t, []flagByte{1, 2}, format, &texts)
		if want := []string{"flag-1", "flag-2"}; !reflect.DeepEqual(texts, want) {
			t.Errorf("%s: a slice of bytes with MarshalText decoded as %q, want %q", format, texts, want)
		}

		var flags []flagByte
		marshalThenUnmarshal(t, [2]flagByte{3, 4}, format, &flags)
		if want := []flagByte{3, 4}; !reflect.DeepEqual(flags, want) {
			t.Errorf("%s: an array of bytes with MarshalText came back as %v, want %v", format, flags, want)
		}

		var numbers []int
		marshalThenUnmarshal(t, []pointerFlagByte{1, 2}, format, &numbers)
		if want := []int{101, 102}; !reflect.DeepEqual(numbers, want) {
			t.Errorf("%s: a slice of bytes with a pointer MarshalPlist decoded as %v, want %v", format, numbers, want)
		}

		// The elements of an array that cannot be addressed are plain numbers, as in encoding/json.
		marshalThenUnmarshal(t, [2]pointerFlagByte{1, 2}, format, &numbers)
		if want := []int{1, 2}; !reflect.DeepEqual(numbers, want) {
			t.Errorf("%s: an array of bytes with a pointer MarshalPlist decoded as %v, want %v", format, numbers, want)
		}
	}
}

type TaggedInner struct{ A string }

type taggedUnexported struct{ A string }

func TestEmbeddedStructWithKey(t *testing.T) {
	type byValue struct {
		TaggedInner `plist:"inner"`
		B           string
	}
	type byPointer struct {
		*TaggedInner `plist:"inner,omitempty"`
		B            string
	}
	type unexported struct {
		taggedUnexported `plist:"inner"`
		B                string
	}
	type onlyOptions struct {
		TaggedInner `plist:",omitempty"`
		B           string
	}
	nested := map[string]any{"inner": map[string]any{"A": "a"}, "B": "b"}

	tests := []struct {
		value any
		want  map[string]any
	}{
		{byValue{TaggedInner{"a"}, "b"}, nested},
		{byPointer{&TaggedInner{"a"}, "b"}, nested},
		{byPointer{nil, "b"}, map[string]any{"B": "b"}},
		{unexported{taggedUnexported{"a"}, "b"}, nested},
		{onlyOptions{TaggedInner{"a"}, "b"}, map[string]any{"A": "a", "B": "b"}},
	}
	for _, tc := range tests {
		for _, format := range []Format{FormatXML, FormatBinary, FormatGNUstep} {
			var got map[string]any
			marshalThenUnmarshal(t, tc.value, format, &got)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%T in %s: encoded as %#v, want %#v", tc.value, format, got, tc.want)
			}

			back := reflect.New(reflect.TypeOf(tc.value))
			marshalThenUnmarshal(t, tc.value, format, back.Interface())
			if !reflect.DeepEqual(back.Elem().Interface(), tc.value) {
				t.Errorf("%T in %s: came back as %+v, want %+v", tc.value, format, back.Elem().Interface(), tc.value)
			}
		}
	}
}

type rawText string

func (r rawText) MarshalText() ([]byte, error) { return []byte(r), nil }

func TestMarshalInvalidUTF8(t *testing.T) {
	const invalid = "a\xffb"
	values := map[string]any{
		"string":              invalid,
		"truncated rune":      "a\xe4\xb8",
		"encoded surrogate":   "\xed\xa0\x80",
		"string in a slice":   []string{"ok", invalid},
		"map value":           map[string]string{"k": invalid},
		"map key":             map[string]int{invalid: 1},
		"struct field":        struct{ S string }{invalid},
		"MarshalText result":  rawText(invalid),
		"MarshalPlist result": valueMarshaler{invalid},
	}
	for name, value := range values {
		for _, format := range allFormats {
			if data, err := Marshal(value, format); !errors.Is(err, errInvalidUTF8) {
				t.Errorf("%s in %s: Marshal = %q with error %v, want %v", name, format, data, err, errInvalidUTF8)
			}
		}
	}
}

func TestMarshalCharactersXMLCannotHold(t *testing.T) {
	for _, text := range []string{"\x00", "a\x01b", "\x08", "\x0b", "\x0c", "\x1f", "\ufffe", "x\uffff"} {
		for name, value := range map[string]any{"value": text, "key": map[string]int{text: 1}, "MarshalText": rawText(text)} {
			if data, err := Marshal(value, FormatXML); err == nil || !strings.Contains(err.Error(), "in an XML property list") {
				t.Errorf("%q as a %s: Marshal = %q with error %v, want an error", text, name, data, err)
			}
		}
		for _, format := range []Format{FormatBinary, FormatOpenStep, FormatGNUstep} {
			var got []string
			marshalThenUnmarshal(t, []string{text}, format, &got)
			if len(got) != 1 || got[0] != text {
				t.Errorf("%q in %s: came back as %q", text, format, got)
			}
			var root string
			marshalThenUnmarshal(t, text, format, &root)
			if root != text {
				t.Errorf("%q as the root in %s: came back as %q", text, format, root)
			}
		}
	}

	for _, text := range []string{"\t\n\r", "\r\n", "\x7f", "\u0085", "\ufffd", "\ud7ff\ue000", "\U0001F600", "\U0010FFFF"} {
		var got string
		marshalThenUnmarshal(t, text, FormatXML, &got)
		if got != text {
			t.Errorf("%q in XML: came back as %q", text, got)
		}
	}
}

func TestTextWritesNULAsAnEscape(t *testing.T) {
	for _, format := range []Format{FormatOpenStep, FormatGNUstep} {
		data, err := Marshal([]string{"\x00", "a\x007", "\x00\x00"}, format)
		if want := `("\000","a\0007","\000\000",)`; err != nil || string(data) != want {
			t.Errorf("%s: Marshal = %s with error %v, want %s", format, data, err, want)
		}
	}
}
