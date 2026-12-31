// Command libmost builds the core as a C shared library (libmost.so / libmost.dylib).
//
// It exports the functions of core-api.md:
//
//	char *most_init(const char *config_json);       // returns {"ok":…} JSON; caller frees with free()
//	char *most_call(const char *request_json);      // returns response JSON; caller frees with free()
//	void  most_set_event_callback(most_event_cb fn); // fn(json) is called from core threads; json is
//	                                                 // only valid during the call
//	void  most_shutdown(void);
//	char *most_backup_call(const char *request_json); // portable backup; caller frees with free()
package main

/*
#include <stdlib.h>
#include <string.h>

typedef void (*most_event_cb)(const char *json);
typedef char *(*most_archive_cookies_cb)(const char *url, const char *profile);
typedef int (*most_analyzer_host_cb)(const char *request);

static inline int most_invoke_analyzer(most_analyzer_host_cb cb, const char *request) {
	return cb(request);
}

static inline char *most_get_archive_cookies(most_archive_cookies_cb cb, const char *url, const char *profile) {
	return cb(url, profile);
}

static inline void most_invoke_cb(most_event_cb cb, const char *json) {
	if (cb) cb(json);
}
*/
import "C"

import (
	"encoding/json"
	"runtime"
	"sync"
	"unsafe"

	"most/core/api"
)

var (
	mu             sync.Mutex
	core           *api.Core
	cbMu           sync.RWMutex
	callback       C.most_event_cb
	archiveCookies C.most_archive_cookies_cb
)

func result(v any) *C.char {
	data, err := json.Marshal(v)
	if err != nil {
		data = []byte(`{"ok":false,"error":"marshal failed"}`)
	}
	return C.CString(string(data))
}

//export most_init
func most_init(configJSON *C.char) *C.char {
	mu.Lock()
	defer mu.Unlock()
	if core != nil {
		return result(api.Response{OK: true, Result: "already running"})
	}
	var cfg api.Config
	if err := json.Unmarshal([]byte(C.GoString(configJSON)), &cfg); err != nil {
		return result(api.Response{Error: "invalid config: " + err.Error()})
	}
	cfg.AndroidHost = runtime.GOOS == "android"
	if resolver := archiveCookies; resolver != nil {
		cfg.InstagramArchiveCookies = func(location, profile string) (string, bool) {
			url, id := C.CString(location), C.CString(profile)
			defer C.free(unsafe.Pointer(url))
			defer C.free(unsafe.Pointer(id))
			value := C.most_get_archive_cookies(resolver, url, id)
			if value == nil {
				return "", false
			}
			defer C.free(unsafe.Pointer(value))
			return C.GoString(value), true
		}
	}
	c, err := api.New(cfg)
	if err != nil {
		return result(api.Response{Error: err.Error()})
	}
	c.SetEventHandler(dispatch)
	core = c
	coreDataDir = cfg.DataDir
	sweepAnalyzerProvisions(cfg.DataDir)
	installMuxAIGranite(c, cfg.DataDir)
	return result(api.Response{OK: true, Result: api.Version})
}

func dispatch(data []byte) {
	cbMu.RLock()
	cb := callback
	cbMu.RUnlock()
	if cb == nil {
		return
	}
	cs := C.CString(string(data))
	C.most_invoke_cb(cb, cs)
	C.free(unsafe.Pointer(cs))
}

//export most_call
func most_call(requestJSON *C.char) *C.char {
	mu.Lock()
	c := core
	mu.Unlock()
	if c == nil {
		return result(api.Response{Error: "core is not running; call most_init first"})
	}
	// GoBytes copies the request once into a buffer Call can zero; a string copy could not be
	// (chat-networks.md "Messenger encrypted history").
	return C.CString(string(c.Call(C.GoBytes(unsafe.Pointer(requestJSON), C.int(C.strlen(requestJSON))))))
}

//export most_desktop_notification_preview
func most_desktop_notification_preview(token *C.char) *C.char {
	if token == nil || C.strlen(token) != 32 {
		return nil
	}
	mu.Lock()
	c := core
	mu.Unlock()
	if c == nil {
		return nil
	}
	preview := c.ConsumeDesktopNotificationPreview(C.GoString(token))
	if preview == nil {
		return nil
	}
	return result(api.Response{OK: true, Result: preview})
}

//export most_desktop_sms_code
func most_desktop_sms_code(token *C.char) *C.char {
	if token == nil || C.strlen(token) != 32 {
		return nil
	}
	mu.Lock()
	c := core
	mu.Unlock()
	if c == nil {
		return nil
	}
	code := c.ConsumeDesktopSMSCode(C.GoString(token))
	if code == nil {
		return nil
	}
	return result(api.Response{OK: true, Result: code})
}

