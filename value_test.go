package jsonfast

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"runtime/debug"
	"strings"
	"testing"
)

// stdDecode returns the value encoding/json decodes data to, or the fault DecodeValue
// has for it: data that jsonUTF8 refuses, else a name that an object repeats.
func stdDecode(tb testing.TB, data []byte) (any, error) {
	tb.Helper()
	if !jsonUTF8(data) {
		return nil, ErrMalformed
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, repeated, err := stdValue(dec)
	noError(tb, err)
	if repeated {
		return nil, ErrDuplicateName
	}
	return v, nil
}

// decodeBoth decodes data held in a string and in a byte slice, and requires
// both to agree.
func decodeBoth(tb testing.TB, data string, maxDepth int) (any, error) {
	tb.Helper()
	v, err := DecodeValue(data, maxDepth, numberOf[string])
	vb, errb := DecodeValue([]byte(data), maxDepth, numberOf[[]byte])
	if !reflect.DeepEqual(v, vb) || !is(err, errb) {
		tb.Fatalf("DecodeValue(%q) = %#v, %v from a string, want %#v, %v as from bytes", data, v, err, vb, errb)
	}
	return v, err
}

// checkDecodeValue holds DecodeValue on data to stdDecode.
func checkDecodeValue(tb testing.TB, data string) {
	tb.Helper()
	want, wantErr := stdDecode(tb, []byte(data))
	if got, err := decodeBoth(tb, data, MaxDepth); !is(err, wantErr) || !reflect.DeepEqual(got, want) {
		tb.Fatalf("DecodeValue(%q) = %#v, %v; want %#v, %v", data, got, err, want, wantErr)
	}
}

func FuzzDecodeValue(f *testing.F) {
	for _, s := range []string{
		litNull, litTrue, litFalse, "0", "-0", "1.50", "-2e-3", " 1e400 ", "123456789012345678901234567890",
		quotedHello, `"a\nb\u00e9\ud83d\ude00"`, `"` + cafe + `"`, emptyArray, emptyObject, "[1,2]",
		arrays(seedNesting),
		" \t\r\n[ 1 , \"x\" , null , true , false , { } , [ ] ] \n",
		`{"a":1,"b":{"c":[1,{"d":"e"}],"f":null},"g":[[],[{}]]}`,
		`{ "k" : "v" , "caf\u00e9" : -1.5e+3 , "" : "" }`,
		`[{"a":1},{"a":2},{"b":{"a":3}}]`, `{"a":{"a":{"a":1}}}`,
		"", blank, "{", "[1", `{"a":1}x`, "[1]]", objectTrail, arrayTrail, arrayGap, `{"a"}`,
		"\"\xfe\"", loneHigh, `{"` + "\xc3" + `":1}`, "+1", "01", `"\x"`, "nul", "[\"]\t", "{\"a\":\"}\t",
		repeatedA, `{"z":1,"\u007a":2}`, `{"a":1,"b":2,"a":1}`, `{"n":null,"n":1}`,
		`[1,{"x":{"b":1,"b":2}}]`, `{"k":[{"b":[],"b":{}}]}`, `[{"x":{"b":1,"b":2}}]`,
		repeatedA + " x", `[{"a":1,"a":2},]`, `{"a":1,"a":2,"b":"\ud800"}`, `{"a":1,"a":[2}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) { checkDecodeValue(t, string(data)) })
}

func TestDecodeValueHonorsTheDepthBound(t *testing.T) {
	const depth = 3
	for _, tc := range []struct {
		doc      string
		maxDepth int
		want     error
	}{
		{arrays(depth), depth, nil}, {arrays(depth + 1), depth, ErrMalformed},
		{"1", 0, nil}, {emptyArray, 0, ErrMalformed},
	} {
		if v, err := decodeBoth(t, tc.doc, tc.maxDepth); !is(err, tc.want) {
			t.Errorf("DecodeValue(%s, %d) = %#v, %v; want %v", tc.doc, tc.maxDepth, v, err, tc.want)
		}
	}
}

func TestDecodeValueAliasesStringInput(t *testing.T) {
	type document string
	data := `{"plain":"text","escaped":"a\tb"}`
	v, err := DecodeValue(document(data), MaxDepth, numberOf[document])
	noError(t, err)
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("DecodeValue(%q) = %#v, want a map", data, v)
	}
	if plain, ok := m["plain"].(string); !ok || !aliases(plain, data, len(`{"plain":"`)) {
		t.Errorf("value %#v is a copy, want a view of the input", m["plain"])
	}
	if escaped, ok := m["escaped"].(string); !ok || escaped != "a\tb" {
		t.Errorf("escaped value = %#v, want %q", m["escaped"], "a\tb")
	}
}

func TestDecodeValueCopiesByteInput(t *testing.T) {
	data := json.RawMessage(`["plain",{"name":"a\tb"}]`)
	v, err := DecodeValue(data, MaxDepth, numberOf[json.RawMessage])
	noError(t, err)
	for i := range data {
		data[i] = 'x'
	}
	if want := []any{"plain", map[string]any{"name": "a\tb"}}; !reflect.DeepEqual(v, want) {
		t.Fatalf("DecodeValue = %#v after its input changed, want %#v", v, want)
	}
}

func TestValueDecoderTextCopiesByteInputIntoAChunkOfTheRest(t *testing.T) {
	pad := strings.Repeat(" ", documentedRoom)
	for _, tc := range []struct {
		doc  string
		want int
	}{
		{`["plain","cd"]`, len(`"plain","cd"]`)},
		{`["plain",` + pad + `"cd"]`, documentedRoom},
		{`["pl\u0061in","cd"]`, len(`"pl\u0061in","cd"]`)},
		{`["pl\u0061in",` + pad + `"cd"]`, documentedRoom},
	} {
		data := []byte(tc.doc)
		vd := valueDecoder[[]byte]{number: numberOf[[]byte], data: data}
		w := newWalker(data, MaxDepth)
		w.i = len(`["`)
		s, ok := vd.text(w)
		end := strings.IndexByte(tc.doc, ',')
		if s != plainText || !ok || w.i != end || cap(vd.arena.buf) != tc.want {
			t.Errorf("text of %.20q = %q, %v, past %d in a chunk of %d, want %q, true, past %d in one of %d",
				tc.doc, s, ok, w.i, cap(vd.arena.buf), plainText, end, tc.want)
		}
	}
}

func TestDecodeValueKeepsTheGoroutineStackFlat(t *testing.T) {
	const depth = 1 << 18
	defer debug.SetMaxStack(debug.SetMaxStack(flatStack))
	v, err := DecodeValue(arrays(depth), math.MaxInt, numberOf[string])
	noError(t, err)
	for range depth - 1 {
		a, ok := v.([]any)
		if !ok || len(a) != 1 {
			t.Fatalf("a level of the document decoded to %#v, want one array", v)
		}
		v = a[0]
	}
	if a, ok := v.([]any); !ok || len(a) != 0 {
		t.Fatalf("the innermost level decoded to %#v, want an empty array", v)
	}
}

func TestDecodeValueHandsEachNumberItsRawText(t *testing.T) {
	calls := 0
	number := func(raw []byte) any {
		calls++
		return fmt.Sprintf("%d: %s", calls, append(raw, '#'))
	}
	v, err := DecodeValue([]byte(`{"n":[ -0 , 1.50e+2,7]}`), MaxDepth, number)
	want := map[string]any{"n": []any{"1: -0#", "2: 1.50e+2#", "3: 7#"}}
	if err != nil || !reflect.DeepEqual(v, want) {
		t.Fatalf("DecodeValue with a number that counts and appends # = %#v, %v, want %#v", v, err, want)
	}
	if _, err = DecodeValue([]byte(`[4,5,`), MaxDepth, number); !is(err, ErrMalformed) || calls != 5 {
		t.Fatalf("DecodeValue of [4,5, = %v after %d calls, want ErrMalformed after 5 in the one walk", err, calls)
	}
}

// Allocations of DecodeValue: valueDocument as a string and as a byte slice,
// 16 and 17 nested arrays, and the array of the escapedTokens.
const (
	documentAllocs      = 13
	documentBytesAllocs = 14
	inlineLevelsAllocs  = 31
	spilledLevelsAllocs = 34
	escapedAllocs       = 40
)

func TestDecodeValueAllocs(t *testing.T) {
	raw := []byte(valueDocument)
	fits, spills, escaped := arrays(documentedOpenValues), arrays(documentedOpenValues+1), string(escapedArray())
	// Containers and boxed values allocate, byte input copies its strings, and a
	// level past the inline ones and decoded strings take stack and arena chunks.
	for _, tc := range []struct {
		decode func() (any, error)
		allocs float64
	}{
		{func() (any, error) { return DecodeValue(valueDocument, MaxDepth, numberOf[string]) }, documentAllocs},
		{func() (any, error) { return DecodeValue(raw, MaxDepth, numberOf[[]byte]) }, documentBytesAllocs},
		{func() (any, error) { return DecodeValue(fits, MaxDepth, numberOf[string]) }, inlineLevelsAllocs},
		{func() (any, error) { return DecodeValue(spills, MaxDepth, numberOf[string]) }, spilledLevelsAllocs},
		{func() (any, error) { return DecodeValue(escaped, MaxDepth, numberOf[string]) }, escapedAllocs},
	} {
		assertAllocs(t, tc.allocs, func() {
			_, err := tc.decode()
			noError(t, err)
		})
	}
	refused := "[" + refusedLate() + "]"
	assertAllocs(t, 0, func() {
		if v, err := DecodeValue(refused, MaxDepth, numberOf[string]); v != nil || !is(err, ErrMalformed) {
			t.Fatalf("DecodeValue(%.12q) = %#v, %v, want nil, ErrMalformed", refused, v, err)
		}
	})
}

func BenchmarkDecodeValue(b *testing.B) {
	data, raw := valueDocument, []byte(valueDocument)
	checkDecodeValue(b, data)
	b.Run("String", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		for b.Loop() {
			if _, err := DecodeValue(data, MaxDepth, numberOf[string]); err != nil {
				b.Fatalf("DecodeValue = %v, want nil", err)
			}
		}
	})
	b.Run("Bytes", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(raw)))
		for b.Loop() {
			if _, err := DecodeValue(raw, MaxDepth, numberOf[[]byte]); err != nil {
				b.Fatalf("DecodeValue = %v, want nil", err)
			}
		}
	})
}

