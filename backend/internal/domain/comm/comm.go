// Package comm is the feature of the communication (ADR-24; PLAN Phase 8, milestone 8A): the letters and events of the school with
// their registrations. It imports only core and the shared libraries and works without any other feature; disabled, its services
// answer UNIMPLEMENTED, its routes do not exist and its data stays.
package comm

import (
	"net/http"

	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/childlists"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "comm"

// Feature is the comm feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name:       Name,
		SchoolYear: feature.SchoolYear{Nothing: "announcements, conferences and consents belong to a day or to a child, not to a school year"},
		Services:   []*grpc.ServiceDesc{&commv1.AnnouncementService_ServiceDesc, &commv1.ConferenceService_ServiceDesc, &commv1.ConferenceRoundService_ServiceDesc, &commv1.ConferenceNoteService_ServiceDesc, &commv1.ConsentService_ServiceDesc, &commv1.ListRequestService_ServiceDesc, &commv1.MessageService_ServiceDesc, &commv1.ChildCalendarService_ServiceDesc, &commv1.PhoneListService_ServiceDesc, &commv1.CommSettingsService_ServiceDesc},
		Maintain:   Retention,
		Sealed:     []sealed.Column{{Table: "conference_notes", ID: "student_id", Column: "text_sealed", FieldColumn: "place", Label: "conference_note"}},
		Register: func(r *feature.Registrar) error {
			if r.FieldKeys == nil {
				return errNoKeys // the installation does not start
			}
			s := NewService(r.Deps)
			r.Service(&commv1.AnnouncementService_ServiceDesc, AnnouncementService{Service: s})
			// The conferences with parents (slice 8A.6).
			r.Service(&commv1.ConferenceService_ServiceDesc, ConferenceService{Service: s})
			// The rounds of conferences (slice 9B.40).
			r.Service(&commv1.ConferenceRoundService_ServiceDesc, RoundService{Service: s})
			r.Job(JobFollowRound, s.followRoundJob)
			// The notes of the conferences and the short talks (slice 9B.45).
			r.Service(&commv1.ConferenceNoteService_ServiceDesc, NoteService{Service: s})
			// The photo consent and the consent forms (slice 8A.8).
			r.Service(&commv1.ConsentService_ServiceDesc, ConsentService{Service: s})
			// The questions of a list of children to the parents (slice 9B.22).
			r.Service(&commv1.ListRequestService_ServiceDesc, RequestService{Service: s})
			r.Job(JobRequestHint, s.requestHintJob)
			if r.ChildLists != nil {
				r.ChildLists.SetAsking(childlists.Asking{Filled: s.requestFilled, Removed: s.requestRemoved})
			}
			// The messages between a family and the school (slice 8A.3).
			r.Service(&commv1.MessageService_ServiceDesc, MessageService{Service: s})
			r.Service(&commv1.ChildCalendarService_ServiceDesc, ChildCalendarService{Service: s})
			r.Job(JobDeliver, s.deliverJob)
			r.Job(JobAbsence, s.absenceJob)
			// The phone list of the parents (slices 8A.10 and 9B.8).
			r.Service(&commv1.PhoneListService_ServiceDesc, PhoneListService{Service: s})
			r.Service(&commv1.CommSettingsService_ServiceDesc, SettingsService{Service: s})
			// One notice to many people (slice 8A.1): in the background, in steps that survive a restart.
			r.Job(JobSend, s.sendJob)
			// An event follows its audience until its day; a file goes when nothing shows it any more.
			r.Job(JobFollow, s.followJob)
			r.Job(JobFile, s.fileJob)
			r.Job(JobFollowSeries, s.followSeriesJob)
			r.Job(JobPhones, s.phonesJob)
			if r.People != nil {
				r.People.AddContacts(s)
				r.People.AddHidden(keptAway...)
			}
			if r.Overrides != nil {
				r.Overrides.Register(s.lateKind())
			}
			if r.Calendar != nil {
				r.Calendar.Add(CalendarSource{})
			}
			// The files of the announcements and messages: uploaded and served by HTTP, streamed (REQ-TECH-SYS-005).
			if r.Blobs != nil && r.Person != nil {
				r.Route("POST "+FilesPath, http.NewCrossOriginProtection().Handler(s.upload(letterFiles)))
				r.Route("GET "+FilesPath+"/{id}", s.download(s.readableFile))
				r.Route("POST "+MessageFilesPath, http.NewCrossOriginProtection().Handler(s.upload(messageFiles)))
				r.Route("GET "+MessageFilesPath+"/{id}", s.download(s.messageFile))
			}
			if r.ChildData != nil {
				r.ChildData.AddSource(PhoneListService{Service: s}.ChildData)
			}
			RegisterTopics()
			if r.Topics != nil {
				r.Topics.Register(Name, i18n.NoticeTopicAnnouncement)
				r.Topics.Register(CategoryMessages, i18n.NoticeTopicMessages)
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
