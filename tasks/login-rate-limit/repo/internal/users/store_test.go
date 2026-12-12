package users_test

import (
	"errors"
	"testing"
	"time"

	"github.com/acmehq/accounts/internal/password"
	"github.com/acmehq/accounts/internal/users"
)

func newStore(t *testing.T) *users.Store {
	t.Helper()
	return users.NewStore(password.Hasher{Iterations: 1000})
}

func TestCreateNormalizesUsername(t *testing.T) {
	store := newStore(t)
	created, err := store.Create("  Alice ", "Alice", "secret-1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if created.Username != "alice" {
		t.Fatalf("username = %q", created.Username)
	}
	if _, err := store.Create("ALICE", "Other", "secret-2", time.Now()); !errors.Is(err, users.ErrDuplicate) {
		t.Fatalf("err = %v, want ErrDuplicate", err)
	}
}

func TestAuthenticate(t *testing.T) {
	store := newStore(t)
	store.Create("bob", "Bob", "builder", time.Now())
	if _, ok, err := store.Authenticate("BOB", "builder"); err != nil || !ok {
		t.Fatalf("ok = %v, err = %v", ok, err)
	}
	if _, ok, _ := store.Authenticate("bob", "wrong"); ok {
		t.Fatal("wrong password accepted")
	}
	if _, ok, err := store.Authenticate("nobody", "builder"); ok || err != nil {
		t.Fatalf("unknown user: ok = %v, err = %v", ok, err)
	}
}
