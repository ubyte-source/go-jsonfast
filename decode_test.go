package jsonfast

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
)

// lineAB is the decoding of the token "a\nb".
const lineAB = "a\nb"

// stringTokens returns string tokens with every escape, the surrogate and UTF-8
// replacement rules and runs of many words, and texts malformed in every way.
func stringTokens() []string {
	long, controls := strings.Repeat("x", longRun), make([]string, ' ')
	for c := range controls {
		controls[c] = string([]byte{'"', byte(c), '"'})
	}
	return append([]string{
		quotedEmpty, quotedHello, `"a\"b"`, `"a\\b"`, `"a\/b"`, `"\b\f\n\r\t"`, `"\u0041"`, `"\u00e9\u00E9"`,
		`"\u4e2d"`, `"\ud83d\ude80"`, `"\uD83D\uDE80"`, `"\ufffd"`, quoted(replacement), "\"\\n\xef\xbf\xbd\"",
		`"\u0000"`, `"\u0001\u0002"`, "\"\x7f\"", loneHigh, `"\udc00"`, `"\udbff\udfff"`, `"\ud800A"`,
		`"\ud800\u0041"`, `"\ud800\ud800\udc00"`, `"\udc00\ud800"`, "\"\\ud800\xf0\x90\x80\x80\"",
		"\"\xff\"", "\"\x80\\n\"", "\"\xf0\x9f\"", "\"\xc0\x80\"", "\"\xed\xa0\x80\"", "\"\xf4\x90\x80\x80\"",
		"\"caf\xc3\xa9 \xff\\n\"", "\"\\t日本語 café\xff🚀\\n\"", `"\ud800xudc00"`, `"\ud800!udc00"`,
		quoted(long + `\t`), quoted(`\n` + long + `\"` + long),
		`"\u12"`, `"\u123`, `"\ud800\u12"`, "", quote, `"abc`, `abc"`, `!abc"`, "123", litNull, ` "a"`, `"a" `, `"a"b"`,
		`"\n"x`, "\"a\x01b\"", "\"a\nb\"", "\"\\n\x1f\"", "\"\\n日\x1f\"", `"\"`, `"a\"`, `"abc\`, `"\x41"`,
		`"\'"`, `"\U0041"`, `"\u"`, `"\u004"`, `"\u004g"`, `"\uGGGG"`, `"\ud800\u"`, `"\ud800\udc0"`, `"\ud800\`,
		`"\ud800`, `"\ud800\xdc00"`,
	}, controls...)
}

func TestDecodeStringViewAliasesOnlyCleanInput(t *testing.T) {
	type token string
	const clean = `"plain ascii and café ©"`
	if got, ok := DecodeStringView(token(clean)); !ok || !aliases(string(got), clean, 1) {
		t.Errorf("DecodeStringView(%s) = %q, %v, want a substring of the input", clean, got, ok)
	}
	for _, tc := range []struct {
		raw, want string
		view      bool
	}{{clean, "plain ascii and café ©", true}, {`"a\nb"`, lineAB, false}} {
		raw := json.RawMessage(tc.raw)
		got, ok := DecodeStringView(raw)
		if !ok || string(got) != tc.want || !capped(got) || (&got[0] == &raw[1]) != tc.view {
			t.Errorf("DecodeStringView of the bytes %s = %q (cap %d), %v, want %q capped, a view of them: %v",
				tc.raw, got, cap(got), ok, tc.want, tc.view)
		}
	}
}

func TestDecodeStringAllocs(t *testing.T) {
	clean := `"a clean string that needs nothing"`
	cleanBytes := []byte(clean)
	escaped := []byte(`"line one\nline two \u00e9"`)
	escapedString := string(escaped)
	assertAllocs(t, 0, func() { _, _ = DecodeString(clean) })
	assertAllocs(t, 0, func() { _, _ = DecodeStringView(cleanBytes) })
	assertAllocs(t, 1, func() { _, _ = DecodeString(cleanBytes) })
	assertAllocs(t, 1, func() { _, _ = DecodeString(escaped) })
	assertAllocs(t, 1, func() { _, _ = DecodeString(escapedString) })
	assertAllocs(t, 1, func() { _, _ = DecodeStringView(escaped) })
	long := []byte(`"\n` + strings.Repeat("a", documentedRoom) + `"`)
	assertAllocs(t, 1, func() { _, _ = DecodeString(long) })
}

