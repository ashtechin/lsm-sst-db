package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ashtechin/lsm-sst-db/memtable" // Replace with actual import path
)

type Engine struct {
	dir        string
	mu         sync.RWMutex // Protects disk-tier state (sstables, nextFileID, isFlushing)
	ramManager *memtable.Manager
	sstables   []*Reader // Ordered newest to oldest

	seqCounter uint64
	nextFileID int
	isFlushing bool // Prevents multiple background goroutines for the same immutable memtable
}

func Open(dirPath string, memtableLimit uint64) (*Engine, error) {
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return nil, fmt.Errorf("failed to create engine directory: %w", err)
	}

	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read directory: %w", err)
	}

	var sstFiles []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sst") {
			sstFiles = append(sstFiles, entry.Name())
		}
	}
	sort.Strings(sstFiles)

	var sstList []*Reader
	nextFileID := 0

	// Load backwards so newest SSTables are at the front of the slice
	for i := len(sstFiles) - 1; i >= 0; i-- {
		filename := sstFiles[i]

		idStr := strings.TrimSuffix(filename, ".sst")
		if id, err := strconv.Atoi(idStr); err == nil && id >= nextFileID {
			nextFileID = id + 1
		}

		fullPath := filepath.Join(dirPath, filename)
		reader, err := OpenReader(fullPath)
		if err != nil {
			return nil, fmt.Errorf("failed to open reader for %s: %w", fullPath, err)
		}
		sstList = append(sstList, reader)
	}

	return &Engine{
		dir:        dirPath,
		ramManager: memtable.NewManager(memtableLimit),
		sstables:   sstList,
		seqCounter: 0, // In a full implementation, you'd recover this from SSTable metadata or WAL
		nextFileID: nextFileID,
	}, nil
}

func (e *Engine) Get(key []byte) ([]byte, bool, error) {
	// 1. Search RAM tier (Manager safely checks active -> immutable)
	val, found, isTombstone := e.ramManager.Get(key)
	if found {
		if isTombstone {
			return nil, false, nil
		}
		return append([]byte(nil), val...), true, nil
	}

	// 2. Search Disk tier
	e.mu.RLock()
	sstSnapshot := e.sstables // Safe shallow copy of the slice
	e.mu.RUnlock()

	for _, sst := range sstSnapshot {
		val, found, err := sst.Get(key)
		if err != nil {
			return nil, false, err
		}
		if found {
			return val, true, nil
		}
	}

	return nil, false, nil
}

func (e *Engine) Put(key, value []byte) error {
	seq := atomic.AddUint64(&e.seqCounter, 1)

	if err := e.ramManager.Put(key, value, seq); err != nil {
		return err
	}

	e.checkAndTriggerFlush()
	return nil
}

func (e *Engine) Delete(key []byte) error {
	seq := atomic.AddUint64(&e.seqCounter, 1)

	if err := e.ramManager.Delete(key, seq); err != nil {
		return err
	}

	e.checkAndTriggerFlush()
	return nil
}

func (e *Engine) checkAndTriggerFlush() {
	// Returns a *memtable.Memtable
	immut := e.ramManager.GetFlushable()
	if immut == nil {
		return // Nothing to flush
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.isFlushing {
		return // A background flush is already handling it
	}
	e.isFlushing = true

	// Kick off the disk I/O in the background by passing the pointer, not the ID
	go e.flush(immut)
}

func (e *Engine) flush(immut *memtable.Memtable) {
	e.mu.Lock()
	fileID := e.nextFileID
	e.nextFileID++
	e.mu.Unlock()

	// 1. Write the SSTable
	filename := fmt.Sprintf("%06d.sst", fileID)
	fullPath := filepath.Join(e.dir, filename)

	writer, err := NewWriter(fullPath, 4096)
	if err != nil {
		fmt.Printf("Fatal: failed to create writer: %v\n", err)
		e.resetFlushingState()
		return
	}

	// Call your specific method name
	iter := immut.NewIterator()

	// iter (*skiplist.Iterator) implicitly satisfies storage.Iterator
	if err := writer.Write(iter); err != nil {
		fmt.Printf("Fatal: failed to write sstable: %v\n", err)
		e.resetFlushingState()
		return
	}

	// 2. Open the new SSTable for reading
	newReader, err := OpenReader(fullPath)
	if err != nil {
		fmt.Printf("Fatal: failed to open new sstable: %v\n", err)
		e.resetFlushingState()
		return
	}

	// 3. ATOMIC HANDOFF
	e.mu.Lock()
	e.sstables = append([]*Reader{newReader}, e.sstables...)
	e.isFlushing = false
	e.mu.Unlock()

	// Safe to drop now that it is fully registered on disk
	e.ramManager.CompleteFlush(immut.ID())
}

func (e *Engine) resetFlushingState() {
	e.mu.Lock()
	e.isFlushing = false
	e.mu.Unlock()
}

func (e *Engine) Close() error {
	// 1. Tell the RAM manager to freeze its active table and return it
	finalImmut := e.ramManager.Close()

	if finalImmut != nil {
		// 2. Wait for any currently running background flush to finish
		for {
			e.mu.RLock()
			flushing := e.isFlushing
			e.mu.RUnlock()

			if !flushing {
				break
			}
			time.Sleep(10 * time.Millisecond) // Polling wait
		}

		// 3. Synchronously flush the final memtable to disk
		e.flush(finalImmut)
	}

	// 4. Safely close all open SSTable file descriptors
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, sst := range e.sstables {
		if err := sst.Close(); err != nil {
			fmt.Printf("Warning: failed to close sstable: %v\n", err)
		}
	}

	return nil
}
