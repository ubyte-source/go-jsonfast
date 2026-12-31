package jsonfast

import (
	"bytes"
	"encoding/json"
	"math"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
)

// Each run is longer than a word, so a skip of a word at a time meets it too.
func TestSkipWSSkipsExactlyTheFourWhitespaceBytes(t *testing.T) {
	for n := range math.MaxUint8 + 1 {
		c := byte(n)
		data := bytes.Repeat([]byte{c}, wordSize+2)
		want := 1
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			want = len(data)
		}
		if got := skipWS(data, 1); got != want {
			t.Errorf("skipWS(%q, 1) = %d, want %d", data, got, want)
		}
	}
}

func TestTrimWSReturnsAViewWithoutAllocating(t *testing.T) {
	data := " {} "
	if got := TrimWS(data); !aliases(got, data, 1) {
		t.Errorf("TrimWS(%q) = %q, want a view of its input", data, got)
	}
	assertAllocs(t, 0, func() { _ = TrimWS(data) })
}

func FuzzSkipWS(f *testing.F) {
	for _, s := range []string{
		"", blank, plainText, "  x", "\t\n\r ", " \t\r\n{} \n", "\n a b\t", plainText + "\r", "\v x \f",
	} {
		f.Add([]byte(s), 0)
		f.Add([]byte(s), 1)
	}
	f.Add([]byte(nil), 0)
	f.Fuzz(func(t *testing.T, data []byte, i int) {
		i = min(max(i, 0), len(data))
		if got, want := skipWS(data, i), len(data)-len(bytes.TrimLeft(data[i:], jsonSpace)); got != want {
			t.Fatalf("skipWS(%q, %d) = %d, want %d", data, i, got, want)
		}
		want := bytes.Trim(data[i:], jsonSpace)
		if got := TrimWS(data[i:]); (got == nil) != (data == nil) || !bytes.Equal(got, want) || !capped(got) {
			t.Fatalf("TrimWS(%q) = %#v (cap %d), want %#v capped", data[i:], got, cap(got), want)
		}
		if got := TrimWS(string(data[i:])); got != string(want) {
			t.Fatalf("TrimWS(%q) = %q, want %q", data[i:], got, want)
		}
	})
}

func TestSkipValueAtReadsEightBytesAStep(t *testing.T) {
	const half = 32 << 10
	plain := quoted(strings.Repeat("s", half))
	decode := func() { _, _ = DecodeStringView(plain) }
	for _, doc := range []string{quoted(strings.Repeat("s", 2*half)), "[" + strings.Repeat("1,", half) + "1]"} {
		data := []byte(doc)
		assertCost(t, decode, func() { _, _ = skipValueAt(data, 0) }, 1)
	}
}

func FuzzSkipValueAt(f *testing.F) {
	for _, s := range []string{
		quotedHello, `"\q"`, objectA1, `[1,{"b":2}]`, `[{]`, litTrue, litFalse, litNull, `truex`, `false,next`, " 7 x",
		`123`, `-42`, `00`, `01`, `0.5`, `-1.5e3`, `1.5e10`, `1E+5`, `2e-3`, `12345678:`, "", blank, `x`, `}`,
		`tru`, `fals`, `nul`, `tree`, `NaN`, `-`, `--1`, `+1`, `.25`, `1.`, `0.e1`, `2e`, `1.5e`, `1e+`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		data = slices.Clip(data)
		end, ok := skipValueAt(data, 0)
		if want := refValue(data, refSpace(data, 0)); ok != (want >= 0) || end != max(want, 0) {
			t.Fatalf("skipValueAt(%q) = %d, %v; the shallow grammar ends the value at %d", data, end, ok, want)
		}
		if want := len(bytes.TrimRight(data, jsonSpace)); json.Valid(data) && (!ok || end != want) {
			t.Fatalf("skipValueAt(%q) = %d, %v, want %d, true", data, end, ok, want)
		}
	})
}

func BenchmarkTrimWS(b *testing.B) {
	data := []byte(" \t\r\n" + objectA1 + "\n\t\r ")
	if got := TrimWS(data); string(got) != objectA1 {
		b.Fatalf("TrimWS(%q) = %q, want %q", data, got, objectA1)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		_ = TrimWS(data)
	}
}

// BenchmarkTrimWSBytesTrim trims the input of BenchmarkTrimWS with bytes.Trim and
// the four JSON whitespace bytes, which TrimWS stands in for.
func BenchmarkTrimWSBytesTrim(b *testing.B) {
	data := []byte(" \t\r\n" + objectA1 + "\n\t\r ")
	if got := bytes.Trim(data, jsonSpace); string(got) != objectA1 {
		b.Fatalf("bytes.Trim(%q) = %q, want %q", data, got, objectA1)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		_ = bytes.Trim(data, jsonSpace)
	}
}

func BenchmarkSkipValueAt(b *testing.B) {
	data := []byte(`  {"k":[1,2,{"x":"y \" z"}],"n":-12.5e3,"t":true,"s":"tail"}`)
	if end, ok := skipValueAt(data, 0); end != len(data) || !ok {
		b.Fatalf("skipValueAt(%s, 0) = %d, %v, want %d, true", data, end, ok, len(data))
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		_, _ = skipValueAt(data, 0)
	}
}

