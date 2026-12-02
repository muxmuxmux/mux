package muxai

import (
	"regexp"
	"strings"

	"most/core/toolbroker"
)

// IntentScope is the set of action families a user's composer submit asked for. The host derives
// it from the trusted instruction text alone, before any model call; model output, tool data and
// compaction entries never add to it. A prompt with no action words is read-only: no draft or
// write tool is offered, and none is invoked if the model asks for one anyway.
type IntentScope struct {
	Actions map[string]bool
}

// Action families. A tool's Action ("chat.send") matches its family prefix ("chat") or the exact
// action.
const (
	IntentDraft    = "drafts"
	IntentChat     = "chat"
	IntentEmail    = "email"
	IntentCalendar = "calendar"
	IntentRule     = "rule"
	IntentDevice   = "device"
)

var intentWords = []struct {
	family string
	re     *regexp.Regexp
}{
	{IntentDraft, regexp.MustCompile(`\b(draft|compose|write (a|an|the|my)? ?(reply|message|email|note|response)|prepare (a|an)? ?(reply|response|message|email))\b`)},
	{IntentChat, regexp.MustCompile(`\b(send|reply|respond|forward|react|archive|remind me)\b`)},
	{IntentEmail, regexp.MustCompile(`\b(send|reply|respond|forward)\b`)},
	{IntentCalendar, regexp.MustCompile(`\b(schedule|book|reschedule|invite|add (it|this|that|an event|a meeting) to (my )?calendar|create (an |a )?(event|meeting))\b`)},
	{IntentDevice, regexp.MustCompile(`\b(where am i|my (current )?location|clipboard|paste|copy (it|this|that)|take a (photo|picture)|camera|flashlight|torch|aloud|out loud|speak|say (it|this|that)|(pick|choose) (a |some |my )?(photos?|pictures?|contact)|alarm|timer|open (the )?clock)\b`)},
	{IntentRule, regexp.MustCompile(`\b(whenever|every time|each time|from now on|(create|make|add|set up|change|edit|update|pause|delete|remove) (a |an |my |the |that )?rules?|notify me|alert me|group (my )?notifications|when [^?]* (arrives|comes in|emails me|messages me|writes))\b`)},
}

// DeriveIntent reads action families from one trusted composer submit. Replies and sends also
// allow drafts, because the default outcome of a reply request is a draft the user sends.
func DeriveIntent(instruction string) IntentScope {
	text := strings.ToLower(instruction)
	s := IntentScope{Actions: map[string]bool{}}
	for _, w := range intentWords {
		if w.re.MatchString(text) {
			s.Actions[w.family] = true
		}
	}
	if s.Actions[IntentChat] || s.Actions[IntentEmail] {
		s.Actions[IntentDraft] = true
	}
	return s
}

// Allows reports whether an action ("chat.send", "drafts.write", "rule.create") is in scope.
func (s IntentScope) Allows(action string) bool {
	if action == "" || s.Actions == nil {
		return false
	}
	if s.Actions[action] {
		return true
	}
	family, _, _ := strings.Cut(action, ".")
	if family == "phone" || family == "mac" {
		family = IntentDevice
	}
	return s.Actions[family]
}

// Empty reports a read-only turn.
func (s IntentScope) Empty() bool { return len(s.Actions) == 0 }

// BrokerScopes maps the intent to the broker's action scopes, for toolbroker.SetIntent.
func (s IntentScope) BrokerScopes() []toolbroker.Scope {
	var out []toolbroker.Scope
	for _, sc := range toolbroker.ActionScopes {
		if s.Allows(string(sc)) {
			out = append(out, sc)
		}
	}
	if s.Allows(string(ScopeRuleCreate)) {
		out = append(out, ScopeRuleCreate)
	}
	return out
}

// ScopeRuleCreate is the action scope of rule proposals (mux-ai.md "Rules").
const ScopeRuleCreate toolbroker.Scope = "rule.create"
