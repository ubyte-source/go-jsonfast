package jsonfast

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// objectMalformed returns texts that no object walk accepts.
func objectMalformed() []string {
	return []string{
		"", blank, `"string"`, `[7]`, `{`, `{ `, `{abc:"val"}`, `{"`, `{"key" "val"}`,
		`{"key":`, `{"key":}`, `{"key": }`, `{"a":1 "b":2}`, `{"a":1`, `{"a":1,`,
		`{"a":1,"`, objectTrail, `{"a":1, }`, `{,}`, `{"a":1} x`, `{"a":1}}`,
		`{"a":1}{"b":2}`, `{"a":"\q"}`, `{"\x":1}`, "{\"a\x01\":1}", `{"a":tru}`,
		`{"a":01}`, `{"a":{"b":1}`, `{"a":"b}`, `{"a":1;"b":2}`, `{"a";1}`, `{} x`,
		`{"a"`, `{"a" `, `{"a"11}`, `{:1}`, `{!a":1}`, "{\"\t:1}", `{"a":1!"b":2}`, `"b":1`,
	}
}

// arrayMalformed returns texts that no array walk accepts.
func arrayMalformed() []string {
	return []string{
		"", blank, objectA1, `[`, `[ `, `[1,2`, arrayGap, `["`, arrayTrail, `[,1]`, `[,]`,
		`[1] x`, `[1][2]`, `[1]]`, `["\q"]`, `[tru]`, `[01]`, `[[1]`, `[1,`, `[1;2]`, `[1!2]`, `[] x`, litNull,
	}
}

// lookupNames are the names the FindMember test looks up in every document: those of
// decodedNames as they decode, and texts that only an undecoded name would equal.
func lookupNames() []string {
	return []string{
		"", "a", "b", "k0", "simple", "simplex", "quoted\"name", "quoted\"na", `quoted\"name`, "slash\\path",
		"tabbed\tkey", cafe, "🚀", "A", "\u00ff", replacement, replacement + "x", "\xffx", "\xed\xa0\x80",
	}
}

// decodedNames is an object of names in every escaped form, with a repeat at the end.
const decodedNames = `{"simple":1,"quoted\"name":2,"slash\\path":3,"tabbed\tkey":4,"caf\u00e9":5,"\ud83d\ude80":6,` +
	`"\u0041":7,"\u00FF":8,"\ud800":9,"` + "\xff" + `x":10,"a":11,"a":12}`

// walkTexts returns documents of the shapes that the walks tell apart: names, strings
// and spaces of every kind, faults past a member, repeats at each level, and more names
// than a set holds inline.
func walkTexts() []string {
	return []string{
		` {"a":"1", "b\u0062" : 2 ,"\ud800":{"d":[true]}} ` + "\n", decodedNames, escapedRepeat, `-0`, ` "a\nb" `,
		"\t{\"a\":\"x\",\"b\\u0063\":[1,{\"n\":null,\"n\":0}],\"\":{},\"caf\u00e9\":-1.5e3,\"t\":[true,\"t\"]}",
		`{"b":"\ud800"}`, "{\"b\":\"\xff\"}", `{"b":[1,]}`, `{"b":[1,,2]}`, `{x":1}`, `{!":1}`, `{"\x":1}`,
		"{\"\x01\":1}", "{\"\t:1,\"\":2}", `{x},"":1}`, `{:1,"":2}`, `{"x":{"a":1},"y":2,"x":3}`,
		`{"a":"a","":{"":"","b":["b"]}}`, `{"a":1,"a":}`, `{"a":{"b":1,"b"}`,
		`{"a":1,"b":[{"c":1},{"c":1,"\u0063":2}]}`,
		`{"a":{"\u0078":1,"b":{"\u0079":1},"\u007a":2,"\u0078":3}}`, `{"a":{"x":{"y":1},"y":2}}`,
		`{"a":{"a":1},"b":[{"x":1},{"x":2},{"x":{"y":1},"z":{"y":2}}]}`, `{"a":[{"x":{"y":1},"y":2}]}`,
		`{"a":{"b":{"c":{"d":1,"d":2}}}}`, `{"a":{"b":{"c":{"d":{"e":1}}}}}`, `{"a":[1,,2],"b":3,`,
		`  [ 1, "two" ,true,null,{"k":"v"},[3] ]  `, ` ["p\"q", "caf\u00e9","\ud83d\ude80","","\ud800", "plain"] `,
		`["a",1]`, `[1,"a"]`, `[null]`, `[["a"]]`, `["a",{"b":"c"}]`, `["\x"]`, `[1,2,]`, `[1,nope]`, `[[1,,2],3`,
		manyMembers(documentedInlineNames, -1), manyMembers(documentedInlineNames, 0),
		manyMembers(documentedInlineNames+1, -1), manyMembers(documentedInlineNames+1, documentedInlineNames-1),
		manyMembers(documentedInlineNames+2, documentedInlineNames), manyMembers(documentedInlineNames+2, 0),
		manyMembers(manyNames, -1), manyMembers(manyNames, 2),
	}
}

// seedTexts seeds f with each of walkTexts, followed by the arguments more.
func seedTexts(f *testing.F, more ...any) {
	f.Helper()
	for _, text := range walkTexts() {
		f.Add(append([]any{[]byte(text)}, more...)...)
	}
}

// documents returns the texts of this file and the validity cases, and each object also
// past a repeated name, past a member whose object repeats one, and as the value of a
// member, with and without a repeat before its own members.
func documents() []string {
	texts := slices.Concat(objectMalformed(), arrayMalformed(), walkTexts())
	for _, tc := range slices.Concat(validityCases(), utf8Cases()) {
		texts = append(texts, tc.in)
	}
	docs := slices.Clone(texts)
	for _, text := range texts {
		if members, ok := strings.CutPrefix(text, "{"); ok {
			docs = append(docs, repeatedName+","+members, `{"r":`+repeatedName+"},"+members, `{"n":`+text+"}",
				`{"n":`+repeatedName+","+members+"}")
		}
	}
	return docs
}