func ExampleDecodeValue() {
	v, err := DecodeValue(`{"id":7,"tags":["a","b"]}`, MaxDepth, func(raw string) any { return json.Number(raw) })
	fmt.Println(v, err)
	// Output: map[id:7 tags:[a b]] <nil>
}

// repeatAllocs is what DecodeValue allocates on repeatedName closed at once; the
// members past the repeat of the long document add nothing.
const repeatAllocs = 3

func TestDecodeValueStopsAtARepeatedName(t *testing.T) {
	short, long := repeatedName+repeatedTail(0), repeatedName+repeatedTail(tailMembers)
	for _, doc := range []string{short, long} {
		calls := 0
		_, err := DecodeValue(doc, MaxDepth, func(raw string) any {
			calls++
			return json.Number(raw)
		})
		if !is(err, ErrDuplicateName) || calls != 1 {
			t.Fatalf("DecodeValue of %d bytes = %v after %d number calls, want %v after 1, none past the repeat",
				len(doc), err, calls, ErrDuplicateName)
		}
		assertAllocs(t, repeatAllocs, func() {
			if _, err := DecodeValue(doc, MaxDepth, numberOf[string]); !is(err, ErrDuplicateName) {
				t.Fatalf("DecodeValue of %d bytes = %v, want %v", len(doc), err, ErrDuplicateName)
			}
		})
	}
}

func TestDecodeValueCostIsLinear(t *testing.T) {
	decode := func(doc []byte) func() {
		return func() {
			if _, err := DecodeValue(doc, MaxDepth, numberOf[[]byte]); err != nil {
				t.Fatalf("DecodeValue of %d bytes = %v, want nil", len(doc), err)
			}
		}
	}
	assertCost(t, decode(levelsDocument(costLevels)), decode(levelsDocument(costScale*costLevels)), costScale)
}
