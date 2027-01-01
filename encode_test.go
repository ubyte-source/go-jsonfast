package jsonfast

import (
	"encoding/json"
	"fmt"
	"math"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
)

// nullElement is an array whose one element the value writers write as null.
const nullElement = "[null]"

// numberText reports the text of a json.Number, the number type of the tests, and
// returns one that it does not report for any other value.
func numberText(v any) (string, bool) {
	if n, ok := v.(json.Number); ok {
		return string(n), true
	}
	return plainText, false
}

func TestBuilderAddValueElementWritesEachKind(t *testing.T) {
	for _, tc := range []struct {
		v    any
		want string
	}{
		{nil, litNull}, {"a\"<\n", `"a\"<\n"`}, {"12", `"12"`}, {true, litTrue}, {false, litFalse},
		{json.Number("-1.50e+3"), "-1.50e+3"}, {json.Number("1e400"), "1e400"}, {json.Number("01"), `"01"`},
		{json.Number(""), quotedEmpty}, {json.Number("a\"\n"), `"a\"\n"`}, {json.Number(oneArray), quoted(oneArray)},
		{int64(math.MinInt64), "-9223372036854775808"}, {-1, "-1"}, {uint64(math.MaxUint64), "18446744073709551615"},
		{1e-7, "1e-7"}, {math.NaN(), litNull}, {float32(1), litNull},
		{map[string]any(nil), litNull}, {[]any(nil), litNull}, {map[string]any{}, emptyObject}, {[]any{}, emptyArray},
		{map[string]any{replacement: true, "\xff": false}, `{"` + replacement + `":false}`},
		{map[string]any{"\xfe": true, "\xff": false}, `{"` + replacement + `":false}`},
		{map[string]any{"b": []any{true, nil, map[string]any{"z": "x", "a": json.Number("2")}}, "a": map[string]any{}},
			`{"a":{},"b":[true,null,{"a":2,"z":"x"}]}`},
	} {
		b := New(0)
		b.BeginObject()
		b.AddValueField(plainText, tc.v, numberText)
		b.EndObject()
		b.AddValueElement(tc.v, numberText)
		if got, want := string(b.Bytes()), `{"plain":`+tc.want+"},"+tc.want; got != want {
			t.Errorf("AddValueField and AddValueElement of %#v wrote %s, want %s", tc.v, got, want)
		}
	}
}

func TestBuilderAddValueElementWritesNullForUnreportedValues(t *testing.T) {
	handed, unreported := []any(nil), new(int32)
	record := func(v any) (string, bool) {
		handed = append(handed, v)
		return numberText(v)
	}
	for _, v := range []any{nil, int32(1), json.Number("7")} {
		b := New(0)
		b.AddValueElement([]any{v}, nil)
		if got := string(b.Bytes()); got != nullElement {
			t.Errorf("AddValueElement(%#v) with no text function wrote %s, want %s", v, got, nullElement)
		}
	}
	b := New(0)
	b.AddValueElement([]any{nil, "s", true, int64(1), 1, uint64(1), 1.5, []any{}, map[string]any{}, unreported}, record)
	want := `[null,"s",true,1,1,1,1.5,[],{},null]`
	if got := string(b.Bytes()); got != want || !slices.Equal(handed, []any{unreported}) {
		t.Fatalf("AddValueElement wrote %s handing text %v, want %s and %v alone", got, handed, want, unreported)
	}
}

func TestBuilderAddValueElementPutsItsComma(t *testing.T) {
	b := New(0)
	b.BeginArray()
	b.AddValueElement(int64(1), nil)
	b.AddValueElement(json.Number("2"), numberText)
	b.AddInt64Element(1)
	b.AddValueElement([]any{}, nil)
	b.AddValueElement(nil, nil)
	b.BeginObjectElement()
	b.AddValueField("v", []any{"x"}, numberText)
	b.AddBoolField("w", true)
	b.AddValueField("a\"", map[string]any{}, nil)
	b.EndObject()
	b.EndArray()
	if got, want := string(b.Bytes()), `[1,2,1,[],null,{"v":["x"],"w":true,"a\"":{}}]`; got != want {
		t.Fatalf("the value writers among other writers wrote %s, want %s", got, want)
	}
}

// Nesting of the cycle fixtures: a cycle past the frames appendValue keeps inline.
const deepCycle = documentedOpenValues + 4

// cycle is a value that holds itself, or one that does, and the text the value
// writers write for it.
type cycle struct {
	v    any
	want string
}

