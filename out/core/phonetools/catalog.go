// Package phonetools is the phone.* device tool catalog and the device dispatcher for the
// on-device mux assistant (phone-tools.md). The tools live only in the shared broker's private
// phone registry; no listener, socket, pipe or MCP server lists or invokes them.
package phonetools

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ResultClass says what a result may carry back to the agent (phone-tools.md "Results").
type ResultClass string

const (
	// ResultCoarse results carry coarse device values.
	ResultCoarse ResultClass = "coarse"
	// ResultReceipt results say what happened, with no content.
	ResultReceipt ResultClass = "receipt"
	// ResultValue results carry a sensitive value (a location, text, a contact field, images)
	// that the user approved sending to the session's model.
	ResultValue ResultClass = "value"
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
	kindString
	kindImages
	kindCoord
)

type fieldSpec struct {
	kind     fieldKind
	min, max float64
	enum     []string
}

// Image bounds for photo and camera results: the host sends downscaled JPEG re-encodes, which
// carry no metadata.
const (
	MaxImages     = 3
	MaxImageBytes = 1_500_000
	MaxImageSide  = 2048
)

// Tool is one catalog entry.
type Tool struct {
	Name  string
	Title string
	Class ResultClass
	// PerUse tools need the user's approval of each exact call; the others run once the user turns
	// on their scope for the agent session.
	PerUse bool
	// Foreground tools need the app visible and unlocked for the whole call.
	Foreground bool
	// parse validates raw args and returns their canonical form.
	parse  func(raw json.RawMessage) (map[string]any, error)
	result map[string]fieldSpec
	// deadline returns the request deadline in milliseconds for canonical args.
	deadline func(args map[string]any) int64
	// fix adjusts a filtered result for canonical args (for example keeping approximate
	// location coarse).
	fix func(args, result map[string]any)
}

// Scope is the broker grant scope the tool needs, such as "phone.location".
func (t *Tool) Scope() string {
	rest := strings.TrimPrefix(t.Name, "phone.")
	return "phone." + rest[:strings.IndexByte(rest, '.')]
}

const defaultDeadlineMs = 10_000

// interactiveDeadlineMs bounds tools where the user acts in a system UI (pickers, camera, Clock,
// paste, TTS playback).
const interactiveDeadlineMs = 120_000