// unmarshalString decodes raw with encoding/json when raw is exactly one
// string token.
func unmarshalString(raw []byte) (string, bool) {
	var s string
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' || json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

// checkString fails tb unless decode gives what encoding/json decodes the token raw to.
func checkString[T Text](tb testing.TB, raw string, decode func() (T, bool)) {
	tb.Helper()
	got, ok := decode()
	if want, wantOK := unmarshalString([]byte(raw)); ok != wantOK || string(got) != want {
		tb.Fatalf("decoding %q gave %q, %v, want %q, %v", raw, got, ok, want, wantOK)
	}
}

func FuzzDecodeString(f *testing.F) {
	for _, raw := range stringTokens() {
		f.Add([]byte(raw))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		raw := string(data)
		checkString(t, raw, func() (string, bool) { return DecodeString(raw) })
		checkString(t, raw, func() (string, bool) { return DecodeString(data) })
		checkString(t, raw, func() (string, bool) { return DecodeStringView(raw) })
		checkString(t, raw, func() ([]byte, bool) { return DecodeStringView(data) })
	})
}

// stringBenchmarks returns the tokens the string benchmarks decode; UnicodeEscapes
// holds the phrase of Unicode as an encoder with ASCII-only output writes it, and
// EscapeRun short escapes back to back.
func stringBenchmarks() []struct{ name, raw string } {
	return []struct{ name, raw string }{
		{"Clean", `"The quick brown fox jumps over the lazy dog near the river"`},
		{"Escaped", `"The quick brown fox\njumps over the \"lazy\" dog near the \u00e9"`},
		{"Unicode", quoted(`\n` + strings.Repeat("日本語テスト café ", unicodeRepeats))},
		{"UnicodeEscapes", quoted(strings.Repeat(`\u65e5\u672c\u8a9e\u30c6\u30b9\u30c8 caf\u00e9 `, unicodeRepeats))},
		{"EscapeRun", quoted(strings.Repeat(`\n\"`, escapeRunPairs))},
	}
}

func BenchmarkDecodeStringView(b *testing.B) {
	for _, bc := range stringBenchmarks() {
		raw := []byte(bc.raw)
		checkString(b, bc.raw, func() ([]byte, bool) { return DecodeStringView(raw) })
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(raw)))
			for b.Loop() {
				_, _ = DecodeStringView(raw)
			}
		})
	}
}

func BenchmarkDecodeString(b *testing.B) {
	for _, bc := range stringBenchmarks() {
		checkString(b, bc.raw, func() (string, bool) { return DecodeString(bc.raw) })
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(bc.raw)))
			for b.Loop() {
				_, _ = DecodeString(bc.raw)
			}
		})
	}
}

func ExampleDecodeStringView() {
	name, _ := DecodeStringView(`"caf\u00e9"`)
	plain, _ := DecodeStringView([]byte(`"plain"`))
	fmt.Println(name, string(plain))
	// Output: café plain
}

func TestArenaTokenAtReportsTheOutcome(t *testing.T) {
	for _, tc := range []struct {
		data  string
		value string
		rest  string
		st    strStatus
	}{
		{`"plain"x`, plainText, "x", strView},
		{`"café"]`, cafe, "]", strView},
		{`"café"`, cafe, "", strView},
		{`"caf\u00e9",`, cafe, ",", strDecoded},
		{"\"\\n\xef\xbf\xbd\"", "\n\uFFFD", "", strDecoded},
		{"\"a\xffb\"]", "a\uFFFDb", "]", strDecoded},
		{"\"\xf0\x9f\"", twoReplacements, "", strDecoded},
		{`"a\qb"`, "", `"a\qb"`, strMalformed},
		{"\"a\x01\"", "", "\"a\x01\"", strMalformed},
		{`"\n` + "\x01\"", "", `"\n` + "\x01\"", strMalformed},
		{`"\nab`, "", `"\nab`, strMalformed},
		{`x"a"`, "", `x"a"`, strMalformed},
		{``, "", "", strMalformed},
	} {
		var a arena
		value, end, st := tokenAt(&a, []byte(tc.data), 0, len(tc.data), anyBody)
		if st != tc.st || tc.data[end:] != tc.rest || string(value) != tc.value || (value == nil) != (tc.value == "") {
			t.Errorf("tokenAt(%q, 0) = %q (nil: %v), %d, %d, want %q before %q, %d, and nil for none",
				tc.data, value, value == nil, end, st, tc.value, tc.rest, tc.st)
		}
	}
}

