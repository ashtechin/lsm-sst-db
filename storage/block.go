package storage

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

type BlockBuilder struct {
	buffer     []byte   // Raw byte stream accumulating entries
	offsets    []uint32 // Byte offset of each entry relative to buffer start
	targetSize int      // Target block threshold (e.g. 4096 bytes)
}

func NewBlockBuilder(size int) *BlockBuilder {
	return &BlockBuilder{
		buffer:     make([]byte, 0, size),
		offsets:    make([]uint32, 0, 64),
		targetSize: size,
	}
}

// Add appends an entry to the buffer with zero heap allocations for the header.
func (bb *BlockBuilder) Add(key, value []byte, seq uint64, isTombstone bool) {
	currentOffset := uint32(len(bb.buffer))
	bb.offsets = append(bb.offsets, currentOffset)

	keyLen := uint32(len(key))
	valueLen := uint32(len(value))

	// Stack-allocated 17-byte header (KeyLen: 4B, ValLen: 4B, Seq: 8B, Tombstone: 1B)
	var header [17]byte
	binary.LittleEndian.PutUint32(header[0:4], keyLen)
	binary.LittleEndian.PutUint32(header[4:8], valueLen)
	binary.LittleEndian.PutUint64(header[8:16], seq)
	if isTombstone {
		header[16] = 1
	} else {
		header[16] = 0
	}

	// Append header, key, and value directly into the accumulating buffer
	bb.buffer = append(bb.buffer, header[:]...)
	bb.buffer = append(bb.buffer, key...)
	bb.buffer = append(bb.buffer, value...)
}

// CurrentSize calculates the estimated total size of the block if sealed right now.
// Includes: entries buffer + offsets array (4 bytes each) + restart count (4 bytes).
func (bb *BlockBuilder) CurrentSize() int {
	return len(bb.buffer) + (len(bb.offsets) * 4) + 4
}

// IsEmpty returns true if no records have been added yet.
func (bb *BlockBuilder) IsEmpty() bool {
	return len(bb.offsets) == 0
}

// Finish appends the offset table and restart count, returning the complete block slice.
func (bb *BlockBuilder) Finish() []byte {
	// 1. Append all restart offsets (4 bytes each)
	var offsetBuf [4]byte
	for _, offset := range bb.offsets {
		binary.LittleEndian.PutUint32(offsetBuf[:], offset)
		bb.buffer = append(bb.buffer, offsetBuf[:]...)
	}

	// 2. Append total count of entries/restarts (4 bytes)
	binary.LittleEndian.PutUint32(offsetBuf[:], uint32(len(bb.offsets)))
	bb.buffer = append(bb.buffer, offsetBuf[:]...)

	return bb.buffer
}

// Reset clears the buffers while retaining backing memory for the next block.
func (bb *BlockBuilder) Reset() {
	bb.buffer = bb.buffer[:0]
	bb.offsets = bb.offsets[:0]
}

type BlockDecoder struct {
	data         []byte // The raw block passed from disk/builder
	numRestarts  uint32 // Count of entries/offsets
	restartsBase int    // Byte offset in data where the offsets array begins
	currIndex    int    // Current index in [0, numRestarts)

	// Cached parsed entry fields
	currKey    []byte
	currVal    []byte
	currSeq    uint64
	currIsTomb bool
	valid      bool
}

func NewBlockDecoder(data []byte) (*BlockDecoder, error) {
	if len(data) < 4 {
		return nil, fmt.Errorf("Failed to initialize decoder. Empty block")
	}
	tail := data[len(data)-4:]
	numRestart := binary.LittleEndian.Uint32(tail)

	restartBase := len(data) - 4 - (int(numRestart) * 4)
	if restartBase < 0 {
		return nil, fmt.Errorf("Failed to initialize decoder. Corrupted block")
	}
	return &BlockDecoder{
		data:         data,
		currIndex:    -1,
		valid:        false,
		restartsBase: restartBase,
		numRestarts:  numRestart,
	}, nil
}

