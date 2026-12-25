package dates_test

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/dates"
)

// A place of a member of the staff holds the children of its site and level; one that is gone holds nobody.
func TestPlace_At(t *testing.T) {
	for _, x := range []struct {
		place dates.Place
		want  bool
	}{{dates.Place{Site: "a", Level: "1"}, true}, {dates.Place{Site: "a"}, true}, {dates.Place{Level: "1"}, true}, {dates.Place{Site: "b", Level: "1"}, false},
		{dates.Place{Site: "a", Level: "2"}, false}, {dates.Place{Gone: "Lernwil"}, false}} {
		if x.place.At("a", "1") != x.want {
			t.Errorf("%+v: %v", x.place, !x.want)
		}
	}
}