// depthBounds are the bounds the tests of the bounded walks run each document under.
func depthBounds() []int {
	return []int{math.MinInt, -1, 0, 1, 2, seedNesting, math.MaxInt}
}

// viewFunc gets the views that one call of a read hands out.
type viewFunc = func(views ...[]byte) error

// byteRead is a walk or a lookup of byte input: doc has names and strings that decode,
// with others before and after them, and each of long grows with n.
type byteRead struct {
	name, doc string
	long      []func(n int) []byte
	run       func(data []byte, fn viewFunc) error
}

// objectRead returns the read of an object that run makes.
func objectRead(name string, run func(data []byte, fn viewFunc) error) byteRead {
	return byteRead{
		name, `{"k":[1],"n\t":{"\u0061":{"\u0062":1},"\u0063":2},"o\n":"s","p\t":true}`,
		[]func(n int) []byte{membersObject, levelsDocument}, run,
	}
}

// arrayRead returns the read of an array that run makes.
func arrayRead(name string, run func(data []byte, fn viewFunc) error) byteRead {
	return byteRead{name, `["a","b\n","c\t","d"]`, []func(n int) []byte{stringsArray}, run}
}

// byteWalks returns every walk.
func byteWalks() []byteRead {
	twoViews := func(fn viewFunc) func(name, value []byte) error {
		return func(name, value []byte) error { return fn(name, value) }
	}
	oneView := func(fn viewFunc) func(elem []byte) error {
		return func(elem []byte) error { return fn(elem) }
	}
	return []byteRead{
		objectRead("IterateFields", func(data []byte, fn viewFunc) error { return IterateFields(data, twoViews(fn)) }),
		objectRead("IterateMembers", func(data []byte, fn viewFunc) error {
			return IterateMembers(data, twoViews(fn))
		}),
		objectRead("IterateObject", func(data []byte, fn viewFunc) error {
			return IterateObject(data, MaxDepth, twoViews(fn))
		}),
		objectRead("IterateDocument", func(data []byte, fn viewFunc) error {
			return IterateDocument(data, MaxDepth, twoViews(fn))
		}),
		objectRead("WalkTokens", func(data []byte, fn viewFunc) error {
			return WalkTokens(data, MaxDepth, twoViews(fn))
		}),
		arrayRead("IterateArray", func(data []byte, fn viewFunc) error { return IterateArray(data, oneView(fn)) }),
		arrayRead("IterateStringArray", func(data []byte, fn viewFunc) error {
			return IterateStringArray(data, oneView(fn))
		}),
	}
}

// byteReads returns every walk and lookup; a lookup reads a long document to its end.
func byteReads() []byteRead {
	return append(byteWalks(),
		objectRead("FindMember", func(data []byte, fn viewFunc) error {
			v, _ := FindMember(data, "k")
			return fn(v)
		}),
		arrayRead("FindElement", func(data []byte, fn viewFunc) error {
			v, _ := FindElement(data, bytes.Count(data, []byte(",")))
			return fn(v)
		}))
}

// lentView is a view that a walk handed out and the text it had then.
type lentView struct {
	text string
	view []byte
}

// TestWalkTokensKeepsEveryNameIntact appends to every name and value that each walk and
// lookup handed out: the append copies, so neither the input nor another view changes.
func TestWalkTokensKeepsEveryNameIntact(t *testing.T) {
	for _, tc := range byteReads() {
		data := []byte(tc.doc)
		var views []lentView
		noError(t, tc.run(data, func(got ...[]byte) error {
			for _, v := range got {
				views = append(views, lentView{text: string(v), view: v})
			}
			return nil
		}))
		for _, v := range views {
			_ = append(v.view, 'X')
		}
		for i, v := range views {
			if string(v.view) != v.text || string(data) != tc.doc {
				t.Errorf("%s: an append to each view left view %d as %q and the input as %s, want %q and %s",
					tc.name, i, v.view, data, v.text, tc.doc)
			}
		}
	}
}

func TestIterateFieldsAndEveryOtherWalkReturnTheCallbackErrorUnchanged(t *testing.T) {
	for _, tc := range byteWalks() {
		cut, calls := []byte(tc.doc[:len(tc.doc)-1]), 0
		err := tc.run(cut, func(...[]byte) error {
			calls++
			if calls == 2 {
				return errStop
			}
			return nil
		})
		if !is(err, errStop) || calls != 2 {
			t.Errorf("%s of %s = %v after %d calls, want errStop after 2", tc.name, cut, err, calls)
		}
	}
}

func TestIterateFieldsAndEveryOtherReadCostIsLinear(t *testing.T) {
	for _, tc := range byteReads() {
		for i, long := range tc.long {
			run := func(n int) func() {
				data := long(n)
				return func() { noError(t, tc.run(data, func(...[]byte) error { return nil })) }
			}
			t.Run(tc.name+strconv.Itoa(i), func(t *testing.T) {
				assertCost(t, run(costLevels), run(costScale*costLevels), costScale)
			})
		}
	}
}

// membersPerLevel scales membersObject, so both documents of a cost test hold more
// names than a name set keeps inline and its memory grows with them.
const membersPerLevel = 8

// membersObject returns an object of n*membersPerLevel members "m<k>", each holding
// a string of levelBody.
func membersObject(n int) []byte {
	var doc strings.Builder
	doc.WriteByte('{')
	for k := range n * membersPerLevel {
		if k > 0 {
			doc.WriteByte(',')
		}
		fmt.Fprintf(&doc, `"m%d":"%s"`, k, levelBody())
	}
	doc.WriteByte('}')
	return []byte(doc.String())
}

// stringsArray returns an array of n strings, each of levelBody.
func stringsArray(n int) []byte {
	text := quoted(levelBody())
	return []byte("[" + strings.Repeat(text+",", n-1) + text + "]")
}

func TestIterateFieldsAllocs(t *testing.T) {
	data := []byte(fixtureObject)
	assertAllocs(t, 0, func() { noError(t, IterateFields(data, func(_, _ []byte) error { return nil })) })
	assertAllocs(t, 0, func() { noError(t, IterateFields(fixtureObject, func(_, _ string) error { return nil })) })
}

