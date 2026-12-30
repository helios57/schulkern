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
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// fileTypes are the media types a school may allow, in the order the settings list them.
var fileTypes = []string{"application/pdf", "image/jpeg", "image/png"}

// maxMegabytes is the largest limit a school may set for a file.
const maxMegabytes = 25

// SettingsService implements CommSettingsService.
type SettingsService struct {
	commv1.UnimplementedCommSettingsServiceServer
	*Service
}

// rules are the settings of the communication.
type rules struct {
	types     []string
	maxMB     int
	phoneList bool   // the school offers the list *Telefonnummern zum Abmachen*
	phonePer  string // whom a list is for: perLevel or perClass
	phoneMost int    // how many entries a child can have
	quiet     quiet
	careNotes bool // the care of a level reads the notes of its children (noteSight)
	version   int64
}

// readRules reads the settings, with lock (" FOR UPDATE") for a change.
func readRules(ctx context.Context, db querier, lock string) (r rules, err error) {
	err = db.QueryRow(ctx, `SELECT attachment_types, attachment_max_mb, phone_list, phone_list_per, phone_list_entries, care_notes, `+quietColumns+`, row_version FROM comm_settings`+lock).
		Scan(&r.types, &r.maxMB, &r.phoneList, &r.phonePer, &r.phoneMost, &r.careNotes, &r.quiet.from, &r.quiet.until, &r.quiet.weekend, &r.version)
	slices.SortFunc(r.types, func(a, b string) int { return slices.Index(fileTypes, a) - slices.Index(fileTypes, b) })
	return r, err
}

func (r rules) wire() *commv1.CommSettings {
	return &commv1.CommSettings{Version: r.version, AttachmentTypes: r.types, AttachmentMaxMb: int32(r.maxMB), PhoneList: r.phoneList,
		PhoneListPer: phonePers[r.phonePer], PhoneListEntries: int32(r.phoneMost), QuietHours: r.quiet.wire(), CareNotes: &r.careNotes}
}

// text is the settings as the audit trail stores them.
func (r rules) text() string {
	short := make([]string, len(r.types))
	for i, t := range r.types {
		_, short[i], _ = strings.Cut(t, "/")
	}
	return "files=" + strings.Join(short, ",") + "; mb=" + strconv.Itoa(r.maxMB) + "; phones=" + strconv.FormatBool(r.phoneList) + "; phones_per=" + strings.ToLower(r.phonePer) + "; phones_most=" + strconv.Itoa(r.phoneMost) + "; care_notes=" + strconv.FormatBool(r.careNotes) + "; quiet=" + r.quiet.text()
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
		if next.phonePer == "" {
			next.phonePer, next.phoneMost = old.phonePer, old.phoneMost // a page from before the two settings
		}
		if req.GetSettings().CareNotes == nil {
			next.careNotes = old.careNotes
		}
		if next.text() == old.text() {
			out.Settings = old.wire()
			return nil
		}
		next.version = old.version + 1
		if _, err := tx.Exec(ctx, `UPDATE comm_settings SET attachment_types = $1, attachment_max_mb = $2, phone_list = $3, phone_list_per = $4, phone_list_entries = $5, care_notes = $6,
			quiet_from = NULLIF($7, '')::time, quiet_until = NULLIF($8, '')::time, quiet_weekend = $9, row_version = $10`,
			next.types, next.maxMB, next.phoneList, next.phonePer, next.phoneMost, next.careNotes, next.quiet.from, next.quiet.until, next.quiet.weekend, next.version); err != nil {
			return err
		}
		if err := tellQuiet(ctx, tx, now, p.UserID, old.quiet, next.quiet); err != nil {
			return err
		}
		if old.phoneList && (!next.phoneList || next.phonePer != old.phonePer) {
			// The list is over or for other readers, and so is every release: the parents are told and asked again.
			if err := stopPhones(ctx, tx, now, p.UserID); err != nil {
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

func parseRules(in *commv1.CommSettings) (rules, error) {
	r := rules{maxMB: int(in.GetAttachmentMaxMb()), phoneList: in.GetPhoneList(), careNotes: in.GetCareNotes()}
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
	if in.GetQuietHours() != nil {
		var err error
		if r.quiet, err = parseQuiet(in.GetQuietHours()); err != nil {
			return r, err
		}
	}
	return r, nil
}
