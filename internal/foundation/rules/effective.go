package rules

import (
	"slices"

	"github.com/google/uuid"
)

// Source is where one section of the rules in force comes from: the version that sets it, and
// the first year it has applied unchanged (the rules page's "From 2025/26" on each card).
type Source struct {
	VersionID uuid.UUID
	Label     string
	FacultyID *uuid.UUID // set: a faculty override
	Since     int
}

// Effective is what applies in a year: the university rules, with a faculty's override on top
// when a faculty is asked for. Sections is empty before any rules are approved for that year.
type Effective struct {
	Year      int
	FacultyID *uuid.UUID
	Rules     Rules
	Sources   map[Section]Source
}

// Resolve works out the rules in force in a year from every approved version (any order).
func Resolve(approved []Version, faculty *uuid.UUID, year int) Effective {
	out := Effective{Year: year, FacultyID: faculty, Sources: map[Section]Source{}}
	uni := inForce(approved, nil, year)
	if len(uni) == 0 {
		return out
	}
	out.Rules = uni[len(uni)-1].Rules
	for _, s := range Sections {
		if out.Rules.Has(s) {
			out.Sources[s] = source(uni, s)
		}
	}
	if faculty == nil {
		return out
	}
	fac := inForce(approved, faculty, year)
	if len(fac) == 0 {
		return out
	}
	override := fac[len(fac)-1].Rules
	out.Rules = Merge(out.Rules, override)
	for _, s := range override.Present() {
		out.Sources[s] = source(fac, s)
	}
	return out
}

// inForce is a scope's approved versions with a year up to year, oldest first.
func inForce(approved []Version, scope *uuid.UUID, year int) []Version {
	var out []Version
	for _, v := range approved {
		if v.Status == StatusApproved && v.SameScope(scope) && v.FromYear <= year {
			out = append(out, v)
		}
	}
	sortByYear(out)
	return out
}

// source: the newest version sets s; walk back while earlier versions set it the same way.
func source(vs []Version, s Section) Source {
	last := vs[len(vs)-1]
	since := last.FromYear
	for i := len(vs) - 2; i >= 0 && Same(vs[i].Rules, last.Rules, s); i-- {
		since = vs[i].FromYear
	}
	return Source{VersionID: last.ID, Label: last.Label(), FacultyID: last.FacultyID, Since: since}
}

func sortByYear(vs []Version) {
	slices.SortStableFunc(vs, func(a, b Version) int { return a.FromYear - b.FromYear })
}

// Previous is the approved version of v's scope that v replaces: the newest one starting no
// later than v (not v itself). ok false: v is the scope's first.
func Previous(approved []Version, v Version) (Version, bool) {
	var best Version
	ok := false
	for _, a := range approved {
		if a.ID == v.ID || !a.SameScope(v.FacultyID) || a.FromYear > v.FromYear {
			continue
		}
		if !ok || a.FromYear > best.FromYear {
			best, ok = a, true
		}
	}
	return best, ok
}

// Base is the university version an override for year sits on. ok false: none is approved.
func Base(approved []Version, year int) (Version, bool) {
	uni := inForce(approved, nil, year)
	if len(uni) == 0 {
		return Version{}, false
	}
	return uni[len(uni)-1], true
}
