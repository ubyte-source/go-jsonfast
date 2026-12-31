package jsonfast

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// defaultBuilder is the capacity New documents for a capacity below 1.
const defaultBuilder = 256

func TestNewGivesTheCapacityOrTheDefault(t *testing.T) {
	for _, tc := range []struct{ capacity, want int }{
		{2 * defaultBuilder, 2 * defaultBuilder}, {1, 1}, {0, defaultBuilder}, {-1, defaultBuilder},
	} {
		if b := New(tc.capacity); b.Len() != 0 || cap(b.buf) != tc.want || b.needSep {
			t.Errorf("New(%d) holds %d bytes with capacity %d, want none with %d",
				tc.capacity, b.Len(), cap(b.buf), tc.want)
		}
	}
	assertAllocs(t, 1, func() { New(0).AddNullElement() })
	for _, n := range tooLarge() {
		if !panics(func() { New(n) }) {
			t.Errorf("New(%d) returned, want a panic: a capacity past what a byte slice can hold panics", n)
		}
	}
}

func TestBuilderResetEmptiesAndKeepsTheBuffer(t *testing.T) {
	b := New(1 << 20)
	b.AppendRawString(plainText)
	held := b.Bytes()
	for _, value := range []string{litTrue, "", litNull} {
		b.Reset()
		b.AddRawJSONElement([]byte(value))
		if got := string(b.Bytes()); got != value || !strings.HasPrefix(string(held), value) {
			t.Errorf("after Reset the Builder holds %q and its first buffer %q, want %q first in both",
				got, held, value)
		}
	}
}

func TestBuilderGrowMakesRoomOnce(t *testing.T) {
	const room = 1 << 10
	b := New(1)
	b.AppendRawString(plainText)
	b.Grow(room)
	if cap(b.buf)-b.Len() < room || string(b.Bytes()) != plainText {
		t.Fatalf("Grow(%d) left capacity %d for %q, want room for %d more", room, cap(b.buf), b.Bytes(), room)
	}
	before := cap(b.buf)
	b.Grow(room / 2)
	if cap(b.buf) != before {
		t.Fatalf("Grow with room reallocated: capacity %d, want %d", cap(b.buf), before)
	}
	filler := make([]byte, room)
	assertAllocs(t, 1, func() {
		var grown Builder
		grown.Grow(room)
		grown.AppendRaw(filler)
	})
	for _, n := range append([]int{-1}, tooLarge()...) {
		got, want := panics(func() { b.Grow(n) }), panics(func() { _ = slices.Grow(b.buf, n) })
		if !got || got != want {
			t.Errorf("Grow(%d) panicked: %v; slices.Grow panicked: %v, want both", n, got, want)
		}
	}
}

func TestBuilderWritersWriteWhatEncodingJSONWrites(t *testing.T) {
	east := instant(t, "2025-07-04T18:45:30.0000005+02:00")
	for _, v := range []writerValues{
		{i64: math.MinInt64, u64: math.MaxUint64, f64: 1e-7},
		{str: "a\"b\\c\n\x00\x1f<&>\u2028\xff", ts: east, i64: math.MaxInt64, f64: 1 << 60},
		{f64: math.Copysign(0, -1)}, {f64: 1234567.5}, {f64: math.SmallestNonzeroFloat64},
		{f64: math.NaN()}, {f64: math.Inf(1)}, {f64: math.Inf(-1)},
	} {
		checkWriters(t, "a\"\n\u2028\xff", writersOf(t, v))
	}
}

func TestBuilderBeginObjectAndBeginArrayWriteNoSeparator(t *testing.T) {
	b := New(0)
	for range 2 {
		b.BeginObject()
		b.EndObject()
	}
	for range 2 {
		b.BeginArray()
		b.EndArray()
	}
	if got, want := string(b.Bytes()), "{}{}[][]"; got != want {
		t.Fatalf("bare openers wrote %s, want %s", got, want)
	}
}

