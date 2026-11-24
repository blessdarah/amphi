package student

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"unisys/internal/comms/notification"
	records "unisys/internal/lifecycle/student"
	c "unisys/web/components"
)

func renderString(t *testing.T, comp templ.Component) string {
	t.Helper()
	var b strings.Builder
	if err := comp.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// every page renders its text from the catalogue, in both languages: no key shows raw
func noRawKeys(t *testing.T, page, html string) {
	t.Helper()
	if i := strings.Index(html, "web.student."); i >= 0 {
		t.Errorf("%s: raw key at %q", page, html[i:min(len(html), i+60)])
	}
}

var frame = homePage{Name: "Melvis Achu", Matricule: "UBA26-CS-0418", Initials: "MA", Year: "2026/27", Unread: 3, Section: sectionRequests}

func TestRecordPagesRender(t *testing.T) {
	for _, locale := range []string{"en", "fr"} {
		v := view(locale)
		hub := hubPage{Frame: frame, Sent: "status", DocsLeft: 2, StatusLabel: "Active", StatusTone: c.Success,
			Checklist:   checklist(v, records.Contact{Phone: "+237670000000", EmergencyName: "Peter", EmergencyPhone: "+237670000001"}, 2, false),
			ChecksDone:  1,
			Kinds:       []string{"defer", "withdraw"},
			Corrections: []correctionRow{{ID: uuid.NewString(), Field: "Date of birth", Old: "1 May 2005", New: "2 May 2005", Status: "Needs more", Tone: c.Warning, NeedsInfo: true, Version: 2}},
			Requests:    []requestRow{{ID: uuid.NewString(), Kind: "Deferral", Dates: "1 Feb – 1 Sep 2027", Reason: "Illness", Status: "Submitted", Tone: c.Info, Cancel: true, Version: 1}}}
		got := renderString(t, hubView(v, hub))
		noRawKeys(t, "hub "+locale, got)
		for _, want := range []string{`href="/requests" aria-current="page"`, `action="/requests/status/`, `/cancel"`, `/reply"`, `enctype="multipart/form-data"`,
			`href="/requests/status?kind=defer"`, `href="/requests/status?kind=withdraw"`, `href="/profile"`, `href="/documents"`, `href="/inbox"`,
			`class="x-inbox__badge" aria-hidden="true">3<`, `name="_csrf"`, "x-rec__step--done"} {
			if !strings.Contains(got, want) {
				t.Errorf("hub %s: missing %q", locale, want)
			}
		}

		prof := profilePage{Frame: frame, Name: "Melvis Achu", Matricule: "UBA26-CS-0418", ProgLine: "BSc CS · Level 100", StatusLabel: "Active", StatusTone: c.Success,
			Locked:  []lockedRow{{Label: "Family name", Value: "Achu", Field: "family_name"}, {Label: "Given names", Value: "Melvis", Field: "given_names", Pending: true}, {Label: "Matricule", Value: "UBA26-CS-0418", Mono: true}},
			Contact: contactForm{Phone: "+237670000000", Email: "m@example.com", Version: 4}, Saved: "phone", Errs: map[string]string{"emergencyPhone": "Bad number"}}
		got = renderString(t, profileView(v, prof))
		noRawKeys(t, "profile "+locale, got)
		for _, want := range []string{`action="/profile/contact"`, `name="version" value="4"`, `href="/requests/correction?field=family_name"`, "Bad number",
			`value="+237670000000"`, `aria-invalid="true"`} {
			if !strings.Contains(got, want) {
				t.Errorf("profile %s: missing %q", locale, want)
			}
		}
		if strings.Contains(got, "field=given_names") {
			t.Errorf("profile %s: a field with an open correction offers another", locale)
		}

		docs := docsPage{Frame: frame, Left: 1, Sent: "birth_certificate", Rows: []docRow{
			{ReqID: "r1", Code: "birth_certificate", Name: "Birth certificate", Required: true, State: "rejected", StateLabel: "Not accepted", Tone: c.Danger, Reason: "Blurred", CanUpload: true, Error: "Upload a PDF, JPEG or PNG"},
			{ReqID: "r2", Code: "photo", Name: "Photo", State: "accepted", StateLabel: "Accepted", Tone: c.Success}}}
		got = renderString(t, documentsView(v, docs))
		noRawKeys(t, "documents "+locale, got)
		for _, want := range []string{`id="doc-birth_certificate"`, `action="/documents/r1"`, "Blurred", `type="file"`, `accept="application/pdf,image/jpeg,image/png"`, "Upload a PDF, JPEG or PNG"} {
			if !strings.Contains(got, want) {
				t.Errorf("documents %s: missing %q", locale, want)
			}
		}
		if strings.Contains(got, `action="/documents/r2"`) {
			t.Errorf("documents %s: an accepted document can be replaced", locale)
		}

		corr := correctionPage{Frame: frame, Field: "date_of_birth", Fields: []c.Option{{Value: "family_name", Label: "Family name"}, {Value: "date_of_birth", Label: "Date of birth"}},
			Record: []c.SummaryRow{{Label: "Family name", Value: "Achu"}}, Errs: map[string]string{"proof": "Choose a file"}}
		got = renderString(t, correctionFormView(v, corr))
		noRawKeys(t, "correction "+locale, got)
		for _, want := range []string{`action="/requests/correction"`, `value="date_of_birth" selected`, `name="proof"`, "Choose a file"} {
			if !strings.Contains(got, want) {
				t.Errorf("correction %s: missing %q", locale, want)
			}
		}

		for _, kind := range []string{"defer", "withdraw", "return"} {
			got = renderString(t, statusView(v, statusPage{Frame: frame, Kind: kind, Word: v.T("web.student.requests.withdraw.word")}))
			noRawKeys(t, "status "+kind+" "+locale, got)
			if strings.Contains(got, `name="untilOn"`) != (kind == "defer") || strings.Contains(got, `name="confirm"`) != (kind == "withdraw") {
				t.Errorf("status %s %s: wrong fields", kind, locale)
			}
		}
		got = renderString(t, problemView(v, frame, "No student record found"))
		noRawKeys(t, "problem "+locale, got)
	}
}

func TestInboxPagesRender(t *testing.T) {
	for _, locale := range []string{"en", "fr"} {
		v := view(locale)
		l := listAt(t, "/inbox?source=personal&unread=1", "/inbox", "", "source", "unread")
		tabs, read := inboxTabs(v, l, "personal", true, 3)
		pg := l.pager(v, 26, 25)
		p := inboxPage{Frame: homePage{Name: "Melvis Achu", Initials: "MA", Unread: 3, Section: sectionInbox}, Source: "personal", Unread: true, Count: 3,
			Tabs: tabs, Read: read, Here: l.href(), Pager: &pg,
			New: []inboxRow{{Type: "personal", ID: "n1", Title: "Payment confirmed", Body: "Receipt RCT-1 is ready.", When: "Today, 06:45", Icon: c.IconMoney, Tint: "sage",
				Critical: true, Unread: true, Href: "/fees/receipts/r1"}},
			Earlier: []inboxRow{{Type: "announcement", ID: "a1", Title: "Library opens", Meta: "Announcement · Librarian", When: "Mon 12 Oct, 09:30", Icon: c.IconInbox, Tint: "lilac",
				Href: "/inbox/announcements/a1"}}}
		got := renderString(t, inboxView(v, p))
		noRawKeys(t, "inbox "+locale, got)
		for _, want := range []string{`action="/inbox/read-all"`, `action="/inbox/personal/n1/open"`, `name="to" value="/fees/receipts/r1"`,
			`action="/inbox/announcement/a1/open"`, "x-inbox__item--unread", `href="/inbox?page=2&amp;source=personal&amp;unread=1"`, `href="/inbox/preferences"`,
			`href="/inbox?unread=1"`, `href="/inbox?source=faculty&amp;unread=1"`, "x-inbox__bell--on"} {
			if !strings.Contains(got, want) {
				t.Errorf("inbox %s: missing %q", locale, want)
			}
		}

		prefs := prefsPage{Frame: frame, Saved: true, Sources: []prefRow{{Source: "institution", Label: "University", Body: "x", On: true}, {Source: "faculty", Label: "Faculty", Body: "y"}}}
		got = renderString(t, preferencesView(v, prefs))
		noRawKeys(t, "preferences "+locale, got)
		if !strings.Contains(got, `name="show_institution" value="1" aria-label="University" checked`) || strings.Contains(got, `name="show_faculty" value="1" aria-label="Faculty" checked`) {
			t.Errorf("preferences %s: %s", locale, got)
		}

		got = renderString(t, announcementView(v, announcementPage{Frame: frame, Title: "Campus closed", Sender: "Registrar", Source: "University", Critical: true,
			Paras: []string{"First.", "Second."}}))
		noRawKeys(t, "announcement "+locale, got)
		if !strings.Contains(got, "Campus closed") || strings.Count(got, `class="x-inbox__para"`) != 2 {
			t.Errorf("announcement %s", locale)
		}
	}
}

// One place maps a notification's screen to a student route.
func TestLinkHref(t *testing.T) {
	id := uuid.New()
	for _, tc := range []struct {
		screen string
		params map[string]string
		want   string
	}{
		{notification.ScreenProfile, nil, "/profile"},
		{notification.ScreenDocuments, map[string]string{"requirement": "birth_certificate"}, "/documents#doc-birth_certificate"},
		{notification.ScreenFees, nil, "/fees"},
		{notification.ScreenReceipt, map[string]string{"receiptId": "r1"}, "/fees/receipts/r1"},
		{notification.ScreenPayment, map[string]string{"paymentId": "p1"}, "/fees/payments/p1"},
		{notification.ScreenBankSlip, map[string]string{"slipId": "s/1"}, "/fees/slips/s%2F1"},
		{notification.ScreenRegistration, nil, "/courses/registration"},
		{notification.ScreenAnnouncement, map[string]string{"announcementId": id.String()}, "/inbox/announcements/" + id.String()},
		{"unknown", nil, "/inbox"},
	} {
		got := linkHref(notification.Item{Type: notification.ItemPersonal, ID: id, Link: notification.Link{Screen: tc.screen, Params: tc.params}})
		if got != tc.want {
			t.Errorf("%s: %s, want %s", tc.screen, got, tc.want)
		}
	}
}

func TestRecordParts(t *testing.T) {
	v := view("en")
	now := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
	if s := stamp(v, now, now.Add(-3*time.Hour)); s != "Today, 07:00" {
		t.Fatal(s)
	}
	if s := stamp(v, now, now.Add(-24*time.Hour)); s != "Yesterday, 10:00" {
		t.Fatal(s)
	}
	if s := stamp(v, now, time.Date(2026, 10, 12, 17, 5, 0, 0, time.UTC)); s != "Mon 12 Oct, 17:05" {
		t.Fatal(s)
	}
	steps := checklist(v, records.Contact{Phone: "+237670000000"}, 0, true)
	if len(steps) != 3 || steps[0].Done || !steps[1].Done || !steps[2].Done {
		t.Fatalf("%+v", steps)
	}
	docs := []records.DocumentState{
		{Requirement: records.Requirement{Required: true}},
		{Requirement: records.Requirement{Required: true}, Submission: &records.Submission{Status: records.DocumentRejected}},
		{Requirement: records.Requirement{Required: true}, Submission: &records.Submission{Status: records.DocumentUploaded}},
		{Requirement: records.Requirement{Required: false}},
	}
	if n := docsLeft(docs); n != 2 {
		t.Fatal(n)
	}
	if k := askable(records.StatusActive, nil); len(k) != 2 {
		t.Fatal(k)
	}
	if k := askable(records.StatusDeferred, nil); len(k) != 1 || k[0] != "return" {
		t.Fatal(k)
	}
	if k := askable(records.StatusActive, []records.StatusRequest{{Status: records.RequestSubmitted}}); k != nil {
		t.Fatal("one open request at a time")
	}
	if s := fieldValue(v, "date_of_birth", "2005-05-02"); s != "2 May 2005" {
		t.Fatal(s)
	}
	if s := fieldValue(view("fr"), "sex", "female"); s != "Féminin" {
		t.Fatal(s)
	}
}

// The new pages need signing in, like Home.
func TestRecordPagesNeedSignIn(t *testing.T) {
	for _, path := range []string{"/requests", "/profile", "/documents", "/inbox", "/inbox/preferences", "/requests/correction"} {
		if rec := get(t, path, "en"); rec.Code != 302 || !strings.HasPrefix(rec.Header().Get("Location"), "/auth/login") {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
}
