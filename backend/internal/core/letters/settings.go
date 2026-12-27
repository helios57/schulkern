package letters

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/pictures"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// maxPicture is the most bytes of a signature that is sent, and signatureSide the longer side of the one that is kept: sharp on paper at 5 cm.
const (
	maxPicture    = 200 << 10
	signatureSide = 800
)

// readTemplates reads the templates by name with their texts, the German one first.
func readTemplates(ctx context.Context, tx pgx.Tx) ([]*corev1.LetterTemplate, error) {
	rows, err := tx.Query(ctx, `SELECT t.template_id::text, t.name, t.row_version, x.locale, x.title, x.body FROM letter_templates t JOIN letter_template_texts x USING (template_id)
		ORDER BY t.name COLLATE "und-x-icu", t.template_id, x.locale <> 'de-CH', x.locale`)
	if err != nil {
		return nil, err
	}
	var out []*corev1.LetterTemplate
	var id, name, locale, title, body string
	var version int64
	_, err = pgx.ForEachRow(rows, []any{&id, &name, &version, &locale, &title, &body}, func() error {
		if len(out) == 0 || out[len(out)-1].Id != id {
			out = append(out, &corev1.LetterTemplate{Id: id, Name: name, Version: version})
		}
		t := out[len(out)-1]
		t.Texts = append(t.Texts, &corev1.LetterText{Locale: locale, Title: title, Body: body})
		return nil
	})
	return out, err
}

// leader is somebody of the school leadership; set is when she saved her signature.
type leader struct {
	id, name, function string
	picture            bool
	set                time.Time
}

func readLeaders(ctx context.Context, tx pgx.Tx, now time.Time) ([]leader, error) {
	rows, err := tx.Query(ctx, `SELECT u.user_id::text, u.first_name || ' ' || u.last_name, coalesce(g.function, ''), g.signature_sealed IS NOT NULL, coalesce(g.set_at, 'epoch')
		FROM users u LEFT JOIN letter_signatures g USING (user_id) WHERE roles_at(u.user_id, u.roles, $1) & $2 <> 0 AND u.status = 'ACTIVE' ORDER BY u.last_name, u.first_name, u.user_id`,
		now, int32(authz.RoleSchoolAdmin))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (l leader, err error) {
		return l, r.Scan(&l.id, &l.name, &l.function, &l.picture, &l.set)
	})
}

func leaderProtos(list []leader) (out []*corev1.LetterSigner) {
	for _, l := range list {
		out = append(out, &corev1.LetterSigner{UserId: l.id, Name: l.name, HasSignature: l.picture})
	}
	return out
}

// readSigners reads who signs for which site, "" for the others; whoever no longer belongs to the leadership signs for none.
func readSigners(ctx context.Context, tx pgx.Tx, leaders []leader) (map[string]string, error) {
	rows, err := tx.Query(ctx, `SELECT coalesce(site_id::text, ''), user_id::text FROM letter_signers`)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	var site, user string
	_, err = pgx.ForEachRow(rows, []any{&site, &user}, func() error {
		if slices.ContainsFunc(leaders, func(l leader) bool { return l.id == user }) {
			out[site] = user
		}
		return nil
	})
	return out, err
}

func siteProtos(ctx context.Context, tx pgx.Tx) (out []*corev1.LetterSite, err error) {
	sites, err := people.Sites(ctx, tx)
	for _, s := range sites {
		out = append(out, &corev1.LetterSite{Id: s.ID, Name: s.Name})
	}
	return out, err
}

// GetLetterSettings reads the settings of the letters.
func (s *Service) GetLetterSettings(ctx context.Context, _ *corev1.GetLetterSettingsRequest) (*corev1.GetLetterSettingsResponse, error) {
	out := &corev1.GetLetterSettingsResponse{Placeholders: words}
	return out, s.run.Read(ctx, "reading the settings of the letters", func(tx pgx.Tx, now time.Time) (err error) {
		if out.Templates, err = readTemplates(ctx, tx); err != nil {
			return err
		}
		if out.Sites, err = siteProtos(ctx, tx); err != nil {
			return err
		}
		leaders, err := readLeaders(ctx, tx, now)
		if err != nil {
			return err
		}
		out.Leaders = leaderProtos(leaders)
		signers, err := readSigners(ctx, tx, leaders)
		if err != nil {
			return err
		}
		for site, user := range signers {
			out.Signers = append(out.Signers, &corev1.LetterSiteSigner{SiteId: site, UserId: user})
		}
		slices.SortFunc(out.Signers, func(a, b *corev1.LetterSiteSigner) int { return strings.Compare(a.SiteId, b.SiteId) })
		return tx.QueryRow(ctx, `SELECT trial_months, letter_years, window_left, row_version FROM letter_settings`).Scan(&out.TrialMonths, &out.LetterYears, &out.WindowLeft, &out.Version)
	})
}