func TestBuilderAddRawMembersSplicesTheMembersOfAnObject(t *testing.T) {
	for _, tc := range []struct {
		write func(b *Builder)
		want  string
	}{
		{func(b *Builder) { b.AddRawMembers([]byte(" { \"a\" : 1 , \"b\":[2] }\n")) }, `{"a" : 1 , "b":[2],"z":0}`},
		{func(b *Builder) { b.AddRawMembers([]byte(emptyObject)) }, `{"z":0}`},
		{func(b *Builder) { b.AddRawMembers([]byte(" {\t\n } ")) }, `{"z":0}`},
		{func(b *Builder) { b.AddIntField("y", 1); b.AddRawMembers([]byte(objectA1)) }, `{"y":1,"a":1,"z":0}`},
		{func(b *Builder) { b.AddRawMembers([]byte(objectA1)); b.AddRawMembers([]byte(`{"b":{}}`)) },
			`{"a":1,"b":{},"z":0}`},
	} {
		b := New(0)
		b.BeginObject()
		tc.write(b)
		b.AddIntField("z", 0)
		b.EndObject()
		if got := string(b.Bytes()); got != tc.want || !json.Valid(b.Bytes()) {
			t.Errorf("AddRawMembers wrote %s, want %s", got, tc.want)
		}
	}
	for _, raw := range []string{"", "{", "}", "}{", plainText, " { "} {
		if panics(func() { New(0).AddRawMembers([]byte(raw)) }) {
			t.Errorf("AddRawMembers(%q) panicked, want no panic", raw)
		}
	}
}

func FuzzBuilderAddRawMembers(f *testing.F) {
	for _, s := range []string{emptyObject, objectA1, ` { "a" : [1, {"b":2}] , "c":"d" } `, repeatedA, oneArray} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if trimmed := bytes.TrimLeft(data, " \t\r\n"); !json.Valid(data) || len(trimmed) == 0 || trimmed[0] != '{' {
			return
		}
		b := New(0)
		b.BeginObject()
		b.AddRawMembers(data)
		b.AddNullField("z")
		b.EndObject()
		gotNames, gotValues, err := decoderMembers(b.Bytes())
		noError(t, err)
		names, values, err := decoderMembers(data)
		noError(t, err)
		if strictJSON(data) && !slices.Contains(names, "z") {
			strictlyRead(t, b.Bytes())
		}
		names, values = append(names, "z"), append(values, json.RawMessage(litNull))
		if !slices.Equal(gotNames, names) || !slices.EqualFunc(gotValues, values, rawEqual) {
			t.Fatalf("AddRawMembers(%q) wrote %s: members %q, want %q", data, b.Bytes(), gotNames, names)
		}
	})
}

// familyExceptions maps each kind that lacks a form of its family to the reason.
func familyExceptions() map[string]string {
	return map[string]string{
		"RawBytes": "its name is written as it is: a FieldKey is that same idea, and " +
			"AddRawJSONElement its element form",
	}
}

// valueParam returns the name the value parameter of the writers of kind takes.
func valueParam(kind string) string {
	switch {
	case strings.HasPrefix(kind, "Raw"):
		return "raw"
	case kind == "StringArray":
		return "values"
	case strings.HasPrefix(kind, "Time"):
		return "t"
	}
	return "v"
}

// builderWriters returns the parameter names of every Builder method named Add*,
// by method name, as the source files of the package declare them.
func builderWriters() (map[string][]string, error) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		return nil, fmt.Errorf("glob: %w", err)
	}
	writers := map[string][]string{}
	fset := token.NewFileSet()
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("parse: %w", err)
		}
		addWriters(writers, parsed)
	}
	return writers, nil
}

// addWriters records in writers the parameter names of each method of file
// named Add*.
func addWriters(writers map[string][]string, file *ast.File) {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || !strings.HasPrefix(fn.Name.Name, "Add") {
			continue
		}
		var params []string
		for _, field := range fn.Type.Params.List {
			for _, n := range field.Names {
				params = append(params, n.Name)
			}
		}
		writers[fn.Name.Name] = params
	}
}

// The forms of a writer family, as the suffixes of their method names.
const (
	formField    = "Field"
	formFieldKey = "FieldKey"
	formElement  = "Element"
)

// writerForm splits the name of a Builder writer into its kind and its form,
// or returns no kind for a method that is no Field, FieldKey or Element writer.
func writerForm(method string) (kind, form string) {
	for _, suffix := range []string{formFieldKey, formField, formElement} {
		if k, ok := strings.CutSuffix(strings.TrimPrefix(method, "Add"), suffix); ok {
			return k, suffix
		}
	}
	return "", ""
}

