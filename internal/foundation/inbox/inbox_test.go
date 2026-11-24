package inbox

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
)

type fakeSource struct {
	kind  Kind
	items []Item
	err   error
}

func (f fakeSource) Kind() Kind                              { return f.kind }
func (f fakeSource) Waiting(context.Context) ([]Item, error) { return f.items, f.err }

type fakeClock struct{ now time.Time }

func (c fakeClock) Now() time.Time { return c.now }

type fakePeople map[uuid.UUID]string

func (p fakePeople) Names(context.Context, []uuid.UUID) (map[uuid.UUID]string, error) { return p, nil }

func TestWaitingOnMe(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	me, registrar := uuid.New(), uuid.New()
	day := 24 * time.Hour
	svc := NewService(Deps{Clock: fakeClock{now}, People: fakePeople{registrar: "Samuel Tanyi"}, Sources: []Source{
		fakeSource{kind: KindAcademicRules, items: []Item{
			{Kind: KindAcademicRules, Subject: "2027/28", From: &registrar, Since: now.Add(-8 * day)}, // overdue: 7-day target
			{Kind: KindAcademicRules, Subject: "mine", From: &me, Since: now},                         // my own: left out
		}},
		fakeSource{kind: KindSlipCheck, items: []Item{{Kind: KindSlipCheck, Subject: "Ndi Clovis", Reference: "MTN-1", Since: now.Add(-day)}}},
		fakeSource{kind: KindOfferings, err: apperr.Forbidden()},        // not mine: nothing, quietly
		fakeSource{kind: KindCurriculum, err: errors.New("db is down")}, // reported
	}})
	ctx := actor.With(context.Background(), actor.Actor{Kind: actor.KindUser, UserID: me})

	box, err := svc.WaitingOnMe(ctx, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if box.Total != 2 || box.Overdue != 1 || len(box.Items) != 2 || !reflect.DeepEqual(box.Unavailable, []Kind{KindCurriculum}) {
		t.Fatalf("box: %+v", box)
	}
	if box.Items[0].Kind != KindAcademicRules || box.Items[0].FromName != "Samuel Tanyi" || box.Items[1].Kind != KindSlipCheck {
		t.Fatalf("order or names: %+v", box.Items)
	}
	if box.ByGroup[GroupMoney] != 1 || box.ByGroup[GroupAcademics] != 1 || box.ByKind[KindSlipCheck] != 1 {
		t.Fatalf("counts: %+v %+v", box.ByGroup, box.ByKind)
	}
	// Filters narrow the items, not the counts.
	box, _ = svc.WaitingOnMe(ctx, Filter{Group: GroupMoney})
	if len(box.Items) != 1 || box.Total != 2 {
		t.Fatalf("money: %+v", box)
	}
	box, _ = svc.WaitingOnMe(ctx, Filter{Query: "tanyi"})
	if len(box.Items) != 1 || box.Items[0].Kind != KindAcademicRules {
		t.Fatalf("search by who asked: %+v", box.Items)
	}
	if _, err := svc.WaitingOnMe(context.Background(), Filter{}); err == nil {
		t.Fatal("signed out")
	}
	if WhenOf(box.Items[0], now, time.UTC) != WhenOverdue {
		t.Fatal("overdue")
	}
	slip := Item{Kind: KindSlipCheck, Since: now.Add(-2*day + time.Hour)} // due in an hour
	if WhenOf(slip, now, time.UTC) != WhenToday {
		t.Fatal("today")
	}
	if WhenOf(Item{Kind: KindCurriculum, Since: now}, now, time.UTC) != WhenLater {
		t.Fatal("a week out is later")
	}
}
