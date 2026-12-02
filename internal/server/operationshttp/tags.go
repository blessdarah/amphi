// Package operationshttp declares the operations context's API (M24–M30): huma operations and
// wire types for facilities and venues (M26) and requests and the helpdesk (M27).
package operationshttp

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

const (
	tagVenues     = "Venues"
	tagBookings   = "Venue bookings"
	tagTickets    = "Maintenance"
	tagMyRequests = "My requests"
	tagQueue      = "Request queue"
	tagCategories = "Request categories"
)

// Tags are the context's resources, for the docs' sidebar.
func Tags() []*huma.Tag {
	return []*huma.Tag{
		{Name: tagVenues, Description: "The Facilities office's venue register: rooms, labs and halls on every campus, whether booking needs approval, out of service while repaired (M26, A-37)."},
		{Name: tagBookings, Description: "Booking a venue for a session outside the timetable: straight away, or approved by the Facilities office when the venue needs it; approving refuses the requests it overlaps (M26, L-04)."},
		{Name: tagTickets, Description: "Maintenance tickets: problems staff report in a venue, assigned to a technician by the Facilities office; a fixed ticket closes by itself after 7 days unless the reporter says it isn't fixed (M26, A-37)."},
		{Name: tagMyRequests, Description: "A student's requests to an office: raised in a category, with the response target the category sets, followed, answered, reopened or confirmed (M27, S-25)."},
		{Name: tagQueue, Description: "An office's requests: only the categories whose role the caller holds, at the student's faculty or department; picking up, replying, asking the student (the clock pauses), notes, resolving; the head of the office reassigns late ones (M27, A-36, BR-OPS-001)."},
		{Name: tagCategories, Description: "Request categories: the office and role that answer, who late requests go to, the response target and reopen period, the gate whose \"Need help?\" opens it (M27)."},
	}
}

func op(module, tag string, o huma.Operation) huma.Operation {
	o.Metadata = map[string]any{"module": module}
	o.Tags = []string{tag}
	o.Errors = []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity}
	if o.Method == http.MethodPost && o.DefaultStatus == 0 {
		o.DefaultStatus = http.StatusOK
	}
	return o
}
