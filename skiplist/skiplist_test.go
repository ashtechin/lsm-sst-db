package skiplist

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"
)

func TestSkipList_MvccAndTombstones(t *testing.T) {
	sl := NewSkipList()
	key := []byte("user:1001")

	// 1. Initial write
	sl.Put(key, []byte("Alice"), 1)
	val, found, isTomb := sl.Get(key)
	if !found || isTomb || !bytes.Equal(val, []byte("Alice")) {
		t.Fatalf("expected 'Alice', got val=%s, found=%v, isTomb=%v", val, found, isTomb)
	}

	// 2. MVCC Overwrite (newer sequence number must win)
	sl.Put(key, []byte("Alice Cooper"), 2)
	val, found, isTomb = sl.Get(key)
	if !found || isTomb || !bytes.Equal(val, []byte("Alice Cooper")) {
		t.Fatalf("expected 'Alice Cooper', got val=%s, found=%v, isTomb=%v", val, found, isTomb)
	}

	// 3. Delete (Tombstone must mask previous active versions)
	sl.Delete(key, 3)
	val, found, isTomb = sl.Get(key)
	if !found || !isTomb || val != nil {
		t.Fatalf("expected tombstone record, got val=%s, found=%v, isTomb=%v", val, found, isTomb)
	}

	// 4. Resurrect key with higher sequence number
	sl.Put(key, []byte("Alice Revived"), 4)
	val, found, isTomb = sl.Get(key)
	if !found || isTomb || !bytes.Equal(val, []byte("Alice Revived")) {
		t.Fatalf("expected 'Alice Revived', got val=%s, found=%v, isTomb=%v", val, found, isTomb)
	}
}

func TestSkipList_Iterator_SeekAndTraversal(t *testing.T) {
	sl := NewSkipList()

	// Insert unordered keys
	entries := []struct {
		key []byte
		val []byte
		seq uint64
	}{
		{[]byte("key_c"), []byte("val_c"), 1},
		{[]byte("key_a"), []byte("val_a"), 2},
		{[]byte("key_e"), []byte("val_e"), 3},
		{[]byte("key_b"), []byte("val_b"), 4},
		{[]byte("key_d"), []byte("val_d"), 5},
	}

	for _, e := range entries {
		sl.Put(e.key, e.val, e.seq)
	}

	// 1. Test SeekToFirst and full sorted traversal
	expectedOrder := []string{"key_a", "key_b", "key_c", "key_d", "key_e"}
	iter := sl.NewIterator()

	idx := 0
	for iter.SeekToFirst(); iter.Valid(); iter.Next() {
		if idx >= len(expectedOrder) {
			t.Fatalf("iterator returned more items than expected")
		}
		if string(iter.Key()) != expectedOrder[idx] {
			t.Fatalf("expected key %s at position %d, got %s", expectedOrder[idx], idx, string(iter.Key()))
		}
		idx++
	}
	if idx != len(expectedOrder) {
		t.Fatalf("expected %d items traversed, got %d", len(expectedOrder), idx)
	}

	// 2. Test Seek on exact key
	iter.Seek([]byte("key_c"))
	if !iter.Valid() || string(iter.Key()) != "key_c" {
		t.Fatalf("expected to land on 'key_c', got valid=%v, key=%s", iter.Valid(), string(iter.Key()))
	}

	// 3. Test Seek on non-existent middle key (should jump to next highest: "key_d")
	iter.Seek([]byte("key_c_extra"))
	if !iter.Valid() || string(iter.Key()) != "key_d" {
		t.Fatalf("expected to land on 'key_d', got valid=%v, key=%s", iter.Valid(), string(iter.Key()))
	}

	// 4. Test Seek past all keys
	iter.Seek([]byte("key_z"))
	if iter.Valid() {
		t.Fatalf("expected invalid iterator when seeking past the end, got key=%s", string(iter.Key()))
	}
}

