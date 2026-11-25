package admin

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/lifecycle/admission"
	"unisys/internal/platform/i18n"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Decision letters (Paper P3-12 "Decision letters · preview and send"), the offers board
// (P3b-27 "Offers overview") and the waitlist (P3-12 "Waitlist management"). The officer sends
// the letters of the approved lists, records the acceptance fee of an accepted offer (the
// person then goes to the matriculation ready list, M06) and offers released places to the
// waitlist, best ranked first.

// ---------- decision letters ----------

type admLettersPage struct {
	In          admIntake
	Lines       []admLetterLine // offers per programme
	Offers      int
	Waitlisted  int
	NotAdmitted int
	Ready       []string // faculties whose approved lists wait for letters
	Sent        []string // faculties whose letters went
	Waiting     []string // faculties not approved yet
	Kind        string   // offer, waitlist, not_admitted: the preview
	Kinds       []c.Tab
	Preview     []admLetterText // EN and FR
	CanSend     bool
	Confirm     bool
	Report      *admission.Letters
	Alert       string
}

type admLetterLine struct {
	Code, Name string
	Offers     int
}

type admLetterText struct {
	Lang, Title, Body, Extra string
}

func (h *handlers) decisionLetters(w http.ResponseWriter, r *http.Request) {
	h.renderLetters(w, r, http.StatusOK, nil, "")
}

func (h *handlers) renderLetters(w http.ResponseWriter, r *http.Request, status int, report *admission.Letters, alert string) {
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.letters.title")
	in, ok := h.loadIntake(w, r, v)
	if !ok {
		return
	}
	lists, err := h.d.Admissions.Lists(ctx, in.ID)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p := admLettersPage{In: in, Alert: alert, Report: report}
	ready, sent := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
	for _, fl := range lists {
		name := in.Faculties[fl.FacultyID]
		switch {
		case fl.Status == admission.ListApproved && fl.List.LettersSentAt == nil:
			ready[fl.FacultyID] = true
			p.Ready = append(p.Ready, name)
		case fl.Status == admission.ListApproved:
			sent[fl.FacultyID] = true
			p.Sent = append(p.Sent, name)
		default:
			p.Waiting = append(p.Waiting, name)
		}
	}
	apps, err := h.admApps(ctx, in.ID, admission.StatusShortlisted, admission.StatusWaitlisted, admission.StatusNotAdmitted)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	offers := map[uuid.UUID]int{}
	sample := map[string]admission.Application{}
	for _, a := range apps {
		if a.LetterSentAt != nil {
			continue
		}
		kind := ""
		switch a.Status {
		case admission.StatusShortlisted:
			if ready[in.FacultyOf[*a.DecisionProgrammeID]] {
				offers[*a.DecisionProgrammeID]++
				p.Offers++
				kind = "offer"
			}
		case admission.StatusWaitlisted:
			if ready[in.FacultyOf[*a.DecisionProgrammeID]] {
				p.Waitlisted++
				kind = "waitlist"
			}
		case admission.StatusNotAdmitted:
			all, any := true, false
			for _, f := range a.Touches(in.FacultyOf) {
				all = all && (ready[f] || sent[f])
				any = any || ready[f]
			}
			if all && any {
				p.NotAdmitted++
				kind = "not_admitted"
			}
		}
		if _, seen := sample[kind]; kind != "" && !seen {
			sample[kind] = a
		}
	}
	for id, n := range offers {
		code, name := in.programme(v, id)
		p.Lines = append(p.Lines, admLetterLine{Code: code, Name: name, Offers: n})
	}
	slices.SortFunc(p.Lines, func(a, b admLetterLine) int { return strings.Compare(a.Code, b.Code) })
	p.CanSend = len(p.Ready) > 0 && h.d.Admissions.CanManageOffers(ctx)
	q := r.URL.Query()
	p.Confirm = p.CanSend && q.Get("confirm") == "1" && report == nil
	if report == nil && q.Get("done") == "sent" {
		n := func(k string) int { x, _ := strconv.Atoi(q.Get(k)); return x }
		p.Report = &admission.Letters{Offers: make([]admission.Offer, n("offers")), Waitlisted: n("waitlisted"), NotAdmitted: n("not")}
	}
	p.Kind = q.Get("letter")
	if !slices.Contains([]string{"waitlist", "not_admitted"}, p.Kind) {
		p.Kind = "offer"
	}
	for _, k := range []struct {
		key string
		n   int
	}{{"offer", p.Offers}, {"waitlist", p.Waitlisted}, {"not_admitted", p.NotAdmitted}} {
		href := in.Href("letters")
		if k.key != "offer" {
			href += "?letter=" + k.key
		}
		p.Kinds = append(p.Kinds, c.Tab{Label: v.T("web.admissions.letters.kind." + k.key), Href: href, Count: web.Number(v, k.n), Active: p.Kind == k.key})
	}
	p.Preview = letterPreview(v, in, p.Kind, sample[p.Kind])
	web.Render(w, r, status, v, admLettersView(v, h.studentsShell(r, v, "admissions"), p))
}

