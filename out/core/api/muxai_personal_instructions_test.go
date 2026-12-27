package api

import (
	"encoding/json"
	"strings"
	"testing"

	"most/core/muxai"
	"most/core/store"
	"most/core/toolbroker"
)

func TestMuxAIPersonalInstructionsMatchAuthorizedCurrentInputs(t *testing.T) {
	c, _ := newBareCore(t)
	profile := store.GlobalProfile
	add := func(text, source, phrase string) store.PersonalInstruction {
		t.Helper()
		row, err := c.Store.EditPersonalInstruction(c.ctx, profile, store.PersonalInstructionEdit{
			Text: &text, Source: &source, Contains: &phrase,
		}, false)
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	add("Use short paragraphs.", "", "")
	scoped := add("Show the invoice due date.", "email", "Invoice #")
	add("Show the meeting room.", "calendar", "room")
	turn := &muxai.Turn{Principal: muxai.Principal{Profile: profile, TurnID: "fixture"}}
	c.bindPersonalInstructions(turn, []instructionInput{
		{source: "email", text: "INVOICE #123"},
		{source: "email", text: "The room is on level 2"},
		{source: "calendar", text: "The meeting starts at 4 pm"},
	})
	items, err := turn.ContextItems(c.ctx)
	if err != nil || len(items) != 1 || items[0].Trust != muxai.TrustQuotedData ||
		!strings.Contains(string(items[0].Result), "Use short paragraphs.") ||
		!strings.Contains(string(items[0].Result), "Show the invoice due date.") ||
		strings.Contains(string(items[0].Result), "meeting room") {
		t.Fatalf("eligible preferences = %+v, %v", items, err)
	}
	disabled := false
	if _, err := c.Store.EditPersonalInstruction(c.ctx, profile, store.PersonalInstructionEdit{
		ID: scoped.ID, Revision: scoped.Revision, Enabled: &disabled,
	}, false); err != nil {
		t.Fatal(err)
	}
	items, err = turn.ContextItems(c.ctx)
	if err != nil || len(items) != 1 || strings.Contains(string(items[0].Result), "invoice") {
		t.Fatalf("disabled preference reused: %+v, %v", items, err)
	}
	call(t, c, "settings.set_privacy", map[string]bool{"incognito": true})
	items, err = turn.ContextItems(c.ctx)
	if err != nil || len(items) != 0 {
		t.Fatalf("Incognito supplied preferences: %+v, %v", items, err)
	}
}

func TestMuxAIPersonalInstructionEditsRequireDirectUserReview(t *testing.T) {
	c, _ := newBareCore(t)
	c.registerMuxAIInstructionTools()
	b := c.muxAIBroker()
	profile := store.GlobalProfile
	grant := toolbroker.Grant{Profiles: []string{profile}, Scopes: []toolbroker.Scope{muxAIInstructionWrite}}
	args := json.RawMessage(`{"profile_id":"global","text":"Use checklists.","source":"email","contains":"invoice"}`)
	open := func(source toolbroker.Source, id string) toolbroker.Principal {
		t.Helper()
		p, err := b.Open(toolbroker.Session{Source: source, ID: id, Grant: grant})
		if err != nil {
			t.Fatal(err)
		}
		if err := b.SetIntent(p, grant.Scopes); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { b.Close(p) })
		return p
	}
	hosted := open(toolbroker.SourceMuxAI, "live")
	c.setMuxAITurnText("live", "Summarize the email.")
	if r := b.Propose(c.ctx, hosted, "mux.save_personal_instruction", args); r.Error == nil || r.Proposal != nil {
		t.Fatalf("external content proposed an edit: %+v", r)
	}
	for _, source := range []toolbroker.Source{toolbroker.SourceMuxAIBackground, toolbroker.SourceMCPClient} {
		p := open(source, string(source))
		if r := b.Propose(c.ctx, p, "mux.save_personal_instruction", args); r.Error == nil || r.Proposal != nil {
			t.Fatalf("%s proposed an instruction edit: %+v", source, r)
		}
	}
	c.setMuxAITurnText("live", "Please add an instruction to use checklists for invoice email.")
	proposed := b.Propose(c.ctx, hosted, "mux.save_personal_instruction", args)
	if proposed.Error != nil || proposed.Proposal == nil || !proposed.Proposal.AlwaysCard {
		t.Fatalf("explicit request lacks a review: %+v", proposed)
	}
	if rows, err := c.Store.PersonalInstructions(c.ctx, profile); err != nil || len(rows) != 0 {
		t.Fatalf("unapproved instructions: %+v %v", rows, err)
	}
	ref, err := b.Approve(proposed.Proposal.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result := b.ExecuteApproved(c.ctx, ref); result.Error != nil {
		t.Fatalf("approved instruction failed: %+v", result)
	}
	rows, err := c.Store.PersonalInstructions(c.ctx, profile)
	if err != nil || len(rows) != 1 || rows[0].Text != "Use checklists." || rows[0].Contains != "invoice" {
		t.Fatalf("saved reviewed preference: %+v %v", rows, err)
	}
}
