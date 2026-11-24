package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/identity"
	c "unisys/web/components"
)

// Bulk actions (Paper "09 Tables"): a table's rows are ticked (components.BulkCheck), the bar
// (components.BulkBar) posts the ticked ids with do=<action>, and the handler runs the action on
// each row with the row's own service call, so every row is checked, audited and versioned as if
// it were done alone. The answer is the same table again with a report: how many it worked for,
// and each row it didn't, by name, with why (BulkRun).

// MaxBulk is the most rows one bulk action takes (a page of 100, twice).
const MaxBulk = 200

// Bulk is a posted bulk action.
type Bulk struct {
	Do     string
	Reason string
	Items  []BulkItem
	Back   string // the table it was posted from: its path and query
}

// BulkItem is one ticked row: its id and the version the page showed.
type BulkItem struct {
	ID      uuid.UUID
	Version int
}

// BulkOf reads a posted bulk action. back must be on path (the table's own page); otherwise the
// answer goes to path. Unreadable ids are dropped; the same id twice counts once.
func BulkOf(r *http.Request, path string) Bulk {
	_ = r.ParseForm()
	b := Bulk{Do: r.PostForm.Get("do"), Back: path}
	for _, s := range r.PostForm["reason"] {
		if s = strings.TrimSpace(s); s != "" && b.Reason == "" {
			b.Reason = s
		}
	}
	if back := r.PostForm.Get("back"); back != "" {
		if u, err := url.Parse(back); err == nil && u.Path == path && u.Host == "" && u.Scheme == "" {
			b.Back = u.RequestURI()
		}
	}
	seen := map[uuid.UUID]bool{}
	for _, s := range r.PostForm["id"] {
		id, ver, _ := strings.Cut(s, ":")
		u, err := uuid.Parse(id)
		if err != nil || seen[u] {
			continue
		}
		n, _ := strconv.Atoi(ver)
		seen[u] = true
		b.Items = append(b.Items, BulkItem{ID: u, Version: n})
		if len(b.Items) == MaxBulk {
			break
		}
	}
	return b
}

// Bulk is the hidden fields of this table's BulkBar: the CSRF token and the way back to this
// exact view (filters and page).
func (t Table) Bulk(v View) map[string]string {
	return map[string]string{identity.CSRFField: v.CSRF, "back": t.Here()}
}

// Here is this table's link as it is, page included.
func (t Table) Here() string {
	if t.Page > 1 {
		return t.Href("page", strconv.Itoa(t.Page))
	}
	return t.Href()
}

// BulkRun tallies a bulk action's rows.
type BulkRun struct {
	OK     int
	Failed []c.BulkFailure
}

// Add records one row: name is how the person knows it (a code, a name), why the error in words
// ("" when it worked).
func (b *BulkRun) Add(name, why string) {
	if why == "" {
		b.OK++
		return
	}
	b.Failed = append(b.Failed, c.BulkFailure{Name: name, Why: why})
}

// Report is the alert over the table. done and failed are catalogue texts with {n}: "{n}
// faculties approved", "{n} couldn't be approved".
func (b BulkRun) Report(v View, done, failed string) c.BulkReportProps {
	return c.BulkReportProps{
		Done:    strings.ReplaceAll(done, "{n}", Number(v, b.OK)),
		Failed:  strings.ReplaceAll(failed, "{n}", Number(v, len(b.Failed))),
		Reasons: b.Failed,
	}
}

type bulkKey struct{}

// Replay is the request to render the table a bulk action came from, carrying its report: pass
// it to the table's GET handler, which shows BulkReportOf. With htmx the address bar shows the
// table, not the action's URL.
func Replay(w http.ResponseWriter, r *http.Request, b Bulk, report c.BulkReportProps) *http.Request {
	u, err := url.Parse(b.Back)
	if err != nil {
		u = &url.URL{Path: r.URL.Path}
	}
	w.Header().Set("HX-Replace-Url", u.RequestURI())
	out := r.Clone(context.WithValue(r.Context(), bulkKey{}, &report))
	out.Method = http.MethodGet
	out.URL = u
	out.RequestURI = u.RequestURI()
	out.Form, out.PostForm = nil, nil
	return out
}

// BulkReportOf is the report Replay carried, if any.
func BulkReportOf(r *http.Request) *c.BulkReportProps {
	p, _ := r.Context().Value(bulkKey{}).(*c.BulkReportProps)
	return p
}
