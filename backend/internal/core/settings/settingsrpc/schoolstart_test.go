package settingsrpc_test

import (
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// REQ-CUST-GOV-068: the rule of the official class is saved once, with one row of the trail; a day that not every year has is refused.
func TestSchoolStart_savedOnceAndAudited(t *testing.T) {
	s := newSite(t, "")
	karin := s.as(seed.Karin.Persona)
	req := func(day, month, age int32) *corev1.SaveSchoolSettingsRequest {
		return &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_SchoolStart{SchoolStart: &corev1.SchoolStart{Day: day, Month: month, Age: age}}}
	}
	if got := s.get().GetSchoolStart(); got.GetDay() != 31 || got.GetMonth() != 7 || got.GetAge() != 4 {
		t.Fatalf("the default: %v", got)
	}
	if _, err := s.save(karin, req(29, 2, 4)); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "school_start" {
		t.Errorf("29 February: %v", err)
	}
	for range 2 { // the second save changes nothing
		if out, err := s.save(karin, req(30, 4, 5)); err != nil || out.GetSettings().GetSchoolStart().GetDay() != 30 {
			t.Fatalf("saved: %v, %v", out, err)
		}
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED' AND field = 'school_start' AND before_value = '31.07.|4' AND after_value = '30.04.|5'`); n != 1 || s.audits() != 1 {
		t.Errorf("%d rows of the trail, want 1", n)
	}
}
