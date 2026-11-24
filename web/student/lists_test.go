package student

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/comms/notification"
	records "unisys/internal/lifecycle/student"
)

// listAt is the list a GET of raw reads.
func listAt(t *testing.T, raw, path, prefix string, keep ...string) list {
	t.Helper()
	return listOf(httptest.NewRequest("GET", raw, nil), path, prefix, keep...)
}

func TestListKeys(t *testing.T) {
	// a second list on the page: its own keys, the other list's place kept, a notice dropped
	l := listAt(t, "/requests?sent=status&req_page=2&cor_page=3&cor_rows=50", "/requests", "req_", hubKeys...)
	if l.Page != 2 || l.Size != 25 {
		t.Fatalf("%+v", l.Table)
	}
	if got := l.pager(view("en"), 60, 25).Next; got != "/requests?cor_page=3&cor_rows=50&req_page=3" {
		t.Fatal(got)
	}
	if got := l.pager(view("en"), 60, 25).Prev; got != "/requests?cor_page=3&cor_rows=50" {
		t.Fatal(got)
	}
	if got := l.href("x", "1"); got != "/requests?cor_page=3&cor_rows=50&x=1" {
		t.Fatal(got)
	}
	// a POST re-render pages back to the list's own page, not the form's address
	if got := listAt(t, "/requests/status/1/cancel", "/requests", "cor_", hubKeys...).href(); got != "/requests" {
		t.Fatal(got)
	}
}

func TestInboxPaging(t *testing.T) {
	v := view("en")
	items := make([]notification.Item, 26)
	for i := range items {
		items[i] = notification.Item{Type: notification.ItemPersonal, ID: uuid.New(), Title: "n", At: d(2026, 10, 1)}
	}
	// page 1 of an inbox with more after: no total yet
	l := listAt(t, "/inbox?source=personal&before=x", "/inbox", "", "source", "unread")
	var p inboxPage
	page := inboxPageOf(v, &l, &p, items[:25], true)
	if len(page) != 25 || p.Pager == nil || p.Pager.Range != "1–25" || p.Pager.Prev != "" || p.Pager.Next != "/inbox?page=2&source=personal" {
		t.Fatalf("%d %+v", len(page), p.Pager)
	}
	// the last page knows its total
	l = listAt(t, "/inbox?source=personal&page=2", "/inbox", "", "source", "unread")
	p = inboxPage{}
	page = inboxPageOf(v, &l, &p, items, false)
	if len(page) != 1 || p.Pager.Range != "26–26 of 26" || p.Pager.Prev != "/inbox?source=personal" || p.Pager.Next != "" {
		t.Fatalf("%d %+v", len(page), p.Pager)
	}
	// the filters keep the page size and go back to page 1
	l = listAt(t, "/inbox?source=personal&page=2&rows=50", "/inbox", "", "source", "unread")
	tabs, read := inboxTabs(v, l, "personal", false, 2)
	if tabs[3].Href != "/inbox?rows=50&source=faculty" || read[1].Href != "/inbox?rows=50&source=personal&unread=1" || !tabs[1].Active {
		t.Fatalf("%+v %+v", tabs, read)
	}
	p = inboxPage{Frame: homePage{Section: sectionInbox}, Count: 2, Tabs: tabs, Read: read, Here: l.href(), Pager: p.Pager,
		New: []inboxRow{{Type: "personal", ID: "n1", Title: "Payment confirmed", Href: "/fees"}}}
	got := renderString(t, inboxView(v, p))
	for _, want := range []string{`class="c-pager"`, `href="/inbox?source=personal" aria-label="Previous page"`, `name="next" value="/inbox?rows=50&amp;source=personal"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	// empty: no pager
	p = inboxPage{}
	l = listAt(t, "/inbox", "/inbox", "")
	if inboxPageOf(v, &l, &p, nil, false); p.Pager != nil {
		t.Fatal("an empty inbox has a pager")
	}
}

func TestHubPaging(t *testing.T) {
	v := view("en")
	var rs []records.StatusRequest
	for range 27 {
		rs = append(rs, records.StatusRequest{ID: uuid.New(), Kind: records.KindDefer, Status: records.RequestRejected, EffectiveOn: d(2027, 2, 1), CreatedAt: d(2026, 10, 1)})
	}
	cs := []records.Correction{{ID: uuid.New(), Field: "family_name", Status: records.CorrectionApproved, CreatedAt: d(2026, 10, 1)}}
	p := hubPage{Frame: frame}
	hubLists(v, httptest.NewRequest("GET", "/requests?req_page=2&sent=status", nil), &p, time.Date(2026, 10, 7, 0, 0, 0, 0, time.UTC), rs, cs)
	if len(p.Requests) != 2 || p.RequestsPager == nil || len(p.Corrections) != 1 || p.CorrectionsPager != nil {
		t.Fatalf("%d %v %d %v", len(p.Requests), p.RequestsPager, len(p.Corrections), p.CorrectionsPager)
	}
	got := renderString(t, hubView(v, p))
	for _, want := range []string{`class="c-pager"`, "26–27 of 27", `href="/requests" aria-label="Previous page"`, `href="/requests?req_rows=50"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestRegistrationPaging(t *testing.T) {
	v := view("en")
	p := regPage{Status: "registered", Reference: "REG-1", Max: 18}
	for range 30 {
		p.Changes = append(p.Changes, changeView{When: "Tuesday 24 November 2026", Added: []string{"CSC221 G1"}, Credits: "12 credits after"})
	}
	pageChanges(v, listAt(t, "/courses/registration?changed=1", regPath, ""), &p)
	if len(p.Changes) != 25 || p.ChangesPager == nil {
		t.Fatalf("%d %v", len(p.Changes), p.ChangesPager)
	}
	got := html(t, registrationView(v, p))
	contains(t, got, "1–25 of 30", `href="/courses/registration?page=2" aria-label="Next page"`)
	// a short history has no pager
	p = regPage{Status: "registered", Changes: []changeView{{When: "x"}}}
	if pageChanges(v, listAt(t, "/courses/registration", regPath, ""), &p); p.ChangesPager != nil {
		t.Fatal("a one-page history has a pager")
	}
}
