package yearreport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image/jpeg"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/letters"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/crypto"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// How a report ends (YEAR-REPORT §1, §6; slice 9B.51; REQ-CUST-ACAD-101): the place and the date, the line of the school, the picture of the signature and the name of
// who signs. Who that is and with which picture answers core letters; a finished version keeps its own copy, sealed.

// Signers answers who signs (core letters).
type Signers interface {
	Leadership(ctx context.Context, tx pgx.Tx, now time.Time, siteID string) (letters.Signer, error)
	Person(ctx context.Context, tx pgx.Tx, userID string) (letters.Signer, error)
}

// Sealed are the columns with sealed values, for the rotation of the keys.
var Sealed = []sealed.Column{{Table: "year_report_versions", ID: "report_id", Column: "signature_sealed", FieldColumn: "version", Label: "year_report_signature"}}

// ending is how a report that is finished now would end; stored is nil when nobody signs.
type ending struct {
	stored  *learningv1.StoredYearReportEnd
	picture *pdf.Picture
	// missing is what the end lacks, for the list of what is empty.
	missing []learningv1.YearReportEndGap
}

// ends works the end of a report out. A correction keeps the one of the version it corrects as long as nothing is missing there.
func (s *Reports) ends(ctx context.Context, tx pgx.Tx, now time.Time, v *view) error {
	t, c := v.template, v.child
	if last, ok := c.report.last(); ok && last.content.GetEnd() != nil {
		e := last.content.GetEnd()
		picture, err := s.signature(ctx, tx, c.report.id, last)
		if err != nil {
			return err
		}
		if t.signer == signsNobody || e.GetDated() && e.GetName() != "" && picture != nil {
			v.end = ending{stored: e, picture: picture}
			return nil
		}
	}
	if t.signer == signsNobody {
		return nil
	}
	var who letters.Signer
	var err error
	lacks := learningv1.YearReportEndGap_YEAR_REPORT_END_GAP_LEADERSHIP
	if t.signer == signsLeadership {
		who, err = s.Signers.Leadership(ctx, tx, now, c.siteID)
	} else if lacks = learningv1.YearReportEndGap_YEAR_REPORT_END_GAP_COACH; c.coachActive {
		who, err = s.Signers.Person(ctx, tx, c.coach.id)
	}
	if err != nil {
		return err
	}
	var site string
	if c.siteID != "" {
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT name FROM sites WHERE site_id = $1::uuid), '')`, c.siteID).Scan(&site); err != nil {
			return err
		}
	}
	v.end = ending{stored: &learningv1.StoredYearReportEnd{DateLine: t.dateLine(site), Line: t.signLine, Name: who.Name, Dated: t.dated != nil}, picture: who.Picture}
	if who.Picture != nil {
		sum := sha256.Sum256(who.Picture.JPEG)
		v.end.stored.SignatureSha256 = hex.EncodeToString(sum[:])
	}
	if t.dated == nil {
		v.end.missing = append(v.end.missing, learningv1.YearReportEndGap_YEAR_REPORT_END_GAP_DATE)
	}
	if who.ID == "" {
		v.end.missing = append(v.end.missing, lacks)
	}
	return nil
}

// dateLine is "Spielhausen, Juli 2027" in the language of the reports; without a date the place alone.
func (t *template) dateLine(site string) string {
	l := languages[t.language]
	var on string
	switch {
	case t.dated != nil && t.datedMonth:
		on = l.month(*t.dated)
	case t.dated != nil && t.language == i18n.FrCH:
		on = "le " + l.date(*t.dated)
	case t.dated != nil:
		on = l.date(*t.dated)
	}
	if on != "" && site != "" {
		return site + ", " + on
	}
	return site + on
}

// seal is the copy of the signature that a version keeps; nil without one.
func (s *Reports) seal(e ending, reportID string, version int) ([]byte, error) {
	if e.picture == nil {
		return nil, nil
	}
	return s.Keys.Seal(e.picture.JPEG, crypto.AAD(reportID, strconv.Itoa(version)))
}

// signature opens the copy a version keeps; nil without one, and when it does not open now.
func (s base) signature(ctx context.Context, db Querier, reportID string, v version) (*pdf.Picture, error) {
	if v.content.GetEnd().GetSignatureSha256() == "" {
		return nil, nil
	}
	var stored []byte
	if err := db.QueryRow(ctx, `SELECT signature_sealed FROM year_report_versions WHERE report_id = $1::uuid AND version = $2`, reportID, v.number).Scan(&stored); err != nil {
		return nil, err
	}
	if s.Keys == nil {
		return nil, nil
	}
	file, err := s.Keys.Open(stored, crypto.AAD(reportID, strconv.Itoa(v.number)))
	if err != nil {
		s.Log.WarnContext(ctx, "the signature of a finished year report does not open", "report", reportID, "version", v.number)
		return nil, nil
	}
	size, err := jpeg.DecodeConfig(bytes.NewReader(file))
	return &pdf.Picture{JPEG: file, Width: size.Width, Height: size.Height}, err
}

// endProto is the end of a finished version as it is read; nil when nobody signed.
func (s base) endProto(ctx context.Context, db Querier, reportID string, v version) (*learningv1.YearReportEnd, error) {
	e := v.content.GetEnd()
	if e == nil {
		return nil, nil
	}
	out := &learningv1.YearReportEnd{DateLine: e.GetDateLine(), Line: e.GetLine(), Name: e.GetName()}
	picture, err := s.signature(ctx, db, reportID, v)
	if picture != nil {
		out.Signature = picture.JPEG
	}
	out.Unreadable = picture == nil && e.GetSignatureSha256() != ""
	return out, err
}

// The signature on paper: as large as in a letter, and the room for one by hand.
const (
	signWidth  = 141.7
	signHeight = 56.7
)

// end draws the end of the report in one piece on one page.
func (s *sheet) end(e *learningv1.StoredYearReportEnd, picture *pdf.Picture) {
	if e == nil {
		return
	}
	wrapped := func(text string) []string {
		if strings.TrimSpace(text) == "" {
			return nil
		}
		return pdf.Wrap(text, textWidth, bodySize, false, 0)
	}
	above, name := append(wrapped(e.GetDateLine()), wrapped(e.GetLine())...), wrapped(e.GetName())
	s.room(float64(len(above)+len(name))*bodyLead + signHeight + 24)
	s.y -= 12
	write := func(lines []string) {
		for _, line := range lines {
			s.page().Text(false, bodySize, pdf.Margin, s.y, line)
			s.y -= bodyLead
		}
	}
	write(above)
	s.y -= signHeight - 4
	if picture != nil {
		scale := min(signWidth/float64(picture.Width), signHeight/float64(picture.Height))
		s.page().Picture(picture, pdf.Margin, s.y, float64(picture.Width)*scale, float64(picture.Height)*scale)
	}
	s.y -= 12
	write(name)
}
