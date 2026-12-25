package lists

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Search is what somebody typed into the search field of a list with people (REQ-CUST-GOV-078; UJ-17.S170 to S172, E150). The page searches in what it has
// already shown; a file of the list holds the rows it left, and only ever fewer than the caller may read. The word is for the head of the file: whoever
// takes a Search writes it into no log and no audit row.
type Search struct {
	text string
	ids  map[string]bool
}

const maxSearch = 100

// ReadSearch checks a search; the zero Search is a list that is not searched. INVALID_ARGUMENT "search" for a word over 100 characters or with a control
// character. An ID that names no row finds nothing.
func ReadSearch(s *commonv1.ListSearch) (Search, error) {
	text := strings.TrimSpace(s.GetText())
	if text == "" {
		return Search{}, nil
	}
	if utf8.RuneCountInString(text) > maxSearch || strings.ContainsFunc(text, unicode.IsControl) {
		return Search{}, invalid("search")
	}
	out := Search{text: text, ids: make(map[string]bool, len(s.GetIds()))}
	for _, id := range s.GetIds() {
		out.ids[strings.ToLower(id)] = true
	}
	return out, nil
}

// On says whether the list is searched.
func (s Search) On() bool { return s.text != "" }

// Has says whether a row stays: every one while nothing is searched.
func (s Search) Has(id string) bool { return !s.On() || s.ids[strings.ToLower(id)] }

// Line names the word in the head of a file, "Suche: «hofer»"; empty without a search.
func (s Search) Line(locale i18n.Locale) string {
	if !s.On() {
		return ""
	}
	return i18n.T(locale, i18n.ListSearched, map[string]string{"text": s.text})
}

// Found is the rows that stay, in their order.
func Found[T any](s Search, rows []T, id func(T) string) []T {
	if !s.On() {
		return rows
	}
	return slices.DeleteFunc(slices.Clone(rows), func(r T) bool { return !s.Has(id(r)) })
}