// writerParams returns the parameter names the writer of kind in form takes.
func writerParams(kind, form string) []string {
	want := map[string][]string{formField: {"name"}, formFieldKey: {"k"}, formElement: nil}[form]
	switch kind {
	case "Null":
		return want
	case "Value":
		return append(want, "v", "text")
	case "RawBytes":
		return []string{"name", "raw"}
	}
	return append(want, valueParam(kind))
}

func TestBuilderWriterFamilies(t *testing.T) {
	writers, err := builderWriters()
	noError(t, err)
	exceptions := familyExceptions()
	for method, params := range writers {
		kind, form := writerForm(method)
		if kind == "" {
			continue
		}
		if _, exempt := exceptions[kind]; !exempt {
			for _, twin := range []string{formField, formFieldKey, formElement} {
				if _, ok := writers["Add"+kind+twin]; !ok {
					t.Errorf("%s has no twin Add%s%s, want every form of its family", method, kind, twin)
				}
			}
		}
		if want := writerParams(kind, form); !slices.Equal(params, want) {
			t.Errorf("%s takes %q, want %q", method, params, want)
		}
	}
}

func TestBuilderAppendRawAndAppendRawStringCopyAsTheyAre(t *testing.T) {
	b, p := New(0), []byte(`{"k":`)
	b.AppendRaw(p)
	clear(p)
	b.AppendRawString(`"v\n"}`)
	b.AppendRaw(nil)
	if got, want := string(b.Bytes()), `{"k":"v\n"}`; got != want {
		t.Fatalf("raw appends wrote %s, want %s", got, want)
	}
}

func TestBuilderAllocs(t *testing.T) {
	b := New(0)
	raw := []byte(fixtureObject)
	values := []string{"id-1", "id-2", "id-3"}
	assertAllocs(t, 0, func() {
		b.Reset()
		b.BeginObject()
		b.AddStringField("hostname", "webserver-prod-01")
		b.AddIntField("severity", 4)
		b.AddInt64Field("i", -9007199254740993)
		b.AddUint64Field("u", math.MaxUint64)
		b.AddFloat64Field("f", 2.718281828459045)
		b.AddBoolField("b", true)
		b.AddNullField("n")
		b.AddRawJSONField("r", raw)
		b.AddRawBytesField(raw[2:8], raw)
		b.AddStringBytesField("p", raw)
		b.AddStringArrayField("items", values)
		b.AddRawMembers(raw)
		b.BeginArrayField("list")
		b.AddStringElement("x")
		b.AddStringBytesElement(raw)
		b.AddStringArrayElement(values)
		b.AddInt64Element(-7)
		b.AddIntElement(12)
		b.AddUint64Element(math.MaxUint64)
		b.AddFloat64Element(2.5)
		b.AddBoolElement(true)
		b.AddNullElement()
		b.AddRawJSONElement(raw)
		b.BeginObjectElement()
		b.EndObject()
		b.BeginArrayElement()
		b.EndArray()
		b.EndArray()
		b.BeginObjectField("o")
		b.EndObject()
		b.AddRawBytesField(raw[2:8], nil)
		b.BeginArray()
		b.EndArray()
		b.EndObject()
		b.AppendRaw(raw)
		b.AppendRawString(emptyObject)
		_, _ = b.Len(), b.Bytes()
	})
}

// opens reports whether w opens an array or an object that it does not close.
func (w writer) opens() bool {
	return w.text == "[" || w.text == "{"
}

// fuzzLevel is one open container of the reference writer.
type fuzzLevel struct {
	items    int
	isObject bool
}

// write adds w to b as the next item of l, past a space of each raw appender, which
// neither counts as an item nor hides one, and returns the text of it all.
func (l *fuzzLevel) write(b *Builder, w writer) string {
	b.AppendRaw([]byte(" "))
	b.AppendRawString(" ")
	b.AppendEscaped([]byte(" "))
	b.AppendEscapedString(" ")
	text := "    "
	if l.items > 0 {
		text += ","
	}
	if l.isObject {
		name := "k" + strconv.Itoa(l.items)
		w.field(b, name)
		text += quoted(name) + ":"
	} else {
		w.element(b)
	}
	l.items++
	return text + w.text
}