//export most_set_event_callback
func most_set_event_callback(fn C.most_event_cb) {
	cbMu.Lock()
	callback = fn
	cbMu.Unlock()
}

//export most_set_archive_cookies_callback
func most_set_archive_cookies_callback(fn C.most_archive_cookies_cb) {
	mu.Lock()
	archiveCookies = fn
	mu.Unlock()
}

// most_managed_cutover is the native-only Android readiness read. It does not dispatch an RPC.
//
//export most_managed_cutover
func most_managed_cutover(raw *C.char, length C.int) *C.char {
	if runtime.GOOS != "android" || raw == nil || length != 32 {
		return nil
	}
	mu.Lock()
	c := core
	mu.Unlock()
	if c == nil {
		return nil
	}
	key := C.GoBytes(unsafe.Pointer(raw), length)
	defer clear(key)
	data, err := c.AndroidManagedCutoverSnapshot(key)
	if err != nil {
		return nil
	}
	return C.CString(string(data))
}

// most_set_analyzer_host_callback is private to the native host. The callback queues work
// and returns promptly; its argument is valid only for that call. The callback is never
// exposed through most_call or the UI event callback.
//
//export most_set_analyzer_host_callback
func most_set_analyzer_host_callback(fn C.most_analyzer_host_cb, background C.int) C.int {
	mu.Lock()
	c := core
	mu.Unlock()
	if c == nil {
		return 0
	}
	host := c.NativeAnalyzerHost()
	var dispatch func([]byte) bool
	if fn != nil {
		dispatch = func(raw []byte) bool {
			buf := C.CString(string(raw))
			defer C.free(unsafe.Pointer(buf))
			return C.most_invoke_analyzer(fn, buf) != 0
		}
	}
	if !host.Register(dispatch, background != 0) {
		return 0
	}
	return 1
}

//export most_analyzer_host_complete
func most_analyzer_host_complete(raw *C.char, length C.int) C.int {
	if raw == nil || length <= 0 || length > api.AnalyzerNativeReplyLimit {
		return 0
	}
	mu.Lock()
	c := core
	mu.Unlock()
	if c == nil || !c.NativeAnalyzerHost().Complete(C.GoBytes(unsafe.Pointer(raw), length)) {
		return 0
	}
	return 1
}

// most_prepare_analyzer_llama is native-only. A host calls it after explicit local provisioning.
// It cannot import a path or activate a provider endpoint.
//
//export most_prepare_analyzer_llama
func most_prepare_analyzer_llama() C.int {
	mu.Lock()
	c, dir := core, coreDataDir
	mu.Unlock()
	if c != nil && prepareAnalyzerLlama(c, dir) {
		return 1
	}
	return 0
}

//export most_unload_analyzer_llama
func most_unload_analyzer_llama() {
	mu.Lock()
	c := core
	mu.Unlock()
	if c != nil {
		stopAnalyzerLlama(c)
	}
}

//export most_analyzer_background_ready
func most_analyzer_background_ready() C.int {
	mu.Lock()
	c := core
	mu.Unlock()
	if c != nil && c.NativeAnalyzerHost().BackgroundReady() {
		return 1
	}
	return 0
}

func prepareAnalyzerLlama(c *api.Core, dataDir string) bool {
	return prepareAnalyzerLlamaResult(c, dataDir) == analyzerPrepared
}

//export most_analyzer_host_sample
func most_analyzer_host_sample(flags C.uint) {
	mu.Lock()
	c := core
	mu.Unlock()
	if c != nil {
		c.NativeAnalyzerSample(uint32(flags))
	}
}

// most_analyzer_model_descriptor is native-only and does not open or load the model.
// The caller frees a non-NULL UTF-8 JSON result with free().
//
//export most_analyzer_model_descriptor
func most_analyzer_model_descriptor() *C.char {
	descriptor, approved := approvedAnalyzerModel()
	if !approved {
		return nil
	}
	raw, err := json.Marshal(descriptor)
	if err != nil {
		return nil
	}
	return C.CString(string(raw))
}

//export most_provision_analyzer_llama
func most_provision_analyzer_llama(fd C.int) C.int {
	mu.Lock()
	c, dir := core, coreDataDir
	mu.Unlock()
	if c != nil && provisionAnalyzerLlama(c, dir, int(fd)) {
		return 1
	}
	return 0
}

//export most_shutdown
func most_shutdown() {
	backupMu.Lock()
	defer backupMu.Unlock()
	mu.Lock()
	c := core
	core = nil
	mu.Unlock()
	if c != nil {
		stopAnalyzerLlama(c)
		c.Shutdown()
	}
}

func main() {}
