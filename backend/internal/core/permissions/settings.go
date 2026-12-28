package permissions

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// What the school asks (REQ-CUST-GOV-083, UJ-17.S194): the topics with their answers, which level is asked, and whether a withdrawal holds at once.

const (
	maxName    = 80
	maxText    = 600
	maxOptions = 6
	maxTopics  = 30
)

// childNo are the children who have said no themselves, taken over or not.
const childNo = `
	SELECT topic_id, student_id FROM permission_held WHERE user_id IS NULL AND choice = 0
	UNION SELECT topic_id, student_id FROM permission_requests WHERE user_id IS NULL AND choice = 0`

// GetPermissionSettings reads the topics. See the contract in permissions.proto.
func (s *Service) GetPermissionSettings(ctx context.Context, _ *corev1.GetPermissionSettingsRequest) (*corev1.GetPermissionSettingsResponse, error) {
	out := &corev1.GetPermissionSettingsResponse{}
	return out, s.run.Read(ctx, "reading what the school asks", func(tx pgx.Tx, now time.Time) error {
		if err := tx.QueryRow(ctx, `SELECT withdraw_at_once, row_version FROM permission_settings`).Scan(&out.WithdrawAtOnce, &out.RowVersion); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT t.topic_id::text, t.name, t.description, coalesce(t.options, '{}'), t.offered, t.reach IS NOT NULL, t.row_version,
			       (SELECT count(DISTINCT x.student_id) FROM (SELECT student_id FROM permission_held WHERE topic_id = t.topic_id UNION SELECT student_id FROM permission_requests WHERE topic_id = t.topic_id) x)::int
			FROM permission_texts t ORDER BY t.position, t.topic_id`)
		if err != nil {
			return err
		}
		of := map[string]*corev1.PermissionTopic{}
		if out.Topics, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.PermissionTopic, error) {
			x := &corev1.PermissionTopic{}
			err := r.Scan(&x.Id, &x.Name, &x.Description, &x.Options, &x.Offered, &x.Photo, &x.RowVersion, &x.Answered)
			of[x.Id] = x
			return x, err
		}); err != nil {
			return err
		}
		today := command.Today(now)
		here, _, err := attending.At(ctx, tx, today)
		if err != nil {
			return err
		}
		coming, err := attending.Coming(ctx, tx, today)
		if err != nil {
			return err
		}
		maps.Copy(here, coming)
		if rows, err = tx.Query(ctx, `
			WITH kids AS MATERIALIZED (SELECT s, permission_level(s, $2::date) AS level_id FROM unnest($1::uuid[]) s),
			held AS MATERIALIZED (SELECT * FROM permission_choices($1::uuid[], $2::date)),
			opens AS (SELECT t.topic_id, k.level_id, count(*)::int AS n FROM kids k JOIN held c ON c.student_id = k.s JOIN permission_texts t ON t.topic_id = c.topic_id
				WHERE EXISTS (SELECT 1 FROM permission_held h WHERE h.topic_id = t.topic_id AND h.student_id = k.s AND h.choice > 0)
				  AND NOT EXISTS (SELECT 1 FROM permission_held h WHERE h.topic_id = t.topic_id AND h.student_id = k.s AND h.user_id IS NULL AND (h.choice = 0 OR h.text_version = t.text_version))
				  AND c.child IS FALSE AND c.choice > 0
				GROUP BY t.topic_id, k.level_id),
			closes AS (SELECT t.topic_id, k.level_id, count(*)::int AS n FROM (`+childNo+`) t JOIN kids k ON k.s = t.student_id
				JOIN held c ON c.student_id = t.student_id AND c.topic_id = t.topic_id WHERE c.child OR NOT c.asked GROUP BY t.topic_id, k.level_id)
			SELECT t.topic_id::text, l.level_id::text, l.name, coalesce(p.asked, true), coalesce(p.child_answers, false), coalesce(o.n, 0), coalesce(c.n, 0)
			FROM permission_topics t CROSS JOIN school_levels l LEFT JOIN permission_levels p ON p.topic_id = t.topic_id AND p.level_id = l.level_id
			LEFT JOIN opens o ON o.topic_id = t.topic_id AND o.level_id = l.level_id
			LEFT JOIN closes c ON c.topic_id = t.topic_id AND c.level_id = l.level_id ORDER BY l.grade_from, l.level_id`, slices.Collect(maps.Keys(here)), command.ISO(today)); err != nil {
			return err
		}
		var id string
		for rows.Next() {
			x := &corev1.PermissionLevel{}
			if err := rows.Scan(&id, &x.LevelId, &x.Name, &x.Asked, &x.ChildAnswers, &x.ChildOpen, &x.ChildNo); err != nil {
				return err
			}
			of[id].Levels = append(of[id].Levels, x)
		}
		return rows.Err()
	})
}

// parseTopic reads a topic of the school; that of the photos has its levels alone.
func parseTopic(in *corev1.PermissionTopic) (t topic, description string, err error) {
	if t.name, err = command.Name("name", in.GetName(), maxName); err != nil {
		return t, "", err
	}
	if description, err = command.Text("description", in.GetDescription(), maxText); err != nil {
		return t, "", err
	}
	for _, o := range in.GetOptions() {
		if o, err = command.Name("options", o, maxName); err != nil {
			return t, "", err
		}
		if slices.ContainsFunc(t.options, func(x string) bool { return strings.EqualFold(x, o) }) {
			return t, "", command.Invalid("options")
		}
		t.options = append(t.options, o)
	}
	if len(t.options) < 2 || len(t.options) > maxOptions {
		return t, "", command.Invalid("options")
	}
	return t, description, nil
}

// SavePermissionTopic adds or changes a topic. See the contract in permissions.proto.
func (s *Service) SavePermissionTopic(ctx context.Context, req *corev1.SavePermissionTopicRequest) (*corev1.SavePermissionTopicResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	in, topicID := req.GetTopic(), command.Canonical(req.GetTopic().GetId())
	if topicID == "" && in.GetId() != "" {
		return nil, command.Missing("topic")
	}
	out := &corev1.SavePermissionTopicResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SavePermissionTopic", out, func(tx pgx.Tx, now time.Time) error {
		id, before, asked, err := save(ctx, tx, now, topicID, in, req.GetAskAgain())
		if err != nil {
			return err
		}
		out.Id = id
		today := command.ISO(command.Today(now))
		held, err := column(ctx, tx, `
			SELECT s::text FROM (SELECT DISTINCT student_id AS s FROM permission_held WHERE topic_id = $1::uuid AND choice > 0) x WHERE permission_choice($1::uuid, s, $2::date) > 0`, id, today)
		if err != nil {
			return err
		}
		saidNo, err := column(ctx, tx, `
			SELECT student_id::text FROM (`+childNo+`) x WHERE topic_id = $1::uuid
				AND (permission_child($1::uuid, student_id, $2::date) OR NOT permission_asked($1::uuid, student_id, $2::date))`, id, today)
		if err != nil {
			return err
		}
		if err := saveLevels(ctx, tx, id, in.GetLevels()); err != nil {
			return err
		}
		// Where the child answers no more, her no falls away and a yes of the parents holds: the school admin says that she wants this.
		dropped, err := column(ctx, tx, `
			SELECT s::text FROM unnest($2::uuid[]) s WHERE permission_asked($1::uuid, s, $3::date) AND permission_child($1::uuid, s, $3::date) IS FALSE`, id, saidNo, today)
		if err == nil {
			dropped, err = stay(ctx, tx, now, dropped)
		}
		if err != nil {
			return err
		}
		if len(dropped) > 0 && !req.GetDropChildNo() {
			return command.Refused("child_no")
		}
		// Where the child answers from now on, what was allowed is open until she has.
		opened, err := column(ctx, tx, `
			SELECT s::text FROM unnest($2::uuid[]) s WHERE permission_asked($1::uuid, s, $3::date) AND permission_choice($1::uuid, s, $3::date) IS NULL ORDER BY s`, id, held, today)
		if err == nil {
			opened, err = stay(ctx, tx, now, opened)
		}
		if err != nil {
			return err
		}
		if err := tellAgain(ctx, tx, now, p.UserID, KindAgain, id, asked); err != nil {
			return err
		}
		if err := tellAgain(ctx, tx, now, p.UserID, KindChild, id, opened); err != nil {
			return err
		}
		if err := AskChildren(ctx, tx, now, p.UserID, id, slices.Concat(asked, opened)); err != nil {
			return err
		}
		if err := s.follow(ctx, tx, now, id); err != nil {
			return err
		}
		after, err := says(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := audited(ctx, tx, now, p, before, after); err != nil {
			return err
		}
		return announce(ctx, tx, now, "")
	})
}

// stay leaves out the children who have left the school.
func stay(ctx context.Context, tx pgx.Tx, now time.Time, students []string) ([]string, error) {
	if len(students) == 0 {
		return nil, nil
	}
	_, left, err := attending.At(ctx, tx, command.Today(now), students...)
	return slices.DeleteFunc(students, func(id string) bool { _, gone := left[id]; return gone }), err
}

// Ending are the children for whom an answer other than the no ends when the text of the topic changes: of a guardian or of the child herself, taken over or
// not, and also while somebody else has not answered. Whoever has left, or is not asked on her level, is not among them.
func Ending(ctx context.Context, tx pgx.Tx, now time.Time, topic string) ([]string, error) {
	list, err := column(ctx, tx, `SELECT s::text FROM permission_ending($1::uuid, $2::date) s ORDER BY s`, topic, command.ISO(command.Today(now)))
	if err != nil {
		return nil, err
	}
	return stay(ctx, tx, now, list)
}

// save writes the text of a topic, and returns its ID, what it said before and the children whose families are asked again because their answer was to another text.
func save(ctx context.Context, tx pgx.Tx, now time.Time, id string, in *corev1.PermissionTopic, again bool) (_, before string, asked []string, err error) {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM permission_settings FOR UPDATE`); err != nil { // one change at a time
		return "", "", nil, err
	}
	var reach *string
	var version int64
	if id != "" {
		err := tx.QueryRow(ctx, `SELECT reach, row_version FROM permission_topics WHERE topic_id = $1::uuid FOR UPDATE`, id).Scan(&reach, &version)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return "", "", nil, command.Missing("topic")
		case err != nil:
			return "", "", nil, err
		case version != in.GetRowVersion():
			return "", "", nil, command.Stale()
		}
		if before, err = says(ctx, tx, id); err != nil {
			return "", "", nil, err
		}
	}
	if reach != nil {
		_, err := tx.Exec(ctx, `UPDATE permission_topics SET row_version = row_version + 1 WHERE topic_id = $1::uuid`, id)
		return id, before, nil, err
	}
	t, description, err := parseTopic(in)
	if err != nil {
		return "", "", nil, err
	}
	var taken bool
	var n int
	if err := tx.QueryRow(ctx, `SELECT coalesce(bool_or(lower(name) = lower($1) AND topic_id::text <> $2), false), count(*) FROM permission_texts`, t.name, id).Scan(&taken, &n); err != nil {
		return "", "", nil, err
	}
	if taken {
		return "", "", nil, status.Error(codes.AlreadyExists, "name")
	}
	if id == "" {
		if n >= maxTopics {
			return "", "", nil, command.Invalid("name")
		}
		id = uuid.NewV7().String()
		_, err := tx.Exec(ctx, `
			INSERT INTO permission_topics (topic_id, name, description, options, position, offered) VALUES ($1::uuid, $2, $3, $4, (SELECT max(position) + 1 FROM permission_topics), $5)`,
			id, t.name, description, t.options, in.GetOffered())
		return id, "", nil, err
	}
	var same bool
	if err := tx.QueryRow(ctx, `SELECT name = $2 AND description = $3 AND options = $4 FROM permission_topics WHERE topic_id = $1::uuid`, id, t.name, description, t.options).Scan(&same); err != nil {
		return "", "", nil, err
	}
	if !same {
		// A no holds whatever text it was about; every other answer was to words that are gone.
		if asked, err = Ending(ctx, tx, now, id); err != nil {
			return "", "", nil, err
		}
		if len(asked) > 0 && !again {
			return "", "", nil, command.Refused("ask_again")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM permission_requests WHERE topic_id = $1::uuid AND choice > 0`, id); err != nil {
			return "", "", nil, err
		}
	}
	_, err = tx.Exec(ctx, `
		UPDATE permission_topics SET name = $2, description = $3, options = $4, offered = $5, row_version = row_version + 1, text_version = text_version + CASE WHEN $6 THEN 0 ELSE 1 END
		WHERE topic_id = $1::uuid`, id, t.name, description, t.options, in.GetOffered(), same)
	return id, before, asked, err
}

func saveLevels(ctx context.Context, tx pgx.Tx, id string, levels []*corev1.PermissionLevel) error {
	if _, err := tx.Exec(ctx, `DELETE FROM permission_levels WHERE topic_id = $1::uuid`, id); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, l := range levels {
		level := command.Canonical(l.GetLevelId())
		if level == "" || seen[level] {
			return command.Invalid("levels")
		}
		seen[level] = true
		if l.GetAsked() && !l.GetChildAnswers() {
			continue // as every level without a row
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO permission_levels (topic_id, level_id, asked, child_answers) SELECT $1::uuid, level_id, $3, $3 AND $4 FROM school_levels WHERE level_id = $2::uuid`,
			id, level, l.GetAsked(), l.GetChildAnswers())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return command.Invalid("levels")
		}
	}
	return nil
}

