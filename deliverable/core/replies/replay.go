package replies

import (
	"sort"
	"time"
)

// Calibration (suggested-replies.md "Confidence"): replay the user's history in time order. For
// each message he answered, rank with only what was learned before it, then learn it. A shown
// suggestion is a hit when its group is the group he actually replied with.

// CalibrationRow is one threshold's outcome.
type CalibrationRow struct {
	MinConfidence float64
	MinSupport    float64
	// Turns are the answered messages replayed; Shown those that got at least one suggestion.
	Turns int
	Shown int
	// Hits are shown turns where one suggestion was his reply; Chips counts every shown suggestion.
	Hits  int
	Chips int
	// Reachable are turns whose reply's group was a candidate at all (at any confidence), Top1 those
	// where it ranked first: the ceiling of any threshold.
	Reachable int
	Top1      int
	// IntentHits are shown turns where a suggestion had the intent of his reply (not "other").
	IntentHits int
}

// Precision is the share of shown turns where a suggestion matched his reply.
func (r CalibrationRow) Precision() float64 { return ratio(r.Hits, r.Shown) }

// Coverage is the share of answered messages that got a suggestion.
func (r CalibrationRow) Coverage() float64 { return ratio(r.Shown, r.Turns) }

// ChipsPerShown is the average number of suggestions when any shows.
func (r CalibrationRow) ChipsPerShown() float64 { return ratio(r.Chips, r.Shown) }

func ratio(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}

// Calibrate replays sent messages (from Walk, any order) at each pair of thresholds. warmup turns
// are learned before any is scored.
func Calibrate(sents []Sent, halfLife time.Duration, n, show int, mins, supports []float64, warmup int) []CalibrationRow {
	sorted := append([]Sent(nil), sents...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].TS.Before(sorted[j].TS) })
	var rows []CalibrationRow
	for _, sup := range supports {
		for _, min := range mins {
			rows = append(rows, CalibrationRow{MinConfidence: min, MinSupport: sup})
		}
	}
	b := NewBank(halfLife, nil)
	turn := 0
	for _, s := range sorted {
		if s.Answered != nil {
			turn++
			if turn > warmup {
				m := b.Model()
				ranked := m.RankFeatures(s.Answered, LangOf(s.Answered), "", s.TS, Options{N: n, Show: 10, All: true})
				actual, actualIntent := "", ""
				if Eligible(s.Text) {
					// The group he replied with, as the bank names it now.
					actual = b.peekGroup(s.Text)
					actualIntent = IntentOf(Key(s.Text), s.Text)
				}
				for i := range rows {
					r := &rows[i]
					r.Turns++
					for k, x := range ranked {
						if actual != "" && x.Norm == actual {
							r.Reachable++
							if k == 0 {
								r.Top1++
							}
						}
					}
					chips, hit, ihit := 0, false, false
					for _, x := range ranked {
						if chips >= show || x.Confidence < r.MinConfidence {
							break
						}
						if x.Support >= r.MinSupport {
							chips++
							if actual != "" && x.Norm == actual {
								hit = true
							}
							if actualIntent != "" && actualIntent != IntentOther && x.Intent == actualIntent {
								ihit = true
							}
						}
					}
					if chips > 0 {
						r.Shown++
						r.Chips += chips
						if hit {
							r.Hits++
						}
						if ihit {
							r.IntentHits++
						}
					}
				}
			}
		}
		b.Add(s)
	}
	return rows
}

// SetTuning changes the posterior's tuning, for calibration runs.
func SetTuning(m, t, w float64) { mEst, temper, wFit = m, t, w }

// peekGroup names the group a text would join, without adding it.
func (b *Bank) peekGroup(text string) string {
	key := Key(text)
	name := Canonical(key)
	if b.Groups[name] != nil {
		return name
	}
	for other := range b.Groups {
		if Close(name, other) {
			return other
		}
	}
	return name
}
