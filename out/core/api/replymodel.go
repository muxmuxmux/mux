package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"most/core/replies"
)

// The language model of suggested replies (suggested-replies.md "Language model"): a static
// multilingual embedding table, downloaded once on Wi-Fi when the user turns it on, checked
// against the hashes pinned here and in deps.lock, trimmed to the Latin, Cyrillic and symbol
// tokens as int8, and kept as one file. Until it is ready the lexical vectors serve alone.

// replyLM pins the model: minishlab/blink-multilingual-64M (MIT) at one revision.
var replyLM = struct {
	name, base, file string
	files            []lmFile
	// lexWeight is the lexical vectors' share of the similarity, from the replay.
	lexWeight float64
}{
	name: "blink64m-1",
	base: "https://huggingface.co/minishlab/blink-multilingual-64M/resolve/a7198ef875b9a756b8b641ab064542f7408e50f3/",
	file: "blink-multilingual-64M.most",
	files: []lmFile{
		{"tokenizer.json", 8277389, "169193dd66d750ee493719971bb325ecd35347fe2145d1e7eb4b863f7b5a19c0"},
		{"model.safetensors", 256000088, "e5709f744dde2ccdff6799e608308765cb55f7ca9287f33f38bfe2d4a965b3d0"},
	},
	lexWeight: 0.7,
}

type lmFile struct {
	name   string
	size   int64
	sha256 string
}

// Language model states.
const (
	lmOff         = "off"
	lmWaiting     = "waiting_wifi"
	lmDownloading = "downloading"
	lmPreparing   = "preparing"
	lmReady       = "ready"
	lmFailed      = "failed"
)

// langModel is the model's state; its fields are guarded by mu.
type langModel struct {
	mu     sync.Mutex
	state  string
	done   int64
	err    string
	cancel context.CancelFunc
	model  *replies.StaticModel
	// client fetches the files; tests point base at their own server.
	client *http.Client
	base   string
	// step is held while a run's step runs. A stopped run can still be preparing, so the next run
	// waits for it before it writes the same download files.
	step sync.Mutex
}

func (c *Core) lmDir() string { return filepath.Join(c.cfg.DataDir, "models") }

// replyEmbedder is the embedder in use: the lexical vectors, joined by the language model once it
// is ready and wanted.
func (c *Core) replyEmbedder() replies.Embedder {
	c.lm.mu.Lock()
	m := c.lm.model
	c.lm.mu.Unlock()
	if m == nil {
		return replies.Lexical{}
	}
	return replies.Mix{A: replies.Lexical{}, B: m, Weight: replyLM.lexWeight}
}

// lmNetworkOK says whether the download may run: on Android only on Wi-Fi or Ethernet, as the
// phone last reported it; elsewhere (macOS) always.
func (c *Core) lmNetworkOK() bool {
	if runtime.GOOS != "android" {
		return true
	}
	st := c.lastDeviceState()
	return st != nil && (st.Network == "wifi" || st.Network == "ethernet")
}

// syncLanguageModel brings the model in line with the settings and the network. Model loads and
// downloads run on a separate goroutine.
func (c *Core) syncLanguageModel() {
	c.lm.mu.Lock()
	// Read the preference in the same critical section as its effects. A startup sync can
	// otherwise apply an older off setting after a concurrent enable starts the download.
	s, err := c.replySettingsRead(c.ctx)
	if err != nil {
		// Settings that cannot be read, as while the core stops, do not say the model is off:
		// the model and its downloaded files stay as they are.
		c.lm.mu.Unlock()
		return
	}
	want := s.Learned && s.LanguageModel
	path := filepath.Join(c.lmDir(), replyLM.file)
	if !want {
		had := c.lm.model != nil
		if c.lm.cancel != nil {
			c.lm.cancel()
			c.lm.cancel = nil
		}
		c.lm.model, c.lm.state, c.lm.done, c.lm.err = nil, lmOff, 0, ""
		_ = os.RemoveAll(c.lmDir())
		c.lm.mu.Unlock()
		if had {
			c.lmChanged()
		}
		return
	}
	if c.lm.cancel != nil && c.lm.state == lmDownloading && !c.lmNetworkOK() {
		// Off Wi-Fi: stop, and start over on the next Wi-Fi.
		c.lm.cancel()
		c.lm.cancel, c.lm.state = nil, lmWaiting
		c.lm.mu.Unlock()
		c.publish(map[string]any{"type": "replies.changed"})
		return
	}
	if c.lm.model != nil || c.lm.cancel != nil {
		c.lm.mu.Unlock()
		return
	}
	if _, err := os.Stat(path); err == nil {
		// Downloaded before: load it, off the caller's goroutine.
		ctx, cancel := context.WithCancel(c.ctx)
		c.lm.cancel, c.lm.state = cancel, lmPreparing
		c.lm.mu.Unlock()
		c.runLM(ctx, func(ctx context.Context) error { return c.loadLM(ctx, path) })
		return
	}
	if !c.lmNetworkOK() {
		c.lm.state = lmWaiting
		c.lm.mu.Unlock()
		c.publish(map[string]any{"type": "replies.changed"})
		return
	}
	ctx, cancel := context.WithCancel(c.ctx)
	c.lm.cancel, c.lm.state, c.lm.done, c.lm.err = cancel, lmDownloading, 0, ""
	c.lm.mu.Unlock()
	c.runLM(ctx, func(ctx context.Context) error { return c.downloadLM(ctx, path) })
}

