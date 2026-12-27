package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

func TestAnalyzerDescriptorUsesOnlyApprovedBuildIdentity(t *testing.T) {
	const sha = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	for _, tc := range []struct{ sha, size string }{
		{"", "100"}, {sha, ""}, {strings.ToUpper(sha), "100"},
		{strings.Repeat("g", 64), "100"}, {sha, "3"}, {sha, "9223372036854775808"},
		{sha, strconv.Itoa(analyzerModelLimit + 1)},
	} {
		if _, ok := parseAnalyzerModelDescriptor(tc.sha, tc.size); ok {
			t.Fatal("unapproved descriptor became eligible")
		}
	}
	descriptor, ok := parseAnalyzerModelDescriptor(sha, strconv.Itoa(analyzerModelLimit))
	if !ok {
		t.Fatal("valid bounded identity did not become eligible")
	}
	wire, err := json.Marshal(descriptor)
	if err != nil || string(wire) != `{"sha256":"`+sha+`","size_bytes":201326592}` {
		t.Fatalf("descriptor was not the exact private wire shape: %v", err)
	}
}

func TestGraniteSizeExceptionIsExactAndAndroidOnly(t *testing.T) {
	pinned := analyzerModelDescriptor{SHA256: graniteAnalyzerSHA256, SizeBytes: graniteAnalyzerSize}
	if !pinned.sizeAllowed("android") || pinned.sizeAllowed("darwin") || pinned.sizeAllowed("linux") {
		t.Fatal("Granite approval was not isolated to Android")
	}
	wrongSize := pinned
	wrongSize.SizeBytes--
	wrongHash := pinned
	wrongHash.SHA256 = strings.Repeat("a", 64)
	if wrongSize.sizeAllowed("android") || wrongHash.sizeAllowed("android") {
		t.Fatal("unapproved large model passed the cap")
	}
}
