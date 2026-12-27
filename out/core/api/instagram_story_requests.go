package api

import (
	"context"
	"errors"
	"sync"
	"time"
)

type storyViewerSelection struct {
	Viewer        string `json:"viewer"`
	PersonID      int64  `json:"person_id"`
	Key           string `json:"key"`
	ActiveProfile string `json:"active_profile_id"`
}

type storyViewers struct {
	mu      sync.Mutex
	next    uint64
	current map[string]storyViewer
}

type storyViewer struct {
	selection storyViewerSelection
	revision  uint64
	ctx       context.Context
	cancel    context.CancelFunc
}

func (c *Core) checkStoryViewer(ctx context.Context, activeProfile string, instagram bool) error {
	if instagram {
		return c.checkInstagramStoryViewer(ctx, activeProfile)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !c.appVisible() {
		return errors.New("Stories are paused outside the active viewer")
	}
	return c.checkCompareProfile(ctx, activeProfile)
}

func (v *storyViewers) selectStory(parent context.Context, selection storyViewerSelection) uint64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.current == nil {
		v.current = make(map[string]storyViewer)
	}
	for viewer, current := range v.current {
		if viewer == selection.Viewer || current.ctx.Err() != nil {
			current.cancel()
			delete(v.current, viewer)
		}
	}
	v.next++
	ctx, cancel := context.WithTimeout(parent, 43*time.Second)
	v.current[selection.Viewer] = storyViewer{selection: selection, revision: v.next, ctx: ctx, cancel: cancel}
	return v.next
}

func (v *storyViewers) clear(viewer string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if current, ok := v.current[viewer]; ok {
		current.cancel()
		delete(v.current, viewer)
	}
}

func (v *storyViewers) contextFor(selection storyViewerSelection, revision uint64) (context.Context, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	current, ok := v.current[selection.Viewer]
	if !ok || current.revision != revision || current.selection != selection || current.ctx.Err() != nil {
		return nil, false
	}
	return current.ctx, true
}

var (
	errInstagramStoryBusy   = errors.New("Instagram is already refreshing")
	errInstagramStorySpaced = errors.New("Instagram story requests are spaced. Try again in a moment.")
	errInstagramStoryPaused = errors.New("Instagram Stories is paused for this account")
	errInstagramStoryGone   = errors.New("the selected Instagram story has changed")
)

// Instagram serializes work using the account's authenticated session. Only duplicate
// loads of the exact same story can share a result.
type instagramStoryRequests struct {
	mu     sync.Mutex
	active map[string]*instagramStoryRequest
}

type instagramStoryRequest struct {
	key    string
	owner  context.Context
	run    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

func (r *instagramStoryRequests) start(ctx context.Context, account, key string) (*instagramStoryRequest, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if request := r.active[account]; request != nil {
		return request, false
	}
	if r.active == nil {
		r.active = make(map[string]*instagramStoryRequest)
	}
	run, cancel := context.WithCancel(ctx)
	request := &instagramStoryRequest{key: key, owner: ctx, run: run, cancel: cancel, done: make(chan struct{})}
	r.active[account] = request
	return request, true
}

func (r *instagramStoryRequests) finish(account string, request *instagramStoryRequest, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	request.err = err
	delete(r.active, account)
	close(request.done)
	request.cancel()
}

func (r *instagramStoryRequests) cancelAccount(account string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if request := r.active[account]; request != nil {
		request.cancel()
	}
}

func (r *instagramStoryRequest) wait(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-r.done:
		return r.err
	}
}

// On navigation the old story is canceled, then the current one can take over. Wait at most
// once for the account's in-flight operation to release its slot before checking again.
func (r *instagramStoryRequests) startCurrent(ctx context.Context, account, key string) (*instagramStoryRequest, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	request, started := r.start(ctx, account, key)
	if started {
		return request, true, nil
	}
	if request.key == key && request.run.Err() == nil {
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case <-request.done:
			if request.err == nil || request.owner.Err() == nil {
				return request, false, nil
			}
		case <-request.run.Done():
		}
	}
	wait, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	select {
	case <-wait.Done():
		return nil, false, errInstagramStoryBusy
	case <-request.done:
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if request.key == key && request.err == nil {
		return request, false, nil
	}
	request, started = r.start(ctx, account, key)
	if !started && (request.key != key || request.run.Err() != nil) {
		return nil, false, errInstagramStoryBusy
	}
	return request, started, nil
}
