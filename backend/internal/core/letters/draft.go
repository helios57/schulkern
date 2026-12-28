package letters

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/households"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/texts"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// draft is a letter that is not written yet.
type draft struct {
	about
	first, last string
	name        string // of the template
	locale      i18n.Locale
	signer      leader
	dated       time.Time
	to          []households.Guardian
	look        lists.Look // of the school, without the logo
	logo        *logo
	commune     bool // it goes to a commune
	answer      *corev1.GetLetterDraftResponse
}

// facts is what the school knows about the child besides the fields of the directory.
type facts struct {
	site                  people.Ref
	trialFirst, trialLast time.Time
	entry, lastDay        time.Time
	parents               string
	address               people.Address // of the trial, as long as no guardian has one
	guardians             int            // on record, whatever their rights; without one the parents of the trial stand on the letter
	day                   time.Time      // the school year of the letter is the one of this day
}

// factsOf reads the facts.
func factsOf(ctx context.Context, tx pgx.Tx, today time.Time, a about) (f facts, err error) {
	f.day = today
	var known bool
	err = tx.QueryRow(ctx, `
		SELECT coalesce(s.site_id::text, ''), coalesce(s.name, ''), t.first_day, t.last_day, t.parents, t.street, t.building_number, t.postal_code, t.town, t.country_code,
		       `+people.AddressKnown("t.student_id", "$3")+`
		FROM trial_children t LEFT JOIN sites s USING (site_id) WHERE CASE WHEN $1 = '' THEN t.trial_child_id = nullif($2, '')::uuid ELSE t.student_id = nullif($1, '')::uuid END`,
		a.student, a.trial, command.ISO(today)).
		Scan(&f.site.ID, &f.site.Name, &f.trialFirst, &f.trialLast, &f.parents, &f.address.Street, &f.address.BuildingNumber, &f.address.PostalCode, &f.address.Town, &f.address.CountryCode, &known)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return f, err
	}
	if known {
		f.address = people.Address{}
	}
	if a.student == "" {
		return f, nil
	}
	site, err := people.SiteOf(ctx, tx, today, a.student)
	if err != nil {
		return f, err
	}
	if site.ID != "" {
		f.site = site
	}
	var entry, starts, ends *time.Time
	if err := tx.QueryRow(ctx, `
		SELECT (SELECT count(DISTINCT g.guardian_id) FROM student_guardians g WHERE g.student_id = s.student_id),
		       coalesce((SELECT w.first_day FROM student_entries w WHERE w.student_id = s.student_id), s.entered_on),
		       (SELECT min(lower(e.active_period)) FROM student_enrollments e WHERE e.student_id = s.student_id),
		       (SELECT upper(e.active_period) - 1 FROM student_enrollments e JOIN classes c USING (class_id) JOIN attending_years() y ON y.year = c.academic_year_id
		        WHERE e.student_id = s.student_id AND upper(e.active_period) < y.until
		          AND NOT EXISTS (SELECT 1 FROM student_enrollments n WHERE n.student_id = s.student_id AND lower(n.active_period) >= upper(e.active_period)) ORDER BY 1 DESC LIMIT 1)
		FROM students s WHERE s.student_id = $1::uuid`, a.student).Scan(&f.guardians, &entry, &starts, &ends); err != nil {
		return f, err
	}
	// The first day is only what somebody entered: her enrolment begins with the school year of her class, whenever she came.
	if entry != nil {
		f.entry = *entry
	}
	for _, d := range []*time.Time{starts, entry} {
		if d != nil && d.After(today) {
			f.day = *d
		}
	}
	_, left, err := attending.At(ctx, tx, today, a.student)
	if err != nil {
		return f, err
	}
	switch gone, ok := left[a.student]; {
	case ok:
		f.lastDay, f.day = gone.Last, gone.Last
	case ends != nil:
		f.lastDay = *ends
	}
	return f, nil
}

// yearOf is the school year of a day, among those of the office; between two years the next one that is released, after the last one the last.
func yearOf(list []schoolyear.Known, id string, on time.Time) (schoolyear.Known, error) {
	if id != "" {
		at := slices.IndexFunc(list, func(y schoolyear.Known) bool { return y.ID == command.Canonical(id) })
		if at < 0 {
			return schoolyear.Known{}, command.Missing("year")
		}
		return list[at], nil
	}
	var out schoolyear.Known
	for _, y := range list { // the latest first
		if !y.First.After(on) && !y.Last.Before(on) {
			return y, nil
		}
		if y.Released && (out.ID == "" || !y.Last.Before(on)) {
			out = y
		}
	}
	return out, nil
}