// logSetting writes that a setting changed.
func logSetting(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, field, before, after string) error {
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.LetterSettingsChanged, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
		Field: field, Before: before, After: after})
}

// cleanTemplate checks a template and returns it as it is stored.
func cleanTemplate(t *corev1.LetterTemplate) (name string, texts []*corev1.LetterText, err error) {
	if name, err = command.Name("name", t.GetName(), 80); err != nil {
		return "", nil, err
	}
	seen := map[string]bool{}
	for _, x := range t.GetTexts() {
		l := x.GetLocale()
		if !slices.Contains(i18n.Locales, i18n.Locale(l)) || seen[l] {
			return "", nil, command.Invalid("locale")
		}
		seen[l] = true
		c, err := cleanText(x)
		if err != nil {
			return "", nil, err
		}
		c.Locale, texts = l, append(texts, c)
	}
	if !seen[string(i18n.DeCH)] {
		err = command.Invalid("locale")
	}
	return name, texts, err
}

// cleanText checks the title and the text and their placeholders.
func cleanText(x *corev1.LetterText) (*corev1.LetterText, error) {
	title, err := command.Name("title", x.GetTitle(), 160)
	if err != nil || strings.ContainsAny(title, "\r\n") {
		return nil, command.Invalid("title")
	}
	body, err := command.Name("body", strings.ReplaceAll(x.GetBody(), "\r\n", "\n"), 4000)
	if err != nil {
		return nil, err
	}
	_, err = used(title, body)
	return &corev1.LetterText{Title: title, Body: body}, err
}

// holdTemplate locks a template as the caller saw it and returns its name: NOT_FOUND "template" for none, ABORTED "stale" for another version.
func holdTemplate(ctx context.Context, tx pgx.Tx, id string, seen int64) (name string, err error) {
	var version int64
	err = tx.QueryRow(ctx, `SELECT name, row_version FROM letter_templates WHERE template_id = nullif($1, '')::uuid FOR UPDATE`, id).Scan(&name, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", command.Missing("template")
	}
	if err == nil && version != seen {
		return "", command.Stale()
	}
	return name, err
}

// SaveLetterTemplate adds or changes a template.
func (s *Service) SaveLetterTemplate(ctx context.Context, req *corev1.SaveLetterTemplateRequest) (*corev1.SaveLetterTemplateResponse, error) {
	name, texts, err := cleanTemplate(req.GetTemplate())
	if err != nil {
		return nil, err
	}
	out := &corev1.SaveLetterTemplateResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SaveLetterTemplate", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		before, err := "", error(nil)
		if given := req.GetTemplate().GetId(); given == "" {
			err = tx.QueryRow(ctx, `INSERT INTO letter_templates (name) VALUES ($1) RETURNING template_id::text`, name).Scan(&out.Id)
		} else {
			out.Id = command.Canonical(given)
			if before, err = holdTemplate(ctx, tx, out.Id, req.GetTemplate().GetVersion()); err != nil {
				return err
			}
			if err := usedForCommunes(ctx, tx, out.Id, texts); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE letter_templates SET name = $2, row_version = row_version + 1 WHERE template_id = $1::uuid`, out.Id, name)
		}
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return status.Error(codes.AlreadyExists, "name")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM letter_template_texts WHERE template_id = $1::uuid`, out.Id); err != nil {
			return err
		}
		for _, x := range texts {
			if _, err := tx.Exec(ctx, `INSERT INTO letter_template_texts (template_id, locale, title, body) VALUES ($1::uuid, $2, $3, $4)`, out.Id, x.Locale, x.Title, x.Body); err != nil {
				return err
			}
		}
		if err := logSetting(ctx, tx, now, p, "letter_template", before, name); err != nil {
			return err
		}
		return changed(ctx, tx, now)
	})
}

// usedForCommunes refuses a text that says more than a commune gets, for a template that is in use for the confirmations.
func usedForCommunes(ctx context.Context, tx pgx.Tx, id string, texts []*corev1.LetterText) error {
	r, err := readRules(ctx, tx, true)
	if err != nil || !r.on() {
		return err
	}
	for _, kind := range []string{kindSchool, kindExit} {
		if r.template(kind) != id {
			continue
		}
		if err := fits(texts, kind); err != nil {
			return err
		}
	}
	return nil
}