// follow tells the features about every child with an answer to the topic: what holds for her may be another thing now.
func (s *Service) follow(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	students, err := column(ctx, tx, `SELECT DISTINCT student_id::text FROM permission_held WHERE topic_id = $1::uuid ORDER BY 1`, id)
	if err != nil || len(students) == 0 {
		return err
	}
	return s.hooks.PeopleChanged(ctx, tx, now, students...)
}

// says is a topic as the trail stores it.
func says(ctx context.Context, tx pgx.Tx, id string) (string, error) {
	var out string
	err := tx.QueryRow(ctx, `
		SELECT concat_ws(' · ', t.name, NULLIF(array_to_string(t.options, ' / '), ''), CASE WHEN NOT t.offered THEN '–' END,
		       (SELECT string_agg(l.name || CASE WHEN p.child_answers THEN ' (+)' ELSE ' –' END, ', ' ORDER BY l.grade_from) FROM permission_levels p JOIN school_levels l USING (level_id) WHERE p.topic_id = t.topic_id))
		FROM permission_texts t WHERE t.topic_id = $1::uuid`, id).Scan(&out)
	return out, err
}

func audited(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, before, after string) error {
	if before == after {
		return nil
	}
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
		Field: "permissions", Before: before, After: after})
}

// RemovePermissionTopic removes a topic nobody has answered. See the contract in permissions.proto.
func (s *Service) RemovePermissionTopic(ctx context.Context, req *corev1.RemovePermissionTopicRequest) (*corev1.RemovePermissionTopicResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	id := command.Canonical(req.GetTopicId())
	if id == "" {
		return nil, command.Missing("topic")
	}
	out := &corev1.RemovePermissionTopicResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "RemovePermissionTopic", out, func(tx pgx.Tx, now time.Time) error {
		var used bool
		// Whoever answers holds the row (Say): the answer is seen here, or the topic is gone there.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM permission_topics WHERE topic_id = $1::uuid FOR UPDATE`, id); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM permission_answers a WHERE a.topic_id = t.topic_id) OR EXISTS (SELECT 1 FROM permission_requests q WHERE q.topic_id = t.topic_id)
			FROM permission_topics t WHERE t.topic_id = $1::uuid AND t.reach IS NULL`, id).Scan(&used)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return command.Missing("topic")
		case err != nil:
			return err
		case used:
			return command.Refused("in_use")
		}
		before, err := says(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM permission_topics WHERE topic_id = $1::uuid`, id); err != nil {
			return err
		}
		if err := audited(ctx, tx, now, p, before, ""); err != nil {
			return err
		}
		return announce(ctx, tx, now, "")
	})
}

// SavePermissionRules saves whether a withdrawal holds at once. See the contract in permissions.proto.
func (s *Service) SavePermissionRules(ctx context.Context, req *corev1.SavePermissionRulesRequest) (*corev1.SavePermissionRulesResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.SavePermissionRulesResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SavePermissionRules", out, func(tx pgx.Tx, now time.Time) error {
		var was bool
		var version int64
		if err := tx.QueryRow(ctx, `SELECT withdraw_at_once, row_version FROM permission_settings FOR UPDATE`).Scan(&was, &version); err != nil {
			return err
		}
		if version != req.GetRowVersion() {
			return command.Stale()
		}
		if was == req.GetWithdrawAtOnce() {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE permission_settings SET withdraw_at_once = $1, row_version = row_version + 1`, req.GetWithdrawAtOnce()); err != nil {
			return err
		}
		words := map[bool]string{false: "withdrawal: office", true: "withdrawal: at once"}
		if err := audited(ctx, tx, now, p, words[was], words[req.GetWithdrawAtOnce()]); err != nil {
			return err
		}
		return announce(ctx, tx, now, "")
	})
}
