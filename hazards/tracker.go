package hazards

import (
	"time"

	"github.com/ardean/earthquake-notifier/config"
	"github.com/ardean/earthquake-notifier/fetcher"
)

type Seen struct {
	ID       string    `json:"id"`
	Alert    string    `json:"alert"`
	Score    int       `json:"score"`
	Notified time.Time `json:"notified_at"`
}

type State struct {
	Seeded bool   `json:"seeded"`
	Seen   []Seen `json:"seen"`
}

type Tracker struct {
	seeded bool
	seen   map[string]Seen
}

func NewTracker(state State) *Tracker {
	seen := make(map[string]Seen, len(state.Seen))
	for _, item := range state.Seen {
		if item.ID == "" {
			continue
		}
		seen[item.ID] = item
	}
	return &Tracker{seeded: state.Seeded, seen: seen}
}

func (t *Tracker) Snapshot() State {
	items := make([]Seen, 0, len(t.seen))
	for _, item := range t.seen {
		items = append(items, item)
	}
	return State{Seeded: t.seeded, Seen: items}
}

// Observe records the current alert set. The first run stores what is already
// happening and only speaks up for orange or red alerts. Later runs speak up
// for a new cyclone, a new orange or red alert, or an alert that got worse.
func (t *Tracker) Observe(in []fetcher.Hazard, watch config.WatchArea, now time.Time) []string {
	current := map[string]bool{}
	for _, item := range in {
		if item.ID != "" {
			current[item.ID] = true
		}
	}

	var messages []string
	if !t.seeded {
		t.seeded = true
		for _, item := range in {
			t.mark(item, now)
			if item.Score >= 2 {
				messages = append(messages, Format(item, watch, false))
			}
		}
		t.prune(now.Add(-30*24*time.Hour), current)
		return messages
	}

	for _, item := range in {
		if item.ID == "" {
			continue
		}
		prev, ok := t.seen[item.ID]
		if !ok {
			t.mark(item, now)
			messages = append(messages, Format(item, watch, false))
			continue
		}
		if item.Score > prev.Score {
			t.mark(item, now)
			messages = append(messages, Format(item, watch, true))
		}
	}
	t.prune(now.Add(-30*24*time.Hour), current)
	return messages
}

func (t *Tracker) mark(item fetcher.Hazard, now time.Time) {
	if item.ID == "" {
		return
	}
	t.seen[item.ID] = Seen{
		ID:       item.ID,
		Alert:    item.Alert,
		Score:    item.Score,
		Notified: now,
	}
}

func (t *Tracker) prune(before time.Time, current map[string]bool) {
	for id, item := range t.seen {
		if current[id] || item.Notified.After(before) {
			continue
		}
		delete(t.seen, id)
	}
}
