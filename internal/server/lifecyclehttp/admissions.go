package lifecyclehttp

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/lifecycle/admission"
	"unisys/internal/platform/i18n"
	"unisys/internal/platform/money"
)

// ---------- wire types ----------

type IntakeProgrammeWire struct {
	ProgrammeID   string  `json:"programmeId" format:"uuid"`
	Code          string  `json:"code,omitempty"`
	Name          string  `json:"name,omitempty" doc:"In the caller's language"`
	FacultyID     string  `json:"facultyId,omitempty" format:"uuid"`
	Places        int     `json:"places" minimum:"1"`
	Route         string  `json:"route" enum:"on_file,concours,on_file_interview"`
	RequirementEN string  `json:"requirementEn,omitempty" maxLength:"500"`
	RequirementFR string  `json:"requirementFr,omitempty" maxLength:"500"`
	ExamOn        *string `json:"examOn,omitempty" format:"date"`
}

type DocumentSpecWire struct {
	Key      string `json:"key" pattern:"^[a-z][a-z0-9_]{0,39}$" example:"birth_certificate"`
	LabelEN  string `json:"labelEn" minLength:"1" maxLength:"120"`
	LabelFR  string `json:"labelFr" minLength:"1" maxLength:"120"`
	Required bool   `json:"required"`
}

type IntakeWire struct {
	ID             string                `json:"id" format:"uuid"`
	Code           string                `json:"code" example:"INT-2627-MAIN"`
	NameEN         string                `json:"nameEn"`
	NameFR         string                `json:"nameFr"`
	AcademicYearID string                `json:"academicYearId" format:"uuid"`
	OpensOn        string                `json:"opensOn" format:"date"`
	ClosesOn       string                `json:"closesOn" format:"date"`
	ListDueOn      string                `json:"listDueOn" format:"date"`
	LettersBy      string                `json:"lettersBy" format:"date"`
	AcceptBy       string                `json:"acceptBy" format:"date"`
	WaitlistHours  int                   `json:"waitlistHours"`
	MaxChoices     int                   `json:"maxChoices"`
	FormFee        int64                 `json:"formFee" doc:"XAF"`
	AcceptanceFee  int64                 `json:"acceptanceFee" doc:"XAF"`
	Status         string                `json:"status" enum:"draft,open,closed,archived"`
	Programmes     []IntakeProgrammeWire `json:"programmes"`
	Documents      []DocumentSpecWire    `json:"documents"`
	Version        int                   `json:"version"`
}

type IntakeBody struct {
	Code           string `json:"code" pattern:"^[A-Za-z0-9][A-Za-z0-9-]{1,39}$"`
	NameEN         string `json:"nameEn" minLength:"1" maxLength:"120"`
	NameFR         string `json:"nameFr" minLength:"1" maxLength:"120"`
	AcademicYearID string `json:"academicYearId" format:"uuid"`
	OpensOn        string `json:"opensOn" format:"date"`
	ClosesOn       string `json:"closesOn" format:"date"`
	ListDueOn      string `json:"listDueOn" format:"date"`
	LettersBy      string `json:"lettersBy" format:"date"`
	AcceptBy       string `json:"acceptBy" format:"date"`
	WaitlistHours  int    `json:"waitlistHours,omitempty" minimum:"0" maximum:"720" doc:"Default 72"`
	MaxChoices     int    `json:"maxChoices,omitempty" minimum:"0" maximum:"3" doc:"Default 3"`
	FormFee        int64  `json:"formFee" minimum:"0" doc:"XAF; 0: no form fee"`
	AcceptanceFee  int64  `json:"acceptanceFee" minimum:"0" doc:"XAF"`
}

func day(s string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return t, huma.Error422UnprocessableEntity("date")
	}
	return t, nil
}

func (b IntakeBody) input() (admission.IntakeInput, error) {
	var ds [5]time.Time
	for n, s := range []string{b.OpensOn, b.ClosesOn, b.ListDueOn, b.LettersBy, b.AcceptBy} {
		t, err := day(s)
		if err != nil {
			return admission.IntakeInput{}, err
		}
		ds[n] = t
	}
	return admission.IntakeInput{Code: b.Code, NameEN: b.NameEN, NameFR: b.NameFR, AcademicYearID: must(b.AcademicYearID), OpensOn: ds[0],
		ClosesOn: ds[1], ListDueOn: ds[2], LettersBy: ds[3], AcceptBy: ds[4], WaitlistHours: b.WaitlistHours, MaxChoices: b.MaxChoices,
		FormFee: money.XAF(b.FormFee), AcceptanceFee: money.XAF(b.AcceptanceFee)}, nil
}

type ExamWire struct {
	Kind     string        `json:"kind" enum:"gce,bac,other"`
	Series   string        `json:"series,omitempty" maxLength:"40"`
	Session  string        `json:"session,omitempty" maxLength:"20"`
	Centre   string        `json:"centre,omitempty" maxLength:"100"`
	Subjects []SubjectWire `json:"subjects" maxItems:"20"`
	Average  *float64      `json:"average,omitempty" minimum:"0" maximum:"100"`
}

