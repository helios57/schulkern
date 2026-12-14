package notify

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notice of a class teacher (UJ-17.S72, E48, E53): set, changed or cleared, in every language, with a topic for the email.
func TestRenderClassTeacher(t *testing.T) {
	for _, c := range []struct {
		l      i18n.Locale
		params Params
		want   string
	}{
		{i18n.DeCH, Params{After: "Ruth Ammann", Subject: "Basisstufe B"}, "Klassenlehrperson von «Basisstufe B»: Ruth Ammann"},
		{i18n.DeCH, Params{Before: "Simon Hunziker", After: "Petra Lang", Subject: "Oberstufe 2"},
			"Klassenlehrperson von «Oberstufe 2»: Simon Hunziker → Petra Lang"},
		{i18n.DeCH, Params{Before: "Ruth Ammann", Subject: "Basisstufe B"}, "Klassenlehrperson von «Basisstufe B»: Ruth Ammann → keine"},
		{i18n.FrCH, Params{Before: "A B", After: "C D", Subject: "X"}, "Titulaire de la classe « X » : A B → C D"},
		{i18n.ItCH, Params{Before: "A B", Subject: "X"}, "Docente della classe «X»: A B → nessuno"},
		{i18n.En, Params{After: "C D", Subject: "X"}, "Class teacher of «X»: C D"},
	} {
		got := renderClassTeacher(c.l, View{Params: c.params})
		if got.What != c.want || got.Topic == "" || got.Link != "/" {
			t.Errorf("%s: %+v, want %q", c.l, got, c.want)
		}
	}
	if topics[KindClassTeacherChanged] != i18n.NoticeTopicClassTeacher {
		t.Fatal("the email topic")
	}
	p, err := ParseParams(Params{Before: "a", After: "b", Message: "m", Subject: "s"}.Marshal())
	if err != nil || p != (Params{Before: "a", After: "b", Message: "m", Subject: "s"}) {
		t.Fatalf("%+v %v", p, err)
	}
}
