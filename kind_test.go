package jsonfast

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"testing"
)

func TestKindOfClassifiesEveryLeadByte(t *testing.T) {
	kinds := leadKinds()
	for n := range math.MaxUint8 + 1 {
		c := byte(n)
		if got := KindOf([]byte{c}); got != kinds[c] {
			t.Errorf("KindOf(%q) = %d, want %d", c, got, kinds[c])
		}
	}
}

func TestKindOfAllocs(t *testing.T) {
	raw := []byte(" \t{")
	assertAllocs(t, 0, func() { _ = KindOf(raw) })
}

func FuzzKindOf(f *testing.F) {
	for _, s := range []string{
		litNull, " true", "-1", `"x"`, oneArray, " \t\r\n" + objectA1, "x", "", blank, "\v{", "\u00a0{",
	} {
		f.Add([]byte(s))
	}
	kinds := leadKinds()
	f.Fuzz(func(t *testing.T, data []byte) {
		want := KindInvalid
		if trimmed := bytes.TrimLeft(data, jsonSpace); len(trimmed) > 0 {
			want = kinds[trimmed[0]]
		}
		if got, text := KindOf(data), KindOf(string(data)); got != want || text != want {
			t.Fatalf("KindOf(%q) = %d, and %d as a string, want %d by its first byte", data, got, text, want)
		}
		var v any
		if json.Unmarshal(data, &v) == nil && stdKind(v) != want {
			t.Fatalf("KindOf(%q) = %d, encoding/json decodes a %d", data, want, stdKind(v))
		}
	})
}

func BenchmarkKindOf(b *testing.B) {
	raw := []byte("  \n{\"a\":1}")
	if got := KindOf(raw); got != KindObject {
		b.Fatalf("KindOf(%q) = %v, want KindObject", raw, got)
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = KindOf(raw)
	}
}

func ExampleKindOf() {
	value, _ := FindMember(`{"id":null}`, "id")
	fmt.Println(KindOf(value) == KindNull)
	// Output: true
}
