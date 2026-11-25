package applicant

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"unisys/internal/lifecycle/admission"
	"unisys/internal/platform/actor"
	"unisys/web"
	"unisys/web/dash"
)

// AP-01 · Admissions home (Paper P0): the school's open intakes, their programmes, fees, key
// dates, how to apply and the documents to have ready. Signed in, the applicant's own
// applications come first ("Signed in · resume").

type programmeRow struct {
	Name, Code  string
	Places      string
	Route       string
	Requirement string
	ExamOn      string
}

type docRow struct {
	Label    string
	Required bool
}

type dateRow struct {
	Label, Date string
	Soon        string // "30 days left" on the closing day
}

// intakeCard is one open intake as the public sees it.
type intakeCard struct {
	ID, Name, Code     string
	Closes             string
	DaysLeft           string
	FormFee, AcceptFee string
	FreeForm           bool
	MaxChoices         string
	Programmes         []programmeRow
	Documents          []docRow
	Dates              []dateRow
	Applied            string // signed in: the application already started for it
	CanStart           bool   // signed in, not applied yet
}

// appCard is one of the signed-in applicant's applications.
type appCard struct {
	Href, Number, Programme, Intake string
	Status                          statusLabel
	Done, Of                        int // draft: steps done of the four before review
	Next                            string
}

type landingPage struct {
	Frame   frameData
	Intakes []intakeCard
	Mine    []appCard
}

func (h *handlers) today(r *http.Request) time.Time {
	return dash.Today(dash.Now(r.Context(), h.d.Clock))
}

func (h *handlers) loc(r *http.Request) *time.Location {
	return dash.Now(r.Context(), h.d.Clock).Location()
}

func cardOf(v web.View, in admission.IntakeView, today time.Time) intakeCard {
	c := intakeCard{ID: in.ID.String(), Name: intakeName(v, in.Intake), Code: in.Code, Closes: day(v, in.ClosesOn),
		FormFee: xaf(v, in.FormFee), AcceptFee: xaf(v, in.AcceptanceFee), FreeForm: in.FormFee.IsZero(),
		MaxChoices: strconv.Itoa(in.MaxChoices)}
	left := dash.DaysLeft(today, in.ClosesOn)
	c.DaysLeft = count(v, "web.apply.days_left", max(left, 0))
	for _, p := range in.Programmes {
		name, code := programmeName(v, in, p.ProgrammeID)
		row := programmeRow{Name: name, Code: code, Places: count(v, "web.apply.places", p.Places),
			Route: v.T("web.apply.route." + string(p.Route)), Requirement: pick(v, p.RequirementEN, p.RequirementFR)}
		if p.ExamOn != nil {
			row.ExamOn = day(v, *p.ExamOn)
		}
		c.Programmes = append(c.Programmes, row)
	}
	for _, d := range in.Documents {
		c.Documents = append(c.Documents, docRow{Label: pick(v, d.LabelEN, d.LabelFR), Required: d.Required})
	}
	c.Dates = []dateRow{
		{Label: v.T("web.apply.dates.opens"), Date: day(v, in.OpensOn)},
		{Label: v.T("web.apply.dates.closes"), Date: day(v, in.ClosesOn), Soon: c.DaysLeft},
		{Label: v.T("web.apply.dates.decisions"), Date: day(v, in.LettersBy)},
		{Label: v.T("web.apply.dates.accept_by"), Date: day(v, in.AcceptBy)},
	}
	return c
}

func (h *handlers) landing(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.apply.landing.title")
	var p landingPage
	mine := map[uuid.UUID]string{}
	if _, ok := actor.From(ctx); ok {
		c, ok := h.caller(w, r)
		if !ok {
			return
		}
		p.Frame = c.frame
		apps, err := h.d.Admissions.MyApplications(ctx)
		if err != nil {
			h.problem(w, r, p.Frame, err)
			return
		}
		for _, a := range apps {
			p.Mine = append(p.Mine, h.appCard(v, r, a))
			mine[a.IntakeID] = "/apply/applications/" + a.ID.String()
		}
	}
	list, err := h.d.Admissions.OpenIntakes(ctx)
	if err != nil {
		h.problem(w, r, p.Frame, err)
		return
	}
	today := h.today(r)
	for _, in := range list {
		c := cardOf(v, in, today)
		c.Applied = mine[in.ID]
		c.CanStart = p.Frame.SignedIn && c.Applied == ""
		p.Intakes = append(p.Intakes, c)
	}
	web.Render(w, r, http.StatusOK, v, landingView(v, p))
}

func (h *handlers) appCard(v web.View, r *http.Request, a admission.MyApplication) appCard {
	c := appCard{Href: "/apply/applications/" + a.ID.String(), Number: a.Number, Intake: intakeName(v, a.Intake.Intake),
		Status: h.statusOf(v, r, a), Of: 4}
	if len(a.Choices) > 0 {
		c.Programme, _ = programmeName(v, a.Intake, a.Choices[0])
	}
	if a.Status == admission.StatusDraft {
		steps := draftSteps(a)
		for _, s := range steps[:4] {
			if s.done {
				c.Done++
			}
		}
		for _, s := range steps {
			if !s.done {
				c.Next = s.href(a.ID)
				break
			}
		}
	}
	return c
}

// start opens a draft for an intake; one already there is opened instead.
func (h *handlers) start(w http.ResponseWriter, r *http.Request, c caller) {
	id, ok := idParam(r, "intake")
	if !ok {
		web.NotFound(w, r)
		return
	}
	m, err := h.d.Admissions.StartApplication(r.Context(), id)
	if errors.Is(err, admission.ErrAlreadyApplied) {
		apps, lerr := h.d.Admissions.MyApplications(r.Context())
		if lerr == nil {
			for _, a := range apps {
				if a.IntakeID == id {
					redirect(w, r, "/apply/applications/"+a.ID.String())
					return
				}
			}
		}
	}
	if err != nil {
		h.problem(w, r, c.frame, err)
		return
	}
	redirect(w, r, "/apply/applications/"+m.ID.String()+"/personal")
}
