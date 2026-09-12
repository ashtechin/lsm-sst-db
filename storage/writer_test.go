package storage

import (
	"os"
	"path/filepath"
	"testing"
)

// MockIterator implements the storage.Iterator interface for testing
type MockIterator struct {
	data  []KVPair
	index int
}

type KVPair struct {
	key  string
	val  string
	seq  uint64
	tomb bool
}

func (m *MockIterator) SeekToFirst() {
	m.index = 0
}

func (m *MockIterator) Valid() bool {
	return m.index >= 0 && m.index < len(m.data)
}

func (m *MockIterator) Next() {
	m.index++
}

func (m *MockIterator) Key() []byte {
	return []byte(m.data[m.index].key)
}

func (m *MockIterator) Value() []byte {
	return []byte(m.data[m.index].val)
}

func (m *MockIterator) TimestampCounter() uint64 {
	return m.data[m.index].seq
}

func (m *MockIterator) IsDeleted() bool {
	return m.data[m.index].tomb
}

func TestWriter_WritesValidSSTable(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "test.sst")

	iter := &MockIterator{
		data: []KVPair{
			{"apple", "fruit-a", 1, false},
			{"banana", "fruit-b", 2, false},
			{"cherry", "fruit-c", 3, false},
			{"date", "fruit-d", 4, false},
		},
	}

	// Use a small block size (e.g., 100 bytes) to force multiple blocks
	writer, err := NewWriter(filePath, 100)
	if err != nil {
		t.Fatalf("failed to create writer: %v", err)
	}

	err = writer.Write(iter)
	if err != nil {
		t.Fatalf("failed to write sst: %v", err)
	}

	// Verify file exists and is non-empty
	info, err := os.Stat(filePath)
	if err != nil {
		t.Fatalf("failed to stat written sst file: %v", err)
	}

	if info.Size() == 0 {
		t.Errorf("expected non-empty sst file")
	}
}
