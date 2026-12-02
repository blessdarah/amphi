package notification

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRender(t *testing.T) {
	got := Render("Receipt {receipt} is ready{missing}.", map[string]string{"receipt": "RCT-2026-000001"})
	if got != "Receipt RCT-2026-000001 is ready." {
		t.Errorf("got %q", got)
	}
}

func TestCheckTemplatesRefusesUnsafePlaceholders(t *testing.T) {
	safe := func(_, key string) string { return "Your {reference} is ready" }
	if err := CheckTemplates([]string{"en"}, safe); err != nil {
		t.Fatal(err)
	}
	leaky := func(_, key string) string {
		if strings.HasSuffix(key, ".body") {
			return "You still owe {balance}"
		}
		return "ok"
	}
	if err := CheckTemplates([]string{"en"}, leaky); err == nil || !strings.Contains(err.Error(), "BR-ACCESS-007") {
		t.Errorf("a balance in a template: %v", err)
	}
}

// No rule hands a template a value that could be a mark, a balance or a health detail.
func TestRulesCarryOnlySafeParams(t *testing.T) {
	samples := map[string]string{
		"lifecycle.StudentEnrolled.v1":              `{"personId":"` + uuid.NewString() + `","matricule":"26SC0001"}`,
		"lifecycle.DocumentReviewed.v1":             `{"studentId":"` + uuid.NewString() + `","detail":"birth_certificate","accepted":false}`,
		"lifecycle.StudentStatusChanged.v1":         `{"studentId":"` + uuid.NewString() + `","from":"active","to":"suspended"}`,
		"lifecycle.RecordCorrected.v1":              `{"studentId":"` + uuid.NewString() + `","detail":"family_name"}`,
		"finance.ReceiptIssued.v1":                  `{"studentId":"` + uuid.NewString() + `","receiptId":"` + uuid.NewString() + `","receiptNumber":"RCT-2026-000001","paymentId":"` + uuid.NewString() + `"}`,
		"finance.PaymentFailed.v1":                  `{"studentId":"` + uuid.NewString() + `","paymentId":"` + uuid.NewString() + `","failureCode":"declined"}`,
		"finance.BankSlipRejected.v1":               `{"studentId":"` + uuid.NewString() + `","slipId":"` + uuid.NewString() + `","reason":"amount 150 000 doesn't match"}`,
		"finance.HoldLifted.v1":                     `{"studentId":"` + uuid.NewString() + `","holdId":"` + uuid.NewString() + `","kind":"registration"}`,
		"finance.HoldPlaced.v1":                     `{"studentId":"` + uuid.NewString() + `","holdId":"` + uuid.NewString() + `","kind":"documents","blocks":["transcripts"],"reason":"missing_document"}`,
		"assessment.ResultPublished.v1":             `{"studentId":"` + uuid.NewString() + `","deliberationId":"` + uuid.NewString() + `","semesterId":"` + uuid.NewString() + `"}`,
		"assessment.GradeChanged.v1":                `{"studentId":"` + uuid.NewString() + `","semesterId":"` + uuid.NewString() + `","courseCode":"CSC301","kind":"resit"}`,
		"lifecycle.StudentRegistered.v1":            `{"studentId":"` + uuid.NewString() + `","reference":"REG-2026S1-000001"}`,
		"lifecycle.RegistrationChanged.v1":          `{"studentId":"` + uuid.NewString() + `"}`,
		"lifecycle.RegistrationExceptionDecided.v1": `{"studentId":"` + uuid.NewString() + `","kind":"late","status":"approved"}`,
		"admissions.ApplicationNeedsInfo.v1":        `{"applicationId":"` + uuid.NewString() + `","personId":"` + uuid.NewString() + `","number":"APP-2026-00001","status":"needs_info","document":"birth_certificate"}`,
		"admissions.DecisionLetterSent.v1":          `{"applicationId":"` + uuid.NewString() + `","personId":"` + uuid.NewString() + `","number":"APP-2026-00001","status":"admitted"}`,
		"admissions.OfferMade.v1":                   `{"offerId":"` + uuid.NewString() + `","applicationId":"` + uuid.NewString() + `","personId":"` + uuid.NewString() + `","kind":"waitlist","status":"made"}`,
		"admissions.OfferLapsed.v1":                 `{"offerId":"` + uuid.NewString() + `","applicationId":"` + uuid.NewString() + `","personId":"` + uuid.NewString() + `","kind":"list","status":"lapsed"}`,
		"admissions.AdmissionListSent.v1":           `{"listId":"` + uuid.NewString() + `","intakeId":"` + uuid.NewString() + `","facultyId":"` + uuid.NewString() + `","label":"ADM-SC-INT v1","deanPersonId":"` + uuid.NewString() + `"}`,
		"admissions.AdmissionListReturned.v1":       `{"listId":"` + uuid.NewString() + `","intakeId":"` + uuid.NewString() + `","facultyId":"` + uuid.NewString() + `","label":"ADM-SC-INT v1","senderPersonId":"` + uuid.NewString() + `"}`,
	}
	for _, r := range Rules {
		p, ok := samples[r.Event]
		if !ok {
			t.Errorf("%s: no sample", r.Event)
			continue
		}
		d, err := r.Build([]byte(p))
		if err != nil {
			t.Fatalf("%s: %v", r.Event, err)
		}
		if d.Skip || (d.StudentID == nil) == (d.PersonID == nil) {
			t.Errorf("%s: recipient %+v", r.Event, d)
		}
		found := false
		for _, k := range r.Kinds {
			found = found || k == d.Kind
		}
		if !found {
			t.Errorf("%s: kind %q not declared", r.Event, d.Kind)
		}
		for k, v := range d.Params {
			for _, u := range Unsafe {
				if k == u {
					t.Errorf("%s: param %s", r.Event, k)
				}
			}
			if strings.Contains(v, "150 000") {
				t.Errorf("%s: an amount leaked into %s", r.Event, k)
			}
		}
		if d.Link.Screen == "" {
			t.Errorf("%s: no deep link", r.Event)
		}
	}
	if d, _ := Rules[len(Rules)-1].Build([]byte(`{"studentId":"` + uuid.NewString() + `","kind":"late","status":"pending"}`)); !d.Skip {
		t.Error("a pending exception notifies nobody")
	}
}

