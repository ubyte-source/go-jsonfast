package jsonfast

import (
	"bytes"
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

// isPlainSpec states the plain bytes by their range.
func isPlainSpec(c byte) bool {
	return c >= '\x20' && c <= '\x7f' && c != '\x22' && c != '\x5c'
}

// isBodySpec states the body bytes by their range.
func isBodySpec(c byte) bool {
	return c >= '\x20' && c != '\x22' && c != '\x5c'
}

func TestPlainByteAndBodyByteClassifyEveryByte(t *testing.T) {
	for n := range math.MaxUint8 + 1 {
		c := byte(n)
		if got, want := plainByte(c), isPlainSpec(c); got != want {
			t.Errorf("plainByte(%#02x) = %v, want %v", c, got, want)
		}
		if got, want := bodyByte(c), isBodySpec(c); got != want {
			t.Errorf("bodyByte(%#02x) = %v, want %v", c, got, want)
		}
	}
}

func TestFirstLaneOfAMaskIsItsFirstRejectedByte(t *testing.T) {
	masks := []struct {
		mask func(uint64) uint64
		keep func(byte) bool
		name string
	}{{plainMask, isPlainSpec, "plainMask"}, {bodyMask, isBodySpec, "bodyMask"}}
	for _, lanes := range [][2]int{
		{0, 1}, {2, wordSize - 3}, {wordSize/2 - 1, wordSize / 2}, {wordSize - 2, wordSize - 1}, {0, wordSize - 1},
	} {
		for n := range math.MaxUint16 + 1 {
			buf := []byte("aaaaaaaa")
			buf[lanes[0]], buf[lanes[1]] = byte(n), byte(n>>8)
			w := binary.LittleEndian.Uint64(buf)
			for _, m := range masks {
				want := firstMatch(buf, 0, m.keep)
				if got := m.mask(w); (got == 0) != (want == wordSize) || got != 0 && firstLane(got) != want {
					t.Fatalf("%s(%q) = %#x, want the first flag in lane %d of %d", m.name, buf, got, want, wordSize)
				}
			}
		}
	}
}

func TestPlainRunAndBodyRunStopAtTheFirstByteTheyReject(t *testing.T) {
	for _, data := range runInputs("\x00\x1f\"\\\x80\xff") {
		for start := 0; start <= len(data); start++ {
			plainBefore := start == 0 || isPlainSpec(data[start-1])
			if got, want := plainRun(data, start), firstMatch(data, start, isPlainSpec); plainBefore && got != want {
				t.Fatalf("plainRun(%q, %d) = %d, want %d", data, start, got, want)
			}
			if got, want := bodyRun(data, start), firstMatch(data, start, isBodySpec); got != want {
				t.Fatalf("bodyRun(%q, %d) = %d, want %d", data, start, got, want)
			}
		}
	}
}

// runRule is what the shared form of plainRun and bodyRun asks of the bytes
// it keeps: a test of one word and a test of one byte.
type runRule interface {
	word(w uint64) bool
	single(c byte) bool
}

type plainRule struct{}

func (plainRule) word(w uint64) bool { return plainMask(w) == 0 }

func (plainRule) single(c byte) bool { return plainByte(c) }

type bodyRule struct{}

func (bodyRule) word(w uint64) bool { return bodyMask(w) == 0 }

func (bodyRule) single(c byte) bool { return bodyByte(c) }

// sharedRun is the one generic form that could replace plainRun and bodyRun.
func sharedRun[R runRule](data []byte, j int) int {
	var rule R
	for range (len(data) - j) / wordSize {
		if !rule.word(load64(data, j)) {
			break
		}
		j += wordSize
	}
	for j < len(data) && rule.single(data[j]) {
		j++
	}
	return j
}

// runUnits is how many copies of its unit a run benchmark scans.
const runUnits = 32

// benchmarkRun times run over runUnits copies of unit and a closing quote.
func benchmarkRun(b *testing.B, unit string, run func(data []byte, j int) int) {
	b.Helper()
	data := []byte(strings.Repeat(unit, runUnits) + quote)
	if got, want := run(data, 0), bytes.IndexByte(data, '"'); got != want {
		b.Fatalf("the run over %q stopped at %d, want the quote at %d", unit, got, want)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		_ = run(data, 0)
	}
}

func BenchmarkPlainRun(b *testing.B) {
	benchmarkRun(b, "abcdefgh", plainRun)
}

func BenchmarkPlainRunSharedForm(b *testing.B) {
	benchmarkRun(b, "abcdefgh", sharedRun[plainRule])
}

func BenchmarkBodyRun(b *testing.B) {
	benchmarkRun(b, "abcdéfgh", bodyRun)
}

func BenchmarkBodyRunSharedForm(b *testing.B) {
	benchmarkRun(b, "abcdéfgh", sharedRun[bodyRule])
}
