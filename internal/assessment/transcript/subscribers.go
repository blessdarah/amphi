package transcript

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"unisys/internal/outbox"
)

// Consumed events, registered in server/worker.go. Each must be idempotent: a second delivery
// finds no valid transcript left to supersede.
const SubscriberSupersedeOnGradeChange = "assessment.transcript.supersede_on_grade_change"

// gradeChanged is the part of results' GradeChanged that transcripts use.
type gradeChanged struct {
	StudentID  uuid.UUID `json:"studentId"`
	SemesterID uuid.UUID `json:"semesterId"`
	CourseCode string    `json:"courseCode"`
	ToTotal    int       `json:"toTotal"` // tenths
}

// OnGradeChanged supersedes the student's valid transcripts that include the semester whose
// grade changed and don't show the new mark yet (an appeal or a resit, A-21), and marks each
// one's request due a free reissue: the Registry reissues it from the results as they are now
// (BR-LIFE-006). Attestations carry no grades and stay valid.
func (s *Service) OnGradeChanged(ctx context.Context, e outbox.Envelope) error {
	var ev gradeChanged
	if err := json.Unmarshal(e.Payload, &ev); err != nil {
		return fmt.Errorf("transcript: decode %s: %w", e.Type, err)
	}
	docs, err := s.d.Store.ValidTranscripts(ctx, ev.StudentID)
	if err != nil {
		return err
	}
	now := s.d.Clock.Now()
	for _, d := range docs {
		// A copy that already shows the new mark was made from the corrected results (issued after
		// the change, before this event arrived): it stays valid. Compared on what the copy says,
		// not on times, which come from two clocks (the app's and the database's).
		if !d.Covers(ev.SemesterID) || d.Shows(ev.SemesterID, ev.CourseCode, ev.ToTotal) || !d.Supersede(now) {
			continue
		}
		if err := s.d.Store.UpdateDocument(ctx, d); err != nil {
			return err
		}
		r, err := s.d.Store.GetForUpdate(ctx, d.RequestID)
		if err != nil {
			return err
		}
		if r.DocumentID == nil || *r.DocumentID != d.ID || r.ReissueDue {
			continue
		}
		before := r
		r.ReissueDue = true
		r.Version++
		if err := s.d.Store.Update(ctx, r); err != nil {
			return err
		}
		if err := s.record(ctx, AuditSupersede, EventSuperseded, &before, r, "grade changed"); err != nil {
			return err
		}
	}
	return nil
}
