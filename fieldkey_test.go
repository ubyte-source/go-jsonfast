package jsonfast

import (
	"fmt"
	"math"
	"testing"
	"time"
)

func FuzzNewFieldKey(f *testing.F) {
	for _, name := range []string{"", plainText, "a\"\\\t\u2028\xff"} {
		f.Add(name, name, int64(math.MinInt64), uint64(math.MaxUint64), math.Pi, uint32(math.MaxUint32))
	}
	f.Fuzz(func(t *testing.T, name, str string, i64 int64, u64 uint64, f64 float64, sec uint32) {
		wholeMinutes := time.FixedZone("", 60*(int(sec%1000)-500))
		values := writerValues{str: str, ts: time.Unix(int64(sec), 0).In(wholeMinutes), i64: i64, u64: u64, f64: f64}
		checkWriters(t, name, writersOf(t, values))
	})
}

func TestFieldKeyZeroValuePanicsInEveryWriter(t *testing.T) {
	for _, w := range writersOf(t, writerValues{}) {
		b := New(0)
		for _, position := range []string{"first", "after a field"} {
			if !panics(func() { w.keyed(b, FieldKey{}) }) {
				t.Errorf("a writer of %s took the zero FieldKey %s, want a panic", w.text, position)
			}
			b.AddNullField("a")
		}
	}
}

func TestFieldKeyAllocs(t *testing.T) {
	b := New(0)
	k := NewFieldKey("k")
	ts := instant(t, "2024-01-15T12:30:45.123456789Z")
	values := []string{"a", "b"}
	raw := []byte(fixtureObject)
	value := map[string]any{plainText: []any{true, nil}}
	assertAllocs(t, 0, func() {
		b.Reset()
		b.BeginObject()
		b.AddStringFieldKey(k, "v")
		b.AddStringBytesFieldKey(k, raw)
		b.AddValueFieldKey(k, value, nil)
		b.AddStringArrayFieldKey(k, values)
		b.AddRawJSONFieldKey(k, raw)
		b.AddBoolFieldKey(k, true)
		b.AddNullFieldKey(k)
		b.AddIntFieldKey(k, math.MaxInt)
		b.AddInt64FieldKey(k, math.MinInt64)
		b.AddUint64FieldKey(k, math.MaxUint64)
		b.AddFloat64FieldKey(k, math.Pi)
		b.AddTimeRFC3339FieldKey(k, ts)
		b.AddTimeRFC3339OffsetFieldKey(k, ts)
		b.BeginObjectFieldKey(k)
		b.EndObject()
		b.BeginArrayFieldKey(k)
		b.EndArray()
		b.EndObject()
	})
	var key FieldKey
	assertAllocs(t, 1, func() { key = NewFieldKey("name") })
	assertAllocs(t, 2, func() { key = NewFieldKey("na\"me") })
	b.Reset()
	b.AddNullFieldKey(key)
	if got, want := string(b.Bytes()), `"na\"me":null`; got != want {
		t.Fatalf("the key of na\"me wrote %s, want %s", got, want)
	}
}

func BenchmarkFieldKeySyslogObject(b *testing.B) {
	message, hostname, severity := NewFieldKey("message"), NewFieldKey("hostname"), NewFieldKey("severity")
	facility, appName, procID := NewFieldKey("facility"), NewFieldKey("app_name"), NewFieldKey("proc_id")
	msgID, version, source := NewFieldKey("msg_id"), NewFieldKey("version"), NewFieldKey("source")
	benchWrite(b, syslogRecord(b), func(builder *Builder) {
		builder.BeginObject()
		builder.AddStringFieldKey(message, logMessage)
		builder.AddStringFieldKey(hostname, logHost)
		builder.AddIntFieldKey(severity, logSeverity)
		builder.AddIntFieldKey(facility, logFacility)
		builder.AddStringFieldKey(appName, logApp)
		builder.AddStringFieldKey(procID, logProc)
		builder.AddStringFieldKey(msgID, logMsgID)
		builder.AddIntFieldKey(version, logVersion)
		builder.AddStringFieldKey(source, logSource)
		builder.EndObject()
	})
}

func BenchmarkFieldKeyFields(b *testing.B) {
	strKey, strs, num, num64 := NewFieldKey("s"), NewFieldKey("a"), NewFieldKey("i"), NewFieldKey("i64")
	unsigned, float, flag, null := NewFieldKey("u"), NewFieldKey("f"), NewFieldKey("b"), NewFieldKey("n")
	rawKey, utc, offset := NewFieldKey("r"), NewFieldKey("t"), NewFieldKey("z")
	objectKey, list, bytesKey, valueKey := NewFieldKey("o"), NewFieldKey("l"), NewFieldKey("p"), NewFieldKey("v")
	ts := instant(b, "2024-01-15T13:30:45.123456789+01:00")
	values, raw, value := []string{"x", "y"}, []byte(objectA1), any([]any{"x", true})
	want := `{"s":"v","p":"{\"a\":1}","v":["x",true],"a":["x","y"],"i":-7,"i64":-9223372036854775808,` +
		`"u":18446744073709551615,"f":3.141592653589793,"b":true,"n":null,"r":{"a":1},` +
		`"t":"2024-01-15T12:30:45.123456789Z","z":"2024-01-15T13:30:45.123456789+01:00","o":{},"l":[]}`
	benchWrite(b, want, func(builder *Builder) {
		builder.BeginObject()
		builder.AddStringFieldKey(strKey, "v")
		builder.AddStringBytesFieldKey(bytesKey, raw)
		builder.AddValueFieldKey(valueKey, value, nil)
		builder.AddStringArrayFieldKey(strs, values)
		builder.AddIntFieldKey(num, -7)
		builder.AddInt64FieldKey(num64, math.MinInt64)
		builder.AddUint64FieldKey(unsigned, math.MaxUint64)
		builder.AddFloat64FieldKey(float, math.Pi)
		builder.AddBoolFieldKey(flag, true)
		builder.AddNullFieldKey(null)
		builder.AddRawJSONFieldKey(rawKey, raw)
		builder.AddTimeRFC3339FieldKey(utc, ts)
		builder.AddTimeRFC3339OffsetFieldKey(offset, ts)
		builder.BeginObjectFieldKey(objectKey)
		builder.EndObject()
		builder.BeginArrayFieldKey(list)
		builder.EndArray()
		builder.EndObject()
	})
}

func ExampleNewFieldKey() {
	keyLevel := NewFieldKey("level")
	b := New(0)
	b.BeginObject()
	b.AddStringField("msg", "up")
	b.AddIntFieldKey(keyLevel, 2)
	b.EndObject()
	fmt.Println(string(b.Bytes()))
	// Output: {"msg":"up","level":2}
}
