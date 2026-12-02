package admin

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/operations/facility"
	"unisys/web"
	c "unisys/web/components"
)

// Facilities (M26, A-37, L-04, Paper "University System · Admin" Phase 7): the venue register
// with the Add and Edit venue drawer, out of service and archive; bookings (the office's
// approval queue, where approving refuses the requests it overlaps, and everyone's own
// bookings), the New booking form that finds free venues; maintenance tickets with Report a
// problem, the Assign drawer (technician by workload, priority, out of service) and the steps
// after; technicians. Each page asks the service what the caller may do and offers only that.

const facilitiesPath = "/admin/facilities"

// facilitiesHref is where the Facilities module opens for the caller, or "" when nothing in
// it is theirs. on: the school has switched M26 on.
func (h *handlers) facilitiesHref(ctx context.Context, on bool) string {
	if h.d.Facilities == nil || !on {
		return ""
	}
	switch {
	case h.d.Facilities.CanBook(ctx):
		return facilitiesPath
	case h.d.Facilities.CanReport(ctx):
		return facilitiesPath + "/tickets"
	}
	return ""
}

func (h *handlers) facilitiesShell(r *http.Request, v web.View, active string) c.ShellProps {
	return h.shell(r, v, "facilities", active)
}

// facilitiesPanel is the Facilities module's context panel (P7: Venues · Maintenance).
func (h *handlers) facilitiesPanel(r *http.Request, v web.View, p *c.ShellProps, item func(key, label string, icon c.IconName, href, count string) c.NavItem) {
	ctx := r.Context()
	p.Title, p.Tag, p.Footnote = v.T("web.fac.title"), "", v.T("web.fac.panel_note")
	manager := h.d.Facilities.CanManage(ctx)
	venues, waiting := "", ""
	if rows, err := h.d.Facilities.Register(ctx, facility.VenueFilter{}); err == nil {
		venues = panelCount(len(rows))
	}
	if manager {
		if n, err := h.d.Facilities.BookingCounts(ctx, false); err == nil {
			waiting = panelCount(n[facility.TabWaiting])
		}
	}
	open := ""
	if n, err := h.d.Facilities.TicketCounts(ctx, false); err == nil {
		open = panelCount(n[facility.TabOpen])
	}
	vgroup := c.NavGroup{Label: v.T("web.fac.group.venues"), Items: []c.NavItem{
		item("venues", v.T("web.fac.register"), c.IconBuilding, facilitiesPath, venues),
		item("bookings", v.T("web.fac.bookings"), c.IconCalendar, facilitiesPath+"/bookings", waiting),
	}}
	mgroup := c.NavGroup{Label: v.T("web.fac.group.maintenance"), Items: []c.NavItem{
		item("tickets", v.T("web.fac.tickets"), c.IconSetup, facilitiesPath+"/tickets", open),
	}}
	if manager {
		mgroup.Items = append(mgroup.Items, item("technicians", v.T("web.fac.technicians"), c.IconStaff, facilitiesPath+"/technicians", ""))
	}
	p.Groups = []c.NavGroup{vgroup, mgroup, {Label: v.T("web.fac.group.assets"), Items: []c.NavItem{
		item("assets", v.T("web.fac.assets"), c.IconArchive, "", "")}}}
}

// moduleOn: the school has switched the module on (the API answers 403 module.disabled otherwise).
func (h *handlers) moduleOn(ctx context.Context, code string) bool {
	m, err := h.d.Me.Get(ctx)
	return err == nil && slices.Contains(m.Modules, code)
}

// facilitiesOff answers 404 when the Facilities pages aren't there for the school.
func (h *handlers) facilitiesOff(w http.ResponseWriter, r *http.Request) bool {
	if h.d.Facilities == nil || !h.moduleOn(r.Context(), "M26") {
		web.NotFound(w, r)
		return true
	}
	return false
}

// ---------- the register (P7-01, P7-02) ----------

type venuesPage struct {
	Tab     string
	Rows    []facility.VenueRow
	Tabs    []c.Tab
	Table   web.Table
	Filters c.FilterBarProps
	Pager   c.PagerProps
	Total   int
	Seats   int
	Manager bool
	Booker  bool
	Form    *venueForm
	Options facility.Options
	Flash   string
}

// venueForm is the Add or Edit venue drawer as typed.
type venueForm struct {
	ID               string
	Version          int
	Code             string
	NameEN, NameFR   string
	Kind             string
	CampusID         string
	Building         string
	Seats            string
	Equipment        []string
	Other            string
	NeedsApproval    bool
	OwnerUnitID      string
	OwnerBooksFreely bool
	Errs             map[string]string
	Alert            string
}

var venueTabs = []facility.VenueStatus{facility.VenueInUse, facility.VenueOutOfService, facility.VenueArchived}