// values are what stands for the placeholders; an empty one is missing.
func (s *Service) values(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, d *draft, f facts, school, year string) (map[string]string, error) {
	out := map[string]string{wordFirst: d.first, wordLast: d.last, wordSchool: school, wordYear: year, wordSite: f.site.Name, wordTrial: days(d.locale, f.trialFirst, f.trialLast),
		wordEntry: day(d.locale, f.entry), wordLastDay: day(d.locale, f.lastDay), wordGreeting: salutation(d.locale, d.to, f.parents), wordLeader: d.signer.name, wordDate: day(d.locale, d.dated)}
	if d.signer.id != "" {
		out[wordFunction] = d.function()
	}
	if d.student == "" {
		return out, nil
	}
	list, err := s.data.Fields(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, field := range list {
		word := fields[field.Key]
		if word == "" {
			continue
		}
		may, err := field.ReadableOf(ctx, tx, now, p, []string{d.student})
		if err != nil {
			return nil, err
		}
		if !may[d.student] {
			continue
		}
		got, err := field.ValuesOf(ctx, tx, now, []string{d.student})
		if err != nil {
			return nil, err
		}
		v := got[d.student].Value
		if t, ok := command.Day(v.GetDay()); ok {
			out[word] = day(d.locale, t)
		} else {
			out[word] = v.GetText()
		}
	}
	return out, nil
}

// function is what stands under the name of the signer.
func (d *draft) function() string {
	return cmp.Or(d.signer.function, say(d.locale, i18n.LetterFunction))
}

// addressOf is an address as it stands on a letter; the country only of another one.
func addressOf(names string, a people.Address) string {
	lines := []string{names, strings.TrimSpace(a.Street + " " + a.BuildingNumber), strings.TrimSpace(a.PostalCode + " " + a.Town)}
	if a.CountryCode != "CH" {
		lines = append(lines, a.CountryCode)
	}
	return strings.Join(slices.DeleteFunc(lines, func(s string) bool { return s == "" }), "\n")
}

// cleanAddress checks an address that was typed.
func cleanAddress(text string) (string, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
		if utf8.RuneCountInString(lines[i]) > addressLength {
			return "", command.Invalid("address")
		}
	}
	lines = slices.DeleteFunc(lines, func(s string) bool { return s == "" })
	if len(lines) > addressLines {
		return "", command.Invalid("address")
	}
	return strings.Join(lines, "\n"), nil
}

// household chooses the recipients: the guardians of the request, which are one household of the child, or the first one.
func household(list []households.Household, ids []string) (h households.Household, err error) {
	if len(ids) == 0 {
		if len(list) > 0 {
			h = list[0]
		}
		return h, nil
	}
	want := make([]string, len(ids))
	for i, id := range ids {
		want[i] = command.Canonical(id)
	}
	slices.Sort(want)
	for _, h := range list {
		have := guardianIDs(h.Guardians)
		slices.Sort(have)
		if slices.Equal(have, want) {
			return h, nil
		}
	}
	return h, command.Missing("household")
}

func guardianIDs(list []households.Guardian) (out []string) {
	for _, g := range list {
		out = append(out, g.ID)
	}
	return out
}

// localeOf is the language of a letter: the one that was chosen, or that of the recipients where they share it and the template has a text in it, otherwise German.
func localeOf(chosen string, to []households.Guardian, has []string) (i18n.Locale, error) {
	if chosen != "" {
		if !slices.Contains(has, chosen) {
			return "", command.Invalid("locale")
		}
		return i18n.Locale(chosen), nil
	}
	if len(to) > 0 && slices.Contains(has, to[0].Locale) && !slices.ContainsFunc(to, func(g households.Guardian) bool { return g.Locale != to[0].Locale }) {
		return i18n.Locale(to[0].Locale), nil
	}
	return i18n.DeCH, nil
}

