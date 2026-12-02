// Package phonetools is the private phone.* tool registry for the on-device Mux AI agent
// (phone-tools.md). It is reachable only in-process: no listener, socket, pipe or MCP server
// lists or invokes it.
package phonetools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"unicode/utf8"
)

// Consent is how a call is authorized (phone-tools.md "Consent").
type Consent string

const (
	// ConsentSession tools run once the user enables them for the agent session.
	ConsentSession Consent = "session"
	// ConsentPerUse tools need the user's approval of each exact call.
	ConsentPerUse Consent = "per_use"
	// ConsentNone is used only for a call that stops an effect, such as turning the torch off.
	ConsentNone Consent = "none"
)

// ResultClass says what a result may carry back to the agent (phone-tools.md "Results stay on
// the device").
type ResultClass string

const (
	// ResultCoarse results carry coarse device values.
	ResultCoarse ResultClass = "coarse"
	// ResultReceipt results are content-free: what happened plus coarse metadata.
	ResultReceipt ResultClass = "receipt"
)

// field kinds a result value may have. Anything else is dropped before delivery.
type fieldKind int

const (
	kindBool fieldKind = iota
	kindInt
	kindNumber
	kindEnum
	kindVersion
	kindNumbers3
)

type fieldSpec struct {
	kind     fieldKind
	min, max float64
	enum     []string
}

// Tool is one catalog entry.
type Tool struct {
	Name        string
	Description string
	Schema      string
	Class       ResultClass
	// Foreground tools need the app visible and unlocked for the whole call.
	Foreground bool
	// consent returns the consent class for canonical args.
	consent func(args map[string]any) Consent
	// parse validates raw args and returns their canonical form.
	parse  func(raw json.RawMessage) (map[string]any, error)
	result map[string]fieldSpec
	// deadline returns the request deadline in milliseconds for canonical args.
	deadline func(args map[string]any) int64
	// fix adjusts a filtered result for canonical args (for example keeping approximate
	// location coarse).
	fix func(args, result map[string]any)
}

// Consent returns the consent class for canonical args.
func (t *Tool) Consent(args map[string]any) Consent { return t.consent(args) }

const defaultDeadlineMs = 10_000

// interactiveDeadlineMs bounds tools where the user acts in a system UI (pickers, camera, Clock,
// paste, TTS playback).
const interactiveDeadlineMs = 120_000

