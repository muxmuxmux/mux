package muxai

import (
	"regexp"
	"slices"
	"strings"

	"most/core/toolbroker"
)

// IntentScope is the host-held scope of actions for a turn. Model output and retrieved
// data cannot add to it.
type IntentScope struct {
	Actions map[string]bool
	// Denied are exact actions taken out of a family the words allow (WithoutSends).
	Denied map[string]bool
}

// Action families. A broker tool with several chat actions uses IntentChat as its coarse
// descriptor and still needs the exact action scope for its arguments.
const (
	IntentDraft    = "drafts"
	IntentChat     = "chat"
	IntentEmail    = "email"
	IntentCalendar = "calendar"
	IntentRule     = "rule"
	IntentFollowup = "followups"
)

func requestedAction(verbs string) *regexp.Regexp {
	return regexp.MustCompile(`(?:^|[.!?,\n]\s*|\b(?:and|then)\s+)(?:please\s+)?` +
		`(?:(?:can|could|would|will) you (?:please )?|i want you to )?(?:` + verbs + `)\b`)
}

var intentWords = []struct {
	family string
	re     *regexp.Regexp
}{
	{IntentDraft, regexp.MustCompile(`\b(draft|compose|write (a|an|the|my)? ?(reply|message|email|note|response)|prepare (a|an)? ?(reply|response|message|email))\b`)},
	{string(toolbroker.ScopeChatArchive), requestedAction(`(?:un)?archive`)},
	{string(toolbroker.ScopeChatReact), requestedAction(`react to`)},
	{string(toolbroker.ScopeChatReminder), requestedAction(`remind me`)},
	{string(toolbroker.ScopeCalendarCreate), requestedAction(
		`(?:schedule|reschedule) (?:[a-z][a-z0-9'-]* ){0,3}(?:event|meeting|appointment|call|lunch|dinner|breakfast|checkup|interview|it|this|that)` +
			`|book (?:a |an |the )?(?:event|meeting|appointment|call|lunch|dinner|breakfast)` +
			`|invite [^.!?,\n]+ to (?:a |an |the |my )?(?:event|meeting|appointment|call|lunch|dinner|breakfast)` +
			`|(?:add|put) (?:it|this|that|(?:[a-z][a-z0-9'-]* ){0,3}(?:event|meeting|appointment|call)) (?:to|on) (?:my |the )?calendar` +
			`|(?:create|add|make) (?:an |a |the )?(?:new )?(?:calendar )?(?:event|meeting|appointment)`)},
	{IntentFollowup, regexp.MustCompile(`\b(update|edit|change|rename|close|reopen|complete|mark) (my |the |this |that |a )?follow[- ]?up\b`)},
	{IntentRule, regexp.MustCompile(`\b(whenever|every time|each time|from now on|(create|make|add|set up|change|edit|update|pause|delete|remove) (a |an |my |the |that )?rules?|notify me|alert me|group (my )?notifications|when [^?]* (arrives|comes in|emails me|messages me|writes))\b`)},
}

const messagePosition = `(?:my |this |that |the )?(?:(?:last|first|second|third|fourth|fifth|sixth|seventh|eighth|ninth|tenth|\d{1,3}(?:st|nd|rd|th)) )?message`

var (
	editMessageRequest   = requestedAction("edit " + messagePosition)
	deleteMessageRequest = requestedAction("(?:remove|delete) " + messagePosition)
	messageActionQuote   = regexp.MustCompile(`"(?:[^"\\]|\\.)*(?:"|$)|“[^”]*(?:”|$)|‘[^’]*(?:’|$)|(?:^|[\s:\[({])'[^']*'` +
		"|`[^`]*(?:`|$)")
	messageActionReminder = regexp.MustCompile(`\bremind me(?:\s+[^.!?\n,]{0,48})?\s+(?:to|that i (?:should|need to))\b[^.!?\n]*`)
)

const (
	ScopeCalendarCreateLocal  toolbroker.Scope = "calendar.create_local"
	ScopeAssistantDraftSave   toolbroker.Scope = "drafts.save"
	ScopeAssistantDraftDelete toolbroker.Scope = "drafts.delete"
)

const localCalendarCommand = `^(?:please )?(?:(?:can|could|would|will) you (?:please )?|i want you to )?(?:create|make|add) (?:(?:a|another|my|the) )?(?:new )?(?:(?:device[- ]local|local|on[- ]device|phone[- ]only|android[- ]local) )?calendar\b`

var createCalendarWords = regexp.MustCompile(localCalendarCommand)
var calendarEventWords = regexp.MustCompile(`^\s+(event|entry|meeting|appointment|reminder|invitation)\b`)
var calendarProviderWords = regexp.MustCompile(`\b(on|in|using|under|for|with|to|via|through) ((my|the|a|an|our|work|personal) )*(google|gmail|icloud|apple|iphone|mac|outlook|microsoft|exchange|office ?365|yahoo|caldav|nextcloud|fastmail|proton|zoho|cloud|shared account|work account)\b`)

