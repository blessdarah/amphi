package marks

import (
	"github.com/google/uuid"

	"unisys/internal/audit"
)

// ---------- events (outbox) ----------

const (
	EventOpened    = "assessment.MarksSheetOpened.v1"
	EventItems     = "assessment.MarksItemsChanged.v1"
	EventSubmitted = "assessment.MarksSheetSubmitted.v1" // waiting on the HOD, or routed to the Dean
	EventForwarded = "assessment.MarksSheetForwarded.v1" // the HOD approved: the Dean decides
	EventReturned  = "assessment.MarksSheetReturned.v1"
	EventApproved  = "assessment.MarksSheetApproved.v1" // final: for the jury (A-20)
)

var EventTypes = []string{EventOpened, EventItems, EventSubmitted, EventForwarded, EventReturned, EventApproved}

// Changed is published for every change of a sheet; Type says which. Marks are never in an
// event (BR-ACCESS-007): a consumer reads the sheet.
type Changed struct {
	Type         string    `json:"-"`
	SheetID      uuid.UUID `json:"sheetId"`
	OfferingID   uuid.UUID `json:"offeringId"`
	SemesterID   uuid.UUID `json:"semesterId"`
	DepartmentID uuid.UUID `json:"departmentId"`
	Status       Status    `json:"status"`
	Version      int       `json:"version"`
}

func (e Changed) EventType() string      { return e.Type }
func (e Changed) AggregateID() uuid.UUID { return e.SheetID }

func changed(typ string, s Sheet) Changed {
	return Changed{Type: typ, SheetID: s.ID, OfferingID: s.OfferingID, SemesterID: s.SemesterID, DepartmentID: s.DepartmentID,
		Status: s.Status, Version: s.Version}
}

// ---------- audit ----------

const (
	AuditOpen    audit.Action = "marks.open"
	AuditItems   audit.Action = "marks.items"
	AuditEnter   audit.Action = "marks.enter" // one entry per batch, with the cells before and after
	AuditSubmit  audit.Action = "marks.submit"
	AuditApprove audit.Action = "marks.approve"
	AuditReturn  audit.Action = "marks.return"
)