func TestArenaTokenAtSizesTheFirstChunkToTheRestUpToTheRoom(t *testing.T) {
	token := `"a\nb"`
	for _, rest := range []int{len(token), documentedRoom - 1, documentedRoom, documentedRoom + 1, 2 * documentedRoom} {
		data := []byte("[" + token + strings.Repeat(" ", rest-len(token)))
		var a arena
		value, end, ok := a.strictToken(data, 1)
		want := min(rest, documentedRoom)
		if string(value) != lineAB || end != 1+len(token) || !ok || cap(a.buf) != want {
			t.Errorf("strictToken with %d bytes left = %q, %d, %v in a chunk of %d, want %q, %d, true in one of %d",
				rest, value, end, ok, cap(a.buf), lineAB, 1+len(token), want)
		}
	}
}

func TestArenaTokenAtMovesAStringThatOutgrowsItsRoom(t *testing.T) {
	long := strings.Repeat("x", longRun)
	for _, tc := range []struct{ body, want string }{
		{`\t` + long, "\t" + long}, {long + `\t`, long + "\t"}, {long + `\u00e9`, long + "é"},
	} {
		var a arena
		firstToken := []byte(`"a\nb"`)
		first, _, _ := tokenAt(&a, firstToken, 0, len(firstToken), anyBody)
		data := []byte(quoted(tc.body))
		value, end, st := tokenAt(&a, data, 0, 1, anyBody)
		if string(value) != tc.want || end != len(data) || cap(a.buf) != len(tc.want) {
			t.Fatalf("a token past the room = %q, %d, %d in a chunk of %d, want %q, %d moved to one of %d",
				value, end, st, cap(a.buf), tc.want, len(data), len(tc.want))
		}
		for _, tail := range []string{"", strings.Repeat("x", 2*cap(a.buf))} {
			chunk := cap(a.buf)
			value, _, st = tokenAt(&a, []byte(quoted(`\n`+tail)), 0, 1, anyBody)
			if string(value) != "\n"+tail || cap(a.buf) != 2*chunk {
				t.Fatalf("a token past a chunk of %d = %q, %d in a chunk of %d, want a doubled chunk",
					chunk, value, st, cap(a.buf))
			}
		}
		if string(first) != lineAB {
			t.Fatalf("moving a later string rewrote the first to %q, want %q", first, lineAB)
		}
	}
}

func TestArenaTokenAtFillsTheRoomItHas(t *testing.T) {
	const body = "\n123"
	room := make([]byte, len(body))
	fit := arena{buf: room[:0]}
	if value, _, _ := tokenAt(&fit, []byte(`"\n123"`), 0, len(body), anyBody); string(value) != body ||
		string(room) != body || cap(fit.buf) != len(body) {
		t.Fatalf("a token that fills its room = %q in a chunk of %d, want %q in the chunk of %d it had",
			value, cap(fit.buf), body, len(body))
	}
}

func TestArenaRewindGivesBackOnlyWhatFollowsTheMark(t *testing.T) {
	var a arena
	kept := a.keep([]byte(lineAB), 2*len(lineAB))
	same := a.mark()
	a.keep([]byte(lineAB), 0)
	a.rewind(same)
	if len(a.buf) != len(lineAB) || cap(a.buf) != 2*len(lineAB) {
		t.Fatalf("rewind in the marked chunk left %d of %d bytes, want %d of %d",
			len(a.buf), cap(a.buf), len(lineAB), 2*len(lineAB))
	}
	later := a.mark()
	a.keep([]byte(plainText+plainText), 0)
	capacity := cap(a.buf)
	a.rewind(later)
	if len(a.buf) != 0 || cap(a.buf) != capacity || capacity == later.capacity || string(kept) != lineAB {
		t.Fatalf("rewind past a later chunk left %d of %d bytes and %q, want 0 of a new chunk of %d and %q",
			len(a.buf), cap(a.buf), kept, capacity, lineAB)
	}
}