type SubjectWire struct {
	Name  string `json:"name" minLength:"1" maxLength:"80"`
	Grade string `json:"grade" maxLength:"10"`
}

type PersonalWire struct {
	FamilyName   string  `json:"familyName" maxLength:"100"`
	GivenNames   string  `json:"givenNames" maxLength:"100"`
	DateOfBirth  *string `json:"dateOfBirth,omitempty" format:"date"`
	PlaceOfBirth string  `json:"placeOfBirth,omitempty" maxLength:"100"`
	Sex          string  `json:"sex,omitempty" enum:"female,male,"`
	Nationality  string  `json:"nationality,omitempty" maxLength:"60"`
	Email        string  `json:"email,omitempty" maxLength:"254"`
	Phone        string  `json:"phone,omitempty" maxLength:"20"`
}

type AppDocumentWire struct {
	Key        string     `json:"key"`
	FileID     string     `json:"fileId" format:"uuid"`
	Status     string     `json:"status" enum:"uploaded,verified,rejected"`
	Reason     string     `json:"reason,omitempty" doc:"Why it was rejected"`
	Deadline   *time.Time `json:"deadline,omitempty" doc:"A clearer copy is due by then"`
	ReviewedAt *time.Time `json:"reviewedAt,omitempty"`
	UploadedAt time.Time  `json:"uploadedAt"`
}

type ApplicationWire struct {
	ID                  string            `json:"id" format:"uuid"`
	IntakeID            string            `json:"intakeId" format:"uuid"`
	Number              string            `json:"number" example:"APP-2026-04187"`
	PersonID            string            `json:"personId" format:"uuid"`
	Status              string            `json:"status" enum:"draft,submitted,in_vetting,needs_info,shortlisted,waitlisted,not_admitted,admitted,withdrawn"`
	Personal            PersonalWire      `json:"personal"`
	Exam                *ExamWire         `json:"exam,omitempty"`
	Choices             []string          `json:"choices" doc:"Programme ids, 1st choice first"`
	Route               string            `json:"route,omitempty"`
	Documents           []AppDocumentWire `json:"documents"`
	Score               *float64          `json:"score,omitempty"`
	ScoreNote           string            `json:"scoreNote,omitempty"`
	Flagged             bool              `json:"flagged"`
	FlagReason          string            `json:"flagReason,omitempty"`
	FeeRef              string            `json:"feeRef,omitempty"`
	FeePaidOn           *string           `json:"feePaidOn,omitempty" format:"date"`
	DecisionProgrammeID *string           `json:"decisionProgrammeId,omitempty" format:"uuid"`
	DecisionReason      string            `json:"decisionReason,omitempty"`
	DecidedAt           *time.Time        `json:"decidedAt,omitempty"`
	InfoDeadline        *time.Time        `json:"infoDeadline,omitempty"`
	LetterSentAt        *time.Time        `json:"letterSentAt,omitempty"`
	SubmittedAt         *time.Time        `json:"submittedAt,omitempty"`
	Version             int               `json:"version"`
	UpdatedAt           time.Time         `json:"updatedAt"`
}

type OfferWire struct {
	ID            string     `json:"id" format:"uuid"`
	ApplicationID string     `json:"applicationId" format:"uuid"`
	ProgrammeID   string     `json:"programmeId" format:"uuid"`
	Kind          string     `json:"kind" enum:"list,waitlist"`
	Status        string     `json:"status" enum:"made,accepted,declined,lapsed,paid"`
	Deadline      time.Time  `json:"deadline"`
	RespondedAt   *time.Time `json:"respondedAt,omitempty"`
	FeeRef        string     `json:"feeRef,omitempty"`
	PaidOn        *string    `json:"paidOn,omitempty" format:"date"`
	Version       int        `json:"version"`
}

type ApplicationFileWire struct {
	ApplicationWire
	Intake IntakeWire  `json:"intake"`
	Offers []OfferWire `json:"offers"`
}

type ProgrammeLineWire struct {
	ProgrammeID    string   `json:"programmeId" format:"uuid"`
	Places         int      `json:"places"`
	Admit          int      `json:"admit"`
	Waitlist       int      `json:"waitlist"`
	LowestAdmitted *float64 `json:"lowestAdmitted,omitempty"`
}

type AdmissionListWire struct {
	FacultyID      string              `json:"facultyId" format:"uuid"`
	ListID         *string             `json:"listId,omitempty" format:"uuid" doc:"Absent until first sent"`
	Status         string              `json:"status" enum:"draft,pending,returned,approved"`
	Round          int                 `json:"round,omitempty"`
	SentAt         *time.Time          `json:"sentAt,omitempty"`
	DecidedAt      *time.Time          `json:"decidedAt,omitempty"`
	Comment        string              `json:"comment,omitempty"`
	LettersSentAt  *time.Time          `json:"lettersSentAt,omitempty"`
	Places         int                 `json:"places"`
	Admit          int                 `json:"admit"`
	Waitlist       int                 `json:"waitlist"`
	NotAdmitted    int                 `json:"notAdmitted"`
	Open           int                 `json:"open" doc:"Still waiting on a decision: sending needs 0"`
	LowestAdmitted *float64            `json:"lowestAdmitted,omitempty"`
	Unfilled       int                 `json:"unfilled"`
	Programmes     []ProgrammeLineWire `json:"programmes"`
	Version        int                 `json:"version,omitempty"`
}

