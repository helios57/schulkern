package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/auth"
)

// DemoPersona is a profile of the demo start page: the persona ID and the address of its account.
type DemoPersona struct {
	Persona string
	Email   string
}

// Demo is the demo mode of a demo instance (SCHULKERN_DEMO=1, REQ-TECH-QA-012). Without it (nil in
// Options) no route below exists: /auth/demo/* answers 404 like every unknown path under /auth/.
type Demo struct {
	// Personas are the demo profiles in the order of the page (internal/seed.DemoPeople).
	Personas []DemoPersona
}

const (
	// DemoLimit and DemoWindow: a generous backstop of demo sign-ins per minute on the whole
	// instance. The session table is protected by the cap of demo sessions (auth.MaxDemoSessions),
	// so this only slows a runaway script; a visitor needs one sign-in per role change.
	DemoLimit  = 600
	DemoWindow = time.Minute
)

// demoAPI serves GET /auth/demo/profiles and POST /auth/demo/sign-in.
type demoAPI struct {
	*authAPI
	personas []DemoPersona
	limit    Limiter
}

// register adds the routes; post applies the same-origin check of every POST under /auth/.
func (d *demoAPI) register(mux *http.ServeMux, post func(string, http.HandlerFunc)) {
	mux.Handle("GET /auth/demo/profiles", noStore(d.profiles))
	post("/auth/demo/sign-in", d.signIn)
}

// demoProfile is a profile as the demo start page shows it.
type demoProfile struct {
	Persona string   `json:"persona"`
	Name    string   `json:"name"`
	Roles   []string `json:"roles"`
}

// profiles is GET /auth/demo/profiles: the personas that have an active account under their own
// address. A persona bound to a tester has the tester's address and is not listed.
func (d *demoAPI) profiles(w http.ResponseWriter, r *http.Request) {
	emails := make([]string, len(d.personas))
	byEmail := map[string]string{}
	for i, p := range d.personas {
		emails[i], byEmail[p.Email] = p.Email, p.Persona
	}
	ids, err := d.auth.DemoProfiles(r.Context(), emails)
	if err != nil {
		d.internalError(w, r, "demo-profiles")
		return
	}
	out := []demoProfile{}
	for _, id := range ids {
		out = append(out, demoProfile{Persona: byEmail[id.Email], Name: id.DisplayName(), Roles: id.Roles.Names()})
	}
	writeJSON(w, http.StatusOK, struct {
		Profiles []demoProfile `json:"profiles"`
	}{out})
}

// signIn is POST /auth/demo/sign-in {"persona": "UP-09"}: the session of that persona on this
// browser. 404 for a persona that is no demo profile.
func (d *demoAPI) signIn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Persona string `json:"persona"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	email := ""
	for _, p := range d.personas {
		if p.Persona == req.Persona {
			email = p.Email
		}
	}
	if email == "" {
		writeJSON(w, http.StatusNotFound, problem{Error: "no_profile"})
		return
	}
	now := d.clock.Now()
	if decision := d.limit.Take("demo", DemoLimit, DemoWindow, now); !decision.Allowed {
		writeJSON(w, http.StatusTooManyRequests, struct {
			Error  string `json:"error"`
			NextAt string `json:"next_at"`
		}{"limited", decision.FreeAt.Format(time.RFC3339)})
		return
	}
	id, tokens, err := d.auth.DemoSignIn(r.Context(), email)
	switch {
	case errors.Is(err, auth.ErrNoDemoProfile):
		writeJSON(w, http.StatusNotFound, problem{Error: "no_profile"})
	case err != nil:
		d.internalError(w, r, "demo-sign-in")
	default:
		if d.signInAs(w, r, &id, tokens) {
			writeJSON(w, http.StatusOK, personOf(id))
		}
	}
}