// letterPreview is the in-app notice each applicant gets, in English and in French (each gets
// the language of their account), with what the letter adds for an offer.
func letterPreview(v web.View, in admIntake, kind string, a admission.Application) []admLetterText {
	key := map[string]string{"offer": "admission_admitted", "waitlist": "admission_waitlisted", "not_admitted": "admission_not_admitted"}[kind]
	number := a.Number
	if number == "" {
		number = "APP-" + strconv.Itoa(in.Year()) + "-00001"
	}
	var out []admLetterText
	for _, lang := range []string{"en", "fr"} {
		lv := v
		lv.Locale = lang
		t := admLetterText{Lang: strings.ToUpper(lang),
			Title: strings.ReplaceAll(i18n.T(lang, "notification."+key+".title"), "{number}", number),
			Body:  i18n.T(lang, "notification."+key+".body")}
		switch kind {
		case "offer":
			programme := "—"
			if a.DecisionProgrammeID != nil {
				_, programme = in.programme(lv, *a.DecisionProgrammeID)
			}
			t.Extra = strconvReplace(i18n.T(lang, "web.admissions.letters.preview.offer"), "{programme}", programme,
				"{date}", admDate(lv, in.AcceptBy), "{fee}", admXAF(lv, int64(in.AcceptanceFee)))
		case "waitlist":
			t.Extra = strconvReplace(i18n.T(lang, "web.admissions.letters.preview.waitlist"), "{hours}", strconv.Itoa(waitHours(in)))
		}
		out = append(out, t)
	}
	return out
}

func waitHours(in admIntake) int {
	if in.WaitlistHours > 0 {
		return in.WaitlistHours
	}
	return admission.DefaultWaitlistHours
}

// admXAF is an amount in XAF in the page's language: "50,000 XAF".
func admXAF(v web.View, n int64) string { return dash.Number(v, n) + " XAF" }