type ListDecisionWire struct {
	ID        string     `json:"id" format:"uuid"`
	FacultyID string     `json:"facultyId" format:"uuid"`
	Round     int        `json:"round"`
	Status    string     `json:"status" enum:"pending,returned,approved"`
	SentAt    time.Time  `json:"sentAt"`
	DecidedAt *time.Time `json:"decidedAt,omitempty"`
	Comment   string     `json:"comment,omitempty"`
	Version   int        `json:"version"`
}

type OfferBoardWire struct {
	ProgrammeID string `json:"programmeId" format:"uuid"`
	Places      int    `json:"places"`
	Offered     int    `json:"offered"`
	Accepted    int    `json:"accepted"`
	Paid        int    `json:"paid"`
	Declined    int    `json:"declined"`
	Lapsed      int    `json:"lapsed"`
	Free        int    `json:"free"`
	Waitlisted  int    `json:"waitlisted"`
}

// ---------- mapping ----------

func toIntake(ctx context.Context, v admission.IntakeView) IntakeWire {
	fr := i18n.LocaleFrom(ctx) == "fr"
	out := IntakeWire{ID: v.ID.String(), Code: v.Code, NameEN: v.NameEN, NameFR: v.NameFR, AcademicYearID: v.AcademicYearID.String(),
		OpensOn: v.OpensOn.Format(time.DateOnly), ClosesOn: v.ClosesOn.Format(time.DateOnly), ListDueOn: v.ListDueOn.Format(time.DateOnly),
		LettersBy: v.LettersBy.Format(time.DateOnly), AcceptBy: v.AcceptBy.Format(time.DateOnly), WaitlistHours: v.WaitlistHours,
		MaxChoices: v.MaxChoices, FormFee: int64(v.FormFee), AcceptanceFee: int64(v.AcceptanceFee), Status: string(v.Status),
		Programmes: []IntakeProgrammeWire{}, Documents: []DocumentSpecWire{}, Version: v.Version}
	for _, p := range v.Programmes {
		info := v.Info[p.ProgrammeID]
		name := info.NameEN
		if fr {
			name = info.NameFR
		}
		out.Programmes = append(out.Programmes, IntakeProgrammeWire{ProgrammeID: p.ProgrammeID.String(), Code: info.Code, Name: name,
			FacultyID: info.FacultyID.String(), Places: p.Places, Route: string(p.Route), RequirementEN: p.RequirementEN,
			RequirementFR: p.RequirementFR, ExamOn: dateStr(p.ExamOn)})
	}
	for _, d := range v.Documents {
		out.Documents = append(out.Documents, DocumentSpecWire(d))
	}
	return out
}

func toApplication(a admission.Application) ApplicationWire {
	out := ApplicationWire{ID: a.ID.String(), IntakeID: a.IntakeID.String(), Number: a.Number, PersonID: a.PersonID.String(), Status: string(a.Status),
		Personal: PersonalWire{FamilyName: a.FamilyName, GivenNames: a.GivenNames, DateOfBirth: dateStr(a.DateOfBirth), PlaceOfBirth: a.PlaceOfBirth,
			Sex: a.Sex, Nationality: a.Nationality, Email: a.Email, Phone: a.Phone},
		Choices: ids(a.Choices), Documents: []AppDocumentWire{}, Score: a.Score, ScoreNote: a.ScoreNote, Flagged: a.Flagged, FlagReason: a.FlagReason,
		FeeRef: a.FeeRef, FeePaidOn: dateStr(a.FeePaidOn), DecisionProgrammeID: idStr(a.DecisionProgrammeID), DecisionReason: a.DecisionReason,
		DecidedAt: a.DecidedAt, InfoDeadline: a.InfoDeadline, LetterSentAt: a.LetterSentAt, SubmittedAt: a.SubmittedAt, Version: a.Version,
		UpdatedAt: a.UpdatedAt}
	if a.Route != nil {
		out.Route = string(*a.Route)
	}
	if a.Exam != nil {
		e := ExamWire{Kind: a.Exam.Kind, Series: a.Exam.Series, Session: a.Exam.Session, Centre: a.Exam.Centre, Average: a.Exam.Average, Subjects: []SubjectWire{}}
		for _, s := range a.Exam.Subjects {
			e.Subjects = append(e.Subjects, SubjectWire(s))
		}
		out.Exam = &e
	}
	for _, d := range a.Documents {
		out.Documents = append(out.Documents, AppDocumentWire{Key: d.Key, FileID: d.FileID.String(), Status: string(d.Status), Reason: d.Reason,
			Deadline: d.Deadline, ReviewedAt: d.ReviewedAt, UploadedAt: d.UploadedAt})
	}
	return out
}

