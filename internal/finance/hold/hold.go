// Package hold is M17 holds (LLD M17 Fees and Holds § 5, § 10.2). It owns what is blocked.
package hold

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/platform/apperr"
)

// Kind is where a hold comes from.
type Kind string

const (
	KindFee        Kind = "fee"
	KindDocuments  Kind = "documents"
	KindDiscipline Kind = "discipline"
	KindLibrary    Kind = "library"
	KindOther      Kind = "other"
)

// Kinds in display order.
var Kinds = []Kind{KindFee, KindDocuments, KindDiscipline, KindLibrary, KindOther}

func (k Kind) Valid() bool { return slices.Contains(Kinds, k) }

// Block is something a hold stops the student doing.
type Block string

const (
	BlockRegistration Block = "registration" // course registration and add/drop (gate hold.registration)
	BlockResults      Block = "results"      // results hidden (M15, later)
	BlockTranscripts  Block = "transcripts"  // transcripts and attestations (M16, later)
	BlockExams        Block = "exams"        // sitting exams (later)
	BlockHall         Block = "hall"         // getting or renewing a hall room (later)
)

// Blocks in display order.
var Blocks = []Block{BlockRegistration, BlockResults, BlockTranscripts, BlockExams, BlockHall}

func (b Block) Valid() bool { return slices.Contains(Blocks, b) }

type Status string

const (
	StatusActive Status = "active"
	StatusLifted Status = "lifted"
)

// Source types.
const (
	SourceInstalment = "invoice_instalment" // source_ref '<invoiceId>:<seq>'
	SourceManual     = "manual"             // source_ref: the hold's own id
)

// Reason codes the system writes (hold.reason.<code>, hold.lift_reason.<code>).
const (
	ReasonUnpaidInstalment = "unpaid_instalment" // a fee hold the system placed
	LiftInstalmentPaid     = "instalment_paid"   // the instalment is no longer overdue
	LiftUntilPassed        = "until_passed"      // the end date passed
	LiftReconcile          = "reconcile"         // the nightly reconcile found nothing owed
)

// Hold is the aggregate root: active → lifted.
type Hold struct {
	ID         uuid.UUID
	StudentID  uuid.UUID
	Kind       Kind
	Blocks     []Block
	SourceType string
	SourceRef  string
	Reason     string // a reason code or the placer's words: the student sees it
	Note       string // for the record, staff only
	PlacedBy   *uuid.UUID
	LiftRoles  []string
	Status     Status
	PlacedAt   time.Time
	Until      *time.Time // last day in force
	LiftedAt   *time.Time
	LiftedBy   *uuid.UUID
	LiftReason string
	Version    int
}

func (h Hold) Active() bool { return h.Status == StatusActive }

// System: the system placed it (a fee hold from an overdue instalment).
func (h Hold) System() bool { return h.PlacedBy == nil }

// Stops: the hold blocks b.
func (h Hold) Stops(b Block) bool { return slices.Contains(h.Blocks, b) }

// Instalment is the invoice and instalment of a system fee hold.
func (h Hold) Instalment() (invoiceID uuid.UUID, seq int, ok bool) {
	if h.SourceType != SourceInstalment {
		return uuid.Nil, 0, false
	}
	inv, s, found := strings.Cut(h.SourceRef, ":")
	if !found {
		return uuid.Nil, 0, false
	}
	id, err := uuid.Parse(inv)
	if err != nil {
		return uuid.Nil, 0, false
	}
	n, err := strconv.Atoi(s)
	return id, n, err == nil
}

// InstalmentRef is a system fee hold's source ref.
func InstalmentRef(invoiceID uuid.UUID, seq int) string {
	return invoiceID.String() + ":" + strconv.Itoa(seq)
}

// ---------- who places and lifts ----------

