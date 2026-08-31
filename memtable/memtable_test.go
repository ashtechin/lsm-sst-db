package memtable

import (
	"bytes"
	"testing"
)

func TestMemtable_BasicOperations(t *testing.T) {
	mem := NewMemtable(42)

	if mem.ID() != 42 {
		t.Fatalf("expected ID 42, got %d", mem.ID())
	}
	if mem.IsReadOnly() {
		t.Fatalf("new memtable should not be read-only")
	}
	if mem.SizeBytes() != 0 {
		t.Fatalf("expected initial size 0, got %d", mem.SizeBytes())
	}

	// 1. Put
	key := []byte("user:1")
	val := []byte("alice")
	if err := mem.Put(key, val, 1); err != nil {
		t.Fatalf("unexpected put error: %v", err)
	}

	if mem.SizeBytes() == 0 {
		t.Fatalf("expected size to increase after Put")
	}

	// 2. Get active
	gotVal, found, isTomb := mem.Get(key)
	if !found || isTomb || !bytes.Equal(gotVal, val) {
		t.Fatalf("expected alice, got found=%v tomb=%v val=%s", found, isTomb, string(gotVal))
	}

	// 3. Delete (tombstone)
	if err := mem.Delete(key, 2); err != nil {
		t.Fatalf("unexpected delete error: %v", err)
	}

	gotVal, found, isTomb = mem.Get(key)
	if !found || !isTomb || gotVal != nil {
		t.Fatalf("expected tombstone, got found=%v tomb=%v val=%v", found, isTomb, gotVal)
	}
}

func TestMemtable_ReadOnlyProtection(t *testing.T) {
	mem := NewMemtable(101)

	// Insert initial data while mutable
	key := []byte("config:timeout")
	val := []byte("5000ms")
	if err := mem.Put(key, val, 1); err != nil {
		t.Fatalf("put failed: %v", err)
	}

	// Freeze table
	mem.MarkReadOnly()

	if !mem.IsReadOnly() {
		t.Fatalf("expected IsReadOnly to be true")
	}

	// 1. Writes must fail
	if err := mem.Put([]byte("new_key"), []byte("data"), 2); err == nil {
		t.Fatalf("expected error when putting into read-only memtable")
	}

	// 2. Deletes must fail
	if err := mem.Delete(key, 3); err == nil {
		t.Fatalf("expected error when deleting from read-only memtable")
	}

	// 3. Reads must still succeed
	gotVal, found, isTomb := mem.Get(key)
	if !found || isTomb || !bytes.Equal(gotVal, val) {
		t.Fatalf("expected read-only memtable to serve reads, got val=%s", string(gotVal))
	}

	// 4. Iterator must still work
	iter := mem.NewIterator()
	iter.SeekToFirst()
	if !iter.Valid() || !bytes.Equal(iter.Key(), key) || !bytes.Equal(iter.Value(), val) {
		t.Fatalf("expected iterator over read-only memtable to work")
	}
}