// sameValues reports whether got holds the raw values of want, each without
// the whitespace encoding/json keeps around it.
func sameValues(got [][]byte, want []json.RawMessage) bool {
	return slices.EqualFunc(got, want, func(v []byte, raw json.RawMessage) bool {
		return bytes.Equal(v, bytes.TrimSpace(raw))
	})
}

// shallowItem is one item of a container: the name token and the value of a
// member, or the value of an element.
type shallowItem struct {
	key, value []byte
}

// shallowItems reads the container that opener starts in data by the grammar of the
// container walks: its items up to the first fault, each once whole, and whether it
// closed with only whitespace around it.
func shallowItems(data []byte, opener byte) (items []shallowItem, closed bool) {
	closer, err := shallowScan(data, 0, opener, func(key []byte, at, end int) error {
		if end >= 0 {
			items = append(items, shallowItem{key: key, value: data[at:end]})
		}
		return nil
	})
	return items, err == nil && refSpace(data, closer+1) == len(data)
}

// shallowWalk returns the items of shallowItems, and ErrMalformed unless it closed.
func shallowWalk(data []byte, opener byte) ([]shallowItem, error) {
	items, closed := shallowItems(data, opener)
	if !closed {
		return items, ErrMalformed
	}
	return items, nil
}

// sameItems reports whether the names and values a walk reported are those of
// items; nil names stand for the elements of an array.
func sameItems(names, values [][]byte, items []shallowItem) bool {
	return slices.EqualFunc(values, items, func(v []byte, item shallowItem) bool {
		return bytes.Equal(v, item.value)
	}) && (names == nil || slices.EqualFunc(names, items, func(name []byte, item shallowItem) bool {
		return bytes.Equal(name, item.key)
	}))
}

// pairsOf returns the views that walk hands its callback, and its result.
func pairsOf(walk func(fn func(name, value []byte) error) error) (names, values [][]byte, err error) {
	err = walk(func(name, value []byte) error {
		names, values = append(names, name), append(values, value)
		return nil
	})
	return names, values, err
}

// checkFields fails tb unless IterateFields reads data as the shallow grammar does and,
// when data is one object, as json.Decoder does.
func checkFields(tb testing.TB, data []byte) {
	tb.Helper()
	keys, values, err := pairsOf(func(fn func(_, _ []byte) error) error { return IterateFields(data, fn) })
	if items, want := shallowWalk(data, '{'); !is(err, want) || !sameItems(keys, values, items) {
		tb.Fatalf("IterateFields(%q) = %q %q, %v; the shallow grammar = %q, %v", data, keys, values, err, items, want)
	}
	if !json.Valid(data) || !opens(data, '{') {
		return
	}
	names := make([]string, len(keys))
	for i, key := range keys {
		noError(tb, json.Unmarshal(key, &names[i]))
	}
	want, raws, derr := decoderMembers(data)
	if derr != nil || !slices.Equal(names, want) || !sameValues(values, raws) {
		tb.Fatalf("IterateFields(%q) = %q %q; json.Decoder = %q %q, %v", data, names, values, want, raws, derr)
	}
}

func FuzzIterateFields(f *testing.F) {
	seedTexts(f)
	f.Fuzz(func(t *testing.T, data []byte) { checkFields(t, data) })
}

func BenchmarkIterateFields(b *testing.B) {
	data := []byte(fixtureObject)
	checkFields(b, data)
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		if err := IterateFields(data, func(_, _ []byte) error { return nil }); err != nil {
			b.Fatalf("IterateFields = %v, want nil", err)
		}
	}
}

func ExampleIterateFields() {
	var found []string
	err := IterateFields(`{"id":7,"tags":["a"]}`, func(key, value string) error {
		if EqualString(key, "tags") {
			found = append(found, key+"="+value)
		}
		return nil
	})
	fmt.Println(found, err)
	// Output: ["tags"=["a"]] <nil>
}

func TestIterateMembersRejectsNamesEqualAfterDecoding(t *testing.T) {
	for _, doc := range []string{
		repeatedA, escapedRepeat, `{"\u00e9":1,"é":2}`, `{"\ud800":1,"\udbff":2}`, `{"\ud800":1,"\ufffd":2}`,
		"{\"\xff\":1,\"\\ufffd\":2}", "{\"\xff\":1,\"\xfe\":2}",
	} {
		calls := 0
		err := IterateMembers(doc, func(_, _ string) error {
			calls++
			return nil
		})
		if !is(err, ErrDuplicateName) || calls != 1 {
			t.Errorf("IterateMembers(%q) = %v after %d calls, want ErrDuplicateName after 1", doc, err, calls)
		}
	}
}

func TestIterateMembersAllocs(t *testing.T) {
	inline := manyMembers(documentedInlineNames, -1)
	assertAllocs(t, 0, func() { noError(t, IterateMembers(inline, func(_, _ string) error { return nil })) })
	for _, tc := range []struct {
		doc  string
		want float64
	}{
		{inline, 0},
		{string(escapedObject()), escapedChunks},
		{manyMembers(documentedInlineNames+1, -1), spillAllocs},
		{manyMembers(2*documentedInlineNames, -1), spillAllocs},
	} {
		data := []byte(tc.doc)
		assertAllocs(t, tc.want, func() { noError(t, IterateMembers(data, func(_, _ []byte) error { return nil })) })
	}
}

// Two names of longName escapes each, and the arena chunks their decoded bytes take:
// 4 KiB, which holds the first, then 8 KiB, twice the last.
const (
	longName       = 3 << 10
	longNameChunks = 2
)

func TestIterateMembersDecodesLongNamesIntoChunksUpToTheRoom(t *testing.T) {
	data := []byte(`{"` + strings.Repeat(`\u0078`, longName) + `":0,"` + strings.Repeat(`\u0079`, longName) + `":0}`)
	assertAllocs(t, longNameChunks, func() { noError(t, IterateMembers(data, func(_, _ []byte) error { return nil })) })
}

func TestIterateMembersFollowsTheIterateFieldsContract(t *testing.T) {
	for _, doc := range documents() {
		checkFields(t, []byte(doc))
		checkMembers(t, []byte(doc))
	}
}

