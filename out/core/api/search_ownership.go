package api

import (
	"context"
	"crypto/rand"
	"errors"
	"strconv"
	"strings"
	"sync"
)

type searchOwnership struct {
	mu      sync.Mutex
	epoch   string
	issued  uint64
	seen    uint64
	current *ownedSearch
}

type ownedSearch struct {
	id     string
	ctx    context.Context
	cancel context.CancelFunc
}

func (c *Core) reserveSearch() string {
	s := &c.dir.search
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.epoch == "" {
		s.epoch = "r" + rand.Text()
	}
	s.issued++
	return s.epoch + "." + strconv.FormatUint(s.issued, 10)
}

// sequence is called with the ownership lock held. The epoch rejects IDs from an earlier Core.
func (s *searchOwnership) sequence(id string) uint64 {
	epoch, number, ok := strings.Cut(id, ".")
	if !ok || epoch != s.epoch || number == "" || number[0] == '0' {
		return 0
	}
	seq, err := strconv.ParseUint(number, 10, 64)
	if err != nil || seq > s.issued || number != strconv.FormatUint(seq, 10) {
		return 0
	}
	return seq
}

func (c *Core) beginOwnedSearch(id string) (*ownedSearch, error) {
	s := &c.dir.search
	s.mu.Lock()
	defer s.mu.Unlock()
	seq := s.sequence(id)
	if seq == 0 {
		return nil, errors.New("invalid reserved search ID")
	}
	if seq <= s.seen {
		return nil, context.Canceled
	}
	s.seen = seq
	c.cancelCurrentSearch(s)
	ctx, cancel := context.WithCancel(c.ctx)
	s.current = &ownedSearch{id: id, ctx: ctx, cancel: cancel}
	return s.current, nil
}

func (c *Core) cancelSearch(id string) {
	if !strings.HasPrefix(id, "r") {
		c.live().Cancel(id)
		return
	}
	s := &c.dir.search
	s.mu.Lock()
	defer s.mu.Unlock()
	seq := s.sequence(id)
	if seq == 0 {
		return
	}
	// A cancel can arrive before the query. A high-water mark prevents replay without
	// remembering every abandoned reservation.
	s.seen = max(s.seen, seq)
	if s.current != nil && s.current.id == id {
		c.cancelCurrentSearch(s)
	}
}

// cancelCurrentSearch is called with the ownership lock held.
func (c *Core) cancelCurrentSearch(s *searchOwnership) {
	if s.current != nil {
		s.current.cancel()
		c.live().Cancel(s.current.id)
		s.current = nil
	}
}