func TestAudienceReaches(t *testing.T) {
	fac, dept, prog := uuid.New(), uuid.New(), uuid.New()
	p := Placement{FacultyID: fac, DepartmentID: dept, ProgrammeID: prog, Level: 200}
	other := uuid.New()
	l200, l300 := 200, 300
	for _, c := range []struct {
		a    Audience
		want bool
	}{
		{Audience{Type: AudienceInstitution}, true},
		{Audience{Type: AudienceFaculty, ID: &fac}, true},
		{Audience{Type: AudienceFaculty, ID: &other}, false},
		{Audience{Type: AudienceDepartment, ID: &dept, Level: &l200}, true},
		{Audience{Type: AudienceDepartment, ID: &dept, Level: &l300}, false},
		{Audience{Type: AudienceProgramme, ID: &prog}, true},
		{Audience{Type: AudienceProgramme, ID: &dept}, false},
	} {
		if got := c.a.Reaches(p); got != c.want {
			t.Errorf("%+v: got %v", c.a, got)
		}
	}
}

func TestNewAnnouncement(t *testing.T) {
	now := time.Now()
	fac := uuid.New()
	ok := AnnouncementInput{Audience: Audience{Type: AudienceFaculty, ID: &fac}, TitleEN: "Exams", BodyEN: "Exams start Monday."}
	if _, err := NewAnnouncement(uuid.New(), uuid.New(), "", ok, now); err != nil {
		t.Fatal(err)
	}
	bad := map[string]AnnouncementInput{
		"no language":            {Audience: Audience{Type: AudienceInstitution}},
		"title without body":     {Audience: Audience{Type: AudienceInstitution}, TitleFR: "Examens"},
		"faculty without id":     {Audience: Audience{Type: AudienceFaculty}, TitleEN: "a", BodyEN: "b"},
		"institution with an id": {Audience: Audience{Type: AudienceInstitution, ID: &fac}, TitleEN: "a", BodyEN: "b"},
		"odd level":              {Audience: Audience{Type: AudienceInstitution, Level: func() *int { n := 250; return &n }()}, TitleEN: "a", BodyEN: "b"},
		"unknown audience":       {Audience: Audience{Type: "hall"}, TitleEN: "a", BodyEN: "b"},
		"title over 120":         {Audience: Audience{Type: AudienceInstitution}, TitleEN: strings.Repeat("x", 121), BodyEN: "b"},
	}
	for name, in := range bad {
		if _, err := NewAnnouncement(uuid.New(), uuid.New(), "", in, now); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	a, _ := NewAnnouncement(uuid.New(), uuid.New(), "", AnnouncementInput{Audience: Audience{Type: AudienceInstitution},
		TitleFR: "Examens", BodyFR: "Lundi."}, now)
	if title, _ := a.Text("en"); title != "Examens" {
		t.Errorf("English reader of a French-only announcement: %q", title)
	}
	if err := a.Retract(now); err != nil || a.Retract(now) == nil {
		t.Error("retract once")
	}
}