// uniqueMembers returns items, each name decoded by encoding/json, up to the first that
// repeats a name.
func uniqueMembers(tb testing.TB, items []shallowItem) []shallowItem {
	tb.Helper()
	seen := map[string]bool{}
	var members []shallowItem
	for _, item := range items {
		var name string
		noError(tb, json.Unmarshal(item.key, &name))
		if seen[name] {
			break
		}
		seen[name], members = true, append(members, shallowItem{key: []byte(name), value: item.value})
	}
	return members
}

// checkMembers fails tb unless IterateMembers reads data as the shallow grammar and
// encoding/json do, up to a repeated name.
func checkMembers(tb testing.TB, data []byte) {
	tb.Helper()
	names, values, err := pairsOf(func(fn func(_, _ []byte) error) error { return IterateMembers(data, fn) })
	items, want := shallowWalk(data, '{')
	members := uniqueMembers(tb, items)
	if len(members) < len(items) {
		want = ErrDuplicateName
	}
	if !is(err, want) || !sameItems(names, values, members) {
		tb.Fatalf("IterateMembers(%q) = %q %q, %v; the shallow grammar and encoding/json = %q, %v",
			data, names, values, err, members, want)
	}
}

func FuzzIterateMembers(f *testing.F) {
	seedTexts(f)
	f.Fuzz(func(t *testing.T, data []byte) { checkMembers(t, data) })
}

func BenchmarkIterateMembers(b *testing.B) {
	for _, bc := range []struct{ name, doc string }{
		{"Plain", fixtureObject},
		{"Escaped", `{"caf\u00e9":1,"line\nbreak":2,"plain":3,"tab\tbed":4}`},
		{"Names32", manyMembers(inlineNames, -1)},
	} {
		data := []byte(bc.doc)
		checkMembers(b, data)
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				if err := IterateMembers(data, func(_, _ []byte) error { return nil }); err != nil {
					b.Fatalf("IterateMembers = %v, want nil", err)
				}
			}
		})
	}
}

func ExampleIterateMembers() {
	doc := `{"name":"alice","role":"api","\u006eame":"mallory"}`
	var names []string
	err := IterateMembers(doc, func(name, _ string) error {
		names = append(names, name)
		return nil
	})
	fmt.Println(names, errors.Is(err, ErrDuplicateName), errors.Is(err, ErrMalformed))
	// Output: [name role] true true
}

// objectFault returns what IterateObject must return at maxDepth for data, by
// encoding/json: ErrMalformed, then ErrDuplicateName when two of its names repeat, and
// nil otherwise.
func objectFault(data []byte, maxDepth int) error {
	if depth, err := nesting(data); !jsonUTF8(data) || !opens(data, '{') || err != nil || depth > maxDepth {
		return ErrMalformed
	}
	names, _, err := decoderMembers(data)
	if err != nil || len(slices.Compact(slices.Sorted(slices.Values(names)))) == len(names) {
		return err
	}
	return ErrDuplicateName
}

// boundedWalk is a walk of a document under a bound of its depth.
type boundedWalk = func(data []byte, maxDepth int, fn func(name, value []byte) error) error

// checkObjectWalk fails tb unless walk, whose result fault tells by encoding/json, ends
// so over data under maxDepth and hands out the members before the first at fault.
func checkObjectWalk(tb testing.TB, data []byte, maxDepth int, walk boundedWalk, fault func([]byte, int) error) {
	tb.Helper()
	names, values, err := pairsOf(func(fn func(_, _ []byte) error) error { return walk(data, maxDepth, fn) })
	items, _ := shallowItems(data, '{')
	for k, item := range items {
		if fault(fmt.Appendf(nil, "{%s:%s}", item.key, item.value), maxDepth) != nil {
			items = items[:k]
			break
		}
	}
	members := uniqueMembers(tb, items)
	if want := fault(data, maxDepth); !is(err, want) || !sameItems(names, values, members) {
		tb.Fatalf("the walk of %q under %d = %q %q, %v; the shallow grammar and encoding/json = %q, %v",
			data, maxDepth, names, values, err, members, want)
	}
}

func TestIterateObjectHonorsTheDepthBound(t *testing.T) {
	for _, doc := range documents() {
		for _, maxDepth := range depthBounds() {
			checkObjectWalk(t, []byte(doc), maxDepth, IterateObject, objectFault)
			checkObjectWalk(t, []byte(doc), maxDepth, IterateDocument, documentFault)
		}
	}
}

// walkCost is a document, how often a walk of it allocates and the error it returns.
type walkCost struct {
	name, doc string
	allocs    float64
	err       error
}

// assertWalkAllocs fails t unless walk of the document of each case allocates as often
// and returns the error as the case tells.
func assertWalkAllocs(t *testing.T, walk boundedWalk, cases []walkCost) {
	t.Helper()
	for _, tc := range cases {
		data := []byte(tc.doc)
		t.Run(tc.name, func(t *testing.T) {
			assertAllocs(t, tc.allocs, func() {
				if err := walk(data, MaxDepth, func(_, _ []byte) error { return nil }); !is(err, tc.err) {
					t.Fatalf("the walk of %.24q = %v, want %v", data, err, tc.err)
				}
			})
		})
	}
}

