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

typedef void (*most_event_cb)(const char *json);

static inline void most_invoke_cb(most_event_cb cb, const char *json) {
	if (cb) cb(json);
}
*/
import "C"

import (
	"encoding/json"
	"sync"
	"unsafe"

	"most/core/api"
)

var (
	mu       sync.Mutex
	core     *api.Core
	cbMu     sync.RWMutex
	callback C.most_event_cb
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
	c, err := api.New(cfg)
	if err != nil {
		return result(api.Response{Error: err.Error()})
	}
	c.SetEventHandler(dispatch)
	core = c
	coreDataDir = cfg.DataDir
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
	return C.CString(string(c.Call([]byte(C.GoString(requestJSON)))))
}

//export most_set_event_callback
func most_set_event_callback(fn C.most_event_cb) {
	cbMu.Lock()
	callback = fn
	cbMu.Unlock()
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
		c.Shutdown()
	}
}

func main() {}
