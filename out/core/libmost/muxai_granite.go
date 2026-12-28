//go:build cgo && analyzer_llama && arm64 && (android || darwin)

package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"most/core/api"
)

const granitePublisherURL = "https://huggingface.co/ibm-granite/granite-3.3-2b-instruct-GGUF/resolve/7cdf86ccd1f1bb3491c9b7017b033f2e51367397/granite-3.3-2b-instruct-Q4_K_M.gguf"

func installMuxAIGranite(c *api.Core, dataDir string) {
	descriptor, ok := approvedAnalyzerModel()
	if !ok || !descriptor.isAndroidGranite() {
		return
	}
	c.SetMuxAIGranite(api.MuxAIGraniteHost{
		Size: descriptor.SizeBytes,
		Cached: func() bool {
			f, err := openAnalyzerModelCandidate(dataDir, descriptor.SizeBytes)
			if err != nil {
				return false
			}
			_ = f.Close()
			return true
		},
		Download: func(ctx context.Context) error { return downloadMuxAIGranite(ctx, dataDir, descriptor) },
		Prepare: func(ctx context.Context) error {
			result := prepareAnalyzerLlamaContext(ctx, c, dataDir)
			c.NativeAnalyzerReadinessChanged(result == analyzerPrepared, string(result))
			switch result {
			case analyzerPrepared:
				return nil
			case analyzerPrepareFileMissing, analyzerPrepareFileInvalid:
				return errors.New("Download a verified copy of Granite before using it")
			case analyzerPrepareLoadTimedOut:
				return errors.New("Granite took too long to load. Try again")
			default:
				return errors.New("Granite could not load on this device")
			}
		},
	})
}

func downloadMuxAIGranite(ctx context.Context, dataDir string, descriptor analyzerModelDescriptor) error {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   90 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Port() != "" || len(via) > 5 {
				return errors.New("invalid Granite download redirect")
			}
			switch req.URL.Hostname() {
			case "huggingface.co", "cas-bridge.xethub.hf.co", "cdn-lfs.huggingface.co", "cdn-lfs.hf.co", "cdn-lfs-us-1.hf.co", "cdn-lfs-eu-1.hf.co":
				req.Header.Del("Referer")
				return nil
			default:
				return errors.New("invalid Granite download host")
			}
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, granitePublisherURL, nil)
	if err != nil {
		return errors.New("The Granite download is unavailable")
	}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("Could not download Granite. Check the connection and try again")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength >= 0 && res.ContentLength != descriptor.SizeBytes {
		return errors.New("The publisher did not return the expected Granite download")
	}
	if err := receiveAnalyzerModel(ctx, dataDir, res.Body, descriptor.SHA256, descriptor.SizeBytes); err != nil {
		return errors.New("Could not verify and save Granite. Check available storage and try again")
	}
	return nil
}
