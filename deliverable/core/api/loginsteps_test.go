package api

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
)

// fakePasswordLogin is a connector login with a password step, then a can_cancel wait (like
// LinkedIn's app approval) whose Back returns a choice step.
type fakePasswordLogin struct {
	waiting  chan struct{}
	password string
}

func (f *fakePasswordLogin) Start(context.Context) (*bridgev2.LoginStep, error) {
	return &bridgev2.LoginStep{
		Type: bridgev2.LoginStepTypeUserInput, StepID: "creds", Instructions: "Enter your details.",
		UserInputParams: &bridgev2.LoginUserInputParams{Fields: []bridgev2.LoginInputDataField{
			{Type: bridgev2.LoginInputFieldTypeUsername, ID: "identifier", Name: "Email"},
			{Type: bridgev2.LoginInputFieldTypePassword, ID: "password", Name: "Password"},
		}},
	}, nil
}

func (f *fakePasswordLogin) Cancel() {}

func (f *fakePasswordLogin) SubmitUserInput(_ context.Context, input map[string]string) (*bridgev2.LoginStep, error) {
	f.password = input["password"]
	return &bridgev2.LoginStep{
		Type: bridgev2.LoginStepTypeDisplayAndWait, StepID: "approve", Instructions: "Approve it in the app.",
		DisplayAndWaitParams: &bridgev2.LoginDisplayAndWaitParams{Type: bridgev2.LoginDisplayTypeNothing, CanCancel: true},
	}, nil
}

func (f *fakePasswordLogin) Wait(ctx context.Context) (*bridgev2.LoginStep, error) {
	close(f.waiting)
	<-ctx.Done()
	return nil, context.Cause(ctx)
}

func (f *fakePasswordLogin) CancelStep(context.Context) (*bridgev2.LoginStep, error) {
	return &bridgev2.LoginStep{
		Type: bridgev2.LoginStepTypeUserInput, StepID: "method",
		UserInputParams: &bridgev2.LoginUserInputParams{Fields: []bridgev2.LoginInputDataField{
			{Type: bridgev2.LoginInputFieldTypeSelect, ID: "action", Name: "Method", Options: []string{"App", "Code"}},
		}},
	}, nil
}

// TestLoginPasswordAndStepBack runs a password login through the core at trace level: the network's
// hint is added, the password reaches the connector but no file under the data directory, and Back
// on a can_cancel wait returns the connector's step without ending the login (login-and-health.md).
func TestLoginPasswordAndStepBack(t *testing.T) {
	// The core points TMPDIR (and HOME) into its data directory; restore them for later tests.
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	dir := t.TempDir()
	core, err := New(Config{DataDir: dir, LogLevel: "trace", Networks: []string{"linkedin"}})
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{}, 1)
	core.SetEventHandler(func(data []byte) {
		if strings.Contains(string(data), `"core.ready"`) {
			select {
			case ready <- struct{}{}:
			default:
			}
		}
	})
	select {
	case <-ready:
	case <-time.After(60 * time.Second):
		t.Fatal("core did not become ready")
	}
	shutdown := sync1(core.Shutdown)
	defer shutdown()

	const secret = "correct-horse-battery-staple-7731"
	proc := &fakePasswordLogin{waiting: make(chan struct{})}
	hint := func(s *bridgev2.LoginStep) {
		if s.StepID == "creds" {
			s.Instructions += " May ask you to verify."
		}
	}
	resp, err := core.startLoginSession("fake", proc, core.ctx, true, hint)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Step.Instructions != "Enter your details. May ask you to verify." {
		t.Errorf("instructions = %q", resp.Step.Instructions)
	}
	id := resp.LoginID
	resp, err = core.loginSubmit(id, "creds", map[string]string{"identifier": "me@example.com", "password": secret})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Step.StepID != "approve" || proc.password != secret {
		t.Fatalf("after submit: step %s, password passed: %v", resp.Step.StepID, proc.password == secret)
	}

	waitErr := make(chan error, 1)
	go func() {
		_, err := core.loginWait(id, "approve")
		waitErr <- err
	}()
	<-proc.waiting
	resp, err = core.loginCancelStep(id, "approve")
	if err != nil {
		t.Fatalf("cancel step: %v", err)
	}
	if resp.Step.StepID != "method" || resp.Done {
		t.Errorf("after Back: %+v", resp.Step)
	}
	if err := <-waitErr; !errors.Is(err, errLoginStepBack) {
		t.Errorf("the abandoned wait returned %v", err)
	}
	if core.loginSession(id) == nil {
		t.Fatal("going back ended the login")
	}
	if _, err := core.loginCancelStep(id, "method"); err == nil {
		t.Error("a user input step has no way back")
	}
	if err := core.loginCancel(id); err != nil {
		t.Fatal(err)
	}

	shutdown()
	logged := false
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Contains(data, []byte(secret)) {
			t.Errorf("the password was written to %s", path)
		}
		if filepath.Base(path) == "most.log" && bytes.Contains(data, []byte("approve")) {
			logged = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !logged {
		t.Error("the login steps were not logged; the check above proves nothing")
	}
}

// sync1 returns f wrapped to run at most once.
func sync1(f func()) func() {
	done := false
	return func() {
		if !done {
			done = true
			f()
		}
	}
}