func requestsDeviceLocalCalendar(text string) bool {
	match := createCalendarWords.FindStringIndex(text)
	if match == nil {
		return false
	}
	destination := text[match[1]:]
	return !calendarEventWords.MatchString(destination) && !calendarProviderWords.MatchString(destination)
}

// deviceWords map the user's own words to the one phone capability they ask for
// (phone-tools.md "Consent"). Each match adds only that capability's scope: asking to read
// something aloud never lets the model read the location, the clipboard, photos or contacts.
var deviceWords = []struct {
	scope string
	re    *regexp.Regexp
}{
	{"phone.tts", regexp.MustCompile(`\b(aloud|out loud|speak (it|this|that|them)|speak (the|this|that|my|your) [a-z]+|read (it|this|that|them|the [a-z]+) (to me|out)|read (it|this|that|them) for me|read (me|to me) (the|this|that|your|my) [a-z]+)\b`)},
	{"phone.flashlight", regexp.MustCompile(`\b(flashlight|torch)\b`)},
	{"phone.alarm", regexp.MustCompile(`\b(alarm|timer|open (the )?clock|clock app)\b`)},
	// Capture and private reads need a verb: a bare noun ("the camera", "my location") can be the
	// subject of a question about content, and under Allow the words are the whole gate.
	{"phone.location", regexp.MustCompile(`\b(where am i|where i am|what'?s my (current |exact )?location|(share|send|get|find|tell me) my (current |exact )?location|my current location)\b`)},
	{"phone.clipboard", regexp.MustCompile(`\b((what'?s|what is|read|check|show|get) (in |on )?(my |the )?clipboard|from (my |the )?clipboard|paste (it|what i copied)|copy (it|this|that) to (my |the )?clipboard)\b`)},
	{"phone.camera", regexp.MustCompile(`\b((take|snap) (a |my )?(photo|picture|selfie)|open (the )?camera)\b`)},
	{"phone.photo", regexp.MustCompile(`\b((pick|choose|select) (a |some |my |the )?(photos?|pictures?|images?)|from my gallery)\b`)},
	{"phone.contacts", regexp.MustCompile(`\b(pick|choose|select) (a |one )?contact\b`)},
	{"phone.battery", regexp.MustCompile(`\bbattery\b`)},
	{"phone.network", regexp.MustCompile(`\b(network|wi-?fi|mobile data|am i online|internet connection)\b`)},
	{"phone.device", regexp.MustCompile(`\b(android version|os version|which (phone|device)|app version)\b`)},
	{"phone.notifications", regexp.MustCompile(`\bnotifications? (are |is )?(on|off|enabled|allowed|blocked)\b`)},
	{"phone.sensors", regexp.MustCompile(`\b(accelerometer|gyroscope|light sensor|light level|sensors?)\b`)},
}

// ScopeFeedbackSend is the action scope of mux.send_feedback (login-and-health.md "From the mux
// assistant"). MCP clients are never granted it.
const ScopeFeedbackSend toolbroker.Scope = "feedback.send"

// feedbackWords ask to send a feedback report. They need a verb: a bare "feedback" or "bug
// report" can be the subject of a question ("give me feedback on this draft", "summarize Bob's bug
// report").
var feedbackWords = []struct {
	scope toolbroker.Scope
	re    *regexp.Regexp
}{
	{ScopeFeedbackSend, regexp.MustCompile(`\b(send (my |some |a |this |the )?(feedback|bug report)|(report|file) (a |an |this |the )?(bug|problem|issue)|send (the |my )?logs)\b`)},
}

// DeriveIntent reads action families from one trusted composer submit. Replies and sends also
// allow drafts, because the default outcome of a reply request is a draft the user sends.
func DeriveIntent(instruction string) IntentScope {
	text := strings.ToLower(instruction)
	s := IntentScope{Actions: map[string]bool{}}
	if requestsDeviceLocalCalendar(strings.TrimSpace(text)) {
		s.Actions[string(ScopeCalendarCreateLocal)] = true
	}
	for _, w := range intentWords {
		if w.re.MatchString(text) {
			s.Actions[w.family] = true
		}
	}
	messageText := messageActionReminder.ReplaceAllString(messageActionQuote.ReplaceAllString(text, " "), " ")
	if editMessageRequest.MatchString(messageText) {
		s.Actions[string(toolbroker.ScopeChatEdit)] = true
	}
	if deleteMessageRequest.MatchString(messageText) {
		s.Actions[string(toolbroker.ScopeChatDelete)] = true
	}
	for _, w := range deviceWords {
		if w.re.MatchString(text) {
			s.Actions[w.scope] = true
		}
	}
	for _, w := range feedbackWords {
		if w.re.MatchString(text) {
			s.Actions[string(w.scope)] = true
		}
	}
	if AsksToSend(text) {
		s.Actions[string(toolbroker.ScopeChatSend)] = true
		s.Actions[string(toolbroker.ScopeEmailSend)] = true
		s.Actions[IntentDraft] = true
	} else if remindToSend.MatchString(text) {
		s.Actions[IntentDraft] = true
	}
	return s
}

// ForegroundIntent uses the authenticated turn's action grants.
func ForegroundIntent(scopes []toolbroker.Scope) IntentScope {
	actions := make(map[string]bool, len(scopes))
	for _, scope := range scopes {
		actions[string(scope)] = true
	}
	return IntentScope{Actions: actions}
}

