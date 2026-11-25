package lifecyclehttp

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/lifecycle/admission"
)

// The applicant's side of M05: the public sign-up and open intakes, and /v1/me/... for the
// signed-in applicant (role applicant, scope self).

type ApplicantWire struct {
	PersonID    string  `json:"personId" format:"uuid"`
	UserID      string  `json:"userId" format:"uuid"`
	FamilyName  string  `json:"familyName"`
	GivenNames  string  `json:"givenNames"`
	DateOfBirth *string `json:"dateOfBirth,omitempty" format:"date"`
	Email       string  `json:"email"`
	Phone       string  `json:"phone,omitempty"`
	Locale      string  `json:"locale"`
	Version     int     `json:"version"`
}

type MyApplicationWire struct {
	ApplicationWire
	Intake  IntakeWire  `json:"intake"`
	Offers  []OfferWire `json:"offers"`
	Missing []string    `json:"missing" doc:"What still stops a draft being submitted: personal, choices, exam, document:<key>"`
}

func toApplicant(a admission.Applicant) ApplicantWire {
	return ApplicantWire{PersonID: a.PersonID.String(), UserID: a.UserID.String(), FamilyName: a.FamilyName, GivenNames: a.GivenNames,
		DateOfBirth: dateStr(a.DateOfBirth), Email: a.Email, Phone: a.Phone, Locale: a.Locale, Version: a.Version}
}

func toMyApplication(ctx context.Context, m admission.MyApplication) MyApplicationWire {
	out := MyApplicationWire{ApplicationWire: toApplication(m.Application), Intake: toIntake(ctx, m.Intake), Offers: mapAll(m.Offers, toOffer),
		Missing: m.Missing}
	if out.Missing == nil {
		out.Missing = []string{}
	}
	return out
}

// public marks an operation that needs no sign-in (internal/server/http.go mounts its path
// outside the auth middleware).
func public(o huma.Operation) huma.Operation {
	o.Security = []map[string][]string{}
	return o
}

// PublicAdmissionPaths are the M05 operations reached without signing in (method and path, as
// the router matches them).
var PublicAdmissionPaths = []string{"POST /v1/applicants", "GET /v1/admissions/open"}

