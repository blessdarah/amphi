package student

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

var now = time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)

func ptr[T any](v T) *T { return &v }

func TestChangeStatus(t *testing.T) {
	tests := []struct {
		from, to Status
		ok       bool
	}{
		{StatusActive, StatusDeferred, true},
		{StatusActive, StatusSuspended, true},
		{StatusActive, StatusWithdrawn, true},
		{StatusDeferred, StatusActive, true},
		{StatusDeferred, StatusWithdrawn, false},
		{StatusSuspended, StatusActive, true},
		{StatusSuspended, StatusWithdrawn, true},
		{StatusWithdrawn, StatusActive, false}, // coming back is a re-admission
		{StatusGraduated, StatusActive, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.from)+"→"+string(tt.to), func(t *testing.T) {
			s := Student{Status: tt.from, Version: 3}
			err := s.ChangeStatus(tt.to)
			if tt.ok != (err == nil) {
				t.Fatalf("err = %v, want ok=%v", err, tt.ok)
			}
			if tt.ok && (s.Status != tt.to || s.Version != 4) {
				t.Fatalf("got %s v%d", s.Status, s.Version)
			}
			if !tt.ok && (!errors.Is(err, ErrInvalidTransition) || s.Status != tt.from || s.Version != 3) {
				t.Fatalf("a refused move changed the record: %s v%d, %v", s.Status, s.Version, err)
			}
		})
	}
}

func TestTransferAndReadmitKeepMatricule(t *testing.T) {
	from, to := uuid.New(), uuid.New()
	s := Student{Matricule: "UB26A001", Status: StatusActive, ProgrammeID: from, Level: 200}
	if err := s.Transfer(Placement{ProgrammeID: from, Level: 200}); !errors.Is(err, ErrSameProgramme) {
		t.Fatalf("same programme: %v", err)
	}
	if err := s.Transfer(Placement{ProgrammeID: to, Level: 100}); err != nil {
		t.Fatal(err)
	}
	if s.ProgrammeID != to || s.Level != 100 || s.Matricule != "UB26A001" {
		t.Fatalf("after transfer: %+v", s)
	}
	if err := s.Readmit(Placement{ProgrammeID: from}); !errors.Is(err, ErrAlreadyStudent) {
		t.Fatalf("readmit an active student: %v", err)
	}
	s.Status = StatusWithdrawn
	if err := s.Transfer(Placement{ProgrammeID: from}); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("transfer a withdrawn student: %v", err)
	}
	if err := s.Readmit(Placement{ProgrammeID: from, Level: 300}); err != nil {
		t.Fatal(err)
	}
	if s.Status != StatusActive || s.ProgrammeID != from || s.Matricule != "UB26A001" {
		t.Fatalf("after readmit: %+v", s)
	}
}

func TestUpdateContact(t *testing.T) {
	base := Student{Contact: Contact{Phone: "+237670000000", Email: "a@example.cm", PhoneVerified: true}}
	t.Run("new phone is unverified", func(t *testing.T) {
		s := base
		if err := s.UpdateContact(ContactChanges{Phone: ptr(" +237690000000 ")}); err != nil {
			t.Fatal(err)
		}
		if s.Contact.Phone != "+237690000000" || s.Contact.PhoneVerified {
			t.Fatalf("got %+v", s.Contact)
		}
	})
	t.Run("other changes keep verification", func(t *testing.T) {
		s := base
		if err := s.UpdateContact(ContactChanges{Address: ptr("Buea")}); err != nil {
			t.Fatal(err)
		}
		if !s.Contact.PhoneVerified || s.Contact.Address != "Buea" || s.Version != 1 {
			t.Fatalf("got %+v v%d", s.Contact, s.Version)
		}
	})
	for name, ch := range map[string]ContactChanges{
		"local phone":      {Phone: ptr("670000000")},
		"bad emergency":    {EmergencyPhone: ptr("call me")},
		"no email":         {Email: ptr("")},
		"bad email":        {Email: ptr("Bob <b@example.cm>")},
		"address too long": {Address: ptr(string(make([]byte, 301)))},
	} {
		t.Run(name, func(t *testing.T) {
			s := base
			if err := s.UpdateContact(ch); err == nil {
				t.Fatal("want an error")
			}
			if s.Contact != base.Contact || s.Version != 0 {
				t.Fatal("a refused change was applied")
			}
		})
	}
}

