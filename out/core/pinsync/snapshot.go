package pinsync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

const (
	Version  = 1
	MaxPins  = 2048
	MaxBytes = 256 << 10
	MaxClock = int64(253402300799999)
)

var ErrInvalid = errors.New("invalid chat pin snapshot")
var ErrReset = errors.New("chat pin snapshot generation changed")

type Pin struct {
	Key    string `json:"key"`
	Pinned bool   `json:"pinned"`
	Clock  int64  `json:"clock"`
}

type Snapshot struct {
	Version    int    `json:"version"`
	Generation string `json:"generation"`
	Revision   int64  `json:"revision"`
	Pins       []Pin  `json:"pins"`
}

func (s Snapshot) Encode() ([]byte, error) {
	if s.Version != Version || !ValidHex(s.Generation, 16) || s.Revision < 1 || s.Pins == nil || len(s.Pins) > MaxPins {
		return nil, ErrInvalid
	}
	previous := ""
	for _, pin := range s.Pins {
		if !ValidHex(pin.Key, 32) || pin.Key <= previous || pin.Clock <= 0 || pin.Clock > MaxClock {
			return nil, ErrInvalid
		}
		previous = pin.Key
	}
	encoded, err := json.Marshal(s)
	if err != nil || len(encoded) > MaxBytes {
		return nil, ErrInvalid
	}
	return encoded, nil
}

func ValidHex(s string, length int) bool {
	raw, err := hex.DecodeString(s)
	return err == nil && len(raw) == length && hex.EncodeToString(raw) == s
}

func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Key binds a provider's verified account and room to this pair only.
func Key(device, peer, account, room string) string {
	if device > peer {
		device, peer = peer, device
	}
	data, _ := json.Marshal([5]string{"mux-chat-pin-v1", device, peer, account, room})
	return Digest(data)
}

// Wins orders conflicting intents and gives an unpin precedence on an exact tie.
func (p Pin) Wins(other Pin) bool {
	return p.Clock > other.Clock || p.Clock == other.Clock && !p.Pinned && other.Pinned
}
