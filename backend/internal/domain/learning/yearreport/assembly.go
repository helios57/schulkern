package yearreport

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Renderers are the texts of the notices, listed only while the reader may see the child.
func Renderers() map[string]notify.Renderer {
	text := func(what, own i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicYearReport, nil), Link: "/"}
			if v.Student == nil {
				return t
			}
			t.Link = pathFamily + v.Student.ID + "/" + v.RelatedID
			key := what
			if v.Student.Sight.Own {
				key = own
			}
			t.What = i18n.T(l, key, map[string]string{"student": v.Student.FirstName, "year": v.Params.Subject})
			return t
		}}
	}
	return map[string]notify.Renderer{
		KindReady:      text(i18n.NoticeYearReportReady, i18n.NoticeYearReportReadyOwn),
		KindCorrected:  text(i18n.NoticeYearReportCorrected, i18n.NoticeYearReportCorrectedOwn),
		KindOpens:      ownWork(pathOpen, i18n.NoticeYearReportOpensOne, i18n.NoticeYearReportOpens),
		KindDue:        ownWork(pathOpen, i18n.NoticeYearReportDueOne, i18n.NoticeYearReportDue),
		KindDueReading: ownWork("/year-reports", i18n.NoticeYearReportDueReadingOne, i18n.NoticeYearReportDueReading),
		KindDueFinish:  ownWork(pathOpen, i18n.NoticeYearReportDueFinishOne, i18n.NoticeYearReportDueFinish),
		KindHandedOn:   aboutReport(i18n.NoticeYearReportHandedOnOne, i18n.NoticeYearReportHandedOnOne, i18n.NoticeYearReportHandedOn),
		KindRead:       aboutReport(i18n.NoticeYearReportReadNone, i18n.NoticeYearReportReadOne, i18n.NoticeYearReportRead),
		KindReopened:   aboutReport(i18n.NoticeYearReportReopened, i18n.NoticeYearReportReopened, i18n.NoticeYearReportReopened),
		KindReminded:   ownWork(pathOpen, i18n.NoticeYearReportReminded, i18n.NoticeYearReportReminded),
	}
}

// RegisterTopics names the topic of the neutral emails: never which child, never a text.
func RegisterTopics() {
	notify.RegisterTopic(KindReady, i18n.NoticeTopicYearReport)
	notify.RegisterTopic(KindCorrected, i18n.NoticeTopicYearReport)
	for _, kind := range []string{KindReminded, KindOpens, KindDue, KindDueReading, KindDueFinish, KindHandedOn, KindRead, KindReopened} {
		notify.RegisterTopic(kind, i18n.NoticeTopicYearReport)
	}
}

// NewTemplates returns the service of the templates.
func NewTemplates(d Deps) *Templates { return &Templates{base: base{d}} }

// NewReports returns the service of the reports.
func NewReports(d Deps) *Reports { return &Reports{base: base{d}} }
