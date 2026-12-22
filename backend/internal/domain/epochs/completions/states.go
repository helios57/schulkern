package completions

import (
	"time"

	"google.golang.org/protobuf/proto"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The six statuses of a completion sheet as the table keeps them (slice 2F.9; REQ-CUST-ACAD-018). A sheet that waits for the
// coach's removal is REMOVAL_REQUESTED: the module counts as open until the coach acts.
const (
	CompletedUpgrade = "COMPLETED_UPGRADE"
	Attended         = "ATTENDED"
	WorkMissing      = "WORK_MISSING"
	RemovalRequested = "REMOVAL_REQUESTED"
)

// maxUpgrades is the most upgrades one sheet holds, a limit against a runaway client and not a rule of the school.
const maxUpgrades = 50

var statusNames = map[epochsv1.CompletionStatus]string{
	epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED:         Completed,
	epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED_UPGRADE: CompletedUpgrade,
	epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED:     NotCompleted,
	epochsv1.CompletionStatus_COMPLETION_STATUS_ATTENDED:          Attended,
	epochsv1.CompletionStatus_COMPLETION_STATUS_WORK_MISSING:      WorkMissing,
	epochsv1.CompletionStatus_COMPLETION_STATUS_REMOVAL_REQUESTED: RemovalRequested,
}

// storedStatus is the text the table keeps for a status of an entry; false for UNSPECIFIED and a value this version does not know.
func storedStatus(s epochsv1.CompletionStatus) (string, bool) {
	name, ok := statusNames[s]
	return name, ok
}

func statusOf(s string) epochsv1.CompletionStatus {
	for k, v := range statusNames {
		if v == s {
			return k
		}
	}
	return epochsv1.CompletionStatus_COMPLETION_STATUS_UNSPECIFIED
}

// StatusOf is a stored status as the messages carry it; UNSPECIFIED for "" (open).
func StatusOf(s string) epochsv1.CompletionStatus { return statusOf(s) }

// CountsAsCompleted tells whether a status makes the WS of its module count as completed: Abgeschlossen, Abgeschlossen mit
// Upgrade and Besucht. *LK oder Produkt fehlt* counts as not completed, *Bitte abmelden* as open.
func CountsAsCompleted(s string) bool {
	return s == Completed || s == CompletedUpgrade || s == Attended
}

// sheet is what a row of module_completions holds of the status and the upgrades, as the table keeps it.
type sheet struct {
	status string
	// raw is the stored list of upgrades (StoredUpgrades); has tells whether the sheet was saved in the new form (upgrades not NULL).
	raw []byte
	has bool
	// retakeOn and retakePct are the second attempt of a sheet saved before slice 2F.9.
	retakeOn  *time.Time
	retakePct *int16
}

// read maps the stored sheet to the status and the upgrades the screens show: a sheet saved before slice 2F.9 reads its second
// attempt as the first upgrade, and COMPLETED with one as COMPLETED_UPGRADE (NOT_COMPLETED stays and keeps the upgrade). The table is
// not rewritten; the next save writes the new form, and the second attempt then counts once.
func (s sheet) read() (string, []*epochsv1.Upgrade, error) {
	if s.has {
		var u epochsv1.StoredUpgrades
		if err := proto.Unmarshal(s.raw, &u); err != nil {
			return "", nil, err
		}
		return s.status, u.Upgrades, nil
	}
	if s.status == "" || s.retakeOn == nil {
		return s.status, nil, nil
	}
	up := &epochsv1.Upgrade{On: localDate(*s.retakeOn)}
	if s.retakePct != nil {
		v := int32(*s.retakePct)
		up.Percent = &v
	}
	status := s.status
	if status == Completed {
		status = CompletedUpgrade
	}
	return status, []*epochsv1.Upgrade{up}, nil
}

// upgradeCols are the columns that sheet reads, after the status: the stored list, whether it is set, the second attempt.
const upgradeCols = `mc.upgrades, mc.upgrades IS NOT NULL, mc.retake_on, mc.retake_percent`

// marshalUpgrades is the stored form of a list: deterministic, so two equal lists compare equal; an empty list is an empty,
// non-NULL value.
func marshalUpgrades(list []*epochsv1.Upgrade) ([]byte, error) {
	b, err := proto.MarshalOptions{Deterministic: true}.Marshal(&epochsv1.StoredUpgrades{Upgrades: list})
	if b == nil {
		b = []byte{}
	}
	return b, err
}
