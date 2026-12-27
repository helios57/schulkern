package app

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The letters of the school through the whole wiring (issue #537): the templates, who signs and the signature are the school leadership's, writing and the trial children the
// office's; a letter opens for the office and for the parent it was sent to, and for nobody else, whoever has its ID; a personal key reaches none of it.
//
// @UJ-19.E50
// @UJ-11.E66
func TestLetters_whoDoesWhat(t *testing.T) {
	const rpc = "/schulkern.core.v1.LetterService/"
	ctx := context.Background()
	pool := testfx.NewPool(t)
	text := func(sql string, args ...any) (v string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET status = 'ACTIVE' WHERE status <> 'ACTIVE'`); err != nil {
		t.Fatal(err)
	}
	leo := text(`SELECT student_id::text FROM students WHERE first_name = 'Leo'`)
	in := startInstallation(t, pool, nil, nil)
	andrea := in.staffSocket(seed.Andrea)
	must := func(method string, req, out proto.Message) {
		t.Helper()
		if code, msg := andrea.Unary(rpc+method, req, out); code != 0 {
			t.Fatalf("%s: %d %s", method, code, msg)
		}
	}
	// The secretary writes a letter about Leo; it is not sent yet.
	place, address := "Spielwil", "Mirjam Keller"
	letter := &corev1.GetLetterDraftRequest{StudentId: leo, TemplateId: text(`SELECT template_id::text FROM letter_templates WHERE name = 'Schulbestätigung'`), Place: &place, Address: &address,
		SignerUserId: text(`SELECT user_id::text FROM users WHERE email = $1`, seed.Karin.Email), Values: []*corev1.LetterValue{{Placeholder: "Geburtsdatum", Value: "1. Mai 2016"}}}
	var draft corev1.GetLetterDraftResponse
	must("GetLetterDraft", letter, &draft)
	var written corev1.WriteLetterResponse
	must("WriteLetter", &corev1.WriteLetterRequest{IdempotencyKey: newKey(), Letter: letter, Fingerprint: draft.Fingerprint}, &written)
	opens := func(who *testfx.RPC) (codes.Code, bool) {
		var first corev1.OpenLetterResponse
		stream := who.Open(rpc+"OpenLetter", &corev1.OpenLetterRequest{Id: written.Id})
		r, ok := who.Recv(stream, &first)
		pdf := strings.HasPrefix(string(first.GetFile().GetData()), "%PDF")
		for ok {
			r, ok = who.Recv(stream, &corev1.OpenLetterResponse{})
		}
		return codes.Code(r.Code), pdf
	}
	if code, pdf := opens(andrea); code != codes.OK || !pdf {
		t.Errorf("the secretary: %s, a PDF: %t", code, pdf)
	}
	mirjam := in.socketOf(seed.Mirjam, false)
	if code, pdf := opens(mirjam); code != codes.NotFound || pdf {
		t.Errorf("her mother before it is sent: %s, a PDF: %t", code, pdf)
	}
	must("SendLetter", &corev1.SendLetterRequest{IdempotencyKey: newKey(), Id: written.Id}, &corev1.SendLetterResponse{})
	if code, pdf := opens(mirjam); code != codes.OK || !pdf {
		t.Errorf("her mother: %s, a PDF: %t", code, pdf)
	}

	settings := map[string]proto.Message{"GetLetterSettings": &corev1.GetLetterSettingsRequest{}, "SaveLetterTemplate": &corev1.SaveLetterTemplateRequest{}, "RemoveLetterTemplate": &corev1.RemoveLetterTemplateRequest{},
		"SaveLetterRules": &corev1.SaveLetterRulesRequest{}}
	own := map[string]proto.Message{"GetOwnSignature": &corev1.GetOwnSignatureRequest{}, "SaveOwnSignature": &corev1.SaveOwnSignatureRequest{}}
	work := map[string]proto.Message{"ListTrialChildren": &corev1.ListTrialChildrenRequest{}, "SaveTrialChild": &corev1.SaveTrialChildRequest{}, "RemoveTrialChild": &corev1.RemoveTrialChildRequest{},
		"GetLetterDraft": letter, "WriteLetter": &corev1.WriteLetterRequest{Letter: letter}, "ListLetters": &corev1.ListLettersRequest{StudentId: leo},
		"SendLetter": &corev1.SendLetterRequest{Id: written.Id}, "RemoveLetter": &corev1.RemoveLetterRequest{Id: written.Id}}
	refused := func(name string, who *testfx.RPC, calls map[string]proto.Message) {
		t.Helper()
		for method, req := range calls {
			if code, _ := who.Unary(rpc+method, req, &corev1.WriteLetterResponse{}); code != int(codes.PermissionDenied) {
				t.Errorf("%s, %s: %d", name, method, code)
			}
		}
	}
	refused("the secretary", andrea, settings)
	refused("the secretary", andrea, own)
	lukas, nora := in.staffSocket(seed.Lukas), in.socketOf(seed.Nora, false)
	for name, who := range map[string]*testfx.RPC{"her mother": mirjam, "her teacher": lukas, "a student": nora} {
		refused(name, who, settings)
		refused(name, who, work)
	}
	// UJ-11.E66: a coach has a signature of his own, and nobody reads or changes that of somebody else.
	refused("her mother", mirjam, own)
	refused("a student", nora, own)
	var mine corev1.GetOwnSignatureResponse
	if code, _ := lukas.Unary(rpc+"GetOwnSignature", &corev1.GetOwnSignatureRequest{}, &mine); code != int(codes.OK) || !mine.Signs || mine.Leads || len(mine.Picture) != 0 || mine.Function != "" {
		t.Errorf("the coach: %d, %v", code, &mine)
	}
	for name, who := range map[string]*testfx.RPC{"her teacher": lukas, "a student": nora} {
		if code, pdf := opens(who); code != codes.PermissionDenied || pdf {
			t.Errorf("%s opens the letter: %s, a PDF: %t", name, code, pdf)
		}
	}
	if code, pdf := opens(in.socketOf(seed.Person{Email: "sandra@example.ch", FirstName: "Sandra", LastName: "Wyss"}, false)); code != codes.NotFound || pdf {
		t.Errorf("another mother: %s, a PDF: %t", code, pdf)
	}

	secret := personalKey(t, pool, seed.Karin.Email)
	for _, method := range []string{"ListLetters", "OpenLetter", "GetOwnSignature", "ListTrialChildren"} {
		req, _ := http.NewRequest(http.MethodPost, in.base+"/api/v1"+rpc+method, strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusForbidden || !strings.Contains(string(body), `"browser_only"`) {
			t.Errorf("%s through a key: %d %s", method, res.StatusCode, body)
		}
	}
	http.DefaultClient.CloseIdleConnections()
	if got := text(`SELECT string_agg(field || ' ' || after_value, ', ' ORDER BY at, entry_id) FROM admin_audit_log WHERE action = 'LETTER_CHANGED'`); got != "letter_written Schulbestätigung, letter_sent Schulbestätigung" {
		t.Errorf("the log: %s", got)
	}
}