// signerOf chooses who signs: whoever was chosen, whoever is responsible for the site, or the only one there is.
func signerOf(ctx context.Context, tx pgx.Tx, chosen, site string, leaders []leader) (leader, error) {
	id := command.Canonical(chosen)
	if chosen == "" {
		signers, err := readSigners(ctx, tx, leaders)
		if err != nil {
			return leader{}, err
		}
		if id = cmp.Or(signers[site], signers[""]); id == "" && len(leaders) == 1 {
			id = leaders[0].id
		}
	}
	at := slices.IndexFunc(leaders, func(l leader) bool { return l.id == id })
	switch {
	case at >= 0:
		return leaders[at], nil
	case chosen != "":
		return leader{}, command.Invalid("signer_user_id")
	}
	return leader{}, nil
}

// confirming is the confirmation that a letter is about, and the commune it goes to; nothing for any other letter. logo is what the letters of one call share.
type confirming struct {
	about *confirmation
	to    *commune
	logo  *logo
}

// logo is the one of the school, decoded and packed once for all letters of a call.
type logo struct {
	file    []byte
	picture image.Image
}

// read keeps the file, and decodes it when it is another one.
func (l *logo) read(ctx context.Context, tx pgx.Tx) error {
	file, err := settings.ReadLogo(ctx, tx)
	if err != nil || l.picture != nil && bytes.Equal(file, l.file) {
		return err
	}
	picture, err := settings.DecodeLogo(file)
	if err == nil {
		l.file, l.picture = file, pdf.PackLogo(picture)
	}
	return err
}

// draft puts a letter together.
func (s *Service) draft(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, req *corev1.GetLetterDraftRequest) (*draft, error) {
	return s.compose(ctx, tx, now, p, req, confirming{})
}