func TestSkipList_EmptyValue(t *testing.T) {
	sl := NewSkipList()
	key := []byte("key_1")
	value := []byte("")

	sl.Put(key, value, 1)
	val, found, isTomb := sl.Get(key)

	// Fail if not found, OR if falsely marked as a tombstone, OR if len != 0
	if !found || isTomb || len(val) != 0 {
		t.Fatalf("expected active empty value (found=true, tombstone=false, len=0), got found=%v, isTomb=%v, len=%d",
			found, isTomb, len(val))
	}
}

func TestSkipList_Iterator_VersionOrdering(t *testing.T) {
	sl := NewSkipList()

	// Insert entries with identical key but different sequence numbers
	entries := []struct {
		key []byte
		val []byte
		seq uint64
	}{
		{[]byte("key_a"), []byte("val_c"), 1},
		{[]byte("key_a"), []byte("val_a"), 2},
		{[]byte("key_a"), []byte("val_e"), 3},
		{[]byte("key_a"), []byte("val_b"), 4},
		{[]byte("key_a"), []byte("val_d"), 5},
	}

	for _, e := range entries {
		sl.Put(e.key, e.val, e.seq)
	}

	iter := sl.NewIterator()
	iter.SeekToFirst()

	// Expected order: Identical keys must sort by Counter DESC (5 -> 4 -> 3 -> 2 -> 1)
	expected := []struct {
		seq uint64
		val string
	}{
		{5, "val_d"},
		{4, "val_b"},
		{3, "val_e"},
		{2, "val_a"},
		{1, "val_c"},
	}

	for i, exp := range expected {
		if !iter.Valid() {
			t.Fatalf("at index %d: expected iterator to be valid, but got exhausted", i)
		}

		if string(iter.Key()) != "key_a" {
			t.Errorf("at index %d: expected key 'key_a', got '%s'", i, string(iter.Key()))
		}

		if iter.TimestampCounter() != exp.seq {
			t.Errorf("at index %d: expected seq %d, got %d", i, exp.seq, iter.TimestampCounter())
		}

		if string(iter.Value()) != exp.val {
			t.Errorf("at index %d: expected val '%s', got '%s'", i, exp.val, string(iter.Value()))
		}

		iter.Next()
	}

	// Verify the iterator is exhausted after the 5th element
	if iter.Valid() {
		t.Fatalf("expected iterator to be exhausted, but landed on key='%s', seq=%d",
			string(iter.Key()), iter.TimestampCounter())
	}
}

func TestSkipList_EmptyList_Boundaries(t *testing.T) {
	sl := NewSkipList()

	// 1. Get on empty list
	val, found, isTomb := sl.Get([]byte("missing_key"))
	if found || isTomb || val != nil {
		t.Fatalf("expected not found on empty list, got found=%v, isTomb=%v, val=%v", found, isTomb, val)
	}

	// 2. Iterator SeekToFirst on empty list
	iter := sl.NewIterator()
	iter.SeekToFirst()
	if iter.Valid() {
		t.Fatalf("expected iterator to be invalid on empty list SeekToFirst")
	}

	// 3. Iterator Seek on empty list
	iter.Seek([]byte("any_key"))
	if iter.Valid() {
		t.Fatalf("expected iterator to be invalid on empty list Seek")
	}
}

func TestSkipList_Seek_BeforeLowestKey(t *testing.T) {
	sl := NewSkipList()

	sl.Put([]byte("cat"), []byte("value_cat"), 1)
	sl.Put([]byte("dog"), []byte("value_dog"), 2)
	sl.Put([]byte("elephant"), []byte("value_elephant"), 3)

	iter := sl.NewIterator()

	// Seek to a key smaller than "cat"
	iter.Seek([]byte("ant"))
	if !iter.Valid() {
		t.Fatalf("expected iterator to be valid when seeking 'ant'")
	}
	if string(iter.Key()) != "cat" {
		t.Fatalf("expected seek('ant') to land on 'cat', got '%s'", string(iter.Key()))
	}
	if string(iter.Value()) != "value_cat" {
		t.Fatalf("expected value 'value_cat', got '%s'", string(iter.Value()))
	}

	// Seek to a key strictly between "cat" and "dog"
	iter.Seek([]byte("cow"))
	if !iter.Valid() || string(iter.Key()) != "dog" {
		t.Fatalf("expected seek('cow') to land on 'dog', got valid=%v key='%s'", iter.Valid(), string(iter.Key()))
	}
}

