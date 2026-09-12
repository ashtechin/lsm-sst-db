package memtable

import "sync"

type Manager struct {
	mu           sync.RWMutex
	active       *Memtable
	immutable    *Memtable
	maxSizeBytes uint64
	nextID       uint64
}

func NewManager(maxSizeBytes uint64) *Manager {
	return &Manager{
		active:       NewMemtable(1),
		immutable:    nil,
		maxSizeBytes: maxSizeBytes,
		nextID:       2,
	}
}

func (mgr *Manager) Get(key []byte) (value []byte, found bool, isTombstone bool) {
	mgr.mu.RLock()
	defer mgr.mu.RUnlock()

	// 1. Search active memtable
	if val, found, isTomb := mgr.active.Get(key); found {
		return val, true, isTomb
	}

	// 2. Search immutable memtable (only if present)
	if mgr.immutable != nil {
		if val, found, isTomb := mgr.immutable.Get(key); found {
			return val, true, isTomb
		}
	}

	// 3. Not found in memory (caller must check SSTables on disk)
	return nil, false, false
}

func (mgr *Manager) Put(key []byte, value []byte, seq uint64) error {
	mgr.mu.Lock()
	defer mgr.mu.Unlock()

	// 1. Rotate if active memtable crossed the size threshold
	if mgr.active.SizeBytes() >= mgr.maxSizeBytes {
		mgr.rotate()
	}

	// 2. Insert into the active memtable
	return mgr.active.Put(key, value, seq)
}

func (mgr *Manager) Delete(key []byte, seq uint64) error {
	mgr.mu.Lock()
	defer mgr.mu.Unlock()

	// 1. Rotate if active memtable crossed the size threshold
	if mgr.active.SizeBytes() >= mgr.maxSizeBytes {
		mgr.rotate()
	}

	// 2. Insert tombstone into the active memtable
	return mgr.active.Delete(key, seq)
}

func (mgr *Manager) rotate() {
	// 1. Freeze current active table
	mgr.active.MarkReadOnly()

	// 2. Point immutable to the frozen active table
	mgr.immutable = mgr.active

	// 3. Allocate fresh active table
	mgr.active = NewMemtable(mgr.nextID)
	mgr.nextID++
}

// GetFlushable returns the frozen memtable waiting to be written to disk.
func (mgr *Manager) GetFlushable() *Memtable {
	mgr.mu.RLock()
	defer mgr.mu.RUnlock()
	return mgr.immutable
}

// CompleteFlush clears the immutable table once the SSTable file is synced to disk.
func (mgr *Manager) CompleteFlush(flushedID uint64) {
	mgr.mu.Lock()
	defer mgr.mu.Unlock()

	if mgr.immutable != nil && mgr.immutable.ID() == flushedID {
		mgr.immutable = nil
	}
}

// Close forces a rotation so the engine can flush the final active memtable.
func (mgr *Manager) Close() *Memtable {
	mgr.mu.Lock()
	defer mgr.mu.Unlock()

	// Only rotate if there's actual data to save
	if mgr.active.SizeBytes() > 0 {
		mgr.rotate()
	}

	return mgr.immutable
}