func TestArenaStrictTokenStopsAtTheFirstRuneWithNoCodePoint(t *testing.T) {
	tail := strings.Repeat(`\n`, longRun)
	refused := []string{quoted(`\n` + "\xff" + tail), quoted(`\n\ud800` + tail), quoted(`\n\udc00\ud800` + tail)}
	for _, raw := range refused {
		var a arena
		if value, end, ok := a.strictToken([]byte(raw), 0); ok || value != nil || end != 0 || len(a.buf) != 0 {
			t.Errorf("strictToken(%.12q) = %q, %d, %v and carved %d bytes, want nil, 0, false and none",
				raw, value, end, ok, len(a.buf))
		}
		value, end, st := tokenAt(&a, []byte(raw), 0, len(raw), anyBody)
		if st != strDecoded || end != len(raw) || !strings.HasSuffix(string(value), strings.Repeat("\n", longRun)) {
			t.Errorf("tokenAt(%.12q, anyBody) = %d bytes, %d, %d, want the whole token, %d, decoded",
				raw, len(value), end, st, len(raw))
		}
	}
}

func TestShortEscapeDecodesEveryLetter(t *testing.T) {
	letters := map[byte]byte{'"': '"', '\\': '\\', '/': '/', 'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t'}
	for n := range math.MaxUint8 + 1 {
		c := byte(n)
		want, ok := letters[c]
		if got := unescapeByte(c); got != want || (got != 0) != ok {
			t.Errorf("unescapeByte(%q) = %q, want %q", c, got, want)
		}
		escape := []byte{'\\', c}
		if got := shortEscape(escape, 0); got != want {
			t.Errorf("shortEscape(\\%c) = %q, want %q", c, got, want)
		}
		if r, size := runeAt(escape, 0); r != malformedRune || size != 1 {
			t.Errorf("runeAt(\\%c) = %q, %d, want malformedRune, 1: no \\u escape is two bytes long", c, r, size)
		}
	}
}

func TestHex4MatchesStrconv(t *testing.T) {
	for lane := range hexEscapeDigits - 1 {
		for n := range math.MaxUint16 + 1 {
			in := []byte("0aF9")
			in[lane], in[lane+1] = byte(n), byte(n>>byteBits)
			// A leading zero makes strconv refuse a sign, which is no hex digit.
			want, err := strconv.ParseInt("0"+string(in), hexRadix, intBits)
			if got, ok := hex4(in); !sameScalar(int64(got), ok, want, err == nil) {
				t.Fatalf("hex4(%q) = %#x, %v; strconv = %#x, %v", in, got, ok, want, err)
			}
		}
	}
}

// benchHex4 times read on the digits of the escape of the euro sign.
func benchHex4(b *testing.B, read func(in []byte) (rune, bool)) {
	b.Helper()
	in := []byte("20aC")
	if got, ok := read(in); got != '€' || !ok {
		b.Fatalf("read(%q) = %#x, %v, want %#x, true", in, got, ok, '€')
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(in)))
	for b.Loop() {
		_, _ = read(in)
	}
}

func BenchmarkHex4(b *testing.B) {
	benchHex4(b, hex4)
}

// BenchmarkHex4HexDecode reads the digits of BenchmarkHex4 with hex.Decode, which hex4
// stands in for.
func BenchmarkHex4HexDecode(b *testing.B) {
	benchHex4(b, func(in []byte) (rune, bool) {
		var unit [hexEscapeDigits / 2]byte
		_, err := hex.Decode(unit[:], in)
		return rune(binary.BigEndian.Uint16(unit[:])), err == nil
	})
}

func TestEqualStringSettlesADifferentFirstByteAtOnce(t *testing.T) {
	const compares = 1 << 10
	run := func(size int) func() {
		raw := quoted(strings.Repeat("s", size))
		return func() {
			for range compares {
				if EqualString(raw, "tenant") || EqualString(raw, "host") {
					t.Fatalf("EqualString of %d s and tenant or host = true, want false", size)
				}
			}
		}
	}
	assertCost(t, run(wordSize), run(levelText), 1)
}

