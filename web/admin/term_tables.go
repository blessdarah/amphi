package admin

import (
	"net/http"
	"slices"
	"strconv"

	"unisys/web"
	c "unisys/web/components"
)

// The semester and communications lists (offerings, class list, who hasn't registered, the
// exceptions queue, sent announcements) are records tables (Paper "09 Tables"): their filters,
// search and page live in the query string, see web.Table.

// termTable is the request's table without the keys that open an overlay (a drawer or a dialog),
// so the table's own links close it.
func termTable(r *http.Request, overlays ...string) web.Table {
	t := web.TableOf(r.URL)
	for _, k := range overlays {
		t.Query.Del(k)
	}
	return t
}

// termStay is a link to the same page of the table with these keys changed: an overlay opened or
// closed over it.
func termStay(t web.Table, pairs ...string) string {
	return t.Href(append(pairs, "page", strconv.Itoa(t.Page))...)
}

// termTab is a filter tab of key: value "" is the default tab (no key in the URL).
func termTab(t web.Table, key, value, label string, n int) c.Tab {
	return c.Tab{Label: label, Href: t.Href(key, value), Count: strconv.Itoa(n), Active: t.Get(key) == value}
}

// termSearch is the toolbar's search box: it keeps every other filter and goes back to page 1.
func termSearch(t web.Table, placeholder string) c.SearchProps {
	return c.SearchProps{Action: t.Path, Value: t.Get("q"), Placeholder: placeholder, Hidden: t.Keep("q")}
}

// termLevelFilter is "Level is 200", with how many rows each level has. The level in the URL is
// offered even when no row has it, so its chip still shows (and can be removed).
func termLevelFilter(v web.View, t web.Table, counts map[int]int) web.Filter {
	levels := make([]int, 0, len(counts))
	for l := range counts {
		levels = append(levels, l)
	}
	if cur, err := strconv.Atoi(t.Get("level")); err == nil && counts[cur] == 0 {
		levels = append(levels, cur)
	}
	slices.Sort(levels)
	f := web.Filter{Key: "level", Label: v.T("web.admin.window.col.level")}
	for _, l := range levels {
		f.Options = append(f.Options, web.FilterValue{Value: strconv.Itoa(l), Label: levelText(v, l), Count: counts[l]})
	}
	return f
}

// termLevel is the ?level= filter, or nil.
func termLevel(t web.Table) *int {
	n, err := strconv.Atoi(t.Get("level"))
	if err != nil || n <= 0 {
		return nil
	}
	return &n
}

// termLastPage is the last page of total rows (1 when there are none).
func termLastPage(t web.Table, total int) int {
	return max((total+t.Size-1)/t.Size, 1)
}