var (
	localeRe  = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8}){0,3}$`)
	versionRe = regexp.MustCompile(`^[0-9A-Za-z.+_-]{1,32}$`)
)

func sessionConsent(map[string]any) Consent { return ConsentSession }
func perUse(map[string]any) Consent         { return ConsentPerUse }
func fixed(ms int64) func(map[string]any) int64 {
	return func(map[string]any) int64 { return ms }
}

// noArgs accepts an absent, null or empty object.
func noArgs(raw json.RawMessage) (map[string]any, error) {
	if _, err := decodeObject(raw, nil); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

// decodeObject decodes raw as a JSON object whose keys must be in allowed.
func decodeObject(raw json.RawMessage, allowed []string) (map[string]any, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return map[string]any{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("arguments must be a JSON object")
	}
	if dec.More() {
		return nil, fmt.Errorf("arguments must be one JSON object")
	}
	for k := range m {
		ok := false
		for _, a := range allowed {
			if k == a {
				ok = true
				break
			}
		}
		if !ok {
			return nil, fmt.Errorf("unknown argument %q", k)
		}
	}
	return m, nil
}

func intArg(m map[string]any, key string, def, lo, hi int64) (int64, error) {
	v, ok := m[key]
	if !ok {
		return def, nil
	}
	n, ok := v.(json.Number)
	if !ok {
		return 0, fmt.Errorf("%s must be a number", key)
	}
	i, err := n.Int64()
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer", key)
	}
	if i < lo || i > hi {
		return 0, fmt.Errorf("%s must be between %d and %d", key, lo, hi)
	}
	return i, nil
}

func enumArg(m map[string]any, key, def string, values ...string) (string, error) {
	v, ok := m[key]
	if !ok {
		return def, nil
	}
	s, ok := v.(string)
	if ok {
		for _, e := range values {
			if s == e {
				return s, nil
			}
		}
	}
	return "", fmt.Errorf("%s must be one of %v", key, values)
}

// textArg returns a required string of 1..maxChars characters without control characters other
// than newline and tab.
func textArg(m map[string]any, key string, maxChars int) (string, error) {
	v, ok := m[key]
	if !ok {
		return "", fmt.Errorf("%s is required", key)
	}
	s, ok := v.(string)
	if !ok || !utf8.ValidString(s) {
		return "", fmt.Errorf("%s must be text", key)
	}
	n := utf8.RuneCountInString(s)
	if n == 0 || n > maxChars {
		return "", fmt.Errorf("%s must be 1 to %d characters", key, maxChars)
	}
	for _, r := range s {
		if r < 0x20 && r != '\n' && r != '\t' || r == 0x7f {
			return "", fmt.Errorf("%s contains a control character", key)
		}
	}
	return s, nil
}

var catalog = []*Tool{
	{
		Name:        "phone.battery.get",
		Description: "Battery percentage, whether it is charging and whether battery saver is on.",
		Schema:      `{"type":"object","properties":{},"additionalProperties":false}`,
		Class:       ResultCoarse,
		consent:     sessionConsent,
		parse:       noArgs,
		deadline:    fixed(defaultDeadlineMs),
		result: map[string]fieldSpec{
			"present":  {kind: kindBool},
			"percent":  {kind: kindInt, min: 0, max: 100},
			"charging": {kind: kindBool},
			"saver":    {kind: kindBool},
		},
	},
	{
		Name:        "phone.network.get",
		Description: "Whether the device is connected, whether internet access is validated, whether the connection is metered, and the transport type. No addresses or network names.",
		Schema:      `{"type":"object","properties":{},"additionalProperties":false}`,
		Class:       ResultCoarse,
		consent:     sessionConsent,
		parse:       noArgs,
		deadline:    fixed(defaultDeadlineMs),
		result: map[string]fieldSpec{
			"connected": {kind: kindBool},
			"validated": {kind: kindBool},
			"metered":   {kind: kindBool},
			"transport": {kind: kindEnum, enum: []string{"wifi", "cellular", "ethernet", "other", "none"}},
		},
	},
	{
		Name:        "phone.device.get",
		Description: "The platform, OS major version, broad form factor and app version. No identifiers, accounts or app list.",
		Schema:      `{"type":"object","properties":{},"additionalProperties":false}`,
		Class:       ResultCoarse,
		consent:     sessionConsent,
		parse:       noArgs,
		deadline:    fixed(defaultDeadlineMs),
		result: map[string]fieldSpec{
			"platform":    {kind: kindEnum, enum: []string{"android", "macos"}},
			"os_major":    {kind: kindInt, min: 0, max: 1000},
			"form_factor": {kind: kindEnum, enum: []string{"phone", "tablet", "desktop"}},
			"app_version": {kind: kindVersion},
		},
	},
	{
		Name:        "phone.notifications.status",
		Description: "Whether mux may post notifications. Nothing about any notification.",
		Schema:      `{"type":"object","properties":{},"additionalProperties":false}`,
		Class:       ResultCoarse,
		consent:     sessionConsent,
		parse:       noArgs,
		deadline:    fixed(defaultDeadlineMs),
		result:      map[string]fieldSpec{"enabled": {kind: kindBool}},
	},
	{
		Name:        "phone.sensors.sample",
		Description: "One short capture of the accelerometer, gyroscope or ambient light sensor, returned as minimum, maximum and mean per axis. At most 2 seconds at 20 Hz.",
		Schema:      `{"type":"object","properties":{"kind":{"type":"string","enum":["accelerometer","gyroscope","light"]},"durationMs":{"type":"integer","minimum":50,"maximum":2000,"default":500},"rateHz":{"type":"integer","minimum":1,"maximum":20,"default":10}},"required":["kind"],"additionalProperties":false}`,
		Class:       ResultCoarse,
		Foreground:  true,
		consent:     sessionConsent,
		parse: func(raw json.RawMessage) (map[string]any, error) {
			m, err := decodeObject(raw, []string{"kind", "durationMs", "rateHz"})
			if err != nil {
				return nil, err
			}
			if _, ok := m["kind"]; !ok {
				return nil, fmt.Errorf("kind is required")
			}
			kind, err := enumArg(m, "kind", "", "accelerometer", "gyroscope", "light")
			if err != nil {
				return nil, err
			}
			d, err := intArg(m, "durationMs", 500, 50, 2000)
			if err != nil {
				return nil, err
			}
			r, err := intArg(m, "rateHz", 10, 1, 20)
			if err != nil {
				return nil, err
			}
			return map[string]any{"kind": kind, "durationMs": d, "rateHz": r}, nil
		},
		deadline: func(a map[string]any) int64 { return a["durationMs"].(int64) + 3000 },
		result: map[string]fieldSpec{
			"kind":    {kind: kindEnum, enum: []string{"accelerometer", "gyroscope", "light"}},
			"samples": {kind: kindInt, min: 0, max: 40},
			"min":     {kind: kindNumbers3},
			"max":     {kind: kindNumbers3},
			"mean":    {kind: kindNumbers3},
		},
	},
	{
		Name:        "phone.location.current",
		Description: "Takes one new location fix after the user approves, and shows it to the user in mux. Returns a receipt with the precision, accuracy and fix age, not the position.",
		Schema:      `{"type":"object","properties":{"precision":{"type":"string","enum":["approximate","precise"],"default":"approximate"},"timeoutMs":{"type":"integer","minimum":1000,"maximum":15000,"default":10000}},"additionalProperties":false}`,
		Class:       ResultReceipt,
		Foreground:  true,
		consent:     perUse,
		parse: func(raw json.RawMessage) (map[string]any, error) {
			m, err := decodeObject(raw, []string{"precision", "timeoutMs"})
			if err != nil {
				return nil, err
			}
			p, err := enumArg(m, "precision", "approximate", "approximate", "precise")
			if err != nil {
				return nil, err
			}
			t, err := intArg(m, "timeoutMs", 10_000, 1000, 15_000)
			if err != nil {
				return nil, err
			}
			return map[string]any{"precision": p, "timeoutMs": t}, nil
		},
		// The fix itself is bounded by timeoutMs; the user then reads it on the card.
		deadline: func(a map[string]any) int64 { return a["timeoutMs"].(int64) + interactiveDeadlineMs },
		result: map[string]fieldSpec{
			"precision":  {kind: kindEnum, enum: []string{"approximate", "precise"}},
			"accuracy_m": {kind: kindNumber, min: 0, max: 1e6},
			"fix_age_ms": {kind: kindInt, min: 0, max: 86_400_000},
		},
		fix: func(args, res map[string]any) {
			if args["precision"] == "approximate" {
				res["precision"] = "approximate"
				if a, ok := res["accuracy_m"].(float64); !ok || a < ApproximateMinAccuracyM {
					res["accuracy_m"] = float64(ApproximateMinAccuracyM)
				}
			}
		},
	},
	{
		Name:        "phone.clipboard.paste_text",
		Description: "Asks the user to paste text into mux, preview it and approve. The text stays on the device; returns a receipt with the character count.",
		Schema:      `{"type":"object","properties":{"maxChars":{"type":"integer","minimum":1,"maximum":1024,"default":1024}},"additionalProperties":false}`,
		Class:       ResultReceipt,
		Foreground:  true,
		consent:     perUse,
		parse: func(raw json.RawMessage) (map[string]any, error) {
			m, err := decodeObject(raw, []string{"maxChars"})
			if err != nil {
				return nil, err
			}
			n, err := intArg(m, "maxChars", 1024, 1, 1024)
			if err != nil {
				return nil, err
			}
			return map[string]any{"maxChars": n}, nil
		},
		deadline: fixed(interactiveDeadlineMs),
		result:   map[string]fieldSpec{"chars": {kind: kindInt, min: 0, max: 1024}},
	},
	{
		Name:        "phone.clipboard.copy_text",
		Description: "Copies up to 1,024 characters to the clipboard after the user sees and approves them. The clip is marked sensitive.",
		Schema:      `{"type":"object","properties":{"text":{"type":"string","minLength":1,"maxLength":1024}},"required":["text"],"additionalProperties":false}`,
		Class:       ResultReceipt,
		Foreground:  true,
		consent:     perUse,
		parse: func(raw json.RawMessage) (map[string]any, error) {
			m, err := decodeObject(raw, []string{"text"})
			if err != nil {
				return nil, err
			}
			t, err := textArg(m, "text", 1024)
			if err != nil {
				return nil, err
			}
			return map[string]any{"text": t}, nil
		},
		deadline: fixed(defaultDeadlineMs),
		result:   map[string]fieldSpec{"copied": {kind: kindBool}},
	},
	{
		Name:        "phone.photo.pick",
		Description: "Opens the system photo picker for still images. The photos stay on the device; returns a receipt with the number picked.",
		Schema:      `{"type":"object","properties":{"kind":{"type":"string","enum":["image"],"default":"image"},"maxItems":{"type":"integer","minimum":1,"maximum":3,"default":1}},"additionalProperties":false}`,
		Class:       ResultReceipt,
		Foreground:  true,
		consent:     perUse,
		parse: func(raw json.RawMessage) (map[string]any, error) {
			m, err := decodeObject(raw, []string{"kind", "maxItems"})
			if err != nil {
				return nil, err
			}
			k, err := enumArg(m, "kind", "image", "image")
			if err != nil {
				return nil, err
			}
			n, err := intArg(m, "maxItems", 1, 1, 3)
			if err != nil {
				return nil, err
			}
			return map[string]any{"kind": k, "maxItems": n}, nil
		},
		deadline: fixed(interactiveDeadlineMs),
		result:   map[string]fieldSpec{"count": {kind: kindInt, min: 0, max: 3}},
	},
	{
		Name:        "phone.camera.capture_photo",
		Description: "Opens the camera so the user can take one photo. The photo stays on the device; returns a receipt.",
		Schema:      `{"type":"object","properties":{"facing":{"type":"string","enum":["back","front"],"default":"back"}},"additionalProperties":false}`,
		Class:       ResultReceipt,
		Foreground:  true,
		consent:     perUse,
		parse: func(raw json.RawMessage) (map[string]any, error) {
			m, err := decodeObject(raw, []string{"facing"})
			if err != nil {
				return nil, err
			}
			f, err := enumArg(m, "facing", "back", "back", "front")
			if err != nil {
				return nil, err
			}
			return map[string]any{"facing": f}, nil
		},
		deadline: fixed(interactiveDeadlineMs),
		result:   map[string]fieldSpec{"captured": {kind: kindBool}},
	},
	{
		Name:        "phone.contacts.pick",
		Description: "Opens the system contact picker so the user can pick one contact's name, phone number or email, which mux shows to the user. Returns a receipt, not the value.",
		Schema:      `{"type":"object","properties":{"field":{"type":"string","enum":["name","phone","email"],"default":"name"}},"additionalProperties":false}`,
		Class:       ResultReceipt,
		Foreground:  true,
		consent:     perUse,
		parse: func(raw json.RawMessage) (map[string]any, error) {
			m, err := decodeObject(raw, []string{"field"})
			if err != nil {
				return nil, err
			}
			f, err := enumArg(m, "field", "name", "name", "phone", "email")
			if err != nil {
				return nil, err
			}
			return map[string]any{"field": f}, nil
		},
		deadline: fixed(interactiveDeadlineMs),
		result: map[string]fieldSpec{
			"picked": {kind: kindBool},
			"field":  {kind: kindEnum, enum: []string{"name", "phone", "email"}},
		},
	},
	{
		Name:        "phone.alarm.open_clock",
		Description: "Opens the Clock app's alarms so the user can set an alarm or timer there. Returns whether it opened.",
		Schema:      `{"type":"object","properties":{},"additionalProperties":false}`,
		Class:       ResultReceipt,
		Foreground:  true,
		consent:     perUse,
		parse:       noArgs,
		deadline:    fixed(defaultDeadlineMs),
		result:      map[string]fieldSpec{"opened": {kind: kindBool}},
	},
	{
		Name:        "phone.flashlight.set",
		Description: "Turns the flashlight on or off. It turns itself off after 30 seconds or when mux leaves the screen. Turning it on needs the user's approval.",
		Schema:      `{"type":"object","properties":{"enabled":{"type":"boolean"}},"required":["enabled"],"additionalProperties":false}`,
		Class:       ResultReceipt,
		Foreground:  true,
		consent: func(a map[string]any) Consent {
			if a["enabled"] == true {
				return ConsentPerUse
			}
			return ConsentNone
		},
		parse: func(raw json.RawMessage) (map[string]any, error) {
			m, err := decodeObject(raw, []string{"enabled"})
			if err != nil {
				return nil, err
			}
			e, ok := m["enabled"].(bool)
			if !ok {
				return nil, fmt.Errorf("enabled must be true or false")
			}
			return map[string]any{"enabled": e}, nil
		},
		deadline: fixed(defaultDeadlineMs),
		result: map[string]fieldSpec{
			"enabled":     {kind: kindBool},
			"auto_off_ms": {kind: kindInt, min: 0, max: FlashlightAutoOffMs},
		},
	},
	{
		Name:        "phone.tts.speak",
		Description: "Speaks up to 500 characters aloud with an offline voice after the user sees and approves the text. Returns the playback status.",
		Schema:      `{"type":"object","properties":{"text":{"type":"string","minLength":1,"maxLength":500},"locale":{"type":"string"}},"required":["text"],"additionalProperties":false}`,
		Class:       ResultReceipt,
		Foreground:  true,
		consent:     perUse,
		parse: func(raw json.RawMessage) (map[string]any, error) {
			m, err := decodeObject(raw, []string{"text", "locale"})
			if err != nil {
				return nil, err
			}
			t, err := textArg(m, "text", 500)
			if err != nil {
				return nil, err
			}
			out := map[string]any{"text": t}
			if v, ok := m["locale"]; ok {
				l, ok := v.(string)
				if !ok || !localeRe.MatchString(l) {
					return nil, fmt.Errorf("locale must be a language tag such as en-US")
				}
				out["locale"] = l
			}
			return out, nil
		},
		deadline: fixed(interactiveDeadlineMs),
		result:   map[string]fieldSpec{"status": {kind: kindEnum, enum: []string{"spoken", "stopped"}}},
	},
}

// ApproximateMinAccuracyM is the least accuracy an approximate location receipt reports.
const ApproximateMinAccuracyM = 2000

// FlashlightAutoOffMs is when the torch turns itself off.
const FlashlightAutoOffMs = 30_000

var byName = func() map[string]*Tool {
	m := make(map[string]*Tool, len(catalog))
	for _, t := range catalog {
		m[t.Name] = t
	}
	return m
}()

// Lookup returns the catalog entry for name.
func Lookup(name string) (*Tool, bool) {
	t, ok := byName[name]
	return t, ok
}

// Names returns every tool name in catalog order.
func Names() []string {
	out := make([]string, len(catalog))
	for i, t := range catalog {
		out[i] = t.Name
	}
	return out
}

// filterResult keeps only declared fields with values of the declared kind and range, so that a
// host bug cannot put a sensitive value into what the agent receives.
func (t *Tool) filterResult(raw json.RawMessage) map[string]any {
	out := map[string]any{}
	if len(bytes.TrimSpace(raw)) == 0 {
		return out
	}
	var in map[string]any
	if json.Unmarshal(raw, &in) != nil {
		return out
	}
	for k, spec := range t.result {
		v, ok := in[k]
		if !ok {
			continue
		}
		if fv, ok := spec.accept(v); ok {
			out[k] = fv
		}
	}
	return out
}

func (s fieldSpec) accept(v any) (any, bool) {
	switch s.kind {
	case kindBool:
		b, ok := v.(bool)
		return b, ok
	case kindInt:
		f, ok := v.(float64)
		if !ok || f != math.Trunc(f) || f < s.min || f > s.max {
			return nil, false
		}
		return int64(f), true
	case kindNumber:
		f, ok := v.(float64)
		if !ok || math.IsNaN(f) || f < s.min || f > s.max {
			return nil, false
		}
		return math.Round(f*10) / 10, true
	case kindEnum:
		str, ok := v.(string)
		if !ok {
			return nil, false
		}
		for _, e := range s.enum {
			if str == e {
				return str, true
			}
		}
		return nil, false
	case kindVersion:
		str, ok := v.(string)
		return str, ok && versionRe.MatchString(str)
	case kindNumbers3:
		arr, ok := v.([]any)
		if !ok || len(arr) == 0 || len(arr) > 3 {
			return nil, false
		}
		out := make([]float64, len(arr))
		for i, x := range arr {
			f, ok := x.(float64)
			if !ok || math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) > 1e6 {
				return nil, false
			}
			out[i] = math.Round(f*1000) / 1000
		}
		return out, true
	}
	return nil, false
}
