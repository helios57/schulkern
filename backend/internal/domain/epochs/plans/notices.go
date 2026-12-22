package plans

import (
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// StaffLinks gives the notices about a student the link of whoever reads them: /plan is the family's page, so a coach or the office
// would find her own child there. A teacher opens the student's plan in *Coachees*, the office her person page.
func StaffLinks(renderers map[string]notify.Renderer) map[string]notify.Renderer {
	for kind, r := range renderers {
		if !r.AboutStudent {
			continue
		}
		render := r.Render
		r.Render = func(l i18n.Locale, v notify.View) notify.Text {
			t := render(l, v)
			if t.Link == "/plan" && v.Student != nil && !v.Student.Sight.Own && !v.Student.Sight.Guardian {
				t.Link = "/people/" + v.Student.ID
				if v.Reader.Roles.Has(authz.RoleTeacher) {
					t.Link = "/coachees?student=" + v.Student.ID
				}
			}
			return t
		}
		renderers[kind] = r
	}
	return renderers
}
