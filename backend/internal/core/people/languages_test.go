package people_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Slice 5A.3: whoever the office adds has a language the school offers; the form names one, and one that went meanwhile becomes
// the default. A correction to a language that is not offered is refused at its field.
func TestLanguages_ofNewAndCorrectedPeople(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	french := settings.Languages{Offered: []i18n.Locale{i18n.DeCH, i18n.FrCH}, Default: i18n.FrCH}
	if err := settings.SaveLanguages(context.Background(), s.pool, s.clock.Now(), french); err != nil {
		t.Fatal(err)
	}
	req := func(n int, locale string) *corev1.CreateStudentRequest {
		return &corev1.CreateStudentRequest{IdempotencyKey: key(n), FirstName: "Mia", LastName: "Beispiel", Grade: 11, ClassId: s.class("OS 8/9"), Locale: locale}
	}
	if _, err := s.svc.CreateStudent(ctx, req(901, "")); code(err) != codes.InvalidArgument || !strings.HasSuffix(err.Error(), "locale") {
		t.Errorf("no language: %v", err)
	}
	got, err := s.svc.CreateStudent(ctx, req(902, "it-CH"))
	if err != nil {
		t.Fatal(err)
	}
	if locale := s.id(`SELECT preferred_locale FROM students WHERE student_id = $1::uuid`, got.GetId()); locale != "fr-CH" {
		t.Errorf("Mia has %s", locale)
	}
	change := &corev1.UpdateStudentRequest{IdempotencyKey: key(903), Id: got.GetId(), FirstName: "Mia", LastName: "Beispiel", Locale: "en"}
	if _, err := s.svc.UpdateStudent(ctx, change); code(err) != codes.InvalidArgument || !strings.HasSuffix(err.Error(), "locale") {
		t.Errorf("a correction to English: %v", err)
	}
	change.IdempotencyKey, change.Locale = key(904), "de-CH"
	if _, err := s.svc.UpdateStudent(ctx, change); err != nil {
		t.Errorf("a correction to German: %v", err)
	}
}

// FamilyOf names the guardians who are told about a student: custody or academic view, never info-only.
func TestFamilyOf(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	var student, guardian string
	if err := s.pool.QueryRow(ctx, `
		SELECT sg.student_id::text, g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.custody AND NOT sg.info_only ORDER BY sg.student_id, g.user_id LIMIT 1`).Scan(&student, &guardian); err != nil {
		t.Fatal(err)
	}
	today := s.clock.Now()
	told, err := people.FamilyOf(ctx, s.pool, today, student)
	if err != nil || !slices.Contains(told, guardian) {
		t.Fatalf("told: %v, %v", told, err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE student_guardians SET info_only = true, custody = false, academic_view = false, billing = false, pickup = false, consent_authority = false
		WHERE student_id = $1::uuid`, student); err != nil {
		t.Fatal(err)
	}
	if told, err := people.FamilyOf(ctx, s.pool, today, student); err != nil || len(told) != 0 {
		t.Errorf("info-only guardians are told: %v, %v", told, err)
	}
}
