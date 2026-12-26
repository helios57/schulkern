package comm

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// fileTypes are the media types a school may allow, in the order the settings list them.
var fileTypes = []string{"application/pdf", "image/jpeg", "image/png"}

// maxMegabytes is the largest limit a school may set for a file.
const maxMegabytes = 25

// The longest name and description of a photo audience.
const (
	maxAudienceName = 40
	maxAudienceText = 120
)

// SettingsService implements CommSettingsService.
type SettingsService struct {
	commv1.UnimplementedCommSettingsServiceServer
	*Service
}

// rules are the settings of the communication.
type rules struct {
	types     []string
	maxMB     int
	separate  bool // conferences of separated parents
	photos    []photoAudience
	phoneList bool   // the school offers the list *Telefonnummern zum Abmachen*
	phonePer  string // whom a list is for: perLevel or perClass
	phoneMost int    // how many entries a child can have
	quiet     quiet
	replies   []autoText // the automatic answers of teachers who are away
	careNotes bool       // the care of a level reads the notes of its children (noteSight)
	version   int64
}

// autoText is the automatic answer in one language.
type autoText struct{ locale, body string }

func readReplies(ctx context.Context, db querier) ([]autoText, error) {
	rows, err := db.Query(ctx, `SELECT locale, body FROM auto_replies ORDER BY array_position(ARRAY['de-CH', 'fr-CH', 'it-CH', 'en'], locale)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (a autoText, err error) { return a, r.Scan(&a.locale, &a.body) })
}

// photoAudience is an audience of the photo consent as the school offers it.
type photoAudience struct {
	reach, name, description string
	offered                  bool
	version                  int32
}

func readPhotoAudiences(ctx context.Context, db querier, lock string) ([]photoAudience, error) {
	rows, err := db.Query(ctx, `SELECT reach, name, description, offered, text_version FROM photo_audiences ORDER BY position`+lock)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (a photoAudience, err error) {
		return a, r.Scan(&a.reach, &a.name, &a.description, &a.offered, &a.version)
	})
}

// readRules reads the settings and the audiences; with lock (" FOR UPDATE") nobody consents to an audience meanwhile, so whoever is asked again
// is everybody who had agreed.
func readRules(ctx context.Context, db querier, lock string) (r rules, err error) {
	err = db.QueryRow(ctx, `SELECT attachment_types, attachment_max_mb, separate_conferences, phone_list, phone_list_per, phone_list_entries, care_notes, row_version FROM comm_settings`+lock).
		Scan(&r.types, &r.maxMB, &r.separate, &r.phoneList, &r.phonePer, &r.phoneMost, &r.careNotes, &r.version)
	slices.SortFunc(r.types, func(a, b string) int { return slices.Index(fileTypes, a) - slices.Index(fileTypes, b) })
	if err == nil {
		r.photos, err = readPhotoAudiences(ctx, db, lock)
	}
	if err == nil {
		r.quiet, err = readSchoolQuiet(ctx, db)
	}
	if err == nil {
		r.replies, err = readReplies(ctx, db)
	}
	return r, err
}

func (r rules) wire() *commv1.CommSettings {
	out := &commv1.CommSettings{Version: r.version, AttachmentTypes: r.types, AttachmentMaxMb: int32(r.maxMB), SeparateConferences: r.separate, PhoneList: r.phoneList,
		PhoneListPer: phonePers[r.phonePer], PhoneListEntries: int32(r.phoneMost), QuietHours: r.quiet.wire(), CareNotes: &r.careNotes}
	for _, a := range r.replies {
		out.AutoReplies = append(out.AutoReplies, &commv1.AutoReply{Locale: a.locale, Text: a.body})
	}
	for _, a := range r.photos {
		out.PhotoAudiences = append(out.PhotoAudiences, &commv1.PhotoAudience{Reach: reaches[a.reach], Name: a.name, Description: a.description, Offered: a.offered, TextVersion: a.version})
	}
	return out
}

// text is the settings as the audit trail stores them.
func (r rules) text() string {
	short := make([]string, len(r.types))
	for i, t := range r.types {
		_, short[i], _ = strings.Cut(t, "/")
	}
	audiences := make([]string, len(r.photos))
	for i, a := range r.photos {
		audiences[i] = a.name + " (" + a.description + ") " + strconv.FormatBool(a.offered)
	}
	return "files=" + strings.Join(short, ",") + "; mb=" + strconv.Itoa(r.maxMB) + "; separate=" + strconv.FormatBool(r.separate) + "; phones=" + strconv.FormatBool(r.phoneList) + "; phones_per=" + strings.ToLower(r.phonePer) + "; phones_most=" + strconv.Itoa(r.phoneMost) + "; photos=" + strings.Join(audiences, ", ") + "; care_notes=" + strconv.FormatBool(r.careNotes) + "; quiet=" + r.quiet.text()
}

// GetCommSettings reads the settings.
func (s SettingsService) GetCommSettings(ctx context.Context, _ *commv1.GetCommSettingsRequest) (*commv1.GetCommSettingsResponse, error) {
	out := &commv1.GetCommSettingsResponse{}
	return out, s.read(ctx, "reading the settings", func(tx pgx.Tx, _ session.Principal, _ time.Time) error {
		r, err := readRules(ctx, tx, "")
		out.Settings = r.wire()
		return err
	})
}

// SaveCommSettings saves the settings.
func (s SettingsService) SaveCommSettings(ctx context.Context, req *commv1.SaveCommSettingsRequest) (*commv1.SaveCommSettingsResponse, error) {
	out := &commv1.SaveCommSettingsResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SaveCommSettings", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		next, err := parseRules(req.GetSettings())
		if err != nil {
			return err
		}
		old, err := readRules(ctx, tx, " FOR UPDATE")
		if err != nil {
			return err
		}
		if old.version != req.GetSettings().GetVersion() {
			return errStale()
		}
		if req.GetSettings().GetQuietHours() == nil {
			next.quiet = old.quiet // a page from before the quiet hours
		}
		if len(req.GetSettings().GetAutoReplies()) == 0 {
			next.replies = old.replies
		}
		if next.phonePer == "" {
			next.phonePer, next.phoneMost = old.phonePer, old.phoneMost // a page from before the two settings
		}
		if req.GetSettings().CareNotes == nil {
			next.careNotes = old.careNotes
		}
		words := func(r rules) string {
			var list []string
			for _, a := range r.replies {
				list = append(list, a.locale+": "+a.body)
			}
			return strings.Join(list, " | ")
		}
		if next.text() == old.text() && words(next) == words(old) {
			out.Settings = old.wire()
			return nil
		}
		// Another name or description says something else than what the families agreed to.
		renewed := []string{}
		for i, a := range next.photos {
			if o := old.photos[i]; o.name != a.name || o.description != a.description {
				renewed = append(renewed, a.reach)
			}
		}
		asked, err := consentsTo(ctx, tx, now, renewed)
		if err != nil {
			return err
		}
		if out.Ending = childrenOf(asked); out.Ending > 0 && !req.GetEndConsents() {
			return errAsk
		}
		out.Ending = 0
		next.version = old.version + 1
		if _, err := tx.Exec(ctx, `UPDATE comm_settings SET attachment_types = $1, attachment_max_mb = $2, separate_conferences = $3, phone_list = $4, phone_list_per = $5, phone_list_entries = $6, care_notes = $7, row_version = $8`,
			next.types, next.maxMB, next.separate, next.phoneList, next.phonePer, next.phoneMost, next.careNotes, next.version); err != nil {
			return err
		}
		for _, a := range next.photos {
			if _, err := tx.Exec(ctx, `UPDATE photo_audiences SET name = $2, description = $3, offered = $4,
				text_version = text_version + CASE WHEN name <> $2 OR description <> $3 THEN 1 ELSE 0 END WHERE reach = $1`, a.reach, a.name, a.description, a.offered); err != nil {
				return err
			}
		}
		if err := schoolQuiet(ctx, tx, now, p, old.quiet, next.quiet); err != nil {
			return err
		}
		for _, a := range next.replies {
			if _, err := tx.Exec(ctx, `UPDATE auto_replies SET body = $2 WHERE locale = $1`, a.locale, a.body); err != nil {
				return err
			}
		}
		outside, err := column(ctx, tx, `SELECT student_id::text FROM photo_takedowns WHERE done_at IS NULL ORDER BY student_id`)
		if err != nil {
			return err
		}
		if err := publicPhotos(ctx, tx, now, outside); err != nil {
			return err
		}
		if err := send(ctx, tx, now, p.UserID, KindPhotoAsk, audit.SchoolID, notify.Params{}, asked); err != nil {
			return err
		}
		if old.phoneList && (!next.phoneList || next.phonePer != old.phonePer) {
			// The list is over or for other readers, and so is every release: the parents are told and asked again.
			if err := stopPhones(ctx, tx, now, p.UserID); err != nil {
				return err
			}
		}
		for _, change := range [][3]string{{"comm", old.text(), next.text()}, {"auto_replies", words(old), words(next)}} {
			if change[1] == change[2] {
				continue
			}
			if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged,
				SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: change[0], Before: change[1], After: change[2]}); err != nil {
				return err
			}
		}
		if next, err = readRules(ctx, tx, ""); err != nil {
			return err
		}
		out.Settings = next.wire()
		return announce(ctx, tx, now, audit.SchoolID, &commv1.CommSettingsChanged{}, nil, events.ScopeSchool)
	}, func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		r, err := readRules(ctx, tx, "")
		out.Settings = r.wire()
		return err
	})
}

// consentsTo are the guardians who may consent for the children with a photo consent for one of the audiences, or with one that waits for the office.
func consentsTo(ctx context.Context, tx pgx.Tx, now time.Time, audiences []string) ([]recipient, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT g.user_id::text, sg.student_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.valid_period @> $1::date AND may_consent(g.user_id, sg.student_id, $1::date)
		  AND EXISTS (SELECT 1 FROM unnest($2::text[]) r WHERE photo_consent(sg.student_id, r, $1::date)
		       OR EXISTS (SELECT 1 FROM permission_waiting($1::date) q JOIN permission_topics t USING (topic_id) WHERE q.student_id = sg.student_id AND t.reach = r AND q.choice > 0)) ORDER BY 2, 1`, iso(dayOf(now)), audiences)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x recipient, err error) {
		return x, r.Scan(&x.user, &x.student)
	})
}

