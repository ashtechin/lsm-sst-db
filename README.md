# lsm-sst-db

![Go Version](https://img.shields.io/badge/Go-1.26%2B-00ADD8?style=flat&logo=go&logoColor=white)
![Dependencies](https://img.shields.io/badge/dependencies-none%20(stdlib%20only)-brightgreen?style=flat)

An embedded **Log-Structured Merge-tree (LSM-tree)** key-value storage engine written in pure Go with zero external dependencies. Built from scratch around a byte-packed skip list memtable, thread-safe asynchronous flushing, and block-based Sorted String Tables (SSTables) with binary-search point lookups and K-way heap merge iteration.

---

## Architecture Overview

```text
   Put / Delete                                   Get / Scan
        │                                             │
        ▼                                             ▼
┌───────────────────┐                        ┌──────────────────┐
│  Active Memtable  │◄── sync.RWMutex ──────►│  Active Memtable │
│  (Byte-Packed     │                        └────────┬─────────┘
│   Skip List)      │                                 │ miss
└─────────┬─────────┘                                 ▼
          │ size >= limit                    ┌──────────────────┐
          ▼                                  │ Immutable Queue  │
┌───────────────────┐                        └────────┬─────────┘
│ Immutable Memtable│                                 │ miss
└─────────┬─────────┘                                 ▼
          │ async background flush           ┌──────────────────┐
          ▼                                  │ SSTable Readers  │
┌───────────────────┐                        │ (Sparse Index +  │
│  On-Disk SSTable  │                        │  4 KiB Blocks)   │
│  (4 KiB Blocks +  │                        └────────┬─────────┘
│   Index + Footer) │                                 │ K-way merge
└───────────────────┘                                 ▼
                                             ┌──────────────────┐
   [Standalone: wal / record]                │ MergingIterator  │
                                             └──────────────────┘
```

## Key Features

- **Zero External Dependencies:** Implemented entirely using the Go standard library (`Go 1.26+`).
- **Byte-Packed Skip List (`skiplist`):** Fixed `maxHeight = 16` skip list ordered by `(Key ASC, Sequence DESC)` with compact binary node encoding, zero-allocation key/value slicing, tombstone deletes, and sorted iteration (`SeekToFirst`, `Seek`, `Next`).
- **Thread-Safe Memtable Lifecycle (`memtable`):** `Manager` guarded by `sync.RWMutex` handling automatic active-to-immutable table rotation and asynchronous background SSTable flushing (`GetFlushable`, `CompleteFlush`, `Close`).
- **Block-Based SSTable Format (`storage`):** Immutable disk files structured into 4 KiB data blocks with restart offset arrays for intra-block binary search, a sparse index block, and a 24-byte magic-number footer.
- **Sorted Iteration & K-Way Merge (`storage`):** `SSTableIterator` and heap-backed `MergingIterator` primitives for ordered traversal across memory and on-disk layers.
- **Persistence & Recovery:** Reconstructs engine state across `Engine.Open` and `Engine.Close` with tombstone-based deletion semantics.
- **Standalone Binary WAL (`wal`, `record`):** Append-only binary Write-Ahead Log (`WAL.WriteEntry`, `WAL.ReadEntry`) and `record.Entry` codec over `io.ReadWriter`.

---

## SSTable On-Disk Layout

```text
+-------------------------------------------------------+
| Data Block 0  (4 KiB target + restart offset array)   |
+-------------------------------------------------------+
| Data Block 1  (4 KiB target + restart offset array)   |
+-------------------------------------------------------+
| ...                                                   |
+-------------------------------------------------------+
| Sparse Index Block (maps block boundary keys -> offs) |
+-------------------------------------------------------+
| Footer (24 bytes: index handle + magic number)        |
+-------------------------------------------------------+
```

- **Point Lookup (`Get`):** Binary searches the sparse index to locate the candidate 4 KiB data block, then binary searches the block's restart offsets before scanning to the matching `(Key ASC, Sequence DESC)` entry.
- **Deletes:** Written as tombstone markers with monotonically increasing sequence numbers so older versions in lower SSTables are shadowed cleanly.

---

## Package Layout

| Package | Responsibility |
| :--- | :--- |
| [`storage/`](./storage) | Core `Engine` (`Open`, `Put`, `Get`, `Delete`, `Close`), SSTable `Writer`/`Reader`, `BlockBuilder`/`BlockDecoder`, `SSTableIterator`, `MergingIterator`, and `Compactor` scaffolding |
| [`memtable/`](./memtable) | In-memory `Memtable` and thread-safe `Manager` coordinating active/immutable rotation and flush lifecycle |
| [`skiplist/`](./skiplist) | Byte-packed skip list (`maxHeight = 16`) ordered by `(Key ASC, Seq DESC)` with tombstone support and sorted `Iterator` |
| [`wal/`](./wal) | Standalone binary Write-Ahead Log (`WAL.WriteEntry`, `WAL.ReadEntry`) over `io.ReadWriter` |
| [`record/`](./record) | Binary record encoding/decoding (`record.Entry`) used by the WAL layer |

---

## Getting Started

### Prerequisites

- **Go 1.26+** (tested with `go1.26.6`)

### Installation

```bash
go get [github.com/ashtechin/lsm-sst-db](https://github.com/ashtechin/lsm-sst-db)
```

Or clone the repository locally:

```bash
git clone git@github.com:ashtechin/lsm-sst-db.git
cd lsm-sst-db
```

### Usage

`lsm-sst-db` is currently designed to be imported as Go packages (`main.go` is a placeholder).

```go
package main

import (
	"fmt"
	"log"

	"[github.com/ashtechin/lsm-sst-db/storage](https://github.com/ashtechin/lsm-sst-db/storage)"
)

func main() {
	// Open or create a database directory with a 4 MiB memtable flush threshold
	engine, err := storage.Open("./data", 4*1024*1024)
	if err != nil {
		log.Fatal(err)
	}
	defer engine.Close()

	// Write a key-value pair
	if err := engine.Put([]byte("user:1001"), []byte("alice")); err != nil {
		log.Fatal(err)
	}

	// Read a key
	val, found, err := engine.Get([]byte("user:1001"))
	if err != nil {
		log.Fatal(err)
	}
	if found {
		fmt.Printf("found: %s\n", val)
	}

	// Delete a key (writes a tombstone)
	if err := engine.Delete([]byte("user:1001")); err != nil {
		log.Fatal(err)
	}
}
```

### Running Tests

Unit tests cover `skiplist`, `memtable`, `storage`, and `wal`:

```bash
go test -v ./...
```

To run with Go's race detector enabled:

```bash
go test -race ./...
```

---

## Development Status & Roadmap

This project is under active development. Current component status:

- [x] Byte-packed skip list with `(Key ASC, Seq DESC)` ordering and iterators
- [x] Thread-safe memtable manager with active/immutable rotation and async flushing
- [x] Block-based SSTable writer/reader (4 KiB blocks, restart offsets, sparse index, 24-byte footer)
- [x] `SSTableIterator` and K-way heap `MergingIterator`
- [x] Standalone binary WAL (`wal` & `record` packages)
- [ ] Wire `wal` into `storage.Engine` for crash recovery of unflushed memtable writes
- [ ] Complete leveled/size-tiered compaction in `storage/compaction.go` (scaffolding in progress)
- [ ] Add Bloom filters per SSTable to avoid unnecessary disk reads on point-lookup misses
- [ ] Benchmarks (`go test -bench=.`) and CLI entrypoint in `main.go`

---

## Documentation & Contributing

- **API Reference:** Run `go doc github.com/ashtechin/lsm-sst-db/storage` (or view on [pkg.go.dev](https://pkg.go.dev/github.com/ashtechin/lsm-sst-db)).
- **Bug Reports & Questions:** Open an issue on [GitHub Issues](https://github.com/ashtechin/lsm-sst-db/issues).
- **Contributing:** Fork the repository, create a feature branch, ensure `go test -race ./...` passes cleanly, and open a pull request.
