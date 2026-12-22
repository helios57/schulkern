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
	phoneList bool // the school offers phone lists
	version   int64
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
	err = db.QueryRow(ctx, `SELECT attachment_types, attachment_max_mb, separate_conferences, phone_list, row_version FROM comm_settings`+lock).
		Scan(&r.types, &r.maxMB, &r.separate, &r.phoneList, &r.version)
	slices.SortFunc(r.types, func(a, b string) int { return slices.Index(fileTypes, a) - slices.Index(fileTypes, b) })
	if err == nil {
		r.photos, err = readPhotoAudiences(ctx, db, lock)
	}
	return r, err
}

func (r rules) wire() *commv1.CommSettings {
	out := &commv1.CommSettings{Version: r.version, AttachmentTypes: r.types, AttachmentMaxMb: int32(r.maxMB), SeparateConferences: r.separate, PhoneList: r.phoneList}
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
	return "files=" + strings.Join(short, ",") + "; mb=" + strconv.Itoa(r.maxMB) + "; separate=" + strconv.FormatBool(r.separate) + "; phones=" + strconv.FormatBool(r.phoneList) + "; photos=" + strings.Join(audiences, ", ")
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
		if next.text() == old.text() {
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
		if _, err := tx.Exec(ctx, `UPDATE comm_settings SET attachment_types = $1, attachment_max_mb = $2, separate_conferences = $3, phone_list = $4, row_version = $5`,
			next.types, next.maxMB, next.separate, next.phoneList, next.version); err != nil {
			return err
		}
		for _, a := range next.photos {
			if _, err := tx.Exec(ctx, `UPDATE photo_audiences SET name = $2, description = $3, offered = $4,
				text_version = text_version + CASE WHEN name <> $2 OR description <> $3 THEN 1 ELSE 0 END WHERE reach = $1`, a.reach, a.name, a.description, a.offered); err != nil {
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
		if old.phoneList && !next.phoneList {
			// The lists are over, and so is every consent to them: when the school offers them again, it asks again.
			if _, err := endPhones(ctx, tx, now, "true"); err != nil {
				return err
			}
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged,
			SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "comm", Before: old.text(), After: next.text()}); err != nil {
			return err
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

// consentsTo are the guardians who may consent for the children with a photo consent for one of the audiences.
func consentsTo(ctx context.Context, tx pgx.Tx, now time.Time, audiences []string) ([]recipient, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT g.user_id::text, sg.student_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.valid_period @> $1::date AND may_consent(g.user_id, sg.student_id, $1::date)
		  AND EXISTS (SELECT 1 FROM unnest($2::text[]) r WHERE photo_consent(sg.student_id, r, $1::date)) ORDER BY 2, 1`, iso(dayOf(now)), audiences)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x recipient, err error) {
		return x, r.Scan(&x.user, &x.student)
	})
}

func parseRules(in *commv1.CommSettings) (rules, error) {
	r := rules{maxMB: int(in.GetAttachmentMaxMb()), separate: in.GetSeparateConferences(), phoneList: in.GetPhoneList()}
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