// placers are the roles that place each kind by hand (LLD § 10.2: Bursar, Registrar, Director of
// Student Affairs). A manual hold may be lifted by whoever may place its kind.
var placers = map[Kind][]string{
	KindFee:        {string(access.RoleBursar)},
	KindDocuments:  {string(access.RoleRegistrar)},
	KindDiscipline: {string(access.RoleDirectorStudentAffairs)},
	KindLibrary:    {string(access.RoleRegistrar), string(access.RoleDirectorStudentAffairs)},
	KindOther:      {string(access.RoleBursar), string(access.RoleRegistrar), string(access.RoleDirectorStudentAffairs)},
}

// Placers are the roles that may place a kind by hand.
func Placers(k Kind) []string { return slices.Clone(placers[k]) }

// CanPlace: one of roles places k.
func CanPlace(k Kind, roles []string) bool { return intersects(placers[k], roles) }

// Lifters are the roles that may lift h by hand: its lift roles, and the Bursar for any fee hold.
func (h Hold) Lifters() []string {
	out := slices.Clone(h.LiftRoles)
	if h.Kind == KindFee && !slices.Contains(out, string(access.RoleBursar)) {
		out = append([]string{string(access.RoleBursar)}, out...)
	}
	return out
}

// LiftableBy: one of roles may lift h by hand.
func (h Hold) LiftableBy(roles []string) bool { return intersects(h.Lifters(), roles) }

func intersects(a, b []string) bool {
	for _, x := range a {
		if slices.Contains(b, x) {
			return true
		}
	}
	return false
}

// ---------- reasons ----------

// PlaceReasons are the reasons offered when placing each kind by hand; "other" takes the
// placer's own words. The labels are hold.reason.<code>.
var PlaceReasons = map[Kind][]string{
	KindFee:        {"unpaid_balance", "unpaid_instalment", "other"},
	KindDocuments:  {"missing_document", "document_rejected", "other"},
	KindDiscipline: {"disciplinary_case", "sanction", "other"},
	KindLibrary:    {"unreturned_books", "library_fine", "other"},
	KindOther:      {"other"},
}

// LiftReasons are the reasons offered when lifting by hand (hold.lift_reason.<code>): for a fee
// hold, those of Paper P2-09 Fee holds; for the rest, resolved or placed in error.
var LiftReasons = map[Kind][]string{
	KindFee:        {"payment_promise", "scholarship_pending", "payment_unmatched", "other"},
	KindDocuments:  {"resolved", "placed_in_error", "other"},
	KindDiscipline: {"resolved", "placed_in_error", "other"},
	KindLibrary:    {"resolved", "placed_in_error", "other"},
	KindOther:      {"resolved", "placed_in_error", "other"},
}

// ReasonKeys are the i18n keys of every reason, for the start-up check.
func ReasonKeys() []string {
	keys := []string{"hold.reason." + ReasonUnpaidInstalment, "hold.lift_reason." + LiftInstalmentPaid,
		"hold.lift_reason." + LiftUntilPassed, "hold.lift_reason." + LiftReconcile}
	for _, k := range Kinds {
		keys = append(keys, "hold.kind."+string(k))
		for _, r := range PlaceReasons[k] {
			keys = append(keys, "hold.reason."+r)
		}
		for _, r := range LiftReasons[k] {
			keys = append(keys, "hold.lift_reason."+r)
		}
	}
	for _, b := range Blocks {
		keys = append(keys, "hold.block."+string(b))
	}
	return keys
}

const maxReason, maxNote = 500, 2000

// ---------- errors ----------

var (
	ErrNotFound       = apperr.NotFound("hold.not_found")
	ErrStaleVersion   = apperr.Conflict(apperr.CodeConflict)
	ErrAlreadyLifted  = apperr.Conflict("hold.already_lifted")
	ErrNotPlacer      = &apperr.Error{Code: "hold.not_placer", Status: 403} // the caller's roles don't place this kind
	ErrNotLifter      = &apperr.Error{Code: "hold.not_lifter", Status: 403} // the caller's roles aren't among the hold's lifters
	ErrUnknownStudent = apperr.Invalid("hold.unknown_student", nil)
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"hold.not_found", "hold.already_lifted", "hold.not_placer", "hold.not_lifter", "hold.unknown_student",
	"hold.reason_required", "hold.bad_kind", "hold.bad_blocks", "hold.until_past"}

