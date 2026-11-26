package web

import (
	"net/url"
	"strconv"
	"strings"

	c "unisys/web/components"
)

// Records tables (Paper "09 Tables"): every list page keeps its filters, search and page in the
// query string, so a table's state is a link that can be shared, bookmarked and reloaded, and
// works without JavaScript. ?page= is 1-based, ?rows= is the page size (PageSizes).

// PageSizes are the rows-per-page choices; DefaultPageSize is used when ?rows= is not one of them.
var PageSizes = []int{25, 50, 100}

const DefaultPageSize = 25

// Table is a list page's place in its table: the request's query, the page and the page size.
type Table struct {
	Path  string
	Query url.Values
	Page  int // 1-based
	Size  int
}

// TableOf reads ?page= and ?rows= from u.
func TableOf(u *url.URL) Table {
	q := u.Query()
	t := Table{Path: u.Path, Query: q, Page: 1, Size: DefaultPageSize}
	if n, err := strconv.Atoi(q.Get("page")); err == nil && n > 1 {
		t.Page = n
	}
	if n, err := strconv.Atoi(q.Get("rows")); err == nil {
		for _, s := range PageSizes {
			if n == s {
				t.Size = n
			}
		}
	}
	return t
}

// Get is a query value, trimmed.
func (t Table) Get(key string) string { return strings.TrimSpace(t.Query.Get(key)) }

// Offset is the first row of the page, for a query with OFFSET.
func (t Table) Offset() int { return (t.Page - 1) * t.Size }

// Href is this table's link with the given keys set (an empty value removes the key). Changing
// anything but the page goes back to page 1, so a filter never lands on a page past its end.
func (t Table) Href(pairs ...string) string {
	q := url.Values{}
	for k, vs := range t.Query {
		q[k] = append([]string(nil), vs...)
	}
	paging := false
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i] == "page" {
			paging = true
		}
		if pairs[i+1] == "" {
			q.Del(pairs[i])
		} else {
			q.Set(pairs[i], pairs[i+1])
		}
	}
	if !paging {
		q.Del("page")
	}
	if q.Get("page") == "1" {
		q.Del("page")
	}
	if q.Get("rows") == strconv.Itoa(DefaultPageSize) {
		q.Del("rows")
	}
	q.Del("done") // one-off notices don't follow the table around
	if len(q) == 0 {
		return t.Path
	}
	return t.Path + "?" + q.Encode()
}

// Keep is the query to carry in a GET form (the search box) as hidden fields: every filter but
// the form's own fields, without the page.
func (t Table) Keep(own ...string) map[string]string {
	out := map[string]string{}
	for k := range t.Query {
		if k == "page" || k == "done" {
			continue
		}
		skip := false
		for _, o := range own {
			skip = skip || k == o
		}
		if !skip && t.Get(k) != "" {
			out[k] = t.Get(k)
		}
	}
	return out
}

// Slice is the page's rows out of all of them. A page past the end shows the last page.
func Slice[T any](t *Table, rows []T) []T {
	if last := (len(rows) + t.Size - 1) / t.Size; t.Page > last {
		t.Page = max(last, 1)
	}
	from := min(t.Offset(), len(rows))
	return rows[from:min(from+t.Size, len(rows))]
}

// Pager is the footer's pager for total rows, of which shown are on this page.
func (t Table) Pager(v View, total, shown int) c.PagerProps {
	p := c.PagerProps{
		RowsLabel: v.T("web.table.rows"), Size: strconv.Itoa(t.Size),
		PrevLabel: v.T("web.table.prev"), NextLabel: v.T("web.table.next"),
	}
	from, to := t.Offset()+1, t.Offset()+shown
	if shown == 0 {
		from = 0
	}
	p.Range = strings.NewReplacer("{from}", Number(v, from), "{to}", Number(v, to), "{total}", Number(v, total)).
		Replace(v.T("web.table.range"))
	if t.Page > 1 {
		p.Prev = t.Href("page", strconv.Itoa(t.Page-1))
	}
	if to < total {
		p.Next = t.Href("page", strconv.Itoa(t.Page+1))
	}
	if total > PageSizes[0] {
		for _, s := range PageSizes {
			p.Sizes = append(p.Sizes, c.MenuOption{Label: strconv.Itoa(s), Href: t.Href("rows", strconv.Itoa(s)), Active: s == t.Size})
		}
	}
	return p
}

// Filter is one filter a table offers: its query key, its label ("Level"), and its values.
// The chip reads "Level is 300" (web.table.is).
type Filter struct {
	Key     string
	Label   string // "Level"
	Options []FilterValue
}

// FilterValue is one value of a filter: what goes in the URL, what the person reads, and
// optionally how many rows have it.
type FilterValue struct {
	Value string
	Label string
	Count int // rows that have it; 0: not shown
}

// Filters builds the chips row: a chip for each applied filter, every field for the Filter button (the applied value ticked), and
// how many rows match (match is "{n} students match" from the catalogue).
func (t Table) Filters(v View, match string, total int, fs ...Filter) c.FilterBarProps {
	p := c.FilterBarProps{AddLabel: v.T("web.table.filter"), SearchLabel: v.T("web.table.search_filters"),
		NoneLabel: v.T("web.table.no_filter_match"), ClearLabel: v.T("web.table.clear"),
		Match: strings.ReplaceAll(match, "{n}", Number(v, total))}
	clear := []string{}
	for _, f := range fs {
		cur := t.Get(f.Key)
		is := strings.ReplaceAll(v.T("web.table.is"), "{field}", f.Label)
		m := c.FilterMenu{Label: f.Label}
		for _, o := range f.Options {
			opt := c.MenuOption{Label: o.Label, Href: t.Href(f.Key, o.Value)}
			if o.Count > 0 {
				opt.Count = Number(v, o.Count)
			}
			if cur != "" && o.Value == cur {
				// The applied value: ticked in the menu, and choosing it again removes it.
				opt.Active, opt.Href = true, t.Href(f.Key, "")
				p.Chips = append(p.Chips, c.Chip{Field: is, Value: o.Label, Remove: t.Href(f.Key, ""),
					RemoveLabel: strings.NewReplacer("{field}", is, "{value}", o.Label).Replace(v.T("web.table.remove_filter"))})
			}
			m.Options = append(m.Options, opt)
		}
		if cur != "" {
			clear = append(clear, f.Key, "")
		}
		if len(m.Options) > 0 {
			p.Add = append(p.Add, m)
		}
	}
	if len(p.Chips) > 1 {
		p.Clear = t.Href(clear...)
	}
	return p
}

// Number is n with the page language's thousands separator: 11,902 · 11 902.
func Number(v View, n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	sep := ","
	if v.Locale == "fr" {
		sep = " "
	}
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteString(sep)
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}