func TestEqualStringAllocs(t *testing.T) {
	raw := []byte(`"caf\u00e9 \ud83d\ude80 and a long clean tail 日本語"`)
	assertAllocs(t, 0, func() { _ = EqualString(raw, "café 🚀 and a long clean tail 日本語") })
}

func FuzzEqualString(f *testing.F) {
	for _, raw := range stringTokens() {
		f.Add([]byte(raw), replacement)
	}
	long := strings.Repeat("abcdefgh", wordSize/2)
	for _, tc := range []struct{ raw, s string }{
		{"\"\xff\"", "\xff"}, {loneHigh, "\xed\xa0\x80"}, {"\"a\xffb\"", "a\xffb"}, {"\"a\x01\"", "a\x01"},
		{`xab"`, "ab"}, {`!ab"`, "ab"}, {`x`, ""}, {`"ab`, "ab"}, {`"xy`, "xyz"}, {`"a\qb"`, "aqb"},
		{`"\n"`, "\t"}, {`"\u00e9"`, "e"}, {`"café"`, "cafe"}, {`"\plain"`, replacement + plainText},
		{`"a\nbcdefgh"`, `a\nbcdefgh`}, {quoted(long[:len(long)-1] + `\u0068`), long}, {quoted(long) + " ", long},
		{quoted(long), long[:len(long)-1] + "X"}, {quoted("X" + long[1:]), long}, {quoted(long + "a"), long},
		{quoted(long[:len(long)/2] + quote + long[len(long)/2:]), long},
	} {
		f.Add([]byte(tc.raw), tc.s)
	}
	f.Fuzz(func(t *testing.T, raw []byte, s string) {
		decoded, ok := unmarshalString(raw)
		prefix := decoded[:max(len(decoded)-1, 0)]
		for _, other := range []string{
			s, decoded, prefix, decoded + "!", "?" + decoded, decoded + "\x00", decoded + quote,
		} {
			want := ok && other == decoded
			got, ofString := EqualString(raw, other), EqualString(string(raw), other)
			if got != want || ofString != want {
				t.Fatalf("EqualString(%q, %q) = %v, %v of a string, want %v: encoding/json decodes %q, %v",
					raw, other, got, ofString, want, decoded, ok)
			}
		}
	})
}

func BenchmarkEqualString(b *testing.B) {
	for _, bc := range stringBenchmarks() {
		raw := []byte(bc.raw)
		decoded, ok := unmarshalString(raw)
		if !ok || !EqualString(raw, decoded) {
			b.Fatalf("EqualString(%s, %q) = false for the encoding/json decoding, want true", raw, decoded)
		}
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(raw)))
			for b.Loop() {
				_ = EqualString(raw, decoded)
			}
		})
	}
}

func ExampleEqualString() {
	fmt.Println(EqualString(`"\u0041BC"`, "ABC"), EqualString(`"ABC"`, "abc"))
	// Output: true false
}

func TestMatchedPrefixStopsPastTheRunThatDiffers(t *testing.T) {
	for _, tc := range []struct {
		token, s, rest string
		equal          bool
	}{
		{`"abcdefgh12345678"`, "w", quote, false},
		{`"abcdefgh12345678\n"`, "w", `\n"`, false},
		{`"cd"`, "cd", quote, true},
		{`"c\nd"`, "c\n", quote, false},
		{`"c\nd"`, "c\nd", quote, true},
		{`"cd`, "cd", "", false},
		{"\"g\x01\"", "g", "\x01\"", false},
		{`"cc\nd"`, "ccx", `d"`, false},
		{`"e\qf"`, "e", `\qf"`, false},
		{"\"e\xfff\"", "e", `f"`, false},
		{`"\ud83d\ude00"`, "\U0001F600", quote, true},
		{`"\ud83d\ude00"`, "\U0001F601", quote, false},
	} {
		want := len(tc.token) - len(tc.rest)
		if stop, equal := matchedPrefix([]byte(tc.token), 1, []byte(tc.s)); stop != want || equal != tc.equal {
			t.Errorf("matchedPrefix(%q, %q) = %d, %t, want %d, %t (matchName scans a name once)",
				tc.token, tc.s, stop, equal, want, tc.equal)
		}
	}
}
