package people

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
)

// Pickup restrictions (REQ-CUST-SAFE-012; DATA-MODEL §2): a person whom a court or the KESB forbids to collect a child is told nothing
// about where the child is or will be, and what she reports about the child waits for the office. Every notice and every read about bus,
// care, pickup and absences asks here.

// Days are the days from From on, up to To (exclusive); To zero: without an end.
type Days struct{ From, To time.Time }

// On is one day.
func On(day time.Time) Days { return Days{From: day, To: day.AddDate(0, 0, 1)} }

// Coming are the days for the question what somebody may know who reads or acts today: a restriction that begins after them holds from today on too
// (REQ-CUST-SAFE-012). One that ends before them says nothing about them, and once all of them are over it counts as it held then.
func (d Days) Coming(today time.Time) Days {
	if d.To.Format(time.DateOnly) > today.Format(time.DateOnly) {
		d.To = time.Time{}
	}
	return d
}

func (d Days) args() (from string, to any) {
	if !d.To.IsZero() {
		to = d.To.Format(time.DateOnly)
	}
	return d.From.Format(time.DateOnly), to
}

// RestrictedFor returns the children whom a pickup restriction keeps from the account on one of the days, whatever it is at the school: a guardian
// of the child or a person the school admin chose, also a member of the staff who is guardian of nobody.
func RestrictedFor(ctx context.Context, db Querier, days Days, userID string) (map[string]bool, error) {
	out := map[string]bool{}
	from, to := days.args()
	rows, err := db.Query(ctx, `
		SELECT DISTINCT r.student_id::text FROM pickup_restrictions r WHERE pickup_restricted(r.student_id, $1::uuid, daterange($2::date, $3::date))`, userID, from, to)
	if err != nil {
		return nil, fmt.Errorf("people: reading the pickup restrictions: %w", err)
	}
	var id string
	if _, err := pgx.ForEachRow(rows, []any{&id}, func() error { out[id] = true; return nil }); err != nil {
		return nil, fmt.Errorf("people: reading the pickup restrictions: %w", err)
	}
	return out, nil
}

// NotTo is somebody whom a pickup restriction of a child names: the school does not hand the child over to her. Name is the name to show, as it
// stands in the decision or else in the account. UserID and GuardianID are empty without an account and for somebody who is guardian of nobody.
type NotTo struct {
	UserID, GuardianID, Name string
	account                  string // the name of the account
}

// Is reports whether the guardian ("" for none), or a person with the name, may be meant. It is the question of a list that shows names: nobody
// stands there as somebody to call or to hand the child over to while a restriction names her.
func (n NotTo) Is(guardianID, name string) bool {
	return guardianID != "" && guardianID == n.GuardianID || SameName(name, n.Name) || SameName(name, n.account)
}