// cycles returns values that hold themselves: first those that hold themselves
// once, which a missed cycle writes to MaxDepth, then those that hold themselves
// twice, which a missed cycle never finishes.
func cycles() []cycle {
	slice := []any{nil}
	slice[0] = slice
	loop := map[string]any{}
	loop[plainText] = loop
	inner := []any{nil}
	outer := map[string]any{"a": inner}
	inner[0] = outer
	ring := map[string]any{}
	at := ring
	for range deepCycle - 1 {
		next := map[string]any{}
		at[plainText], at = next, next
	}
	at[plainText] = ring
	fork := []any{nil, nil}
	fork[0], fork[1] = fork, fork
	twin := map[string]any{}
	twin["a"], twin["b"] = twin, twin
	deep := map[string]any{}
	at = deep
	nested := any([]any{})
	for range deepCycle - 1 {
		next, level := map[string]any{}, []any{nil, at, nil}
		level[0], level[2] = next, level
		at[plainText], at = level, next
		nested = []any{nested}
	}
	at[plainText] = deep
	link := nest(`{"`+plainText+`":[`, "", "", deepCycle-1)
	return []cycle{
		{slice, nullElement}, {loop, `{"plain":null}`}, {outer, `{"a":[null]}`},
		{ring, nest(`{"`+plainText+`":`, litNull, "}", deepCycle)},
		{[]any{nested, slice}, "[" + arrays(deepCycle) + "," + nullElement + "]"},
		{fork, "[null,null]"}, {twin, `{"a":null,"b":null}`},
		{deep, link + `{"plain":null}` + strings.Repeat(",null,null]}", deepCycle-1)},
	}
}

func TestBuilderAddValueElementWritesNullForCycles(t *testing.T) {
	for _, c := range cycles() {
		b := New(0)
		b.AddValueElement(c.v, numberText)
		if got := string(b.Bytes()); got != c.want {
			t.Fatalf("AddValueElement of a cycle wrote %.200s, want %s", got, c.want)
		}
	}
}

func TestBuilderAddValueElementWritesSharedContainersEachTime(t *testing.T) {
	shared := []any{int64(1)}
	twice := []any{shared, map[string]any{"a": shared, "b": shared}, shared}
	deep := any(twice)
	for range deepCycle {
		deep = []any{deep}
	}
	wantTwice := `[[1],{"a":[1],"b":[1]},[1]]`
	const prefixTail int64 = 7
	prefix := make([]any, 2)
	prefix[0], prefix[1] = prefix[:1], prefixTail
	for _, tc := range []struct {
		v    any
		want string
	}{{twice, wantTwice}, {deep, inArrays(wantTwice, deepCycle)}, {prefix, "[[null],7]"}} {
		b := New(0)
		b.AddValueElement(tc.v, numberText)
		if got := string(b.Bytes()); got != tc.want {
			t.Errorf("AddValueElement of a shared container wrote %s, want %s", got, tc.want)
		}
	}
}

func TestBuilderAddValueElementWritesNullPastMaxDepth(t *testing.T) {
	arrayChain, objectChain := any([]any{}), any(map[string]any{})
	for range MaxDepth - 1 {
		arrayChain, objectChain = []any{arrayChain}, map[string]any{plainText: objectChain}
	}
	b := New(0)
	b.AddValueElement([]any{arrayChain, objectChain}, numberText)
	want := inArrays(inArrays(litNull, MaxDepth-1)+","+nest(`{"`+plainText+`":`, litNull, "}", MaxDepth-1), 1)
	if got := string(b.Bytes()); got != want {
		t.Fatalf("AddValueElement wrote %d bytes, want the %d of the reference, from byte %d on",
			len(got), len(want), firstDifference(got, want))
	}
}

func TestBuilderAddValueElementKeepsTheGoroutineStackFlat(t *testing.T) {
	defer debug.SetMaxStack(debug.SetMaxStack(flatStack))
	allocated := func(levels int) uint64 {
		v := any(nil)
		for range levels / 2 {
			v = map[string]any{plainText: []any{v}}
		}
		_, fewest := costOf(func() { New(0).AddValueElement(v, nil) })
		return fewest
	}
	// The heap stacks that hold the levels grow in proportion to the depth.
	if part, whole := allocated(MaxDepth/costScale), allocated(MaxDepth); whole > costMargin*costScale*part {
		t.Errorf("AddValueElement allocated %d bytes for %d levels and %d for %d, want at most %d times as many",
			whole, MaxDepth, part, MaxDepth/costScale, costMargin*costScale)
	}
}

