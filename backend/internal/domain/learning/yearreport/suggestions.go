package yearreport

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// The text suggestions of the school for a running text (YEAR-REPORT §4a; slice 6B.5; REQ-CUST-ACAD-076; UJ-02.S96): a title, a text with
// placeholders and a site or all of them. A coach puts one in with a click; from then on it is her text.

// maxSuggestions is the most suggestions of a template, maxSuggestionTitle the most characters of a title.
const (
	maxSuggestions     = 60
	maxSuggestionTitle = 80
)

type suggestion struct {
	id, siteID, site, title, text, by string
	// draft: a copy of last year that nobody released; only the school admin reads it.
	draft, archived bool
	version         int64
}

func loadSuggestions(ctx context.Context, db Querier, templates map[string]*template, ids []string) error {
	rows, err := db.Query(ctx, `
		SELECT x.template_id::text, x.suggestion_id::text, coalesce(x.site_id::text, ''), coalesce(si.name, ''), x.title, x.text, x.draft, x.archived_at IS NOT NULL, x.row_version,
		       coalesce(u.first_name || ' ' || u.last_name, '')
		FROM year_report_suggestions x LEFT JOIN sites si ON si.site_id = x.site_id LEFT JOIN users u ON u.user_id = x.updated_by
		WHERE x.template_id = ANY($1::uuid[]) ORDER BY x.archived_at IS NOT NULL, x.position, x.suggestion_id`, ids)
	if err != nil {
		return err
	}
	var in string
	var x suggestion
	_, err = pgx.ForEachRow(rows, []any{&in, &x.id, &x.siteID, &x.site, &x.title, &x.text, &x.draft, &x.archived, &x.version, &x.by}, func() error {
		templates[in].suggestions = append(templates[in].suggestions, x)
		return nil
	})
	return err
}

// offered are the suggestions for a child: the released ones for her site and for all sites, in her words.
func (t *template) offered(c *child, fs facts) []*learningv1.YearReportOfferedText {
	var out []*learningv1.YearReportOfferedText
	for _, x := range t.suggestions {
		if x.draft || x.archived || (x.siteID != "" && x.siteID != c.siteID) {
			continue
		}
		out = append(out, &learningv1.YearReportOfferedText{SuggestionId: x.id, Title: x.title, Text: filled(t, x.text, fs)})
	}
	return out
}

func suggestionProto(t *template, x suggestion, mia facts) *learningv1.YearReportTextSuggestion {
	return &learningv1.YearReportTextSuggestion{SuggestionId: x.id, Title: x.title, SiteId: x.siteID, SiteName: x.site, Text: x.text, Draft: x.draft, Archived: x.archived,
		RowVersion: x.version, UpdatedByName: x.by, Example: filled(t, x.text, mia), OtherExamples: others(t, x.text, mia)}
}

// words is a suggestion as the audit trail shows it.
func (x suggestion) words() string {
	out := x.title + " · " + x.text
	if x.site != "" {
		out = x.title + " · " + x.site + " · " + x.text
	}
	return out
}

// liveSuggestions counts those that are not taken out.
func (t *template) liveSuggestions() (n int) {
	for _, x := range t.suggestions {
		if !x.archived {
			n++
		}
	}
	return n
}

// SaveYearReportTextSuggestion adds or changes a suggestion; saving one releases it.
func (s *Templates) SaveYearReportTextSuggestion(ctx context.Context, req *learningv1.SaveYearReportTextSuggestionRequest) (*learningv1.SaveYearReportTextSuggestionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	next := suggestion{id: req.GetSuggestionId(), siteID: req.GetSiteId(), title: strings.Join(strings.Fields(req.GetTitle()), " "), text: strings.TrimSpace(req.GetText())}
	switch {
	case next.title == "" || tooLong(next.title, maxSuggestionTitle):
		return nil, bad("title")
	case next.siteID != "" && !isUUID(next.siteID):
		return nil, bad("site_id")
	case next.id != "" && !isUUID(next.id):
		return nil, bad("suggestion_id")
	}
	out := &learningv1.SaveYearReportTextSuggestionResponse{SuggestionId: next.id}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveYearReportTextSuggestion", out, func(tx pgx.Tx, now time.Time) error {
		t, err := s.edit(ctx, tx, now, byTemplate, req.GetTemplateId(), "template")
		if err != nil {
			return err
		}
		if err := checkText(t.language, next.text, maxText, false); err != nil {
			return err
		}
		if next.siteID != "" {
			sites, err := options(tx.Query(ctx, `SELECT site_id::text, name FROM sites WHERE site_id = $1::uuid`, next.siteID))
			if err != nil {
				return err
			}
			if len(sites) == 0 {
				return bad("site_id")
			}
			next.site = sites[0].GetName()
		}
		out.SavedAt, out.RowVersion = stamp(now), 1
		if next.id == "" {
			if t.liveSuggestions() >= maxSuggestions {
				return bad("too_many")
			}
			if err := tx.QueryRow(ctx, `
				INSERT INTO year_report_suggestions (template_id, site_id, position, title, text, updated_by, updated_at)
				VALUES ($1::uuid, NULLIF($2, '')::uuid, (SELECT coalesce(max(position), 0) + 1 FROM year_report_suggestions WHERE template_id = $1::uuid), $3, $4, $5::uuid, $6)
				RETURNING suggestion_id::text`, t.id, next.siteID, next.title, next.text, p.UserID, now).Scan(&out.SuggestionId); err != nil {
				return err
			}
			return s.changed(ctx, tx, now, p, t.id, "suggestion", "", next.words())
		}
		i := slices.IndexFunc(t.suggestions, func(x suggestion) bool { return x.id == next.id && !x.archived })
		if i < 0 {
			return status.Error(codes.NotFound, "suggestion")
		}
		was := t.suggestions[i]
		if out.RowVersion = was.version; was.version != req.GetRowVersion() {
			return errStale
		}
		if was.words() == next.words() && !was.draft {
			return nil
		}
		out.RowVersion++
		if _, err := tx.Exec(ctx, `UPDATE year_report_suggestions SET site_id = NULLIF($2, '')::uuid, title = $3, text = $4, draft = false, updated_by = $5::uuid, updated_at = $6, row_version = row_version + 1
			WHERE suggestion_id = $1::uuid`, was.id, next.siteID, next.title, next.text, p.UserID, now); err != nil {
			return err
		}
		return s.changed(ctx, tx, now, p, t.id, "suggestion", was.words(), next.words())
	})
	if err != nil {
		return nil, s.done("saving a text suggestion", err)
	}
	return out, nil
}