// RemoveLetterTemplate removes a template; what was written with it stays.
func (s *Service) RemoveLetterTemplate(ctx context.Context, req *corev1.RemoveLetterTemplateRequest) (*corev1.RemoveLetterTemplateResponse, error) {
	out := &corev1.RemoveLetterTemplateResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "RemoveLetterTemplate", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		id := command.Canonical(req.GetId())
		name, err := holdTemplate(ctx, tx, id, req.GetVersion())
		if err != nil {
			return err
		}
		if r, err := readRules(ctx, tx, true); err != nil {
			return err
		} else if r.on() && (id == r.school || id == r.exit) {
			return command.Refused("in_use")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM letter_templates WHERE template_id = $1::uuid`, id); err != nil {
			return err
		}
		if err := logSetting(ctx, tx, now, p, "letter_template", name, ""); err != nil {
			return err
		}
		return changed(ctx, tx, now)
	})
}

// SaveLetterRules saves who signs, where the window of the envelopes is, and how long a trial child and the letters of a child who has left are kept.
func (s *Service) SaveLetterRules(ctx context.Context, req *corev1.SaveLetterRulesRequest) (*corev1.SaveLetterRulesResponse, error) {
	months := req.GetTrialMonths()
	if months < 1 || months > 60 {
		return nil, command.Invalid("trial_months")
	}
	years := req.GetLetterYears()
	if years < 0 || years > 50 {
		return nil, command.Invalid("letter_years")
	}
	out := &corev1.SaveLetterRulesResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SaveLetterRules", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		var old, oldYears int32
		var wasLeft bool
		var version int64
		if err := tx.QueryRow(ctx, `SELECT trial_months, letter_years, window_left, row_version FROM letter_settings FOR UPDATE`).Scan(&old, &oldYears, &wasLeft, &version); err != nil {
			return err
		}
		if version != req.GetVersion() {
			return command.Stale()
		}
		leaders, err := readLeaders(ctx, tx, now)
		if err != nil {
			return err
		}
		sites, err := people.Sites(ctx, tx)
		if err != nil {
			return err
		}
		next := map[string]string{}
		for _, x := range req.GetSigners() {
			site, user := command.Canonical(x.GetSiteId()), command.Canonical(x.GetUserId())
			if _, twice := next[site]; twice || x.GetSiteId() != "" && !slices.ContainsFunc(sites, func(r people.Ref) bool { return r.ID == site }) {
				return command.Invalid("site_id")
			}
			if !slices.ContainsFunc(leaders, func(l leader) bool { return l.id == user }) {
				return command.Invalid("user_id")
			}
			next[site] = user
		}
		if months < old {
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM trial_children WHERE student_id IS NULL AND (last_day + make_interval(months => $1))::date <= $2::date + 1`,
				months, command.ISO(command.Today(now))).Scan(&out.Deletes); err != nil {
				return err
			}
		}
		if years < oldYears {
			gone, _, err := over(ctx, tx, int(years), command.Today(now).AddDate(0, 0, 1))
			if err != nil {
				return err
			}
			out.DeletesLetters = int32(len(gone))
		}
		if out.Deletes != 0 && out.Deletes != req.GetConfirmedDeletions() || out.DeletesLetters != 0 && out.DeletesLetters != req.GetConfirmedLetters() {
			return command.ErrNothing
		}
		out.Deletes, out.DeletesLetters = 0, 0
		if _, err := tx.Exec(ctx, `UPDATE letter_settings SET trial_months = $1, letter_years = $2, window_left = $3, row_version = row_version + 1`, months, years, req.GetWindowLeft()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM letter_signers`); err != nil {
			return err
		}
		for site, user := range next {
			if _, err := tx.Exec(ctx, `INSERT INTO letter_signers (site_id, user_id) VALUES (nullif($1, '')::uuid, $2::uuid)`, site, user); err != nil {
				return err
			}
		}
		if err := logSetting(ctx, tx, now, p, "letter_signers", "", strconv.Itoa(len(next))); err != nil {
			return err
		}
		for _, x := range []struct{ field, before, after string }{
			{"letter_trial_months", strconv.Itoa(int(old)), strconv.Itoa(int(months))}, {"letter_years", strconv.Itoa(int(oldYears)), strconv.Itoa(int(years))},
			{"letter_window", windowText(wasLeft), windowText(req.GetWindowLeft())},
		} {
			if x.before == x.after {
				continue
			}
			if err := logSetting(ctx, tx, now, p, x.field, x.before, x.after); err != nil {
				return err
			}
		}
		return changed(ctx, tx, now)
	})
}

func windowText(left bool) string {
	if left {
		return "left"
	}
	return "right"
}

// GetOwnSignature reads what the caller signs with.
func (s *Service) GetOwnSignature(ctx context.Context, _ *corev1.GetOwnSignatureRequest) (*corev1.GetOwnSignatureResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.GetOwnSignatureResponse{}
	return out, s.run.Read(ctx, "reading the own signature", func(tx pgx.Tx, now time.Time) error {
		var err error
		if out.Signs, out.Leads, err = ownSignature(ctx, tx, now, p); err != nil {
			return err
		}
		var stored []byte
		var function string
		err = tx.QueryRow(ctx, `SELECT function, signature_sealed FROM letter_signatures WHERE user_id = $1::uuid`, p.UserID).Scan(&function, &stored)
		if out.Signs {
			out.Function = function
		}
		if errors.Is(err, pgx.ErrNoRows) || err == nil && stored == nil {
			return nil
		}
		if err != nil {
			return err
		}
		if out.Picture, err = s.unseal(stored, p.UserID, "signature"); err != nil {
			out.Unreadable = true
		}
		return nil
	})
}

// SaveOwnSignature saves what the caller signs with; nobody does it for somebody else. The function is a matter of the school leadership. Whoever signs nothing
// any more stores nothing new, but takes the picture away that is there.
func (s *Service) SaveOwnSignature(ctx context.Context, req *corev1.SaveOwnSignatureRequest) (*corev1.SaveOwnSignatureResponse, error) {
	function, err := command.Text("function", req.GetFunction(), 80)
	if err != nil || strings.ContainsAny(function, "\r\n") {
		return nil, command.Invalid("function")
	}
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	var stored []byte
	if len(req.GetPicture()) > 0 {
		if s.keys == nil {
			return nil, errKeys
		}
		if len(req.GetPicture()) > maxPicture {
			return nil, command.Invalid("picture")
		}
		drawn, err := pictures.Redraw(ctx, req.GetPicture(), signatureSide)
		if err != nil {
			return nil, command.Invalid("picture")
		}
		if stored, err = s.keys.Seal(drawn.JPEG, crypto.AAD(p.UserID, "signature")); err != nil {
			return nil, s.run.Done("sealing a signature", err)
		}
	}
	out := &corev1.SaveOwnSignatureResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SaveOwnSignature", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		signs, leads, err := ownSignature(ctx, tx, now, p)
		if err == nil && !signs && req.GetRemovePicture() && stored == nil {
			signs, err = storedPicture(ctx, tx, p.UserID)
		}
		switch {
		case err != nil:
			return err
		case !signs:
			return status.Error(codes.PermissionDenied, "own_signature")
		case !leads && function != "":
			return command.Invalid("function")
		}
		var has bool
		if err := tx.QueryRow(ctx, `
			INSERT INTO letter_signatures AS g (user_id, function, signature_sealed, set_at) VALUES ($1::uuid, $2, $3, $5)
			ON CONFLICT (user_id) DO UPDATE SET function = $2, set_at = $5, signature_sealed = CASE WHEN $3::bytea IS NOT NULL THEN $3::bytea WHEN $4 THEN NULL ELSE g.signature_sealed END
			RETURNING signature_sealed IS NOT NULL`, p.UserID, function, stored, req.GetRemovePicture(), now).Scan(&has); err != nil {
			return err
		}
		e := audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.LetterSettingsChanged, SubjectKind: audit.KindStaff, SubjectID: p.UserID, Field: "letter_signature"}
		if has {
			e.After = "set"
		}
		if err := audit.Append(ctx, tx, now, e); err != nil {
			return err
		}
		return changed(ctx, tx, now)
	})
}

// signature is the picture of a signer for the page; nil without one.
func (s *Service) signature(ctx context.Context, tx pgx.Tx, l leader) (*pdf.Picture, error) {
	if !l.picture {
		return nil, nil
	}
	var stored []byte
	// Only the picture that was there when the letter was put together: she may have saved another one since.
	err := tx.QueryRow(ctx, `SELECT signature_sealed FROM letter_signatures WHERE user_id = $1::uuid AND set_at = $2 AND signature_sealed IS NOT NULL`, l.id, l.set).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, command.Stale()
	}
	if err != nil {
		return nil, err
	}
	file, err := s.unseal(stored, l.id, "signature")
	if err != nil {
		return nil, err
	}
	size, err := jpeg.DecodeConfig(bytes.NewReader(file))
	if err != nil {
		return nil, ErrUnreadable
	}
	return &pdf.Picture{JPEG: file, Width: size.Width, Height: size.Height}, nil
}