func TestIterateObjectAllocs(t *testing.T) {
	inline, escaped := manyMembers(documentedInlineNames, -1), string(escapedObject())
	assertAllocs(t, 0, func() { noError(t, IterateObject(inline, MaxDepth, func(_, _ string) error { return nil })) })
	fields := make([]string, documentedInlineNames)
	for i := range fields {
		fields[i] = `"k` + strconv.Itoa(i) + `":` + arrays(inlineLevels+1)
	}
	// After a repeat no name is decoded, and one walker checks every value once.
	repeat := `{"a":1,"a":1,`
	deepRepeat := repeat + `"b":` + arrays(inlineLevels) + ","
	assertWalkAllocs(t, IterateObject, []walkCost{
		{"InlineNames", inline, 0, nil},
		{"NestedValues", `{"a":[1,{"b":"c"}],"d":{"e":[true,null]},"f":"g"}`, 0, nil},
		{"EscapedNames", escaped, escapedChunks, nil},
		{"SpilledNames", manyMembers(documentedInlineNames+1, -1), spillAllocs, nil},
		{"DeepValues", "{" + strings.Join(fields, ",") + "}", 1, nil},
		{"EscapedNamesPastARepeat", repeat + strings.TrimPrefix(escaped, "{"), 0, ErrDuplicateName},
		{"MemberWithoutColonPastARepeat", deepRepeat + `"c" 1}`, 0, ErrMalformed},
		{"BareNamePastARepeat", deepRepeat + `x}`, 0, ErrMalformed},
		{"LoneSurrogatePastARepeat", deepRepeat + `"\ud800":1}`, 0, ErrMalformed},
		{"InvalidByteLateInAName", `{` + refusedLate() + `:1}`, 0, ErrMalformed},
	})
}

func FuzzIterateObject(f *testing.F) {
	seedTexts(f, uint8(seedNesting))
	f.Fuzz(func(t *testing.T, data []byte, depth uint8) {
		checkObjectWalk(t, data, int(depth)-1, IterateObject, objectFault)
	})
}

func BenchmarkIterateObject(b *testing.B) {
	for _, bc := range []struct{ name, doc string }{
		{"Plain", fixtureObject},
		{"Nested", validityDocument},
		{"Names32", manyMembers(inlineNames, -1)},
	} {
		data := []byte(bc.doc)
		checkObjectWalk(b, data, MaxDepth, IterateObject, objectFault)
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				if err := IterateObject(data, MaxDepth, func(_, _ []byte) error { return nil }); err != nil {
					b.Fatalf("IterateObject = %v, want nil", err)
				}
			}
		})
	}
}

// escapedMember is a member whose name holds escapes, which skipName checks and
// memberName decodes.
const escapedMember = `"caf\u00e9 cr\u00e8me":1`

// benchmarkName times name on escapedMember, whose name token ends at its colon.
func benchmarkName(b *testing.B, name func(data []byte, i int) (member, bool)) {
	b.Helper()
	data := []byte(escapedMember)
	colon := bytes.IndexByte(data, ':')
	if m, ok := name(data, 0); !ok || m != (member{nameEnd: colon, valueStart: colon + 1}) {
		b.Fatalf("the name of %s = %+v, %v, want its token to end at %d", data, m, ok, colon)
	}
	b.ReportAllocs()
	b.SetBytes(int64(colon))
	for b.Loop() {
		_, _ = name(data, 0)
	}
}

func BenchmarkSkipName(b *testing.B) {
	benchmarkName(b, skipName)
}

func BenchmarkSkipNameSharedForm(b *testing.B) {
	benchmarkName(b, func(data []byte, i int) (member, bool) {
		var a arena
		_, m, ok := a.memberName(data, i, utf8Body)
		return m, ok
	})
}

// errBadRequest is the caller's error of ExampleIterateObject.
var errBadRequest = errors.New("bad request")

func ExampleIterateObject() {
	const maxDepth = 32
	body := []byte(`{"user":"alice","count":2,"user":"mallory"}`)
	var (
		user  string
		count int64
	)
	err := IterateObject(body, maxDepth, func(name, value []byte) error {
		var ok bool
		switch string(name) {
		case "user":
			user, ok = DecodeString(value)
		case "count":
			count, ok = DecodeInt64(value)
		default:
			return nil
		}
		if !ok {
			return errBadRequest
		}
		return nil
	})
	fmt.Println(user, count, errors.Is(err, ErrDuplicateName), errors.Is(err, ErrMalformed))
	// Output: alice 2 true true
}

// documentFault returns what IterateDocument must return at maxDepth for data, by
// encoding/json: what WalkTokens returns, unless data is no object.
func documentFault(data []byte, maxDepth int) error {
	if !opens(data, '{') {
		return ErrMalformed
	}
	return tokenFault(data, maxDepth)
}

func TestIterateDocumentAllocs(t *testing.T) {
	deep := leveled(documentedNameSets+1, func(int) bool { return true })
	assertWalkAllocs(t, IterateDocument, []walkCost{
		{"InlineSets", deep, 0, nil},
		{"HeapSets", `{"a":` + deep + `,"b":` + deep + `,"c":` + deep + `}`, 2, nil},
		{"SpilledNamesPastARepeat", `{"a":` + repeatedName + "," + manyMembers(documentedInlineNames+1, -1)[1:] + "}",
			0, ErrDuplicateName},
		{"NameWithoutValue", strings.TrimSuffix(deep, "}") + `,"c"}`, 0, ErrMalformed},
	})
}

func TestIterateDocumentAllocatesForTheOpenObjectsOnly(t *testing.T) {
	escaped, spilled := `{"\u0078":0}`, manyMembers(documentedInlineNames+1, -1)
	assertWalkAllocs(t, IterateDocument, []walkCost{
		{"SomeEscapedNames", string(siblings(someSiblings, escaped)), 1, nil},
		{"ManyEscapedNames", string(siblings(manySiblings, escaped)), 1, nil},
		{"FewSpilledSets", string(siblings(fewSiblings, spilled)), spillAllocs, nil},
		{"SomeSpilledSets", string(siblings(someSiblings, spilled)), spillAllocs, nil},
	})
}

// documentedDocumentRoom is the most room the first chunks of IterateDocument take
// beyond the names they hold, as the documentation states: 8 KiB.
const documentedDocumentRoom = 8 << 10

