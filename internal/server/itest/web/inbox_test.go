//go:build integration

package web

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The staff Inbox page (A-22, Paper P6-22) at a live throwaway school: what waits on the
// Vice-Chancellor, banded by due date or by type, the rail's badge, the filter by module, and
// "All caught up" for the registrar who asked.
func TestWebInbox(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"vc": "vice_chancellor"})
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error { // live before the first request (tenant cache)
		_, err := tx.Exec(ctx, `update tenants set status = 'active' where id = $1`, tid)
		return err
	})
	registrar, vc := webSession(t, a, slug, "registrar"), webSession(t, a, slug, "vc")

	if st, page, _ := vc.get("/admin/inbox"); st != 200 || !strings.Contains(page, "All caught up") {
		t.Fatalf("empty inbox: %d", st)
	}
	if st, _, _ := registrar.post("/admin/structure/faculties", url.Values{"code": {"LAW"}, "nameEn": {"Faculty of Law"}, "nameFr": {"Faculté de Droit"}}); st != 303 {
		t.Fatalf("propose: %d", st)
	}

	st, page, _ := vc.get("/admin/inbox")
	if st != 200 || !strings.Contains(page, "Faculty proposal · Faculty of Law") || !strings.Contains(page, "From registrar Test · Academics · Faculty") ||
		!strings.Contains(page, `href="/admin/structure?show=proposed"`) || !strings.Contains(page, "1 item needs your decision") ||
		!strings.Contains(page, "This week") || !strings.Contains(page, "days left") {
		t.Fatalf("vc inbox: %d", st)
	}
	if !strings.Contains(page, `<span class="c-rail__badge">1</span>`) || !strings.Contains(page, `href="/admin/inbox"`) {
		t.Fatal("rail badge")
	}
	if _, page, _ := vc.get("/admin/inbox?by=type"); !strings.Contains(page, "x-inbox__bandlabel--neutral\">Faculty proposal") {
		t.Fatal("by type")
	}
	if _, page, _ := vc.get("/admin/inbox?group=money"); !strings.Contains(page, "Nothing matches") {
		t.Fatal("money filter")
	}
	if _, page, _ := vc.get("/admin/inbox?q=nothing-like-this"); !strings.Contains(page, "Nothing matches") {
		t.Fatal("search")
	}
	// The registrar asked, so it isn't theirs; their rail has no badge.
	if _, page, _ := registrar.get("/admin/inbox"); !strings.Contains(page, "All caught up") || strings.Contains(page, "c-rail__badge") {
		t.Fatal("registrar inbox")
	}
}