// end closes l in b and returns the closer.
func (l *fuzzLevel) end(b *Builder) byte {
	if l.isObject {
		b.EndObject()
		return '}'
	}
	b.EndArray()
	return ']'
}

// The ops of the first two writers of FuzzBuilderElements, by name.
const (
	arrayOp  = 0
	objectOp = 2
)

// addSeeds adds to f, for each of writers, the ops that write it twice in an array and
// twice in an object, with the last two writers inside each level it opens.
func addSeeds(f *testing.F, writers []writer) {
	f.Helper()
	var closer, op byte
	for range writers {
		closer++
	}
	for _, w := range writers {
		item := []byte{op}
		if w.opens() {
			item = append(item, closer-2, closer-1, closer)
		}
		f.Add(slices.Concat([]byte{arrayOp}, item, item, []byte{closer, objectOp}, item, item, []byte{closer}))
		op++
	}
}

// fuzzDocument writes one document through b and returns what a reference writer that
// counts the items of each level writes: each op picks one of writers, or one past the
// last, which closes the innermost level, as every op does halfway to MaxDepth.
func fuzzDocument(b *Builder, writers []writer, ops []byte) []byte {
	b.BeginArray()
	ref, levels := []byte("["), []fuzzLevel{{}}
	for _, op := range ops {
		top, i := &levels[len(levels)-1], int(op)%(len(writers)+1)
		switch {
		case i < len(writers) && len(levels) < MaxDepth/2:
			ref = append(ref, top.write(b, writers[i])...)
			if writers[i].opens() {
				levels = append(levels, fuzzLevel{isObject: writers[i].text == "{"})
			}
		case len(levels) > 1:
			ref = append(ref, top.end(b))
			levels = levels[:len(levels)-1]
		}
	}
	for i := range slices.Backward(levels) {
		ref = append(ref, levels[i].end(b))
	}
	return ref
}

func FuzzBuilderElements(f *testing.F) {
	array, object := openWriters()
	empty, emptyBytes := rawWriters(nil)
	values := writersOf(f, writerValues{str: "s\n\xff", i64: -1})
	forms := slices.Concat([]writer{
		array, object, empty.then("[", (*Builder).BeginArray), emptyBytes.then("{", (*Builder).BeginObject),
	}, values)
	writers := make([]writer, 0, 2*len(forms))
	for _, w := range forms {
		keyed := func(b *Builder, name string) { w.keyed(b, NewFieldKey(name)) }
		writers = append(writers, w, writer{text: w.text, field: keyed, element: w.element})
	}
	addSeeds(f, writers)
	f.Fuzz(func(t *testing.T, ops []byte) {
		b := New(1)
		b.Grow(len(ops))
		for range 2 {
			want := fuzzDocument(b, writers, ops)
			if got := b.Bytes(); !bytes.Equal(got, want) || b.Len() != len(want) {
				t.Fatalf("ops %v: Builder wrote %s (Len %d), want %s", ops, got, b.Len(), want)
			}
			strictlyRead(t, b.Bytes())
			b.Reset()
		}
	})
}

func BenchmarkBuilderAddStringField(b *testing.B) {
	benchWrite(b, `{"key1":"value1","key2":"value2","key3":"value3"}`, func(builder *Builder) {
		builder.BeginObject()
		builder.AddStringField("key1", "value1")
		builder.AddStringField("key2", "value2")
		builder.AddStringField("key3", "value3")
		builder.EndObject()
	})
}

func BenchmarkBuilderSyslogObject(b *testing.B) {
	benchWrite(b, syslogRecord(b), func(builder *Builder) {
		builder.BeginObject()
		builder.AddStringField("message", logMessage)
		builder.AddStringField("hostname", logHost)
		builder.AddIntField("severity", logSeverity)
		builder.AddIntField("facility", logFacility)
		builder.AddStringField("app_name", logApp)
		builder.AddStringField("proc_id", logProc)
		builder.AddStringField("msg_id", logMsgID)
		builder.AddIntField("version", logVersion)
		builder.AddStringField("source", logSource)
		builder.EndObject()
	})
}

// arrayObjects is how many objects BenchmarkBuilderArray writes per array.
const arrayObjects = 16

