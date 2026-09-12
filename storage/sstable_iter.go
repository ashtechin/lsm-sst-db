package storage

import "bytes"

type SSTableIterator struct {
	reader       *Reader
	blockIdx     int           // Current block index in reader.indexEntries
	blockDecoder *BlockDecoder // Active decoder for the current block
	valid        bool
}

func (r *Reader) NewIterator() (*SSTableIterator, error) {
	if len(r.indexEntries) == 0 {
		return &SSTableIterator{valid: false}, nil
	}
	return &SSTableIterator{
		reader:   r,
		blockIdx: -1,
		valid:    false,
	}, nil
}

func (it *SSTableIterator) loadBlock(idx int) error {
	if idx < 0 || idx >= len(it.reader.indexEntries) {
		it.valid = false
		return nil
	}

	entry := it.reader.indexEntries[idx]
	blockBytes := make([]byte, entry.Size)
	_, err := it.reader.file.ReadAt(blockBytes, int64(entry.Offset))
	if err != nil {
		it.valid = false
		return err
	}

	decoder, err := NewBlockDecoder(blockBytes)
	if err != nil {
		it.valid = false
		return err
	}

	it.blockIdx = idx
	it.blockDecoder = decoder
	return nil
}

func (it *SSTableIterator) SeekToFirst() {
	if len(it.reader.indexEntries) == 0 {
		it.valid = false
		return
	}

	if err := it.loadBlock(0); err != nil {
		it.valid = false
		return
	}

	it.blockDecoder.SeekToFirst()
	it.valid = it.blockDecoder.Valid()
}

func (it *SSTableIterator) Next() {
	if !it.valid {
		return
	}

	it.blockDecoder.Next()
	if it.blockDecoder.Valid() {
		return
	}

	// Current block exhausted, move to the next block on disk
	nextBlockIdx := it.blockIdx + 1
	if nextBlockIdx >= len(it.reader.indexEntries) {
		it.valid = false
		return
	}

	if err := it.loadBlock(nextBlockIdx); err != nil {
		it.valid = false
		return
	}

	it.blockDecoder.SeekToFirst()
	it.valid = it.blockDecoder.Valid()
}

func (it *SSTableIterator) Seek(key []byte) {
	if len(it.reader.indexEntries) == 0 {
		it.valid = false
		return
	}

	// Binary search index entries to find the correct candidate block
	low, high := 0, len(it.reader.indexEntries)-1
	targetEntry := -1

	for low <= high {
		mid := low + (high-low)/2
		if bytesCompare(it.reader.indexEntries[mid].LastKey, key) >= 0 {
			targetEntry = mid
			if mid == 0 {
				break
			}
			high = mid - 1
		} else {
			low = mid + 1
		}
	}

	if targetEntry == -1 {
		it.valid = false
		return
	}

	if err := it.loadBlock(targetEntry); err != nil {
		it.valid = false
		return
	}

	it.blockDecoder.Seek(key)
	it.valid = it.blockDecoder.Valid()
}

func (it *SSTableIterator) Valid() bool {
	if it.blockDecoder == nil {
		return false
	}
	return it.valid && it.blockDecoder.Valid()
}

func (it *SSTableIterator) Key() []byte {
	return it.blockDecoder.Key()
}

func (it *SSTableIterator) Value() []byte {
	return it.blockDecoder.Value()
}

func (it *SSTableIterator) TimestampCounter() uint64 {
	return it.blockDecoder.Seq()
}

func (it *SSTableIterator) IsDeleted() bool {
	return it.blockDecoder.IsTombstone()
}

// Helper to avoid importing bytes package if bytes.Compare is used
func bytesCompare(a, b []byte) int {
	return bytes.Compare(a, b)
}
