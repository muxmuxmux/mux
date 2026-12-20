package followupsync

import "encoding/json"

const (
	MaxPageBytes = 512 << 10
	MaxPageEdits = 24
)

type Cursor struct {
	Generation string `json:"generation,omitempty"`
	After      int64  `json:"after"`
}

type Request struct {
	Version     int    `json:"version"`
	Coordinator string `json:"coordinator"`
	Cursor      Cursor `json:"cursor"`
}

func (q Request) Valid() bool {
	return q.Version == Version && validHex(q.Coordinator, 32) && q.Cursor.After >= 0 &&
		(validHex(q.Cursor.Generation, 16) || q.Cursor.Generation == "" && q.Cursor.After == 0)
}

type Change struct {
	Sequence  int64           `json:"sequence"`
	Operation json.RawMessage `json:"operation"`
}

type Batch struct {
	Version     int      `json:"version"`
	Coordinator string   `json:"coordinator"`
	Generation  string   `json:"generation"`
	After       int64    `json:"after"`
	Next        int64    `json:"next"`
	More        bool     `json:"more"`
	Changes     []Change `json:"changes"`
}

func (b Batch) Encode() ([]byte, error) {
	if b.Version != Version || !validHex(b.Coordinator, 32) || !validHex(b.Generation, 16) ||
		b.After < 0 || b.Next < b.After || b.More && b.Next == b.After ||
		b.Changes == nil || len(b.Changes) > MaxPageEdits {
		return nil, ErrInvalid
	}
	previous := b.After
	for _, c := range b.Changes {
		if c.Sequence <= previous || c.Sequence > b.Next {
			return nil, ErrInvalid
		}
		if _, err := Decode(c.Operation); err != nil {
			return nil, err
		}
		previous = c.Sequence
	}
	data, err := json.Marshal(b)
	if err != nil || len(data) > MaxPageBytes {
		return nil, ErrInvalid
	}
	return data, nil
}
