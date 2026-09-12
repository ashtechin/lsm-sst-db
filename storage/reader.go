package storage

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
)

type Reader struct {
	file         *os.File
	indexEntries []IndexEntry
}

func OpenReader(filePath string) (*Reader, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open sst file %s: %w", filePath, err)
	}

	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("failed to stat sst file: %w", err)
	}

	fileSize := info.Size()
	if fileSize < 24 {
		file.Close()
		return nil, fmt.Errorf("invalid sst file: too short")
	}

	// 1. Read 24-byte footer from the end of the file
	footerBuf := make([]byte, 24)
	_, err = file.ReadAt(footerBuf, fileSize-24)
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("failed to read footer: %w", err)
	}

	indexOffset := binary.LittleEndian.Uint64(footerBuf[0:8])
	indexLen := binary.LittleEndian.Uint64(footerBuf[8:16])
	magic := binary.LittleEndian.Uint64(footerBuf[16:24])

	if magic != sstMagicNumber {
		file.Close()
		return nil, fmt.Errorf("invalid sst file: magic number mismatch")
	}

	// 2. Read the Index Block
	indexBuf := make([]byte, indexLen)
	_, err = file.ReadAt(indexBuf, int64(indexOffset))
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("failed to read index block: %w", err)
	}

	// 3. Parse Index Entries
	count := binary.LittleEndian.Uint32(indexBuf[0:4])
	pos := 4
	indexEntries := make([]IndexEntry, 0, count)

	for i := uint32(0); i < count; i++ {
		if pos+20 > len(indexBuf) {
			file.Close()
			return nil, fmt.Errorf("corrupted index block: unexpected EOF")
		}

		keyLen := binary.LittleEndian.Uint32(indexBuf[pos : pos+4])
		offset := binary.LittleEndian.Uint64(indexBuf[pos+4 : pos+12])
		size := binary.LittleEndian.Uint64(indexBuf[pos+12 : pos+20])
		pos += 20

		if pos+int(keyLen) > len(indexBuf) {
			file.Close()
			return nil, fmt.Errorf("corrupted index block: key out of bounds")
		}

		lastKey := make([]byte, keyLen)
		copy(lastKey, indexBuf[pos:pos+int(keyLen)])
		pos += int(keyLen)

		indexEntries = append(indexEntries, IndexEntry{
			LastKey: lastKey,
			Offset:  offset,
			Size:    size,
		})
	}

	return &Reader{
		file:         file,
		indexEntries: indexEntries,
	}, nil
}

func (r *Reader) Get(key []byte) ([]byte, bool, error) {
	// 1. Binary search index entries to find the candidate data block
	low, high := 0, len(r.indexEntries)-1
	targetEntry := -1

	for low <= high {
		mid := low + (high-low)/2
		if bytes.Compare(r.indexEntries[mid].LastKey, key) >= 0 {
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
		return nil, false, nil // Key is larger than any key in this SSTable
	}

	entry := r.indexEntries[targetEntry]

	// 2. Read the data block from disk
	blockBytes := make([]byte, entry.Size)
	_, err := r.file.ReadAt(blockBytes, int64(entry.Offset))
	if err != nil {
		return nil, false, fmt.Errorf("failed to read data block: %w", err)
	}

	// 3. Decode block and seek key
	decoder, err := NewBlockDecoder(blockBytes)
	if err != nil {
		return nil, false, err
	}

	found, err := decoder.Seek(key)
	if err != nil || !found {
		return nil, false, err
	}

	// Verify exact match and check if it's a tombstone
	if !bytes.Equal(decoder.Key(), key) {
		return nil, false, nil
	}

	if decoder.IsTombstone() {
		return nil, false, nil // Key was deleted
	}

	// Return a copy of the value
	val := append([]byte(nil), decoder.Value()...)
	return val, true, nil
}

func (r *Reader) Close() error {
	if r.file != nil {
		return r.file.Close()
	}
	return nil
}
