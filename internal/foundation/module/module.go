// Package module is what a school bought and switched on (A-01 step 4, M30). The catalogue
// is fixed in code (Module Catalogue). Each school has a licence per module (set by us at
// provisioning) and switches licensed modules on or off. A switched-off module's endpoints are
// refused and its data hidden, never deleted. Pure rules live in this file.
package module

import (
	"slices"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

// Module is one entry of the Module Catalogue.
type Module struct {
	Code   string
	Group  string // 01 Foundation … 07 People & operations
	NameEN string
	NameFR string
	// Core modules are always on: everything else hangs on them.
	Core bool
	// Needs lists the modules that must be on for this one to work.
	Needs []string
}

const (
	groupFoundation = "foundation"
	groupLifecycle  = "student_lifecycle"
	groupTeaching   = "teaching"
	groupAssessment = "assessment"
	groupFinance    = "finance"
	groupCampus     = "campus_life"
	groupPeople     = "people_operations"
)

// Catalogue is the Module Catalogue, in its order.
var Catalogue = []Module{
	{Code: "M01", Group: groupFoundation, NameEN: "Academic structure", NameFR: "Structure académique", Core: true},
	{Code: "M02", Group: groupFoundation, NameEN: "Programmes & curriculum", NameFR: "Programmes et maquettes", Core: true},
	{Code: "M03", Group: groupFoundation, NameEN: "Course bank", NameFR: "Banque des cours", Core: true},
	{Code: "M04", Group: groupFoundation, NameEN: "Identity & access", NameFR: "Identité et accès", Core: true},
	{Code: "M05", Group: groupLifecycle, NameEN: "Admissions", NameFR: "Admissions"},
	{Code: "M06", Group: groupLifecycle, NameEN: "Enrolment & records", NameFR: "Inscription et dossiers"},
	{Code: "M07", Group: groupLifecycle, NameEN: "Course registration", NameFR: "Inscription aux cours", Needs: []string{"M06"}},
	{Code: "M08", Group: groupLifecycle, NameEN: "Graduation & alumni", NameFR: "Diplomation et anciens", Needs: []string{"M06"}},
	{Code: "M09", Group: groupTeaching, NameEN: "Timetabling", NameFR: "Emplois du temps", Needs: []string{"M07"}},
	{Code: "M10", Group: groupTeaching, NameEN: "Attendance", NameFR: "Présences", Needs: []string{"M07"}},
	{Code: "M11", Group: groupTeaching, NameEN: "Learning space", NameFR: "Espace d'apprentissage", Needs: []string{"M07"}},
	{Code: "M12", Group: groupTeaching, NameEN: "Teaching load & evaluation", NameFR: "Charge d'enseignement et évaluation"},
	{Code: "M13", Group: groupAssessment, NameEN: "CA & marks entry", NameFR: "CC et saisie des notes", Needs: []string{"M07"}},
	{Code: "M14", Group: groupAssessment, NameEN: "Exam sessions", NameFR: "Sessions d'examen", Needs: []string{"M13"}},
	{Code: "M15", Group: groupAssessment, NameEN: "Deliberations & results", NameFR: "Délibérations et résultats", Needs: []string{"M13"}},
	{Code: "M16", Group: groupAssessment, NameEN: "Transcripts & certificates", NameFR: "Relevés et attestations", Needs: []string{"M15"}},
	{Code: "M17", Group: groupFinance, NameEN: "Fees & billing", NameFR: "Frais et facturation", Needs: []string{"M06"}},
	{Code: "M18", Group: groupFinance, NameEN: "Payments", NameFR: "Paiements", Needs: []string{"M17"}},
	{Code: "M19", Group: groupFinance, NameEN: "Bursary & clearance", NameFR: "Économat et quitus", Needs: []string{"M17"}},
	{Code: "M20", Group: groupCampus, NameEN: "Halls & accommodation", NameFR: "Cités et hébergement", Needs: []string{"M06"}},
	{Code: "M21", Group: groupCampus, NameEN: "Library", NameFR: "Bibliothèque"},
	{Code: "M22", Group: groupCampus, NameEN: "Student affairs", NameFR: "Affaires étudiantes", Needs: []string{"M06"}},
	{Code: "M23", Group: groupCampus, NameEN: "Health & counselling", NameFR: "Santé et écoute", Needs: []string{"M06"}},
	{Code: "M24", Group: groupPeople, NameEN: "HR & staff records", NameFR: "RH et dossiers du personnel"},
	{Code: "M25", Group: groupPeople, NameEN: "Research & postgraduate", NameFR: "Recherche et troisième cycle"},
	{Code: "M26", Group: groupPeople, NameEN: "Facilities & venues", NameFR: "Locaux et salles"},
	{Code: "M27", Group: groupPeople, NameEN: "Requests & helpdesk", NameFR: "Demandes et assistance"},
	{Code: "M28", Group: groupPeople, NameEN: "Communications", NameFR: "Communications"},
	{Code: "M29", Group: groupPeople, NameEN: "Reports & analytics", NameFR: "Rapports et analyses"},
	{Code: "M30", Group: groupPeople, NameEN: "Integrations & settings", NameFR: "Intégrations et paramètres", Core: true},
}

// Lookup finds a module of the catalogue.
func Lookup(code string) (Module, bool) {
	i := slices.IndexFunc(Catalogue, func(m Module) bool { return m.Code == code })
	if i < 0 {
		return Module{}, false
	}
	return Catalogue[i], true
}

// Name is the module name in the given locale.
func (m Module) Name(locale string) string {
	if locale == "fr" {
		return m.NameFR
	}
	return m.NameEN
}

// State is what one school bought (Licensed) and switched on (Enabled), non-core modules only.
// Version counts the school's switches.
type State struct {
	Licensed []string
	Enabled  []string
	Version  int
}

// Setting is a catalogue module as one school has it.
type Setting struct {
	Module
	Licensed bool
	Enabled  bool
}

// On is true when the module works for the school: core, or licensed and switched on.
func (s Setting) On() bool { return s.Core || s.Enabled }

// Settings is a school's view of the whole catalogue, in catalogue order.
func Settings(st State) []Setting {
	out := make([]Setting, 0, len(Catalogue))
	for _, m := range Catalogue {
		s := Setting{Module: m, Licensed: m.Core || slices.Contains(st.Licensed, m.Code)}
		s.Enabled = m.Core || (s.Licensed && slices.Contains(st.Enabled, m.Code))
		out = append(out, s)
	}
	return out
}

// ---------- errors ----------

var ErrNotFound = apperr.NotFound("module.not_found")

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"module.not_found", "module.core", "module.not_licensed", "module.needs",
	"module.needed_by", "module.disabled", "module.group_needs", "module.group_not_found"}

