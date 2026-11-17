package module

import (
	"context"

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
