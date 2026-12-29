package main

import (
	"crypto/sha256"
	"encoding/hex"
	"runtime"
	"strconv"
)

const analyzerModelLimit = 192 * 1024 * 1024

const graniteAnalyzerSHA256 = "ac71e9e32c0bea919b409c5918f69ca74339854b0319c5065e4e9fb6d95c4852"
const graniteAnalyzerSize int64 = 1545303328

func (d analyzerModelDescriptor) isAndroidGranite() bool {
	return d.isGraniteForPlatform(runtime.GOOS)
}

func (d analyzerModelDescriptor) isGraniteForPlatform(platform string) bool {
	return platform == "android" && d.SHA256 == graniteAnalyzerSHA256 && d.SizeBytes == graniteAnalyzerSize
}

func (d analyzerModelDescriptor) sizeAllowed(platform string) bool {
	return d.SizeBytes >= 4 && (d.SizeBytes <= analyzerModelLimit || d.isGraniteForPlatform(platform))
}

// Only the qualified CPU build supplies this descriptor. Hosts may inspect
// the pinned artifact identity before asking the user to select a local file.
type analyzerModelDescriptor struct {
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
}

func parseAnalyzerModelDescriptor(hash, sizeText string) (analyzerModelDescriptor, bool) {
	digest, err := hex.DecodeString(hash)
	if err != nil || len(digest) != sha256.Size || hex.EncodeToString(digest) != hash {
		return analyzerModelDescriptor{}, false
	}
	size, err := strconv.ParseInt(sizeText, 10, 64)
	if err != nil || !(analyzerModelDescriptor{SHA256: hash, SizeBytes: size}).sizeAllowed(runtime.GOOS) || strconv.FormatInt(size, 10) != sizeText {
		return analyzerModelDescriptor{}, false
	}
	return analyzerModelDescriptor{SHA256: hash, SizeBytes: size}, true
}
