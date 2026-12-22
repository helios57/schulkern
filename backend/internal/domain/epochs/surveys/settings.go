package surveys

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The settings of the surveys (slice 2H.1; REQ-CUST-ACAD-068; UJ-19.S40, E40; board SurveyAdmin): the questions and the words of the scale
// in four languages, who answers, the proposed period and the automatic reminder. A survey copies them when it opens.

// SettingsAuditField is the field of the audit row of a change (action SETTINGS_CHANGED, subject the school).
const SettingsAuditField = "surveys"

// The limits of the settings.
const (
	maxQuestion = 200
	maxScale    = 40
	maxWeeks    = 8
	maxReminder = 14
)

// builtIn are the settings a school starts with.
func builtIn() *epochsv1.SurveySettings {
	text := func(de, fr, it, en string) *epochsv1.SurveyText {
		return &epochsv1.SurveyText{De: de, Fr: fr, It: it, En: en}
	}
	return &epochsv1.SurveySettings{
		Questions: &epochsv1.SurveyQuestions{
			Offering: text("Wie hat dir dieses Angebot gefallen?", "Cette offre t'a-t-elle plu ?", "Ti è piaciuta questa offerta?", "How did you like this offering?"),
			Surroundings: text("Was möchtest du zur Umgebung sagen (Räume, Organisation)?", "Que veux-tu dire sur le cadre (locaux, organisation) ?",
				"Che cosa vuoi dire del contesto (locali, organizzazione)?", "What would you like to say about the surroundings (rooms, organisation)?"),
			ScaleLow:  text("gar nicht", "pas du tout", "per niente", "not at all"),
			ScaleHigh: text("sehr gut", "beaucoup", "molto", "very much"),
			Statements: []*epochsv1.SurveyText{
				text("Mein Coach hört mir zu.", "Mon coach m'écoute.", "Il mio coach mi ascolta.", "My coach listens to me."),
				text("Mein Coach hat Zeit für mich, wenn ich Fragen habe.", "Mon coach a du temps pour moi quand j'ai des questions.",
					"Il mio coach ha tempo per me quando ho domande.", "My coach has time for me when I have questions."),
				text("Mein Coach hilft mir, meine Ziele zu erreichen.", "Mon coach m'aide à atteindre mes objectifs.",
					"Il mio coach mi aiuta a raggiungere i miei obiettivi.", "My coach helps me to reach my goals."),
				text("Ich kann meinem Coach sagen, wenn mich etwas stört.", "Je peux dire à mon coach quand quelque chose me dérange.",
					"Posso dire al mio coach quando qualcosa mi disturba.", "I can tell my coach when something bothers me."),
				text("Die Gespräche mit meinem Coach bringen mich weiter.", "Les entretiens avec mon coach me font avancer.",
					"I colloqui con il mio coach mi fanno progredire.", "The talks with my coach help me to move on."),
			},
			AgreeLow:  text("stimmt gar nicht", "pas du tout d'accord", "per niente d'accordo", "do not agree at all"),
			AgreeHigh: text("stimmt genau", "tout à fait d'accord", "del tutto d'accordo", "fully agree"),
		},
		Students: true, Guardians: true, Weeks: 1, ShowMissing: true,
	}
}

// readSettings are the settings that hold, with their version (0 for the built-in ones).
func readSettings(ctx context.Context, db catalog.DB) (*epochsv1.SurveySettings, int64, error) {
	var raw []byte
	var version int64
	err := db.QueryRow(ctx, `SELECT payload, row_version FROM survey_settings`).Scan(&raw, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return builtIn(), 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	out := &epochsv1.SurveySettings{}
	return out, version, proto.Unmarshal(raw, out)
}

// GetSurveySettings reads the settings. See the contract in surveys.proto.
func (s *Service) GetSurveySettings(ctx context.Context, _ *epochsv1.GetSurveySettingsRequest) (*epochsv1.GetSurveySettingsResponse, error) {
	if _, err := caller(ctx, authz.ActionSurveys); err != nil {
		return nil, err
	}
	set, version, err := readSettings(ctx, s.pool)
	if err != nil {
		return nil, s.done("reading the settings", err)
	}
	return &epochsv1.GetSurveySettingsResponse{Settings: set, Defaults: builtIn(), RowVersion: version}, nil
}

// SaveSurveySettings saves the settings. See the contract in surveys.proto.
func (s *Service) SaveSurveySettings(ctx context.Context, req *epochsv1.SaveSurveySettingsRequest) (*epochsv1.SaveSurveySettingsResponse, error) {
	p, err := caller(ctx, authz.ActionSurveys)
	if err != nil {
		return nil, err
	}
	next, err := cleanSettings(req.GetSettings())
	if err != nil {
		return nil, err
	}
	out := &epochsv1.SaveSurveySettingsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveSurveySettings", out, func(tx pgx.Tx) error {
		// The table has no row to lock before the first change.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('survey_settings'))`); err != nil {
			return err
		}
		now := s.clock.Now()
		was, version, err := readSettings(ctx, tx)
		if err != nil {
			return err
		}
		out.Settings, out.RowVersion = next, version
		if proto.Equal(was, next) {
			return nil
		}
		if version != req.GetRowVersion() {
			return status.Error(codes.Aborted, "stale")
		}
		raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(next)
		if err != nil {
			return err
		}
		out.RowVersion = version + 1
		if _, err := tx.Exec(ctx, `
			INSERT INTO survey_settings (payload, row_version, updated_by, updated_at) VALUES ($1, $2, $3::uuid, $4)
			ON CONFLICT (the_one) DO UPDATE SET payload = $1, row_version = $2, updated_by = $3::uuid, updated_at = $4`, raw, out.RowVersion, p.UserID, now); err != nil {
			return err
		}
		return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, Field: SettingsAuditField, Before: auditText(was), After: auditText(next)})
	})
	if err != nil {
		return nil, s.done("saving the settings", err)
	}
	return out, nil
}

