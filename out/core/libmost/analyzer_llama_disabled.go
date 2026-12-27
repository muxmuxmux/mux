//go:build !cgo || !analyzer_llama || !arm64 || (!android && !darwin)

package main

import "most/core/api"

func prepareAnalyzerLlamaResult(*api.Core, string) analyzerPrepareOutcome {
	return analyzerPrepareDisabled
}
func stopAnalyzerLlama(*api.Core) {}

func installMuxAIGranite(*api.Core, string) {}

func provisionAnalyzerLlama(*api.Core, string, int) bool { return false }

func approvedAnalyzerModel() (analyzerModelDescriptor, bool) {
	return analyzerModelDescriptor{}, false
}
