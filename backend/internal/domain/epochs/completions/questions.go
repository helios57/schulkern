package completions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The questions of the weekly and the epoch reflection as a setting of the school (slice 2F.11; REQ-CUST-ACAD-057; UJ-17.S94, E94;
// PROFILES §3, "Questions of the reflection: set"; DATA-MODEL §4 reflection_catalogs): the scale and the statements of the weekly
// reflection and the questions of the epoch reflection. A save adds a version and never changes an earlier one, so an answer, kept
// as the position of its entry, keeps the wording it was given to. An entry is a built-in text, named by its key and shown in the
// reader's language, or a text of the school. The text of a built-in key never changes once it is rolled out; another wording gets
// another key.

// QuestionsEventType is the live event of a change of the questions (scope school).
const QuestionsEventType = "schulkern.epochs.v1.ReflectionCatalogChanged"

// QuestionsAuditField is the field of the audit row of a change (action SETTINGS_CHANGED, subject the school).
const QuestionsAuditField = "reflection_catalog"

// itemKind is one of the three lists: the prefix and number of its built-in texts, the most entries and the longest text.
type itemKind struct {
	key                 string
	builtIn, most, text int
}

var (
	scaleItems     = itemKind{key: "scale", builtIn: 4, most: 6, text: 30}
	statementItems = itemKind{key: "statement", builtIn: 16, most: 30, text: 200}
	questionItems  = itemKind{key: "question", builtIn: 6, most: 12, text: 300}
)

// minScale is the fewest answers a statement can have.
const minScale = 2

// questionsLock lets one transaction at a time add a version.
const questionsLock = `SELECT pg_advisory_xact_lock(hashtext('reflection_catalogs'))`

// QuestionService implements ReflectionCatalogService on the clock, the database and the command store of the completions.
type QuestionService struct {
	epochsv1.UnimplementedReflectionCatalogServiceServer
	s *Service
}

// NewQuestionService returns the service.
func NewQuestionService(s *Service) *QuestionService { return &QuestionService{s: s} }

// version is one version of the questions; id "" is the built-in set of a school that has no version yet.
type version struct {
	id  string
	set *epochsv1.StoredReflectionCatalog
}

func (v version) proto() *epochsv1.ReflectionCatalog {
	return &epochsv1.ReflectionCatalog{CatalogId: v.id, Scale: v.set.Scale, Statements: v.set.Statements, Questions: v.set.Questions}
}

func (k itemKind) keys() []*epochsv1.ReflectionItem {
	out := make([]*epochsv1.ReflectionItem, k.builtIn)
	for i := range out {
		out[i] = &epochsv1.ReflectionItem{Key: fmt.Sprintf("%s.%d", k.key, i+1)}
	}
	return out
}

// builtIn is the set a school starts with: the scale, the statements and the questions of the partner school.
func builtIn() *epochsv1.StoredReflectionCatalog {
	return &epochsv1.StoredReflectionCatalog{Scale: scaleItems.keys(), Statements: statementItems.keys(), Questions: questionItems.keys()}
}

// versionsOf reads the version that holds and those with the given IDs, by ID; the ID of the one that holds is returned with them
// ("" with the built-in set while the school has no version).
func versionsOf(ctx context.Context, db catalog.DB, ids []string) (map[string]version, string, error) {
	rows, err := db.Query(ctx, `
		SELECT catalog_id::text, payload FROM reflection_catalogs
		WHERE catalog_id::text = ANY($1) OR version = (SELECT max(version) FROM reflection_catalogs) ORDER BY version`, ids)
	if err != nil {
		return nil, "", err
	}
	found, err := pgx.CollectRows(rows, scanVersion)
	if err != nil {
		return nil, "", err
	}
	if len(found) == 0 {
		return map[string]version{"": {set: builtIn()}}, "", nil
	}
	out := make(map[string]version, len(found))
	for _, v := range found {
		out[v.id] = v
	}
	return out, found[len(found)-1].id, nil
}

func scanVersion(r pgx.CollectableRow) (version, error) {
	v := version{set: &epochsv1.StoredReflectionCatalog{}}
	var raw []byte
	if err := r.Scan(&v.id, &raw); err != nil {
		return v, err
	}
	return v, proto.Unmarshal(raw, v.set)
}

// answeredVersion is the version a caller answers: the one with the ID, or for "" the built-in set, which becomes version 1 with the
// first answer. INVALID_ARGUMENT "catalog_id" for no such version.
func answeredVersion(ctx context.Context, tx pgx.Tx, now time.Time, id string) (version, error) {
	if id == "" {
		return firstVersion(ctx, tx, now)
	}
	if !isUUID(id) {
		return version{}, status.Error(codes.InvalidArgument, "catalog_id")
	}
	rows, err := tx.Query(ctx, `SELECT catalog_id::text, payload FROM reflection_catalogs WHERE catalog_id = $1::uuid`, id)
	if err != nil {
		return version{}, err
	}
	v, err := pgx.CollectExactlyOneRow(rows, scanVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, status.Error(codes.InvalidArgument, "catalog_id")
	}
	return v, err
}

// firstVersion is version 1, the built-in set, written when it is not there yet.
func firstVersion(ctx context.Context, tx pgx.Tx, now time.Time) (version, error) {
	if _, err := tx.Exec(ctx, questionsLock); err != nil {
		return version{}, err
	}
	rows, err := tx.Query(ctx, `SELECT catalog_id::text, payload FROM reflection_catalogs WHERE version = 1`)
	if err != nil {
		return version{}, err
	}
	v, err := pgx.CollectExactlyOneRow(rows, scanVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return addVersion(ctx, tx, now, "", builtIn())
	}
	return v, err
}

// addVersion writes a set as the next version; the caller holds questionsLock. by "" is the system.
func addVersion(ctx context.Context, tx pgx.Tx, now time.Time, by string, set *epochsv1.StoredReflectionCatalog) (version, error) {
	raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(set)
	if err != nil {
		return version{}, err
	}
	v := version{set: set}
	return v, tx.QueryRow(ctx, `
		INSERT INTO reflection_catalogs (version, payload, created_by, created_at)
		SELECT coalesce(max(version), 0) + 1, $1, nullif($2, '')::uuid, $3 FROM reflection_catalogs RETURNING catalog_id::text`, raw, by, now).Scan(&v.id)
}

// GetReflectionCatalog reads the questions for the settings. See the contract in reflections.proto.
func (q *QuestionService) GetReflectionCatalog(ctx context.Context, _ *epochsv1.GetReflectionCatalogRequest) (*epochsv1.GetReflectionCatalogResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionSettings) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	found, today, err := versionsOf(ctx, q.s.db, nil)
	if err != nil {
		return nil, q.s.done("reading the questions of the reflection", err)
	}
	return &epochsv1.GetReflectionCatalogResponse{Catalog: found[today].proto(), Defaults: version{set: builtIn()}.proto()}, nil
}

