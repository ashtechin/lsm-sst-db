package record

type Entry struct {
	Timestamp int64
	Key       []byte
	Value     []byte
	IsDelete  bool // Tells the system if this is a PUT or a TOMBSTONE
}
