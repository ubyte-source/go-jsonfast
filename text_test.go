package jsonfast

import (
	"encoding/json"
	"slices"
	"testing"
)

// callerText is a string type of a caller.
type callerText string

func TestBytesOfAndStringOfReadEveryShapeInPlace(t *testing.T) {
	doc := "shared text"
	data := slices.Grow([]byte(doc), longRun)
	for _, tc := range []struct {
		shape string
		bytes []byte
		text  string
		first *byte
	}{
		{"string", bytesOf(doc), stringOf(doc), &bytesOf(doc)[0]},
		{"named string", bytesOf(callerText(doc)), stringOf(callerText(doc)), &bytesOf(doc)[0]},
		{"[]byte", bytesOf(data), stringOf(data), &data[0]},
		{"json.RawMessage", bytesOf(json.RawMessage(data)), stringOf(json.RawMessage(data)), &data[0]},
	} {
		if string(tc.bytes) != doc || &tc.bytes[0] != tc.first || !capped(tc.bytes) {
			t.Errorf("bytesOf(%s) = %q (cap %d), want the input itself, capped", tc.shape, tc.bytes, cap(tc.bytes))
		}
		if tc.text != doc || &bytesOf(tc.text)[0] != tc.first {
			t.Errorf("stringOf(%s) = %q, want the input itself", tc.shape, tc.text)
		}
	}
}
