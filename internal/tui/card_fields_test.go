package tui

import (
	"slices"
	"testing"
)

func TestARowOfChipsKeepsWhatIsTypedInIt(t *testing.T) {
	const slot = 2
	for name, tt := range map[string]struct {
		at      int
		value   string
		refused string
		did     []string
		values  []string
		then    int
	}{
		"a new value, in the slot":                {at: slot, value: "c", did: []string{"store c"}, values: []string{"a", "b", "c"}, then: 3},
		"one that can't be stored":                {at: slot, value: "c", refused: "store c", did: []string{"store c"}, values: []string{"a", "b"}, then: slot},
		"nothing, in the slot":                    {at: slot, values: []string{"a", "b"}, then: slot},
		"one there already, in the slot":          {at: slot, value: "a", values: []string{"a", "b"}, then: slot},
		"a value changed":                         {at: 0, value: "c", did: []string{"store c", "remove a"}, values: []string{"c", "b"}},
		"one changed, the new one not stored":     {at: 0, value: "c", refused: "store c", did: []string{"store c"}, values: []string{"a", "b"}},
		"one changed, the old one not removed":    {at: 0, value: "c", refused: "remove a", did: []string{"store c", "remove a"}, values: []string{"c", "a", "b"}},
		"one emptied, on to the slot":             {at: 0, did: []string{"remove a"}, values: []string{"b"}, then: 1},
		"one emptied that can't be removed":       {at: 0, refused: "remove a", did: []string{"remove a"}, values: []string{"a", "b"}},
		"one made another's, which folds into it": {at: 0, value: "b", did: []string{"remove a"}, values: []string{"b"}, then: 1},
		"one left as it was":                      {at: 1, value: "b", values: []string{"a", "b"}, then: 1},
	} {
		t.Run(name, func(t *testing.T) {
			var did []string
			do := func(what string) func(string) bool {
				return func(value string) bool {
					did = append(did, what+" "+value)
					return did[len(did)-1] != tt.refused
				}
			}
			given := []string{"a", "b"}
			r := chipRow{values: given, at: tt.at}
			r.keep(tt.value, do("store"), do("remove"))
			if !slices.Equal(did, tt.did) || !slices.Equal(r.values, tt.values) || r.at != tt.then {
				t.Errorf("it did %q, holding %q at %d; want %q, %q at %d", did, r.values, r.at, tt.did, tt.values, tt.then)
			}
			if !slices.Equal(given, []string{"a", "b"}) {
				t.Errorf("the values given became %q, which an earlier model shares", given)
			}
		})
	}
}

func TestARowOfChipsIsWalkedFromEndToSlot(t *testing.T) {
	r := chipRow{values: []string{"a", "b"}}
	r.toSlot()
	var on []string
	for _, by := range []int{+1, -1, -1, -1, +1, +1} {
		r.move(by)
		on = append(on, r.value())
	}
	if want := []string{"", "b", "a", "a", "b", ""}; !slices.Equal(on, want) || !r.onSlot() {
		t.Errorf("it went by %q, want %q, the slot last", on, want)
	}
}
