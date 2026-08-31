package wal

import (
	"bytes"
	"testing"

	"github.com/ashtechin/lsm-sst-db/record"
)

func TestWAL_WriteAndReadEntry(t *testing.T) {
	// Create a temporary file for testing
	buf := new(bytes.Buffer)
	wal := New(buf)

	entry := &record.Entry{
		Timestamp: 1234567890,
		Key:       []byte("testKey"),
		Value:     []byte("testValue"),
		IsDelete:  false,
	}

	// Write the entry to the WAL
	err := wal.WriteEntry(entry)
	if err != nil {
		t.Fatalf("Failed to write entry to WAL: %v", err)
	}

	// Read the entry back from the WAL

	readEntry := &record.Entry{}
	err = wal.ReadEntry(readEntry)

	if err != nil {
		t.Fatalf("Failed to read entry from WAL: %v", err)
	}

	// Verify the read entry matches the written entry
	if readEntry.Timestamp != entry.Timestamp ||
		!bytes.Equal(readEntry.Key, entry.Key) ||
		!bytes.Equal(readEntry.Value, entry.Value) ||
		readEntry.IsDelete != entry.IsDelete {
		t.Fatalf("Read entry does not match written entry. Got %+v, want %+v", readEntry, entry)
	}

}