func TestCandidateCheck(t *testing.T) {
	good := CandidateInput{Reference: " adm-1 ", FamilyName: "Ngu", GivenNames: "Ama", DateOfBirth: now.AddDate(-19, 0, 0),
		Sex: "Female", Email: "Ama@Example.cm", Category: "national", EntryYear: 2026}
	in, err := good.Check(now)
	if err != nil {
		t.Fatal(err)
	}
	if in.Reference != "ADM-1" || in.Email != "ama@example.cm" || in.Sex != "female" {
		t.Fatalf("not normalised: %+v", in)
	}
	for name, change := range map[string]func(*CandidateInput){
		"no reference":   func(c *CandidateInput) { c.Reference = "" },
		"born tomorrow":  func(c *CandidateInput) { c.DateOfBirth = now.AddDate(0, 0, 1) },
		"unknown sex":    func(c *CandidateInput) { c.Sex = "x" },
		"bad email":      func(c *CandidateInput) { c.Email = "nope" },
		"bad phone":      func(c *CandidateInput) { c.Phone = "0670" },
		"bad category":   func(c *CandidateInput) { c.Category = "National Students" },
		"entry too late": func(c *CandidateInput) { c.EntryYear = now.Year() + 2 },
	} {
		t.Run(name, func(t *testing.T) {
			c := good
			change(&c)
			if _, err := c.Check(now); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

func TestValidLevel(t *testing.T) {
	for level, ok := range map[int]bool{100: true, 300: true, 400: false, 150: false, 0: false} {
		if ValidLevel(level, 3) != ok {
			t.Errorf("ValidLevel(%d, 3) = %v", level, !ok)
		}
	}
}

func TestSubmissionReview(t *testing.T) {
	by := uuid.New()
	d := Submission{Status: DocumentUploaded, Version: 1}
	if err := d.Review(false, " ", by, now); err == nil {
		t.Fatal("reject without a reason: want an error")
	}
	if err := d.Review(false, "blurry", by, now); err != nil {
		t.Fatal(err)
	}
	if d.Status != DocumentRejected || d.RejectReason != "blurry" || d.Version != 2 {
		t.Fatalf("got %+v", d)
	}
	if err := d.Review(true, "", by, now); !errors.Is(err, ErrNotAwaitingReview) {
		t.Fatalf("review a rejected document: %v", err)
	}
	if err := d.Replace(uuid.New(), now); err != nil {
		t.Fatal(err)
	}
	if d.Status != DocumentUploaded || d.RejectReason != "" || d.ReviewedBy != nil {
		t.Fatalf("replace didn't reset the review: %+v", d)
	}
	if err := d.Review(true, "", by, now); err != nil {
		t.Fatal(err)
	}
	if err := d.Replace(uuid.New(), now); !errors.Is(err, ErrAlreadyAccepted) {
		t.Fatalf("replace an accepted document: %v", err)
	}
}

func TestPersonApply(t *testing.T) {
	p := Person{FamilyName: "Ngu"}
	if err := p.Apply("family_name", " Ngu Ebai ", now); err != nil || p.Value("family_name") != "Ngu Ebai" {
		t.Fatalf("family_name: %v %q", err, p.FamilyName)
	}
	if err := p.Apply("date_of_birth", "2007-03-01", now); err != nil || p.Value("date_of_birth") != "2007-03-01" {
		t.Fatalf("date_of_birth: %v", err)
	}
	for field, value := range map[string]string{
		"date_of_birth": "2030-01-01", "sex": "other", "given_names": "", "matricule": "X",
	} {
		if err := p.Apply(field, value, now); err == nil {
			t.Errorf("Apply(%s, %q): want an error", field, value)
		}
	}
}

func TestCorrectionDecisions(t *testing.T) {
	student, registrar := uuid.New(), uuid.New()
	open := func() Correction { return Correction{Status: CorrectionSubmitted, RequestedBy: student, Version: 1} }

	c := open()
	if err := c.Approve(student, "", now); !errors.Is(err, ErrOwnCorrection) {
		t.Fatalf("requester approves own correction: %v", err)
	}
	if err := c.Reject(registrar, "", now); err == nil {
		t.Fatal("reject without a note: want an error")
	}
	if err := c.Approve(registrar, "", now); err != nil {
		t.Fatal(err)
	}
	if c.Status != CorrectionApproved || c.DecidedBy == nil || *c.DecidedBy != registrar || c.Version != 2 {
		t.Fatalf("got %+v", c)
	}
	if err := c.Reject(registrar, "late", now); !errors.Is(err, ErrCorrectionState) {
		t.Fatalf("decide twice: %v", err)
	}

	c = open()
	if err := c.AskInfo(registrar, "send the birth certificate", now); err != nil {
		t.Fatal(err)
	}
	if c.Status != CorrectionNeedsInfo || c.DecidedBy != nil {
		t.Fatalf("asking for info isn't a decision: %+v", c)
	}
	if err := c.Approve(registrar, "", now); !errors.Is(err, ErrCorrectionState) {
		t.Fatalf("approve while waiting on the student: %v", err)
	}
	proof := uuid.New()
	if err := c.Reply("Ebai", &proof, now); err != nil {
		t.Fatal(err)
	}
	if c.Status != CorrectionSubmitted || c.NewValue != "Ebai" || c.ProofFileID != proof || c.Note != "" {
		t.Fatalf("after reply: %+v", c)
	}
}

func TestNewStatusRequest(t *testing.T) {
	by := uuid.New()
	active := Student{ID: uuid.New(), Status: StatusActive}
	until := now.AddDate(1, 0, 0)
	tests := []struct {
		name    string
		st      Student
		r       StatusRequest
		wantErr error // nil with bad true: any error
		bad     bool
	}{
		{"deferral", active, StatusRequest{Kind: KindDefer, Reason: "health", EffectiveOn: now, UntilOn: &until}, nil, false},
		{"deferral needs a return date", active, StatusRequest{Kind: KindDefer, Reason: "health", EffectiveOn: now}, nil, true},
		{"until must be later", active, StatusRequest{Kind: KindDefer, Reason: "health", EffectiveOn: until, UntilOn: &now}, nil, true},
		{"until only for defer or suspend", active, StatusRequest{Kind: KindWithdraw, Reason: "moving", EffectiveOn: now, UntilOn: &until}, nil, true},
		{"no reason", active, StatusRequest{Kind: KindWithdraw, EffectiveOn: now}, nil, true},
		{"return needs a deferral", active, StatusRequest{Kind: KindReturn, Reason: "back", EffectiveOn: now}, ErrInvalidTransition, true},
		{"exclude needs a suspension", active, StatusRequest{Kind: KindExclude, Reason: "x", EffectiveOn: now}, ErrInvalidTransition, true},
		{"transfer needs a programme", active, StatusRequest{Kind: KindTransfer, Reason: "x", EffectiveOn: now}, nil, true},
		{"programme only on a transfer", active, StatusRequest{Kind: KindWithdraw, Reason: "x", EffectiveOn: now, ToProgrammeID: ptr(uuid.New())}, nil, true},
		{"transfer", active, StatusRequest{Kind: KindTransfer, Reason: "x", EffectiveOn: now, ToProgrammeID: ptr(uuid.New())}, nil, false},
		{"unknown kind", active, StatusRequest{Kind: "promote", Reason: "x", EffectiveOn: now}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := NewStatusRequest(uuid.New(), tt.st, tt.r, by, now)
			if tt.bad != (err != nil) || (tt.wantErr != nil && !errors.Is(err, tt.wantErr)) {
				t.Fatalf("err = %v, want bad=%v (%v)", err, tt.bad, tt.wantErr)
			}
			if err == nil && (r.Status != RequestSubmitted || r.StudentID != tt.st.ID || r.Version != 1) {
				t.Fatalf("got %+v", r)
			}
		})
	}
}

func TestStatusRequestLifecycle(t *testing.T) {
	officer, viceDean, registrar := uuid.New(), uuid.New(), uuid.New()
	r := StatusRequest{Kind: KindWithdraw, Reason: "moving", EffectiveOn: now, Status: RequestSubmitted, RequestedBy: officer, Version: 1}

	if err := r.Approve(officer, "", now); !errors.Is(err, ErrOwnRequest) {
		t.Fatalf("requester approves own request: %v", err)
	}
	if err := r.Record(registrar, now); !errors.Is(err, ErrRequestState) {
		t.Fatalf("record before approval: %v", err)
	}
	if err := r.SendBack(viceDean, "", now); err == nil {
		t.Fatal("send back without a note: want an error")
	}
	if err := r.SendBack(viceDean, "attach the letter", now); err != nil {
		t.Fatal(err)
	}
	if err := r.Resubmit(ptr(" "), nil, nil, nil, now); err == nil {
		t.Fatal("resubmit with an empty reason: want an error")
	}
	if r.Status != RequestReturned || r.Reason != "moving" {
		t.Fatalf("a refused resubmit changed the request: %+v", r)
	}
	if err := r.Resubmit(nil, nil, nil, ptr(uuid.New()), now); err != nil {
		t.Fatal(err)
	}
	if r.Status != RequestSubmitted || r.DecidedBy != nil || r.DecisionNote != "" {
		t.Fatalf("after resubmit: %+v", r)
	}
	if err := r.Approve(viceDean, "", now); err != nil {
		t.Fatal(err)
	}
	if err := r.Cancel(now); !errors.Is(err, ErrRequestState) {
		t.Fatalf("cancel after approval: %v", err)
	}
	if err := r.Record(registrar, now); err != nil {
		t.Fatal(err)
	}
	if r.Status != RequestRecorded || r.RecordedBy == nil || *r.RecordedBy != registrar {
		t.Fatalf("after record: %+v", r)
	}
}

func TestSelfService(t *testing.T) {
	for k, ok := range map[RequestKind]bool{KindDefer: true, KindWithdraw: true, KindReturn: true,
		KindSuspend: false, KindReinstate: false, KindExclude: false, KindTransfer: false} {
		if k.SelfService() != ok {
			t.Errorf("%s.SelfService() = %v", k, !ok)
		}
	}
}