func TestIterateDocumentDecodesNestedNamesIntoChunksOfTheirOwn(t *testing.T) {
	fn := func(_, _ []byte) error { return nil }
	pad := `,"pad":"` + strings.Repeat("p", documentedRoom) + `"}`
	for _, tc := range []struct {
		name, doc string
		chunks    float64
		room      uint64
	}{
		{"MemberName", `{"\u0078":1` + pad, 1, documentedRoom},
		{"NestedName", `{"\u0078":{"\u0079":1}` + pad, 2, documentedDocumentRoom},
	} {
		data := []byte(tc.doc)
		t.Run(tc.name, func(t *testing.T) {
			walk := func() { noError(t, IterateDocument(data, MaxDepth, fn)) }
			assertAllocs(t, tc.chunks, walk)
			if raceEnabled() {
				return
			}
			_, allocated := costOf(func() {
				for range countRuns {
					walk()
				}
			})
			if got := allocated / countRuns; got != tc.room {
				t.Errorf("IterateDocument allocated %d bytes per call, want %d", got, tc.room)
			}
		})
	}
}

func FuzzIterateDocument(f *testing.F) {
	seedTexts(f, uint8(seedNesting))
	f.Fuzz(func(t *testing.T, data []byte, depth uint8) {
		checkObjectWalk(t, data, int(depth)-1, IterateDocument, documentFault)
	})
}

func BenchmarkIterateDocument(b *testing.B) {
	for _, bc := range []struct{ name, doc string }{
		{"Flat", fixtureObject},
		{"Nested", valueDocument},
	} {
		data := []byte(bc.doc)
		checkObjectWalk(b, data, MaxDepth, IterateDocument, documentFault)
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				if err := IterateDocument(data, MaxDepth, func(_, _ []byte) error { return nil }); err != nil {
					b.Fatalf("IterateDocument = %v, want nil", err)
				}
			}
		})
	}
}

// namedToken is one call of fn by WalkTokens: the name and the token it gets.
type namedToken struct {
	name, token string
}

// tokensOf returns what WalkTokens hands fn for data at maxDepth, read once the walk
// returns, so a name that did not stay valid shows.
func tokensOf[T Text](data T, maxDepth int) ([]namedToken, error) {
	var calls [][2]T
	err := WalkTokens(data, maxDepth, func(name, token T) error {
		calls = append(calls, [2]T{name, token})
		return nil
	})
	got := make([]namedToken, 0, len(calls))
	for _, call := range calls {
		got = append(got, namedToken{string(call[0]), string(call[1])})
	}
	return got, err
}

// decoderTokens lists every scalar, string, opener and closer of data as json.Decoder
// reads it, as data holds it, with the decoded name of the member it starts.
func decoderTokens(data []byte) ([]namedToken, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var (
		out  []namedToken
		name string
		key  bool
		last int64
	)
	objects := []bool{}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("token: %w", err)
		}
		raw := bytes.TrimLeft(data[last:dec.InputOffset()], jsonSpace+",:")
		last = dec.InputOffset()
		if s, ok := tok.(string); ok && key {
			name, key = s, false
			continue
		}
		out, name = append(out, namedToken{name, string(raw)}), ""
		switch tok {
		case json.Delim('{'), json.Delim('['):
			objects = append(objects, tok == json.Delim('{'))
		case json.Delim('}'), json.Delim(']'):
			objects = objects[:len(objects)-1]
		}
		key = len(objects) > 0 && objects[len(objects)-1]
	}
}

// tokenFault returns what WalkTokens must return at maxDepth for data: ErrMalformed,
// then ErrDuplicateName when an object in it repeats a name, and nil otherwise, by
// encoding/json.
func tokenFault(data []byte, maxDepth int) error {
	if depth, err := nesting(data); !jsonUTF8(data) || err != nil || depth > maxDepth {
		return ErrMalformed
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	_, repeated, err := stdValue(dec)
	switch {
	case err != nil:
		return err
	case repeated:
		return ErrDuplicateName
	}
	return nil
}

// checkTokens fails tb unless WalkTokens reads data and its string under maxDepth as
// encoding/json does.
func checkTokens(tb testing.TB, data []byte, maxDepth int) {
	tb.Helper()
	got, err := tokensOf(data, maxDepth)
	ofString, stringErr := tokensOf(string(data), maxDepth)
	want := tokenFault(data, maxDepth)
	if !is(err, want) || !is(stringErr, want) {
		tb.Fatalf("WalkTokens(%q, %d) = %v and of the string %v, want %v", data, maxDepth, err, stringErr, want)
	}
	if want != nil {
		return
	}
	tokens, derr := decoderTokens(data)
	if derr != nil || !slices.Equal(got, tokens) || !slices.Equal(ofString, tokens) {
		tb.Fatalf("WalkTokens(%q) = %q and of the string %q; json.Decoder %q, %v", data, got, ofString, tokens, derr)
	}
}

func TestWalkTokensHonorsTheDepthBound(t *testing.T) {
	for _, doc := range documents() {
		for _, maxDepth := range depthBounds() {
			checkTokens(t, []byte(doc), maxDepth)
		}
	}
}

func TestWalkTokensRefusesWhatValidUTF8RefusesAndRepeatedNames(t *testing.T) {
	for _, tc := range []struct {
		doc, seen string
		want      error
	}{
		{`{"p":1,"p":2}`, "{ 1", ErrDuplicateName},
		{escapedRepeat, "{ 1", ErrDuplicateName},
		{`[{"q":1,"\u0071":2}]`, "[ { 1", ErrDuplicateName},
		{`{"a":{"b":{"c":{"d":1,"d":2}}}}`, "{ { { { 1", ErrDuplicateName},
		{`{"a":[{"b":1,"b":2}],"c":tru}`, "{ [ { 1", ErrMalformed},
		{`{"a":{"b":1,"b":2,}}`, "{ { 1", ErrMalformed},
		{`{"a":1,"a":2} x`, "{ 1", ErrMalformed},
		{`[1,]`, "[ 1", ErrMalformed},
		{"[\"\xc0\"]", "[", ErrMalformed},
		{`[{"\ud800":1}]`, "[ {", ErrMalformed},
		{`{"a":1}{}`, "{ 1 }", ErrMalformed},
		{`{"a":{"x":{"y":1},"y":2}}`, "{ { { 1 } 2 } }", nil},
		{`[{"x":1},{"x":2},{"x":{"x":3}}]`, "[ { 1 } { 2 } { { 3 } } ]", nil},
	} {
		tokens, err := tokensOf(tc.doc, MaxDepth)
		texts := make([]string, len(tokens))
		for i, tok := range tokens {
			texts[i] = tok.token
		}
		if seen := strings.Join(texts, " "); !is(err, tc.want) || seen != tc.seen {
			t.Errorf("WalkTokens(%q) = %v after %s, want %v after %s", tc.doc, err, seen, tc.want, tc.seen)
		}
	}
}

func TestWalkTokensAllocs(t *testing.T) {
	refused := strings.TrimSuffix(manyMembers(documentedInlineNames, -1), "}") + `,"\x":1}`
	assertWalkAllocs(t, WalkTokens, []walkCost{
		{"InlineSets", `["x\ny",` + leveled(documentedNameSets, func(int) bool { return true }) + `]`, 0, nil},
		{"HeapSets", leveled(documentedNameSets+1, func(int) bool { return true }), 1, nil},
		{"EscapedName", `{"\u0078":1}`, escapedChunks, nil},
		{"MalformedNamePastTheInlineOnes", refused, 0, ErrMalformed},
	})
}

// fewSiblings is the smaller sibling count of the tests of walks that spill their
// name sets.
const fewSiblings = 2

func TestWalkTokensReusesTheSetOfAClosedObject(t *testing.T) {
	fn := func(_, _ []byte) error { return nil }
	for _, n := range []int{fewSiblings, someSiblings} {
		data := siblings(n, manyMembers(documentedInlineNames+1, -1))
		assertAllocs(t, spillAllocs, func() { noError(t, WalkTokens(data, MaxDepth, fn)) })
	}
}

func FuzzWalkTokens(f *testing.F) {
	seedTexts(f, uint8(seedNesting))
	f.Fuzz(func(t *testing.T, data []byte, depth uint8) { checkTokens(t, data, int(depth)-1) })
}

func BenchmarkWalkTokens(b *testing.B) {
	for _, bc := range append([]struct{ name, doc string }{
		{"Flat", fixtureObject},
		{"Nested", valueDocument},
	}, tokenKinds()...) {
		data := []byte(bc.doc)
		checkTokens(b, data, MaxDepth)
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				if err := WalkTokens(data, MaxDepth, func(_, _ []byte) error { return nil }); err != nil {
					b.Fatalf("WalkTokens = %v, want nil", err)
				}
			}
		})
	}
}