func toOffer(o admission.Offer) OfferWire {
	return OfferWire{ID: o.ID.String(), ApplicationID: o.ApplicationID.String(), ProgrammeID: o.ProgrammeID.String(), Kind: string(o.Kind),
		Status: string(o.Status), Deadline: o.Deadline, RespondedAt: o.RespondedAt, FeeRef: o.FeeRef, PaidOn: dateStr(o.PaidOn), Version: o.Version}
}

func toList(l admission.AdmissionList) ListDecisionWire {
	return ListDecisionWire{ID: l.ID.String(), FacultyID: l.FacultyID.String(), Round: l.Round, Status: string(l.Status), SentAt: l.SentAt,
		DecidedAt: l.DecidedAt, Comment: l.Comment, Version: l.Version}
}

func toFacultyList(fl admission.FacultyList) AdmissionListWire {
	out := AdmissionListWire{FacultyID: fl.FacultyID.String(), Status: string(fl.Status), Places: fl.Places, Admit: fl.Admit, Waitlist: fl.Waitlist,
		NotAdmitted: fl.NotAdmitted, Open: fl.Open, LowestAdmitted: fl.Lowest, Unfilled: fl.Unfilled, Programmes: []ProgrammeLineWire{}}
	if l := fl.List; l != nil {
		id := l.ID.String()
		out.ListID, out.Round, out.SentAt, out.DecidedAt, out.Comment, out.LettersSentAt, out.Version = &id, l.Round, &l.SentAt, l.DecidedAt,
			l.Comment, l.LettersSentAt, l.Version
	}
	for _, p := range fl.Programmes {
		out.Programmes = append(out.Programmes, ProgrammeLineWire{ProgrammeID: p.ProgrammeID.String(), Places: p.Places, Admit: p.Admit,
			Waitlist: p.Waitlist, LowestAdmitted: p.LowestAdmitted})
	}
	return out
}

// admOp fills in what every M05 operation shares: refused while Admissions is switched off.
func admOp(id, method, path, tag, summary string) huma.Operation {
	o := huma.Operation{OperationID: id, Method: method, Path: path, Tags: []string{tag}, Summary: summary,
		Metadata: map[string]any{"module": admission.Module},
		Errors:   []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity}}
	if method == http.MethodPost {
		o.DefaultStatus = http.StatusOK
	}
	return o
}

type (
	admVersion struct {
		Version int `json:"version" minimum:"1"`
	}
	admIDVersion struct {
		ID   string `path:"id" format:"uuid"`
		Body admVersion
	}
	admDocInput struct {
		ID   string `path:"id" format:"uuid"`
		Key  string `path:"key" maxLength:"40"`
		Body admVersion
	}
	admListInput struct {
		ID        string `path:"id" format:"uuid"`
		FacultyID string `path:"facultyId" format:"uuid"`
		Body      struct {
			Version int    `json:"version" minimum:"1"`
			Comment string `json:"comment,omitempty" maxLength:"1000" doc:"Required to return"`
		}
	}
	admFeeBody struct {
		Version   int    `json:"version" minimum:"1"`
		Reference string `json:"reference" minLength:"1" maxLength:"60" doc:"Receipt or transaction reference"`
		PaidOn    string `json:"paidOn" format:"date"`
	}
	admBoardOutput struct {
		Body struct {
			Board  []OfferBoardWire `json:"board"`
			Offers []OfferWire      `json:"offers"`
		}
	}
	admLettersOutput struct {
		Body struct {
			Offers      []OfferWire `json:"offers"`
			Waitlisted  int         `json:"waitlisted"`
			NotAdmitted int         `json:"notAdmitted"`
		}
	}
	admBulkItem struct {
		ID          string           `json:"id" format:"uuid"`
		Application *ApplicationWire `json:"application,omitempty"`
		Problem     string           `json:"problem,omitempty"`
		Message     string           `json:"message,omitempty"`
	}
	admScoreImportInput struct {
		ID      string `path:"id" format:"uuid"`
		DryRun  bool   `query:"dryRun" default:"false" doc:"Check every row and report, without saving anything"`
		RawBody huma.MultipartFormFiles[struct {
			File huma.FormFile `form:"file" required:"true" contentType:"text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet,application/octet-stream"`
		}]
	}
)

// ---------- operations ----------

// RegisterAdmissions adds the M05 operations to api (LLD M05 §7).
func RegisterAdmissions(api huma.API, s *admission.Service) {
	registerIntakes(api, s)
	registerVetting(api, s)
	registerListsAndOffers(api, s)
	registerApplicant(api, s)
}