// sendDecisionLetters sends the letters of every approved list not sent yet and reports what went.
func (h *handlers) sendDecisionLetters(w http.ResponseWriter, r *http.Request) {
	v := web.NewView(r, "web.admissions.letters.title")
	intake, err := uuid.Parse(r.PathValue("intake"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	out, err := h.d.Admissions.SendLetters(r.Context(), intake)
	back := "/admin/admissions/" + intake.String() + "/letters"
	if err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		w.Header().Set("HX-Replace-Url", back)
		h.renderLetters(w, r, http.StatusUnprocessableEntity, nil, message(v.Locale, err))
		return
	}
	redirect(w, r, back+"?done=sent&offers="+strconv.Itoa(len(out.Offers))+"&waitlisted="+strconv.Itoa(out.Waitlisted)+
		"&not="+strconv.Itoa(out.NotAdmitted))
}

func lettersButton(v web.View, p admLettersPage) string {
	n := p.Offers + p.Waitlisted + p.NotAdmitted
	return count(v.T(plural(n, "web.admissions.letters.send_one", "web.admissions.letters.send")), n)
}

func lettersReport(v web.View, l admission.Letters) string {
	return strconvReplace(v.T("web.admissions.letters.report"), "{offers}", strconv.Itoa(len(l.Offers)),
		"{waitlisted}", strconv.Itoa(l.Waitlisted), "{not}", strconv.Itoa(l.NotAdmitted))
}

// ---------- the offers board ----------

type admOffersPage struct {
	In        admIntake
	Board     []admBoardRow
	Total     admission.Board
	DaysLeft  int
	Unpaid    int // accepted, not paid
	Open      int // made, not answered
	Tab       string
	Tabs      []c.Tab
	FilterBar c.FilterBarProps
	Rows      []admOfferRow
	Pager     c.PagerProps
	Table     web.Table
	Listed    bool // the caller reads the offers themselves (institution readers)
	CanManage bool
	Pay       *admPayForm
	Paid      string // the name whose fee was just recorded
	Alert     string
}

type admBoardRow struct {
	admission.Board
	Code, Name string
}

type admOfferRow struct {
	admission.Offer
	Name, Number, Code string
	Left               string
}

type admPayForm struct {
	Row       admOfferRow
	Ref, Date string
	Errs      map[string]string
	Back      string
}

var offerTabs = []admission.OfferStatus{admission.OfferMade, admission.OfferAccepted, admission.OfferPaid, admission.OfferDeclined, admission.OfferLapsed}

func (h *handlers) offersBoard(w http.ResponseWriter, r *http.Request) {
	h.renderOffers(w, r, http.StatusOK, nil, "")
}

func (h *handlers) renderOffers(w http.ResponseWriter, r *http.Request, status int, pay *admPayForm, alert string) {
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.offers.title")
	in, ok := h.loadIntake(w, r, v)
	if !ok {
		return
	}
	board, err := h.d.Admissions.Board(ctx, in.ID)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	now := dash.Now(ctx, h.d.Clock)
	p := admOffersPage{In: in, Alert: alert, CanManage: h.d.Admissions.CanManageOffers(ctx),
		DaysLeft: dash.DaysLeft(dash.Today(now), in.AcceptBy)}
	for _, b := range board {
		code, name := in.programme(v, b.ProgrammeID)
		p.Board = append(p.Board, admBoardRow{Board: b, Code: code, Name: name})
		p.Total.Places += b.Places
		p.Total.Offered += b.Offered
		p.Total.Accepted += b.Accepted
		p.Total.Paid += b.Paid
		p.Total.Declined += b.Declined
		p.Total.Lapsed += b.Lapsed
		p.Total.Free += b.Free
		p.Total.Waitlisted += b.Waitlisted
	}
	slices.SortFunc(p.Board, func(a, b admBoardRow) int { return strings.Compare(a.Code, b.Code) })
	p.Unpaid = p.Total.Accepted
	p.Open = p.Total.Offered - p.Total.Accepted - p.Total.Paid - p.Total.Declined - p.Total.Lapsed

	t := listTable(r, in.Href("offers"), "done", "pay", "name")
	p.Table = t
	offers, err := h.d.Admissions.Offers(ctx, in.ID)
	switch {
	case errCode(err) == "admission.personal_data": // a Dean: the board only
	case err != nil:
		h.problem(w, r, err)
		return
	default:
		p.Listed = true
		rows, err := h.offerRows(r, v, in, offers, now)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		h.offersTable(v, &p, t, rows)
		if pay != nil {
			p.Pay = pay
		} else if id := r.URL.Query().Get("pay"); id != "" && p.CanManage {
			for _, x := range rows {
				if x.ID.String() == id && x.Status == admission.OfferAccepted {
					p.Pay = &admPayForm{Row: x, Date: dash.Today(now).Format(time.DateOnly), Back: here(t)}
				}
			}
		}
	}
	if r.URL.Query().Get("done") == "paid" {
		p.Paid = r.URL.Query().Get("name")
	}
	web.Render(w, r, status, v, admOffersView(v, h.studentsShell(r, v, "offers"), p))
}

// offerRows are the intake's offers with who they are for.
func (h *handlers) offerRows(r *http.Request, v web.View, in admIntake, offers []admission.Offer, now time.Time) ([]admOfferRow, error) {
	apps, err := h.admApps(r.Context(), in.ID)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]admission.Application, len(apps))
	for _, a := range apps {
		byID[a.ID] = a
	}
	out := make([]admOfferRow, 0, len(offers))
	for _, o := range offers {
		a := byID[o.ApplicationID]
		code, _ := in.programme(v, o.ProgrammeID)
		out = append(out, admOfferRow{Offer: o, Name: or(appName(a), "—"), Number: a.Number, Code: code, Left: timeLeft(v, now, o.Deadline)})
	}
	return out, nil
}