func TestSkipList_Iterator_TombstoneDetection(t *testing.T) {
	sl := NewSkipList()

	sl.Put([]byte("key1"), []byte("val1"), 1)
	sl.Delete([]byte("key2"), 2)
	sl.Put([]byte("key3"), []byte("val3"), 3)

	iter := sl.NewIterator()
	iter.SeekToFirst()

	// 1. First record: key1 (Put)
	if !iter.Valid() || string(iter.Key()) != "key1" || iter.IsDeleted() || string(iter.Value()) != "val1" {
		t.Fatalf("expected key1 active record, got key=%s deleted=%v val=%s", string(iter.Key()), iter.IsDeleted(), string(iter.Value()))
	}

	// 2. Second record: key2 (Delete / Tombstone)
	iter.Next()
	if !iter.Valid() || string(iter.Key()) != "key2" || !iter.IsDeleted() || len(iter.Value()) != 0 {
		t.Fatalf("expected key2 tombstone record, got key=%s deleted=%v valLen=%d", string(iter.Key()), iter.IsDeleted(), len(iter.Value()))
	}

	// 3. Third record: key3 (Put)
	iter.Next()
	if !iter.Valid() || string(iter.Key()) != "key3" || iter.IsDeleted() || string(iter.Value()) != "val3" {
		t.Fatalf("expected key3 active record, got key=%s deleted=%v val=%s", string(iter.Key()), iter.IsDeleted(), string(iter.Value()))
	}

	// 4. End of list
	iter.Next()
	if iter.Valid() {
		t.Fatalf("expected iterator exhaustion")
	}
}

func TestSkipList_RandomStressAndOrdering(t *testing.T) {
	sl := NewSkipList()
	const numEntries = 1000

	type record struct {
		key []byte
		val []byte
		seq uint64
	}

	inserted := make([]record, numEntries)

	// Insert randomized keys with randomized sequence numbers
	for i := 0; i < numEntries; i++ {
		// Use a limited key pool to force version collisions (key:000 to key:199)
		key := []byte(fmt.Sprintf("key:%03d", rand.IntN(200)))
		val := []byte(fmt.Sprintf("val:%d", i))
		seq := uint64(i + 1)

		inserted[i] = record{key: key, val: val, seq: seq}
		sl.Put(key, val, seq)
	}

	// Verify size tracking accumulated bytes
	if sl.SizeBytes <= 0 {
		t.Fatalf("expected SizeBytes > 0, got %d", sl.SizeBytes)
	}

	// Scan through the entire SkipList using Level 0
	iter := sl.NewIterator()
	iter.SeekToFirst()

	var prevKey []byte
	var prevSeq uint64
	totalCount := 0

	for ; iter.Valid(); iter.Next() {
		currKey := iter.Key()
		currSeq := iter.TimestampCounter()

		if totalCount > 0 {
			cmp := bytes.Compare(prevKey, currKey)
			if cmp > 0 {
				t.Fatalf("ordering violation: key '%s' appeared after '%s'", string(currKey), string(prevKey))
			} else if cmp == 0 {
				// Same key must be ordered descending by sequence number
				if currSeq >= prevSeq {
					t.Fatalf("MVCC ordering violation for key '%s': seq %d appeared after seq %d (must be DESC)",
						string(currKey), currSeq, prevSeq)
				}
			}
		}

		prevKey = make([]byte, len(currKey))
		copy(prevKey, currKey)
		prevSeq = currSeq
		totalCount++
	}

	if totalCount != numEntries {
		t.Fatalf("expected %d nodes traversed, got %d", numEntries, totalCount)
	}
}
