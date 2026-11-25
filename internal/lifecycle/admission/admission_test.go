package admission

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
)

var now = time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)

func d(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }

func input() IntakeInput {
	return IntakeInput{Code: "int-2627-main", NameEN: "2026/27 main intake", NameFR: "Campagne principale 2026/27", AcademicYearID: uuid.New(),
		OpensOn: d(2026, 11, 1), ClosesOn: d(2026, 12, 31), ListDueOn: d(2027, 1, 15), LettersBy: d(2027, 1, 31), AcceptBy: d(2027, 2, 28),
		FormFee: 10000, AcceptanceFee: 50000}
}

func code(err error) apperr.Code {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// intake is an open intake with two on-file programmes, one concours programme, one document.
func intake(t *testing.T) (Intake, [3]uuid.UUID) {
	t.Helper()
	in, err := NewIntake(uuid.New(), input(), uuid.New(), now)
	if err != nil {
		t.Fatal(err)
	}
	ps := [3]uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	if err := in.SetProgrammes([]IntakeProgramme{{ProgrammeID: ps[0], Places: 2, Route: RouteOnFile}, {ProgrammeID: ps[1], Places: 1, Route: RouteOnFileInterview},
		{ProgrammeID: ps[2], Places: 5, Route: RouteConcours}}, now); err != nil {
		t.Fatal(err)
	}
	if err := in.SetDocuments([]DocumentSpec{{Key: "birth_certificate", LabelEN: "Birth certificate", LabelFR: "Acte de naissance", Required: true},
		{Key: "photo", LabelEN: "Photo", LabelFR: "Photo"}}, now); err != nil {
		t.Fatal(err)
	}
	if err := in.Open(now); err != nil {
		t.Fatal(err)
	}
	return in, ps
}

func TestIntakeInputRules(t *testing.T) {
	in, err := input().Check()
	if err != nil || in.Code != "INT-2627-MAIN" || in.WaitlistHours != 72 || in.MaxChoices != 3 {
		t.Fatalf("defaults: %+v %v", in, err)
	}
	bad := []func(*IntakeInput){
		func(i *IntakeInput) { i.ClosesOn = i.OpensOn },
		func(i *IntakeInput) { i.ListDueOn = i.ClosesOn.AddDate(0, 0, -1) },
		func(i *IntakeInput) { i.AcceptBy = i.LettersBy.AddDate(0, 0, -1) },
		func(i *IntakeInput) { i.FormFee = money.XAF(-1) },
		func(i *IntakeInput) { i.MaxChoices = 4 },
		func(i *IntakeInput) { i.Code = "x" },
	}
	for n, f := range bad {
		x := input()
		f(&x)
		if _, err := x.Check(); err == nil {
			t.Errorf("case %d accepted", n)
		}
	}
}

func TestIntakeLifecycle(t *testing.T) {
	in, err := NewIntake(uuid.New(), input(), uuid.New(), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := in.Open(now); err != ErrNoProgrammes {
		t.Errorf("open without programmes: %v", err)
	}
	if err := in.SetProgrammes([]IntakeProgramme{{ProgrammeID: uuid.New(), Places: 0, Route: RouteOnFile}}, now); err == nil {
		t.Error("0 places accepted")
	}
	p := uuid.New()
	if err := in.SetProgrammes([]IntakeProgramme{{ProgrammeID: p, Places: 1, Route: RouteOnFile}, {ProgrammeID: p, Places: 1, Route: RouteOnFile}}, now); err == nil {
		t.Error("a programme twice accepted")
	}
	if err := in.SetProgrammes([]IntakeProgramme{{ProgrammeID: p, Places: 3, Route: RouteOnFile}}, now); err != nil {
		t.Fatal(err)
	}
	if err := in.Close(now); err == nil {
		t.Error("closed a draft")
	}
	if err := in.Open(now); err != nil || in.Status != IntakeOpen {
		t.Fatalf("open: %v", err)
	}
	// Open: programmes are locked, dates only move later.
	if err := in.SetProgrammes(nil, now); err != ErrIntakeLocked {
		t.Errorf("programmes while open: %v", err)
	}
	later := in.IntakeInput
	later.ClosesOn = later.ClosesOn.AddDate(0, 0, 7)
	if err := in.Update(later, now); err != nil {
		t.Errorf("a later closing day: %v", err)
	}
	earlier := in.IntakeInput
	earlier.ClosesOn = earlier.ClosesOn.AddDate(0, 0, -1)
	if err := in.Update(earlier, now); err != ErrDatesEarlier {
		t.Errorf("an earlier closing day: %v", err)
	}
	fee := in.IntakeInput
	fee.FormFee = 1
	if err := in.Update(fee, now); err != ErrIntakeLocked {
		t.Errorf("fee while open: %v", err)
	}
	if !in.Accepting(d(2026, 12, 1)) || in.Accepting(d(2027, 1, 8)) || in.Accepting(d(2026, 10, 31)) {
		t.Error("accepting window")
	}
	if err := in.Archive(now); err == nil {
		t.Error("archived an open intake")
	}
	if err := in.Close(now); err != nil {
		t.Fatal(err)
	}
	if err := in.CanDelete(); err == nil {
		t.Error("deletable once closed")
	}
	if err := in.Archive(now); err != nil || in.Status != IntakeArchived {
		t.Errorf("archive: %v", err)
	}
}

func TestChoicesRules(t *testing.T) {
	in, ps := intake(t)
	if _, err := CheckChoices(in, nil); code(err) != "admission.choice_count" {
		t.Errorf("no choice: %v", err)
	}
	if _, err := CheckChoices(in, []uuid.UUID{ps[0], ps[1], ps[0], ps[1]}); code(err) != "admission.choice_count" {
		t.Errorf("4 choices: %v", err)
	}
	if _, err := CheckChoices(in, []uuid.UUID{ps[0], ps[0]}); err != ErrDuplicateChoice {
		t.Errorf("duplicate: %v", err)
	}
	if _, err := CheckChoices(in, []uuid.UUID{uuid.New()}); err != ErrNotInIntake {
		t.Errorf("outside the intake: %v", err)
	}
	// on file and on file with an interview are one family; a concours isn't.
	if r, err := CheckChoices(in, []uuid.UUID{ps[1], ps[0]}); err != nil || r != RouteOnFileInterview {
		t.Errorf("same family: %v %v", r, err)
	}
	if _, err := CheckChoices(in, []uuid.UUID{ps[0], ps[2]}); err != ErrRouteConflict {
		t.Errorf("concours mixed with on file: %v", err)
	}
	in.MaxChoices = 1
	if _, err := CheckChoices(in, []uuid.UUID{ps[0], ps[1]}); code(err) != "admission.choice_count" {
		t.Errorf("over max_choices: %v", err)
	}
}

func complete(t *testing.T, in Intake, ps [3]uuid.UUID) Application {
	t.Helper()
	a := NewApplication(uuid.New(), in.ID, Number(2026, 1), uuid.New(), uuid.New(), Personal{FamilyName: "Ngwa", GivenNames: "Brenda"}, now)
	dob := d(2007, 3, 14)
	if err := a.SavePersonal(Personal{FamilyName: "Ngwa", GivenNames: "Brenda", DateOfBirth: &dob, Email: "brenda@example.com"}, now); err != nil {
		t.Fatal(err)
	}
	if err := a.SetChoices(in, []uuid.UUID{ps[0], ps[1]}, now); err != nil {
		t.Fatal(err)
	}
	if err := a.SetExam(ExamResults{Kind: "gce", Subjects: []Subject{{Name: "Maths", Grade: "A"}}}, now); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestSubmitNeedsEverything(t *testing.T) {
	in, ps := intake(t)
	if Number(2026, 4187) != "APP-2026-04187" {
		t.Error(Number(2026, 4187))
	}
	a := NewApplication(uuid.New(), in.ID, Number(2026, 2), uuid.New(), uuid.New(), Personal{}, now)
	if err := a.Submit(in, now); code(err) != "admission.choice_count" {
		t.Errorf("empty draft: %v", err)
	}
	a = complete(t, in, ps)
	err := a.Submit(in, now)
	var e *apperr.Error
	if !errors.As(err, &e) || e.Code != "admission.incomplete" || !slices.Equal(e.Params["missing"].([]string), []string{"document:birth_certificate"}) {
		t.Fatalf("missing document: %v", err)
	}
	if _, err := a.Upload(in.Documents[0], uuid.New(), now); err != nil {
		t.Fatal(err)
	}
	if err := a.Submit(in, now); err != nil || a.Status != StatusSubmitted || a.SubmittedAt == nil {
		t.Fatalf("submit: %v %s", err, a.Status)
	}
	if err := a.SetExam(ExamResults{Kind: "bac"}, now); err != ErrNotEditable {
		t.Errorf("edit after submit: %v", err)
	}
	// No form fee: straight to vetting.
	in.FormFee = 0
	b := complete(t, in, ps)
	_, _ = b.Upload(in.Documents[0], uuid.New(), now)
	if err := b.Submit(in, now); err != nil || b.Status != StatusInVetting {
		t.Errorf("free form: %v %s", err, b.Status)
	}
}

func submittedApp(t *testing.T) (Intake, [3]uuid.UUID, Application) {
	t.Helper()
	in, ps := intake(t)
	a := complete(t, in, ps)
	if _, err := a.Upload(in.Documents[0], uuid.New(), now); err != nil {
		t.Fatal(err)
	}
	if err := a.Submit(in, now); err != nil {
		t.Fatal(err)
	}
	return in, ps, a
}

func TestVettingAndNeedsInfo(t *testing.T) {
	in, _, a := submittedApp(t)
	officer := uuid.New()
	if err := a.VerifyDocument(in, "birth_certificate", officer, now); err == nil {
		t.Error("vetting before the fee")
	}
	if err := a.SetScore(in, 12, "", now); err != ErrFeeNotRecorded && code(err) != "admission.wrong_status" {
		t.Errorf("score before the fee: %v", err)
	}
	if err := a.RecordFee("MOMO-1", now, officer, now); err != nil || a.Status != StatusInVetting {
		t.Fatalf("fee: %v %s", err, a.Status)
	}
	if err := a.RecordFee("MOMO-2", now, officer, now); err != ErrFeeRecorded {
		t.Errorf("fee twice: %v", err)
	}
	deadline := now.Add(48 * time.Hour)
	if err := a.RejectDocument(in, "birth_certificate", "", deadline, officer, now); err == nil {
		t.Error("rejected without a reason")
	}
	if err := a.RejectDocument(in, "birth_certificate", "blurred", deadline, officer, now); err != nil || a.Status != StatusNeedsInfo {
		t.Fatalf("reject: %v %s", err, a.Status)
	}
	if err := a.Decide(in, OutcomeShortlist, nil, "", officer, now); err != ErrDocumentsNotVerified {
		t.Errorf("shortlist while needing info: %v", err)
	}
	if a.ExpireInfo(now.Add(time.Hour)) {
		t.Error("expired before the deadline")
	}
	// The applicant uploads a clearer copy: back to vetting.
	back, err := a.Upload(in.Documents[0], uuid.New(), now)
	if err != nil || !back || a.Status != StatusInVetting || a.InfoDeadline != nil {
		t.Fatalf("re-upload: %v %v %s", back, err, a.Status)
	}
	if _, err := a.Upload(in.Documents[1], uuid.New(), now); err != ErrNotEditable {
		t.Errorf("a new document while vetting: %v", err)
	}
	// Rejected again, and the deadline passes: not admitted for documents.
	_ = a.RejectDocument(in, "birth_certificate", "still blurred", deadline, officer, now)
	if !a.ExpireInfo(deadline.Add(time.Second)) || a.Status != StatusNotAdmitted || a.DecisionReason != ReasonDocuments {
		t.Errorf("expire: %s %q", a.Status, a.DecisionReason)
	}
}

func vetted(t *testing.T) (Intake, [3]uuid.UUID, Application) {
	t.Helper()
	in, ps, a := submittedApp(t)
	officer := uuid.New()
	if err := a.RecordFee("MOMO-1", now, officer, now); err != nil {
		t.Fatal(err)
	}
	if err := a.VerifyDocument(in, "birth_certificate", officer, now); err != nil {
		t.Fatal(err)
	}
	return in, ps, a
}

func TestDecisions(t *testing.T) {
	in, ps, a := vetted(t)
	officer := uuid.New()
	if err := a.Decide(in, OutcomeShortlist, nil, "", officer, now); err != ErrNoScore {
		t.Errorf("shortlist without a score: %v", err)
	}
	if err := a.SetScore(in, 101, "", now); err == nil {
		t.Error("score over 100")
	}
	if err := a.SetScore(in, 14.256, "written test", now); err != nil || *a.Score != 14.26 {
		t.Fatalf("score: %v %v", err, a.Score)
	}
	if err := a.Decide(in, OutcomeShortlist, &ps[2], "", officer, now); err != ErrNotAChoice {
		t.Errorf("a programme not chosen: %v", err)
	}
	if err := a.Decide(in, OutcomeShortlist, nil, "", officer, now); err != nil || a.Status != StatusShortlisted || *a.DecisionProgrammeID != ps[0] {
		t.Fatalf("shortlist (1st choice): %v %s", err, a.Status)
	}
	if err := a.Decide(in, OutcomeWaitlist, &ps[1], "", officer, now); err != nil || a.Status != StatusWaitlisted || *a.DecisionProgrammeID != ps[1] {
		t.Fatalf("changed to waitlist: %v %s", err, a.Status)
	}
	if err := a.Decide(in, OutcomeNotAdmit, nil, " ", officer, now); err != ErrReasonRequired {
		t.Errorf("not admitted without a reason: %v", err)
	}
	if err := a.Decide(in, OutcomeNotAdmit, nil, "below the cut-off", officer, now); err != nil || a.DecisionProgrammeID != nil {
		t.Fatalf("not admit: %v", err)
	}
	if err := a.Withdraw(now); err == nil {
		t.Error("withdrew after a decision")
	}
	if err := a.Reopen(now); err != nil || a.Status != StatusInVetting || a.DecidedAt != nil {
		t.Fatalf("reopen: %v %s", err, a.Status)
	}
	if err := a.Admit(now); err == nil {
		t.Error("admitted from vetting")
	}
	_ = a.Decide(in, OutcomeShortlist, nil, "", officer, now)
	if err := a.Admit(now); err != nil || a.Status != StatusAdmitted {
		t.Errorf("admit: %v", err)
	}
	// Not admitting needs no fee: a fee never paid is a reason.
	_, _, b := submittedApp(t)
	if err := b.Decide(in, OutcomeNotAdmit, nil, "form fee not paid", officer, now); err != nil {
		t.Errorf("not admit before the fee: %v", err)
	}
	_, _, c := submittedApp(t)
	if err := c.Decide(in, OutcomeShortlist, nil, "", officer, now); err != ErrFeeNotRecorded {
		t.Errorf("shortlist before the fee: %v", err)
	}
}

func TestWithdraw(t *testing.T) {
	_, _, a := submittedApp(t)
	if err := a.Withdraw(now); err != nil || a.Status != StatusWithdrawn || a.WithdrawnAt == nil {
		t.Errorf("withdraw: %v", err)
	}
}

func TestListSenderNeverApproves(t *testing.T) {
	officer, dean := uuid.New(), uuid.New()
	l := NewList(uuid.New(), uuid.New(), uuid.New(), officer, now)
	if l.Status != ListPending || !l.Status.Frozen() || l.Label("FS", "INT-2627") != "ADM-FS-INT-2627 v1" {
		t.Fatalf("new list: %+v", l)
	}
	if err := l.Approve(officer, "", now); err != ErrOwnList {
		t.Errorf("sender approves: %v", err)
	}
	if err := l.Return(dean, "", now); err != ErrCommentRequired {
		t.Errorf("return without a comment: %v", err)
	}
	if err := l.Return(dean, "check MAT cut-off", now); err != nil || l.Status != ListReturned || l.Status.Frozen() {
		t.Fatalf("return: %v %s", err, l.Status)
	}
	if err := l.Approve(dean, "", now); err == nil {
		t.Error("approved a returned list")
	}
	if err := l.Resend(officer, now); err != nil || l.Round != 2 || l.Status != ListPending || l.DecidedBy != nil {
		t.Fatalf("resend: %v %+v", err, l)
	}
	if err := l.LettersSent(now); err == nil {
		t.Error("letters before approval")
	}
	if err := l.Approve(dean, "ok", now); err != nil || l.Status != ListApproved {
		t.Fatalf("approve: %v", err)
	}
	if err := l.LettersSent(now); err != nil {
		t.Fatal(err)
	}
	if err := l.LettersSent(now); err != ErrLettersSent {
		t.Errorf("letters twice: %v", err)
	}
}

func TestOfferStates(t *testing.T) {
	deadline := now.Add(72 * time.Hour)
	o := NewOffer(uuid.New(), uuid.New(), uuid.New(), OfferFromWaitlist, deadline, now)
	if err := o.Pay("R1", now, uuid.New(), now); err == nil {
		t.Error("paid before acceptance")
	}
	if err := o.Accept(deadline.Add(time.Second)); err != ErrOfferExpired {
		t.Errorf("accepted late: %v", err)
	}
	if err := o.Accept(now); err != nil || o.Status != OfferAccepted {
		t.Fatal(err)
	}
	if err := o.Decline(now); err == nil {
		t.Error("declined an accepted offer")
	}
	if o.Lapse(now) {
		t.Error("lapsed before the deadline")
	}
	p := o
	if err := p.Pay("R1", now, uuid.New(), now); err != nil || p.Status != OfferPaid || p.Status.Live() || !p.Status.Holds() {
		t.Fatalf("pay: %v", err)
	}
	if p.Lapse(deadline.Add(time.Hour)) {
		t.Error("a paid offer lapsed")
	}
	if !o.Lapse(deadline.Add(time.Hour)) || o.Status != OfferLapsed || o.Status.Holds() {
		t.Error("an accepted offer not paid by the deadline lapses")
	}
	x := NewOffer(uuid.New(), uuid.New(), uuid.New(), OfferFromList, deadline, now)
	if err := x.Decline(now); err != nil || x.Status != OfferDeclined || x.Status.Holds() {
		t.Errorf("decline: %v", err)
	}
}

func TestPlacesArithmetic(t *testing.T) {
	prog := uuid.New()
	offer := func(s OfferStatus) Offer { return Offer{ProgrammeID: prog, Status: s} }
	offers := []Offer{offer(OfferMade), offer(OfferAccepted), offer(OfferPaid), offer(OfferDeclined), offer(OfferLapsed),
		{ProgrammeID: uuid.New(), Status: OfferMade}}
	if f := Free(4, offers[:5]); f != 1 {
		t.Errorf("free: %d, want 1 (made, accepted and paid hold places)", f)
	}
	if f := Free(2, offers[:5]); f != 0 {
		t.Errorf("never below 0: %d", f)
	}
	b := Tally(IntakeProgramme{ProgrammeID: prog, Places: 4}, offers, 3)
	if b.Offered != 5 || b.Accepted != 1 || b.Paid != 1 || b.Declined != 1 || b.Lapsed != 1 || b.Free != 1 || b.Waitlisted != 3 {
		t.Errorf("board: %+v", b)
	}
}

func TestWaitlistRankOrder(t *testing.T) {
	sc := func(v float64) *float64 { return &v }
	at := func(h int) *time.Time { x := now.Add(time.Duration(h) * time.Hour); return &x }
	apps := []Application{
		{Number: "late-high", Score: sc(15), SubmittedAt: at(5)},
		{Number: "low", Score: sc(11), SubmittedAt: at(1)},
		{Number: "early-high", Score: sc(15), SubmittedAt: at(2)},
		{Number: "top", Score: sc(17.5), SubmittedAt: at(9)},
		{Number: "unscored", SubmittedAt: at(0)},
	}
	var got []string
	for _, a := range RankWaitlist(apps) {
		got = append(got, a.Number)
	}
	if want := []string{"top", "early-high", "late-high", "low", "unscored"}; !slices.Equal(got, want) {
		t.Errorf("rank: %v, want %v", got, want)
	}
}

func TestTallyCountsEachFaculty(t *testing.T) {
	in, ps := intake(t)
	fsc, fa := uuid.New(), uuid.New()
	facultyOf := map[uuid.UUID]uuid.UUID{ps[0]: fsc, ps[1]: fsc, ps[2]: fa}
	sc := func(v float64) *float64 { return &v }
	apps := []Application{
		{Status: StatusShortlisted, Choices: []uuid.UUID{ps[0]}, DecisionProgrammeID: &ps[0], Score: sc(14)},
		{Status: StatusShortlisted, Choices: []uuid.UUID{ps[0]}, DecisionProgrammeID: &ps[0], Score: sc(12)},
		{Status: StatusWaitlisted, Choices: []uuid.UUID{ps[1]}, DecisionProgrammeID: &ps[1], Score: sc(10)},
		{Status: StatusNotAdmitted, Choices: []uuid.UUID{ps[0]}},
		{Status: StatusInVetting, Choices: []uuid.UUID{ps[2]}},
		{Status: StatusWithdrawn, Choices: []uuid.UUID{ps[2]}},
	}
	lists := tally(in, facultyOf, apps, nil)
	if len(lists) != 2 {
		t.Fatalf("lists: %d", len(lists))
	}
	sci := lists[0]
	if sci.FacultyID != fsc || sci.Places != 3 || sci.Admit != 2 || sci.Waitlist != 1 || sci.NotAdmitted != 1 || sci.Open != 0 ||
		*sci.Lowest != 12 || sci.Unfilled != 1 || sci.Status != ListDraft {
		t.Errorf("science: %+v", sci)
	}
	if lists[1].Open != 1 || lists[1].Unfilled != 5 {
		t.Errorf("arts: %+v", lists[1])
	}
}
