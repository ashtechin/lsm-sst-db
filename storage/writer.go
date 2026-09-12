package storage

import (
	"encoding/binary"
	"fmt"
	"os"
)

type IndexEntry struct {
	LastKey []byte
	Offset  uint64
	Size    uint64
}

type Writer struct {
	file         *os.File
	blockBuilder *BlockBuilder
	indexEntries []IndexEntry
	offset       uint64 // Tracks current byte offset in the file
	blockSize    int
	lastKey      []byte
}

// Constructor opens the file and initializes the builder
func NewWriter(filePath string, blockSize int) (*Writer, error) {
	file, err := os.OpenFile(filePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return nil, fmt.Errorf("failed to create sst file %s: %w", filePath, err)
	}

	return &Writer{
		file:         file,
		blockBuilder: NewBlockBuilder(blockSize),
		indexEntries: make([]IndexEntry, 0),
		offset:       0,
		blockSize:    blockSize,
	}, nil
}

// Consumes an Iterator, buffers data blocks, flushes them,
// writes the Index Block, and appends the Footer.
func (w *Writer) Write(iter Iterator) error {
	iter.SeekToFirst()
	for iter.Valid() {
		w.lastKey = iter.Key()
		w.blockBuilder.Add(
			iter.Key(),
			iter.Value(),
			iter.TimestampCounter(),
			iter.IsDeleted(),
		)

		if w.blockBuilder.CurrentSize() >= w.blockSize {
			if err := w.flushBlock(); err != nil {
				return err
			}
		}
		iter.Next()
	}

	// Flush any remaining buffered entries in the last block
	if !w.blockBuilder.IsEmpty() {
		if err := w.flushBlock(); err != nil {
			return err
		}
	}

	indexOffset, indexLen, err := w.writeIndexBlock()
	if err != nil {
		return err
	}

	return w.writeFooter(indexOffset, indexLen)
}

// Internal helper: flushes the current BlockBuilder to disk and records an IndexEntry
func (w *Writer) flushBlock() error {
	if w.blockBuilder.IsEmpty() {
		return nil // Not an error if the block is legitimately empty
	}
	blockBytes := w.blockBuilder.Finish()

	_, err := w.file.Write(blockBytes)
	if err != nil {
		return fmt.Errorf("Failed to flush block to sst!")
	}
	// Append IndexEntry (storing a clone of lastKey so it doesn't get mutated)
	w.indexEntries = append(w.indexEntries, IndexEntry{
		LastKey: append([]byte(nil), w.lastKey...),
		Offset:  w.offset,
		Size:    uint64(len(blockBytes)),
	})

	// Advance file offset and reset builder for the next block
	w.offset += uint64(len(blockBytes))
	w.blockBuilder.Reset()
	w.lastKey = nil

	return nil
}

const sstMagicNumber uint64 = 0x535354424c4b5300 // "SSTBLKS\0"

func (w *Writer) writeIndexBlock() (uint64, uint64, error) {
	var buf []byte

	// 1. Write total number of index entries (4 bytes)
	var countBuf [4]byte
	binary.LittleEndian.PutUint32(countBuf[:], uint32(len(w.indexEntries)))
	buf = append(buf, countBuf[:]...)

	// 2. Serialize each IndexEntry: [KeyLen: 4B][Offset: 8B][Size: 8B][LastKey bytes]
	for _, entry := range w.indexEntries {
		keyLen := uint32(len(entry.LastKey))
		var header [20]byte
		binary.LittleEndian.PutUint32(header[0:4], keyLen)
		binary.LittleEndian.PutUint64(header[4:12], entry.Offset)
		binary.LittleEndian.PutUint64(header[12:20], entry.Size)

		buf = append(buf, header[:]...)
		buf = append(buf, entry.LastKey...)
	}

	indexOffset := w.offset
	indexLen := uint64(len(buf))

	_, err := w.file.Write(buf)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to write index block: %w", err)
	}

	w.offset += indexLen
	return indexOffset, indexLen, nil
}

func (w *Writer) writeFooter(indexOffset, indexLen uint64) error {
	// Fixed-size footer: [IndexOffset: 8B][IndexLen: 8B][MagicNumber: 8B] = 24 bytes
	var footer [24]byte
	binary.LittleEndian.PutUint64(footer[0:8], indexOffset)
	binary.LittleEndian.PutUint64(footer[8:16], indexLen)
	binary.LittleEndian.PutUint64(footer[16:24], sstMagicNumber)

	_, err := w.file.Write(footer[:])
	if err != nil {
		return fmt.Errorf("failed to write footer: %w", err)
	}

	w.offset += uint64(len(footer))

	// Ensure all writes are flushed to physical disk storage
	if err := w.file.Sync(); err != nil {
		return fmt.Errorf("failed to sync sst file: %w", err)
	}

	return w.file.Close()
}
