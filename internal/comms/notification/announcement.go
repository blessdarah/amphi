package notification

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// Announcement is a message from an office to an audience of students (US-M28-06). It is stored
// once and matched to each student by placement when their inbox is read.
type Announcement struct {
	ID          uuid.UUID
	SenderID    uuid.UUID
	SenderName  string
	Audience    Audience
	TitleEN     string
	TitleFR     string
	BodyEN      string
	BodyFR      string
	Critical    bool // can't be muted
	Status      AnnouncementStatus
	PublishedAt time.Time
	RetractedAt *time.Time
	Version     int
}

type AnnouncementStatus string

const (
	AnnouncementPublished AnnouncementStatus = "published"
	AnnouncementRetracted AnnouncementStatus = "retracted" // sent in error: gone from inboxes
)

type AudienceType string

const (
	AudienceInstitution AudienceType = "institution"
	AudienceFaculty     AudienceType = "faculty"
	AudienceDepartment  AudienceType = "department"
	AudienceProgramme   AudienceType = "programme"
)

// Sources are the announcement sources a student can mute.
var Sources = []AudienceType{AudienceInstitution, AudienceFaculty, AudienceDepartment, AudienceProgramme}

// Audience is who an announcement reaches: everyone, a faculty, a department (its programmes'
// students) or a programme, optionally one level.
type Audience struct {
	Type  AudienceType
	ID    *uuid.UUID
	Level *int
}

// Placement is where a student studies, for matching announcements.
type Placement struct {
	FacultyID    uuid.UUID
	DepartmentID uuid.UUID
	ProgrammeID  uuid.UUID
	Level        int
}

// Reaches: the audience includes a student placed here.
func (a Audience) Reaches(p Placement) bool {
	if a.Level != nil && *a.Level != p.Level {
		return false
	}
	switch a.Type {
	case AudienceInstitution:
		return true
	case AudienceFaculty:
		return a.ID != nil && *a.ID == p.FacultyID
	case AudienceDepartment:
		return a.ID != nil && *a.ID == p.DepartmentID
	case AudienceProgramme:
		return a.ID != nil && *a.ID == p.ProgrammeID
	}
	return false
}

// AnnouncementInput is what the sender types. At least one language; both when the school
// writes in both.
type AnnouncementInput struct {
	Audience         Audience
	TitleEN, TitleFR string
	BodyEN, BodyFR   string
	Critical         bool
}

const maxTitle, maxBody = 120, 4000

// NewAnnouncement checks and publishes an announcement.
func NewAnnouncement(id, sender uuid.UUID, senderName string, in AnnouncementInput, now time.Time) (Announcement, error) {
	a := Announcement{ID: id, SenderID: sender, SenderName: senderName, Audience: in.Audience,
		TitleEN: strings.TrimSpace(in.TitleEN), TitleFR: strings.TrimSpace(in.TitleFR),
		BodyEN: strings.TrimSpace(in.BodyEN), BodyFR: strings.TrimSpace(in.BodyFR),
		Critical: in.Critical, Status: AnnouncementPublished, PublishedAt: now, Version: 1}
	switch a.Audience.Type {
	case AudienceInstitution:
		if a.Audience.ID != nil {
			return Announcement{}, invalid("audience.id", "empty for the whole institution")
		}
	case AudienceFaculty, AudienceDepartment, AudienceProgramme:
		if a.Audience.ID == nil {
			return Announcement{}, invalid("audience.id", "required")
		}
	default:
		return Announcement{}, invalid("audience.type", "institution, faculty, department or programme")
	}
	if l := a.Audience.Level; l != nil && (*l < 100 || *l > 800 || *l%100 != 0) {
		return Announcement{}, invalid("audience.level", "100, 200 … 800")
	}
	for _, lang := range [][2]string{{a.TitleEN, a.BodyEN}, {a.TitleFR, a.BodyFR}} {
		if (lang[0] == "") != (lang[1] == "") {
			return Announcement{}, invalid("body", "a title and a body in each language used")
		}
		if len(lang[0]) > maxTitle || len(lang[1]) > maxBody {
			return Announcement{}, invalid("body", "a title up to 120 characters, a body up to 4000")
		}
	}
	if a.TitleEN == "" && a.TitleFR == "" {
		return Announcement{}, invalid("title", "English, French or both")
	}
	return a, nil
}

// Retract takes it out of every inbox (sent in error). Push or SMS, once there, can't be recalled.
func (a *Announcement) Retract(now time.Time) error {
	if a.Status != AnnouncementPublished {
		return ErrAlreadyRetracted
	}
	a.Status, a.RetractedAt = AnnouncementRetracted, &now
	return nil
}

// Text is the title and body in a locale, falling back to the other language.
func (a Announcement) Text(locale string) (string, string) {
	if locale == "fr" && a.TitleFR != "" || a.TitleEN == "" {
		return a.TitleFR, a.BodyFR
	}
	return a.TitleEN, a.BodyEN
}

func (a Announcement) AuditView() any {
	return map[string]any{"id": a.ID, "audience": a.Audience, "titleEn": a.TitleEN, "titleFr": a.TitleFR,
		"critical": a.Critical, "status": a.Status, "version": a.Version}
}