// runLM runs one step of the model's preparation on its own goroutine and records how it ended.
// Steps run one at a time.
func (c *Core) runLM(ctx context.Context, step func(context.Context) error) {
	c.peopleWG.Add(1)
	go func() {
		defer c.peopleWG.Done()
		c.lm.step.Lock()
		err := ctx.Err()
		if err == nil {
			err = step(ctx)
		}
		c.lm.mu.Lock()
		// Stopped: turned off, off Wi-Fi or shutting down. Whoever stopped the run recorded the
		// state under this lock, and a later run may own it by now, so this one leaves it alone.
		stopped := ctx.Err() != nil
		if !stopped {
			c.lm.cancel = nil
			if err == nil {
				c.lm.state, c.lm.err = lmReady, ""
			} else {
				c.lm.state, c.lm.err = lmFailed, err.Error()
			}
		}
		c.lm.mu.Unlock()
		c.lm.step.Unlock()
		if err != nil && !stopped {
			c.log.Warn().Err(err).Msg("Reply language model failed")
		}
		if err == nil && !stopped {
			c.lmChanged()
		} else {
			c.publish(map[string]any{"type": "replies.changed"})
		}
	}()
}

// lmChanged reloads the bank with the embedder now in use, and rebuilds its vectors when they came
// from another one.
func (c *Core) lmChanged() {
	c.replies.mu.Lock()
	if !c.replies.running {
		c.replies.bank, c.replies.model = nil, nil
	}
	c.replies.mu.Unlock()
	c.publish(map[string]any{"type": "replies.changed"})
	if s := c.replySettings(c.ctx); s.Learned && c.replyBankStale(s) {
		c.startReplyRebuild()
	}
}

// loadLM reads the model's file and puts the model in use, unless ctx ended while it read: a run
// stopped by turning the model off must not bring it back.
func (c *Core) loadLM(ctx context.Context, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	m, err := replies.LoadStatic(replyLM.name, f)
	if err != nil {
		// A damaged file is fetched again next time.
		_ = os.Remove(path)
		return err
	}
	c.lm.mu.Lock()
	// The run is stopped under this lock, so the check and the assignment are one step.
	if err = ctx.Err(); err != nil {
		c.lm.mu.Unlock()
		return err
	}
	// A load at start runs outside runLM, so the state is recorded with the model.
	c.lm.model, c.lm.state, c.lm.err = m, lmReady, ""
	c.lm.mu.Unlock()
	c.log.Info().Int("tokens", m.Tokens()).Msg("Reply language model loaded")
	return nil
}

// downloadLM fetches the pinned files, checks their sizes and hashes, trims them into the
// model's file, deletes them and loads the model.
func (c *Core) downloadLM(ctx context.Context, path string) error {
	dir := c.lmDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	c.lm.mu.Lock()
	base, client := c.lm.base, c.lm.client
	c.lm.mu.Unlock()
	if base == "" {
		base = replyLM.base
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Minute}
	}
	var got []string
	defer func() {
		for _, p := range got {
			_ = os.Remove(p)
		}
	}()
	var before int64
	for _, f := range replyLM.files {
		p := filepath.Join(dir, f.name+".part")
		got = append(got, p)
		if err := fetchPinned(ctx, client, base+f.name, p, f, func(n int64) {
			c.lm.mu.Lock()
			c.lm.done = before + n
			c.lm.mu.Unlock()
		}); err != nil {
			return err
		}
		before += f.size
	}
	c.lm.mu.Lock()
	// A run stopped as its last file arrived keeps the state its stop recorded.
	if err := ctx.Err(); err != nil {
		c.lm.mu.Unlock()
		return err
	}
	c.lm.state = lmPreparing
	c.lm.mu.Unlock()
	c.publish(map[string]any{"type": "replies.changed"})
	tj, err := os.Open(got[0])
	if err != nil {
		return err
	}
	defer tj.Close()
	st, err := os.Open(got[1])
	if err != nil {
		return err
	}
	defer st.Close()
	tmp := path + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	n, err := replies.ConvertStatic(tj, st, replies.KeepToken, out)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	c.log.Info().Int("tokens", n).Msg("Reply language model prepared")
	return c.loadLM(ctx, path)
}

// errPinned is a downloaded file whose size or hash is not the pinned one.
var errPinned = errors.New("the downloaded file does not match its pinned hash")

// fetchPinned downloads url into path, checking the pinned size and SHA-256 as it goes.
func fetchPinned(ctx context.Context, client *http.Client, url, path string, f lmFile, progress func(int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", f.name, resp.Status)
	}
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	defer out.Close()
	h := sha256.New()
	var n int64
	buf := make([]byte, 1<<20)
	for {
		k, rerr := resp.Body.Read(buf)
		if k > 0 {
			if n+int64(k) > f.size {
				return errPinned
			}
			if _, err := out.Write(buf[:k]); err != nil {
				return err
			}
			h.Write(buf[:k])
			n += int64(k)
			progress(n)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if n != f.size || hex.EncodeToString(h.Sum(nil)) != f.sha256 {
		return errPinned
	}
	return nil
}

// lmStatus is the model's state for replies.status.
func (c *Core) lmStatus() map[string]any {
	c.lm.mu.Lock()
	defer c.lm.mu.Unlock()
	state := c.lm.state
	if state == "" {
		state = lmOff
	}
	var total int64
	for _, f := range replyLM.files {
		total += f.size
	}
	out := map[string]any{"state": state, "done": c.lm.done, "total": total, "error": c.lm.err}
	if fi, err := os.Stat(filepath.Join(c.lmDir(), replyLM.file)); err == nil {
		out["size"] = fi.Size()
	}
	return out
}