func registerIntakes(api huma.API, s *admission.Service) {
	intake := func(ctx context.Context, v admission.IntakeView, err error) (*one[IntakeWire], error) {
		if err != nil {
			return nil, err
		}
		return &one[IntakeWire]{Body: toIntake(ctx, v)}, nil
	}
	huma.Register(api, admOp("listIntakes", http.MethodGet, "/v1/admissions/intakes", tagIntakes, "Intakes, newest first"),
		func(ctx context.Context, in *struct {
			Status string `query:"status" enum:"draft,open,closed,archived,"`
		}) (*items[IntakeWire], error) {
			var st *admission.IntakeStatus
			if in.Status != "" {
				x := admission.IntakeStatus(in.Status)
				st = &x
			}
			v, err := s.ListIntakes(ctx, st)
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, func(x admission.IntakeView) IntakeWire { return toIntake(ctx, x) }), ""), nil
		})
	create := admOp("createIntake", http.MethodPost, "/v1/admissions/intakes", tagIntakes, "Start a draft intake")
	create.DefaultStatus = http.StatusCreated
	huma.Register(api, create, func(ctx context.Context, in *struct{ Body IntakeBody }) (*one[IntakeWire], error) {
		b, err := in.Body.input()
		if err != nil {
			return nil, err
		}
		v, err := s.CreateIntake(ctx, b)
		return intake(ctx, v, err)
	})
	huma.Register(api, admOp("getIntake", http.MethodGet, "/v1/admissions/intakes/{id}", tagIntakes, "One intake"),
		func(ctx context.Context, in *idInput) (*one[IntakeWire], error) {
			v, err := s.GetIntake(ctx, must(in.ID))
			return intake(ctx, v, err)
		})
	huma.Register(api, admOp("updateIntake", http.MethodPatch, "/v1/admissions/intakes/{id}", tagIntakes,
		"Change an intake: everything while draft, only later dates once open"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body struct {
				IntakeBody
				Version int `json:"version" minimum:"1"`
			}
		}) (*one[IntakeWire], error) {
			b, err := in.Body.input()
			if err != nil {
				return nil, err
			}
			v, err := s.UpdateIntake(ctx, must(in.ID), in.Body.Version, b)
			return intake(ctx, v, err)
		})
	huma.Register(api, admOp("setIntakeProgrammes", http.MethodPut, "/v1/admissions/intakes/{id}/programmes", tagIntakes,
		"Replace a draft's programmes, places and routes"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body struct {
				Version    int                   `json:"version" minimum:"1"`
				Programmes []IntakeProgrammeWire `json:"programmes" maxItems:"200"`
			}
		}) (*one[IntakeWire], error) {
			ps := make([]admission.IntakeProgramme, 0, len(in.Body.Programmes))
			for _, p := range in.Body.Programmes {
				exam, err := optDate(p.ExamOn)
				if err != nil {
					return nil, err
				}
				ps = append(ps, admission.IntakeProgramme{ProgrammeID: must(p.ProgrammeID), Places: p.Places, Route: admission.Route(p.Route),
					RequirementEN: p.RequirementEN, RequirementFR: p.RequirementFR, ExamOn: exam})
			}
			v, err := s.SetProgrammes(ctx, must(in.ID), in.Body.Version, ps)
			return intake(ctx, v, err)
		})
	huma.Register(api, admOp("setIntakeDocuments", http.MethodPut, "/v1/admissions/intakes/{id}/documents", tagIntakes,
		"Replace the documents a draft asks applicants for"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body struct {
				Version   int                `json:"version" minimum:"1"`
				Documents []DocumentSpecWire `json:"documents" maxItems:"20"`
			}
		}) (*one[IntakeWire], error) {
			ds := make([]admission.DocumentSpec, 0, len(in.Body.Documents))
			for _, d := range in.Body.Documents {
				ds = append(ds, admission.DocumentSpec(d))
			}
			v, err := s.SetDocuments(ctx, must(in.ID), in.Body.Version, ds)
			return intake(ctx, v, err)
		})
	for _, t := range []struct {
		id, path, summary string
		fn                func(context.Context, uuid.UUID, int) (admission.IntakeView, error)
	}{
		{"openIntake", "open", "Start taking applications: needs a programme, dates in order and fees set", s.OpenIntake},
		{"closeIntake", "close", "Stop taking applications (the job does it the day after the closing day)", s.CloseIntake},
		{"archiveIntake", "archive", "End a closed intake: whoever is still waitlisted is not admitted", s.ArchiveIntake},
	} {
		huma.Register(api, admOp(t.id, http.MethodPost, "/v1/admissions/intakes/{id}/"+t.path, tagIntakes, t.summary),
			func(ctx context.Context, in *admIDVersion) (*one[IntakeWire], error) {
				v, err := t.fn(ctx, must(in.ID), in.Body.Version)
				return intake(ctx, v, err)
			})
	}
	del := admOp("deleteIntake", http.MethodDelete, "/v1/admissions/intakes/{id}", tagIntakes, "Discard a draft intake")
	del.DefaultStatus = http.StatusNoContent
	huma.Register(api, del, func(ctx context.Context, in *struct {
		ID      string `path:"id" format:"uuid"`
		Version int    `query:"version" minimum:"1"`
	}) (*noContent, error) {
		return &noContent{}, s.DeleteIntake(ctx, must(in.ID), in.Version)
	})
}

