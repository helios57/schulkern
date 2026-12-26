package permissions

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

const maxPrinted = 2000

// ExportAllowed prints the list as the page shows it. See the contract in permissions.proto.
func (s *Service) ExportAllowed(req *corev1.ExportAllowedRequest, stream grpc.ServerStreamingServer[corev1.ExportAllowedResponse]) error {
	ctx := stream.Context()
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	children, err := chosen("student_ids", req.GetStudentIds())
	if err != nil {
		return err
	}
	asked, err := chosen("topic_ids", req.GetTopicIds())
	if err != nil {
		return err
	}
	narrowed, err := command.Text("narrowed", req.GetNarrowed(), maxText)
	if err != nil {
		return err
	}
	var name string
	var data []byte
	if err := s.run.Read(ctx, "printing what is allowed", func(tx pgx.Tx, now time.Time) error {
		all := &corev1.ListAllowedResponse{}
		if err := list(ctx, tx, now, p, "", all); err != nil {
			return err
		}
		look, err := lists.ReadLook(ctx, tx, now, p.UserID)
		if err != nil {
			return err
		}
		sheet := printed(look.Locale, all, children, asked)
		sheet.Note = narrowed
		name, data, err = lists.TextsPDF(ctx, tx, now, p.UserID, sheet)
		return err
	}); err != nil {
		return err
	}
	return lists.Pieces(data, func(b []byte) error {
		err := stream.Send(&corev1.ExportAllowedResponse{FileName: name, Data: b})
		name = ""
		return err
	})
}

func chosen(field string, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ids {
		if id = command.Canonical(id); id == "" {
			return nil, command.Invalid(field)
		}
		out[id] = true
	}
	if len(out) == 0 || len(out) > maxPrinted {
		return nil, command.Invalid(field)
	}
	return out, nil
}

// printed is the sheet: for each child what is allowed, topic by topic. A child or a topic she does not see is left out as if it were not there.
func printed(l i18n.Locale, all *corev1.ListAllowedResponse, children, asked map[string]bool) lists.TextSheet {
	t := func(k i18n.Key) string { return i18n.T(l, k, nil) }
	out := lists.TextSheet{Title: t(i18n.AllowedTitle), File: t(i18n.AllowedFile), Foot: t(i18n.AllowedFoot), Of: len(all.GetChildren()),
		Heads: [3]string{t(i18n.AllowedChild), t(i18n.AllowedWhat), t(i18n.AllowedClass)}}
	for _, c := range all.GetChildren() {
		if !children[c.GetStudentId()] {
			continue
		}
		var lines []string
		if d := c.GetComesOn(); d != nil {
			lines = append(lines, i18n.T(l, i18n.AllowedFrom, map[string]string{"date": fmt.Sprintf("%02d.%02d.%d", d.GetDay(), d.GetMonth(), d.GetYear())}))
		}
		for _, topic := range all.GetTopics() {
			i := slices.IndexFunc(c.GetAnswers(), func(a *corev1.AllowedAnswer) bool { return a.GetTopicId() == topic.GetId() })
			if i < 0 || !asked[topic.GetId()] {
				continue
			}
			a, name := c.GetAnswers()[i], topic.GetName()
			if topic.GetPhoto() {
				name = i18n.T(l, i18n.PermissionPhotos, map[string]string{"audience": name})
			}
			says := t(i18n.PermissionOpen)
			switch {
			case a.Choice != nil && int(a.GetChoice()) < len(topic.GetOptions()):
				says = topic.GetOptions()[a.GetChoice()]
			case a.Choice != nil:
				says = t(map[bool]i18n.Key{false: i18n.AllowedNo, true: i18n.AllowedYes}[a.GetChoice() > 0])
			}
			if a.GetWithdrawalReported() {
				says += " (" + t(i18n.AllowedWithdrawal) + ")"
			}
			lines = append(lines, name+": "+says)
		}
		out.Rows = append(out.Rows, lists.TextRow{Name: strings.TrimSpace(c.GetLastName() + " " + c.GetFirstName()), Text: strings.Join(lines, "\n"), Remark: c.GetClassName()})
	}
	return out
}
