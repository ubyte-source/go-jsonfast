package jsonfast

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// Literals the test files share.
const (
	emptyObject     = "{}"
	emptyArray      = "[]"
	oneArray        = "[1]"
	arrayGap        = "[1 2]"
	arrayTrail      = "[1,]"
	objectA1        = `{"a":1}`
	objectTrail     = `{"a":1,}`
	blank           = "   "
	plainText       = "plain"
	cafe            = "café"
	quotedHello     = `"hello"`
	quotedEmpty     = `""`
	loneHigh        = `"\ud800"`
	twoReplacements = "��"
	repeatedA       = `{"a":1,"a":2}`
)

// warmRuns is how many times assertAllocs runs f before it counts, which
// fills the pools and caches f touches.
const warmRuns = 4

// countRuns is how many runs assertAllocs averages.
const countRuns = 100

// repeats is how many times a test repeats what depends on chance, such as a
// pool dropping an item or the order of a map.
const repeats = 64

// Load of the concurrency tests: goroutines, and pool round trips of each.
const (
	workers    = 8
	roundTrips = 1000
)

// unicodeRepeats is how many times the Unicode string benchmarks repeat their
// phrase.
const unicodeRepeats = 8

// escapeRunPairs is how many pairs of short escapes the EscapeRun benchmarks hold
// back to back.
const escapeRunPairs = 20

// longRun is the length of a run that spans many SWAR words.
const longRun = 256

// hugeDigits is a length at which a copy of the input stands out in an
// allocation count.
const hugeDigits = 1 << 20

// replacement is U+FFFD, what an invalid byte or lone surrogate decodes to.
const replacement = "\uFFFD"

// A syslog record that the Builder benchmarks write field by field.
const (
	logMessage  = "User authentication failed for admin from 192.168.1.100 port 22 ssh2"
	logHost     = "webserver-prod-01"
	logSeverity = 4
	logFacility = 10
	logApp      = "sshd"
	logProc     = "28374"
	logMsgID    = "AUTH_FAIL"
	logVersion  = 1
	logSource   = "192.168.1.100"
)

// Radixes and sizes of the strconv calls that serve as oracles.
const (
	decimalRadix = 10
	hexRadix     = 16
	intBits      = 64
)

// validityCase is a text and whether it is one JSON value.
type validityCase struct {
	in    string
	valid bool
}

