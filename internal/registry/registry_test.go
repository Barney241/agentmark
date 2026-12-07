package registry

import "testing"

func TestRegisterTwicePanics(t *testing.T) {
	r := New[int]("thing")
	r.Register("a", 1)
	defer func() {
		if recover() == nil {
			t.Fatal("second Register did not panic")
		}
	}()
	r.Register("a", 2)
}

func TestKeysAreSorted(t *testing.T) {
	r := New[int]("thing")
	r.Register("b", 2)
	r.Register("a", 1)
	if keys := r.Keys(); len(keys) != 2 || keys[0] != "a" || keys[1] != "b" {
		t.Fatalf("keys = %v", keys)
	}
}

func TestSlotSwapsImplementation(t *testing.T) {
	slot := NewSlot("noop")
	slot.Use("real")
	if slot.Get() != "real" {
		t.Fatalf("got %q", slot.Get())
	}
}
