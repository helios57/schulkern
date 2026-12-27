package completions

import (
	"strings"

	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notices of a completion recorded or changed, no longer written since slice 2F.9 (saving a sheet tells nobody): the notices stored
// before it are still listed and read (subject the student; Params.Before the offering's title, After the status COMPLETED or
// NOT_COMPLETED, Message the status before for KindChanged).
const (
	KindRecorded = "epochs.completion_recorded"
	KindChanged  = "epochs.completion_changed"
)

// KindRemovalRequested is the notice to the coach (and her deputy) that a teacher set a student to *Bitte abmelden* (slice 2F.9;
// subject the student, related the offering; Params.Before the offering's title, After the ID of its epoch
// ("" in a notice stored before), Subject the teacher's name, Message her comment).
const KindRemovalRequested = "epochs.removal_requested"

// The notices of the individual learning goals of a participant (slice 2F.5; subject the student, related the offering;
// Params.Before the offering's title, Params.Subject the name of the person who made the change).
const (
	KindGoalsSet   = "epochs.goals_set"
	KindGoalsReset = "epochs.goals_reset"
)

func stateText(l i18n.Locale, status string) string {
	if status == Completed {
		return i18n.T(l, i18n.CompletionStateCompleted, nil)
	}
	return i18n.T(l, i18n.CompletionStateNotCompleted, nil)
}

// possessive is a first name in the genitive of the language: Yaras, Max', Yara's, James'; French and Italian name her after "de".
func possessive(l i18n.Locale, name string) string {
	switch l {
	case i18n.DeCH:
		if strings.HasSuffix(name, "s") || strings.HasSuffix(name, "x") || strings.HasSuffix(name, "z") {
			return name + "'"
		}
		return name + "s"
	case i18n.En:
		if strings.HasSuffix(name, "s") {
			return name + "'"
		}
		return name + "'s"
	}
	return name
}
