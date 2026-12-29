package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"most/core/store"
)

type analyzerOwnerAnchor struct {
	Binding     store.AnalyzerOwnerBinding `json:"binding"`
	Phase       string                     `json:"phase"`
	ReadyEpoch  int64                      `json:"ready_epoch,omitempty"`
	AwaitingAck bool                       `json:"awaiting_ack,omitempty"`
	Accepted    bool                       `json:"accepted,omitempty"`
	Checkpoint  int64                      `json:"checkpoint_seq,omitempty"`
}

const analyzerOwnerAnchorFile = "owners.json"

func (c *Core) loadAnalyzerOwnerAnchors() error {
	c.analyzerOwnerAnchors = make(map[string]analyzerOwnerAnchor)
	if c.cfg.AnalyzerOwnershipDir == "" {
		return c.Store.ResetAnalyzerOwnerVerification(c.ctx, nil)
	}
	dir := filepath.Clean(c.cfg.AnalyzerOwnershipDir)
	data := filepath.Clean(c.cfg.DataDir)
	if !filepath.IsAbs(dir) || dir == data || strings.HasPrefix(dir, data+string(os.PathSeparator)) {
		return store.ErrAnalyzerOwnershipScope
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return store.ErrAnalyzerOwnershipScope
	}
	file := filepath.Join(dir, analyzerOwnerAnchorFile)
	info, err = os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		return c.Store.ResetAnalyzerOwnerVerification(c.ctx, nil)
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 64<<10 {
		return store.ErrAnalyzerOwnershipScope
	}
	r, err := os.Open(file)
	if err != nil {
		return err
	}
	defer r.Close()
	decoder := json.NewDecoder(io.LimitReader(r, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c.analyzerOwnerAnchors); err != nil || decoder.Decode(new(any)) != io.EOF || c.analyzerOwnerAnchors == nil {
		return store.ErrAnalyzerOwnershipScope
	}
	anchors := make([]store.AnalyzerOwnerCheckpoint, 0, len(c.analyzerOwnerAnchors))
	for account, anchor := range c.analyzerOwnerAnchors {
		if account != anchor.Binding.AccountID || !validAnalyzerAnchorPhase(anchor.Phase) || anchor.Checkpoint < 0 {
			return store.ErrAnalyzerOwnershipScope
		}
		anchors = append(anchors, store.AnalyzerOwnerCheckpoint{Binding: anchor.Binding, Sequence: anchor.Checkpoint})
	}
	return c.Store.ResetAnalyzerOwnerVerification(c.ctx, anchors)
}

func validAnalyzerAnchorPhase(phase string) bool {
	return phase == "staged" || phase == "active" || phase == "draining" || phase == "fenced"
}

func (c *Core) recordAnalyzerOwnerDispatch(ctx context.Context, batch store.AnalyzerBatch, refs []store.AnalyzerRef) error {
	checkpoints, err := c.Store.AnalyzerOwnerDispatchCheckpoints(ctx, batch, refs)
	if err != nil || len(checkpoints) == 0 {
		return err
	}
	c.analyzerOwnerMu.Lock()
	defer c.analyzerOwnerMu.Unlock()
	for _, checkpoint := range checkpoints {
		anchor, found := c.analyzerOwnerAnchors[checkpoint.Binding.AccountID]
		if !found || anchor.Binding != checkpoint.Binding || anchor.Phase != "active" || anchor.Checkpoint >= checkpoint.Sequence {
			return store.ErrAnalyzerOwnershipFence
		}
		anchor.Checkpoint = checkpoint.Sequence
		if err := c.setAnalyzerOwnerAnchor(anchor); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// setAnalyzerOwnerAnchor is called under analyzerOwnerMu. Atomic rename and directory sync
// preserve the highest accepted enrollment or fence outside restored Core data.
func (c *Core) setAnalyzerOwnerAnchor(anchor analyzerOwnerAnchor) error {
	if c.cfg.AnalyzerOwnershipDir == "" || !validAnalyzerAnchorPhase(anchor.Phase) || anchor.Checkpoint < 0 {
		return store.ErrAnalyzerOwnershipScope
	}
	key := anchor.Binding.AccountID
	old, had := c.analyzerOwnerAnchors[key]
	if had && (old.Binding.ScopeID != anchor.Binding.ScopeID || old.Binding.LocalPin != anchor.Binding.LocalPin ||
		old.Binding.PeerPin != anchor.Binding.PeerPin || old.Binding.Epoch > anchor.Binding.Epoch || old.Checkpoint > anchor.Checkpoint ||
		old.Binding.Epoch == anchor.Binding.Epoch && old.Binding.OwnerPin != anchor.Binding.OwnerPin) {
		return store.ErrAnalyzerOwnershipFence
	}
	updated := make(map[string]analyzerOwnerAnchor, len(c.analyzerOwnerAnchors)+1)
	for account, prior := range c.analyzerOwnerAnchors {
		updated[account] = prior
	}
	updated[key] = anchor
	data, err := json.Marshal(updated)
	if err != nil || len(data) > 64<<10 {
		return store.ErrAnalyzerOwnershipScope
	}
	dir := c.cfg.AnalyzerOwnershipDir
	f, err := os.CreateTemp(dir, ".owners-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(dir, analyzerOwnerAnchorFile)); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		return err
	}
	c.analyzerOwnerAnchors = updated
	return nil
}
