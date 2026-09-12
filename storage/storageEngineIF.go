package storage

// Iterator defines the contract the storage engine needs to stream entries to disk.
// Any struct that implements these methods (like memtable.Iterator) satisfies this automatically.
type Iterator interface {
	SeekToFirst()
	Valid() bool
	Next()
	Key() []byte
	Value() []byte
	TimestampCounter() uint64
	IsDeleted() bool
}

// StorageEngine defines the boundary between the database orchestrator and on-disk tables.
type StorageEngine interface {
	Get(key []byte) (value []byte, found bool, isTombstone bool, err error)
	Flush(iter Iterator, tableID uint64) error
}