// offersTable filters the offers by state (tab) and programme, then pages them.
func (h *handlers) offersTable(v web.View, p *admOffersPage, t web.Table, rows []admOfferRow) {
	p.Tab = t.Get("status")
	if !slices.Contains(offerTabs, admission.OfferStatus(p.Tab)) {
		p.Tab = ""
	}
	prog := idParam(t, "programme")
	byStatus, byProg := map[string]int{}, map[uuid.UUID]int{}
	var shown []admOfferRow
	for _, x := range rows {
		inProg := prog == nil || x.ProgrammeID == *prog
		inTab := p.Tab == "" || string(x.Status) == p.Tab
		if inProg {
			byStatus[string(x.Status)]++
			byStatus[""]++
		}
		if inTab {
			byProg[x.ProgrammeID]++
		}
		if inProg && inTab {
			shown = append(shown, x)
		}
	}
	slices.SortFunc(shown, func(a, b admOfferRow) int {
		return cmp.Or(strings.Compare(a.Code, b.Code), a.Deadline.Compare(b.Deadline), strings.Compare(a.Number, b.Number))
	})
	p.Tabs = []c.Tab{{Label: v.T("web.admissions.offers.tab.all"), Href: t.Href("status", ""), Count: web.Number(v, byStatus[""]), Active: p.Tab == ""}}
	for _, s := range offerTabs {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.admissions.offers.tab." + string(s)), Href: t.Href("status", string(s)),
			Count: web.Number(v, byStatus[string(s)]), Active: p.Tab == string(s)})
	}
	programmes := web.Filter{Key: "programme", Label: v.T("web.admissions.lists.col.programme")}
	for _, b := range p.Board {
		if byProg[b.ProgrammeID] > 0 || (prog != nil && *prog == b.ProgrammeID) {
			programmes.Options = append(programmes.Options, web.FilterValue{Value: b.ProgrammeID.String(), Label: b.Code, Count: byProg[b.ProgrammeID]})
		}
	}
	p.FilterBar = t.Filters(v, count(v.T(plural(len(shown), "web.admissions.offers.match_one", "web.admissions.offers.match")), len(shown)), len(shown), programmes)
	fitPage(&t, len(shown))
	p.Rows = web.Slice(&t, shown)
	p.Pager = t.Pager(v, len(shown), len(p.Rows))
	p.Table = t
}

// timeLeft is how long an offer still holds: "2 days left", "5 hours left", "Past".
func timeLeft(v web.View, now, deadline time.Time) string {
	d := deadline.Sub(now)
	switch {
	case d <= 0:
		return v.T("web.admissions.offers.left.past")
	case d < 48*time.Hour:
		n := int(d.Hours())
		return count(v.T(plural(n, "web.admissions.offers.left.hour", "web.admissions.offers.left.hours")), n)
	}
	n := int(d.Hours() / 24)
	return count(v.T("web.admissions.offers.left.days"), n)
}

func offerRowStatus(v web.View, o admOfferRow) (string, c.Tone) {
	label := v.T("web.admissions.offers.tab." + string(o.Status))
	switch o.Status {
	case admission.OfferMade:
		return label + " · " + o.Left, c.Warning
	case admission.OfferAccepted:
		return label + " · " + o.Left, c.Info
	case admission.OfferPaid:
		return label, c.Success
	case admission.OfferDeclined:
		return label, c.Neutral
	}
	return label, c.Danger
}

