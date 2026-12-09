package catalog_test

import (
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-15.S24 (Go side): saving an epoch whose enrolment window has not opened queues the job that
// tells students and guardians when it does, once per epoch and opening instant; an open window needs none.
func TestSaveEpoch_queuesTheOpening(t *testing.T) {
	s := newSite(t)
	epoch3 := s.list()[2]
	jobs := func(id string) int {
		return s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1 AND idempotency_key LIKE $2`, catalog.JobEnrolmentOpen,
			catalog.JobEnrolmentOpen+":"+id+":%")
	}
	if jobs(epoch3.GetId()) != 0 {
		t.Fatal("the seed's Epoch 3 lies in the past of the fixture instant: no job")
	}
	for range 2 {
		if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: epoch3.GetId(), Dates: epoch3.GetDates()}); err != nil {
			t.Fatal(err)
		}
		if n := jobs(epoch3.GetId()); n != 1 {
			t.Fatalf("%d jobs for Epoch 3", n)
		}
	}
	// Epoch 2's window opened on 2026-09-28: nothing to queue.
	epoch2 := s.list()[1]
	if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: epoch2.GetId(), Dates: epoch2.GetDates()}); err != nil {
		t.Fatal(err)
	}
	if n := jobs(epoch2.GetId()); n != 0 {
		t.Fatalf("%d jobs for the open Epoch 2", n)
	}
}

func TestOpenPayload(t *testing.T) {
	opens := time.Unix(1_790_000_000, 0)
	good := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), "e1")
	good = protowire.AppendVarint(protowire.AppendTag(good, 2, protowire.VarintType), uint64(opens.Unix()))
	withExtra := protowire.AppendVarint(protowire.AppendTag(good, 7, protowire.VarintType), 1)
	for name, c := range map[string]struct {
		b  []byte
		ok bool
	}{
		"good":             {good, true},
		"an unknown field": {withExtra, true},
		"empty":            {nil, false},
		"no opening":       {protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), "e1"), false},
		"a broken tag":     {[]byte{0xff}, false},
		"a broken string":  {[]byte{0x0a, 0x09, 'x'}, false},
		"a broken number":  {[]byte{0x10, 0xff}, false},
		"a broken extra":   {append(append([]byte{}, good...), 0x38, 0xff), false},
	} {
		id, got, ok := catalog.OpenPayload(c.b)
		if ok != c.ok || (ok && (id != "e1" || !got.Equal(opens))) {
			t.Errorf("%s: %q %v %v", name, id, got, ok)
		}
	}
}
