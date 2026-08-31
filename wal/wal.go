package wal

import (
	"encoding/binary"
	"fmt"
	"io"

	"github.com/ashtechin/lsm-sst-db/record"
)

type WAL struct {
	walFile io.ReadWriter
}

func New(walFile io.ReadWriter) *WAL {
	return &WAL{
		walFile: walFile,
	}
}

func (w *WAL) WriteEntry(entry *record.Entry) error {
	// Write the entry in the write ahead log file
	timestamp := uint64(entry.Timestamp)
	keyLen := uint32(len(entry.Key))
	valueLen := uint32(len(entry.Value))

	totalSize := 8 + 4 + 4 + keyLen + valueLen + 1 // timestamp + key length + value length + key + value + isDelete

	buf := make([]byte, totalSize)

	binary.LittleEndian.PutUint64(buf[0:8], timestamp)

	if entry.IsDelete {
		buf[8] = 1 // Set the isDelete flag to 1
	} else {
		buf[8] = 0 // Set the isDelete flag to 0
	}

	binary.LittleEndian.PutUint32(buf[9:13], keyLen)
	binary.LittleEndian.PutUint32(buf[13:17], valueLen)

	copy(buf[17:17+keyLen], entry.Key)
	copy(buf[17+keyLen:17+keyLen+valueLen], entry.Value)

	_, err := w.walFile.Write(buf)
	if err != nil {
		return fmt.Errorf("failed to write entry to WAL: %v", err)
	}
	return nil
}

func (w *WAL) ReadEntry(entry *record.Entry) error {
	metadata := make([]byte, 17) // 8 bytes for timestamp, 4 bytes for key length, 4 bytes for value length, 1 byte for isDelete
	_, err := io.ReadFull(w.walFile, metadata)
	if err != nil {
		if err == io.EOF {
			return io.EOF // No more entries to read
		}
		return fmt.Errorf("failed to read entry metadata from WAL: %v", err)
	}

	timestamp := binary.LittleEndian.Uint64(metadata[0:8])
	isDelete := metadata[8] == 1
	keyLen := binary.LittleEndian.Uint32(metadata[9:13])
	valueLen := binary.LittleEndian.Uint32(metadata[13:17])

	keyValue := make([]byte, keyLen+valueLen)
	_, err = io.ReadFull(w.walFile, keyValue)
	if err != nil {
		return fmt.Errorf("failed to read entry key and value from WAL: %v", err)
	}

	entry.Timestamp = int64(timestamp)
	entry.Key = keyValue[:keyLen]
	entry.Value = keyValue[keyLen : keyLen+valueLen]
	entry.IsDelete = isDelete

	return nil
}