func registerVetting(api huma.API, s *admission.Service) {
	app := func(v admission.Application, err error) (*one[ApplicationWire], error) {
		return single(v, err, toApplication)
	}
	huma.Register(api, admOp("applicationQueue", http.MethodGet, "/v1/admissions/intakes/{id}/applications", tagApplications,
		"The review queue: an intake's applications past draft, as far as the caller reads them"),
		func(ctx context.Context, in *struct {
			ID          string   `path:"id" format:"uuid"`
			Status      []string `query:"status" doc:"Any of submitted, in_vetting, needs_info, shortlisted, waitlisted, not_admitted, admitted, withdrawn"`
			ProgrammeID string   `query:"programmeId"`
			Route       string   `query:"route" enum:"on_file,concours,on_file_interview,"`
			MinScore    string   `query:"minScore" pattern:"^[0-9]{1,3}(\\.[0-9]{1,2})?$" doc:"Score at least this"`
			FeePaid     string   `query:"feePaid" enum:"true,false,"`
			Flagged     string   `query:"flagged" enum:"true,false,"`
			Q           string   `query:"q" maxLength:"100" doc:"Application number prefix, or part of the name"`
			After       string   `query:"after"`
			Limit       int      `query:"limit" minimum:"1" maximum:"200" default:"50"`
		}) (*items[ApplicationWire], error) {
			f := admission.QueueFilter{IntakeID: must(in.ID), ProgrammeID: optID(&in.ProgrammeID), Query: in.Q, After: in.After,
				FeePaid: optBool(in.FeePaid), Flagged: optBool(in.Flagged)}
			if in.MinScore != "" {
				v, err := strconv.ParseFloat(in.MinScore, 64)
				if err != nil {
					return nil, huma.Error422UnprocessableEntity("minScore")
				}
				f.MinScore = &v
			}
			for _, st := range in.Status {
				f.Statuses = append(f.Statuses, admission.Status(st))
			}
			if in.Route != "" {
				r := admission.Route(in.Route)
				f.Route = &r
			}
			v, next, err := s.Queue(ctx, f, in.Limit)
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, toApplication), next), nil
		})
	huma.Register(api, admOp("applicationCounts", http.MethodGet, "/v1/admissions/intakes/{id}/applications/counts", tagApplications,
		"How many applications the caller reads, per status (the queue's tabs)"),
		func(ctx context.Context, in *idInput) (*one[map[string]int], error) {
			v, err := s.QueueCounts(ctx, must(in.ID))
			if err != nil {
				return nil, err
			}
			out := map[string]int{}
			for k, n := range v {
				out[string(k)] = n
			}
			return &one[map[string]int]{Body: out}, nil
		})
	huma.Register(api, admOp("getApplication", http.MethodGet, "/v1/admissions/applications/{id}", tagApplications,
		"One application's record: overview, documents, payments and offers"),
		func(ctx context.Context, in *idInput) (*one[ApplicationFileWire], error) {
			v, err := s.GetFile(ctx, must(in.ID))
			if err != nil {
				return nil, err
			}
			return &one[ApplicationFileWire]{Body: ApplicationFileWire{ApplicationWire: toApplication(v.Application), Intake: toIntake(ctx, v.Intake),
				Offers: mapAll(v.Offers, toOffer)}}, nil
		})
	huma.Register(api, admOp("applicationDocumentURL", http.MethodGet, "/v1/admissions/applications/{id}/documents/{key}/url", tagApplications,
		"A short-lived link to one of an application's documents"),
		func(ctx context.Context, in *struct {
			ID  string `path:"id" format:"uuid"`
			Key string `path:"key" maxLength:"40"`
		}) (*one[fileURL], error) {
			url, until, err := s.DocumentURL(ctx, must(in.ID), in.Key)
			if err != nil {
				return nil, err
			}
			return &one[fileURL]{Body: fileURL{URL: url, ExpiresAt: until}}, nil
		})
	huma.Register(api, admOp("recordFormFee", http.MethodPost, "/v1/admissions/applications/{id}/fee", tagApplications,
		"Record the form fee as paid: a submitted application goes to vetting"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body admFeeBody
		}) (*one[ApplicationWire], error) {
			paid, err := day(in.Body.PaidOn)
			if err != nil {
				return nil, err
			}
			return app(s.RecordFormFee(ctx, must(in.ID), in.Body.Version, in.Body.Reference, paid))
		})
	huma.Register(api, admOp("verifyApplicationDocument", http.MethodPost, "/v1/admissions/applications/{id}/documents/{key}/verify", tagApplications,
		"Accept an uploaded document"),
		func(ctx context.Context, in *admDocInput) (*one[ApplicationWire], error) {
			return app(s.VerifyDocument(ctx, must(in.ID), in.Body.Version, in.Key))
		})
	huma.Register(api, admOp("rejectApplicationDocument", http.MethodPost, "/v1/admissions/applications/{id}/documents/{key}/reject", tagApplications,
		"Ask for a clearer copy by a deadline: the application needs info"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Key  string `path:"key" maxLength:"40"`
			Body struct {
				Version  int       `json:"version" minimum:"1"`
				Reason   string    `json:"reason" minLength:"1" maxLength:"500"`
				Deadline time.Time `json:"deadline"`
			}
		}) (*one[ApplicationWire], error) {
			return app(s.RejectDocument(ctx, must(in.ID), in.Body.Version, in.Key, in.Body.Reason, in.Body.Deadline))
		})
	huma.Register(api, admOp("setApplicationScore", http.MethodPost, "/v1/admissions/applications/{id}/score", tagApplications,
		"Record the selection score (0 to 100)"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body struct {
				Version int     `json:"version" minimum:"1"`
				Score   float64 `json:"score" minimum:"0" maximum:"100"`
				Note    string  `json:"note,omitempty" maxLength:"500"`
			}
		}) (*one[ApplicationWire], error) {
			return app(s.SetScore(ctx, must(in.ID), in.Body.Version, in.Body.Score, in.Body.Note))
		})
	huma.Register(api, admOp("flagApplication", http.MethodPost, "/v1/admissions/applications/{id}/flag", tagApplications,
		"Flag an application for a second look, or clear the flag"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body struct {
				Version int    `json:"version" minimum:"1"`
				Flagged bool   `json:"flagged"`
				Reason  string `json:"reason,omitempty" maxLength:"500" doc:"Required to flag"`
			}
		}) (*one[ApplicationWire], error) {
			if !in.Body.Flagged {
				return app(s.Unflag(ctx, must(in.ID), in.Body.Version))
			}
			return app(s.Flag(ctx, must(in.ID), in.Body.Version, in.Body.Reason))
		})
	huma.Register(api, admOp("decideApplication", http.MethodPost, "/v1/admissions/applications/{id}/decision", tagApplications,
		"Shortlist or waitlist for a programme, or don't admit (with a reason)"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body decisionBody
		}) (*one[ApplicationWire], error) {
			return app(s.Decide(ctx, must(in.ID), in.Body.Version, in.Body.decision()))
		})
	huma.Register(api, admOp("decideApplications", http.MethodPost, "/v1/admissions/decisions", tagApplications,
		"One decision for many applications; each is decided on its own"),
		func(ctx context.Context, in *struct {
			Body struct {
				decisionBody
				Items []struct {
					ID      string `json:"id" format:"uuid"`
					Version int    `json:"version" minimum:"1"`
				} `json:"items" minItems:"1" maxItems:"200"`
			}
		}) (*items[admBulkItem], error) {
			refs := make([]admission.Ref, 0, len(in.Body.Items))
			for _, it := range in.Body.Items {
				refs = append(refs, admission.Ref{ID: must(it.ID), Version: it.Version})
			}
			v, err := s.DecideMany(ctx, refs, in.Body.decision())
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, func(b admission.BulkItem) admBulkItem {
				code, msg := problem(ctx, b.Err)
				out := admBulkItem{ID: b.ID.String(), Problem: code, Message: msg}
				if b.Application != nil {
					w := toApplication(*b.Application)
					out.Application = &w
				}
				return out
			}), ""), nil
		})
	huma.Register(api, admOp("reopenApplication", http.MethodPost, "/v1/admissions/applications/{id}/reopen", tagApplications,
		"Undo a decision before the faculty's list is sent"),
		func(ctx context.Context, in *admIDVersion) (*one[ApplicationWire], error) {
			return app(s.Reopen(ctx, must(in.ID), in.Body.Version))
		})
	imp := admOp("importScores", http.MethodPost, "/v1/admissions/intakes/{id}/scores/import", tagApplications,
		"Set scores from a spreadsheet (application_number, score, note): all rows or none")
	imp.MaxBodyBytes = importMaxBody
	huma.Register(api, imp, func(ctx context.Context, in *admScoreImportInput) (*importOutput, error) {
		f := in.RawBody.Data().File
		defer func() { _ = f.Close() }()
		rep, err := s.ImportScores(ctx, must(in.ID), f.Filename, f, in.DryRun)
		if err != nil {
			return nil, err
		}
		out, err := importResult(ctx, rep, 0, in.DryRun, false)
		if err == nil && !in.DryRun {
			out.Status = http.StatusOK
		}
		return out, err
	})
	huma.Register(api, admOp("scoresTemplate", http.MethodGet, "/v1/admissions/intakes/{id}/scores/import/template", tagApplications,
		"The score file's CSV template"),
		func(context.Context, *idInput) (*templateOutput, error) {
			return csvTemplate("scores.csv", admission.ScoreColumns, []string{"APP-2026-00001", "14.50", "written test"}), nil
		})
}

