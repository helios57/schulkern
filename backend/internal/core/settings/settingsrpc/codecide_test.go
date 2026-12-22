package settingsrpc_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// Step UJ-06.S61 (Go): the grade from which a student decides about her health data herself is saved once, with one row of the trail; a grade nobody
// has and an old version are refused.
func TestCoDecideGrade_savedOnceAndAudited(t *testing.T) {
	s := newSite(t, "")
	var told []settings.CoDecideGradeChanged
	s.svc.OnCoDecideGradeChanged(func(_ context.Context, _ pgx.Tx, change settings.CoDecideGradeChanged) error {
		if told = append(told, change); change.After == 12 {
			return errors.New("a feature refuses")
		}
		return nil
	})
	karin := s.as(seed.Karin.Persona)
	req := func(grade int32) *corev1.SaveSchoolSettingsRequest {
		return &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_CoDecideGrade{CoDecideGrade: grade}}
	}
	if got := s.get().GetCoDecideGrade(); got != settings.DefaultCoDecideGrade {
		t.Fatalf("the default: %d", got)
	}
	for _, grade := range []int32{0, 13, -1} {
		if _, err := s.save(karin, req(grade)); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "co_decide_grade" {
			t.Errorf("grade %d: %v", grade, err)
		}
	}
	for range 2 { // the second save changes nothing
		out, err := s.save(karin, req(11))
		if err != nil || out.GetSettings().GetCoDecideGrade() != 11 {
			t.Fatalf("saved: %v, %v", out.GetSettings().GetCoDecideGrade(), err)
		}
	}
	old := req(10)
	old.ExpectedVersion = s.get().GetVersion() - 1
	if _, err := s.svc.SaveSchoolSettings(karin, old); code(err) != codes.Aborted {
		t.Errorf("an old version: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED' AND field = 'co_decide_grade' AND before_value = '9' AND after_value = '11'`); n != 1 {
		t.Errorf("%d rows of the trail, want 1", n)
	}
	if _, err := s.save(karin, req(12)); err == nil {
		t.Error("the change stands although a feature failed")
	}
	if got := s.get().GetCoDecideGrade(); got != 11 {
		t.Errorf("the grade after it: %d, want 11", got)
	}
	if len(told) != 2 || told[0].Before != 9 || told[0].After != 11 || told[0].Actor == "" {
		t.Errorf("the features learn of each change once, in its transaction: %+v", told)
	}
}
