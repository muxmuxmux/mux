// Package contactsync defines the bounded, independently versioned contact decision projection.
package contactsync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
)

const (
	Version             = 1
	OrderedVersion      = 2
	MaxBytes            = 256 << 10
	maxDecisions        = 256
	maxOrderedDecisions = 2048
	maxRefs             = 16
	MaxOrderedRefs      = 128
	MaxClock            = 253402300799999
)

var (
	ErrInvalid         = errors.New("invalid contact decisions snapshot")
	ErrDisabled        = errors.New("contact decision sync is disabled for this device")
	ErrReset           = errors.New("contact decisions snapshot generation changed")
	ErrOrderedRequired = errors.New("peer previously supplied ordered contact decisions")
)

// A merge joins Together. A split joins Together and keeps it apart from ApartFrom.
// Slice order is the source's operation order. A complete newer snapshot can withdraw a decision.
type Decision struct {
	Together  []string `json:"together"`
	ApartFrom []string `json:"apart_from,omitempty"`
	Clock     int64    `json:"clock,omitempty"`
}

type Snapshot struct {
	Version    int        `json:"version"`
	Generation string     `json:"generation"`
	Revision   int64      `json:"revision"`
	Decisions  []Decision `json:"decisions"`
}

func validHex(value string, size int) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == size && hex.EncodeToString(decoded) == value
}

// Encode validates the complete snapshot before it can replace any saved revision.
func (s Snapshot) Encode() ([]byte, error) {
	limit, refs := maxDecisions, maxRefs
	if s.Version == OrderedVersion {
		limit, refs = maxOrderedDecisions, MaxOrderedRefs
	}
	if (s.Version != Version && s.Version != OrderedVersion) || !validHex(s.Generation, 16) || s.Revision < 1 ||
		s.Decisions == nil || len(s.Decisions) > limit {
		return nil, ErrInvalid
	}
	var clock int64
	for _, d := range s.Decisions {
		if len(d.Together) < 1 || len(d.Together)+len(d.ApartFrom) < 2 ||
			len(d.Together)+len(d.ApartFrom) > refs {
			return nil, ErrInvalid
		}
		if (s.Version == Version && d.Clock != 0) ||
			(s.Version == OrderedVersion && (d.Clock <= clock || d.Clock >= MaxClock)) {
			return nil, ErrInvalid
		}
		clock = d.Clock
		seen := make(map[string]bool, len(d.Together)+len(d.ApartFrom))
		for _, refs := range [][]string{d.Together, d.ApartFrom} {
			for _, key := range refs {
				if !validHex(key, 32) || seen[key] {
					return nil, ErrInvalid
				}
				seen[key] = true
			}
		}
	}
	data, err := json.Marshal(s)
	if err != nil || len(data) > MaxBytes {
		return nil, ErrInvalid
	}
	return data, nil
}

// IdentityKey is a pair-specific opaque tag for provider-global numeric user identifiers.
// The active local account and direct conversation must be verified separately on each device.
func IdentityKey(deviceA, deviceB, network, nativeID string) string {
	if network != "telegram" && network != "discord" {
		return ""
	}
	id, err := strconv.ParseUint(nativeID, 10, 64)
	if err != nil || id == 0 || strconv.FormatUint(id, 10) != nativeID {
		return ""
	}
	if deviceA > deviceB {
		deviceA, deviceB = deviceB, deviceA
	}
	return Digest([]byte("mux-contact-identity-v1\x00" + deviceA + "\x00" + deviceB + "\x00" + network + "\x00" + nativeID))
}

func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