// Allows reports whether an action ("chat.send", "drafts.write", "rule.create") is in scope.
func (s IntentScope) Allows(action string) bool {
	if action == "" || s.Actions == nil || s.Denied[action] {
		return false
	}
	switch action {
	case string(ScopeCalendarCreateLocal), string(ScopeAssistantDraftSave), string(ScopeAssistantDraftDelete):
		return s.Actions[action]
	}
	family, rest, _ := strings.Cut(action, ".")
	if family == "mac" {
		// Mac device tools register under phone.*; no mac.* action is ever allowed.
		return false
	}
	if family == "phone" {
		// A device tool ("phone.tts.speak") or scope ("phone.tts") is allowed only by its own
		// capability, never by another device word.
		capability, _, _ := strings.Cut(rest, ".")
		return s.Actions["phone."+capability]
	}
	if s.Actions[action] {
		return true
	}
	if action == IntentChat {
		for _, scope := range toolbroker.ActionScopes {
			exact := string(scope)
			if strings.HasPrefix(exact, "chat.") && s.Actions[exact] && !s.Denied[exact] {
				return true
			}
		}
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
	if s.Allows(string(ScopeFollowupUpdate)) {
		out = append(out, ScopeFollowupUpdate)
	}
	for _, scope := range []toolbroker.Scope{ScopeCalendarCreateLocal, ScopeAssistantDraftSave, ScopeAssistantDraftDelete} {
		if s.Allows(string(scope)) {
			out = append(out, scope)
		}
	}
	return out
}

const ScopeFollowupUpdate toolbroker.Scope = "followups.update"
const ScopeScheduledFollowupWrite toolbroker.Scope = "scheduled_followups.write"

// ScopeRuleCreate is the action scope of rule proposals (mux-ai.md "Rules").
const ScopeRuleCreate toolbroker.Scope = "rule.create"

// Send operations are recognized in the user's instruction after skipping quotes and reminders.
const timedSendPrefix = `^(?:(?:today|tomorrow)\s+)?at\s+\d{1,2}(?::\d{2})?(?:\s*(?:am|pm))?\s+`
const blastSendCommand = `send (?:(?:a|the|my|this|that) )?(?:(?:new|saved) )?blast`

var (
	sendWords      = requestedAction(`send|reply|respond|forward`)
	timedSend      = regexp.MustCompile(timedSendPrefix + `(?:send|reply|respond|forward)\b`)
	remindToSend   = regexp.MustCompile(`\bremind me (to |that i should |that i need to )?(send|reply|respond|forward)\b`)
	blastSendWords = requestedAction(blastSendCommand)
	timedBlastSend = regexp.MustCompile(timedSendPrefix + blastSendCommand + `\b`)
)

func sendInstructionText(text string) string {
	return messageActionReminder.ReplaceAllString(messageActionQuote.ReplaceAllString(strings.ToLower(text), " "), " ")
}

func blastCommandSpans(text string, command *regexp.Regexp) [][]int {
	var spans [][]int
	for _, span := range command.FindAllStringIndex(text, -1) {
		rest := strings.TrimSpace(text[span[1]:])
		if rest == "" || strings.ContainsRune(".,!?:", rune(rest[0])) {
			spans = append(spans, span)
			continue
		}
		word := strings.Fields(rest)[0]
		switch strings.TrimRight(word, ".,!?:") {
		case "named", "called", "to", "saying", "with", "now", "again", "and", "then":
			spans = append(spans, span)
		}
	}
	return spans
}

func withoutBlastCommand(text string, command *regexp.Regexp) string {
	var result strings.Builder
	var written int
	for _, span := range blastCommandSpans(text, command) {
		result.WriteString(text[written:span[0]])
		result.WriteByte(' ')
		written = span[1]
	}
	if written == 0 {
		return text
	}
	result.WriteString(text[written:])
	return result.String()
}

// AsksToSend reports whether trusted instructions ask mux itself to send or reply on an
// ordinary route. Only interactive turns can derive a separate Blast action.
func AsksToSend(text string) bool {
	t := strings.TrimSpace(sendInstructionText(text))
	t = withoutBlastCommand(withoutBlastCommand(t, timedBlastSend), blastSendWords)
	return sendWords.MatchString(t) || timedSend.MatchString(t)
}

// WithoutSends is the intent with sending taken out; drafts and the other families stay.
func (s IntentScope) WithoutSends() IntentScope {
	out := IntentScope{Actions: map[string]bool{}, Denied: map[string]bool{}}
	for k, v := range s.Actions {
		out.Actions[k] = v
	}
	for k, v := range s.Denied {
		out.Denied[k] = v
	}
	out.Denied[string(toolbroker.ScopeChatSend)] = true
	out.Denied[string(toolbroker.ScopeEmailSend)] = true
	return out
}

// Keys lists the actions the intent allows, sorted, for diagnostics.
func (s IntentScope) Keys() []string {
	out := make([]string, 0, len(s.Actions))
	for k, v := range s.Actions {
		if v {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}
