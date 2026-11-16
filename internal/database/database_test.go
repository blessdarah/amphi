package database

import (
	"context"
	"errors"
	"testing"
)

func TestTxWithoutTenantFailsClosed(t *testing.T) {
	db := &DB{} // no pool: if Tx tried a query it would panic
	called := false
	err := db.Tx(context.Background(), func(context.Context) error { called = true; return nil })
	if !errors.Is(err, ErrNoTenant) || called {
		t.Fatalf("err=%v called=%v", err, called)
	}
}