func parseRules(in *commv1.CommSettings) (rules, error) {
	r := rules{maxMB: int(in.GetAttachmentMaxMb()), separate: in.GetSeparateConferences(), phoneList: in.GetPhoneList(), careNotes: in.GetCareNotes()}
	for _, t := range fileTypes {
		if slices.Contains(in.GetAttachmentTypes(), t) {
			r.types = append(r.types, t)
		}
	}
	if len(r.types) == 0 || len(r.types) != len(in.GetAttachmentTypes()) {
		return r, invalid("attachment_types")
	}
	if r.maxMB < 1 || r.maxMB > maxMegabytes {
		return r, invalid("attachment_max_mb")
	}
	if in.GetPhoneListPer() != commv1.PhoneListPer_PHONE_LIST_PER_UNSPECIFIED {
		for word, per := range phonePers {
			if per == in.GetPhoneListPer() {
				r.phonePer = word
			}
		}
		if r.phonePer == "" {
			return r, invalid("phone_list_per")
		}
		if r.phoneMost = int(in.GetPhoneListEntries()); r.phoneMost < 1 || r.phoneMost > maxPhoneEntries {
			return r, invalid("phone_list_entries")
		}
	}
	for i, l := range i18n.Locales {
		if len(in.GetAutoReplies()) == 0 {
			break // a page from before the absences
		}
		if len(in.GetAutoReplies()) != len(i18n.Locales) || in.GetAutoReplies()[i].GetLocale() != string(l) {
			return r, invalid("auto_replies")
		}
		body := paragraphs(in.GetAutoReplies()[i].GetText())
		if body == "" || tooLong(body, MaxMessage) {
			return r, invalid("auto_replies")
		}
		r.replies = append(r.replies, autoText{locale: string(l), body: body})
	}
	if in.GetQuietHours() != nil {
		var err error
		if r.quiet, err = parseQuiet(in.GetQuietHours()); err != nil {
			return r, err
		}
	}
	for _, reach := range []string{reachClass, reachSchool, reachPublic} {
		i := slices.IndexFunc(in.GetPhotoAudiences(), func(a *commv1.PhotoAudience) bool { return a.GetReach() == reaches[reach] })
		if i < 0 || len(in.GetPhotoAudiences()) != len(reaches) {
			return r, invalid("photo_audiences")
		}
		x := in.GetPhotoAudiences()[i]
		a := photoAudience{reach: reach, name: line(x.GetName()), description: line(x.GetDescription()), offered: x.GetOffered()}
		twice := slices.ContainsFunc(r.photos, func(o photoAudience) bool { return o.name == a.name })
		if a.name == "" || twice || tooLong(a.name, maxAudienceName) || tooLong(a.description, maxAudienceText) {
			return r, invalid("photo_audiences")
		}
		r.photos = append(r.photos, a)
	}
	return r, nil
}
