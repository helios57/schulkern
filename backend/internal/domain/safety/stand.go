package safety

import (
	"slices"
	"strings"
	"time"

	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

// What holds of a person at the assembly point follows from all ticks about her (REQ-CUST-SAFE-008): this is the one place that says how. The page has the
// same rule for the ticks that wait on the device (frontend features/safety/stand.ts, with the same table of cases).

type state = safetyv1.EvacuationState

const (
	statePresent = safetyv1.EvacuationState_EVACUATION_STATE_PRESENT
	stateMissing = safetyv1.EvacuationState_EVACUATION_STATE_MISSING
	stateNotHere = safetyv1.EvacuationState_EVACUATION_STATE_NOT_HERE
	stateOpen    = safetyv1.EvacuationState_EVACUATION_STATE_OPEN
)

// tick is a stored tick.
type tick struct {
	id               string
	state            state
	by               string
	userID           string
	tapped, received time.Time
	late             bool
	replaces         []string
}

func sortTicks(list []tick) {
	slices.SortFunc(list, func(a, b tick) int {
		if c := a.tapped.Compare(b.tapped); c != 0 {
			return c
		}
		return strings.Compare(a.id, b.id)
	})
}

// stand is what the ticks say together, whatever order they arrived in: those that no other one has replaced count, and where they differ PRESENT goes
// before MISSING, that before NOT_HERE, and that before OPEN. So a tap takes back only what its device had seen, and nobody undoes somebody else's tick
// without knowing it. heads are the ones that count, in the order of the taps.
func stand(list []tick) (state, []tick) {
	replaced := map[string]bool{}
	for _, t := range list {
		for _, id := range t.replaces {
			if id != t.id {
				replaced[id] = true
			}
		}
	}
	out := stateOpen
	var heads []tick
	for _, t := range list {
		if !replaced[t.id] {
			heads = append(heads, t)
			out = min(out, t.state)
		}
	}
	sortTicks(heads)
	return out, heads
}

// since are the ticks that count: tapped at or after the instant from which an alarm counts, and arrived before its end. before are those of the drill
// before an emergency, which are a hint; what arrived after the end is neither (sight).
func since(list []tick, from time.Time) (counting, before []tick) {
	for _, t := range list {
		switch {
		case t.late:
		case t.tapped.Before(from):
			before = append(before, t)
		default:
			counting = append(counting, t)
		}
	}
	return counting, before
}

// sight is what the ticks that arrived after the end say together: that she was seen at the assembly point, or was reported as not here; nil for nothing,
// also when the one that said it was taken back. A tick of the drill before an emergency says nothing about the emergency.
func sight(list []tick, from time.Time) *tick {
	var late []tick
	for _, t := range list {
		if t.late && !t.tapped.Before(from) {
			late = append(late, t)
		}
	}
	said, heads := stand(late)
	if said != statePresent && said != stateNotHere {
		return nil
	}
	i := slices.IndexFunc(heads, func(t tick) bool { return t.state == said })
	return &heads[i]
}
