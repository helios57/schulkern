package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// Who may no longer know a child is asked again before a command is kept (people.AskAgain, REQ-CUST-SAFE-012): a pickup restriction may be recorded while
// the command waits for a lock. Two lists hold that together, so nobody writes a command that forgets it: every place that keeps commands by their
// key asks or stands here with the reason, and so does every command without a key, which runs in no such place.

const (
	ownAccount = "it is about the account of the caller"
	noPupil    = "it is about a setting, a list or a member of the staff, and holds no child's row"
	asks       = "its transaction ends with people.AskAgain (people.Asking)"
)

// notAsked are the files that keep commands without asking again.
var notAsked = map[string]string{
	"core/auth/account.go":                 ownAccount,
	"core/auth/apikeys.go":                 ownAccount,
	"core/settings/settingsrpc/service.go": noPupil,
	"core/settings/settingsrpc/theme.go":   noPupil,
	"core/staff/service.go":                noPupil,
	"domain/epochs/catalog/coaching.go":    noPupil,
	"domain/epochs/catalog/levelbands.go":  noPupil,
	"domain/epochs/catalog/scope.go":       noPupil,
	"domain/epochs/catalog/service.go":     noPupil,
	"domain/epochs/catalog/year.go":        noPupil,
	"domain/epochs/kinds/service.go":       noPupil,
	"domain/epochs/modules/service.go":     noPupil,
	"domain/epochs/surveys/service.go":     ownAccount,
	"domain/health/emergency.go":           "it notes a tap of *Notfall* inside the service whose runner asks; an emergency card opens at once",
}

func TestCommands_askAgainBeforeTheyAreKept(t *testing.T) {
	keeps := 0
	if err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name, code := strings.TrimPrefix(filepath.ToSlash(path), "../"), string(data)
		if !strings.Contains(code, "INSERT INTO processed_commands") {
			if notAsked[name] != "" {
				t.Errorf("%s keeps no commands: take it out of notAsked", name)
			}
			return nil
		}
		keeps++
		kept := strings.Count(code, "INSERT INTO processed_commands")
		switch asks := strings.Count(code, "AskAgain(ctx, tx)"); {
		case notAsked[name] != "" && asks > 0:
			t.Errorf("%s asks again: take it out of notAsked", name)
		case notAsked[name] == "" && asks < kept:
			t.Errorf("%s keeps commands in %d places and asks again in %d: people.AskAgain(ctx, tx) after the command, or a reason in notAsked", name, kept, asks)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if keeps < 25 {
		t.Errorf("only %d places keep commands", keeps)
	}
}

// withoutKey are the commands whose request has no idempotency key, with where they ask again or why not.
var withoutKey = map[string]string{
	"/schulkern.weekplans.v1.WeekPlanService/PrintWeekPlans":            "weekplans.Service.sights in the transaction that reads the plans",
	"/schulkern.account.v1.AccountService/MarkNotificationsRead":        ownAccount,
	"/schulkern.account.v1.AccountService/RenewPush":                    ownAccount,
	"/schulkern.account.v1.AccountService/SetAppearance":                ownAccount,
	"/schulkern.account.v1.AccountService/SetNotificationPreference":    ownAccount,
	"/schulkern.account.v1.AccountService/SetPush":                      ownAccount,
	"/schulkern.safety.v1.AttendanceService/MarkEvacuation":             "people.Asking in the transaction of the ticks",
	"/schulkern.safety.v1.RollCallService/MarkRollCall":                 "people.Asking in the transaction of the ticks",
	"/schulkern.account.v1.CalendarService/CreateCalendarFeed":          ownAccount,
	"/schulkern.account.v1.CalendarService/RenewCalendarFeed":           ownAccount,
	"/schulkern.account.v1.DeviceService/PairDevice":                    noPupil,
	"/schulkern.account.v1.DeviceService/RevokeDevice":                  noPupil,
	"/schulkern.account.v1.DeviceService/SetDeviceDays":                 noPupil,
	"/schulkern.comm.v1.AnnouncementService/MarkAnnouncementRead":       ownAccount,
	"/schulkern.comm.v1.MessageService/MarkThreadRead":                  ownAccount,
	"/schulkern.core.v1.AdapterService/ApplyRoster":                     asks,
	"/schulkern.core.v1.FamilyFormService/PrintFamilyForm":              "people.Asking around every read that writes the access log (familyform.logged)",
	"/schulkern.core.v1.ChildListService/ReadChildList":                 "people.Asking around every read that writes the access log (childlists.logged)",
	"/schulkern.core.v1.ChildListService/PrintChildList":                "people.Asking around every read that writes the access log (childlists.logged)",
	"/schulkern.core.v1.DocumentService/OpenDocument":                   asks,
	"/schulkern.core.v1.DocumentService/OpenDocumentLetter":             asks,
	"/schulkern.core.v1.FeedbackService/Send":                           ownAccount,
	"/schulkern.core.v1.OfficeCalendarService/CreatePersonCalendarFeed": asks,
	"/schulkern.core.v1.OfficeCalendarService/RenewPersonCalendarFeed":  asks,
	"/schulkern.epochs.v1.CatalogImportService/ApplyCatalogImport":      noPupil,
	"/schulkern.epochs.v1.CatalogImportService/DryRunCatalogImport":     noPupil,
	"/schulkern.events.v1.EventService/Subscribe":                       "the stream asks by itself (core/events)",
	"/schulkern.health.v1.DiagnosisService/OpenDiagnosisDocument":       asks,
	"/schulkern.health.v1.DiagnosisService/PrintDiagnoses":              asks,
	"/schulkern.health.v1.EmergencyListService/PrintEmergencyList":      asks,
	"/schulkern.health.v1.HealthAccessLogService/CheckAccessLog":        noPupil,
	"/schulkern.health.v1.HealthService/OpenEmergencyCard":              asks,
	"/schulkern.health.v1.HealthService/ReadHealthInSingleCase":         asks,
	"/schulkern.health.v1.HealthService/ReadParentsNote":                asks,
	"/schulkern.logins.v1.LoginsService/PrintLogins":                    asks,
	"/schulkern.logins.v1.LoginsService/RevealLogin":                    asks,
	"/schulkern.meals.v1.MealImportService/ApplyMealImport":             asks,
	"/schulkern.meals.v1.MealImportService/DryRunMealImport":            asks,
}

func TestCommands_withoutAKeyAskToo(t *testing.T) {
	seen := map[string]bool{}
	protoregistry.GlobalFiles.RangeFiles(func(f protoreflect.FileDescriptor) bool {
		for i := range f.Services().Len() {
			for j := range f.Services().Get(i).Methods().Len() {
				rpc := f.Services().Get(i).Methods().Get(j)
				name := "/" + string(rpc.Parent().FullName()) + "/" + string(rpc.Name())
				if !strings.HasPrefix(name, "/schulkern.") || authz.Reads(name) || rpc.Input().Fields().ByName("idempotency_key") != nil {
					continue
				}
				seen[name] = true
				if withoutKey[name] == "" {
					t.Errorf("%s has no idempotency key: say in withoutKey where it asks again whether a restriction names the caller", name)
				}
			}
		}
		return true
	})
	for name := range withoutKey {
		if !seen[name] {
			t.Errorf("%s in withoutKey is no such command", name)
		}
	}
}