// oneLine is a text on one line, without spaces at its ends.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// cleanText is the text of the four languages, each on one line; has is false when none has one.
func cleanText(t *epochsv1.SurveyText, longest int) (out *epochsv1.SurveyText, has bool, err error) {
	out = &epochsv1.SurveyText{De: oneLine(t.GetDe()), Fr: oneLine(t.GetFr()), It: oneLine(t.GetIt()), En: oneLine(t.GetEn())}
	for _, x := range []string{out.De, out.Fr, out.It, out.En} {
		if utf8.RuneCountInString(x) > longest {
			return nil, false, invalid("text_long")
		}
		has = has || x != ""
	}
	return out, has, nil
}

// cleanSettings checks the settings of a request and returns what is stored.
func cleanSettings(in *epochsv1.SurveySettings) (*epochsv1.SurveySettings, error) {
	q := &epochsv1.SurveyQuestions{}
	for _, t := range []struct {
		in      *epochsv1.SurveyText
		out     **epochsv1.SurveyText
		longest int
		missing string
	}{
		{in.GetQuestions().GetOffering(), &q.Offering, maxQuestion, "offering"},
		{in.GetQuestions().GetSurroundings(), &q.Surroundings, maxQuestion, ""},
		{in.GetQuestions().GetScaleLow(), &q.ScaleLow, maxScale, "scale"},
		{in.GetQuestions().GetScaleHigh(), &q.ScaleHigh, maxScale, "scale"},
		{in.GetQuestions().GetAgreeLow(), &q.AgreeLow, maxScale, "scale"},
		{in.GetQuestions().GetAgreeHigh(), &q.AgreeHigh, maxScale, "scale"},
	} {
		clean, has, err := cleanText(t.in, t.longest)
		if err != nil {
			return nil, err
		}
		if !has && t.missing != "" {
			return nil, invalid(t.missing)
		}
		*t.out = clean
	}
	if n := len(in.GetQuestions().GetStatements()); n < 1 || n > MaxStatements {
		return nil, invalid("statements")
	}
	for _, t := range in.GetQuestions().GetStatements() {
		clean, has, err := cleanText(t, maxQuestion)
		if err != nil {
			return nil, err
		}
		if !has {
			return nil, invalid("statement_empty")
		}
		q.Statements = append(q.Statements, clean)
	}
	switch {
	case !in.GetStudents() && !in.GetGuardians():
		return nil, invalid("audience")
	case in.GetWeeks() < 1 || in.GetWeeks() > maxWeeks:
		return nil, invalid("weeks")
	case in.GetReminderDays() < 0 || in.GetReminderDays() > maxReminder:
		return nil, invalid("reminder_days")
	}
	return &epochsv1.SurveySettings{Questions: q, Students: in.GetStudents(), Guardians: in.GetGuardians(), Weeks: in.GetWeeks(), ReminderDays: in.GetReminderDays(),
		ShowMissing: in.GetShowMissing()}, nil
}

// asksSurroundings reports whether the question about the surroundings has a text.
func asksSurroundings(q *epochsv1.SurveyQuestions) bool {
	t := q.GetSurroundings()
	return t.GetDe()+t.GetFr()+t.GetIt()+t.GetEn() != ""
}

// auditText is the settings as the audit trail shows them: who answers, the numbers and every text once.
func auditText(set *epochsv1.SurveySettings) string {
	q := set.GetQuestions()
	texts := []string{}
	for _, t := range append([]*epochsv1.SurveyText{q.GetOffering(), q.GetSurroundings(), q.GetScaleLow(), q.GetScaleHigh(), q.GetAgreeLow(), q.GetAgreeHigh()}, q.GetStatements()...) {
		for _, x := range []string{t.GetDe(), t.GetFr(), t.GetIt(), t.GetEn()} {
			if x != "" && !slices.Contains(texts, x) {
				texts = append(texts, x)
			}
		}
	}
	// Texts and numbers always marshal.
	raw, _ := json.Marshal(struct {
		Students     bool     `json:"students"`
		Guardians    bool     `json:"guardians"`
		Weeks        int32    `json:"weeks"`
		ReminderDays int32    `json:"reminder_days"`
		ShowMissing  bool     `json:"show_missing"`
		Texts        []string `json:"texts"`
	}{set.Students, set.Guardians, set.Weeks, set.ReminderDays, set.ShowMissing, texts})
	return string(raw)
}
