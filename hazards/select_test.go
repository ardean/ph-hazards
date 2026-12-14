package hazards

import (
	"strings"
	"testing"
	"time"

	"github.com/ardean/earthquake-notifier/config"
	"github.com/ardean/earthquake-notifier/fetcher"
)

func TestCollapseVolcanoesKeepsLatest(t *testing.T) {
	older := fetcher.Hazard{Type: "VO", Name: "Eruption Mayon", Alert: "Green", Score: 1}.WithEnd(time.Date(2026, 5, 3, 0, 0, 0, 0, time.UTC))
	newer := fetcher.Hazard{Type: "VO", Name: "Eruption  Mayon", Alert: "Orange", Score: 2}.WithEnd(time.Date(2026, 7, 16, 0, 0, 0, 0, time.UTC))
	got := collapseVolcanoes([]fetcher.Hazard{older, newer})
	if len(got) != 1 || got[0].Alert != "Orange" {
		t.Fatalf("got = %+v", got)
	}
}

func TestCandidatesSkipGreenFloodsAndEndedEvents(t *testing.T) {
	in := []fetcher.Hazard{
		{Type: "TC", ID: "TC-1", Current: true, Alert: "Green", Score: 1},
		{Type: "FL", ID: "FL-1", Current: true, Alert: "Green", Score: 1},
		{Type: "FL", ID: "FL-2", Current: false, Alert: "Red", Score: 3},
		{Type: "VO", ID: "VO-1", Current: true, Alert: "Orange", Score: 2},
	}
	got := Candidates(in)
	if len(got) != 2 {
		t.Fatalf("candidates = %+v", got)
	}
}

func TestObserveSeedsThenNotifiesNewCyclone(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	watch := config.WatchArea{Latitude: 6.7, Longitude: 125.2, RadiusKm: 400}
	tracker := NewTracker(State{})
	green := fetcher.Hazard{Type: "TC", ID: "TC-1", Name: "Tropical Cyclone TEST", Alert: "Green", Score: 1, Current: true, Lat: 10, Lon: 130}
	red := fetcher.Hazard{Type: "FL", ID: "FL-1", Name: "Flood in Philippines", Alert: "Red", Score: 3, Current: true, Lat: 14.5, Lon: 121}

	messages := tracker.Observe(Candidates([]fetcher.Hazard{green, red}), watch, now)
	if len(messages) != 1 || !strings.Contains(messages[0], "Red") {
		t.Fatalf("seed messages = %#v", messages)
	}
	if !tracker.Snapshot().Seeded {
		t.Fatal("expected seeded state")
	}

	messages = tracker.Observe(Candidates([]fetcher.Hazard{green, red}), watch, now.Add(time.Minute))
	if len(messages) != 0 {
		t.Fatalf("repeat messages = %#v", messages)
	}

	raised := green
	raised.Alert = "Red"
	raised.Score = 3
	messages = tracker.Observe(Candidates([]fetcher.Hazard{raised, red}), watch, now.Add(2*time.Minute))
	if len(messages) != 1 || !strings.Contains(messages[0], "raised") {
		t.Fatalf("raised messages = %#v", messages)
	}

	next := fetcher.Hazard{Type: "TC", ID: "TC-2", Name: "Tropical Cyclone NEXT", Alert: "Green", Score: 1, Current: true, Lat: 12, Lon: 128}
	messages = tracker.Observe(Candidates([]fetcher.Hazard{raised, red, next}), watch, now.Add(3*time.Minute))
	if len(messages) != 1 || !strings.Contains(messages[0], "NEXT") {
		t.Fatalf("new cyclone messages = %#v", messages)
	}
	if !strings.Contains(messages[0], "km from home") {
		t.Fatalf("distance missing: %s", messages[0])
	}
}

func TestMergeKindsKeepsPreviousWhenFeedFails(t *testing.T) {
	prev := []fetcher.Hazard{{Type: "TC", ID: "TC-1", Name: "old storm"}}
	next := []fetcher.Hazard{{Type: "FL", ID: "FL-1", Name: "flood"}}
	got := mergeKinds(next, prev, []string{"TC"})
	if len(got) != 2 {
		t.Fatalf("got = %+v", got)
	}
}