func invalid(code string, p map[string]any) error { return apperr.Invalid(apperr.Code(code), p) }

// ---------- placing ----------

// Manual is what staff give when placing a hold by hand.
type Manual struct {
	StudentID uuid.UUID
	Kind      Kind
	Blocks    []Block
	Reason    string
	Note      string
	Until     *time.Time // optional last day in force
}

// PlaceManual is a hold placed by hand by user by. today is the school's date.
func PlaceManual(id uuid.UUID, in Manual, by uuid.UUID, now, today time.Time) (Hold, error) {
	if !in.Kind.Valid() {
		return Hold{}, invalid("hold.bad_kind", map[string]any{"kind": in.Kind})
	}
	blocks, err := cleanBlocks(in.Blocks)
	if err != nil {
		return Hold{}, err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" || utf8.RuneCountInString(reason) > maxReason {
		return Hold{}, invalid("hold.reason_required", map[string]any{"max": maxReason})
	}
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > maxNote {
		return Hold{}, apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": "note", "max": maxNote})
	}
	if in.Until != nil && in.Until.Before(today) {
		return Hold{}, invalid("hold.until_past", nil)
	}
	return Hold{ID: id, StudentID: in.StudentID, Kind: in.Kind, Blocks: blocks, SourceType: SourceManual, SourceRef: id.String(),
		Reason: reason, Note: note, PlacedBy: &by, LiftRoles: Placers(in.Kind), Status: StatusActive, PlacedAt: now,
		Until: in.Until, Version: 1}, nil
}

// PlaceForInstalment is the system fee hold for an overdue instalment (finance.InstalmentOverdue).
// With no blocks in the event it blocks registration (BR-FIN-001), and with no lift roles only the
// Bursar lifts it by hand.
func PlaceForInstalment(id, studentID, invoiceID uuid.UUID, seq int, blocks []Block, liftRoles []string, now time.Time) Hold {
	var bs []Block
	for _, b := range blocks {
		if b.Valid() && !slices.Contains(bs, b) {
			bs = append(bs, b)
		}
	}
	if len(bs) == 0 {
		bs = []Block{BlockRegistration}
	}
	roles := []string{}
	for _, r := range liftRoles {
		if r != "" && !slices.Contains(roles, r) {
			roles = append(roles, r)
		}
	}
	return Hold{ID: id, StudentID: studentID, Kind: KindFee, Blocks: bs, SourceType: SourceInstalment,
		SourceRef: InstalmentRef(invoiceID, seq), Reason: ReasonUnpaidInstalment, LiftRoles: roles, Status: StatusActive,
		PlacedAt: now, Version: 1}
}

func cleanBlocks(in []Block) ([]Block, error) {
	var out []Block
	for _, b := range in {
		if !b.Valid() {
			return nil, invalid("hold.bad_blocks", map[string]any{"block": b})
		}
		if !slices.Contains(out, b) {
			out = append(out, b)
		}
	}
	if len(out) == 0 {
		return nil, invalid("hold.bad_blocks", nil)
	}
	// display order
	slices.SortFunc(out, func(a, b Block) int { return slices.Index(Blocks, a) - slices.Index(Blocks, b) })
	return out, nil
}

// ---------- lifting ----------

// Lift ends the hold. by nil: the system (reason is a code); a person must give a reason.
func (h *Hold) Lift(by *uuid.UUID, reason string, now time.Time) error {
	if !h.Active() {
		return ErrAlreadyLifted
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > maxReason {
		return invalid("hold.reason_required", map[string]any{"max": maxReason})
	}
	h.Status, h.LiftedAt, h.LiftedBy, h.LiftReason = StatusLifted, &now, by, reason
	h.Version++
	return nil
}

// Expired: the hold has an end date and today is past it.
func (h Hold) Expired(today time.Time) bool {
	return h.Active() && h.Until != nil && h.Until.Before(today)
}
