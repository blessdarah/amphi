//go:build integration

package web

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"unisys/internal/server/servertest"
)

// M26 Facilities through the real router: the rail offers Facilities to staff; the Facilities
// officer adds a venue in the drawer (a refused code shows by its field), the registrar sees the
// register without Add venue, finds the free venues for a time and books one (a request, since it
// needs approval), the officer approves it; a reported problem is assigned in the drawer with
// the venue taken out of service; technicians are listed with their open tickets.
func TestWebFacilities(t *testing.T) {
	a := integrationApp(t)
	s := servertest.OperationsSchool(t, a)
	fac, reg := webSession(t, a, s.Slug, "fac"), webSession(t, a, s.Slug, "registrar")

	st, body, _ := fac.get("/admin/facilities")
	must(t, "empty register", st == 200 && strings.Contains(body, "Venue register") && strings.Contains(body, `href="/admin/facilities?new=1"`) &&
		strings.Contains(body, `href="/admin/facilities"`), body)
	st, body, _ = fac.get("/admin/facilities?new=1")
	must(t, "add drawer", st == 200 && strings.Contains(body, `id="venue-form"`) && strings.Contains(body, `name="name_fr"`) &&
		strings.Contains(body, "Main campus"), body)
	form := url.Values{"code": {"HALL-CONF"}, "name_en": {"Conference hall"}, "name_fr": {"Salle de conférence"}, "kind": {"hall"},
		"campus": {s.Campus.String()}, "seats": {"120"}, "equipment": {"projector", "pa"}, "needs_approval": {"on"}}
	st, _, to := fac.post("/admin/facilities/venues", form)
	must(t, "venue added", st == 303 && strings.HasPrefix(to, "/admin/facilities/venues/") && strings.HasSuffix(to, "?done=added"), to)
	venue := strings.TrimSuffix(strings.TrimPrefix(to, "/admin/facilities/venues/"), "?done=added")
	st, body, _ = fac.post("/admin/facilities/venues", form)
	must(t, "code taken", st == 422 && strings.Contains(body, "Another venue already has this code") && strings.Contains(body, `id="venue-form"`), body)
	st, body, _ = fac.get(to)
	must(t, "venue page", st == 200 && strings.Contains(body, "Venue added") && strings.Contains(body, "Conference hall") &&
		strings.Contains(body, "Projector · PA system") && strings.Contains(body, "Take out of service"), body)

	// The registrar: the register without Add venue; New booking finds the free venues.
	st, body, _ = reg.get("/admin/facilities")
	must(t, "registrar register", st == 200 && strings.Contains(body, "HALL-CONF") && !strings.Contains(body, `href="/admin/facilities?new=1"`), body)
	if st, _, _ := reg.post("/admin/facilities/venues", form); st != 403 {
		t.Fatalf("registrar adds a venue: %d", st)
	}
	day := time.Now().AddDate(0, 0, 4).Format("2006-01-02")
	booking := url.Values{"date": {day}, "from": {"09:00"}, "to": {"11:00"}, "people": {"80"}, "purpose": {"Senate meeting"}}
	st, body, _ = reg.post("/admin/facilities/bookings/new", booking)
	must(t, "free venues", st == 200 && strings.Contains(body, "1 free venue") && strings.Contains(body, `value="`+venue+`"`), body)
	booking.Set("venue", venue)
	booking.Set("do", "book")
	st, _, to = reg.post("/admin/facilities/bookings/new", booking)
	must(t, "requested", st == 303 && strings.HasSuffix(to, "?done=requested"), to)
	st, body, _ = reg.get(to)
	must(t, "booking page", st == 200 && strings.Contains(body, "Waiting approval") && strings.Contains(body, "Senate meeting") &&
		!strings.Contains(body, "?dialog=approve"), body)
	bookingPath := strings.TrimSuffix(to, "?done=requested")

	// The office approves from its waiting tab.
	st, body, _ = fac.get("/admin/facilities/bookings")
	must(t, "waiting tab", st == 200 && strings.Contains(body, "Senate meeting") && strings.Contains(body, "Waiting"), body)
	st, body, _ = fac.get(bookingPath + "?dialog=approve")
	must(t, "approve dialog", st == 200 && strings.Contains(body, "Approve this booking?"), body)
	st, _, to = fac.post(bookingPath+"/approve", url.Values{"version": {"1"}, "text": {"Set for 80"}})
	must(t, "approved", st == 303 && strings.HasSuffix(to, "?done=approve"), to)
	_, body, _ = reg.get(bookingPath)
	must(t, "booked for the registrar", strings.Contains(body, "Booked") && strings.Contains(body, "Set for 80"), body)
	// The venue page shows a booker their own bookings only; the office sees them all.
	_, body, _ = reg.get("/admin/facilities/venues/" + venue)
	must(t, "own booking on the venue page", strings.Contains(body, "Senate meeting"), body)
	_, body, _ = webSession(t, a, s.Slug, "bursar").get("/admin/facilities/venues/" + venue)
	must(t, "others' bookings hidden", !strings.Contains(body, "Senate meeting"), body)
	_, body, _ = fac.get("/admin/facilities/venues/" + venue)
	must(t, "the office sees every booking", strings.Contains(body, "Senate meeting"), body)

	// Maintenance: report, then the Assign drawer with the venue out of service.
	st, _, _ = fac.post("/admin/facilities/technicians", url.Values{"name": {"Paul Ndi"}, "trade": {"AV"}})
	must(t, "technician added", st == 303, "")
	st, _, to = reg.post("/admin/facilities/tickets", url.Values{"venue": {venue}, "problem": {"Projector won't turn on"}, "urgent": {"on"}})
	must(t, "reported", st == 303 && strings.HasSuffix(to, "?done=reported"), to)
	ticket := strings.TrimSuffix(to, "?done=reported")
	st, body, _ = fac.get(ticket + "?assign=1")
	must(t, "assign drawer", st == 200 && strings.Contains(body, `id="assign-form"`) && strings.Contains(body, "Paul Ndi") &&
		strings.Contains(body, "Take the venue out of service until it&#39;s fixed"), body)
	tech := first(t, `name="technician" value="([0-9a-f-]{36})"`, body)
	st, body, _ = fac.post(ticket+"/assign", url.Values{"version": {"1"}, "priority": {"urgent"}})
	must(t, "no technician", st == 422 && strings.Contains(body, "Choose a technician"), body)
	st, _, to = fac.post(ticket+"/assign", url.Values{"version": {"1"}, "technician": {tech}, "priority": {"urgent"}, "out": {"on"}})
	must(t, "assigned", st == 303 && strings.HasSuffix(to, "?done=assigned"), to)
	_, body, _ = fac.get("/admin/facilities/venues/" + venue)
	must(t, "venue out of service", strings.Contains(body, "Out of service: it can&#39;t be booked") && strings.Contains(body, "Back in service"), body)
	_, body, _ = fac.get("/admin/facilities/technicians")
	must(t, "technicians", strings.Contains(body, "Paul Ndi") && strings.Contains(body, "Deactivate"), body)
	_, body, _ = reg.get("/admin/facilities/tickets")
	must(t, "registrar's tickets", strings.Contains(body, "Projector won&#39;t turn on") && !strings.Contains(body, `href="/admin/facilities/technicians"`), body)
}