// Disabled is returned for a request to a switched-off module's endpoint.
func Disabled(code string) error {
	m, _ := Lookup(code)
	return &apperr.Error{Code: "module.disabled", Status: 403, Params: map[string]any{"module": code, "name": m.NameEN}}
}

// ---------- rules ----------

// Switch checks that module code can be turned on (or off) for a school with these settings:
//   - core modules can't be switched off;
//   - only a licensed module can be switched on, and only when the modules it needs are on;
//   - a module can't be switched off while a module that needs it is on.
//
// It reports whether anything would change.
func Switch(all []Setting, code string, on bool) (changed bool, err error) {
	i := slices.IndexFunc(all, func(s Setting) bool { return s.Code == code })
	if i < 0 {
		return false, ErrNotFound
	}
	s := all[i]
	if s.Core {
		if on {
			return false, nil
		}
		return false, &apperr.Error{Code: "module.core", Status: 409, Params: map[string]any{"module": code}}
	}
	if s.Enabled == on {
		return false, nil
	}
	isOn := func(c string) bool {
		j := slices.IndexFunc(all, func(x Setting) bool { return x.Code == c })
		return j >= 0 && all[j].On()
	}
	if on {
		if !s.Licensed {
			return false, &apperr.Error{Code: "module.not_licensed", Status: 409, Params: map[string]any{"module": code}}
		}
		var missing []string
		for _, n := range s.Needs {
			if !isOn(n) {
				missing = append(missing, n)
			}
		}
		if len(missing) > 0 {
			return false, &apperr.Error{Code: "module.needs", Status: 409, Params: map[string]any{"module": code, "needs": missing}}
		}
		return true, nil
	}
	var dependents []string
	for _, o := range all {
		if o.On() && slices.Contains(o.Needs, code) {
			dependents = append(dependents, o.Code)
		}
	}
	if len(dependents) > 0 {
		return false, &apperr.Error{Code: "module.needed_by", Status: 409, Params: map[string]any{"module": code, "neededBy": dependents}}
	}
	return true, nil
}

// ---------- events ----------

const EventSwitched = "foundation.ModuleSwitched.v1"

var EventTypes = []string{EventSwitched}

// SwitchedEvent: a school switched a module on or off. AggregateID is per school and module.
type SwitchedEvent struct {
	TenantID uuid.UUID `json:"tenantId"`
	Module   string    `json:"module"`
	Enabled  bool      `json:"enabled"`
	Version  int       `json:"version"`
}

var aggregateNS = uuid.MustParse("3a0f8d2e-6c1b-4f7e-9a55-2b8c9d4e1f60")

// AggregateID is stable per school and module, so the event sequence is the row's version.
func AggregateID(tenantID uuid.UUID, code string) uuid.UUID {
	return uuid.NewSHA1(aggregateNS, []byte(tenantID.String()+":"+code))
}

func (e SwitchedEvent) EventType() string      { return EventSwitched }
func (e SwitchedEvent) AggregateID() uuid.UUID { return AggregateID(e.TenantID, e.Module) }