// compose puts a letter together, also that of a confirmation: to a commune it is in German and names no site.
func (s *Service) compose(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, req *corev1.GetLetterDraftRequest, c confirming) (*draft, error) {
	a, err := aboutOf(req.GetStudentId(), req.GetTrialChildId())
	if err != nil {
		return nil, err
	}
	if err := keeps(ctx, tx, now, p, a); err != nil {
		return nil, err
	}
	out := &corev1.GetLetterDraftResponse{}
	d := &draft{commune: c.to != nil, about: a, answer: out}
	if d.first, d.last, err = nameOf(ctx, tx, a); err != nil {
		return nil, err
	}
	out.ChildName = d.first + " " + d.last
	today := command.Today(now)
	f, err := factsOf(ctx, tx, today, a)
	if err != nil {
		return nil, err
	}

	if c.about != nil {
		f.lastDay = c.about.lastDay
	}

	// The recipients.
	var homes []households.Household
	if a.student != "" && c.to == nil {
		if homes, err = households.Of(ctx, tx, today, a.student); err != nil {
			return nil, err
		}
	}
	home, err := household(homes, req.GetGuardianIds())
	if err != nil {
		return nil, err
	}
	d.to, out.GuardianIds = home.Guardians, guardianIDs(home.Guardians)
	if f.guardians > 0 {
		f.parents = ""
	}

	// The template and its language.
	templates, err := readTemplates(ctx, tx)
	if err != nil {
		return nil, err
	}
	at := 0
	if id := req.GetTemplateId(); id != "" {
		at = slices.IndexFunc(templates, func(t *corev1.LetterTemplate) bool { return t.Id == command.Canonical(id) })
	}
	if at < 0 || len(templates) == 0 {
		return nil, command.Missing("template")
	}
	t := templates[at]
	d.name, out.TemplateId = t.Name, t.Id
	for _, x := range t.Texts {
		out.Locales = append(out.Locales, x.Locale)
	}
	for _, x := range templates {
		out.Templates = append(out.Templates, &corev1.LetterTemplate{Id: x.Id, Name: x.Name, Version: x.Version})
	}
	if c.about != nil {
		if err := fits(t.Texts, c.about.kind); err != nil {
			return nil, err
		}
	}
	if d.locale, err = localeOf(req.GetLocale(), d.to, out.Locales); err != nil {
		return nil, err
	}
	out.Text = t.Texts[slices.Index(out.Locales, string(d.locale))]
	if req.Text != nil {
		if out.Text, err = cleanText(req.GetText()); err != nil {
			return nil, err
		}
		out.Text.Locale = string(d.locale)
	}
	for _, h := range homes {
		out.Households = append(out.Households, &corev1.LetterHousehold{GuardianIds: guardianIDs(h.Guardians), Names: joined(d.locale, h.Guardians),
			Reachable: slices.ContainsFunc(h.Guardians, func(g households.Guardian) bool { return g.Active })})
	}

	// The address, the place and the date.
	postal := home.Address
	names := joined(d.locale, d.to)
	switch {
	case c.to != nil:
		postal, names = c.to.address, c.to.name
	case len(d.to) == 0 && f.guardians == 0:
		postal, names = f.address, f.parents
	case len(d.to) > 0 && !f.address.Empty():
		// Nobody has said whose address it is: with a second guardian on record, also one who gets no letters, it may be hers.
		if out.TrialAddress = addressOf(names, f.address); f.guardians == 1 {
			postal = f.address
		}
	}
	if out.Address = addressOf(names, postal); req.Address != nil {
		if out.Address, err = cleanAddress(req.GetAddress()); err != nil {
			return nil, err
		}
	}
	if out.Place = f.site.Name; c.to != nil {
		out.Place = ""
	} else if req.Place != nil {
		if out.Place, err = command.Text("place", req.GetPlace(), 80); err != nil || strings.ContainsAny(out.Place, "\r\n") {
			return nil, command.Invalid("place")
		}
	}
	if d.dated = today; req.GetDatedOn() != nil {
		var ok bool
		if d.dated, ok = command.Day(req.GetDatedOn()); !ok {
			return nil, command.Invalid("dated_on")
		}
	}
	out.DatedOn, out.Dateline = command.WireDay(d.dated), dateline(d.locale, out.Place, d.dated)

	// The school year and who signs.
	years, err := schoolyear.All(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, y := range years {
		out.Years = append(out.Years, &corev1.LetterYear{Id: y.ID, Name: y.Name})
	}
	year, err := yearOf(years, req.GetYearId(), f.day)
	if err != nil {
		return nil, err
	}
	out.YearId = year.ID
	leaders, err := readLeaders(ctx, tx, now)
	if err != nil {
		return nil, err
	}
	out.Leaders = leaderProtos(leaders)
	if d.signer, err = signerOf(ctx, tx, req.GetSignerUserId(), f.site.ID, leaders); err != nil {
		return nil, err
	}
	if out.SignerUserId = d.signer.id; d.signer.id != "" {
		out.SignerFunction = d.function()
	}

	// The text with everything filled in.
	d.look = lists.Look{Locale: d.locale, Now: now}
	if d.look.School, err = settings.ReadSchool(ctx, tx); err != nil {
		return nil, err
	}
	if d.look.ThemeCSS, err = settings.ThemeCSS(ctx, tx); err != nil {
		return nil, err
	}
	if d.logo = c.logo; d.logo == nil {
		d.logo = &logo{}
	}
	if err := d.logo.read(ctx, tx); err != nil {
		return nil, err
	}
	values, err := s.values(ctx, tx, now, p, d, f, d.look.School.Name, year.Name)
	if err != nil {
		return nil, err
	}
	asked, err := used(out.Text.Title, out.Text.Body)
	if err != nil {
		return nil, err
	}
	typed := map[string]string{}
	for _, v := range req.GetValues() {
		text, err := command.Text("values", v.GetValue(), 200)
		if err != nil || strings.ContainsAny(text, "\r\n") {
			return nil, command.Invalid("values")
		}
		typed[v.GetPlaceholder()] = text
	}
	still := false
	for _, word := range asked {
		if values[word] != "" {
			continue
		}
		out.Missing = append(out.Missing, word)
		if values[word] = typed[word]; values[word] == "" {
			still = true
		}
	}
	out.Title, out.Body = texts.Fill(out.Text.Title, values), texts.Fill(out.Text.Body, values)
	for _, x := range []struct {
		open bool
		what string
	}{{still, "values"}, {out.Address == "", "address"}, {req.Address == nil && postal.Empty(), "postal"}, {out.Place == "", "place"}, {d.signer.id == "", "signer"}} {
		if x.open {
			out.Open = append(out.Open, x.what)
		}
	}
	if err := tx.QueryRow(ctx, `SELECT window_left FROM letter_settings`).Scan(&out.WindowLeft); err != nil {
		return nil, err
	}
	out.Unprintable = pdf.Unprintable(strings.Join([]string{out.Address, out.Dateline, out.Title, out.Body, d.signer.name, out.SignerFunction}, "\n"))
	h := sha256.New()
	for _, part := range []string{a.student, a.trial, d.name, string(d.locale), out.Title, out.Body, out.Address, out.Place, command.ISO(d.dated), d.signer.id, d.signer.name, out.SignerFunction,
		d.signer.set.UTC().Format(time.RFC3339Nano), strings.Join(out.GuardianIds, " "), windowText(out.WindowLeft),
		d.look.School.Name, d.look.School.ShortName, d.look.ThemeCSS, string(d.logo.file)} {
		fmt.Fprintf(h, "%d:%s", len(part), part)
	}
	out.Fingerprint = hex.EncodeToString(h.Sum(nil))
	return d, nil
}

// GetLetterDraft shows a letter as it would be written.
func (s *Service) GetLetterDraft(ctx context.Context, req *corev1.GetLetterDraftRequest) (*corev1.GetLetterDraftResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	var d *draft
	if err := s.run.Read(ctx, "drafting a letter", func(tx pgx.Tx, now time.Time) (err error) {
		d, err = s.draft(ctx, tx, now, p, req)
		return err
	}); err != nil {
		return nil, err
	}
	return d.answer, nil
}

// WriteLetter writes the letter: from now on nothing changes it.
func (s *Service) WriteLetter(ctx context.Context, req *corev1.WriteLetterRequest) (*corev1.WriteLetterResponse, error) {
	out := &corev1.WriteLetterResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "WriteLetter", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		if s.keys == nil {
			return errKeys
		}
		// A trial child who is enrolled or deleted meanwhile waits for this letter, so it goes with her.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM trial_children WHERE trial_child_id = nullif($1, '')::uuid FOR UPDATE`, command.Canonical(req.GetLetter().GetTrialChildId())); err != nil {
			return err
		}
		d, err := s.draft(ctx, tx, now, p, req.GetLetter())
		if err != nil {
			return err
		}
		x := d.answer
		if x.Fingerprint != req.GetFingerprint() {
			return command.Stale()
		}
		if slices.ContainsFunc(x.Open, func(s string) bool { return s != "postal" }) {
			return command.Refused("missing")
		}
		if out.Id, err = s.store(ctx, tx, now, p, d, ""); err != nil {
			return err
		}
		if err := d.logs(ctx, tx, now, p, "letter_written", d.name); err != nil {
			return err
		}
		return changed(ctx, tx, now)
	})
}

