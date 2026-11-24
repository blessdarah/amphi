// Package commshttp is the HTTP API for communications (M28): the inbox and announcements.
// The structs here are the wire shapes; no business rules live here.
package commshttp

import "github.com/danielgtaylor/huma/v2"

// Each operation is tagged with its resource. The docs show these tags under one
// "Communications" heading (x-tagGroups, built in internal/server/api.go).
const (
	tagInbox         = "Inbox"
	tagAnnouncements = "Announcements"
)

// Tags lists this module's resources, in the order the docs show them.
func Tags() []*huma.Tag {
	return []*huma.Tag{
		{Name: tagInbox, Description: "My notifications and the announcements that reach me, in one inbox (S-26)."},
		{Name: tagAnnouncements, Description: "Announcements from an office to students in its scope, with delivery reports (US-M28-06, 08)."},
	}
}
