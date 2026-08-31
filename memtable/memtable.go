package memtable

import (
	"errors"

	"github.com/ashtechin/lsm-sst-db/skiplist"
)

type Memtable struct {
	id         uint64
	readOnly   bool
	memStorage *skiplist.SkipList
}

func NewMemtable(id uint64) *Memtable {
	return &Memtable{
		id:         id,
		readOnly:   false,
		memStorage: skiplist.NewSkipList(),
	}
}

func (mem *Memtable) Put(key []byte, value []byte, seq uint64) error {
	if mem.readOnly {
		return errors.New("memtable is read-only")
	}
	mem.memStorage.Put(key, value, seq)
	return nil
}

func (mem *Memtable) Delete(key []byte, seq uint64) error {
	if mem.readOnly {
		return errors.New("memtable is read-only")
	}
	mem.memStorage.Delete(key, seq)
	return nil
}

func (mem *Memtable) Get(key []byte) (value []byte, found bool, isTombstone bool) {
	return mem.memStorage.Get(key)
}

func (mem *Memtable) SizeBytes() uint64 {
	return uint64(mem.memStorage.SizeBytes)
}

func (mem *Memtable) MarkReadOnly() {
	mem.readOnly = true
}

func (mem *Memtable) IsReadOnly() bool {
	return mem.readOnly
}

func (mem *Memtable) ID() uint64 {
	return mem.id
}

func (mem *Memtable) NewIterator() *skiplist.Iterator {
	return mem.memStorage.NewIterator()
}
