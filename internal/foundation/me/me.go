// Package me answers "who am I here?" for the signed-in user (GET /v1/me): their account and
// name, the roles they hold today and over which units, their staff or student record, and
// the modules the school has switched on. Front ends call it once after sign-in to build the
// menu and the active-role switcher. It only reads, and only the caller's own data.
package me

import (
	"time"

	"github.com/google/uuid"
)

// Me is everything GET /v1/me returns.
type Me struct {
	UserID     uuid.UUID
	PersonID   uuid.UUID
	GivenNames string
	FamilyName string
	Status     string // active or invited (a disabled account never gets this far)
	Locale     string // the user's preferred language, or "" for the institution's default
	Roles      []Role
	Staff      *Staff
	Student    *Student
	Modules    []string // switched on, core included, in catalogue order
}

// Role is a role assignment the user holds today, with the unit it is over.
type Role struct {
	AssignmentID uuid.UUID
	Role         string // catalogue key, e.g. hod
	Scope        string // institution, faculty, department
	Unit         *Unit  // nil for institution scope
	ValidFrom    time.Time
	ValidTo      *time.Time
	Acting       bool
}

// Unit is the faculty, school or department a role is over.
type Unit struct {
	ID             uuid.UUID
	Type, Code     string
	NameEN, NameFR string
}

type Staff struct {
	StaffNumber string
	Contract    string
	Email       string
}

type Student struct {
	ID          uuid.UUID
	Matricule   string
	Status      string
	Level       int
	ProgrammeID uuid.UUID
	FacultyID   uuid.UUID
}
