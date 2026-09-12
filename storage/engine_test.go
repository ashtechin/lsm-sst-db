package storage

import (
	"bytes"
	"testing"
)

func TestEngine_BasicPutGetDelete(t *testing.T) {
	dir := t.TempDir()
	// Set a large limit so it doesn't flush during this basic test
	engine, err := Open(dir, 1024*1024)
	if err != nil {
		t.Fatalf("failed to open engine: %v", err)
	}
	defer engine.Close()

	// 1. Put a value
	key := []byte("hello")
	val := []byte("world")
	if err := engine.Put(key, val); err != nil {
		t.Fatalf("failed to put: %v", err)
	}

	// 2. Get the value
	got, found, err := engine.Get(key)
	if err != nil || !found {
		t.Fatalf("expected to find key, got error: %v", err)
	}
	if !bytes.Equal(got, val) {
		t.Errorf("expected %s, got %s", val, got)
	}

	// 3. Delete the value
	if err := engine.Delete(key); err != nil {
		t.Fatalf("failed to delete: %v", err)
	}

	// 4. Verify it's gone (tombstone)
	_, found, err = engine.Get(key)
	if err != nil {
		t.Fatalf("unexpected error on get: %v", err)
	}
	if found {
		t.Errorf("expected key to be deleted")
	}
}

func TestEngine_FlushAndRecovery(t *testing.T) {
	dir := t.TempDir()

	// Set a very small limit (e.g., 50 bytes) to force a background flush quickly
	limit := uint64(50)
	engine, err := Open(dir, limit)
	if err != nil {
		t.Fatalf("failed to open engine: %v", err)
	}

	// 1. Write multiple keys to trigger a flush
	kvPairs := map[string]string{
		"apple":  "red",
		"banana": "yellow",
		"grape":  "purple",
		"mango":  "orange",
	}

	for k, v := range kvPairs {
		if err := engine.Put([]byte(k), []byte(v)); err != nil {
			t.Fatalf("failed to put %s: %v", k, err)
		}
	}

	// 2. Close the engine. This will force any remaining data in the active memtable
	// to flush to disk, wait for background flushes to finish, and close file handles.
	if err := engine.Close(); err != nil {
		t.Fatalf("failed to close engine: %v", err)
	}

	// 3. Re-open the engine from the same directory (Recovery)
	engine2, err := Open(dir, limit)
	if err != nil {
		t.Fatalf("failed to reopen engine: %v", err)
	}
	defer engine2.Close()

	// 4. Verify all data was persisted to SSTables and can be read back
	for k, expectedVal := range kvPairs {
		val, found, err := engine2.Get([]byte(k))
		if err != nil {
			t.Fatalf("error getting %s: %v", k, err)
		}
		if !found {
			t.Errorf("expected to find key %s after recovery, but it was missing", k)
		}
		if !bytes.Equal(val, []byte(expectedVal)) {
			t.Errorf("expected value %s for key %s, got %s", expectedVal, k, string(val))
		}
	}

	// Verify that the SSTables list actually has files loaded
	engine2.mu.RLock()
	sstCount := len(engine2.sstables)
	engine2.mu.RUnlock()

	if sstCount == 0 {
		t.Errorf("expected engine to have loaded SSTables from disk, found 0")
	}
}