// firstDifference returns the index of the first byte at which a and b differ, or
// the length of the shorter when it is a prefix of the other.
func firstDifference(a, b string) int {
	n := min(len(a), len(b))
	for i := range n {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

// Sizes of TestValueEncoderBucketSpreadsContainers: as many containers, each two words
// after the last, as buckets, and the fewest buckets they may take, a quarter of them.
const (
	spreadBuckets = 64
	spreadStride  = 16
	fewestBuckets = spreadBuckets / 4
)

func TestValueEncoderBucketSpreadsContainers(t *testing.T) {
	e, used := valueEncoder{buckets: make([]int, spreadBuckets)}, map[uint64]bool{}
	for i := range uintptr(spreadBuckets) {
		used[e.bucket(containerID{ptr: i * spreadStride, length: 1})] = true
	}
	if len(used) < fewestBuckets {
		t.Fatalf("%d containers took %d buckets, want at least %d", spreadBuckets, len(used), fewestBuckets)
	}
}

// chainedFrames is how many open frames share the one bucket of
// TestValueEncoderOnPathWalksTheBucketChainAndNoOtherFrame, before one that is in none.
const chainedFrames = 3

func TestValueEncoderOnPathWalksTheBucketChainAndNoOtherFrame(t *testing.T) {
	e := valueEncoder{buckets: make([]int, 1)}
	for ptr := range uintptr(chainedFrames) {
		e.open = append(e.open, encodeFrame{id: containerID{ptr: ptr + 1}})
		e.file(len(e.open) - 1)
	}
	e.open = append(e.open, encodeFrame{id: containerID{ptr: chainedFrames + 1}})
	for ptr := range uintptr(chainedFrames + 1) {
		id := containerID{ptr: ptr + 1}
		if got, filed := e.onPath(id), ptr < chainedFrames; got != filed {
			t.Errorf("onPath(%+v) with %d frames in one bucket = %t, want %t", id, chainedFrames, got, filed)
		}
	}
}

// Keys and buckets of the value writers as their documentation states: the keys
// of open objects they sort inline, and the buckets per frame past the inline frames.
const (
	documentedValueKeys       = 32
	documentedBucketsPerFrame = 2
)

func TestBuilderAddValueElementAllocs(t *testing.T) {
	every := []any{
		"a\n", true, nil, math.MinInt, int64(math.MinInt64), uint64(math.MaxUint64), json.Number("-1.50e+3"),
		1e9, math.Pi, math.SmallestNonzeroFloat32, math.NaN(), map[string]any{"b": 1, "a": []any{}},
	}
	full, wide := keyedMap(documentedValueKeys), keyedMap(documentedValueKeys+1)
	widest := keyedMap(8 * documentedValueKeys)
	fits := any(map[string]any{})
	for range documentedOpenValues - 1 {
		fits = []any{fits}
	}

	b := New(0)
	// Keys past the inline ones spill once, however many; frames past theirs spill once
	// and take their buckets.
	for _, tc := range []struct {
		v      any
		allocs float64
	}{{every, 0}, {fits, 0}, {full, 0}, {wide, 1}, {widest, 1}, {[]any{fits}, 2}} {
		assertAllocs(t, tc.allocs, func() {
			b.Reset()
			b.AddValueElement(tc.v, numberText)
		})
		assertAllocs(t, tc.allocs, func() {
			b.Reset()
			b.AddValueField(plainText, tc.v, numberText)
		})
	}
}

// typedNumber is the number conversion of FuzzBuilderAddValueElement: an int or a
// uint64 where the text is an integer that fits one, else a json.Number.
func typedNumber(raw []byte) any {
	if n, ok := DecodeInt64(raw); ok && int64(int(n)) == n {
		return int(n)
	}
	if n, ok := DecodeUint64(raw); ok {
		return n
	}
	return json.Number(raw)
}

func FuzzBuilderAddValueElement(f *testing.F) {
	for _, s := range []string{
		`{"b":[1,{"a":null}],"a":"\u2028<&>","":-0.0e-5}`, `[1.5e3,-0,"\ud83d\ude00",true,false]`,
		"\"\xfe\"", arrays(seedNesting), `{"x":{"y":{"z":[]}}}`, `[-1,18446744073709551615,1e2]`,
		manyMembers(manyNames, -1),
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := DecodeValue(data, MaxDepth, typedNumber)
		if err != nil {
			return
		}
		b := New(0)
		b.AddValueElement(v, numberText)
		field := New(0)
		field.BeginObject()
		field.AddValueField(plainText, v, numberText)
		field.EndObject()
		if got, want := string(field.Bytes()), `{"`+plainText+`":`+string(b.Bytes())+"}"; got != want {
			t.Fatalf("AddValueField(%q) wrote %s, want %s", data, got, want)
		}
		if got, want := encodingJSONForm(b.Bytes()), stdJSON(t, v); got != want {
			t.Fatalf("AddValueElement(%q) wrote %s, encoding/json %s", data, b.Bytes(), want)
		}
	})
}

func BenchmarkBuilderAddValueElement(b *testing.B) {
	v, err := DecodeValue(valueDocument, MaxDepth, numberOf[string])
	noError(b, err)
	want, err := json.Marshal(v)
	noError(b, err)
	benchWrite(b, string(want), func(builder *Builder) { builder.AddValueElement(v, numberText) })
}

func BenchmarkBuilderAddValueField(b *testing.B) {
	v, err := DecodeValue(valueDocument, MaxDepth, numberOf[string])
	noError(b, err)
	want, err := json.Marshal(map[string]any{plainText: v})
	noError(b, err)
	benchWrite(b, string(want), func(builder *Builder) {
		builder.BeginObject()
		builder.AddValueField(plainText, v, numberText)
		builder.EndObject()
	})
}

// keyedMap returns a map of n keys k00, k01, ... to their index.
func keyedMap(n int) map[string]any {
	m := make(map[string]any, n)
	for i := range n {
		m[fmt.Sprintf("k%02d", i)] = i
	}
	return m
}

func TestAppendSortedKeysKeepsOneKeyPerWrittenName(t *testing.T) {
	const (
		head    = "a"
		highest = "\xff"
	)
	for _, tc := range []struct {
		m    map[string]any
		want []string
	}{
		{map[string]any{"A": true, "\n": true}, []string{head, "\n", "A"}},
		{
			map[string]any{highest: true, "\xfe": true, "\x80": true, replacement: true, head: true},
			[]string{head, head, highest},
		},
		{
			map[string]any{"\xef\xbf\xbe": true, highest: true, "y\xff": true},
			[]string{head, "y\xff", highest, "\xef\xbf\xbe"},
		},
	} {
		if got := appendSortedKeys([]string{head}, tc.m); !slices.Equal(got, tc.want) {
			t.Errorf("appendSortedKeys(%v) = %q, want %q", tc.m, got, tc.want)
		}
	}
}

func TestCompareWrittenCostIsLinearInContinuationBytes(t *testing.T) {
	run := func(n int) func() {
		a, b := strings.Repeat("\x80", n), strings.Repeat("\x80", n+1)
		return func() {
			if got := compareWritten(a, b); got != -1 {
				t.Errorf("compareWritten of %d and %d rejected bytes = %d, want -1", n, n+1, got)
			}
		}
	}
	assertCost(t, run(levelText), run(costScale*levelText), costScale)
}

func FuzzCompareWritten(f *testing.F) {
	for _, keys := range [][2]string{
		{"a\xff", "a" + replacement}, {"\x80", "\xff"}, {"\xff", "\xef\xbf\xbe"}, {"", "a"}, {"a", "a\xff"}, {"é", "e"},
		{"a~", "a\x7f"}, {plainText, plainText}, {"\xc3\xa9", "\xc3A"}, {"\xe2\x82\xac", "\xe2\x82\xad"},
		{"x\xff\xfey", "x" + replacement + "\x80y"}, {"\xe2\x82\xac", "\xe2\x82"}, {"\xe2\x82", twoReplacements},
		{"az", "za"}, {"\xffa", replacement + "b"},
	} {
		f.Add(keys[0], keys[1])
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		want := strings.Compare(written(t, a), written(t, b))
		if got, back := compareWritten(a, b), compareWritten(b, a); got != want || back != -want {
			t.Fatalf("compareWritten(%q, %q) = %d and %d the other way, encoding/json orders them %d",
				a, b, got, back, want)
		}
	})
}

// written returns s as encoding/json writes and reads it back.
func written(t *testing.T, s string) string {
	t.Helper()
	out, err := marshalDecoded(s)
	if err != nil {
		t.Fatalf("encoding/json round trip of %q = %v, want nil", s, err)
	}
	return out
}

// indexedFrames is how many frames TestValueEncoderIndexKeepsTwoToFourBucketsPerFrame
// opens, past several refiles.
const indexedFrames = 200

func TestValueEncoderIndexKeepsTwoToFourBucketsPerFrame(t *testing.T) {
	var (
		e    valueEncoder
		want int
	)
	for n := 1; n <= indexedFrames; n++ {
		if n > documentedOpenValues && want < documentedBucketsPerFrame*n {
			want = 2 * documentedBucketsPerFrame * n
		}
		e.open = append(e.open, encodeFrame{})
		e.index()
		if len(e.buckets) != want {
			t.Fatalf("%d frames are filed in %d buckets, want %d", n, len(e.buckets), want)
		}
	}
}
