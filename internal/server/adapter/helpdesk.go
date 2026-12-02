package adapter

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/roles"
	"unisys/internal/lifecycle/student"
	"unisys/internal/operations/helpdesk"
)

// HelpdeskStudents adapts student.Directory and programme.Directory → helpdesk.Students: where a
// student studies decides which office answers.
func HelpdeskStudents(s *student.Directory, p *programme.Directory) helpdesk.Students {
	return helpdeskStudents{s: s, p: p}
}

type helpdeskStudents struct {
	s *student.Directory
	p *programme.Directory
}

func (h helpdeskStudents) ForPerson(ctx context.Context, person uuid.UUID) (helpdesk.Student, error) {
	st, err := h.s.ForPerson(ctx, person)
	if err != nil {
		return helpdesk.Student{}, err
	}
	if st == nil {
		return helpdesk.Student{}, helpdesk.ErrUnknownStudent
	}
	out, err := h.Students(ctx, []uuid.UUID{st.ID})
	if err != nil {
		return helpdesk.Student{}, err
	}
	x, ok := out[st.ID]
	if !ok {
		return helpdesk.Student{}, helpdesk.ErrUnknownStudent
	}
	return x, nil
}

func (h helpdeskStudents) Students(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]helpdesk.Student, error) {
	ps, err := h.s.Profiles(ctx, ids)
	if err != nil {
		return nil, err
	}
	progs := map[uuid.UUID]programme.Programme{}
	out := make(map[uuid.UUID]helpdesk.Student, len(ps))
	for _, p := range ps {
		prog, ok := progs[p.ProgrammeID]
		if !ok {
			if prog, err = h.p.Get(ctx, p.ProgrammeID); err != nil {
				return nil, err
			}
			progs[p.ProgrammeID] = prog
		}
		out[p.ID] = helpdesk.Student{ID: p.ID, FacultyID: p.FacultyID, DepartmentID: prog.DepartmentID, Name: p.Name, Matricule: p.Matricule,
			Programme: prog.Code + " · " + prog.NameEN, Level: p.Level}
	}
	return out, nil
}

// HelpdeskStaff adapts roles.Directory → helpdesk.Staff.
func HelpdeskStaff(d *roles.Directory) helpdesk.Staff { return helpdeskStaff{d} }

type helpdeskStaff struct{ d *roles.Directory }

func (s helpdeskStaff) Names(ctx context.Context, users []uuid.UUID) (map[uuid.UUID]string, error) {
	return s.d.Names(ctx, users)
}

func (s helpdeskStaff) Holders(ctx context.Context, role string) ([]helpdesk.Holder, error) {
	hs, err := s.d.HoldersOf(ctx, role)
	if err != nil {
		return nil, err
	}
	out := make([]helpdesk.Holder, 0, len(hs))
	for _, h := range hs {
		out = append(out, helpdesk.Holder{UserID: h.UserID, Name: strings.TrimSpace(h.Name()), Role: h.Role,
			Scope: access.ScopeType(h.Scope), ScopeID: h.ScopeID})
	}
	return out, nil
}

// HelpdeskRoles is the roles catalogue as helpdesk.Roles.
func HelpdeskRoles() helpdesk.Roles { return helpdeskRoles{} }

type helpdeskRoles struct{}

func (helpdeskRoles) Catalogue() []helpdesk.RoleOption {
	out := make([]helpdesk.RoleOption, 0, len(roles.Catalogue))
	for _, r := range roles.Catalogue {
		out = append(out, helpdesk.RoleOption{Key: r.Key, Scope: access.ScopeType(r.Scope)})
	}
	return out
}