// print makes the PDF of a letter.
func (s *Service) print(ctx context.Context, tx pgx.Tx, d *draft) ([]byte, error) {
	x, err := d.answer, error(nil)
	d.look.Logo = d.logo.picture
	sheet := paper{address: x.Address, title: x.Title, body: x.Body, dateline: x.Dateline, name: d.signer.name, function: x.SignerFunction, left: x.WindowLeft}
	if sheet.signature, err = s.signature(ctx, tx, d.signer); err != nil {
		return nil, err
	}
	return sheet.print(d.look, d.locale), nil
}

// store keeps a letter as it is now, with the confirmation it belongs to ("" for none), and returns its ID.
func (s *Service) store(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, d *draft, confirmation string) (string, error) {
	file, err := s.print(ctx, tx, d)
	if err != nil {
		return "", err
	}
	x, id := d.answer, uuid.NewV7().String()
	stored, err := s.keys.Seal(file, crypto.AAD(id, "pdf"))
	if err != nil {
		return "", err
	}
	addressed, _, _ := strings.Cut(x.Address, "\n")
	if len(d.to) > 0 {
		addressed = joined(d.locale, d.to)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO letters (letter_id, student_id, trial_child_id, name, title, addressed_to, dated_on, pdf_sealed, written_by, written_at, confirmation_id, for_commune)
		VALUES ($1::uuid, nullif($2, '')::uuid, nullif($3, '')::uuid, $4, $5, $6, $7::date, $8, $9::uuid, $10, nullif($11, '')::uuid, $12)`,
		id, d.student, d.trial, d.name, x.Title, addressed, command.ISO(d.dated), stored, p.UserID, now, confirmation, d.commune); err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO letter_recipients (letter_id, guardian_id) SELECT $1::uuid, unnest($2::uuid[])`, id, x.GuardianIds)
	return id, err
}