// NotToEach returns, by child, whom a pickup restriction that holds on one of the days names, by name. She is never told herself: whoever answers
// a person asks RestrictedFor about her first.
func NotToEach(ctx context.Context, db Querier, days Days, studentIDs []string) (map[string][]NotTo, error) {
	from, to := days.args()
	rows, err := db.Query(ctx, `
		SELECT DISTINCT r.student_id::text, coalesce(u.user_id::text, ''), coalesce(coalesce(g.guardian_id, own.guardian_id)::text, ''),
		       coalesce(btrim(r.person_name), u.first_name || ' ' || u.last_name) AS name, coalesce(u.first_name || ' ' || u.last_name, '')
		FROM pickup_restrictions r LEFT JOIN guardians g ON g.guardian_id = r.guardian_id
		LEFT JOIN users u ON u.user_id = coalesce(r.user_id, g.user_id) LEFT JOIN guardians own ON own.user_id = r.user_id
		WHERE r.student_id = ANY($1::uuid[]) AND r.ended_at IS NULL AND r.valid_period && daterange($2::date, $3::date)
		ORDER BY name, 2`, studentIDs, from, to)
	if err != nil {
		return nil, fmt.Errorf("people: reading the pickup restrictions: %w", err)
	}
	out := map[string][]NotTo{}
	var student string
	var n NotTo
	if _, err := pgx.ForEachRow(rows, []any{&student, &n.UserID, &n.GuardianID, &n.Name, &n.account}, func() error {
		out[student] = append(out[student], n)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading the pickup restrictions: %w", err)
	}
	return out, nil
}

// SameName reports whether two names may be one person: every word of the shorter one stands in the longer one, and there are two of them. Case,
// accents, umlauts (ä is ae), signs and the order of the words do not count, and a second first name may be missing.
func SameName(a, b string) bool {
	short, long := nameWords(a), nameWords(b)
	if len(short) > len(long) {
		short, long = long, short
	}
	if len(short) == 0 || len(short) == 1 && len(long) > 1 {
		return false
	}
	return !slices.ContainsFunc(short, func(w string) bool { return !slices.Contains(long, w) })
}

// Sorted is a name as a list sorts it: without case, accents and umlauts, so Élodie stands among the names with E.
func Sorted(name string) string { return plainLetters.Replace(strings.ToLower(name)) }

var plainLetters = strings.NewReplacer(foldings()...)

// foldings are the letters that are written in more than one way.
func foldings() []string {
	out := []string{"ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "æ", "ae", "œ", "oe", "ø", "o", "ł", "l", "đ", "d", "'", "", "’", ""}
	for to, from := range map[string]string{"a": "àáâãåăą", "c": "çčćĉ", "d": "ď", "e": "èéêëěęė", "g": "ğ", "i": "ìíîïıį", "l": "ľĺ", "n": "ñńň",
		"o": "òóôõő", "r": "řŕ", "s": "śšşș", "t": "ťțţ", "u": "ùúûůűū", "y": "ýÿ", "z": "žźż"} {
		for _, r := range from {
			out = append(out, string(r), to)
		}
	}
	return out
}

func nameWords(name string) []string {
	words := strings.FieldsFunc(plainLetters.Replace(strings.ToLower(name)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	slices.Sort(words)
	return slices.Compact(words)
}

// Informed is an account that is told about a student.
type Informed struct {
	UserID, Name string
	Custody      bool
}

// InformedGuardians are the guardians who may learn today where the student is on the days: with custody or the academic view, not linked
// for information only, and never one whom a pickup restriction names on one of these days or begins later; by name.
func InformedGuardians(ctx context.Context, db Querier, today time.Time, days Days, studentID string) ([]Informed, error) {
	from, to := days.Coming(today).args()
	rows, err := db.Query(ctx, `
		SELECT g.user_id::text, u.first_name || ' ' || u.last_name, sg.custody
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND NOT sg.info_only AND (sg.custody OR sg.academic_view)
		  AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($3::date, $4::date))
		ORDER BY u.first_name, u.last_name, g.user_id`, studentID, today.Format(time.DateOnly), from, to)
	if err != nil {
		return nil, fmt.Errorf("people: reading the guardians: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Informed])
	if err != nil {
		return nil, fmt.Errorf("people: reading the guardians: %w", err)
	}
	return out, nil
}

// InformedCustodian is a guardian with custody who is told about a child; SignedIn says that her account is in use, so she reads it.
type InformedCustodian struct {
	UserID, Name string
	SignedIn     bool
}

// InformedCustodians are the guardians with custody of the children who hear of them from today on, by the child: WithCustody(InformedGuardians) for many at once.
func InformedCustodians(ctx context.Context, db Querier, today time.Time, students []string) (map[string][]InformedCustodian, error) {
	from, to := Days{From: today}.Coming(today).args()
	rows, err := db.Query(ctx, `
		SELECT sg.student_id::text, g.user_id::text, u.first_name || ' ' || u.last_name, u.status = 'ACTIVE'
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND NOT sg.info_only AND sg.custody
		  AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($3::date, $4::date))
		ORDER BY u.first_name, u.last_name, g.user_id`, students, today.Format(time.DateOnly), from, to)
	if err != nil {
		return nil, fmt.Errorf("people: reading the guardians: %w", err)
	}
	out := map[string][]InformedCustodian{}
	var student string
	var c InformedCustodian
	if _, err := pgx.ForEachRow(rows, []any{&student, &c.UserID, &c.Name, &c.SignedIn}, func() error {
		out[student] = append(out[student], c)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading the guardians: %w", err)
	}
	return out, nil
}

// WithCustody are the guardians of the list who have custody.
func WithCustody(list []Informed) []Informed {
	return slices.DeleteFunc(slices.Clone(list), func(g Informed) bool { return !g.Custody })
}

// UserIDs are the accounts of the list.
func UserIDs(list []Informed) []string {
	out := make([]string, 0, len(list))
	for _, g := range list {
		out = append(out, g.UserID)
	}
	return out
}