func (bd *BlockDecoder) parseEntryAt(index int) error {
	// 1. Bounds check
	if index < 0 || index >= int(bd.numRestarts) {
		bd.valid = false
		return fmt.Errorf("index %d out of bounds (numRestarts=%d)", index, bd.numRestarts)
	}

	// 2. Read the 4-byte entry offset from the offsets array
	restartPos := bd.restartsBase + index*4
	offset := int(binary.LittleEndian.Uint32(bd.data[restartPos : restartPos+4]))

	// 3. Verify entry has at least the 17-byte header
	if offset+17 > bd.restartsBase {
		bd.valid = false
		return fmt.Errorf("corrupted block: header offset %d exceeds restartsBase %d", offset+17, bd.restartsBase)
	}

	// 4. Parse the 17-byte header: [KeyLen: 4B][ValLen: 4B][Seq: 8B][Tombstone: 1B]
	keyLen := int(binary.LittleEndian.Uint32(bd.data[offset : offset+4]))
	valLen := int(binary.LittleEndian.Uint32(bd.data[offset+4 : offset+8]))
	seq := binary.LittleEndian.Uint64(bd.data[offset+8 : offset+16])
	isTomb := bd.data[offset+16] == 1

	// 5. Verify payload boundaries
	keyStart := offset + 17
	keyEnd := keyStart + keyLen
	valEnd := keyEnd + valLen

	if valEnd > bd.restartsBase {
		bd.valid = false
		return fmt.Errorf("corrupted block: entry payload extends into restarts table")
	}

	// 6. Sub-slice payload (0-allocation views into the block data)
	bd.currKey = bd.data[keyStart:keyEnd]
	bd.currVal = bd.data[keyEnd:valEnd]
	bd.currSeq = seq
	bd.currIsTomb = isTomb
	bd.currIndex = index
	bd.valid = true

	return nil
}

func (bd *BlockDecoder) readKeyAt(index int) ([]byte, error) {
	if index < 0 || index >= int(bd.numRestarts) {
		return nil, fmt.Errorf("index %d out of bounds", index)
	}

	// 1. Read entry offset from table
	restartPos := bd.restartsBase + index*4
	offset := int(binary.LittleEndian.Uint32(bd.data[restartPos : restartPos+4]))

	// 2. Read key length from the 17-byte header (first 4 bytes)
	if offset+4 > bd.restartsBase {
		return nil, fmt.Errorf("corrupted offset")
	}
	keyLen := int(binary.LittleEndian.Uint32(bd.data[offset : offset+4]))

	// 3. Sub-slice key directly without parsing the value or sequence
	keyStart := offset + 17
	keyEnd := keyStart + keyLen
	if keyEnd > bd.restartsBase {
		return nil, fmt.Errorf("corrupted key boundary")
	}

	return bd.data[keyStart:keyEnd], nil
}

func (bd *BlockDecoder) SeekToFirst() {
	if bd.numRestarts == 0 {
		bd.valid = false
		return
	}
	bd.currIndex = 0
	bd.parseEntryAt(0)
}

func (bd *BlockDecoder) Next() {
	if bd.valid == false {
		return
	}
	bd.currIndex++
	if bd.currIndex >= int(bd.numRestarts) {
		bd.valid = false
		bd.currKey = nil
		bd.currVal = nil
		bd.currSeq = 0
	} else {
		bd.parseEntryAt(bd.currIndex)
	}
}

func (bd *BlockDecoder) Seek(targetKey []byte) (bool, error) {
	if bd.numRestarts == 0 {
		bd.valid = false
		return false, nil
	}

	low := uint32(0)
	high := bd.numRestarts - 1
	foundIndex := -1

	for low <= high {
		mid := low + (high-low)/2
		midKey, err := bd.readKeyAt(int(mid))
		if err != nil {
			return false, err
		}

		// bytes.Compare < 0 means midKey < targetKey
		if bytes.Compare(midKey, targetKey) < 0 {
			low = mid + 1
		} else {
			foundIndex = int(mid)
			if mid == 0 {
				break // Avoid underflow on unsigned subtraction
			}
			high = mid - 1
		}
	}

	if foundIndex != -1 {
		err := bd.parseEntryAt(foundIndex)
		return true, err
	}

	bd.valid = false
	return false, nil
}

func (bd *BlockDecoder) Key() []byte {
	return bd.currKey
}

func (bd *BlockDecoder) Value() []byte {
	return bd.currVal
}

func (bd *BlockDecoder) Seq() uint64 {
	return bd.currSeq
}

func (bd *BlockDecoder) IsTombstone() bool {
	return bd.currIsTomb
}

func (bd *BlockDecoder) Valid() bool {
	return bd.valid
}