// validityCases returns texts paired with their validity; encoding/json
// agrees with every row.
func validityCases() []validityCase {
	return []validityCase{
		{emptyObject, true}, {emptyArray, true}, {` { } `, true}, {"\t\r\n[\t\r\n]\t\r\n", true},
		{`0`, true}, {`-0.5e+10`, true}, {`"s"`, true}, {litTrue, true}, {litFalse, true},
		{litNull, true}, {`{"a":1,"b":[true,false,null,{"c":"d"}],"e":{}}`, true},
		{`[1,"two",[3],{"4":5}]`, true}, {`[{"a":{}},[1],{"b":[]}]`, true}, {`[{"a":1},[[],1]]`, true},
		{`{"a" : 1 , "b" : [ 2 ] }`, true}, {repeatedA, true}, {"\"\x7f\"", true},
		{"\"\xff\xfe\"", true}, {loneHigh, true}, {`{"\udc00":"\ud800x"}`, true},
		{`"\u00e9\/\b\f\n\r\t\\\"\u0000"`, true}, {`"\u12"`, false}, {`"\u123`, false}, {`"\ud800\u12"`, false},
		{`"\ud800`, false}, {``, false}, {blank, false}, {`{`, false}, {`[`, false},
		{`}`, false}, {`]`, false}, {`[}`, false}, {`{]`, false}, {`[1}`, false},
		{`{"a":1]`, false}, {`[[]`, false}, {`[]]`, false}, {`{}{}`, false}, {`[] []`, false},
		{`1 2`, false}, {`"a" "b"`, false}, {`[1,]`, false}, {`[,1]`, false}, {`[1 2]`, false},
		{`{,}`, false}, {objectTrail, false}, {`{"a" 1}`, false}, {`{"a"}`, false},
		{`{"a":}`, false}, {`{"a":1 "b":2}`, false}, {`{1:2}`, false}, {`{a:1}`, false},
		{`{"a"::1}`, false}, {`{"a":1:2}`, false}, {`[01]`, false}, {`[1.]`, false},
		{`[.5]`, false}, {`[+1]`, false}, {`[1e]`, false}, {`[1e,5]`, false}, {`[-]`, false}, {`[tru]`, false},
		{`[truex]`, false}, {`[nul]`, false}, {`[NaN]`, false}, {`["\x"]`, false},
		{`["\u12g4"]`, false}, {`["\u00"]`, false}, {`["\`, false}, {`["abc`, false},
		{"[\"a\x01\"]", false}, {"[\"a\n\"]", false}, {"[\xff]", false}, {"\xef\xbb\xbf{}", false},
		{"{}\x00", false}, {`{"a";1}`, false}, {"[\"a\t]", false}, {"\"\t", false},
	}
}

// inlineLevels is how many nesting levels the validator holds inline.
const inlineLevels = 256

// documentedNameSets is how many name sets of open objects FlattenObject,
// IterateDocument and WalkTokens keep inline, as their documentation states.
const documentedNameSets = 2

// siblings returns an object whose one member holds n copies of object in an array,
// so a walk closes n objects but holds one at a time.
func siblings(n int, object string) []byte {
	return []byte(`{"a":[` + strings.Repeat(object+",", n-1) + object + `]}`)
}

// Sibling counts of the tests of walks that close many objects one at a time:
// someSiblings escaped names fit the first chunk of an arena, and manySiblings
// outgrow it.
const (
	someSiblings = 1 << 6
	manySiblings = 1 << 14
)

// leveled returns a text nested exactly levels deep whose level i is an
// object when objectAt(i) holds and an array otherwise.
func leveled(levels int, objectAt func(int) bool) string {
	var head, tail strings.Builder
	for i := range levels {
		if objectAt(i) {
			head.WriteString(`{"k":`)
			tail.WriteString("}")
		} else {
			head.WriteString("[")
			tail.WriteString("]")
		}
	}
	closers := []byte(tail.String())
	slices.Reverse(closers)
	return head.String() + "0" + string(closers)
}

// validityDocument is a realistic request body for the validator benchmarks.
const validityDocument = `{"jsonrpc":"2.0","id":17,"method":"tools/call","params":{"name":"search",` +
	`"arguments":{"query":"failed login for \"admin\"\nfrom 10.0.0.1","limit":50,` +
	`"filters":[{"field":"severity","op":"gte","value":4},{"field":"host","op":"eq",` +
	`"value":"fw01"}],"since":"2024-01-15T12:30:45Z","include_raw":false,"score":0.75}}}`

// utf8Cases returns texts paired with whether ValidUTF8 accepts them.
func utf8Cases() []validityCase {
	return []validityCase{
		{`{"caf\u00e9":"\ud83d\ude80 🚀"}`, true},
		{"[\"\xef\xbf\xbd\",\"\\ufffd\"]", true},
		{"[\"\\n\xef\xbf\xbd\"]", true},
		{"{\"caf\xc3\xa9\\t\":\"\\u00e9\xef\xbf\xbd\"}", true},
		{`"\udbff\udfff"`, true},
		{"\"\x7f\"", true},
		{"[\"\xff\"]", false},
		{"{\"\xff\":1}", false},
		{"\"\xf0\x9f\"", false},
		{"\"\xc0\x80\"", false},
		{"\"\xed\xa0\x80\"", false},
		{"\"\xf4\x90\x80\x80\"", false},
		{`["\ud800"]`, false},
		{`{"\udc00":1}`, false},
		{`"\ud800\u0041"`, false},
		{`"\ud800\ud800\udc00"`, false},
		{`"\udc00\ud800"`, false},
		{`["\q"]`, false},
		{`{"b":2,}`, false},
		{"\xff", false},
	}
}

// rawEqual reports whether two raw values hold the same bytes.
func rawEqual(a, b json.RawMessage) bool {
	return bytes.Equal(a, b)
}

// stdElements returns the elements encoding/json reads in data, or false when data is
// no valid array: encoding/json decodes null into a nil slice, which is no array.
func stdElements(data []byte) ([]json.RawMessage, bool) {
	var std []json.RawMessage
	null := bytes.Equal(bytes.TrimSpace(data), []byte(litNull))
	if null || !json.Valid(data) || json.Unmarshal(data, &std) != nil {
		return nil, false
	}
	return std, true
}

// errStop is a callback error that the walks must return unchanged.
var errStop = errors.New("stop")

// raceEnabled reports whether the test binary runs the race detector.
func raceEnabled() bool {
	info, _ := debug.ReadBuildInfo()
	return info != nil && slices.Contains(info.Settings, debug.BuildSetting{Key: "-race", Value: "true"})
}

// assertAllocs fails t unless f allocates want times per run, after a warm-up
// that fills pools and caches. The race detector changes allocation counts
// and drops pooled items, so under it f runs once, unchecked.
func assertAllocs(t *testing.T, want float64, f func()) {
	t.Helper()
	if raceEnabled() {
		f()
		return
	}
	for range warmRuns {
		f()
	}
	if got := testing.AllocsPerRun(countRuns, f); got != want {
		t.Errorf("allocs per run = %.0f, want %.0f", got, want)
	}
}

// Bounds of assertCost: a linear walk over costScale times the input may cost
// costMargin*costScale times as much, in time and in allocated bytes, far below the
// costScale*costScale of a quadratic walk.
const (
	costScale    = 8
	costMargin   = 3
	costTrials   = 5
	costAttempts = 3
)

// assertCost fails t unless, in one of costAttempts measures, large takes at most
// n = costMargin*scale times as long as small and allocates at most n*(b+1) bytes,
// b being small's; -race only runs both.
func assertCost(t *testing.T, small, large func(), scale int) {
	t.Helper()
	if raceEnabled() {
		small()
		large()
		return
	}
	bound := float64(costMargin * scale)
	var got string
	for range costAttempts {
		smallTime, smallBytes := costOf(small)
		largeTime, largeBytes := costOf(large)
		if largeTime <= time.Duration(bound)*smallTime && float64(largeBytes) <= bound*float64(smallBytes+1) {
			return
		}
		got = fmt.Sprintf("%v and %d bytes, against %v and %d", largeTime, largeBytes, smallTime, smallBytes)
	}
	t.Errorf("the larger run took %s, want at most %g times the smaller", got, bound)
}

// decidedSpaces is how much whitespace pads the documents of the tests whose depth
// bound decides the result, which a walk answers without reading them.
const decidedSpaces = 1 << 20

// costOf returns the least time that one of costTrials runs of f took, and the fewest
// bytes that one allocated: other work of the process only adds to both.
func costOf(f func()) (fastest time.Duration, fewest uint64) {
	var before, after runtime.MemStats
	fastest, fewest = math.MaxInt64, math.MaxUint64
	for range costTrials {
		runtime.ReadMemStats(&before)
		start := time.Now()
		f()
		elapsed := time.Since(start)
		runtime.ReadMemStats(&after)
		fastest, fewest = min(fastest, elapsed), min(fewest, after.TotalAlloc-before.TotalAlloc)
	}
	return fastest, fewest
}

// Shape of levelsDocument: the depth of the smaller document, and the bytes of the
// string body that each level holds.
const (
	costLevels = 8
	levelText  = 4 << 10
)

// levelBody returns a string body of levelText bytes that ends in an escape.
func levelBody() string {
	return strings.Repeat("x", levelText-len(`\n`)) + `\n`
}

// levelsDocument returns an object nested depth levels deep, each level a member
// "s<level>" holding a string body of levelText bytes that ends in an escape, and a
// member "n<level>" holding the next level; no two names repeat.
func levelsDocument(depth int) []byte {
	var doc strings.Builder
	for level := range depth {
		fmt.Fprintf(&doc, `{"s%d":"%s","n%d":`, level, levelBody(), level)
	}
	doc.WriteString("0")
	doc.WriteString(strings.Repeat("}", depth))
	return []byte(doc.String())
}

// repeatedName opens an object whose second member repeats the name of the first.
const repeatedName = `{"a":1,"a":1`

// tailMembers is how many members past the repeat the long documents of the
// repeated-name tests hold.
const tailMembers = 1000

// repeatedTail returns the rest of an object that repeatedName opens: n members
// with numbers, arrays, nested objects and escapes, then the closer.
func repeatedTail(n int) string {
	return strings.Repeat(`,"m":[1,{"s":"x\ny"}]`, n) + "}"
}

// benchWrite fails b unless write, on an empty Builder, writes want; then it
// times write on one Builder, reset before each run, and reports the bytes
// one run writes.
func benchWrite(b *testing.B, want string, write func(builder *Builder)) {
	b.Helper()
	builder := New(0)
	write(builder)
	if got := string(builder.Bytes()); got != want {
		b.Fatalf("wrote %s, want %s", got, want)
	}
	b.ReportAllocs()
	b.SetBytes(int64(builder.Len()))
	for b.Loop() {
		builder.Reset()
		write(builder)
	}
}

// syslogRecord returns the record the syslog benchmarks write, as
// encoding/json writes it.
func syslogRecord(tb testing.TB) string {
	tb.Helper()
	out, err := json.Marshal(struct {
		Message  string `json:"message"`
		Hostname string `json:"hostname"`
		Severity int    `json:"severity"`
		Facility int    `json:"facility"`
		AppName  string `json:"app_name"`
		ProcID   string `json:"proc_id"`
		MsgID    string `json:"msg_id"`
		Version  int    `json:"version"`
		Source   string `json:"source"`
	}{logMessage, logHost, logSeverity, logFacility, logApp, logProc, logMsgID, logVersion, logSource})
	noError(tb, err)
	return string(out)
}

// stdJSON returns v as encoding/json writes it with SetEscapeHTML(false).
func stdJSON(tb testing.TB, v any) string {
	tb.Helper()
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	noError(tb, enc.Encode(v))
	return strings.TrimSuffix(out.String(), "\n")
}

// encodingJSONForm returns the Builder's output out with U+2028 and U+2029
// escaped, the one difference from what stdJSON writes.
func encodingJSONForm(out []byte) string {
	return strings.NewReplacer("\u2028", `\u2028`, "\u2029", `\u2029`).Replace(string(out))
}

func panics(f func()) (panicked bool) {
	defer func() { panicked = recover() != nil }()
	f()
	return false
}

// tooLarge lists the sizes past what a byte slice can hold: math.MaxInt where int
// is wider than 32 bits, and none on a 32-bit target, whose int stays below them.
func tooLarge() []int {
	if math.MaxInt > math.MaxInt32 {
		return []int{math.MaxInt}
	}
	return nil
}

// noError fails tb when err is not nil.
func noError(tb testing.TB, err error) {
	tb.Helper()
	if err != nil {
		tb.Fatalf("error = %v, want nil", err)
	}
}

// is reports whether err is want itself, not a wrapper of it; the walks
// return their sentinels and callback errors bare.
func is(err, want error) bool {
	if err == nil || want == nil {
		return err == nil && want == nil
	}
	return errors.Is(err, want) && errors.Is(want, err)
}

// jsonSpace holds the four JSON whitespace bytes, the cutset of the bytes.Trim
// oracles.
const jsonSpace = " \t\r\n"

// quote is the byte that opens and closes a JSON string.
const quote = `"`

func quoted(body string) string {
	return quote + body + quote
}

// instant parses s, a time in the form time.RFC3339Nano reads.
func instant(tb testing.TB, s string) time.Time {
	tb.Helper()
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		tb.Fatalf("time.Parse(%q) = %v, want nil", s, err)
	}
	return t
}

// nest returns depth copies of open, then inner, then depth copies of shut.
func nest(open, inner, shut string, depth int) string {
	return strings.Repeat(open, depth) + inner + strings.Repeat(shut, depth)
}

// arrays returns depth empty arrays nested in one another.
func arrays(depth int) string {
	return inArrays("", depth)
}

func inArrays(inner string, depth int) string {
	return nest("[", inner, "]", depth)
}

// Sizes of the documents of tokenKinds.
const (
	kindItems       = 128      // the items of each one-kind array
	kindDigits      = 8        // the digits of a mid-length number
	kindLongDigits  = 64       // the digits of a long number
	toolResultBytes = 64 << 10 // the least size of the tool result
)

// tokenKinds returns a document of each kind of token a walk passes, one nested at
// MaxDepth, and a tool result of 64 KiB.
func tokenKinds() []struct{ name, doc string } {
	items := func(item string) string {
		return "[" + strings.Repeat(item+",", kindItems-1) + item + "]"
	}
	pairs := make([]string, kindItems)
	for i := range pairs {
		pairs[i] = `"k` + strconv.Itoa(i) + `":1`
	}
	return []struct{ name, doc string }{
		{"Arrays", arrays(kindItems)},
		{"Members", fmt.Sprintf("{%s}", strings.Join(pairs, ","))},
		{"Digits1", items("7")},
		{"Digits8", items(strings.Repeat("7", kindDigits))},
		{"Digits64", items(strings.Repeat("7", kindLongDigits))},
		{"Strings", items(`"hello world text"`)},
		{"Escapes", items(`"a\"b\\c\nd\u00e9f"`)},
		{"Literals", items("true,false,null")},
		{"Spaces", items("{\n    \"a\" :  [ 1 ,  2 ] ,\n    \"b\" :  null\n}")},
		{"AtLimit", arrays(MaxDepth)},
		{"ToolResult", toolResult()},
	}
}

// toolResult returns a JSON-RPC response of a tool call of at least 64 KiB.
func toolResult() string {
	var b strings.Builder
	b.WriteString(`{"jsonrpc":"2.0","id":42,"result":{"content":[`)
	for i := 0; b.Len() < toolResultBytes; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"type":"text","text":"line %d: host db%d \"ok\"\tlatency\u00e9 %d ms",`+
			`"meta":{"seq":%d,"ok":true,"err":null,"audience":["user","assistant"]}}`, i, i, i, i)
	}
	b.WriteString(`],"isError":false}}`)
	return b.String()
}

// aliases reports whether the bytes of s start at within[at] in memory.
func aliases[T Text](s T, within string, at int) bool {
	b := bytesOf(s)
	return len(b) > 0 && &b[0] == &bytesOf(within)[at]
}

// refusedLate returns a string token whose one invalid byte sits between two clean
// runs of longRun bytes.
func refusedLate() string {
	return quoted(strings.Repeat("a", longRun) + "\xff" + strings.Repeat("b", longRun))
}

// sameScalar reports whether got, ok is want, wantOK, and got the zero value when
// ok is false.
func sameScalar[V comparable](got V, ok bool, want V, wantOK bool) bool {
	var zero V
	return ok == wantOK && (ok && got == want || !ok && got == zero)
}

// sameView reports whether got, ok is want, wantOK, and got nil when ok is false.
func sameView(got []byte, ok bool, want []byte, wantOK bool) bool {
	return ok == wantOK && (ok && bytes.Equal(got, want) || !ok && got == nil)
}

// spillAllocs is how many allocations the map of a name set takes once its names
// pass the ones it holds inline.
const spillAllocs = 4

// capped reports whether the view v cannot grow in place.
func capped(v []byte) bool {
	return cap(v) == len(v)
}

// decoderMembers lists the names and raw values of the object in data as
// json.Decoder reads them.
func decoderMembers(data []byte) (names []string, values []json.RawMessage, err error) {
	names, values = []string{}, []json.RawMessage{}
	dec := json.NewDecoder(bytes.NewReader(data))
	if _, err = dec.Token(); err != nil {
		return nil, nil, fmt.Errorf("open: %w", err)
	}
	for dec.More() {
		var tok json.Token
		if tok, err = dec.Token(); err != nil {
			return nil, nil, fmt.Errorf("name: %w", err)
		}
		v := json.RawMessage{}
		if err = dec.Decode(&v); err != nil {
			return nil, nil, fmt.Errorf("value: %w", err)
		}
		names, values = append(names, fmt.Sprint(tok)), append(values, v)
	}
	return names, values, nil
}

// marshalDecoded returns what encoding/json decodes the marshaled s to.
func marshalDecoded(s string) (string, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return "", fmt.Errorf("marshal: %w", err)
	}
	var out string
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("unmarshal: %w", err)
	}
	return out, nil
}

// nesting returns how many arrays and objects of data, which json.Valid
// accepts, nest at the deepest point, as json.Decoder reads them.
func nesting(data []byte) (int, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	depth, deepest := 0, 0
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return deepest, nil
		}
		if err != nil {
			return 0, fmt.Errorf("token: %w", err)
		}
		switch tok {
		case json.Delim('['), json.Delim('{'):
			depth++
			deepest = max(deepest, depth)
		case json.Delim(']'), json.Delim('}'):
			depth--
		}
	}
}

// The tokens of the shallow walk grammar, read with no function of the package: a
// string token, and a number with its fraction and exponent groups.
var (
	refStringToken = regexp.MustCompile(`^"(?:[^"\\\x00-\x1f]|\\["\\/bfnrt]|\\u[0-9a-fA-F]{4})*"`)
	refNumberToken = regexp.MustCompile(`^-?(?:0|[1-9]\d*)(?P<fraction>\.\d+)?(?P<exponent>[eE][+-]?\d+)?`)
)

// refSpace returns the index of the first byte at or after data[i] that is not
// JSON whitespace.
func refSpace(data []byte, i int) int {
	for i < len(data) && strings.IndexByte(jsonSpace, data[i]) >= 0 {
		i++
	}
	return i
}

// refAt reports whether data[i] exists and is c.
func refAt(data []byte, i int, c byte) bool {
	return i < len(data) && data[i] == c
}

// refCloser returns the closer of the opener '{' or '['.
func refCloser(opener byte) byte {
	if opener == '{' {
		return '}'
	}
	return ']'
}

// refString returns the index past the string token at data[i], or -1.
func refString(data []byte, i int) int {
	if m := refStringToken.Find(data[i:]); m != nil {
		return i + len(m)
	}
	return -1
}

// refNumber returns the index past the number at data[i], or -1: a point or an
// exponent mark right after the part that may end in one starts no digit.
func refNumber(data []byte, i int) int {
	m := refNumberToken.FindSubmatchIndex(data[i:])
	if m == nil {
		return -1
	}
	end := i + m[1]
	noFraction := m[2*refNumberToken.SubexpIndex("fraction")] < 0
	noExponent := m[2*refNumberToken.SubexpIndex("exponent")] < 0
	if refAt(data, end, 'e') || refAt(data, end, 'E') {
		if noExponent {
			return -1
		}
	}
	if refAt(data, end, '.') && noFraction && noExponent {
		return -1
	}
	return end
}

// refBraced returns the index past the pair that the opener data[i] starts and
// its closer ends, counting only that pair outside strings, or -1.
func refBraced(data []byte, i int) int {
	opener, depth := data[i], 0
	closer := refCloser(opener)
	for j := i; j < len(data); {
		switch data[j] {
		case '"':
			if j = refString(data, j); j < 0 {
				return -1
			}
			continue
		case opener:
			depth++
		case closer:
			depth--
		}
		j++
		if depth == 0 {
			return j
		}
	}
	return -1
}

// refValue returns the index past the value at data[i], or -1: a string, a number
// or a literal read in full, or an array or object by refBraced.
func refValue(data []byte, i int) int {
	if i == len(data) {
		return -1
	}
	switch data[i] {
	case '"':
		return refString(data, i)
	case '{', '[':
		return refBraced(data, i)
	}
	for _, lit := range []string{litTrue, litFalse, litNull} {
		if bytes.HasPrefix(data[i:], []byte(lit)) {
			return i + len(lit)
		}
	}
	return refNumber(data, i)
}

// shallowScan reads the container that opener starts at data[i], past whitespace, by
// the grammar of the walks: visit takes each name token, nil for an element, and its
// value's span, end -1 where it fails; it returns the closer's index or an error.
func shallowScan(data []byte, i int, opener byte, visit func(key []byte, at, end int) error) (int, error) {
	closer := refCloser(opener)
	if i = refSpace(data, i); !refAt(data, i, opener) {
		return 0, ErrMalformed
	}
	if i = refSpace(data, i+1); refAt(data, i, closer) {
		return i, nil
	}
	for {
		var key []byte
		if opener == '{' {
			if key, i = shallowKey(data, i); i < 0 {
				return 0, ErrMalformed
			}
		}
		end := refValue(data, i)
		if err := visit(key, i, end); err != nil {
			return 0, err
		}
		if end < 0 {
			return 0, ErrMalformed
		}
		if i = refSpace(data, end); refAt(data, i, closer) {
			return i, nil
		}
		if !refAt(data, i, ',') {
			return 0, ErrMalformed
		}
		i = refSpace(data, i+1)
	}
}

// shallowKey reads the name token at data[i] and its colon: it returns the token and
// the index of the value, past whitespace, or -1.
func shallowKey(data []byte, i int) (key []byte, at int) {
	end := refString(data, i)
	if end < 0 {
		return nil, -1
	}
	if j := refSpace(data, end); refAt(data, j, ':') {
		return data[i:end], refSpace(data, j+1)
	}
	return nil, -1
}

// stdName decodes the name token key with encoding/json.
func stdName(t *testing.T, key []byte) string {
	t.Helper()
	var name string
	if err := json.Unmarshal(key, &name); err != nil {
		t.Fatalf("encoding/json reads the name %q with %v, want nil", key, err)
	}
	return name
}

// leadKinds maps each byte that starts a JSON value to the kind of that value.
func leadKinds() map[byte]Kind {
	kinds := map[byte]Kind{
		'n': KindNull, 't': KindBool, 'f': KindBool, '-': KindNumber,
		'"': KindString, '[': KindArray, '{': KindObject,
	}
	for c := byte('0'); c <= '9'; c++ {
		kinds[c] = KindNumber
	}
	return kinds
}

// stdKind returns the kind of v, a value encoding/json decodes into an any.
func stdKind(v any) Kind {
	switch v.(type) {
	case nil:
		return KindNull
	case bool:
		return KindBool
	case float64:
		return KindNumber
	case string:
		return KindString
	case []any:
		return KindArray
	case map[string]any:
		return KindObject
	}
	return KindInvalid
}

// opens reports whether the first byte of data past JSON whitespace is opener.
func opens(data []byte, opener byte) bool {
	trimmed := bytes.TrimLeft(data, jsonSpace)
	return len(trimmed) > 0 && trimmed[0] == opener
}

// numberOf is the number conversion of the tests: json.Number of the raw text,
// as encoding/json decodes with UseNumber.
func numberOf[T Text](raw T) any { return json.Number(raw) }

// stdValue decodes the next value of dec as encoding/json does into an any
// with UseNumber, and reports whether an object in it repeats a member name.
func stdValue(dec *json.Decoder) (v any, repeated bool, err error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, false, fmt.Errorf("token: %w", err)
	}
	switch tok {
	case json.Delim('['):
		return stdArray(dec)
	case json.Delim('{'):
		return stdObject(dec)
	}
	return tok, false, nil
}

// stdArray decodes the rest of the array stdValue opened.
func stdArray(dec *json.Decoder) (v any, repeated bool, err error) {
	a := []any{}
	for dec.More() {
		var (
			elem any
			r    bool
		)
		if elem, r, err = stdValue(dec); err != nil {
			return nil, false, err
		}
		a, repeated = append(a, elem), repeated || r
	}
	return a, repeated, stdClose(dec)
}

// stdObject decodes the rest of the object stdValue opened.
func stdObject(dec *json.Decoder) (v any, repeated bool, err error) {
	m := map[string]any{}
	for dec.More() {
		name, nameErr := dec.Token()
		if nameErr != nil {
			return nil, false, fmt.Errorf("name: %w", nameErr)
		}
		var (
			decoded any
			r       bool
		)
		if decoded, r, err = stdValue(dec); err != nil {
			return nil, false, err
		}
		_, dup := m[fmt.Sprint(name)]
		m[fmt.Sprint(name)], repeated = decoded, repeated || r || dup
	}
	return m, repeated, stdClose(dec)
}

// stdClose reads the closer of the container stdValue decodes.
func stdClose(dec *json.Decoder) error {
	if _, err := dec.Token(); err != nil {
		return fmt.Errorf("closer: %w", err)
	}
	return nil
}

// strictlyRead fails tb unless every strict reader accepts out as one JSON value:
// encoding/json with no repeated name and no string that decodes to a substitute,
// ValidUTF8, DecodeValue and, for an object, IterateMembers.
func strictlyRead(tb testing.TB, out []byte) {
	tb.Helper()
	if !strictJSON(out) {
		tb.Fatalf("encoding/json reads %q with a fault, a repeated name or a substitute, want none", out)
	}
	if !ValidUTF8(out, len(out)) {
		tb.Fatalf("ValidUTF8(%q) = false, want true", out)
	}
	if _, err := DecodeValue(out, len(out), numberOf[[]byte]); err != nil {
		tb.Fatalf("DecodeValue(%q) = %v, want nil", out, err)
	}
	if opens(out, '{') {
		if err := IterateMembers(out, func(_, _ []byte) error { return nil }); err != nil {
			tb.Fatalf("IterateMembers(%q) = %v, want nil", out, err)
		}
	}
}

// strictJSON reports whether encoding/json reads data as one value with no
// repeated member name and no string that decodes to a substitute.
func strictJSON(data []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	_, repeated, err := stdValue(dec)
	return err == nil && !repeated && jsonUTF8(data)
}

// flatStack is the goroutine stack that the tests of the iterative walks allow,
// far below what a frame per level of their documents would take.
const flatStack = 1 << 20

// seedNesting is how deep the nested seed of FuzzDecodeValue goes.
const seedNesting = 4

// documentedOpenValues is how many open containers DecodeValue and the value
// writers keep inline, as their documentation states.
const documentedOpenValues = 16

// valueDocument is the document of the DecodeValue and value writer benchmarks.
const valueDocument = `{"id":"abc","name":"switch-1","page":2,"verbose":true,"tags":["a","b"],"filter":{"site":"x"}}`

// documentedRoom is the most room a new arena chunk of a walk takes for the rest of
// its document, as the documentation states: 4 KiB.
const documentedRoom = 4 << 10

// escapedChunks is how many arena chunks the 32 escaped tokens of escapedTokens
// take in one walk: one, as their document is shorter than 4 KiB.
const escapedChunks = 1

// escapedTokens returns the 32 string tokens "k\u00a0" to "k\u00bf", nine bytes
// each and each to decode.
func escapedTokens() []string {
	tokens := make([]string, inlineNames)
	for i := range tokens {
		tokens[i] = fmt.Sprintf(`"k\u00%02x"`, 0xa0+i)
	}
	return tokens
}

// escapedArray returns the array of the escapedTokens.
func escapedArray() []byte {
	return []byte("[" + strings.Join(escapedTokens(), ",") + "]")
}

// escapedObject returns the object whose names are the escapedTokens, each
// with the value 0.
func escapedObject() []byte {
	return []byte("{" + strings.Join(escapedTokens(), ":0,") + ":0}")
}

// replacementFree reports whether no string of the valid JSON text doc holds
// invalid UTF-8 or a lone surrogate escape.
func replacementFree(doc []byte) bool {
	inString := false
	for i := 0; i < len(doc); i++ {
		c := doc[i]
		if !inString || c == '"' {
			inString = inString != (c == '"')
			continue
		}
		n, ok := 1, true
		switch {
		case c == '\\' && doc[i+1] != 'u':
			n = 2
		case c == '\\':
			n, ok = surrogateEscapeLen(doc, i)
		case c >= utf8.RuneSelf:
			r, size := utf8.DecodeRune(doc[i:])
			n, ok = size, r != utf8.RuneError || size > 1
		}
		if !ok {
			return false
		}
		i += n - 1
	}
	return true
}

// Bounds of the UTF-16 surrogate halves, the high ones first.
const (
	firstSurrogate = 0xD800
	firstLowHalf   = 0xDC00
	lastSurrogate  = 0xDFFF
)

// surrogateEscapeLen returns the length of the \u escape at doc[i], that of two
// for a surrogate pair, and false for a lone surrogate half.
func surrogateEscapeLen(doc []byte, i int) (int, bool) {
	const escape = len(`\u0000`)
	hi, err := strconv.ParseInt(string(doc[i+len(`\u`):i+escape]), hexRadix, intBits)
	switch {
	case err != nil:
		return 0, false
	case hi < firstSurrogate || hi > lastSurrogate:
		return escape, true
	case hi >= firstLowHalf || i+2*escape > len(doc) || string(doc[i+escape:i+escape+len(`\u`)]) != `\u`:
		return 0, false
	}
	lo, err := strconv.ParseInt(string(doc[i+escape+len(`\u`):i+2*escape]), hexRadix, intBits)
	return 2 * escape, err == nil && lo >= firstLowHalf && lo <= lastSurrogate
}

// jsonUTF8 reports whether encoding/json accepts data and no string of it
// decodes to U+FFFD: what ValidUTF8 reports, found independently of it.
func jsonUTF8(data []byte) bool {
	return json.Valid(data) && replacementFree(data)
}

// firstMatch returns the index of the first byte of data at or after j that
// keep rejects, or len(data).
func firstMatch(data []byte, j int, keep func(byte) bool) int {
	for j < len(data) && keep(data[j]) {
		j++
	}
	return j
}

// runInputs returns nil, plain texts of every length up to four words, and each
// of them with one byte of stops at each position. A text shares its buffer with
// the plain text that follows it, which a read past its length would take in.
func runInputs(stops string) [][]byte {
	text := strings.Repeat("abcdefgh", wordSize/2)
	out := [][]byte{nil}
	for n := range len(text) + 1 {
		out = append(out, []byte(text)[:n])
		for pos := range n * len(stops) {
			data := []byte(text)
			data[pos/len(stops)] = stops[pos%len(stops)]
			out = append(out, data[:n])
		}
	}
	return out
}

// stringWithEscapes is a string token with escapes, which stringEnd and strictEnd
// check and strictToken decodes.
const stringWithEscapes = `"line\nbreak caf\u00e9"`

// timeStringEnd times end on stringWithEscapes, which ends at its last byte.
func timeStringEnd(b *testing.B, end func(data []byte, at int) (int, bool)) {
	b.Helper()
	data := []byte(stringWithEscapes)
	if got, ok := end(data, 0); !ok || got != len(data) {
		b.Fatalf("the end of %s = %d, %v, want %d, true", data, got, ok, len(data))
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		_, _ = end(data, 0)
	}
}

// endRule is how the shared form of stringEnd and strictEnd reads a string body:
// run skips the bytes it keeps as they are, and lowest is the lowest rune it keeps.
type endRule interface {
	run(data []byte, j int) int
	lowest() rune
}

type anyRule struct{}

func (anyRule) run(data []byte, j int) int { return bodyRun(data, j) }

func (anyRule) lowest() rune { return anyBody }

type utf8Rule struct{}

func (utf8Rule) run(data []byte, j int) int { return cleanRun(data, j) }

func (utf8Rule) lowest() rune { return utf8Body }

// sharedEnd is the one generic form that could replace stringEnd and strictEnd.
func sharedEnd[R endRule](data []byte, j int) (int, bool) {
	var rule R
	for {
		j = rule.run(data, j)
		switch {
		case uint(j) >= uint(len(data)):
			return 0, false
		case data[j] == '"':
			return j + 1, true
		}
		if shortEscape(data, j) != 0 {
			j += shortEscapeLen
			continue
		}
		var ok bool
		if j, ok = runeEnd(data, j, rule.lowest()); !ok {
			return 0, false
		}
	}
}

// Name counts IterateMembers documents: the names it holds inline; manyNames is
// well past them.
const (
	documentedInlineNames = 32
	manyNames             = 100
)

// manyMembers returns an object of n members named k0, k1, ... whose last
// name repeats the name at index dup when dup is not negative.
func manyMembers(n, dup int) string {
	var sb strings.Builder
	sb.WriteByte('{')
	for i := range n {
		if i > 0 {
			sb.WriteByte(',')
		}
		name := i
		if i == n-1 && dup >= 0 {
			name = dup
		}
		sb.WriteString(`"k`)
		sb.WriteString(strconv.Itoa(name))
		sb.WriteString(`":`)
		sb.WriteString(strconv.Itoa(i))
	}
	sb.WriteByte('}')
	return sb.String()
}