// SaveReflectionCatalog saves the questions as a new version. See the contract in reflections.proto.
func (q *QuestionService) SaveReflectionCatalog(ctx context.Context, req *epochsv1.SaveReflectionCatalogRequest) (*epochsv1.SaveReflectionCatalogResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionSettings) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	opened := req.GetCatalogId()
	if opened != "" && !isUUID(opened) {
		return nil, status.Error(codes.InvalidArgument, "catalog_id")
	}
	next, err := checkQuestions(req)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.SaveReflectionCatalogResponse{}
	err = q.s.command(ctx, p, req.GetIdempotencyKey(), "SaveReflectionCatalog", out, func(tx pgx.Tx, now time.Time) error {
		if _, err := tx.Exec(ctx, questionsLock); err != nil {
			return err
		}
		found, today, err := versionsOf(ctx, tx, []string{opened})
		if err != nil {
			return err
		}
		was := found[today]
		out.SavedAt = timestamppb.New(now)
		if proto.Equal(was.set, next) {
			out.Catalog = was.proto()
			return nil
		}
		// The set that was opened must still be the one that holds, or this save would drop another person's change (DATA-MODEL §1.6).
		// The sets are compared, not the IDs: the built-in set gets its ID with the first answer of a student, which changes nothing.
		from := version{set: builtIn()}
		if opened != "" {
			from = found[opened]
		}
		if !proto.Equal(from.set, was.set) {
			return status.Error(codes.Aborted, "stale")
		}
		// The built-in set is always version 1, also when the school changes it before anyone has answered it.
		if today == "" {
			if _, err := firstVersion(ctx, tx, now); err != nil {
				return err
			}
		}
		is, err := addVersion(ctx, tx, now, p.UserID, next)
		if err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, RelatedID: is.id, Field: QuestionsAuditField, Before: questionsAudit(was.set, nil), After: questionsAudit(next, was.set)}); err != nil {
			return err
		}
		// A message of one string always marshals.
		payload, _ := proto.Marshal(&epochsv1.ReflectionCatalogChanged{CatalogId: is.id})
		out.Catalog = is.proto()
		return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeSchool}, Type: QuestionsEventType, EntityID: is.id, RowVersion: now.UnixMicro(), Payload: payload})
	})
	if err != nil {
		return nil, q.s.done("saving the questions of the reflection", err)
	}
	return out, nil
}

