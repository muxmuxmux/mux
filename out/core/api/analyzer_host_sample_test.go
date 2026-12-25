package api

import "testing"

// A host sample is fresh for a minute. Its age has to count the time the device slept, so the
// moment it was observed carries no monotonic reading: Go compares two readings that both carry
// one on the monotonic clock, which stops during a sleep.
func TestAnalyzerHostSampleAgeCountsSleep(t *testing.T) {
	c, _ := newBareCore(t)
	c.NativeAnalyzerSample(31)
	sample := c.nativeAnalyzerSample.Load()
	if sample == nil {
		t.Fatal("the host sample was not kept")
	}
	if at := sample.ObservedAt; at.IsZero() || at != at.Round(0) {
		t.Fatalf("the sample's age is measured on the monotonic clock: %v", at)
	}
}
