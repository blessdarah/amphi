package module

import (
	"context"
	"slices"

	"unisys/internal/access"
	"unisys/internal/audit"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/tenancy"
)

type Deps struct {
	Tx     Tx
	Store  Store
	Access access.Authorizer
	Cache  TenantCache // may be nil
}

// Service lists and switches a school's modules (A-01 step 4). Anyone signed in reads the list
// (the console builds its menu from it); only module.manage (the system administrator) switches.
type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// List is the whole catalogue as this school has it.
func (s *Service) List(ctx context.Context) ([]Setting, error) {
	if a, ok := actor.From(ctx); !ok || a.Kind != actor.KindUser {
		return nil, apperr.Unauthorized()
	}
	var out []Setting
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		st, err := s.d.Store.State(ctx)
		out = Settings(st)
		return err
	})
	return out, err
}

// Switch turns a module on or off, with an optional reason for the audit log. Switching to the
// state it is already in changes nothing and succeeds. Its data is never deleted: switched off,
// it is only hidden, and switching it on again brings it back.
func (s *Service) Switch(ctx context.Context, code string, on bool, reason string) (Setting, error) {
	var out Setting
	var changed bool
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.ModuleManage, access.Resource{Type: "tenant"}); err != nil {
			return err
		}
		if err := s.d.Store.Lock(ctx); err != nil {
			return err
		}
		st, err := s.d.Store.State(ctx)
		if err != nil {
			return err
		}
		all := Settings(st)
		if changed, err = Switch(all, code, on); err != nil {
			return err
		}
		before := find(all, code)
		if !changed {
			out = before
			return nil
		}
		v, err := s.d.Store.SetEnabled(ctx, code, on)
		if err != nil {
			return err
		}
		if v == 0 { // the row changed between our read and write: impossible under the lock
			return apperr.Conflict(apperr.CodeConflict)
		}
		out = before
		out.Enabled = on
		t, _ := tenancy.From(ctx)
		action := "module.disable"
		if on {
			action = "module.enable"
		}
		if err := audit.Record(ctx, action, "module", AggregateID(t.ID, code), before, out, reason); err != nil {
			return err
		}
		return outbox.Publish(ctx, SwitchedEvent{TenantID: t.ID, Module: code, Enabled: on, Version: v}, int64(v))
	})
	if err == nil && changed && s.d.Cache != nil {
		if t, ok := tenancy.From(ctx); ok {
			s.d.Cache.Forget(t.ID)
		}
	}
	return out, err
}

func find(all []Setting, code string) Setting {
	for _, s := range all {
		if s.Code == code {
			return s
		}
	}
	return Setting{}
}

// Groups is the school's view of the wizard's module groups (A-01 step 5).
func (s *Service) Groups(ctx context.Context) ([]GroupSetting, error) {
	if a, ok := actor.From(ctx); !ok || a.Kind != actor.KindUser {
		return nil, apperr.Unauthorized()
	}
	var out []GroupSetting
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		st, err := s.d.Store.State(ctx)
		out = GroupSettings(st)
		return err
	})
	return out, err
}

// SetGroups switches the wizard's groups so exactly those in on are on (required ones always).
// Every module switch is audited and announced like a single Switch; all or nothing.
func (s *Service) SetGroups(ctx context.Context, on []string, reason string) ([]GroupSetting, error) {
	var out []GroupSetting
	var changed bool
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.ModuleManage, access.Resource{Type: "tenant"}); err != nil {
			return err
		}
		if err := s.d.Store.Lock(ctx); err != nil {
			return err
		}
		st, err := s.d.Store.State(ctx)
		if err != nil {
			return err
		}
		plan, err := PlanGroups(st, on)
		if err != nil {
			return err
		}
		t, _ := tenancy.From(ctx)
		for _, c := range plan {
			before := find(Settings(st), c.Module)
			v, err := s.d.Store.SetEnabled(ctx, c.Module, c.On)
			if err != nil {
				return err
			}
			if v == 0 {
				return apperr.Conflict(apperr.CodeConflict)
			}
			after := before
			after.Enabled = c.On
			action := "module.disable"
			if c.On {
				action = "module.enable"
				st.Enabled = append(st.Enabled, c.Module)
			} else {
				st.Enabled = slices.DeleteFunc(st.Enabled, func(x string) bool { return x == c.Module })
			}
			if err := audit.Record(ctx, action, "module", AggregateID(t.ID, c.Module), before, after, reason); err != nil {
				return err
			}
			if err := outbox.Publish(ctx, SwitchedEvent{TenantID: t.ID, Module: c.Module, Enabled: c.On, Version: v}, int64(v)); err != nil {
				return err
			}
			changed = true
		}
		out = GroupSettings(st)
		return nil
	})
	if err == nil && changed && s.d.Cache != nil {
		if t, ok := tenancy.From(ctx); ok {
			s.d.Cache.Forget(t.ID)
		}
	}
	return out, err
}
