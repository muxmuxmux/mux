package main

import (
	"sync"
	"time"
)

type analyzerPrepareOutcome string

const (
	analyzerPrepared             analyzerPrepareOutcome = "ready"
	analyzerPrepareDisabled      analyzerPrepareOutcome = "disabled"
	analyzerPrepareHostClosed    analyzerPrepareOutcome = "host_closed"
	analyzerPrepareFileInvalid   analyzerPrepareOutcome = "model_verification_failed"
	analyzerPrepareFileMissing   analyzerPrepareOutcome = "model_file_unavailable"
	analyzerPrepareModelRejected analyzerPrepareOutcome = "model_constraints_failed"
	analyzerPrepareLoadTimedOut  analyzerPrepareOutcome = "load_timeout"
	analyzerPrepareLoadFailed    analyzerPrepareOutcome = "load_unavailable"
)

const (
	androidAnalyzerMaxPrepareAttempts = 2
	androidAnalyzerPrepareRetryDelay  = time.Minute
)

// analyzerBootPreparation admits one load at a time. A retry needs another app opportunity.
type analyzerBootPreparation struct {
	otherHost sync.Once
	mu        sync.Mutex
	attempts  int
	running   bool
	finished  bool
	retryAt   time.Time
}

func (p *analyzerBootPreparation) beginAndroid(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running || p.finished || now.Before(p.retryAt) {
		return false
	}
	p.running = true
	p.attempts++
	return true
}

func (p *analyzerBootPreparation) finishAndroid(now time.Time, outcome analyzerPrepareOutcome) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.running = false
	mayRetry := outcome == analyzerPrepareLoadTimedOut || outcome == analyzerPrepareLoadFailed
	if mayRetry && p.attempts < androidAnalyzerMaxPrepareAttempts {
		p.retryAt = now.Add(androidAnalyzerPrepareRetryDelay)
	} else {
		p.finished = true
	}
}