func FuzzSkipStringAt(f *testing.F) {
	long := strings.Repeat("s", longRun)
	for _, s := range []string{
		quotedHello, quotedEmpty, `"a"bc`, `"aaaaaaaa"bbbbbbb`, `"a\\b"`, `"he\"llo"`, `"\b\f\n\r\t\/\\\""`,
		`"\u00e9\u00E9"`, `"\uD800"`, `"\udc00x"`, "\"\xff\x7f\"", quoted(`ab\"` + long), quoted(long + `\n`),
		quoted(`\\\\\\\\` + long + `\t` + long), "", plainText, `a"bc`, `"x`, "\"c\x01\"", `"a\t` + long + "\x05\"",
		`"\`, `"` + long + `\`, `"\q"`, `"\x41"`, `"\u12"`, `"\u123`, `"\u0041`, `"\u12g4"`, `"\U0041"`, `"\ud800\u12"`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		data = slices.Clip(data)
		end, ok := skipStringAt(data, 0)
		if want := refString(data, 0); ok != (want >= 0) || end != max(want, 0) {
			t.Fatalf("skipStringAt(%q) = %d, %v; the string grammar ends the token at %d", data, end, ok, want)
		}
		if ok && !json.Valid(data[:end]) {
			t.Fatalf("skipStringAt(%q) = %d, which ends %q, want the end of a JSON string", data, end, data[:end])
		}
	})
}

func BenchmarkSkipStringAt(b *testing.B) {
	data := []byte(`"escaped \" and long tail abcdefghijklmnopqrstuvwxyz0123456789"`)
	if end, ok := skipStringAt(data, 0); end != len(data) || !ok {
		b.Fatalf("skipStringAt(%s, 0) = %d, %v, want %d, true", data, end, ok, len(data))
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		_, _ = skipStringAt(data, 0)
	}
}

func BenchmarkStringEnd(b *testing.B) {
	timeStringEnd(b, func(data []byte, at int) (int, bool) {
		return stringEnd(data, at+1)
	})
}

func BenchmarkStringEndGenericForm(b *testing.B) {
	timeStringEnd(b, func(data []byte, at int) (int, bool) {
		return sharedEnd[anyRule](data, at+1)
	})
}

func TestSkipBracedCountsAnyNestingOnAFlatStack(t *testing.T) {
	doc := []byte(arrays(1 << 18))
	defer debug.SetMaxStack(debug.SetMaxStack(flatStack))
	if end, ok := skipBraced(doc, 0); end != len(doc) || !ok {
		t.Errorf("skipBraced of 2^18 nested arrays = %d, %v, want %d, true", end, ok, len(doc))
	}
}

func FuzzSkipBraced(f *testing.F) {
	long := strings.Repeat("n", longRun)
	for _, s := range []string{
		`{"a":"b"}`, `{"nested":{"x":1}}`, `[1,2,3]`, `[[1],[[2]]]!`, `[[1][2]]`, `[[1,2,3,4,5,6,7,8]]`,
		`{"s":"with\"quote}"}`, `[{"]":1}]`, `{"a":[}`, `[{]`, `{[}]`, `{"` + long + `":{"x":[1,2]}}`,
		`{"` + long + `":[1]`, `{unclosed`, `{`, `{"key":"unterminated`, `[1,"\q"]`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) == 0 || (data[0] != '{' && data[0] != '[') {
			return
		}
		end, ok := skipBraced(data, 0)
		if want := refBraced(data, 0); ok != (want >= 0) || end != max(want, 0) {
			t.Fatalf("skipBraced(%q) = %d, %v; counting only its own pair ends it at %d", data, end, ok, want)
		}
		if want := len(bytes.TrimRight(data, jsonSpace)); json.Valid(data) && (!ok || end != want) {
			t.Fatalf("skipBraced(%q) = %d, %v, want %d, true", data, end, ok, want)
		}
	})
}

func TestBracedRunStopsAtTheFirstQuoteOpenerOrCloser(t *testing.T) {
	keep := func(c byte) bool { return c != '"' && c != '{' && c != '}' }
	for _, data := range runInputs(`"{}[\ ~`) {
		for start := 0; start <= len(data); start++ {
			if got, want := bracedRun(data, start, '{'), firstMatch(data, start, keep); got != want {
				t.Fatalf("bracedRun(%q, %d) = %d, want %d", data, start, got, want)
			}
		}
	}
}

func BenchmarkSkipBraced(b *testing.B) {
	data := []byte(`{"facility":23,"tags":["a","b"],"nested":{"x":{"y":"z \" }"}},"end":true}`)
	if end, ok := skipBraced(data, 0); end != len(data) || !ok {
		b.Fatalf("skipBraced(%s, 0) = %d, %v, want %d, true", data, end, ok, len(data))
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		_, _ = skipBraced(data, 0)
	}
}
