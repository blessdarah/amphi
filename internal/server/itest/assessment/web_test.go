//go:build integration

package assessment

import (
	"context"
	"crypto/sha256"
	"io"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"unisys/internal/identity"
	"unisys/internal/server"
	"unisys/internal/server/servertest"
)

// browser is a signed-in web app user: a session row made directly, and its cookie.
type browser struct {
	t            *testing.T
	a            *server.App
	host         string
	cookie, csrf string
}

func webSession(t *testing.T, a *server.App, slug, user string) browser {
	t.Helper()
	b := browser{t: t, a: a, host: slug + ".localhost", cookie: "test-" + slug + "-" + user + "-" + time.Now().Format("150405.000000"), csrf: "csrf-" + user}
	h := sha256.Sum256([]byte(b.cookie))
	now := time.Now()
	err := a.DB().Tx(servertest.AsTenant(t, a, slug), func(ctx context.Context) error {
		return identity.WebSessions{}.SaveSession(ctx, identity.Session{IDHash: h[:], UserID: servertest.SeedID(slug, "user:"+user),
			CSRF: b.csrf, IDToken: "x", CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(time.Hour)})
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (b browser) send(method, path string, body io.Reader, contentType string) (int, string, string) {
	b.t.Helper()
	req := httptest.NewRequest(method, path, body)
	req.Host = b.host
	req.Header.Set("Cookie", "session="+b.cookie)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
		req.Header.Set(identity.CSRFHeader, b.csrf)
	}
	rec := httptest.NewRecorder()
	b.a.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String(), rec.Header().Get("Location")
}

func (b browser) get(path string) (int, string, string) { return b.send("GET", path, nil, "") }

func (b browser) post(path string, form url.Values) (int, string, string) {
	return b.send("POST", path, strings.NewReader(form.Encode()), "application/x-www-form-urlencoded")
}

// The marks pages (Paper P5-19): the Results board, the lecturer's grid (a bad mark comes back
// marked and nothing is saved), CA items, submit; the HOD's review with return and approve;
// the Dean's approval.
func TestWebMarks(t *testing.T) {
	m, a := newMarksSchool(t, false)
	lect, hod, dean := webSession(t, a, m.slug, "lect"), webSession(t, a, m.slug, "hod"), webSession(t, a, m.slug, "dean")
	s1, s2, s3 := m.students[0], m.students[1], m.students[2]

	// The board: the HOD sees the offering not started; the lecturer opens it from "My teaching".
	if st, page, _ := hod.get("/admin/marks"); st != 200 || !strings.Contains(page, "Data Structures") || !strings.Contains(page, "Not started") {
		t.Fatalf("hod board: %d", st)
	}
	if st, page, _ := lect.get("/admin/marks?scope=mine"); st != 200 || !strings.Contains(page, "/admin/marks/offerings/"+m.offering) {
		t.Fatalf("lecturer board: %d", st)
	}
	st, _, to := lect.get("/admin/marks/offerings/" + m.offering)
	if st != 303 || !strings.HasPrefix(to, "/admin/marks/") {
		t.Fatalf("open: %d %s", st, to)
	}
	sheet := to
	if st, page, _ := lect.get(sheet); st != 200 || !strings.Contains(page, "3 students · CA /30 · exam /70") || !strings.Contains(page, "CA items") {
		t.Fatalf("sheet: %d", st)
	}

	// CA items, then the grid.
	items := url.Values{"version": {"1"}, "i0.code": {"CA"}, "i0.name": {"Coursework"}, "i0.max": {"30"}, "i1.code": {""}, "i1.name": {""}, "i1.max": {""}}
	if st, _, to := lect.post(sheet+"/items", items); st != 303 || !strings.HasSuffix(to, "done=items") {
		t.Fatalf("items: %d %s", st, to)
	}
	cell := func(student, item string) string {
		if item == "" {
			item = "_exam"
		}
		return "m." + student + "." + item
	}
	bad := url.Values{cell(s1, "CA"): {"31"}, cell(s1, ""): {"40"}}
	if st, page, _ := lect.post(sheet+"/marks", bad); st != 422 || !strings.Contains(page, "At most 30") || !strings.Contains(page, "1 mark needs fixing. Nothing was saved.") {
		t.Fatalf("bad mark: %d", st)
	}
	good := url.Values{cell(s1, "CA"): {"21"}, cell(s1, ""): {"41.5"}, cell(s2, "CA"): {"ABS"}, cell(s2, ""): {"52"}, cell(s3, "CA"): {"18"}, cell(s3, ""): {"exc"}}
	if st, _, to := lect.post(sheet+"/marks", good); st != 303 || !strings.HasSuffix(to, "done=saved") {
		t.Fatalf("save: %d %s", st, to)
	}
	_, page, _ := lect.get(sheet + "?submit=1")
	if !strings.Contains(page, "62.5") || !strings.Contains(page, "Ready to submit.") || !strings.Contains(page, "The sheet locks when you submit") {
		t.Fatal("after saving: totals, checks or the submit dialog")
	}
	if st, _, to := lect.post(sheet+"/submit", url.Values{"version": {"2"}}); st != 303 || !strings.HasSuffix(to, "done=submitted") {
		t.Fatalf("submit: %d %s", st, to)
	}

	// The HOD: return needs a comment; then approve sends it to the Dean, who approves.
	_, page, _ = hod.get(sheet)
	if !strings.Contains(page, "Approve, send to Dean") || !strings.Contains(page, "Return with comments") {
		t.Fatal("hod review actions")
	}
	if st, page, _ := hod.post(sheet+"/return", url.Values{"version": {"3"}}); st != 422 || !strings.Contains(page, "Say what to fix.") {
		t.Fatalf("return without comment: %d", st)
	}
	if st, _, _ := hod.post(sheet+"/approve", url.Values{"version": {"3"}}); st != 303 {
		t.Fatalf("hod approve: %d", st)
	}
	if _, page, _ := lect.get(sheet); !strings.Contains(page, "Waiting for the Dean") || strings.Contains(page, `name="m.`) {
		t.Fatal("lecturer after submit: locked and waiting")
	}
	if st, _, _ := dean.post(sheet+"/approve", url.Values{"version": {"4"}}); st != 303 {
		t.Fatalf("dean approve: %d", st)
	}
	if _, page, _ := hod.get("/admin/marks?status=approved"); !strings.Contains(page, "Data Structures") {
		t.Fatal("board after approval")
	}
}