var (
	localeRe  = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8}){0,3}$`)
	versionRe = regexp.MustCompile(`^[0-9A-Za-z.+_-]{1,32}$`)
)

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
	// The broker's idempotency key is not a tool argument.
	delete(m, "request_id")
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
		Name:     "phone.battery.get",
		Class:    ResultCoarse,
		parse:    noArgs,
		deadline: fixed(defaultDeadlineMs),
		result: map[string]fieldSpec{
			"present":  {kind: kindBool},
			"percent":  {kind: kindInt, min: 0, max: 100},
			"charging": {kind: kindBool},
			"saver":    {kind: kindBool},
		},
	},
	{
		Name:     "phone.network.get",
		Class:    ResultCoarse,
		parse:    noArgs,
		deadline: fixed(defaultDeadlineMs),
		result: map[string]fieldSpec{
			"connected": {kind: kindBool},
			"validated": {kind: kindBool},
			"metered":   {kind: kindBool},
			"transport": {kind: kindEnum, enum: []string{"wifi", "cellular", "ethernet", "other", "none"}},
		},
	},
	{
		Name:     "phone.device.get",
		Class:    ResultCoarse,
		parse:    noArgs,
		deadline: fixed(defaultDeadlineMs),
		result: map[string]fieldSpec{
			"platform":    {kind: kindEnum, enum: []string{"android", "macos"}},
			"os_major":    {kind: kindInt, min: 0, max: 1000},
			"form_factor": {kind: kindEnum, enum: []string{"phone", "tablet", "desktop"}},
			"app_version": {kind: kindVersion},
		},
	},
	{
		Name:     "phone.notifications.status",
		Class:    ResultCoarse,
		parse:    noArgs,
		deadline: fixed(defaultDeadlineMs),
		result:   map[string]fieldSpec{"enabled": {kind: kindBool}},
	},
	{
		Name:       "phone.sensors.sample",
		Class:      ResultCoarse,
		Foreground: true,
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
		Name:       "phone.location.current",
		Class:      ResultValue,
		Foreground: true,
		PerUse:     true,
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
			"latitude":   {kind: kindCoord, min: -90, max: 90},
			"longitude":  {kind: kindCoord, min: -180, max: 180},
		},
		fix: func(args, res map[string]any) {
			if _, ok := res["latitude"]; !ok {
				delete(res, "longitude")
			}
			if _, ok := res["longitude"]; !ok {
				delete(res, "latitude")
			}
			if args["precision"] == "approximate" || res["precision"] != "precise" {
				res["precision"] = "approximate"
				if a, ok := res["accuracy_m"].(float64); !ok || a < ApproximateMinAccuracyM {
					res["accuracy_m"] = float64(ApproximateMinAccuracyM)
				}
				for _, k := range []string{"latitude", "longitude"} {
					if v, ok := res[k].(float64); ok {
						res[k] = snapApproximate(v)
					}
				}
			}
		},
	},
	{
		Name:       "phone.clipboard.paste_text",
		Class:      ResultValue,
		Foreground: true,
		PerUse:     true,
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
		result: map[string]fieldSpec{
			"text":  {kind: kindString, max: 1024},
			"chars": {kind: kindInt, min: 0, max: 1024},
		},
		fix: func(args, res map[string]any) {
			if t, ok := res["text"].(string); ok {
				r := []rune(t)
				if n := int(args["maxChars"].(int64)); len(r) > n {
					r = r[:n]
				}
				res["text"] = string(r)
				res["chars"] = int64(len(r))
			}
		},
	},
	{
		Name:       "phone.clipboard.copy_text",
		Class:      ResultReceipt,
		Foreground: true,
		PerUse:     true,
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
		Name:       "phone.photo.pick",
		Class:      ResultValue,
		Foreground: true,
		PerUse:     true,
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
		result: map[string]fieldSpec{
			"count":  {kind: kindInt, min: 0, max: MaxImages},
			"sent":   {kind: kindBool},
			"images": {kind: kindImages},
		},
		fix: fixImages,
	},
	{
		Name:       "phone.camera.capture_photo",
		Class:      ResultValue,
		Foreground: true,
		PerUse:     true,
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
		result: map[string]fieldSpec{
			"captured": {kind: kindBool},
			"sent":     {kind: kindBool},
			"images":   {kind: kindImages},
		},
		fix: fixImages,
	},
	{
		Name:       "phone.contacts.pick",
		Class:      ResultValue,
		Foreground: true,
		PerUse:     true,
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
			"value":  {kind: kindString, max: 256},
		},
	},
	{
		Name:       "phone.alarm.open_clock",
		Class:      ResultReceipt,
		Foreground: true,
		PerUse:     true,
		parse:      noArgs,
		deadline:   fixed(defaultDeadlineMs),
		result:     map[string]fieldSpec{"opened": {kind: kindBool}},
	},
	{
		Name:       "phone.flashlight.on",
		Class:      ResultReceipt,
		Foreground: true,
		PerUse:     true,
		parse:      noArgs,
		deadline:   fixed(defaultDeadlineMs),
		result: map[string]fieldSpec{
			"enabled":     {kind: kindBool},
			"auto_off_ms": {kind: kindInt, min: 0, max: FlashlightAutoOffMs},
		},
	},
	{
		Name:       "phone.flashlight.off",
		Class:      ResultReceipt,
		Foreground: true,
		parse:      noArgs,
		deadline:   fixed(defaultDeadlineMs),
		result:     map[string]fieldSpec{"enabled": {kind: kindBool}},
	},
	{
		Name:       "phone.tts.speak",
		Class:      ResultReceipt,
		Foreground: true,
		PerUse:     true,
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

// ApproximateMinAccuracyM is the least accuracy an approximate location reports.
const ApproximateMinAccuracyM = 2000

// approximateGrid is the approximate location grid in degrees (about 2 km of latitude).
const approximateGrid = 0.02

func snapApproximate(v float64) float64 {
	return math.Round(math.Round(v/approximateGrid)*approximateGrid*100) / 100
}

// fixImages keeps images only when the user chose to send them.
func fixImages(_, res map[string]any) {
	if res["sent"] != true {
		delete(res, "images")
		res["sent"] = false
	} else if _, ok := res["images"]; !ok {
		res["sent"] = false
	}
}

var titles = map[string]string{
	"phone.battery.get":          "Battery state",
	"phone.network.get":          "Network state",
	"phone.device.get":           "Device facts",
	"phone.notifications.status": "Notification status",
	"phone.sensors.sample":       "Sensor sample",
	"phone.location.current":     "Current location",
	"phone.clipboard.paste_text": "Paste text",
	"phone.clipboard.copy_text":  "Copy text",
	"phone.photo.pick":           "Pick photos",
	"phone.camera.capture_photo": "Take a photo",
	"phone.contacts.pick":        "Pick a contact",
	"phone.alarm.open_clock":     "Open Clock",
	"phone.flashlight.on":        "Flashlight on",
	"phone.flashlight.off":       "Flashlight off",
	"phone.tts.speak":            "Speak text",
}

// FlashlightAutoOffMs is when the torch turns itself off.
const FlashlightAutoOffMs = 30_000

var byName = func() map[string]*Tool {
	m := make(map[string]*Tool, len(catalog))
	for _, t := range catalog {
		t.Title = titles[t.Name]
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
	case kindCoord:
		f, ok := v.(float64)
		if !ok || math.IsNaN(f) || f < s.min || f > s.max {
			return nil, false
		}
		return math.Round(f*1e5) / 1e5, true
	case kindString:
		str, ok := v.(string)
		if !ok || !utf8.ValidString(str) || utf8.RuneCountInString(str) > int(s.max) {
			return nil, false
		}
		return str, true
	case kindImages:
		return acceptImages(v)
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

// acceptImages keeps at most MaxImages JPEG or PNG images of bounded size.
func acceptImages(v any) (any, bool) {
	arr, ok := v.([]any)
	if !ok || len(arr) == 0 || len(arr) > MaxImages {
		return nil, false
	}
	out := make([]map[string]any, 0, len(arr))
	for _, x := range arr {
		m, ok := x.(map[string]any)
		if !ok {
			return nil, false
		}
		mime, _ := m["mime"].(string)
		data, _ := m["data"].(string)
		w, _ := m["width"].(float64)
		h, _ := m["height"].(float64)
		if mime != "image/jpeg" && mime != "image/png" || w < 1 || h < 1 || w > MaxImageSide || h > MaxImageSide ||
			base64.StdEncoding.DecodedLen(len(data)) > MaxImageBytes+3 {
			return nil, false
		}
		raw, err := base64.StdEncoding.DecodeString(data)
		// Re-encoded images carry no metadata; an Exif block means the host sent an original.
		if err != nil || len(raw) == 0 || len(raw) > MaxImageBytes || !imageMagic(mime, raw) ||
			bytes.Contains(raw[:min(len(raw), 65536)], []byte("Exif\x00\x00")) {
			return nil, false
		}
		out = append(out, map[string]any{"mime": mime, "data": data, "width": int64(w), "height": int64(h)})
	}
	return out, true
}

func imageMagic(mime string, b []byte) bool {
	if mime == "image/jpeg" {
		return len(b) > 3 && b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff
	}
	return bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n"))
}
