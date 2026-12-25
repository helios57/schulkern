// Package logins is the feature of the children's logins for the external services a school gives out (ADR-24; issue #398; REQ-CUST-GOV-059 to
// -061; UJ-17.S130 to S136): the school's own list of services, the user names and passwords of each child, slips to print, and the log of who changed
// them and, unless the school switched it off, saw or printed them. It imports only core and the shared libraries; disabled, its services answer UNIMPLEMENTED and its data stays, while
// its maintenance (retention, key rotation) goes on.
//
// Every value is sealed with internal/crypto for its child, its service and its field. A secret one is opened only for RevealLogin and PrintLogins,
// and while the school logs them each is an entry in the same transaction: no entry, no answer. No log line, event, notice, error, job or stored answer
// of a command carries a value. Who may open which child's logins is one question with one answer: Service.children.
package logins

import (
	"errors"

	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	loginsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "logins"

// Feature is the logins feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name:       Name,
		Services:   []*grpc.ServiceDesc{&loginsv1.LoginsService_ServiceDesc, &loginsv1.LoginServicesService_ServiceDesc},
		Maintain:   Retention,
		Sealed:     []sealed.Column{{Table: "student_login_values", ID: "student_id", Column: "value_sealed", FieldColumn: "place"}},
		SchoolYear: feature.SchoolYear{Nothing: "a login belongs to a child until she has left"},
		Register: func(r *feature.Registrar) error {
			// Without a key nothing could be sealed: the installation does not start.
			if r.FieldKeys == nil || r.FieldKeys.Version() == 0 {
				return errors.New("SCHULKERN_FIELD_KEYS is required")
			}
			s := NewService(r.Pool, r.Clock, r.Log, r.FieldKeys, r.Duty, r.Wake)
			r.Service(&loginsv1.LoginsService_ServiceDesc, s)
			r.Service(&loginsv1.LoginServicesService_ServiceDesc, s.Services())
			RegisterTopics()
			if r.Topics != nil {
				r.Topics.Register(Name, i18n.NoticeTopicLogins) // she chooses how the email about it comes (REQ-CUST-COMM-011)
			}
			if r.Notices != nil {
				for kind, renderer := range Renderers() {
					r.Notices.Register(kind, renderer)
				}
			}
			return nil
		},
	}
}
