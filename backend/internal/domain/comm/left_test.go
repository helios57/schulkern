package comm

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// Whoever leaves a page while a photo or a file loads causes no error in the log (#105); a query that fails is one.
func TestServe_whoeverLeavesCausesNoError(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"she left":         {context.Canceled, ""},
		"the query failed": {errors.New("geheim"), `level=ERROR msg="comm: reading a file failed" class=database`},
	} {
		var logs bytes.Buffer
		s := NewService(feature.Deps{Log: slog.New(slog.NewTextHandler(&logs, nil)),
			Person: func(*http.Request) (session.Principal, bool) { return session.Principal{UserID: "u"}, true }})
		w := httptest.NewRecorder()
		s.serve(func(context.Context, session.Principal, string) (file, error) { return file{}, tc.err }, w, httptest.NewRequest(http.MethodGet, FilesPath+"/x", nil))
		if got := strings.TrimSpace(logs.String()); w.Code != http.StatusInternalServerError || !strings.HasSuffix(got, tc.want) || (got == "") != (tc.want == "") {
			t.Errorf("%s: %d, %q", name, w.Code, got)
		}
	}
}
