package notify

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notice of a chore assignment (UJ-19.S1, E1): the family reads the child's first name, the
// class teacher the full name, the student herself "Du hast"; one week or several.
func TestRenderChore(t *testing.T) {
	leo := func(sight authz.StudentSight) *Student {
		return &Student{ID: "s", FirstName: "Leo", LastName: "Keller", Sight: sight}
	}
	teacher := authz.Subject{UserID: "u", Roles: authz.RoleTeacher}
	cases := []struct {
		name   string
		params Params
		v      View
		want   string
	}{
		{"family", Params{Before: "39-40", After: "Tafel putzen"}, View{Student: leo(authz.StudentSight{Guardian: true})},
			"Leo hat ein Ämtli: Tafel putzen (Wochen 39–40)"},
		{"class teacher", Params{Before: "39-40", After: "Tafel putzen"}, View{Student: leo(authz.StudentSight{Enrolled: true}), Reader: teacher},
			"Leo Keller hat ein Ämtli: Tafel putzen (Wochen 39–40)"},
		{"own", Params{Before: "41-41", After: "Pflanzen giessen"}, View{Student: leo(authz.StudentSight{Own: true})},
			"Du hast ein Ämtli: Pflanzen giessen (Woche 41)"},
		{"one week", Params{Before: "41", After: "Pflanzen giessen"}, View{Student: leo(authz.StudentSight{Guardian: true})},
			"Leo hat ein Ämtli: Pflanzen giessen (Woche 41)"},
		{"an epoch, in the place of another", Params{Subject: ChoreEpoch, Before: "2", After: "Abfall", From: "Garderobe"}, View{Student: leo(authz.StudentSight{Own: true})},
			"Du hast ein Ämtli: Abfall (Epoche 2), bisher Garderobe"},
		{"a day", Params{Subject: ChoreDay, Before: "2027-01-12", After: "Abfall"}, View{Student: leo(authz.StudentSight{Guardian: true})},
			"Leo hat ein Ämtli: Abfall (12.01.2027)"},
		{"a day that is none", Params{Subject: ChoreDay, Before: "x", After: "Abfall"}, View{Student: leo(authz.StudentSight{Guardian: true})},
			"Leo hat ein Ämtli: Abfall (x)"},
		{"no student", Params{Before: "41", After: "Pflanzen giessen"}, View{}, ""},
	}
	for _, c := range cases {
		c.v.Params = c.params
		got := renderChore(i18n.NoticeChoreAssigned, i18n.NoticeChoreAssignedOwn)(i18n.DeCH, c.v)
		if got.What != c.want || got.Topic != "Ämtli" {
			t.Errorf("%s: %+v, want %q", c.name, got, c.want)
		}
	}
	removed := renderChore(i18n.NoticeChoreRemoved, i18n.NoticeChoreRemovedOwn)
	for want, sight := range map[string]authz.StudentSight{"Leo: Ämtli Abfall entfernt": {Guardian: true}, "Dein Ämtli Abfall wurde entfernt": {Own: true}} {
		if got := removed(i18n.DeCH, View{Student: leo(sight), Params: Params{Before: "41-41", After: "Abfall"}}); got.What != want {
			t.Errorf("a removal: %q, want %q", got.What, want)
		}
	}
	if got := topics[KindChoreAssigned]; got != i18n.NoticeTopicChores {
		t.Fatalf("the email topic of a chore notice: %q", got)
	}
}