// M27 Requests through the real router: the system administrator adds a category in the drawer;
// a student opens /help/new from a gate (the category picked for them), raises a request; the
// Science faculty officer finds it in the queue, picks it up and asks the student; the student
// sees it waiting, replies (in French too); the Arts officer has no Requests in the rail.
func TestWebRequests(t *testing.T) {
	a := integrationApp(t)
	s := servertest.OperationsSchool(t, a)
	sys, fosc, foart, stu := webSession(t, a, s.Slug, "sysadmin"), webSession(t, a, s.Slug, "fosc"), webSession(t, a, s.Slug, "foart"),
		webSession(t, a, s.Slug, "stu1")

	st, body, _ := sys.get("/admin/requests/categories?new=1")
	must(t, "category drawer", st == 200 && strings.Contains(body, `id="category-form"`) && strings.Contains(body, "Faculty officer"), body)
	cat := url.Values{"name_en": {"Registration problems"}, "name_fr": {"Problèmes d'inscription"}, "office": {"faculty"}, "handler": {"faculty_officer"},
		"head": {"dean"}, "scope": {"faculty"}, "target": {"3"}, "reopen": {"7"}, "gate": {"registration"}, "order": {"1"}}
	st, body, _ = sys.post("/admin/requests/categories", url.Values{"name_en": {"X"}, "office": {"faculty"}, "handler": {""}, "head": {"dean"},
		"scope": {"faculty"}, "target": {"3"}, "reopen": {"7"}})
	must(t, "no handler role", st == 422 && strings.Contains(body, `id="category-form"`), body)
	st, _, to := sys.post("/admin/requests/categories", cat)
	must(t, "category added", st == 303 && strings.HasSuffix(to, "?done=category_added"), to)
	_, body, _ = sys.get(to)
	must(t, "categories list", strings.Contains(body, "Registration problems") && strings.Contains(body, "opens from Registration"), body)

	// The student, from the registration gate.
	st, body, _ = stu.get("/help/new?gate=registration&reason=hold.registration")
	must(t, "help form from a gate", st == 200 && strings.Contains(body, "We&#39;ve noted what blocked you") &&
		strings.Contains(body, `name="ctx_reason" value="hold.registration"`) && strings.Contains(body, "selected"), body)
	catID := first(t, `<option value="([0-9a-f-]{36})" selected`, body)
	st, body, _ = stu.post("/help/new", url.Values{"category": {catID}, "subject": {""}, "body": {"x"}, "ctx_gate": {"registration"}})
	must(t, "subject needed", st == 422, body)
	st, _, to = stu.post("/help/new", url.Values{"category": {catID}, "subject": {"I paid but registration says fee hold"},
		"body": {"Paid on 28 Nov."}, "ctx_gate": {"registration"}, "ctx_reason": {"hold.registration"}})
	must(t, "raised", st == 303 && strings.HasPrefix(to, "/help/") && strings.HasSuffix(to, "?sent=raised"), to)
	mine := strings.TrimSuffix(to, "?sent=raised")
	id := strings.TrimPrefix(mine, "/help/")
	_, body, _ = stu.get("/help")
	must(t, "my requests", strings.Contains(body, "I paid but registration says fee hold") && strings.Contains(body, "Sent"), body)
	_, body, _ = stu.get("/requests")
	must(t, "help row on the hub", strings.Contains(body, `href="/help"`), body)

	// The Science faculty officer's queue; the Arts one has none.
	st, body, _ = fosc.get("/admin/requests")
	must(t, "queue", st == 200 && strings.Contains(body, "I paid but registration says fee hold") && strings.Contains(body, "26OP0001") &&
		strings.Contains(body, `href="/admin/requests"`), body)
	_, body, _ = foart.get("/admin/requests")
	must(t, "arts queue empty", strings.Contains(body, "Nothing in the queue"), body)
	st, _, _ = foart.get("/admin/requests/" + id)
	must(t, "arts officer can't open it", st == 404, "")
	_, body, _ = fosc.get("/admin/requests/" + id)
	must(t, "request page", strings.Contains(body, "Pick up") && strings.Contains(body, "hold.registration") && strings.Contains(body, "Request raised"), body)
	st, _, to = fosc.post("/admin/requests/"+id+"/pick-up", url.Values{"version": {"1"}})
	must(t, "picked up", st == 303 && strings.HasSuffix(to, "?done=pick_up"), to)
	_, body, _ = fosc.get(to)
	v := first(t, `name="version" value="(\d+)"`, body)
	st, _, to = fosc.post("/admin/requests/"+id+"/note", url.Values{"version": {v}, "body": {"Check with the bursary"}})
	must(t, "noted", st == 303, to)
	_, body, _ = fosc.get(to)
	v = first(t, `name="version" value="(\d+)"`, body)
	st, _, to = fosc.post("/admin/requests/"+id+"/answer", url.Values{"version": {v}, "body": {"Can you send the receipt number?"}, "do": {"ask"}})
	must(t, "asked", st == 303 && strings.HasSuffix(to, "?done=asked"), to)

	// The student sees the question, not the note, and replies; in French too.
	_, body, _ = stu.get(mine)
	must(t, "waiting on the student", strings.Contains(body, "The office asked you something") && strings.Contains(body, "Can you send the receipt number?") &&
		!strings.Contains(body, "Check with the bursary") && strings.Contains(body, `action="/help/`+id+`/reply"`), body)
	v = first(t, `name="version" value="(\d+)"`, body)
	st, _, to = stu.post(mine+"/reply", url.Values{"version": {v}, "body": {"RC-2026-0042"}})
	must(t, "replied", st == 303 && strings.HasSuffix(to, "?sent=reply"), to)
	if st, _, _ := stu.post("/me/language", url.Values{"lang": {"fr"}, "next": {mine}}); st != 303 {
		t.Fatalf("language: %d", st)
	}
	_, body, _ = stu.get(mine)
	must(t, "in French", strings.Contains(body, "En traitement") && strings.Contains(body, "Vous avez répondu"), body)

	// Rerouted to an office the officer doesn't work: back to their queue, not a missing page.
	letters := url.Values{"name_en": {"Letters"}, "name_fr": {"Attestations"}, "office": {"registry"}, "handler": {"registrar"},
		"head": {"registrar"}, "scope": {"institution"}, "target": {"5"}, "reopen": {"7"}, "order": {"2"}}
	st, _, to = sys.post("/admin/requests/categories", letters)
	must(t, "letters added", st == 303, to)
	_, body, _ = fosc.get("/admin/requests/" + id + "?dialog=reroute")
	lettersID := first(t, `value="([0-9a-f-]{36})"[^>]*>Letters`, body)
	v = first(t, `name="version" value="(\d+)"`, body)
	st, _, to = fosc.post("/admin/requests/"+id+"/reroute", url.Values{"version": {v}, "to": {lettersID}})
	must(t, "rerouted away", st == 303 && to == "/admin/requests?done=rerouted_away", to)
	_, body, _ = fosc.get(to)
	must(t, "queue says where it went", strings.Contains(body, "Rerouted: it is with the other office now"), body)
}
