package bus_test

import (
	"encoding/json"
	"flag"
	"math/rand/v2"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/command"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
)

// opened is what the form of the office sends when it is opened on a day and saved as it is: the week that holds on the day, from that day on. It
// is weekOn and openOn of the page (frontend/src/app/features/bus/rider-form.ts) in Go: the oracle saves what this function says, and the page's
// own tests compare theirs with it on the cases of formCases.
func opened(weeks []*busv1.RideWeek, day time.Time) *busv1.SetStudentRidesRequest {
	req := &busv1.SetStudentRidesRequest{FromDay: command.WireDay(day)}
	for _, w := range weeks {
		if !date(w.FromDay).After(day) && !date(w.LastDay).Before(day) {
			req.Rides = w.Rides
			if !w.Open {
				req.LastDay = w.LastDay
			}
		}
	}
	return req
}

const formCases = "../../../../frontend/src/app/features/bus/rider-form.cases.json"

var writeCases = flag.Bool("bus.cases", false, "write the cases of the page's form anew")

type formWeek struct {
	From  string            `json:"from"`
	Last  string            `json:"last"`
	Open  bool              `json:"open"`
	Stops map[string]string `json:"stops"` // "1-2": the stop on Monday home
}

type formCase struct {
	Weeks []formWeek        `json:"weeks"`
	Day   string            `json:"day"`
	Last  string            `json:"last"` // of the form; "" for none
	Stops map[string]string `json:"stops"`
}

// The page's form opens every case as the oracle does.
func TestForm_opensAsThePageDoes(t *testing.T) {
	rnd, first := rand.New(rand.NewPCG(6, 8)), time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	var want []formCase
	for range 40 {
		var c formCase
		var weeks []*busv1.RideWeek
		from := first.AddDate(0, 0, rnd.IntN(5))
		for n := rnd.IntN(4); n >= 0; n-- {
			last := from.AddDate(0, 0, rnd.IntN(20))
			w := formWeek{From: command.ISO(from), Last: command.ISO(last), Open: n == 0 && rnd.IntN(2) == 0, Stops: map[string]string{}}
			x := &busv1.RideWeek{FromDay: command.WireDay(from), LastDay: command.WireDay(last), Open: w.Open}
			for _, at := range []string{"1-1", "1-2", "3-1", "5-2"} {
				if rnd.IntN(3) > 0 {
					stop := []string{"a", "b"}[rnd.IntN(2)]
					w.Stops[at] = stop
					x.Rides = append(x.Rides, &busv1.StudentRide{Weekday: int32(at[0] - '0'), Direction: busv1.BusDirection(at[2] - '0'), StopId: stop})
				}
			}
			c.Weeks, weeks = append(c.Weeks, w), append(weeks, x)
			from = last.AddDate(0, 0, 1+rnd.IntN(2)*rnd.IntN(5))
		}
		day := first.AddDate(0, 0, rnd.IntN(50))
		req := opened(weeks, day)
		c.Day, c.Stops = command.ISO(day), map[string]string{}
		if req.LastDay != nil {
			c.Last = command.ISO(date(req.LastDay))
		}
		for _, r := range req.Rides {
			c.Stops[string(rune('0'+r.Weekday))+"-"+string(rune('0'+r.Direction))] = r.StopId
		}
		want = append(want, c)
	}
	if *writeCases {
		out, err := json.MarshalIndent(want, "", "  ")
		if err == nil {
			err = os.WriteFile(formCases, append(out, '\n'), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(formCases)
	if err != nil {
		t.Fatal(err)
	}
	var got []formCase
	if err := json.Unmarshal(raw, &got); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("the cases of the page are not those of the oracle (go test ./internal/domain/bus -run Form -bus.cases writes them): %v", err)
	}
}
