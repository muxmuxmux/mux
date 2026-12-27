package main

import (
	"testing"
	"time"
)

func TestAndroidAnalyzerBootRetriesTransientLoadAtNextEligibleOpportunity(t *testing.T) {
	for _, outcome := range []analyzerPrepareOutcome{analyzerPrepareLoadTimedOut, analyzerPrepareLoadFailed} {
		t.Run(string(outcome), func(t *testing.T) {
			var preparation analyzerBootPreparation
			startedAt := time.Unix(100, 0)
			if !preparation.beginAndroid(startedAt) || preparation.beginAndroid(startedAt) {
				t.Fatal("the first opportunity did not exclusively claim preparation")
			}
			finishedAt := startedAt.Add(20 * time.Second)
			preparation.finishAndroid(finishedAt, outcome)
			retryAt := finishedAt.Add(time.Minute)
			if preparation.beginAndroid(retryAt.Add(-time.Nanosecond)) {
				t.Fatal("the retry started before its delay elapsed")
			}
			if !preparation.beginAndroid(retryAt) || preparation.beginAndroid(retryAt) {
				t.Fatal("the exact next eligible opportunity did not claim the retry")
			}
			preparation.finishAndroid(retryAt.Add(20*time.Second), outcome)
			if preparation.beginAndroid(retryAt.Add(time.Hour)) {
				t.Fatal("a third load was admitted")
			}
		})
	}
}

func TestAndroidAnalyzerBootDoesNotRetryPermanentOutcomes(t *testing.T) {
	for _, outcome := range []analyzerPrepareOutcome{
		analyzerPrepared, analyzerPrepareDisabled, analyzerPrepareHostClosed, analyzerPrepareFileInvalid,
		analyzerPrepareFileMissing, analyzerPrepareModelRejected,
	} {
		t.Run(string(outcome), func(t *testing.T) {
			var preparation analyzerBootPreparation
			now := time.Unix(100, 0)
			if !preparation.beginAndroid(now) {
				t.Fatal("initial opportunity did not start preparation")
			}
			preparation.finishAndroid(now, outcome)
			if preparation.beginAndroid(now.Add(time.Hour)) {
				t.Fatal("a settled load was admitted again")
			}
		})
	}
}
