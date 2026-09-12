package storage

import (
	"bytes"
	"path/filepath"
	"testing"
)

func TestReader_GetAndLookups(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "roundtrip.sst")

	// Prepare mock data: include a tombstone and multiple keys to force block splitting
	iter := &MockIterator{
		data: []KVPair{
			{"apple", "val-apple", 10, false},
			{"banana", "val-banana", 20, false},
			{"cherry", "val-cherry", 30, true}, // Tombstone
			{"date", "val-date", 40, false},
			{"fig", "val-fig", 50, false},
		},
	}

	// Use a tiny block size (80 bytes) to force multiple data blocks
	writer, err := NewWriter(filePath, 80)
	if err != nil {
		t.Fatalf("failed to create writer: %v", err)
	}

	if err := writer.Write(iter); err != nil {
		t.Fatalf("failed to write sst: %v", err)
	}

	// Open the reader
	reader, err := OpenReader(filePath)
	if err != nil {
		t.Fatalf("failed to open reader: %v", err)
	}
	defer reader.file.Close()

	// 1. Test exact lookup
	val, found, err := reader.Get([]byte("banana"))
	if err != nil || !found {
		t.Fatalf("failed to get banana: err=%v, found=%v", err, found)
	}
	if !bytes.Equal(val, []byte("val-banana")) {
		t.Errorf("expected val-banana, got %s", string(val))
	}

	// 2. Test tombstone (should return found = false)
	_, found, err = reader.Get([]byte("cherry"))
	if err != nil {
		t.Fatalf("unexpected error on tombstone lookup: %v", err)
	}
	if found {
		t.Errorf("expected tombstone key 'cherry' to be treated as not found")
	}

	// 3. Test non-existent key between existing keys
	_, found, err = reader.Get([]byte("apricot"))
	if err != nil || found {
		t.Errorf("expected not found for 'apricot', got found=%v err=%v", found, err)
	}

	// 4. Test key smaller than all records
	_, found, err = reader.Get([]byte("aardvark"))
	if err != nil || found {
		t.Errorf("expected not found for 'aardvark', got found=%v", found)
	}

	// 5. Test key larger than all records
	_, found, err = reader.Get([]byte("zebra"))
	if err != nil || found {
		t.Errorf("expected not found for 'zebra', got found=%v", found)
	}
}
