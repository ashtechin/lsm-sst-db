package skiplist

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/rand/v2"
)

const (
	maxHeight         = 16 // Set to 16 or 20 for production memtables
	branchProbability = 0.5
)

type SkipListNode struct {
	Data   []byte
	Height int
	Next   [maxHeight]*SkipListNode
}

func NewSkipListNode(key []byte, value []byte, counter uint64, height int, tombstone bool) *SkipListNode {
	keySize := uint32(len(key))

	// Optimization: If it's a tombstone, we don't need to store the value at all!
	// This saves memory.
	valueSize := uint32(len(value))
	if tombstone {
		valueSize = 0
		value = nil
	}

	// 1 (tombstone) + 4 (keySize) + key + 8 (counter) + 4 (valueSize) + value
	totalSize := 1 + 4 + keySize + 8 + 4 + valueSize
	buf := make([]byte, totalSize)

	// 1. Write Tombstone at index 0
	if tombstone {
		buf[0] = 1
	} else {
		buf[0] = 0
	}

	// 2. Write KeySize at indices 1, 2, 3, 4
	binary.LittleEndian.PutUint32(buf[1:5], keySize)

	// 3. Copy Key starting at index 5
	copy(buf[5:5+keySize], key)

	// 4. Write Counter (8 bytes)
	offset := 5 + keySize
	binary.LittleEndian.PutUint64(buf[offset:offset+8], counter)

	// 5. Write ValueSize (4 bytes)
	offset += 8
	binary.LittleEndian.PutUint32(buf[offset:offset+4], valueSize)

	// 6. Copy Value
	offset += 4
	if valueSize > 0 {
		copy(buf[offset:offset+valueSize], value)
	}

	return &SkipListNode{
		Data:   buf,
		Height: height,
	}
}

func (n *SkipListNode) key() []byte {
	// 1. Read the size
	keySize := binary.LittleEndian.Uint32(n.Data[1:5])

	// 2. Return a sub-slice pointing directly to the existing buffer! (Zero allocations)
	return n.Data[5 : 5+keySize]
}

// TimestampCounter extracts the 8-byte uint64 sequence number.
func (n *SkipListNode) timestampCounter() uint64 {
	keySize := binary.LittleEndian.Uint32(n.Data[1:5])

	// Skip tombstone (1) + keySize (4) + key bytes
	offset := 5 + keySize

	return binary.LittleEndian.Uint64(n.Data[offset : offset+8])
}

// Value extracts the value bytes. Returns an empty slice if it's a tombstone.
func (n *SkipListNode) value() []byte {
	keySize := binary.LittleEndian.Uint32(n.Data[1:5])

	// Skip tombstone (1) + keySize (4) + key bytes + counter (8)
	offset := 5 + keySize + 8

	valueSize := binary.LittleEndian.Uint32(n.Data[offset : offset+4])

	// Zero-allocation slice, just like the Key() method
	offset += 4
	return n.Data[offset : offset+valueSize]
}

// IsDeleted checks the tombstone flag in O(1) time.
func (n *SkipListNode) isDeleted() bool {
	return n.Data[0] == 1
}

// Skip List

type SkipList struct {
	Head             *SkipListNode
	CurrentMaxHeight int
	SizeBytes        int
	TimestampCounter uint64
}

func NewSkipList() *SkipList {
	head := NewSkipListNode(nil, nil, 0, maxHeight, false)
	return &SkipList{
		Head:             head,
		CurrentMaxHeight: 1,
		SizeBytes:        0,
		TimestampCounter: 0,
	}
}

// randomHeight generates a geometric distribution capped at maxHeight.
func (sl *SkipList) randomHeight() int {
	h := 1
	for h < maxHeight && rand.Float64() < branchProbability {
		h++
	}
	return h
}

// less enforces (Key ASC, Counter DESC).
func (sl *SkipList) less(node *SkipListNode, targetKey []byte, targetCounter uint64) bool {
	cmp := bytes.Compare(node.key(), targetKey)
	if cmp != 0 {
		return cmp < 0
	}
	// Identical user keys: larger timestamp counter comes FIRST (descending)
	return node.timestampCounter() > targetCounter
}

func (sl *SkipList) Put(key []byte, value []byte, seq uint64) {
	sl.putInternal(key, value, false, seq)
}

func (sl *SkipList) Delete(key []byte, seq uint64) {
	sl.putInternal(key, nil, true, seq)
}

func (sl *SkipList) putInternal(key []byte, value []byte, isTombstone bool, seq uint64) {
	if seq > sl.TimestampCounter {
		sl.TimestampCounter = seq
	}

	var update [maxHeight]*SkipListNode

	// 1. Traverse and populate predecessors in one line
	sl.findGreaterOrEqual(key, seq, &update)

	// 2. Roll height
	height := sl.randomHeight()

	// 3. Backfill higher levels if new height exceeds current max
	if height > sl.CurrentMaxHeight {
		for i := sl.CurrentMaxHeight; i < height; i++ {
			update[i] = sl.Head
		}
		sl.CurrentMaxHeight = height
	}

	// 4. Splice
	newNode := NewSkipListNode(key, value, seq, height, isTombstone)
	for i := 0; i < height; i++ {
		newNode.Next[i] = update[i].Next[i]
		update[i].Next[i] = newNode
	}

	// 5. Accounting
	sl.SizeBytes += len(newNode.Data)
}

// get looks up the most recent version of a key.
// Returns:
//   - value: the payload (nil if deleted or not found)
//   - found: true if any record for this key exists in the memtable
//   - isTombstone: true if the most recent record is a deletion marker
func (sl *SkipList) Get(key []byte) (value []byte, found bool, isTombstone bool) {
	// Probe target: (key, math.MaxUint64)
	// math.MaxUint64 guarantees landing on the most recent version of the key.
	candidate := sl.findGreaterOrEqual(key, math.MaxUint64, nil)

	// 1. Not Found: End of list or candidate has a different user key
	if candidate == nil || !bytes.Equal(candidate.key(), key) {
		return nil, false, false
	}

	// 2. Found Tombstone: Key exists in memtable, but was deleted
	if candidate.isDeleted() {
		return nil, true, true
	}

	// 3. Found Active Value
	return candidate.value(), true, false
}

// findGreaterOrEqual is the shared search primitive across get, put, and iterators.
// If update is non-nil, it records the predecessor node at each level.
func (sl *SkipList) findGreaterOrEqual(key []byte, seq uint64, update *[maxHeight]*SkipListNode) *SkipListNode {
	curr := sl.Head
	for i := sl.CurrentMaxHeight - 1; i >= 0; i-- {
		for curr.Next[i] != nil && sl.less(curr.Next[i], key, seq) {
			curr = curr.Next[i]
		}
		if update != nil {
			update[i] = curr
		}
	}
	return curr.Next[0]
}