func (h *handlers) venues(w http.ResponseWriter, r *http.Request) {
	h.renderVenues(w, r, http.StatusOK, nil)
}

func (h *handlers) renderVenues(w http.ResponseWriter, r *http.Request, status int, form *venueForm) {
	if h.facilitiesOff(w, r) {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.fac.register")
	p := venuesPage{Table: web.TableOf(r.URL), Manager: h.d.Facilities.CanManage(ctx), Booker: h.d.Facilities.CanBook(ctx)}
	if !p.Booker {
		if p := h.facilitiesHref(ctx, true); p != "" {
			redirect(w, r, p)
			return
		}
		noAccess(w, r)
		return
	}
	p.Tab = p.Table.Get("status")
	if !slices.Contains(venueTabs, facility.VenueStatus(p.Tab)) {
		p.Tab = string(facility.VenueInUse)
	}
	counts := map[string]int{}
	var all []facility.VenueRow
	for _, st := range venueTabs {
		st := st
		rows, err := h.d.Facilities.Register(ctx, facility.VenueFilter{Status: &st})
		if err != nil {
			h.problem(w, r, err)
			return
		}
		counts[string(st)] = len(rows)
		if string(st) == p.Tab {
			all = rows
		}
	}
	for _, st := range venueTabs {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.fac.status." + string(st)), Href: p.Table.Href("status", string(st)),
			Count: strconv.Itoa(counts[string(st)]), Active: p.Tab == string(st)})
	}
	opts, err := h.d.Facilities.Options(ctx)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p.Options = opts
	q, kind, campus := strings.ToLower(p.Table.Get("q")), p.Table.Get("kind"), p.Table.Get("campus")
	var rows []facility.VenueRow
	kinds, campuses := map[string]int{}, map[string]int{}
	for _, row := range all {
		kinds[string(row.Kind)]++
		campuses[row.CampusID.String()]++
		if q != "" && !strings.Contains(strings.ToLower(row.Code+" "+row.NameEN+" "+row.NameFR+" "+row.Building), q) {
			continue
		}
		if (kind != "" && string(row.Kind) != kind) || (campus != "" && row.CampusID.String() != campus) {
			continue
		}
		rows = append(rows, row)
		p.Seats += row.Seats
	}
	p.Total = len(rows)
	kf := web.Filter{Key: "kind", Label: v.T("web.fac.col.type")}
	for _, k := range facility.Kinds {
		if kinds[string(k)] > 0 {
			kf.Options = append(kf.Options, web.FilterValue{Value: string(k), Label: v.T("web.fac.kind." + string(k)), Count: kinds[string(k)]})
		}
	}
	cf := web.Filter{Key: "campus", Label: v.T("web.fac.campus")}
	for _, cp := range opts.Campuses {
		if campuses[cp.ID.String()] > 0 {
			cf.Options = append(cf.Options, web.FilterValue{Value: cp.ID.String(), Label: pickLang(v, cp.NameEN, cp.NameFR), Count: campuses[cp.ID.String()]})
		}
	}
	p.Filters = p.Table.Filters(v, strconvReplace(v.T("web.fac.match"), "{seats}", web.Number(v, p.Seats)), p.Total, kf, cf)
	p.Rows = web.Slice(&p.Table, rows)
	p.Pager = p.Table.Pager(v, p.Total, len(p.Rows))
	switch {
	case form != nil:
		p.Form = form
	case p.Manager && p.Table.Get("new") == "1":
		p.Form = &venueForm{Kind: string(facility.KindClassroom), Seats: "", Errs: map[string]string{}}
		if len(opts.Campuses) > 0 {
			p.Form.CampusID = opts.Campuses[0].ID.String()
		}
	}
	if d := p.Table.Get("done"); d != "" {
		p.Flash = v.T("web.fac.flash." + d)
	}
	web.Render(w, r, status, v, venuesView(v, h.facilitiesShell(r, v, "venues"), p))
}

func pickLang(v web.View, en, fr string) string {
	if v.Locale == "fr" && fr != "" || en == "" {
		return fr
	}
	return en
}

// readVenueForm reads the venue drawer.
func readVenueForm(r *http.Request) *venueForm {
	_ = r.ParseForm()
	f := r.PostForm
	vf := &venueForm{ID: f.Get("id"), Code: strings.TrimSpace(f.Get("code")), NameEN: strings.TrimSpace(f.Get("name_en")),
		NameFR: strings.TrimSpace(f.Get("name_fr")), Kind: f.Get("kind"), CampusID: f.Get("campus"), Building: strings.TrimSpace(f.Get("building")),
		Seats: strings.TrimSpace(f.Get("seats")), Equipment: f["equipment"], Other: strings.TrimSpace(f.Get("other")),
		NeedsApproval: f.Get("needs_approval") != "", OwnerUnitID: f.Get("owner"), OwnerBooksFreely: f.Get("owner_free") != "",
		Errs: map[string]string{}}
	vf.Version, _ = strconv.Atoi(f.Get("version"))
	return vf
}

