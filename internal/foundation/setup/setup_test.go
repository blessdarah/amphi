package setup

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

var (
	now   = time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)
	alice = uuid.New()
	bob   = uuid.New()
)

func TestClaimIsOneEditorAtATime(t *testing.T) {
	p, err := Progress{}.Claim(alice, now)
	if err != nil || p.Reached != StepWelcome || *p.EditorID != alice || !p.EditorUntil.Equal(now.Add(EditLock)) {
		t.Fatalf("first claim: %+v %v", p, err)
	}
	p.EditorName = "Alice"
	if _, err := p.Claim(bob, now.Add(time.Minute)); err == nil || err.Error() != "setup.locked" {
		t.Fatalf("bob while alice edits: %v", err)
	}
	if again, err := p.Claim(alice, now.Add(time.Minute)); err != nil || !again.EditorUntil.After(*p.EditorUntil) {
		t.Fatalf("alice again extends: %v", err)
	}
	if b, err := p.Claim(bob, now.Add(EditLock+time.Second)); err != nil || *b.EditorID != bob {
		t.Fatalf("expired lock: %v", err)
	}
	if b, err := p.Release(alice).Claim(bob, now); err != nil || *b.EditorID != bob {
		t.Fatalf("after save and exit: %v", err)
	}
}

func TestSavedMovesForwardOnly(t *testing.T) {
	p, _ := Progress{}.Saved(alice, StepWelcome, now)
	p, _ = p.Saved(alice, StepIdentity, now)
	if p.Reached != StepCampuses || !p.Done(StepIdentity) || p.Done(StepCampuses) {
		t.Fatalf("%+v", p)
	}
	p, _ = p.Saved(alice, StepWelcome, now) // going back and saving step 1 again
	if p.Reached != StepCampuses {
		t.Fatalf("went back: %d", p.Reached)
	}
}

func TestFinishClosesTheWizard(t *testing.T) {
	p, _ := Progress{}.Claim(alice, now)
	p = p.Finish(now)
	if p.Reached != Finished || p.EditorID != nil || p.FinishedAt == nil || !p.Done(StepReview) {
		t.Fatalf("%+v", p)
	}
	if _, err := p.Claim(alice, now); err != ErrFinished {
		t.Fatalf("claim after finish: %v", err)
	}
}

func TestFirstYear(t *testing.T) {
	for y, ok := range map[string]bool{"2026/2027": true, "2026/2028": false, "2026-2027": false, "26/27": false, "": false} {
		if _, err := (Progress{}).SetFirstYear(y); (err == nil) != ok {
			t.Errorf("%q: %v", y, err)
		}
	}
	if got := YearChoices(time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)); got[0] != "2026/2027" || got[1] != "2027/2028" {
		t.Errorf("November: %v", got)
	}
	if got := YearChoices(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)); got[0] != "2026/2027" {
		t.Errorf("March: %v", got)
	}
}
