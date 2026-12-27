package safety

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"time"
)

// What several devices say about a person (REQ-CUST-SAFE-008): the page has the same table (stand.spec.ts).
var standCases = []struct {
	name  string
	ticks []tick
	want  state
	heads []string
}{
	{"nobody ticked", nil, stateOpen, nil},
	{"one tick", []tick{{id: "a", state: statePresent}}, statePresent, []string{"a"}},
	{"two at once count once", []tick{{id: "a", state: statePresent}, {id: "b", state: statePresent}}, statePresent, []string{"a", "b"}},
	{"taken back by the same device", []tick{{id: "a", state: statePresent}, {id: "b", state: stateOpen, replaces: []string{"a"}}}, stateOpen, []string{"b"}},
	{"taken back, but somebody else had ticked unseen", []tick{{id: "a", state: statePresent}, {id: "b", state: statePresent}, {id: "c", state: stateOpen, replaces: []string{"a"}}}, statePresent, []string{"b", "c"}},
	{"both seen and taken back", []tick{{id: "a", state: statePresent}, {id: "b", state: statePresent}, {id: "c", state: stateOpen, replaces: []string{"a", "b"}}}, stateOpen, []string{"c"}},
	{"there goes before not here", []tick{{id: "a", state: stateNotHere}, {id: "b", state: statePresent}}, statePresent, []string{"a", "b"}},
	{"missing goes before not here", []tick{{id: "a", state: stateNotHere}, {id: "b", state: stateMissing}}, stateMissing, []string{"a", "b"}},
	{"there goes before missing", []tick{{id: "a", state: stateMissing}, {id: "b", state: statePresent}}, statePresent, []string{"a", "b"}},
	{"ticked again", []tick{{id: "a", state: statePresent}, {id: "b", state: stateOpen, replaces: []string{"a"}}, {id: "c", state: statePresent, replaces: []string{"b"}}}, statePresent, []string{"c"}},
}

func TestStand(t *testing.T) {
	t.Parallel()
	for _, c := range standCases {
		for i := range c.ticks {
			c.ticks[i].tapped = time.Unix(int64(i), 0)
		}
		got, heads := stand(c.ticks)
		var ids []string
		for _, h := range heads {
			ids = append(ids, h.id)
		}
		if got != c.want || !slices.Equal(ids, c.heads) {
			t.Errorf("%s: %v by %v, want %v by %v", c.name, got, ids, c.want, c.heads)
		}
	}
}

// The same ticks give the same answer in every order (UJ-09.E84).
func TestStand_everyOrder(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(7, 9))
	for range 300 {
		var ticks []tick
		for i := range r.IntN(8) {
			x := tick{id: strconv.Itoa(i), state: state(1 + r.IntN(4)), tapped: time.Unix(int64(r.IntN(4)), 0)}
			for j := range i {
				if r.IntN(3) == 0 {
					x.replaces = append(x.replaces, strconv.Itoa(j))
				}
			}
			ticks = append(ticks, x)
		}
		want, wantHeads := stand(ticks)
		for range 10 {
			other := slices.Clone(ticks)
			r.Shuffle(len(other), func(i, j int) { other[i], other[j] = other[j], other[i] })
			got, heads := stand(other)
			if got != want || !slices.EqualFunc(heads, wantHeads, func(a, b tick) bool { return a.id == b.id }) {
				t.Fatalf("%v and %v of the same ticks %v", got, want, ticks)
			}
		}
	}
}
