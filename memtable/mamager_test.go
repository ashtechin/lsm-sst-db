package memtable

import (
	"bytes"
	"testing"
)

func TestManager_BasicPutGetDelete(t *testing.T) {
	// Set large threshold so no rotation occurs during basic ops
	mgr := NewManager(1024 * 1024)

	// 1. Put
	key := []byte("user:alpha")
	val := []byte("active_data")
	if err := mgr.Put(key, val, 1); err != nil {
		t.Fatalf("put failed: %v", err)
	}

	// 2. Get active
	gotVal, found, isTomb := mgr.Get(key)
	if !found || isTomb || !bytes.Equal(gotVal, val) {
		t.Fatalf("expected active_data, got found=%v tomb=%v val=%s", found, isTomb, string(gotVal))
	}

	// 3. Delete
	if err := mgr.Delete(key, 2); err != nil {
		t.Fatalf("delete failed: %v", err)
	}

	gotVal, found, isTomb = mgr.Get(key)
	if !found || !isTomb || gotVal != nil {
		t.Fatalf("expected tombstone, got found=%v tomb=%v val=%v", found, isTomb, gotVal)
	}

	// 4. Missing key
	gotVal, found, isTomb = mgr.Get([]byte("non_existent"))
	if found || isTomb || gotVal != nil {
		t.Fatalf("expected not found, got found=%v tomb=%v val=%v", found, isTomb, gotVal)
	}
}

func TestManager_AutoRotationAndFlushLifecycle(t *testing.T) {
	// Small threshold (64 bytes) to force rotation after a couple writes
	threshold := uint64(64)
	mgr := NewManager(threshold)

	key1 := []byte("k1")
	val1 := []byte("value_one_long_enough_to_take_space")
	if err := mgr.Put(key1, val1, 1); err != nil {
		t.Fatalf("first put failed: %v", err)
	}

	// At this point, no rotation has happened yet
	if mgr.GetFlushable() != nil {
		t.Fatalf("expected immutable to be nil before size threshold is reached")
	}

	key2 := []byte("k2")
	val2 := []byte("value_two_long_enough_to_take_space")
	// Second write pushes active over 64 bytes
	if err := mgr.Put(key2, val2, 2); err != nil {
		t.Fatalf("second put failed: %v", err)
	}

	// Trigger rotation with a third write
	key3 := []byte("k3")
	val3 := []byte("value_three_in_new_active")
	if err := mgr.Put(key3, val3, 3); err != nil {
		t.Fatalf("third put failed: %v", err)
	}

	// 1. Verify rotation occurred: immutable must now exist
	flushable := mgr.GetFlushable()
	if flushable == nil {
		t.Fatalf("expected flushable immutable table after crossing threshold")
	}
	if flushable.ID() != 1 {
		t.Fatalf("expected immutable ID to be 1, got %d", flushable.ID())
	}
	if !flushable.IsReadOnly() {
		t.Fatalf("immutable table must be marked read-only")
	}

	// 2. Verify Read Routing across both Active and Immutable:
	// k1/k2 are in immutable, k3 is in active
	gotVal, found, isTomb := mgr.Get(key1)
	if !found || isTomb || !bytes.Equal(gotVal, val1) {
		t.Fatalf("failed to read k1 from immutable memtable")
	}

	gotVal, found, isTomb = mgr.Get(key3)
	if !found || isTomb || !bytes.Equal(gotVal, val3) {
		t.Fatalf("failed to read k3 from active memtable")
	}

	// 3. Complete Flush Lifecycle
	mgr.CompleteFlush(flushable.ID())

	// 4. Verify immutable is cleared from memory
	if mgr.GetFlushable() != nil {
		t.Fatalf("expected immutable to be nil after CompleteFlush")
	}

	// Active key (k3) must still exist
	gotVal, found, isTomb = mgr.Get(key3)
	if !found || isTomb || !bytes.Equal(gotVal, val3) {
		t.Fatalf("active key k3 should still be found")
	}
}