func (vf *venueForm) input() facility.VenueInput {
	in := facility.VenueInput{Code: vf.Code, NameEN: vf.NameEN, NameFR: vf.NameFR, Kind: facility.Kind(vf.Kind), Building: vf.Building,
		NeedsApproval: vf.NeedsApproval, OwnerBooksFreely: vf.OwnerBooksFreely}
	in.Equipment = append(in.Equipment, vf.Equipment...)
	for _, o := range strings.Split(vf.Other, ",") {
		if o = strings.TrimSpace(o); o != "" {
			in.Equipment = append(in.Equipment, o)
		}
	}
	in.Seats, _ = strconv.Atoi(vf.Seats)
	if id, err := uuid.Parse(vf.CampusID); err == nil {
		in.CampusID = id
	}
	if id, err := uuid.Parse(vf.OwnerUnitID); err == nil {
		in.OwnerUnitID = &id
	}
	return in
}

// addVenue reads the Add venue drawer.
func (h *handlers) addVenue(w http.ResponseWriter, r *http.Request) {
	if h.facilitiesOff(w, r) {
		return
	}
	vf := readVenueForm(r)
	vn, err := h.d.Facilities.AddVenue(r.Context(), vf.input())
	if err == nil {
		redirect(w, r, venueHref(vn.ID, "?done=added"))
		return
	}
	h.venueFormError(w, r, vf, err, facilitiesPath+"?new=1", func(f *venueForm) { h.renderVenues(w, r, http.StatusUnprocessableEntity, f) })
}

// venueFormError shows a refused venue form again with the error by its field.
func (h *handlers) venueFormError(w http.ResponseWriter, r *http.Request, vf *venueForm, err error, back string, again func(*venueForm)) {
	if denied(err) {
		h.problem(w, r, err)
		return
	}
	v := web.NewView(r, "web.fac.register")
	if fe := fieldErrors(v.Locale, err); fe != nil {
		for k, m := range fe {
			vf.Errs[strings.ToLower(k)] = m
		}
	} else {
		vf.Alert = message(v.Locale, err)
	}
	w.Header().Set("HX-Replace-Url", back)
	again(vf)
}

func venueHref(id uuid.UUID, extra string) string {
	return facilitiesPath + "/venues/" + id.String() + extra
}

// ---------- one venue ----------

type venuePage struct {
	V       facility.VenueView
	Dialog  string // out, archive
	Form    *venueForm
	Options facility.Options
	Reason  string
	Err     string
	Flash   string
	Alert   string
}

func (h *handlers) venue(w http.ResponseWriter, r *http.Request) {
	h.renderVenue(w, r, http.StatusOK, venuePage{})
}

func (h *handlers) renderVenue(w http.ResponseWriter, r *http.Request, status int, p venuePage) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	if h.facilitiesOff(w, r) {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.fac.register")
	vv, err := h.d.Facilities.Venue(ctx, id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	p.V = vv
	q := r.URL.Query()
	if p.Dialog == "" && p.Form == nil && p.Alert == "" {
		switch dl := q.Get("dialog"); {
		case dl == "out" && vv.Rights.TakeOut, dl == "archive" && vv.Rights.Archive:
			p.Dialog = dl
		}
		if q.Get("edit") == "1" && vv.Rights.Edit {
			p.Form = formOfVenue(vv.Venue)
		}
	}
	if p.Form != nil {
		if p.Options, err = h.d.Facilities.Options(ctx); err != nil {
			h.problem(w, r, err)
			return
		}
	}
	if d := q.Get("done"); d != "" {
		p.Flash = v.T("web.fac.flash." + d)
	}
	web.Render(w, r, status, v, venueView(v, h.facilitiesShell(r, v, "venues"), p))
}

func formOfVenue(vn facility.Venue) *venueForm {
	f := &venueForm{ID: vn.ID.String(), Version: vn.Version, Code: vn.Code, NameEN: vn.NameEN, NameFR: vn.NameFR, Kind: string(vn.Kind),
		CampusID: vn.CampusID.String(), Building: vn.Building, Seats: strconv.Itoa(vn.Seats), NeedsApproval: vn.NeedsApproval,
		OwnerBooksFreely: vn.OwnerBooksFreely, Errs: map[string]string{}}
	var other []string
	for _, e := range vn.Equipment {
		if slices.Contains(facility.Equipment, e) {
			f.Equipment = append(f.Equipment, e)
		} else {
			other = append(other, e)
		}
	}
	f.Other = strings.Join(other, ", ")
	if vn.OwnerUnitID != nil {
		f.OwnerUnitID = vn.OwnerUnitID.String()
	}
	return f
}

func (h *handlers) editVenue(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	if h.facilitiesOff(w, r) {
		return
	}
	vf := readVenueForm(r)
	_, err = h.d.Facilities.EditVenue(r.Context(), id, vf.Version, vf.input())
	if err == nil {
		redirect(w, r, venueHref(id, "?done=edited"))
		return
	}
	h.venueFormError(w, r, vf, err, venueHref(id, "?edit=1"), func(f *venueForm) {
		h.renderVenue(w, r, http.StatusUnprocessableEntity, venuePage{Form: f})
	})
}

// venueStep runs out of service, back in service and archive.
func (h *handlers) venueStep(step string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			web.NotFound(w, r)
			return
		}
		if h.facilitiesOff(w, r) {
			return
		}
		ctx := r.Context()
		version := formVersion(r)
		reason := strings.TrimSpace(r.PostFormValue("reason"))
		switch step {
		case "out":
			if reason == "" {
				v := web.NewView(r, "web.fac.register")
				w.Header().Set("HX-Replace-Url", venueHref(id, "?dialog=out"))
				h.renderVenue(w, r, http.StatusUnprocessableEntity, venuePage{Dialog: "out", Err: v.T("web.fac.reason_required")})
				return
			}
			_, err = h.d.Facilities.TakeOutOfService(ctx, id, version, reason)
		case "back":
			_, err = h.d.Facilities.BackInService(ctx, id, version)
		default:
			_, err = h.d.Facilities.ArchiveVenue(ctx, id, version)
		}
		if err == nil {
			redirect(w, r, venueHref(id, "?done="+step))
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		v := web.NewView(r, "web.fac.register")
		w.Header().Set("HX-Replace-Url", venueHref(id, ""))
		h.renderVenue(w, r, http.StatusUnprocessableEntity, venuePage{Alert: message(v.Locale, err), Reason: reason})
	}
}