// recordAcceptanceFee records the fee of an accepted offer: paid, the person goes to the
// matriculation ready list.
func (h *handlers) recordAcceptanceFee(w http.ResponseWriter, r *http.Request) {
	v := web.NewView(r, "web.admissions.offers.title")
	intake, err := uuid.Parse(r.PathValue("intake"))
	offer, err2 := uuid.Parse(r.PathValue("item"))
	if err != nil || err2 != nil {
		web.NotFound(w, r)
		return
	}
	base := "/admin/admissions/" + intake.String() + "/offers"
	back := web.SafePath(r.PostFormValue("back"), base)
	if !strings.HasPrefix(back, base) {
		back = base
	}
	f := admPayForm{Ref: strings.TrimSpace(r.PostFormValue("reference")), Date: r.PostFormValue("paid_on"), Errs: map[string]string{}, Back: back}
	f.Row.ID, f.Row.Name, f.Row.Version = offer, r.PostFormValue("name"), formVersion(r)
	paidOn, perr := time.Parse(time.DateOnly, f.Date)
	if f.Ref == "" {
		f.Errs["reference"] = v.T("web.admissions.offers.pay.ref_required")
	}
	if perr != nil {
		f.Errs["paid_on"] = v.T("web.admissions.offers.pay.date_required")
	}
	if len(f.Errs) == 0 {
		_, err := h.d.Admissions.RecordAcceptanceFee(r.Context(), offer, f.Row.Version, f.Ref, paidOn)
		if err == nil {
			redirect(w, r, base+"?status=paid&done=paid&name="+url.QueryEscape(f.Row.Name))
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		if fieldErrors(v.Locale, err)["reference"] != "" {
			f.Errs["reference"] = v.T("web.admissions.offers.pay.ref_invalid")
		} else {
			w.Header().Set("HX-Replace-Url", back)
			h.renderOffers(w, r, http.StatusUnprocessableEntity, nil, message(v.Locale, err))
			return
		}
	}
	w.Header().Set("HX-Replace-Url", back)
	h.renderOffers(w, r, http.StatusUnprocessableEntity, &f, "")
}

// ---------- the waitlist ----------

type admWaitPage struct {
	In        admIntake
	Hours     int
	Tab       string
	Tabs      []c.Tab
	FilterBar c.FilterBarProps
	Rows      []admWaitRow
	Pager     c.PagerProps
	Table     web.Table
	Released  []admRelease
	Free      int // places released by declined or lapsed offers, in programmes whose letters went
	Offerable int // what "Offer N released places" offers
	CanManage bool
	Confirm   bool
	Done      int
	Flash     bool
	Alert     string
}

type admWaitRow struct {
	ID                 uuid.UUID
	ProgrammeID        uuid.UUID
	Name, Number, Code string
	Score              string
	Rank               int
	Group              string // waiting, offered, accepted, lapsed, declined
	State              string
	Tone               c.Tone
}

// admRelease is one programme with places free: how many its waitlist would get now.
type admRelease struct {
	ProgrammeID     uuid.UUID
	Code            string
	Free, Waiting   int
	Offer           int
	Offered, Lapsed int
	Declined        int
}

var waitTabs = []string{"waiting", "offered", "accepted", "lapsed"}

func (h *handlers) waitlist(w http.ResponseWriter, r *http.Request) {
	h.renderWaitlist(w, r, http.StatusOK, "")
}

func (h *handlers) renderWaitlist(w http.ResponseWriter, r *http.Request, status int, alert string) {
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.offers.waitlist.title")
	in, ok := h.loadIntake(w, r, v)
	if !ok {
		return
	}
	board, err := h.d.Admissions.Board(ctx, in.ID)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	lists, err := h.d.Admissions.Lists(ctx, in.ID)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	lettersSent := map[uuid.UUID]bool{}
	for _, fl := range lists {
		lettersSent[fl.FacultyID] = fl.Status == admission.ListApproved && fl.List.LettersSentAt != nil
	}
	now := dash.Now(ctx, h.d.Clock)
	q := r.URL.Query()
	p := admWaitPage{In: in, Hours: waitHours(in), Alert: alert, CanManage: h.d.Admissions.CanManageOffers(ctx)}
	for _, b := range board {
		if !lettersSent[in.FacultyOf[b.ProgrammeID]] || b.Free == 0 {
			continue
		}
		code, _ := in.programme(v, b.ProgrammeID)
		rel := admRelease{ProgrammeID: b.ProgrammeID, Code: code, Free: b.Free, Waiting: b.Waitlisted, Offer: min(b.Free, b.Waitlisted),
			Declined: b.Declined, Lapsed: b.Lapsed}
		// Released: places that a declined or lapsed offer gave back (a place never filled
		// from the list is free too, and the waitlist may get it, but nothing released it).
		released := min(rel.Free, rel.Declined+rel.Lapsed)
		if released == 0 && rel.Offer == 0 {
			continue
		}
		p.Released = append(p.Released, rel)
		p.Free += released
		p.Offerable += rel.Offer
	}
	slices.SortFunc(p.Released, func(a, b admRelease) int { return strings.Compare(a.Code, b.Code) })
	p.Confirm = p.CanManage && p.Offerable > 0 && q.Get("confirm") == "1"
	if q.Get("done") == "offered" {
		p.Flash = true
		p.Done, _ = strconv.Atoi(q.Get("n"))
	}

	// The rows: everyone waitlisted, and everyone who got a place from the waitlist.
	apps, err := h.admApps(ctx, in.ID, admission.StatusWaitlisted, admission.StatusAdmitted, admission.StatusNotAdmitted)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	wOffer := map[uuid.UUID]admission.Offer{} // the latest waitlist offer per application
	if offers, err := h.d.Admissions.Offers(ctx, in.ID); err == nil {
		for _, o := range offers {
			if o.Kind == admission.OfferFromWaitlist {
				wOffer[o.ApplicationID] = o
			}
		}
	} else if errCode(err) != "admission.personal_data" {
		h.problem(w, r, err)
		return
	}
	byProg := map[uuid.UUID][]admission.Application{}
	for _, a := range apps {
		_, offered := wOffer[a.ID]
		if a.DecisionProgrammeID == nil || (a.Status != admission.StatusWaitlisted && !offered) {
			continue
		}
		byProg[*a.DecisionProgrammeID] = append(byProg[*a.DecisionProgrammeID], a)
	}
	next := map[uuid.UUID]int{}
	for _, rel := range p.Released {
		next[rel.ProgrammeID] = rel.Offer
	}
	var all []admWaitRow
	for prog, list := range byProg {
		code, _ := in.programme(v, prog)
		for i, a := range admission.RankWaitlist(list) {
			row := admWaitRow{ID: a.ID, ProgrammeID: prog, Name: appName(a), Number: a.Number, Code: code, Score: listScoreText(a.Score), Rank: i + 1}
			o, offered := wOffer[a.ID]
			switch {
			case !offered:
				row.Group, row.State, row.Tone = "waiting", v.T("web.admissions.offers.waitlist.state.waiting"), c.Neutral
				if next[prog] > 0 {
					next[prog]--
					row.State, row.Tone = v.T("web.admissions.offers.waitlist.state.next"), c.Info
				}
			case o.Status == admission.OfferMade:
				row.Group, row.State, row.Tone = "offered", v.T("web.admissions.offers.tab.made")+" · "+timeLeft(v, now, o.Deadline), c.Warning
			case o.Status == admission.OfferAccepted || o.Status == admission.OfferPaid:
				row.Group, row.State, row.Tone = "accepted", v.T("web.admissions.offers.tab."+string(o.Status)), c.Success
			case o.Status == admission.OfferLapsed:
				row.Group, row.State, row.Tone = "lapsed", v.T("web.admissions.offers.waitlist.state.lapsed"), c.Danger
			default:
				row.Group, row.State, row.Tone = "declined", v.T("web.admissions.offers.tab.declined"), c.Neutral
			}
			all = append(all, row)
		}
	}
	slices.SortFunc(all, func(a, b admWaitRow) int { return cmp.Or(strings.Compare(a.Code, b.Code), cmp.Compare(a.Rank, b.Rank)) })

	t := listTable(r, in.Href("waitlist"), "done", "n", "confirm")
	p.Tab = t.Get("show")
	if !slices.Contains(waitTabs, p.Tab) {
		p.Tab = ""
	}
	prog := idParam(t, "programme")
	counts, progCounts := map[string]int{}, map[uuid.UUID]int{}
	var shown []admWaitRow
	for _, x := range all {
		inProg := prog == nil || x.ProgrammeID == *prog
		inTab := p.Tab == "" || x.Group == p.Tab
		if inProg {
			counts[x.Group]++
			counts[""]++
		}
		if inTab {
			progCounts[x.ProgrammeID]++
		}
		if inProg && inTab {
			shown = append(shown, x)
		}
	}
	p.Tabs = []c.Tab{{Label: v.T("web.admissions.offers.tab.all"), Href: t.Href("show", ""), Count: web.Number(v, counts[""]), Active: p.Tab == ""}}
	for _, g := range waitTabs {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.admissions.offers.waitlist.tab." + g), Href: t.Href("show", g), Count: web.Number(v, counts[g]), Active: p.Tab == g})
	}
	programmes := web.Filter{Key: "programme", Label: v.T("web.admissions.lists.col.programme")}
	for _, b := range board {
		if progCounts[b.ProgrammeID] > 0 || (prog != nil && *prog == b.ProgrammeID) {
			code, _ := in.programme(v, b.ProgrammeID)
			programmes.Options = append(programmes.Options, web.FilterValue{Value: b.ProgrammeID.String(), Label: code, Count: progCounts[b.ProgrammeID]})
		}
	}
	sortOptions(&programmes)
	p.FilterBar = t.Filters(v, count(v.T(plural(len(shown), "web.admissions.offers.waitlist.match_one", "web.admissions.offers.waitlist.match")), len(shown)), len(shown), programmes)
	fitPage(&t, len(shown))
	p.Rows = web.Slice(&t, shown)
	p.Pager = t.Pager(v, len(shown), len(p.Rows))
	p.Table = t
	web.Render(w, r, status, v, admWaitView(v, h.studentsShell(r, v, "waitlist"), p))
}

// offerWaitlist offers released places to the waitlist: one programme (programme=…) or every
// programme with places free, each up to its free places, best ranked first.
func (h *handlers) offerWaitlist(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.offers.waitlist.title")
	intake, err := uuid.Parse(r.PathValue("intake"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	back := "/admin/admissions/" + intake.String() + "/waitlist"
	var programmes []uuid.UUID
	if id, err := uuid.Parse(r.PostFormValue("programme")); err == nil {
		programmes = []uuid.UUID{id}
	} else {
		board, err := h.d.Admissions.Board(ctx, intake)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		for _, b := range board {
			if b.Free > 0 && b.Waitlisted > 0 {
				programmes = append(programmes, b.ProgrammeID)
			}
		}
	}
	made := 0
	var failed []string
	for _, id := range programmes {
		out, err := h.d.Admissions.OfferWaitlist(ctx, intake, id, 0)
		if err != nil {
			if denied(err) {
				h.problem(w, r, err)
				return
			}
			failed = append(failed, message(v.Locale, err))
			continue
		}
		made += len(out)
	}
	if len(failed) > 0 && made == 0 {
		w.Header().Set("HX-Replace-Url", back)
		h.renderWaitlist(w, r, http.StatusUnprocessableEntity, strings.Join(slices.Compact(failed), " "))
		return
	}
	redirect(w, r, back+"?done=offered&n="+strconv.Itoa(made))
}

func releasedBody(v web.View, p admWaitPage) string {
	var parts []string
	for _, rel := range p.Released {
		parts = append(parts, strconvReplace(v.T("web.admissions.offers.waitlist.released_line"), "{code}", rel.Code,
			"{free}", strconv.Itoa(rel.Free), "{waiting}", strconv.Itoa(rel.Waiting)))
	}
	return strings.Join(parts, " · ")
}

func offerButton(v web.View, n int) string {
	return count(v.T(plural(n, "web.admissions.offers.waitlist.offer_one", "web.admissions.offers.waitlist.offer")), n)
}
