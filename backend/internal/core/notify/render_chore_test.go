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
		{"no student", Params{Before: "41", After: "Pflanzen giessen"}, View{}, ""},
	}
	for _, c := range cases {
		c.v.Params = c.params
		got := renderChore(i18n.DeCH, c.v)
		if got.What != c.want || got.Topic != "Ämtli" {
			t.Errorf("%s: %+v, want %q", c.name, got, c.want)
		}
	}
	if got := topics[KindChoreAssigned]; got != i18n.NoticeTopicChores {
		t.Fatalf("the email topic of a chore notice: %q", got)
	}
}
