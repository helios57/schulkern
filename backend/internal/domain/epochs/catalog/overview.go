package catalog

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/texts"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// What the school explains about the module overview, and what it asks for a completion (REQ-CUST-ACAD-102, -103; UJ-17.S215).

// The placeholders of the explanation, the same in every language.
const (
	WordSchool  = "Schule"
	WordPercent = "Mindestprozent"
)

// OverviewWords are the words that can stand in braces.
var OverviewWords = []string{WordSchool, WordPercent}

// DefaultPassPercent is what a new offering proposes while the school set nothing.
const DefaultPassPercent = 60

// OverviewSettings are the settings of the module overview. While Written is false the text of the program holds.
type OverviewSettings struct {
	Written     bool
	Title, Body string
	PassPercent int
	Version     int64
}

// ReadOverviewSettings reads the settings that hold.
func ReadOverviewSettings(ctx context.Context, db Reader) (OverviewSettings, error) {
	o := OverviewSettings{PassPercent: DefaultPassPercent}
	err := db.QueryRow(ctx, `SELECT body IS NOT NULL, coalesce(title, ''), coalesce(body, ''), pass_percent, row_version FROM overview_settings`).
		Scan(&o.Written, &o.Title, &o.Body, &o.PassPercent, &o.Version)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return o, fmt.Errorf("epochs: reading the settings of the overview: %w", err)
	}
	return o, nil
}

// StandardExplanation is the text of the program in a language.
func StandardExplanation(l i18n.Locale) (title, body string) {
	return i18n.T(l, i18n.ReportExplanationTitle, nil), i18n.T(l, i18n.ReportExplanationBody, nil)
}

// Text is the title and the text that hold for a reader of a language.
func (o OverviewSettings) Text(l i18n.Locale) (title, body string) {
	if o.Written {
		return o.Title, o.Body
	}
	return StandardExplanation(l)
}

// Shown is the text as it is read, with the full name of the school and its percentage; nil for no box.
func (o OverviewSettings) Shown(l i18n.Locale, school string) *commonv1.FormattedText {
	title, body := o.Text(l)
	return texts.Format(title, body, map[string]string{WordSchool: school, WordPercent: strconv.Itoa(o.PassPercent)})
}

// Explanation reads the text for a reader of a language.
func Explanation(ctx context.Context, db settings.Querier, l i18n.Locale) (*commonv1.FormattedText, error) {
	o, err := ReadOverviewSettings(ctx, db)
	if err != nil || (o.Written && o.Body == "") {
		return nil, err
	}
	school, err := settings.ReadSchool(ctx, db)
	if err != nil {
		return nil, err
	}
	return o.Shown(l, school.Name), nil
}