func ExampleWalkTokens() {
	var out strings.Builder
	err := WalkTokens(`{"host":"db1","tags":["a","b"],"owner":{"team":"ops"}}`, MaxDepth,
		func(name, token string) error {
			if out.Len() > 0 {
				out.WriteByte(' ')
			}
			if name != "" {
				out.WriteString(name)
				out.WriteByte(':')
			}
			out.WriteString(token)
			return nil
		})
	fmt.Println(out.String(), err)
	// Output: { host:"db1" tags:[ "a" "b" ] owner:{ team:"ops" } } <nil>
}

func TestIterateArrayAllocs(t *testing.T) {
	data := []byte(`["alpha","bravo",{"c":[1,2]},4,null]`)
	doc := string(data)
	assertAllocs(t, 0, func() {
		noError(t, IterateArray(data, func([]byte) error { return nil }))
		noError(t, IterateArray(doc, func(string) error { return nil }))
	})
}

// checkArray fails tb unless IterateArray reads data as the shallow grammar does and,
// when data is one array, as encoding/json does.
func checkArray(tb testing.TB, data []byte) {
	tb.Helper()
	var got [][]byte
	err := IterateArray(data, func(elem []byte) error {
		got = append(got, elem)
		return nil
	})
	if items, want := shallowWalk(data, '['); !is(err, want) || !sameItems(nil, got, items) {
		tb.Fatalf("IterateArray(%q) = %q, %v; the shallow grammar = %q, %v", data, got, err, items, want)
	}
	if std, ok := stdElements(data); ok && (err != nil || !sameValues(got, std)) {
		tb.Fatalf("IterateArray(%q) = %q, %v; encoding/json = %q", data, got, err, std)
	}
}

func FuzzIterateArray(f *testing.F) {
	seedTexts(f)
	f.Fuzz(func(t *testing.T, data []byte) { checkArray(t, data) })
}

func BenchmarkIterateArray(b *testing.B) {
	data := []byte(`[1,"hello",true,null,{"k":"v"},[1,2,3]]`)
	checkArray(b, data)
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		if err := IterateArray(data, func([]byte) error { return nil }); err != nil {
			b.Fatalf("IterateArray = %v, want nil", err)
		}
	}
}

// errFound is the sentinel ExampleIterateArray stops its search with.
var errFound = errors.New("found")

func ExampleIterateArray() {
	err := IterateArray(`[{"id":1},{"id":2,"hit":true},{"id":3}]`, func(elem string) error {
		if v, ok := FindMember(elem, "hit"); ok && v == litTrue {
			return errFound
		}
		return nil
	})
	fmt.Println(errors.Is(err, errFound))
	// Output: true
}

func TestIterateStringArrayAllocs(t *testing.T) {
	fn := func([]byte) error { return nil }
	clean, escaped := []byte(`["alpha","bravo"]`), escapedArray()
	assertAllocs(t, 0, func() { noError(t, IterateStringArray(clean, fn)) })
	assertAllocs(t, escapedChunks, func() { noError(t, IterateStringArray(escaped, fn)) })
}

// The escapedTokens of a long array, so many times over, and the arena chunks that its
// 15360 decoded bytes take: 4 KiB, then 8 KiB and 16 KiB, each twice the last.
const (
	longRepeats = 160
	longChunks  = 3
)

func TestIterateStringArrayDecodesALongDocumentIntoDoublingChunks(t *testing.T) {
	tokens := strings.Join(escapedTokens(), ",")
	data := []byte("[" + strings.Repeat(tokens+",", longRepeats-1) + tokens + "]")
	assertAllocs(t, longChunks, func() { noError(t, IterateStringArray(data, func([]byte) error { return nil })) })
}

