package api

import (
	"context"
	"testing"

	"maunium.net/go/mautrix/bridgev2"
)

// loginWaitRaceProc is a login whose wait is approved at the moment the user taps Back: its Wait
// sees the cancel and still returns the completed login, as a connector does when both are ready.
type loginWaitRaceProc struct {
	waiting   chan struct{}
	cancelled int
}

func (p *loginWaitRaceProc) Start(context.Context) (*bridgev2.LoginStep, error) {
	return &bridgev2.LoginStep{
		Type: bridgev2.LoginStepTypeDisplayAndWait, StepID: "approve", Instructions: "Approve it in the app.",
		DisplayAndWaitParams: &bridgev2.LoginDisplayAndWaitParams{Type: bridgev2.LoginDisplayTypeNothing, CanCancel: true},
	}, nil
}

func (p *loginWaitRaceProc) Cancel() {}

func (p *loginWaitRaceProc) Wait(ctx context.Context) (*bridgev2.LoginStep, error) {
	close(p.waiting)
	<-ctx.Done()
	return &bridgev2.LoginStep{Type: bridgev2.LoginStepTypeComplete, StepID: "done"}, nil
}

func (p *loginWaitRaceProc) CancelStep(context.Context) (*bridgev2.LoginStep, error) {
	p.cancelled++
	return &bridgev2.LoginStep{
		Type: bridgev2.LoginStepTypeUserInput, StepID: "method",
		UserInputParams: &bridgev2.LoginUserInputParams{Fields: []bridgev2.LoginInputDataField{
			{Type: bridgev2.LoginInputFieldTypeSelect, ID: "action", Name: "Method", Options: []string{"App", "Code"}},
		}},
	}, nil
}

// A wait that completes as the user taps Back keeps the completed login: the wait and the Back
// both answer with it, and the connector is not asked to go back from a step it has left
// (login-and-health.md).
func TestLoginWaitCompletedWithBackIsKept(t *testing.T) {
	c, _ := newBareCore(t)
	proc := &loginWaitRaceProc{waiting: make(chan struct{})}
	start, err := c.startLoginSession("fake", proc, c.ctx, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	type answer struct {
		resp *LoginStepResponse
		err  error
	}
	waited := make(chan answer, 1)
	go func() {
		resp, err := c.loginWait(start.LoginID, "approve")
		waited <- answer{resp, err}
	}()
	<-proc.waiting
	back, backErr := c.loginCancelStep(start.LoginID, "approve")
	wait := <-waited
	if wait.err != nil || wait.resp == nil || !wait.resp.Done {
		t.Fatalf("the completed wait was dropped: %+v, %v", wait.resp, wait.err)
	}
	if backErr != nil || back == nil || !back.Done {
		t.Fatalf("Back on the completed login: %+v, %v", back, backErr)
	}
	if proc.cancelled != 0 {
		t.Fatalf("the connector was asked to go back %d times after the login completed", proc.cancelled)
	}
	if c.loginSession(start.LoginID) != nil {
		t.Fatal("the completed login is still open")
	}
}
