package student

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/a-h/templ"

	"unisys/web"
	c "unisys/web/components"
)

// The student's lists follow Paper "09 Tables" with a light toolbar for the phone: filter tabs
// with counts above the list, the pager under it, all state in the query string (web.Table).
// Each list is bounded per student (its service caps it), so it is loaded whole and paged in
// memory with web.Slice; the inbox walks the notification service's cursor instead.

// list is one list's place on its page.
type list struct {
	web.Table
	prefix string // "": the page's own ?page= and ?rows=; else a second list's keys (req_page)
}

// listOf reads the list's page from r at path. Only keep (the list's filters, and any other
// list's paging on the same page) follows the list's links: a one-off notice (?sent=1) or the
// form a failed POST re-rendered doesn't. prefix gives a second list on one page its own keys.
func listOf(r *http.Request, path, prefix string, keep ...string) list {
	in := r.URL.Query()
	q := url.Values{}
	for _, k := range keep {
		if k == prefix+"page" || k == prefix+"rows" {
			continue // the list's own, read below as page and rows
		}
		if vs, ok := in[k]; ok {
			q[k] = vs
		}
	}
	for _, k := range []string{"page", "rows"} {
		if vs, ok := in[prefix+k]; ok {
			q[k] = vs
		}
	}
	return list{Table: web.TableOf(&url.URL{Path: path, RawQuery: q.Encode()}), prefix: prefix}
}

// href is the list's link with the given keys set, back on page 1.
func (l list) href(pairs ...string) string { return l.rename(l.Href(pairs...)) }

// pager is the footer's pager, its links in the list's own keys.
func (l list) pager(v web.View, total, shown int) c.PagerProps {
	p := l.Pager(v, total, shown)
	p.Prev, p.Next = l.rename(p.Prev), l.rename(p.Next)
	for i := range p.Sizes {
		p.Sizes[i].Href = l.rename(p.Sizes[i].Href)
	}
	return p
}

// pages says whether a list inside a card needs its pager: only when it has more than one page
// (a dedicated list page always shows it, for its count).
func (l list) pages(total int) bool { return total > web.PageSizes[0] || l.Page > 1 }

func (l list) rename(href string) string {
	if l.prefix == "" || href == "" {
		return href
	}
	u, err := url.Parse(href)
	if err != nil {
		return href
	}
	q := u.Query()
	for _, k := range []string{"page", "rows"} {
		if vs, ok := q[k]; ok {
			delete(q, k)
			q[l.prefix+k] = vs
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// stateTabs are a list's filter tabs by state: All, then each state with how many rows have it.
// key is the query key; label is the catalogue prefix for the states' names.
func stateTabs(v web.View, l list, key, label string, states []string, counts map[string]int, total int) []c.Tab {
	cur := filterOf(l, key, states)
	tabs := []c.Tab{{Label: v.T("web.student.list.all"), Href: l.href(key, ""), Count: strconv.Itoa(total), Active: cur == ""}}
	for _, s := range states {
		tabs = append(tabs, c.Tab{Label: v.T(label + s), Href: l.href(key, s), Count: strconv.Itoa(counts[s]), Active: cur == s})
	}
	return tabs
}

// listCardProps is a student list page's card: the filter tabs over the rows, the pager under.
type listCardProps struct {
	Label string // the filter tabs' name, for screen readers
	Tabs  []c.Tab
	Pager *c.PagerProps // nil: no pager (the list is empty)
}

func (p listCardProps) toolbar() templ.Component {
	if len(p.Tabs) == 0 {
		return nil
	}
	return c.FilterTabs(p.Label, p.Tabs)
}

func (p listCardProps) footer() templ.Component {
	if p.Pager == nil {
		return nil
	}
	return c.Pager(*p.Pager)
}

// filterOf is the list's filter at key, if it is one of states.
func filterOf(l list, key string, states []string) string {
	s := l.Get(key)
	for _, x := range states {
		if s == x {
			return s
		}
	}
	return ""
}