// questionsAudit is a set as the audit trail shows it: the size of each list and the texts of the school that `before` did not have
// (none without a `before`).
func questionsAudit(set, before *epochsv1.StoredReflectionCatalog) string {
	texts := func(c *epochsv1.StoredReflectionCatalog) (out []string) {
		for _, list := range [][]*epochsv1.ReflectionItem{c.GetScale(), c.GetStatements(), c.GetQuestions()} {
			for _, i := range list {
				if i.Text != "" {
					out = append(out, i.Text)
				}
			}
		}
		return out
	}
	had, added := map[string]bool{}, []string{}
	for _, t := range texts(before) {
		had[t] = true
	}
	for _, t := range texts(set) {
		if before != nil && !had[t] {
			added = append(added, t)
		}
	}
	// Numbers and texts always marshal.
	raw, _ := json.Marshal(struct {
		Scale      int      `json:"scale"`
		Statements int      `json:"statements"`
		Questions  int      `json:"questions"`
		Added      []string `json:"added"`
	}{len(set.Scale), len(set.Statements), len(set.Questions), added})
	return string(raw)
}

// checkQuestions validates a request and returns what it would store: every text on one line, without spaces at its ends.
func checkQuestions(req *epochsv1.SaveReflectionCatalogRequest) (*epochsv1.StoredReflectionCatalog, error) {
	if len(req.GetScale()) < minScale {
		return nil, status.Error(codes.InvalidArgument, "scale")
	}
	set := &epochsv1.StoredReflectionCatalog{}
	for _, l := range []struct {
		kind itemKind
		name string
		in   []*epochsv1.ReflectionItem
		out  *[]*epochsv1.ReflectionItem
	}{
		{scaleItems, "scale", req.GetScale(), &set.Scale},
		{statementItems, "statements", req.GetStatements(), &set.Statements},
		{questionItems, "questions", req.GetQuestions(), &set.Questions},
	} {
		if len(l.in) > l.kind.most {
			return nil, status.Error(codes.InvalidArgument, l.name)
		}
		var err error
		if *l.out, err = l.kind.check(l.in); err != nil {
			return nil, err
		}
	}
	return set, nil
}

func (k itemKind) check(list []*epochsv1.ReflectionItem) ([]*epochsv1.ReflectionItem, error) {
	known, seen := map[string]bool{}, map[string]bool{}
	for _, i := range k.keys() {
		known[i.Key] = true
	}
	var out []*epochsv1.ReflectionItem
	for _, i := range list {
		text := strings.Join(strings.Fields(i.GetText()), " ")
		switch {
		case i.GetKey() == "" && text == "":
			return nil, status.Error(codes.InvalidArgument, "item_empty")
		case i.GetKey() != "" && (text != "" || !known[i.GetKey()]):
			return nil, status.Error(codes.InvalidArgument, "item_key")
		case utf8.RuneCountInString(text) > k.text:
			return nil, status.Error(codes.InvalidArgument, "item_long")
		case seen[i.GetKey()+"\n"+text]:
			return nil, status.Error(codes.InvalidArgument, "item_double")
		}
		seen[i.GetKey()+"\n"+text] = true
		out = append(out, &epochsv1.ReflectionItem{Key: i.GetKey(), Text: text})
	}
	return out, nil
}
