package web

import (
	"bytes"
	"context"
	"net/url"
	"strings"
	"testing"

	c "unisys/web/components"
)

func tableAt(t *testing.T, raw string) Table {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return TableOf(u)
}

func TestTableOf(t *testing.T) {
	tb := tableAt(t, "/admin/students?status=active&page=3&rows=50")
	if tb.Page != 3 || tb.Size != 50 || tb.Offset() != 100 {
		t.Fatalf("%+v", tb)
	}
	// nonsense falls back
	tb = tableAt(t, "/x?page=-2&rows=7")
	if tb.Page != 1 || tb.Size != DefaultPageSize {
		t.Fatalf("%+v", tb)
	}
}

func TestTableHref(t *testing.T) {
	tb := tableAt(t, "/admin/students?status=active&page=3&rows=50&done=1")
	// a filter change goes back to page 1 and drops the notice
	if got := tb.Href("level", "300"); got != "/admin/students?level=300&rows=50&status=active" {
		t.Fatal(got)
	}
	if got := tb.Href("status", ""); got != "/admin/students?rows=50" {
		t.Fatal(got)
	}
	if got := tb.Href("page", "4"); got != "/admin/students?page=4&rows=50&status=active" {
		t.Fatal(got)
	}
	if got := tb.Href("rows", "25"); got != "/admin/students?status=active" {
		t.Fatal(got)
	}
	keep := tb.Keep("q")
	if keep["status"] != "active" || keep["rows"] != "50" || keep["page"] != "" || keep["done"] != "" {
		t.Fatal(keep)
	}
}

func TestSliceAndPager(t *testing.T) {
	rows := make([]int, 60)
	v := View{Locale: "en"}
	tb := tableAt(t, "/x?page=2")
	page := Slice(&tb, rows)
	p := tb.Pager(v, len(rows), len(page))
	if len(page) != 25 || p.Range != "26–50 of 60" || p.Prev != "/x" || p.Next != "/x?page=3" || len(p.Sizes) != 3 {
		t.Fatalf("%d %+v", len(page), p)
	}
	// past the end: the last page
	tb = tableAt(t, "/x?page=9")
	page = Slice(&tb, rows)
	p = tb.Pager(v, len(rows), len(page))
	if tb.Page != 3 || len(page) != 10 || p.Range != "51–60 of 60" || p.Next != "" {
		t.Fatalf("%+v %+v", tb, p)
	}
	// empty
	tb = tableAt(t, "/x")
	p = tb.Pager(v, 0, len(Slice(&tb, []int{})))
	if p.Range != "0–0 of 0" || p.Prev != "" || p.Next != "" || len(p.Sizes) != 0 {
		t.Fatalf("%+v", p)
	}
	if got := tb.Pager(View{Locale: "fr"}, 11902, 25).Range; got != "1–25 sur 11 902" {
		t.Fatal(got)
	}
}

func TestFilters(t *testing.T) {
	v := View{Locale: "en"}
	tb := tableAt(t, "/admin/students?level=300&status=active&page=2")
	fs := []Filter{
		{Key: "level", Label: "Level", Options: []FilterValue{{Value: "200", Label: "200"}, {Value: "300", Label: "300"}}},
		{Key: "faculty", Label: "Faculty", Options: []FilterValue{{Value: "f1", Label: "Science", Count: 1204}}},
	}
	p := tb.Filters(v, "{n} students match", 412, fs...)
	if len(p.Chips) != 1 || p.Chips[0].Field != "Level is" || p.Chips[0].Value != "300" ||
		p.Chips[0].Remove != "/admin/students?status=active" || p.Match != "412 students match" {
		t.Fatalf("%+v", p)
	}
	if len(p.Add) != 1 || p.Add[0].Options[0].Href != "/admin/students?faculty=f1&level=300&status=active" || p.Add[0].Options[0].Count != "1,204" {
		t.Fatalf("%+v", p.Add)
	}
	var b bytes.Buffer
	card := c.TableCard(c.TableCardProps{Filters: c.FilterBar(p), Pager: c.Pager(tb.Pager(v, 412, 25))})
	if err := card.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	for _, want := range []string{`class="c-filterbar"`, `href="/admin/students?status=active"`, `aria-label="Remove filter: Level is 300"`,
		"+ Filter", `class="c-pager"`, "26–50 of 412", `href="/admin/students?level=300&amp;status=active"`, `aria-label="Next page"`,
		`href="/admin/students?level=300&amp;rows=50&amp;status=active"`, `href="/admin/students?level=300&amp;page=3&amp;status=active"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
}