// ---------- bookings (P7-03) ----------

type bookingsPage struct {
	Tab     string
	Rows    []facility.BookingRow
	Tabs    []c.Tab
	Table   web.Table
	Pager   c.PagerProps
	Manager bool
	Flash   string
	Now     time.Time
}

func (h *handlers) bookings(w http.ResponseWriter, r *http.Request) {
	if h.facilitiesOff(w, r) {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.fac.bookings")
	if !h.d.Facilities.CanBook(ctx) {
		noAccess(w, r)
		return
	}
	p := bookingsPage{Table: web.TableOf(r.URL), Manager: h.d.Facilities.CanManage(ctx), Now: time.Now()}
	p.Tab = p.Table.Get("tab")
	if !slices.Contains(facility.BookingTabs, p.Tab) {
		p.Tab = facility.TabUpcoming
		if p.Manager {
			p.Tab = facility.TabWaiting
		}
	}
	counts, err := h.d.Facilities.BookingCounts(ctx, false)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	for _, t := range facility.BookingTabs {
		tab := c.Tab{Label: v.T("web.fac.btab." + t), Href: p.Table.Href("tab", t), Active: p.Tab == t}
		if n, ok := counts[t]; ok {
			tab.Count = strconv.Itoa(n)
		}
		p.Tabs = append(p.Tabs, tab)
	}
	rows, err := h.d.Facilities.Bookings(ctx, facility.BookingQuery{Tab: p.Tab})
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p.Rows = web.Slice(&p.Table, rows)
	p.Pager = p.Table.Pager(v, len(rows), len(p.Rows))
	if d := p.Table.Get("done"); d != "" {
		p.Flash = v.T("web.fac.flash." + d)
	}
	web.Render(w, r, http.StatusOK, v, bookingsView(v, h.facilitiesShell(r, v, "bookings"), p))
}

// bookingForm is the New booking form: when, how many, what for, then the venue among the free ones.
type bookingForm struct {
	Date, From, To string
	People         string
	Purpose        string
	Venue          string
	Free           []facility.VenueRow
	Searched       bool
	Errs           map[string]string
	Alert          string
}

func (h *handlers) newBooking(w http.ResponseWriter, r *http.Request) {
	if h.facilitiesOff(w, r) {
		return
	}
	q := r.URL.Query()
	f := &bookingForm{Date: time.Now().AddDate(0, 0, 1).Format("2006-01-02"), From: "09:00", To: "11:00", People: "30", Venue: q.Get("venue"),
		Errs: map[string]string{}}
	h.renderBookingForm(w, r, http.StatusOK, f)
}

func (h *handlers) renderBookingForm(w http.ResponseWriter, r *http.Request, status int, f *bookingForm) {
	ctx := r.Context()
	v := web.NewView(r, "web.fac.new_booking")
	if !h.d.Facilities.CanBook(ctx) {
		noAccess(w, r)
		return
	}
	if f.Venue != "" && !f.Searched { // from a venue's Book: offer that one
		if id, err := uuid.Parse(f.Venue); err == nil {
			if vv, err := h.d.Facilities.Venue(ctx, id); err == nil {
				f.Free = []facility.VenueRow{vv.VenueRow}
			}
		}
	}
	web.Render(w, r, status, v, bookingFormView(v, h.facilitiesShell(r, v, "bookings"), f))
}

// times reads the form's date and times in the school's zone.
func (f *bookingForm) times(v web.View, loc *time.Location) (time.Time, time.Time, int, bool) {
	start, err1 := time.ParseInLocation("2006-01-02 15:04", f.Date+" "+f.From, loc)
	end, err2 := time.ParseInLocation("2006-01-02 15:04", f.Date+" "+f.To, loc)
	people, err3 := strconv.Atoi(f.People)
	if err1 != nil || err2 != nil {
		f.Errs["when"] = v.T("web.fac.when_invalid")
	} else if !end.After(start) {
		f.Errs["when"] = v.T("web.fac.end_after_start")
	}
	if err3 != nil || people < 1 {
		f.Errs["people"] = v.T("web.fac.people_invalid")
	}
	return start, end, people, len(f.Errs) == 0
}

// postBooking: Find shows the free venues; Book books the one chosen.
func (h *handlers) postBooking(w http.ResponseWriter, r *http.Request) {
	if h.facilitiesOff(w, r) {
		return
	}
	_ = r.ParseForm()
	ctx := r.Context()
	v := web.NewView(r, "web.fac.new_booking")
	pf := r.PostForm
	f := &bookingForm{Date: pf.Get("date"), From: pf.Get("from"), To: pf.Get("to"), People: strings.TrimSpace(pf.Get("people")),
		Purpose: strings.TrimSpace(pf.Get("purpose")), Venue: pf.Get("venue"), Errs: map[string]string{}}
	start, end, people, ok := f.times(v, schoolLocation(ctx))
	w.Header().Set("HX-Replace-Url", facilitiesPath+"/bookings/new")
	if !ok {
		h.renderBookingForm(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	free, err := h.d.Facilities.Free(ctx, start, end, people)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	f.Free, f.Searched = free, true
	if pf.Get("do") != "book" {
		h.renderBookingForm(w, r, http.StatusOK, f)
		return
	}
	venue, err := uuid.Parse(f.Venue)
	if err != nil {
		f.Errs["venue"] = v.T("web.fac.venue_required")
		h.renderBookingForm(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	b, err := h.d.Facilities.Book(ctx, facility.BookingInput{VenueID: venue, Start: start, End: end, Purpose: f.Purpose, People: people})
	if err == nil {
		done := "booked"
		if b.Status == facility.BookingRequested {
			done = "requested"
		}
		redirect(w, r, bookingHref(b.ID, "?done="+done))
		return
	}
	if denied(err) {
		h.problem(w, r, err)
		return
	}
	if fe := fieldErrors(v.Locale, err); fe != nil && fe["purpose"] != "" {
		f.Errs["purpose"] = fe["purpose"]
	} else {
		f.Alert = message(v.Locale, err)
	}
	h.renderBookingForm(w, r, http.StatusUnprocessableEntity, f)
}

func bookingHref(id uuid.UUID, extra string) string {
	return facilitiesPath + "/bookings/" + id.String() + extra
}

type bookingPage struct {
	B      facility.BookingView
	Dialog string // approve, refuse, cancel
	Text   string
	Err    string
	Flash  string
	Alert  string
	Now    time.Time
}

func (h *handlers) booking(w http.ResponseWriter, r *http.Request) {
	h.renderBooking(w, r, http.StatusOK, bookingPage{})
}

func (h *handlers) renderBooking(w http.ResponseWriter, r *http.Request, status int, p bookingPage) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	if h.facilitiesOff(w, r) {
		return
	}
	v := web.NewView(r, "web.fac.bookings")
	b, err := h.d.Facilities.Booking(r.Context(), id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	p.B, p.Now = b, time.Now()
	q := r.URL.Query()
	if p.Dialog == "" && p.Alert == "" {
		switch dl := q.Get("dialog"); {
		case dl == "approve" && b.Rights.Approve, dl == "refuse" && b.Rights.Refuse, dl == "cancel" && b.Rights.Cancel:
			p.Dialog = dl
		}
	}
	if d := q.Get("done"); d != "" {
		p.Flash = v.T("web.fac.flash." + d)
	}
	web.Render(w, r, status, v, bookingView(v, h.facilitiesShell(r, v, "bookings"), p))
}

// bookingStep runs approve, refuse and cancel.
func (h *handlers) bookingStep(step string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			web.NotFound(w, r)
			return
		}
		if h.facilitiesOff(w, r) {
			return
		}
		ctx := r.Context()
		version := formVersion(r)
		text := strings.TrimSpace(r.PostFormValue("text"))
		v := web.NewView(r, "web.fac.bookings")
		switch step {
		case "approve":
			_, err = h.d.Facilities.Approve(ctx, id, version, text)
		case "refuse":
			if text == "" {
				w.Header().Set("HX-Replace-Url", bookingHref(id, "?dialog=refuse"))
				h.renderBooking(w, r, http.StatusUnprocessableEntity, bookingPage{Dialog: "refuse", Err: v.T("web.fac.reason_required")})
				return
			}
			_, err = h.d.Facilities.Refuse(ctx, id, version, text)
		default:
			_, err = h.d.Facilities.Cancel(ctx, id, version, text)
		}
		if err == nil {
			redirect(w, r, bookingHref(id, "?done="+step))
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		w.Header().Set("HX-Replace-Url", bookingHref(id, ""))
		h.renderBooking(w, r, http.StatusUnprocessableEntity, bookingPage{Alert: message(v.Locale, err), Text: text})
	}
}

// overlapText says why a request was refused when the office approved one it overlaps.
func overlapText(v web.View, reason string) string {
	if ref, ok := strings.CutPrefix(reason, facility.OverlapReason); ok {
		return strconvReplace(v.T("web.fac.refused_overlap"), "{ref}", ref)
	}
	return reason
}

// ---------- tickets (P7-04, P7-05) ----------

type ticketsPage struct {
	Tab     string
	Rows    []facility.TicketRow
	Tabs    []c.Tab
	Table   web.Table
	Pager   c.PagerProps
	Manager bool
	Report  *ticketForm
	Venues  []facility.VenueRow
	Flash   string
}

type ticketForm struct {
	Venue, Location, Problem, Detail string
	Urgent                           bool
	Errs                             map[string]string
	Alert                            string
}

func (h *handlers) tickets(w http.ResponseWriter, r *http.Request) {
	h.renderTickets(w, r, http.StatusOK, nil)
}

func (h *handlers) renderTickets(w http.ResponseWriter, r *http.Request, status int, form *ticketForm) {
	if h.facilitiesOff(w, r) {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.fac.tickets")
	if !h.d.Facilities.CanReport(ctx) {
		noAccess(w, r)
		return
	}
	p := ticketsPage{Table: web.TableOf(r.URL), Manager: h.d.Facilities.CanManage(ctx)}
	p.Tab = p.Table.Get("tab")
	if !slices.Contains(facility.TicketTabs, p.Tab) {
		p.Tab = facility.TabOpen
	}
	counts, err := h.d.Facilities.TicketCounts(ctx, false)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	for _, t := range facility.TicketTabs {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.fac.ttab." + t), Href: p.Table.Href("tab", t), Count: strconv.Itoa(counts[t]), Active: p.Tab == t})
	}
	rows, err := h.d.Facilities.Tickets(ctx, facility.TicketQuery{Tab: p.Tab})
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p.Rows = web.Slice(&p.Table, rows)
	p.Pager = p.Table.Pager(v, len(rows), len(p.Rows))
	switch {
	case form != nil:
		p.Report = form
	case p.Table.Get("new") == "1":
		p.Report = &ticketForm{Venue: p.Table.Get("venue"), Errs: map[string]string{}}
	}
	if p.Report != nil && h.d.Facilities.CanBook(ctx) {
		if p.Venues, err = h.d.Facilities.Register(ctx, facility.VenueFilter{}); err != nil {
			h.problem(w, r, err)
			return
		}
	}
	if d := p.Table.Get("done"); d != "" {
		p.Flash = v.T("web.fac.flash." + d)
	}
	web.Render(w, r, status, v, ticketsView(v, h.facilitiesShell(r, v, "tickets"), p))
}

func (h *handlers) reportProblem(w http.ResponseWriter, r *http.Request) {
	if h.facilitiesOff(w, r) {
		return
	}
	_ = r.ParseForm()
	pf := r.PostForm
	f := &ticketForm{Venue: pf.Get("venue"), Location: strings.TrimSpace(pf.Get("location")), Problem: strings.TrimSpace(pf.Get("problem")),
		Detail: strings.TrimSpace(pf.Get("detail")), Urgent: pf.Get("urgent") != "", Errs: map[string]string{}}
	in := facility.TicketInput{Location: f.Location, Problem: f.Problem, Detail: f.Detail, Urgent: f.Urgent}
	if id, err := uuid.Parse(f.Venue); err == nil {
		in.VenueID = &id
	}
	t, err := h.d.Facilities.Report(r.Context(), in)
	if err == nil {
		redirect(w, r, ticketHref(t.ID, "?done=reported"))
		return
	}
	if denied(err) {
		h.problem(w, r, err)
		return
	}
	v := web.NewView(r, "web.fac.tickets")
	if fe := fieldErrors(v.Locale, err); fe != nil {
		for k, m := range fe {
			f.Errs[k] = m
		}
	} else {
		f.Alert = message(v.Locale, err)
	}
	w.Header().Set("HX-Replace-Url", facilitiesPath+"/tickets?new=1")
	h.renderTickets(w, r, http.StatusUnprocessableEntity, f)
}

func ticketHref(id uuid.UUID, extra string) string {
	return facilitiesPath + "/tickets/" + id.String() + extra
}

type ticketPage struct {
	T      facility.TicketView
	Assign *ticketAssignForm
	Dialog string // reopen
	Flash  string
	Alert  string
}

type ticketAssignForm struct {
	Technician string
	Priority   string
	Note       string
	Out        bool
	Err        string
}

func (h *handlers) ticket(w http.ResponseWriter, r *http.Request) {
	h.renderTicket(w, r, http.StatusOK, ticketPage{})
}

func (h *handlers) renderTicket(w http.ResponseWriter, r *http.Request, status int, p ticketPage) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	if h.facilitiesOff(w, r) {
		return
	}
	v := web.NewView(r, "web.fac.tickets")
	t, err := h.d.Facilities.Ticket(r.Context(), id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	p.T = t
	q := r.URL.Query()
	if p.Assign == nil && p.Alert == "" && q.Get("assign") == "1" && t.Rights.Assign {
		p.Assign = &ticketAssignForm{Priority: string(t.Priority), Note: t.Note}
		if t.TechnicianID != nil {
			p.Assign.Technician = t.TechnicianID.String()
		}
	}
	if p.Dialog == "" && q.Get("dialog") == "reopen" && t.Rights.Reopen {
		p.Dialog = "reopen"
	}
	if d := q.Get("done"); d != "" {
		p.Flash = v.T("web.fac.flash." + d)
	}
	web.Render(w, r, status, v, ticketView(v, h.facilitiesShell(r, v, "tickets"), p))
}

func (h *handlers) assignTicket(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	if h.facilitiesOff(w, r) {
		return
	}
	_ = r.ParseForm()
	pf := r.PostForm
	f := &ticketAssignForm{Technician: pf.Get("technician"), Priority: pf.Get("priority"), Note: strings.TrimSpace(pf.Get("note")), Out: pf.Get("out") != ""}
	v := web.NewView(r, "web.fac.tickets")
	tech, perr := uuid.Parse(f.Technician)
	if perr != nil {
		f.Err = v.T("web.fac.technician_required")
		w.Header().Set("HX-Replace-Url", ticketHref(id, "?assign=1"))
		h.renderTicket(w, r, http.StatusUnprocessableEntity, ticketPage{Assign: f})
		return
	}
	_, err = h.d.Facilities.Assign(r.Context(), id, formVersion(r), facility.AssignInput{Technician: tech, Priority: facility.Priority(f.Priority),
		Note: f.Note, OutOfService: f.Out})
	h.afterTicket(w, r, id, err, "assigned", f)
}

// ticketStep runs start, done, close and reopen.
func (h *handlers) ticketStep(step string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			web.NotFound(w, r)
			return
		}
		if h.facilitiesOff(w, r) {
			return
		}
		ctx := r.Context()
		version := formVersion(r)
		switch step {
		case "start":
			_, err = h.d.Facilities.Start(ctx, id, version)
		case "done":
			_, err = h.d.Facilities.Done(ctx, id, version)
		case "reopen":
			_, err = h.d.Facilities.Reopen(ctx, id, version, r.PostFormValue("reason"))
		default:
			_, err = h.d.Facilities.Close(ctx, id, version)
		}
		h.afterTicket(w, r, id, err, step, nil)
	}
}

func (h *handlers) afterTicket(w http.ResponseWriter, r *http.Request, id uuid.UUID, err error, done string, f *ticketAssignForm) {
	if err == nil {
		redirect(w, r, ticketHref(id, "?done="+done))
		return
	}
	if denied(err) {
		h.problem(w, r, err)
		return
	}
	v := web.NewView(r, "web.fac.tickets")
	w.Header().Set("HX-Replace-Url", ticketHref(id, ""))
	if f != nil {
		f.Err = message(v.Locale, err)
		h.renderTicket(w, r, http.StatusUnprocessableEntity, ticketPage{Assign: f})
		return
	}
	h.renderTicket(w, r, http.StatusUnprocessableEntity, ticketPage{Alert: message(v.Locale, err)})
}

// ---------- technicians ----------

type techniciansPage struct {
	Rows  []facility.TechnicianRow
	Err   string
	Name  string
	Trade string
	Flash string
}

func (h *handlers) technicians(w http.ResponseWriter, r *http.Request) {
	h.renderTechnicians(w, r, http.StatusOK, techniciansPage{})
}

func (h *handlers) renderTechnicians(w http.ResponseWriter, r *http.Request, status int, p techniciansPage) {
	if h.facilitiesOff(w, r) {
		return
	}
	v := web.NewView(r, "web.fac.technicians")
	rows, err := h.d.Facilities.Technicians(r.Context())
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p.Rows = rows
	if d := r.URL.Query().Get("done"); d != "" {
		p.Flash = v.T("web.fac.flash." + d)
	}
	web.Render(w, r, status, v, techniciansView(v, h.facilitiesShell(r, v, "technicians"), p))
}

func (h *handlers) addTechnician(w http.ResponseWriter, r *http.Request) {
	if h.facilitiesOff(w, r) {
		return
	}
	name, trade := strings.TrimSpace(r.PostFormValue("name")), strings.TrimSpace(r.PostFormValue("trade"))
	_, err := h.d.Facilities.AddTechnician(r.Context(), name, trade)
	if err == nil {
		redirect(w, r, facilitiesPath+"/technicians?done=technician")
		return
	}
	if denied(err) {
		h.problem(w, r, err)
		return
	}
	v := web.NewView(r, "web.fac.technicians")
	w.Header().Set("HX-Replace-Url", facilitiesPath+"/technicians")
	h.renderTechnicians(w, r, http.StatusUnprocessableEntity, techniciansPage{Err: message(v.Locale, err), Name: name, Trade: trade})
}

func (h *handlers) deactivateTechnician(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	if h.facilitiesOff(w, r) {
		return
	}
	if err := h.d.Facilities.DeactivateTechnician(r.Context(), id); err != nil {
		h.problem(w, r, err)
		return
	}
	redirect(w, r, facilitiesPath+"/technicians?done=deactivated")
}

// ---------- words the templates share ----------

func venueStatus(v web.View, st facility.VenueStatus) (string, c.Tone) {
	switch st {
	case facility.VenueOutOfService:
		return v.T("web.fac.status.out_of_service"), c.Warning
	case facility.VenueArchived:
		return v.T("web.fac.status.archived"), c.Neutral
	}
	return v.T("web.fac.status.available"), c.Success
}

func kindTag(k facility.Kind) string {
	switch k {
	case facility.KindLectureHall:
		return "lilac"
	case facility.KindLab:
		return "teal"
	case facility.KindHall:
		return "sun"
	case facility.KindMeetingRoom:
		return "blue"
	case facility.KindSports:
		return "sage"
	}
	return "stone"
}

func equipmentText(v web.View, eq []string) string {
	var out []string
	for _, e := range eq {
		if slices.Contains(facility.Equipment, e) {
			out = append(out, v.T("web.fac.eq."+e))
		} else {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		return "—"
	}
	return strings.Join(out, " · ")
}

func bookingStatus(v web.View, b facility.Booking, now time.Time) (string, c.Tone) {
	switch {
	case b.Used(now):
		return v.T("web.fac.bstatus.used"), c.Neutral
	case b.Status == facility.BookingBooked:
		return v.T("web.fac.bstatus.booked"), c.Success
	case b.Status == facility.BookingRequested:
		return v.T("web.fac.bstatus.requested"), c.Warning
	case b.Status == facility.BookingRefused:
		return v.T("web.fac.bstatus.refused"), c.Danger
	}
	return v.T("web.fac.bstatus.cancelled"), c.Neutral
}

func ticketStatus(v web.View, t facility.TicketRow) (string, c.Tone) {
	label := v.T("web.fac.tstatus." + string(t.Shown))
	switch t.Shown {
	case facility.TicketReported:
		return label, c.Warning
	case facility.TicketAssigned, facility.TicketInProgress:
		if t.Technician != nil {
			label += " · " + t.Technician.Name
		}
		return label, c.Info
	case facility.TicketDone:
		return label, c.Success
	}
	return label, c.Neutral
}

// timeRange: "Fri 5 Dec · 09:00–13:00".
func timeRange(v web.View, start, end time.Time, loc *time.Location) string {
	s, e := start.In(loc), end.In(loc)
	return shortDate(v, s) + " · " + s.Format("15:04") + "–" + e.Format("15:04")
}

func venueWhere(v web.View, row facility.VenueRow) string {
	return join(" · ", pickLang(v, row.Campus.NameEN, row.Campus.NameFR), row.Building)
}

func ticketPlace(v web.View, t facility.TicketRow) string {
	if t.Venue != nil {
		return t.Venue.Name(v.Locale)
	}
	return t.Location
}

func bookingLength(start, end time.Time) string {
	d := end.Sub(start)
	h, m := int(d.Hours()), int(d.Minutes())%60
	if m == 0 {
		return strconv.Itoa(h) + " h"
	}
	return strconv.Itoa(h) + " h " + strconv.Itoa(m)
}

// ctxLocation is the school's time zone, for templates.
func ctxLocation(ctx context.Context) *time.Location { return schoolLocation(ctx) }

// nowOf is the time a template shows statuses at ("used" once a booking has ended).
func nowOf(context.Context) time.Time { return time.Now() }