func BenchmarkBuilderArray(b *testing.B) {
	type scored struct {
		ID    int64   `json:"id"`
		Score float64 `json:"score"`
	}
	items := make([]scored, arrayObjects)
	for i := range items {
		items[i] = scored{ID: int64(i), Score: float64(i) / math.Pi}
	}
	want, err := json.Marshal(items)
	noError(b, err)
	benchWrite(b, string(want), func(builder *Builder) {
		builder.BeginArray()
		for i := range int64(arrayObjects) {
			builder.BeginObjectElement()
			builder.AddInt64Field("id", i)
			builder.AddFloat64Field("score", float64(i)/math.Pi)
			builder.EndObject()
		}
		builder.EndArray()
	})
}

func BenchmarkBuilderFields(b *testing.B) {
	values, name, raw, spliced := []string{"x", "y"}, []byte("raw"), []byte(objectA1), []byte(`{"m":0}`)
	want := `{"s":"v","p":"{\"a\":1}","m":0,"a":["x","y"],"i":-7,"i64":-9223372036854775808,` +
		`"u":18446744073709551615,"f":3.141592653589793,"b":true,"n":null,"r":{"a":1},"raw":{"a":1},"o":{},"l":[]}`
	benchWrite(b, want, func(builder *Builder) {
		builder.BeginObject()
		builder.AddStringField("s", "v")
		builder.AddStringBytesField("p", raw)
		builder.AddRawMembers(spliced)
		builder.AddStringArrayField("a", values)
		builder.AddIntField("i", -7)
		builder.AddInt64Field("i64", math.MinInt64)
		builder.AddUint64Field("u", math.MaxUint64)
		builder.AddFloat64Field("f", math.Pi)
		builder.AddBoolField("b", true)
		builder.AddNullField("n")
		builder.AddRawJSONField("r", raw)
		builder.AddRawBytesField(name, raw)
		builder.BeginObjectField("o")
		builder.EndObject()
		builder.BeginArrayField("l")
		builder.EndArray()
		builder.EndObject()
	})
}

func BenchmarkBuilderElements(b *testing.B) {
	raw, values := []byte(objectA1), []string{"x", "y"}
	want := `["s","{\"a\":1}",["x","y"],-7,-9223372036854775808,18446744073709551615,3.141592653589793,` +
		`true,null,{"a":1},{},[]]`
	benchWrite(b, want, func(builder *Builder) {
		builder.BeginArray()
		builder.AddStringElement("s")
		builder.AddStringBytesElement(raw)
		builder.AddStringArrayElement(values)
		builder.AddIntElement(-7)
		builder.AddInt64Element(math.MinInt64)
		builder.AddUint64Element(math.MaxUint64)
		builder.AddFloat64Element(math.Pi)
		builder.AddBoolElement(true)
		builder.AddNullElement()
		builder.AddRawJSONElement(raw)
		builder.BeginObjectElement()
		builder.EndObject()
		builder.BeginArrayElement()
		builder.EndArray()
		builder.EndArray()
	})
}

func BenchmarkBuilderAppendRaw(b *testing.B) {
	const head, tail = `{"r":`, "}"
	raw := []byte(objectA1)
	benchWrite(b, head+objectA1+tail, func(builder *Builder) {
		builder.Grow(len(head) + len(raw) + len(tail))
		builder.AppendRawString(head)
		builder.AppendRaw(raw)
		builder.AppendRawString(tail)
	})
}

func ExampleBuilder() {
	var b Builder
	b.BeginObject()
	b.AddStringField("message", "Hello, World!")
	b.AddIntField("severity", 2)
	b.BeginArrayField("tags")
	b.AddStringElement("auth")
	b.BeginObjectElement()
	b.AddBoolField("ok", true)
	b.EndObject()
	b.EndArray()
	b.EndObject()
	fmt.Println(string(b.Bytes()))
	// Output: {"message":"Hello, World!","severity":2,"tags":["auth",{"ok":true}]}
}

func ExampleNew() {
	b := New(0)
	b.BeginArray()
	b.AddFloat64Element(1.0 / 2)
	b.AddFloat64Element(math.MaxFloat64)
	b.AddNullElement()
	b.EndArray()
	fmt.Println(string(b.Bytes()))
	// Output: [0.5,1.7976931348623157e+308,null]
}
