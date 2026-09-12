package storage

import (
	"bytes"
	"testing"
)

func TestBlockBuilderAndDecoder_RoundTrip(t *testing.T) {
	builder := NewBlockBuilder(4096)

	// Add sorted entries
	entries := []struct {
		key  string
		val  string
		seq  uint64
		tomb bool
	}{
		{"apple", "red", 10, false},
		{"banana", "yellow", 20, false},
		{"cherry", "darkred", 30, true}, // Tombstone
		{"date", "brown", 40, false},
	}

	for _, e := range entries {
		builder.Add([]byte(e.key), []byte(e.val), e.seq, e.tomb)
	}

	blockBytes := builder.Finish()

	// Decode and verify sequential scan (SeekToFirst + Next)
	decoder, err := NewBlockDecoder(blockBytes)
	if err != nil {
		t.Fatalf("failed to create decoder: %v", err)
	}

	i := 0
	for decoder.SeekToFirst(); decoder.Valid(); decoder.Next() {
		expected := entries[i]
		if !bytes.Equal(decoder.Key(), []byte(expected.key)) {
			t.Errorf("entry %d: expected key %s, got %s", i, expected.key, string(decoder.Key()))
		}
		if !bytes.Equal(decoder.Value(), []byte(expected.val)) {
			t.Errorf("entry %d: expected val %s, got %s", i, expected.val, string(decoder.Value()))
		}
		if decoder.Seq() != expected.seq {
			t.Errorf("entry %d: expected seq %d, got %d", i, expected.seq, decoder.Seq())
		}
		if decoder.IsTombstone() != expected.tomb {
			t.Errorf("entry %d: expected tombstone %v, got %v", i, expected.tomb, decoder.IsTombstone())
		}
		i++
	}

	if i != len(entries) {
		t.Errorf("expected %d entries, iterated %d", len(entries), i)
	}
}

func TestBlockDecoder_Seek(t *testing.T) {
	builder := NewBlockBuilder(4096)
	builder.Add([]byte("alpha"), []byte("v1"), 1, false)
	builder.Add([]byte("gamma"), []byte("v2"), 2, false)
	builder.Add([]byte("omega"), []byte("v3"), 3, false)

	blockBytes := builder.Finish()
	decoder, err := NewBlockDecoder(blockBytes)
	if err != nil {
		t.Fatalf("failed to create decoder: %v", err)
	}

	// 1. Exact match Seek
	found, err := decoder.Seek([]byte("gamma"))
	if err != nil || !found {
		t.Fatalf("failed to seek gamma: err=%v, found=%v", err, found)
	}
	if !bytes.Equal(decoder.Key(), []byte("gamma")) || !bytes.Equal(decoder.Value(), []byte("v2")) {
		t.Errorf("unexpected key/val on seek: %s=%s", string(decoder.Key()), string(decoder.Value()))
	}

	// 2. Non-existent intermediate key (should land on next higher key: omega)
	found, err = decoder.Seek([]byte("beta"))
	if err != nil || !found {
		t.Fatalf("failed to seek beta: err=%v, found=%v", err, found)
	}
	if !bytes.Equal(decoder.Key(), []byte("gamma")) {
		t.Errorf("expected to land on gamma, got %s", string(decoder.Key()))
	}

	// 3. Seek beyond max key
	found, err = decoder.Seek([]byte("zeta"))
	if err != nil || found {
		t.Errorf("expected not found for zeta, got found=%v err=%v", found, err)
	}
}
