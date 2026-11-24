package hold

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

func day(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }

func code(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	return ""
}

func TestCleared(t *testing.T) {
	inv := uuid.New()
	h := Hold{SourceType: SourceInstalment, SourceRef: InstalmentRef(inv, 1)}
	for _, c := range []struct {
		h       Hold
		overdue []int
		want    bool
	}{{h, nil, true}, {h, []int{1}, false}, {h, []int{2}, true},
		{Hold{SourceType: SourceInstalment, SourceRef: "inv"}, nil, false},
		{Hold{SourceType: SourceInstalment, SourceRef: inv.String() + ":x"}, nil, false},
		{Hold{SourceType: SourceManual, SourceRef: inv.String() + ":1"}, nil, false}} {
		if got := cleared(c.h, c.overdue); got != c.want {
			t.Errorf("%s %v: %v", c.h.SourceRef, c.overdue, got)
		}
	}
}

func TestSystemFeeHoldLiftRights(t *testing.T) {
	inv := uuid.New()
	h := PlaceForInstalment(uuid.New(), uuid.New(), inv, 2, []Block{"results", "registration", "bogus", "results"}, []string{"registrar", ""}, day(1))
	if h.Kind != KindFee || !h.System() || h.SourceRef != inv.String()+":2" || len(h.Blocks) != 2 || !h.Stops(BlockResults) {
		t.Fatalf("placed %+v", h)
	}
	if id, seq, ok := h.Instalment(); !ok || id != inv || seq != 2 {
		t.Errorf("instalment %v %d %v", id, seq, ok)
	}
	for roles, want := range map[string]bool{"bursar": true, "registrar": true, "cashier": false, "director_student_affairs": false, "": false} {
		if got := h.LiftableBy([]string{roles}); got != want {
			t.Errorf("%q lifts a system fee hold: %v, want %v", roles, got, want)
		}
	}
	// no blocks or lift roles in the event: registration, Bursar only
	d := PlaceForInstalment(uuid.New(), uuid.New(), inv, 1, nil, nil, day(1))
	if len(d.Blocks) != 1 || d.Blocks[0] != BlockRegistration || len(d.LiftRoles) != 0 || len(d.Lifters()) != 1 {
		t.Errorf("defaults %+v %v", d, d.Lifters())
	}
}

func TestManualHoldRights(t *testing.T) {
	by := uuid.New()
	if !CanPlace(KindDocuments, []string{"registrar"}) || CanPlace(KindDocuments, []string{"bursar"}) ||
		CanPlace(KindFee, []string{"cashier"}) || !CanPlace(KindDiscipline, []string{"director_student_affairs"}) {
		t.Error("placers")
	}
	h, err := PlaceManual(uuid.New(), Manual{StudentID: uuid.New(), Kind: KindDocuments, Blocks: []Block{BlockTranscripts, BlockRegistration},
		Reason: " missing_document ", Note: "SMS sent"}, by, day(1), day(1))
	if err != nil {
		t.Fatal(err)
	}
	if h.System() || h.SourceType != SourceManual || h.SourceRef != h.ID.String() || h.Reason != "missing_document" ||
		h.Blocks[0] != BlockRegistration || h.Version != 1 {
		t.Errorf("placed %+v", h)
	}
	// a manual hold is lifted by whoever places its kind; the Bursar only for fee holds
	if !h.LiftableBy([]string{"registrar"}) || h.LiftableBy([]string{"bursar"}) || h.LiftableBy([]string{"cashier"}) {
		t.Errorf("lifters %v", h.Lifters())
	}
	f, _ := PlaceManual(uuid.New(), Manual{StudentID: uuid.New(), Kind: KindFee, Blocks: []Block{BlockResults}, Reason: "unpaid_balance"}, by, day(1), day(1))
	if !f.LiftableBy([]string{"bursar"}) || f.LiftableBy([]string{"registrar"}) {
		t.Errorf("fee lifters %v", f.Lifters())
	}
}

func TestPlaceManualChecks(t *testing.T) {
	ok := Manual{StudentID: uuid.New(), Kind: KindDiscipline, Blocks: []Block{BlockExams}, Reason: "sanction"}
	past := day(3)
	for name, c := range map[string]struct {
		edit func(*Manual)
		code string
	}{
		"kind":      {func(m *Manual) { m.Kind = "registration" }, "hold.bad_kind"},
		"no blocks": {func(m *Manual) { m.Blocks = nil }, "hold.bad_blocks"},
		"bad block": {func(m *Manual) { m.Blocks = []Block{"canteen"} }, "hold.bad_blocks"},
		"reason":    {func(m *Manual) { m.Reason = "  " }, "hold.reason_required"},
		"until":     {func(m *Manual) { m.Until = &past }, "hold.until_past"},
	} {
		m := ok
		c.edit(&m)
		if _, err := PlaceManual(uuid.New(), m, uuid.New(), day(4), day(4)); code(err) != c.code {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestLiftAndUntil(t *testing.T) {
	until := day(10)
	h, _ := PlaceManual(uuid.New(), Manual{StudentID: uuid.New(), Kind: KindLibrary, Blocks: []Block{BlockHall}, Reason: "library_fine",
		Until: &until}, uuid.New(), day(1), day(1))
	if h.Expired(day(10)) || !h.Expired(day(11)) {
		t.Error("until is the last day in force")
	}
	by := uuid.New()
	if err := h.Lift(&by, "", day(5)); code(err) != "hold.reason_required" {
		t.Errorf("no reason: %v", err)
	}
	if err := h.Lift(&by, "resolved", day(5)); err != nil || h.Active() || h.Version != 2 || *h.LiftedBy != by || h.LiftReason != "resolved" {
		t.Fatalf("lift: %v %+v", err, h)
	}
	if err := h.Lift(nil, LiftUntilPassed, day(11)); !errors.Is(err, ErrAlreadyLifted) || h.Version != 2 {
		t.Errorf("lifted twice: %v", err)
	}
	if h.Expired(day(11)) {
		t.Error("a lifted hold doesn't expire")
	}
}

func TestReasonKeysCoverEveryCode(t *testing.T) {
	keys := map[string]bool{}
	for _, k := range ReasonKeys() {
		keys[k] = true
	}
	for _, k := range Kinds {
		if len(PlaceReasons[k]) == 0 || len(LiftReasons[k]) == 0 || len(placers[k]) == 0 {
			t.Errorf("%s: reasons or placers missing", k)
		}
	}
	if !keys["hold.block.hall"] || !keys["hold.reason.unpaid_instalment"] || !keys["hold.lift_reason.reconcile"] {
		t.Error("keys")
	}
}