type decisionBody struct {
	Version     int     `json:"version,omitempty" minimum:"0" doc:"Single decision: the version read"`
	Outcome     string  `json:"outcome" enum:"shortlist,waitlist,not_admit"`
	ProgrammeID *string `json:"programmeId,omitempty" format:"uuid" doc:"Shortlist or waitlist: one of the choices (default the 1st)"`
	Reason      string  `json:"reason,omitempty" maxLength:"500" doc:"Required to not admit"`
}

func (b decisionBody) decision() admission.Decision {
	return admission.Decision{Outcome: admission.Outcome(b.Outcome), ProgrammeID: optID(b.ProgrammeID), Reason: b.Reason}
}

// wrap maps a service result to its wire type: wrap(toOffer)(s.X(...)).
func wrap[A, B any](f func(A) B) func(A, error) (*one[B], error) {
	return func(v A, err error) (*one[B], error) { return single(v, err, f) }
}

func optBool(s string) *bool {
	switch s {
	case "true":
		v := true
		return &v
	case "false":
		v := false
		return &v
	}
	return nil
}

func registerListsAndOffers(api huma.API, s *admission.Service) {
	huma.Register(api, admOp("admissionLists", http.MethodGet, "/v1/admissions/intakes/{id}/lists", tagLists,
		"Each faculty's list: places, admitted, waitlist, not admitted, lowest admitted score, unfilled"),
		func(ctx context.Context, in *idInput) (*items[AdmissionListWire], error) {
			v, err := s.Lists(ctx, must(in.ID))
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, toFacultyList), ""), nil
		})
	huma.Register(api, admOp("sendAdmissionList", http.MethodPost, "/v1/admissions/intakes/{id}/lists/{facultyId}/send", tagLists,
		"Send a faculty's list to its Dean: every application with a choice in it must be decided"),
		func(ctx context.Context, in *struct {
			ID        string `path:"id" format:"uuid"`
			FacultyID string `path:"facultyId" format:"uuid"`
		}) (*one[ListDecisionWire], error) {
			return wrap(toList)(s.SendList(ctx, must(in.ID), must(in.FacultyID)))
		})
	huma.Register(api, admOp("approveAdmissionList", http.MethodPost, "/v1/admissions/intakes/{id}/lists/{facultyId}/approve", tagLists,
		"The Dean of the faculty approves its list (never whoever sent it)"),
		func(ctx context.Context, in *admListInput) (*one[ListDecisionWire], error) {
			return wrap(toList)(s.ApproveList(ctx, must(in.ID), must(in.FacultyID), in.Body.Version, in.Body.Comment))
		})
	huma.Register(api, admOp("returnAdmissionList", http.MethodPost, "/v1/admissions/intakes/{id}/lists/{facultyId}/return", tagLists,
		"The Dean sends the list back with a comment; the faculty's decisions reopen"),
		func(ctx context.Context, in *admListInput) (*one[ListDecisionWire], error) {
			return wrap(toList)(s.ReturnList(ctx, must(in.ID), must(in.FacultyID), in.Body.Version, in.Body.Comment))
		})
	huma.Register(api, admOp("sendLetters", http.MethodPost, "/v1/admissions/intakes/{id}/letters", tagOffers,
		"Send the letters of every approved list: offers for the admitted, letters for the waitlisted and those not admitted"),
		func(ctx context.Context, in *idInput) (*admLettersOutput, error) {
			v, err := s.SendLetters(ctx, must(in.ID))
			if err != nil {
				return nil, err
			}
			out := &admLettersOutput{}
			out.Body.Offers, out.Body.Waitlisted, out.Body.NotAdmitted = mapAll(v.Offers, toOffer), v.Waitlisted, v.NotAdmitted
			return out, nil
		})
	huma.Register(api, admOp("offerBoard", http.MethodGet, "/v1/admissions/intakes/{id}/offers", tagOffers,
		"Offers per programme (offered, accepted, paid, declined, lapsed, free places) and every offer"),
		func(ctx context.Context, in *idInput) (*admBoardOutput, error) {
			b, err := s.Board(ctx, must(in.ID))
			if err != nil {
				return nil, err
			}
			out := &admBoardOutput{}
			out.Body.Board = mapAll(b, func(x admission.Board) OfferBoardWire {
				return OfferBoardWire{ProgrammeID: x.ProgrammeID.String(), Places: x.Places, Offered: x.Offered, Accepted: x.Accepted, Paid: x.Paid,
					Declined: x.Declined, Lapsed: x.Lapsed, Free: x.Free, Waitlisted: x.Waitlisted}
			})
			out.Body.Offers = []OfferWire{}
			if offers, err := s.Offers(ctx, must(in.ID)); err == nil {
				out.Body.Offers = mapAll(offers, toOffer)
			}
			return out, nil
		})
	huma.Register(api, admOp("offerWaitlist", http.MethodPost, "/v1/admissions/intakes/{id}/waitlist-offers", tagOffers,
		"Offer a programme's free places to its waitlist, best ranked first"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body struct {
				ProgrammeID string `json:"programmeId" format:"uuid"`
				Count       int    `json:"count,omitempty" minimum:"0" maximum:"500" doc:"0: every free place"`
			}
		}) (*items[OfferWire], error) {
			v, err := s.OfferWaitlist(ctx, must(in.ID), must(in.Body.ProgrammeID), in.Body.Count)
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, toOffer), ""), nil
		})
	huma.Register(api, admOp("recordAcceptanceFee", http.MethodPost, "/v1/admissions/offers/{id}/acceptance-fee", tagOffers,
		"Record the acceptance fee of an accepted offer: the person goes to the matriculation ready list"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body admFeeBody
		}) (*one[OfferWire], error) {
			paid, err := day(in.Body.PaidOn)
			if err != nil {
				return nil, err
			}
			return wrap(toOffer)(s.RecordAcceptanceFee(ctx, must(in.ID), in.Body.Version, in.Body.Reference, paid))
		})
}