func registerApplicant(api huma.API, s *admission.Service) {
	mine := func(ctx context.Context, m admission.MyApplication, err error) (*one[MyApplicationWire], error) {
		if err != nil {
			return nil, err
		}
		return &one[MyApplicationWire]{Body: toMyApplication(ctx, m)}, nil
	}

	signUp := public(admOp("signUp", http.MethodPost, "/v1/applicants", tagApplicants,
		"Sign up to apply: an account and an invite email to set a password (no sign-in needed)"))
	signUp.DefaultStatus = http.StatusCreated
	signUp.Errors = append(signUp.Errors, http.StatusBadGateway)
	huma.Register(api, signUp, func(ctx context.Context, in *struct {
		Body struct {
			FamilyName  string  `json:"familyName" minLength:"1" maxLength:"100"`
			GivenNames  string  `json:"givenNames" minLength:"1" maxLength:"100"`
			Email       string  `json:"email" format:"email" maxLength:"254"`
			Phone       string  `json:"phone,omitempty" maxLength:"20"`
			Locale      string  `json:"locale,omitempty" enum:"en,fr,"`
			DateOfBirth *string `json:"dateOfBirth,omitempty" format:"date"`
		}
	}) (*struct {
		Body struct {
			Applicant  ApplicantWire `json:"applicant"`
			InviteSent bool          `json:"inviteSent" doc:"False: the account exists but the email didn't go; ask the school to resend it"`
		}
	}, error) {
		dob, err := optDate(in.Body.DateOfBirth)
		if err != nil {
			return nil, err
		}
		v, err := s.SignUp(ctx, admission.SignUpInput{FamilyName: in.Body.FamilyName, GivenNames: in.Body.GivenNames, Email: in.Body.Email,
			Phone: in.Body.Phone, Locale: in.Body.Locale, DateOfBirth: dob})
		if err != nil {
			return nil, err
		}
		out := &struct {
			Body struct {
				Applicant  ApplicantWire `json:"applicant"`
				InviteSent bool          `json:"inviteSent" doc:"False: the account exists but the email didn't go; ask the school to resend it"`
			}
		}{}
		out.Body.Applicant, out.Body.InviteSent = toApplicant(v.Applicant), v.InviteSent
		return out, nil
	})
	huma.Register(api, public(admOp("openIntakes", http.MethodGet, "/v1/admissions/open", tagApplicants,
		"Intakes taking applications today: programmes, places, fees, dates and documents (no sign-in needed)")),
		func(ctx context.Context, _ *struct{}) (*items[IntakeWire], error) {
			v, err := s.OpenIntakes(ctx)
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, func(x admission.IntakeView) IntakeWire { return toIntake(ctx, x) }), ""), nil
		})

	huma.Register(api, admOp("myApplicant", http.MethodGet, "/v1/me/applicant", tagApplicants, "My applicant account"),
		func(ctx context.Context, _ *struct{}) (*one[ApplicantWire], error) {
			return wrap(toApplicant)(s.Me(ctx))
		})
	huma.Register(api, admOp("updateMyApplicant", http.MethodPatch, "/v1/me/applicant", tagApplicants,
		"Change my phone (the email is my sign-in)"),
		func(ctx context.Context, in *struct {
			Body struct {
				Version int    `json:"version" minimum:"1"`
				Phone   string `json:"phone" maxLength:"20"`
			}
		}) (*one[ApplicantWire], error) {
			return wrap(toApplicant)(s.UpdateContact(ctx, in.Body.Version, in.Body.Phone))
		})
	huma.Register(api, admOp("myApplications", http.MethodGet, "/v1/me/applications", tagApplicants,
		"My applications: status, letters and offers"),
		func(ctx context.Context, _ *struct{}) (*items[MyApplicationWire], error) {
			v, err := s.MyApplications(ctx)
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, func(m admission.MyApplication) MyApplicationWire { return toMyApplication(ctx, m) }), ""), nil
		})
	start := admOp("startApplication", http.MethodPost, "/v1/me/applications", tagApplicants,
		"Start an application to an intake taking applications (one per intake)")
	start.DefaultStatus = http.StatusCreated
	huma.Register(api, start, func(ctx context.Context, in *struct {
		Body struct {
			IntakeID string `json:"intakeId" format:"uuid"`
		}
	}) (*one[MyApplicationWire], error) {
		m, err := s.StartApplication(ctx, must(in.Body.IntakeID))
		return mine(ctx, m, err)
	})
	huma.Register(api, admOp("myApplication", http.MethodGet, "/v1/me/applications/{id}", tagApplicants, "One of my applications"),
		func(ctx context.Context, in *idInput) (*one[MyApplicationWire], error) {
			m, err := s.MyApplicationByID(ctx, must(in.ID))
			return mine(ctx, m, err)
		})
	huma.Register(api, admOp("updateMyApplication", http.MethodPatch, "/v1/me/applications/{id}", tagApplicants,
		"Change my draft: personal details, programme choices, exam results (absent: unchanged)"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body struct {
				Version  int           `json:"version" minimum:"1"`
				Personal *PersonalWire `json:"personal,omitempty"`
				Choices  []string      `json:"choices,omitempty" maxItems:"3" doc:"Programme ids, 1st choice first; all of one route family"`
				Exam     *ExamWire     `json:"exam,omitempty"`
			}
		}) (*one[MyApplicationWire], error) {
			var ch admission.Changes
			if p := in.Body.Personal; p != nil {
				dob, err := optDate(p.DateOfBirth)
				if err != nil {
					return nil, err
				}
				ch.Personal = &admission.Personal{FamilyName: p.FamilyName, GivenNames: p.GivenNames, DateOfBirth: dob, PlaceOfBirth: p.PlaceOfBirth,
					Sex: p.Sex, Nationality: p.Nationality, Email: p.Email, Phone: p.Phone}
			}
			if in.Body.Choices != nil {
				ch.Choices = parseIDs(in.Body.Choices)
			}
			if e := in.Body.Exam; e != nil {
				x := admission.ExamResults{Kind: e.Kind, Series: e.Series, Session: e.Session, Centre: e.Centre, Average: e.Average, Subjects: []admission.Subject{}}
				for _, sub := range e.Subjects {
					x.Subjects = append(x.Subjects, admission.Subject(sub))
				}
				ch.Exam = &x
			}
			m, err := s.UpdateMyApplication(ctx, must(in.ID), in.Body.Version, ch)
			return mine(ctx, m, err)
		})
	huma.Register(api, admOp("uploadMyDocument", http.MethodPut, "/v1/me/applications/{id}/documents/{key}", tagApplicants,
		"Attach a file I uploaded (POST /v1/files, then confirm) as one of the intake's documents"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Key  string `path:"key" maxLength:"40"`
			Body struct {
				Version int    `json:"version" minimum:"1"`
				FileID  string `json:"fileId" format:"uuid"`
			}
		}) (*one[MyApplicationWire], error) {
			m, err := s.UploadDocument(ctx, must(in.ID), in.Body.Version, in.Key, must(in.Body.FileID))
			return mine(ctx, m, err)
		})
	huma.Register(api, admOp("removeMyDocument", http.MethodDelete, "/v1/me/applications/{id}/documents/{key}", tagApplicants,
		"Take a document off my draft"),
		func(ctx context.Context, in *struct {
			ID      string `path:"id" format:"uuid"`
			Key     string `path:"key" maxLength:"40"`
			Version int    `query:"version" minimum:"1"`
		}) (*one[MyApplicationWire], error) {
			m, err := s.RemoveDocument(ctx, must(in.ID), in.Version, in.Key)
			return mine(ctx, m, err)
		})
	huma.Register(api, admOp("myDocumentURL", http.MethodGet, "/v1/me/applications/{id}/documents/{key}/url", tagApplicants,
		"A short-lived link to one of my documents"),
		func(ctx context.Context, in *struct {
			ID  string `path:"id" format:"uuid"`
			Key string `path:"key" maxLength:"40"`
		}) (*one[fileURL], error) {
			url, until, err := s.MyDocumentURL(ctx, must(in.ID), in.Key)
			if err != nil {
				return nil, err
			}
			return &one[fileURL]{Body: fileURL{URL: url, ExpiresAt: until}}, nil
		})
	for _, t := range []struct {
		id, path, summary string
		fn                func(context.Context, uuid.UUID, int) (admission.MyApplication, error)
	}{
		{"submitMyApplication", "submit", "Submit my complete draft while the intake takes applications", s.Submit},
		{"withdrawMyApplication", "withdraw", "Withdraw my application, before any decision", s.Withdraw},
	} {
		huma.Register(api, admOp(t.id, http.MethodPost, "/v1/me/applications/{id}/"+t.path, tagApplicants, t.summary),
			func(ctx context.Context, in *admIDVersion) (*one[MyApplicationWire], error) {
				m, err := t.fn(ctx, must(in.ID), in.Body.Version)
				return mine(ctx, m, err)
			})
	}
	for _, t := range []struct {
		id, path, summary string
		fn                func(context.Context, uuid.UUID, int) (admission.Offer, error)
	}{
		{"acceptMyOffer", "accept", "Accept my offer before its deadline", s.AcceptOffer},
		{"declineMyOffer", "decline", "Decline my offer: the place goes to the waitlist", s.DeclineOffer},
	} {
		huma.Register(api, admOp(t.id, http.MethodPost, "/v1/me/offers/{id}/"+t.path, tagApplicants, t.summary),
			func(ctx context.Context, in *admIDVersion) (*one[OfferWire], error) {
				return wrap(toOffer)(t.fn(ctx, must(in.ID), in.Body.Version))
			})
	}
}