// escapedRepeat is an object whose second name, escaped, repeats the first.
const escapedRepeat = `{"a":1,"\u0061":2}`

// fixtureObject is a small log record for the scan benchmarks.
const fixtureObject = `{"facility":23,"severity":3,"hostname":"FW01","app_name":"utm",` +
	`"source":"10.0.0.1","message":"test"}`

// writerValues are the values that writersOf writes.
type writerValues struct {
	str string
	ts  time.Time
	i64 int64
	u64 uint64
	f64 float64
}

// writer is the text of one value and the writers of its kind: under a name, under a
// FieldKey and as an element.
type writer struct {
	text    string
	field   func(b *Builder, name string)
	keyed   func(b *Builder, k FieldKey)
	element func(b *Builder)
}

// formsOf returns the writer that hands v to the three writers of its kind.
func formsOf[V any](text string, v V,
	field func(b *Builder, name string, v V), keyed func(b *Builder, k FieldKey, v V), element func(b *Builder, v V),
) writer {
	return writer{
		text:    text,
		field:   func(b *Builder, name string) { field(b, name, v) },
		keyed:   func(b *Builder, k FieldKey) { keyed(b, k, v) },
		element: func(b *Builder) { element(b, v) },
	}
}

// valueForms is formsOf for the value writers, which hand a type of no kind of theirs
// to fmt.Sprint.
func valueForms(text string, v any) writer {
	sprint := func(other any) (string, bool) { return fmt.Sprint(other), true }
	return formsOf(text, v,
		func(b *Builder, name string, v any) { b.AddValueField(name, v, sprint) },
		func(b *Builder, k FieldKey, v any) { b.AddValueFieldKey(k, v, sprint) },
		func(b *Builder, v any) { b.AddValueElement(v, sprint) })
}

