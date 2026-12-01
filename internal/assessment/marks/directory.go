package marks

import (
	"context"

	"github.com/google/uuid"
)

// Directory is what other modules read about marks sheets. Plain methods, no exported
// interface: each consumer declares its own port. No access checks (the caller checked its own
// action) and no transaction of its own: call inside the caller's Tx.
type Directory struct{ store Store }

func NewDirectory(s Store) *Directory { return &Directory{store: s} }

// SheetMarks is an offering's sheet as a jury sees it: where it is, who approved it, and each
// asked-for student's total. Marks never leave a sheet any other way (BR-ASSESS-013).
type SheetMarks struct {
	SheetID    uuid.UUID
	OfferingID uuid.UUID
	Status     Status
	Approvers  []uuid.UUID // everyone who approved it at any step, in any round (BR-ACCESS-002)
	Totals     map[uuid.UUID]Tenths
	Excused    map[uuid.UUID]bool // no total: the student sits it later
}

// Sheets is the sheet of each offering asked for, with the totals of the students named for
// it. An offering with no sheet yet is absent. Offered to results (A-20: the deliberation
// sheet and the check that its sheets are approved).
func (d *Directory) Sheets(ctx context.Context, students map[uuid.UUID][]uuid.UUID) (map[uuid.UUID]SheetMarks, error) {
	out := make(map[uuid.UUID]SheetMarks, len(students))
	for offering, ids := range students {
		sh, err := d.store.ByOffering(ctx, offering)
		if isErr(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		m := SheetMarks{SheetID: sh.ID, OfferingID: offering, Status: sh.Status, Totals: map[uuid.UUID]Tenths{}, Excused: map[uuid.UUID]bool{}}
		for _, dec := range sh.Decisions {
			if dec.Outcome == OutcomeApproved && dec.By != nil {
				m.Approvers = append(m.Approvers, *dec.By)
			}
		}
		list := make([]Student, 0, len(ids))
		for _, id := range ids {
			list = append(list, Student{ID: id})
		}
		for _, r := range sh.Rows(list) {
			switch {
			case r.Excused:
				m.Excused[r.ID] = true
			case r.Total != nil:
				m.Totals[r.ID] = *r.Total
			}
		}
		out[offering] = m
	}
	return out, nil
}

// SheetStatus is where an offering's sheet is, without its marks.
type SheetStatus struct {
	SheetID uuid.UUID
	Status  Status
}

// Statuses is the status of every sheet of a semester, by offering. Offered to results (A-20:
// which cohorts a jury can sit for, BR-ASSESS-012).
func (d *Directory) Statuses(ctx context.Context, semester uuid.UUID) (map[uuid.UUID]SheetStatus, error) {
	sheets, err := d.store.List(ctx, semester, nil)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]SheetStatus, len(sheets))
	for _, sh := range sheets {
		out[sh.OfferingID] = SheetStatus{SheetID: sh.ID, Status: sh.Status}
	}
	return out, nil
}

// Script is one student's marks on an offering's sheet, as a grade appeal sees them (A-21).
type Script struct {
	SheetID  uuid.UUID
	CA       Tenths  // the CA that stands
	Exam     *Tenths // nil: absent or excused
	ExamMax  Tenths
	Entrants []uuid.UUID // everyone who entered a mark: never a second marker (BR-ACCESS-001)
}

// Script is a student's CA and exam on an offering's sheet. Offered to results (A-21: the
// second marker re-marks the exam; the CA stands).
func (d *Directory) Script(ctx context.Context, offering, student uuid.UUID) (Script, error) {
	sh, err := d.store.ByOffering(ctx, offering)
	if err != nil {
		return Script{}, err
	}
	out := Script{SheetID: sh.ID, ExamMax: sh.ExamMax(), Entrants: sh.Entrants}
	for _, r := range sh.Rows([]Student{{ID: student}}) {
		if r.CA != nil {
			out.CA = *r.CA
		}
		if r.Exam != nil && r.Exam.Score != nil {
			e := *r.Exam.Score
			out.Exam = &e
		}
	}
	return out, nil
}
