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
	separate  bool // conferences of separated parents
	phoneList bool // the school offers phone lists
	version   int64
}

func readRules(ctx context.Context, db querier, lock string) (r rules, err error) {
	err = db.QueryRow(ctx, `SELECT attachment_types, attachment_max_mb, separate_conferences, phone_list, row_version FROM comm_settings`+lock).
		Scan(&r.types, &r.maxMB, &r.separate, &r.phoneList, &r.version)
	slices.SortFunc(r.types, func(a, b string) int { return slices.Index(fileTypes, a) - slices.Index(fileTypes, b) })
	return r, err
}

func (r rules) wire() *commv1.CommSettings {
	return &commv1.CommSettings{Version: r.version, AttachmentTypes: r.types, AttachmentMaxMb: int32(r.maxMB), SeparateConferences: r.separate, PhoneList: r.phoneList}
}

// text is the settings as the audit trail stores them.
func (r rules) text() string {
	short := make([]string, len(r.types))
	for i, t := range r.types {
		_, short[i], _ = strings.Cut(t, "/")
	}
	return "files=" + strings.Join(short, ",") + "; mb=" + strconv.Itoa(r.maxMB) + "; separate=" + strconv.FormatBool(r.separate) + "; phones=" + strconv.FormatBool(r.phoneList)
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
		next.version = old.version + 1
		if _, err := tx.Exec(ctx, `UPDATE comm_settings SET attachment_types = $1, attachment_max_mb = $2, separate_conferences = $3, phone_list = $4, row_version = $5`,
			next.types, next.maxMB, next.separate, next.phoneList, next.version); err != nil {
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
		out.Settings = next.wire()
		return announce(ctx, tx, now, audit.SchoolID, &commv1.CommSettingsChanged{}, nil, events.ScopeSchool)
	}, func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		r, err := readRules(ctx, tx, "")
		out.Settings = r.wire()
		return err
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
	return r, nil
}