// then returns w followed by next, which writes text.
func (w writer) then(text string, next func(b *Builder)) writer {
	return writer{
		text:    w.text + text,
		field:   func(b *Builder, name string) { w.field(b, name); next(b) },
		keyed:   func(b *Builder, k FieldKey) { w.keyed(b, k); next(b) },
		element: func(b *Builder) { w.element(b); next(b) },
	}
}

// openWriters returns the writers that open an array and an object.
func openWriters() (array, object writer) {
	return writer{"[", (*Builder).BeginArrayField, (*Builder).BeginArrayFieldKey, (*Builder).BeginArrayElement},
		writer{"{", (*Builder).BeginObjectField, (*Builder).BeginObjectFieldKey, (*Builder).BeginObjectElement}
}

// rawWriters returns the writers of raw as it is; the second takes the name as it is
// too, the body of a string.
func rawWriters(raw []byte) (escaped, asItIs writer) {
	escaped = formsOf(string(raw), raw,
		(*Builder).AddRawJSONField, (*Builder).AddRawJSONFieldKey, (*Builder).AddRawJSONElement)
	asItIs = escaped
	asItIs.field = func(b *Builder, name string) { b.AddRawBytesField([]byte(EscapeString(name)), raw) }
	return escaped, asItIs
}

// writersOf returns the writers of every kind with the values of v, an empty string as
// nil bytes too, each with the text encoding/json gives its value, or null for a float
// that has none.
func writersOf(tb testing.TB, v writerValues) []writer {
	tb.Helper()
	text := func(value any) string { return stdJSON(tb, value) }
	str, flag, float := string([]rune(v.str)), v.i64 < 0, litNull
	array, object := openWriters()
	rawJSON, rawBytes := rawWriters([]byte(` ["a"]`))
	empty, emptyBytes := rawWriters(nil)
	if !math.IsNaN(v.f64) && !math.IsInf(v.f64, 0) {
		float = text(v.f64)
	}
	return []writer{
		formsOf(text(str), v.str, (*Builder).AddStringField, (*Builder).AddStringFieldKey, (*Builder).AddStringElement),
		formsOf(text(str), append([]byte(nil), v.str...),
			(*Builder).AddStringBytesField, (*Builder).AddStringBytesFieldKey, (*Builder).AddStringBytesElement),
		formsOf(text([]string{str, "", str}), []string{v.str, "", v.str},
			(*Builder).AddStringArrayField, (*Builder).AddStringArrayFieldKey, (*Builder).AddStringArrayElement),
		formsOf(emptyArray, nil,
			(*Builder).AddStringArrayField, (*Builder).AddStringArrayFieldKey, (*Builder).AddStringArrayElement),
		formsOf(text(int(v.i64)), int(v.i64),
			(*Builder).AddIntField, (*Builder).AddIntFieldKey, (*Builder).AddIntElement),
		formsOf(text(v.i64), v.i64, (*Builder).AddInt64Field, (*Builder).AddInt64FieldKey, (*Builder).AddInt64Element),
		formsOf(text(v.u64), v.u64,
			(*Builder).AddUint64Field, (*Builder).AddUint64FieldKey, (*Builder).AddUint64Element),
		formsOf(float, v.f64, (*Builder).AddFloat64Field, (*Builder).AddFloat64FieldKey, (*Builder).AddFloat64Element),
		formsOf(text(flag), flag, (*Builder).AddBoolField, (*Builder).AddBoolFieldKey, (*Builder).AddBoolElement),
		{litNull, (*Builder).AddNullField, (*Builder).AddNullFieldKey, (*Builder).AddNullElement},
		rawJSON, rawBytes,
		formsOf(quoted(v.ts.UTC().Format(time.RFC3339Nano)), v.ts,
			(*Builder).AddTimeRFC3339Field, (*Builder).AddTimeRFC3339FieldKey, (*Builder).AddTimeRFC3339Element),
		formsOf(quoted(v.ts.Format(time.RFC3339Nano)), v.ts, (*Builder).AddTimeRFC3339OffsetField,
			(*Builder).AddTimeRFC3339OffsetFieldKey, (*Builder).AddTimeRFC3339OffsetElement),
		valueForms(text(str), v.str), valueForms(text(flag), flag), valueForms(text(int(v.i64)), int(v.i64)),
		valueForms(text(v.i64), v.i64), valueForms(text(v.u64), v.u64), valueForms(float, v.f64),
		valueForms(litNull, nil),
		valueForms(text(map[string]any{str: []any{str, 1}}), map[string]any{v.str: []any{v.str, int8(1)}}),
		array.then("]", (*Builder).EndArray), object.then("}", (*Builder).EndObject),
		empty.then(quotedHello, func(b *Builder) { b.AppendRaw([]byte(quotedHello)) }),
		emptyBytes.then(quotedHello, func(b *Builder) { b.AppendRawString(quotedHello) }),
	}
}

