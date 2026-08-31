package skiplist

import "math"

type Iterator struct {
	list *SkipList
	curr *SkipListNode
}

func (sl *SkipList) NewIterator() *Iterator {
	return &Iterator{list: sl}
}

func (it *Iterator) SeekToFirst() {
	it.curr = it.list.Head.Next[0]
}

func (it *Iterator) Seek(targetKey []byte) {
	it.curr = it.list.findGreaterOrEqual(targetKey, math.MaxUint64, nil)
}

func (it *Iterator) Next() {
	if it.curr != nil {
		it.curr = it.curr.Next[0]
	}
}

func (it *Iterator) Valid() bool {
	return it.curr != nil
}

func (it *Iterator) Key() []byte {
	return it.curr.key()
}

func (it *Iterator) Value() []byte {
	return it.curr.value()
}

func (it *Iterator) TimestampCounter() uint64 {
	return it.curr.timestampCounter()
}

func (it *Iterator) IsDeleted() bool {
	return it.curr.isDeleted()
}
