package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"

	"most/core/portablebackup"
)

type unifiedReceipt struct {
	Manifest     portablebackup.UnifiedManifest `json:"manifest"`
	RecoveryCode string                         `json:"recoveryCode,omitempty"`
	Bytes        int64                          `json:"bytes"`
	Digest       string                         `json:"digest"`
}

func runUnifiedBackup(req backupRequest) (any, error) {
	const scratchName = ".most-unified-scratch"
	switch req.Method {
	case "unified.activate":
		mu.Lock()
		defer mu.Unlock()
		if core != nil {
			return nil, os.ErrExist
		}
		return nil, portablebackup.ActivateUnified(req.Parent, req.Token)
	case "unified.cleanup":
		if err := clearHistoryScratch(req.Parent, scratchName); err != nil {
			return nil, err
		}
		return nil, portablebackup.CleanupUnified(req.Parent, req.Token)
	case "unified.discard":
		return nil, portablebackup.DiscardUnified(req.Parent, req.Token)
	case "unified.write", "unified.verify", "unified.prepare":
	default:
		return nil, os.ErrInvalid
	}
	if req.FD < 3 {
		return nil, os.ErrInvalid
	}
	live := filepath.Join(req.Parent, "most")
	if req.Method == "unified.write" {
		mu.Lock()
		same := core == nil || coreDataDir == live
		mu.Unlock()
		info, err := os.Lstat(live)
		if !same || err != nil || !info.IsDir() || req.Encrypted == nil {
			return nil, os.ErrInvalid
		}
	}
	file, err := backupDescriptor(req.FD)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	// This fixed private directory owns only transient, bounded work for the
	// serialized unified operations. A new operation can clean up a killed one.
	if err = clearHistoryScratch(req.Parent, scratchName); err != nil {
		return nil, err
	}
	scratch := filepath.Join(req.Parent, scratchName)
	if err = os.Mkdir(scratch, 0o700); err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	ctx := context.Background()
	digest := sha256.New()
	size := &countWriter{}
	switch req.Method {
	case "unified.write":
		summary, code, err := portablebackup.WriteUnified(ctx, io.MultiWriter(file, digest, size), live, scratch, *req.Encrypted, req.Code)
		return unifiedReceipt{summary, code, size.bytes, hex.EncodeToString(digest.Sum(nil))}, err
	case "unified.verify":
		summary, err := portablebackup.VerifyUnified(ctx, io.TeeReader(file, io.MultiWriter(digest, size)), scratch, req.Code)
		return unifiedReceipt{Manifest: summary, Bytes: size.bytes, Digest: hex.EncodeToString(digest.Sum(nil))}, err
	case "unified.prepare":
		if req.Encrypted == nil {
			return nil, os.ErrInvalid
		}
		expected := portablebackup.UnifiedInputReceipt{Digest: req.Digest, Bytes: req.Bytes, Encrypted: *req.Encrypted}
		return portablebackup.PrepareUnified(ctx, file, req.Parent, scratch, req.Code, req.Selection, expected)
	}
	return nil, os.ErrInvalid
}
