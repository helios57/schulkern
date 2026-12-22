package settings

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The languages the school offers and its default language (slice 5A.3; REQ-CUST-GOV-024, REQ-CUST-COMM-010; UJ-17.S21, E9,
// E22). Every account and student has an offered language: a language that is switched off moves its people to the default
// (account.LanguagesChanged), and every path that writes a person's language asks here first.

// Languages are the offered languages in the order of i18n.Locales, and the default, which is always one of them.
type Languages struct {
	Offered []i18n.Locale
	Default i18n.Locale
}

// AllLanguages is what a new installation offers.
func AllLanguages() Languages {
	return Languages{Offered: slices.Clone(i18n.Locales), Default: i18n.DeCH}
}

// Offers reports whether a person can have the language.
func (l Languages) Offers(x i18n.Locale) bool { return slices.Contains(l.Offered, x) }

// Or is the language of a new person: the wanted one while the school offers it, else the default.
func (l Languages) Or(wanted i18n.Locale) i18n.Locale {
	if l.Offers(wanted) {
		return wanted
	}
	return l.Default
}

// CleanLanguages checks and orders the choice: at least one language, only known ones, the default among them.
func CleanLanguages(offered []string, def string) (Languages, error) {
	var l Languages
	for _, x := range i18n.Locales {
		if slices.Contains(offered, string(x)) {
			l.Offered = append(l.Offered, x)
		}
	}
	for _, x := range offered {
		if !slices.Contains(i18n.Locales, i18n.Locale(x)) {
			return Languages{}, invalid("languages")
		}
	}
	if len(l.Offered) == 0 {
		return Languages{}, invalid("languages")
	}
	if l.Default = i18n.Locale(def); !l.Offers(l.Default) {
		return Languages{}, invalid("default_language")
	}
	return l, nil
}

// ReadLanguages returns the offered languages; all of them before `schulkern init`.
func ReadLanguages(ctx context.Context, db DB) (Languages, error) {
	return scanLanguages(db.QueryRow(ctx, `SELECT languages, default_language FROM school_settings`))
}

// HoldLanguages is ReadLanguages that keeps the school from changing them until the transaction ends: whoever writes a
// person's language in between would miss the change. It is the first lock of a transaction, before students and accounts,
// because the change takes them in this order too.
func HoldLanguages(ctx context.Context, tx DB) (Languages, error) {
	return scanLanguages(tx.QueryRow(ctx, `SELECT languages, default_language FROM school_settings FOR SHARE`))
}

func scanLanguages(row pgx.Row) (Languages, error) {
	var offered []string
	var def string
	err := row.Scan(&offered, &def)
	if errors.Is(err, pgx.ErrNoRows) {
		return AllLanguages(), nil
	}
	if err != nil {
		return Languages{}, fmt.Errorf("settings: reading the languages: %w", err)
	}
	l := Languages{Default: i18n.Locale(def)}
	for _, x := range offered {
		l.Offered = append(l.Offered, i18n.Locale(x))
	}
	return l, nil
}

// SaveLanguages writes the choice (CleanLanguages first).
func SaveLanguages(ctx context.Context, tx DB, now time.Time, l Languages) error {
	if _, err := tx.Exec(ctx, `UPDATE school_settings SET languages = $1, default_language = $2, updated_at = $3`,
		tags(l.Offered), string(l.Default), now); err != nil {
		return fmt.Errorf("settings: writing the languages: %w", err)
	}
	return nil
}

func tags(ls []i18n.Locale) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = string(l)
	}
	return out
}

// Reach is whom a switch-off reaches, for the form before it is saved (UJ-17.E22, UJ-01.E11): the active accounts per language
// and per connected sign-in provider.
type Reach struct {
	Languages         map[i18n.Locale]int
	Google, Microsoft int
}

// ReadReach counts the people a language or a sign-in provider has now.
func ReadReach(ctx context.Context, db Querier) (*Reach, error) {
	r := &Reach{Languages: map[i18n.Locale]int{}}
	rows, err := db.Query(ctx, `SELECT preferred_locale, count(*)::int FROM users WHERE status = 'ACTIVE' GROUP BY preferred_locale`)
	if err != nil {
		return nil, fmt.Errorf("settings: counting the languages: %w", err)
	}
	var tag string
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&tag, &n}, func() error {
		r.Languages[i18n.Locale(tag)] = n
		return nil
	}); err != nil {
		return nil, fmt.Errorf("settings: counting the languages: %w", err)
	}
	if err := db.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE l.provider = 'GOOGLE')::int, count(*) FILTER (WHERE l.provider = 'MICROSOFT')::int
		FROM auth_oauth_links l JOIN users u USING (user_id) WHERE u.status = 'ACTIVE'`).Scan(&r.Google, &r.Microsoft); err != nil {
		return nil, fmt.Errorf("settings: counting the connected accounts: %w", err)
	}
	return r, nil
}