// checkWriters fails t unless each of writers writes its text twice in a zero Builder,
// with a comma between, as a field named name, under the key of name and as an
// element, and the strict readers accept an object of it.
func checkWriters(t *testing.T, name string, writers []writer) {
	t.Helper()
	key, prefix := NewFieldKey(name), stdJSON(t, string([]rune(name)))+":"
	for _, w := range writers {
		var named, keyed, elements Builder
		for range 2 {
			w.field(&named, name)
			w.keyed(&keyed, key)
			w.element(&elements)
		}
		for _, form := range []struct {
			b    *Builder
			item string
		}{{&named, prefix + w.text}, {&keyed, prefix + w.text}, {&elements, w.text}} {
			if got, want := encodingJSONForm(form.b.Bytes()), form.item+","+form.item; got != want {
				t.Errorf("a writer of %s wrote %s, want %s", w.text, got, want)
			}
		}
		strictlyRead(t, Build(func(b *Builder) { b.BeginObject(); w.keyed(b, key); b.EndObject() }))
	}
}

// TestMain runs the tests in a zone west of UTC, so a time read in the local zone where
// UTC is due shows in every test.
func TestMain(m *testing.M) {
	time.Local = time.FixedZone("", -int(time.Hour/time.Second))
	m.Run()
}
