package jsonfast

import (
	"strconv"
	"testing"
)

// distinctNames returns n names, no two equal.
func distinctNames(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = "name" + strconv.Itoa(i)
	}
	return names
}

// addAll adds every name to s and reports how many adds said the name was new.
func addAll(s *nameSet, names []string) int {
	added := 0
	for _, name := range names {
		if s.add(name) {
			added++
		}
	}
	return added
}

func TestNameSetAddsToItsMapAloneOnceItSpills(t *testing.T) {
	names := distinctNames(inlineNames + 2)
	var s nameSet
	addAll(&s, names[:inlineNames+1])
	s.inline = [inlineNames]string{}
	if !s.add(names[inlineNames+1]) || len(s.spill) != len(names) {
		t.Errorf("a set that spilled holds %d names after %d adds, want each add to touch only the map",
			len(s.spill), len(names))
	}
}

// candidateNames bounds the search of collidingNames: far more names than it
// needs for a hash that spreads them over the slots.
const candidateNames = 1 << 16

// collidingNames returns n distinct names whose probes all start at slot, or fewer when
// the search runs out.
func collidingNames(n int, slot uint64) []string {
	var out []string
	for i := 0; len(out) < n && i < candidateNames; i++ {
		if name := "n" + strconv.Itoa(i); slotOf(name) == slot {
			out = append(out, name)
		}
	}
	return out
}

// nameTableSlots is how many slots the table of a nameSet has: twice the 32
// names it holds inline.
const nameTableSlots = 64

// TestSlotOfIsFNV1aModuloTheTable reads the test vectors that FNV's authors publish.
func TestSlotOfIsFNV1aModuloTheTable(t *testing.T) {
	for name, hash := range map[string]uint64{
		"": 0xcbf29ce484222325, "a": 0xaf63dc4c8601ec8c, "foobar": 0x85944171f73967e8,
	} {
		if got, want := slotOf(name), hash%nameTableSlots; got != want {
			t.Errorf("slotOf(%q) = %d, want FNV-1a modulo %d = %d", name, got, nameTableSlots, want)
		}
	}
}

// keptMapNames is the most names a map may have held for reset to keep it.
const keptMapNames = 1 << 10

func TestNameSetResetDropsAMapPastTheNamesItKeeps(t *testing.T) {
	names := distinctNames(keptMapNames + 1)
	for _, n := range []int{keptMapNames, keptMapNames + 1} {
		var s nameSet
		addAll(&s, names[:n])
		s.reset()
		empty := s.n == 0 && s.slots == [nameSlots]uint8{} && s.inline == [inlineNames]string{} && len(s.spill) == 0
		if kept, want := s.spill != nil, n == keptMapNames; kept != want || !empty {
			t.Errorf("reset after %d names kept the map: %v, and emptied the set: %v, want %v and true",
				n, kept, empty, want)
		}
	}
}

func TestNameSetProbesPastCollisions(t *testing.T) {
	for _, slot := range []uint64{inlineNames - 1, nameTableSlots - 1} {
		names := collidingNames(inlineNames, slot)
		var s nameSet
		if got := addAll(&s, names); len(names) != inlineNames || got != inlineNames || s.spill != nil {
			t.Fatalf("%d names that hash to slot %d: %d added, spill %v, want %d, all added and no spill",
				len(names), slot, got, s.spill != nil, inlineNames)
		}
		if got := addAll(&s, names); got != 0 {
			t.Fatalf("the probe missed %d names past their colliding ones, want none", got)
		}
		// The probe runs forward through the whole table and wraps at its end.
		if next := (slot + 1) % nameTableSlots; s.slots[slot] != 1 || s.slots[next] != 2 {
			t.Fatalf("the probe filled the slots %d and %d with names %d and %d, want 1 and 2",
				slot, next, s.slots[slot], s.slots[next])
		}
	}
}

func TestOpenObjectsPopGivesBackTheRoomOfTheNamesPushMarked(t *testing.T) {
	const before, inside, unmarked = "before", "inside", "unmarked"
	var a arena
	kept := a.keep([]byte(before), len(before+inside+unmarked))
	marked := openObjects{marks: []arenaMark{}}.push(&a)
	a.keep([]byte(inside), 0)
	if marked = marked.pop(&a); len(marked.sets) != 0 || len(marked.marks) != 0 || string(a.buf) != before {
		t.Fatalf("pop left %d sets, %d marks and %q in the arena, want none, none and %q",
			len(marked.sets), len(marked.marks), a.buf, before)
	}
	open := openObjects{}.push(&a)
	name := a.keep([]byte(unmarked), 0)
	if open = open.pop(&a); len(open.sets) != 0 || open.marks != nil || string(name) != unmarked ||
		string(kept) != before {
		t.Fatalf("pop without marks left %d sets, marks %v and %q, %q, want none, nil and %q, %q",
			len(open.sets), open.marks, kept, name, before, unmarked)
	}
}

func TestPushSetTakesOverTheMapOfAClosedSet(t *testing.T) {
	names := distinctNames(inlineNames + 1)
	var inline [documentedNameSets]nameSet
	sets := pushSet(inline[:0])
	addAll(&sets[0], names)
	assertAllocs(t, 0, func() {
		sets = pushSet(sets[:0])
		if got := addAll(&sets[0], names); got != len(names) {
			t.Fatalf("the set pushed over a closed one took %d of %d names, want all", got, len(names))
		}
	})
	full := pushSet(pushSet(inline[:0]))
	if grown := pushSet(full); len(grown) != documentedNameSets+1 || grown[len(grown)-1].spill != nil {
		t.Fatalf("pushSet on %d full sets gave %d sets, the last with map %v, want %d and a new set",
			len(full), len(grown), grown[len(grown)-1].spill != nil, documentedNameSets+1)
	}
}
