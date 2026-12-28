package muxai

import (
	"slices"
	"testing"

	"most/core/toolbroker"
)

func TestChatIntentSeparatesMutationPermissions(t *testing.T) {
	for prompt, expected := range map[string]toolbroker.Scope{
		"Archive this chat":                   toolbroker.ScopeChatArchive,
		"Unarchive this chat":                 toolbroker.ScopeChatArchive,
		"Could you react to Alice's message?": toolbroker.ScopeChatReact,
		"Remind me to send Alice the report":  toolbroker.ScopeChatReminder,
		"Edit my last message in this chat":   toolbroker.ScopeChatEdit,
		"Please delete that message":          toolbroker.ScopeChatDelete,
	} {
		t.Run(prompt, func(t *testing.T) {
			intent := DeriveIntent(prompt)
			if !intent.Allows(IntentChat) || !intent.Allows(string(expected)) {
				t.Fatalf("intent %v does not allow %s", intent.Keys(), expected)
			}
			for _, action := range []toolbroker.Scope{
				toolbroker.ScopeChatSend, toolbroker.ScopeEmailSend, toolbroker.ScopeChatArchive,
				toolbroker.ScopeChatReact, toolbroker.ScopeChatReminder, toolbroker.ScopeChatEdit, toolbroker.ScopeChatDelete,
			} {
				if slices.Contains(intent.BrokerScopes(), action) != (action == expected) {
					t.Errorf("unexpected grant for %s in %v", action, intent.Keys())
				}
			}
		})
	}
}

func TestChatIntentAcceptsExplicitMessagePositions(t *testing.T) {
	for prompt, actions := range map[string][]toolbroker.Scope{
		"React to the first message and delete my second message": {toolbroker.ScopeChatReact, toolbroker.ScopeChatDelete},
		"Can you edit my third message?":                          {toolbroker.ScopeChatEdit},
		"Please remove the 2nd message":                           {toolbroker.ScopeChatDelete},
		"Summarize the quote, then edit my first message":         {toolbroker.ScopeChatEdit},
	} {
		intent := DeriveIntent(prompt)
		for _, action := range []toolbroker.Scope{toolbroker.ScopeChatReact, toolbroker.ScopeChatEdit, toolbroker.ScopeChatDelete} {
			if intent.Allows(string(action)) != slices.Contains(actions, action) {
				t.Errorf("%q grants %v, expected %v", prompt, intent.Keys(), actions)
			}
		}
	}
}

func TestQuotedOrReminderMessagePositionsDoNotGrantMutation(t *testing.T) {
	for _, prompt := range []string{
		`Summarize "react to the first message and delete my second message"`,
		"What did Alice mean by “read the thread and edit my first message”?",
		"Summarize 'review the chat and delete my second message'",
		"Summarize `read and delete my second message`",
		"Remind me tomorrow to read the thread and delete my second message",
		"Remind me to edit my first message",
	} {
		intent := DeriveIntent(prompt)
		if intent.Allows(string(toolbroker.ScopeChatEdit)) || intent.Allows(string(toolbroker.ScopeChatDelete)) {
			t.Errorf("%q grants a message mutation: %v", prompt, intent.Keys())
		}
	}
}

func TestCalendarIntentNamesTheRequestedWrite(t *testing.T) {
	for _, prompt := range []string{
		"Can you put a dentist appointment on my calendar?",
		"Show my Friday plans and schedule a team meeting at 2",
		"Please add a new calendar event called Fixture review",
	} {
		intent := DeriveIntent(prompt)
		if !intent.Allows(string(toolbroker.ScopeCalendarCreate)) || intent.Allows(string(ScopeCalendarCreateLocal)) {
			t.Errorf("%q: got %v, expected event creation only", prompt, intent.Keys())
		}
	}

	intent := DeriveIntent("I want you to create a new calendar called Fixture")
	if !intent.Allows(string(ScopeCalendarCreateLocal)) || intent.Allows(string(toolbroker.ScopeCalendarCreate)) {
		t.Errorf("calendar creation intent = %v", intent.Keys())
	}

	for _, prompt := range []string{
		"Show my meeting schedule for Friday",
		"Find what Alice said about the book club",
		"What does the invite to Friday's meeting say?",
		"Don't add the event to my calendar",
	} {
		if intent := DeriveIntent(prompt); intent.Allows(string(toolbroker.ScopeCalendarCreate)) {
			t.Errorf("calendar inspection %q grants a write", prompt)
		}
	}
}

func TestCalendarToolOffersDoNotUseCurrentWording(t *testing.T) {
	const eventTool = "mux.calendar_create"
	const localTool = "mux.calendar_create_local"
	all := []ToolDescriptor{
		{Name: "mux.list_calendars", Class: ClassRead},
		{Name: eventTool, Class: ClassWrite, Action: string(toolbroker.ScopeCalendarCreate)},
		{Name: localTool, Class: ClassWrite, Action: string(ScopeCalendarCreateLocal)},
	}
	for _, text := range []string{
		"Create a calendar for me", "Create a calendar event called Project review",
		"Tomorrow at noon", "What is on my calendar?",
	} {
		p := Principal{Intent: DeriveIntent(text)}
		got := offered(all, p)
		if !slices.EqualFunc(got, all, func(a, b ToolDescriptor) bool { return a.Name == b.Name }) {
			t.Errorf("%q unexpectedly changed the tool list: %+v", text, got)
		}
	}
}

func TestBackgroundCalendarRetryDoesNotGrantAnEventWrite(t *testing.T) {
	for _, text := range []string{"Yes", "Yes, go ahead!", "Please try again", "Retry it."} {
		if DeriveIntent(text).Allows(string(toolbroker.ScopeCalendarCreate)) {
			t.Errorf("confirmation %q granted an autonomous event write", text)
		}
	}
}

func TestSendIntentNeedsAnInstructionToSend(t *testing.T) {
	for _, prompt := range []string{
		"Draft a reply to Alice",
		"Summarize the reply to Alice",
		"Tell me when I'm supposed to send the report",
		"Please don't send that",
	} {
		intent := DeriveIntent(prompt)
		if AsksToSend(prompt) || intent.Allows(string(toolbroker.ScopeChatSend)) || intent.Allows(string(toolbroker.ScopeEmailSend)) {
			t.Errorf("%q grants permission to send", prompt)
		}
	}
	if !AsksToSend("Check my calendar and reply to Alice when I’m free") {
		t.Error("a direct send after another request should still be understood")
	}
}