// checkStringArray fails tb unless IterateStringArray reads data as the shallow grammar
// and encoding/json do, up to an element that is no string.
func checkStringArray(tb testing.TB, data []byte) {
	tb.Helper()
	var got, std []string
	err := IterateStringArray(data, func(s []byte) error {
		got = append(got, string(s))
		return nil
	})
	items, want := shallowWalk(data, '[')
	for _, item := range items {
		var s string
		if !opens(item.value, '"') {
			want = ErrMalformed
			break
		}
		noError(tb, json.Unmarshal(item.value, &s))
		std = append(std, s)
	}
	if !is(err, want) || !slices.Equal(got, std) {
		tb.Fatalf("IterateStringArray(%q) = %q, %v; the shallow grammar and encoding/json = %q, %v",
			data, got, err, std, want)
	}
}

func TestIterateStringArrayFollowsTheIterateArrayContract(t *testing.T) {
	for _, doc := range documents() {
		checkArray(t, []byte(doc))
		checkStringArray(t, []byte(doc))
	}
}

func FuzzIterateStringArray(f *testing.F) {
	seedTexts(f)
	f.Fuzz(func(t *testing.T, data []byte) { checkStringArray(t, data) })
}

func BenchmarkIterateStringArray(b *testing.B) {
	ids := make([]string, manyNames)
	for i := range ids {
		ids[i] = `"id-` + strconv.Itoa(i) + `-item"`
	}
	data := []byte("[" + strings.Join(ids, ",") + "]")
	checkStringArray(b, data)
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		if err := IterateStringArray(data, func([]byte) error { return nil }); err != nil {
			b.Fatalf("IterateStringArray = %v, want nil", err)
		}
	}
}

func ExampleIterateStringArray() {
	var tags []string
	err := IterateStringArray(`["api","caf\u00e9"]`, func(s string) error {
		tags = append(tags, s)
		return nil
	})
	fmt.Println(tags, err)
	// Output: [api café] <nil>
}

func TestFindMemberStopsAtTheMatch(t *testing.T) {
	for _, doc := range documents() {
		for _, name := range lookupNames() {
			checkFindMember(t, []byte(doc), name)
		}
	}
}

func TestFindMemberAllocs(t *testing.T) {
	data := []byte(`{"facility":23,"severity":3,"hostname":"FW01","app\u005fname":"utm"}`)
	doc := string(data)
	assertAllocs(t, 0, func() {
		_, _ = FindMember(data, "app_name")
		_, _ = FindMember(doc, "hostname")
	})
}

// checkFindMember fails t unless FindMember finds in data the first item of the shallow
// grammar whose name encoding/json decodes to name.
func checkFindMember(t *testing.T, data []byte, name string) {
	t.Helper()
	got, ok := FindMember(data, name)
	items, _ := shallowItems(data, '{')
	var want []byte
	found := false
	for _, item := range items {
		if found = stdName(t, item.key) == name; found {
			want = item.value
			break
		}
	}
	if !sameView(got, ok, want, found) {
		t.Fatalf("FindMember(%q, %q) = %q, %v; the shallow grammar has %q, %v among %q",
			data, name, got, ok, want, found, items)
	}
}

func FuzzFindMember(f *testing.F) {
	seedTexts(f, "a")
	f.Fuzz(func(t *testing.T, data []byte, name string) { checkFindMember(t, data, name) })
}

func BenchmarkFindMember(b *testing.B) {
	data := []byte(`{"facility":23,"severity":3,"hostname":"FW01","app_name":"utm","source":"10.0.0.1"}`)
	if got, ok := FindMember(data, "source"); string(got) != `"10.0.0.1"` || !ok {
		b.Fatalf("FindMember(%s, source) = %s, %v, want \"10.0.0.1\", true", data, got, ok)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		_, _ = FindMember(data, "source")
	}
}

func ExampleFindMember() {
	data := []byte(`{"hostname":"fw01","severity":4,"message":"ok"}`)
	if raw, ok := FindMember(data, "severity"); ok {
		severity, _ := DecodeInt64(raw)
		fmt.Println(severity)
	}
	// Output: 4
}

func TestFindElementStopsAtItsElement(t *testing.T) {
	for _, doc := range documents() {
		for index := -1; index <= 2; index++ {
			checkFindElement(t, []byte(doc), index)
		}
	}
}

func TestFindElementAnswersANegativeIndexAtOnce(t *testing.T) {
	refuse := func(doc string) func() {
		return func() {
			if v, ok := FindElement(doc, -1); ok || v != "" {
				t.Fatalf("FindElement(%.12q, -1) = %q, %v, want \"\", false", doc, v, ok)
			}
		}
	}
	assertCost(t, refuse(oneArray), refuse("[1"+strings.Repeat(" ", decidedSpaces)+"]"), 1)
}

func TestFindElementAllocs(t *testing.T) {
	data := []byte(`[1,"two",{"three":3},[4]]`)
	assertAllocs(t, 0, func() { _, _ = FindElement(data, 3) })
}

// checkFindElement fails tb unless FindElement finds in data the item of the shallow
// grammar at index.
func checkFindElement(tb testing.TB, data []byte, index int) {
	tb.Helper()
	got, ok := FindElement(data, index)
	items, _ := shallowItems(data, '[')
	var want []byte
	if index >= 0 && index < len(items) {
		want = items[index].value
	}
	if !sameView(got, ok, want, want != nil) {
		tb.Fatalf("FindElement(%q, %d) = %q, %v; the shallow grammar has %q", data, index, got, ok, items)
	}
}

func FuzzFindElement(f *testing.F) {
	seedTexts(f, 1)
	f.Fuzz(func(t *testing.T, data []byte, index int) { checkFindElement(t, data, index) })
}

func BenchmarkFindElement(b *testing.B) {
	elements := []string{`{"a":1}`, `{"b":2}`, `{"c":3}`, `{"d":4}`, `{"e":5}`}
	data := []byte("[" + strings.Join(elements, ",") + "]")
	checkFindElement(b, data, len(elements)-1)
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		_, _ = FindElement(data, len(elements)-1)
	}
}

func ExampleFindElement() {
	second, ok := FindElement(`["a","b","c"]`, 1)
	fmt.Println(second, ok)
	// Output: "b" true
}
