package hazards

import (
	"context"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ardean/earthquake-notifier/config"
	"github.com/ardean/earthquake-notifier/fetcher"
	"github.com/ardean/earthquake-notifier/filter"
)

type Board struct {
	mu    sync.RWMutex
	snap  Snapshot
	cfg   config.Config
	usgs  *fetcher.Client
	gdacs *fetcher.GDACS
}

func NewBoard(cfg config.Config, usgs *fetcher.Client, gdacs *fetcher.GDACS) *Board {
	if gdacs == nil {
		gdacs = fetcher.NewGDACS()
	}
	return &Board{
		cfg:   cfg,
		usgs:  usgs,
		gdacs: gdacs,
		snap:  emptySnapshot(watchView(cfg)),
	}
}

func (b *Board) Get() Snapshot {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.snap
}

func (b *Board) Refresh(ctx context.Context, tracker *Tracker) ([]string, error) {
	now := time.Now().UTC()
	prev := b.Get()
	snap := prev
	snap.Updated = now
	snap.Warnings = nil
	snap.Watch = watchView(b.cfg)
	snap.Volcanoes = volcanoList()

	quakes, err := b.usgs.FetchArea(ctx, quakeBox(b.cfg.Watch), b.cfg.MapMinMagnitude, now.Add(-b.cfg.MapLookback))
	if err != nil {
		log.Printf("map: earthquakes: %v", err)
		snap.Warnings = append(snap.Warnings, "Earthquake feed is temporarily unavailable.")
		snap.Earthquakes = prev.Earthquakes
	} else {
		snap.Earthquakes = toQuakes(quakes, b.cfg.Watch)
	}

	var messages []string
	feeds, feedErr := b.gdacs.Collect(ctx, now)
	if feedErr != nil {
		log.Printf("map: hazards: %v", feedErr)
		snap.Warnings = append(snap.Warnings, "Hazard feeds are temporarily unavailable.")
		snap.Cyclones = prev.Cyclones
		snap.Alerts = prev.Alerts
	} else {
		combined := mergeKinds(feeds.Hazards, append(append([]fetcher.Hazard{}, prev.Cyclones...), prev.Alerts...), feeds.Failed)
		kept := make([]fetcher.Hazard, 0, len(combined))
		for _, item := range combined {
			if fetcher.Keep(item, now) {
				kept = append(kept, item)
			}
		}
		snap.Cyclones, snap.Alerts = Split(kept)
		if len(feeds.Failed) > 0 {
			snap.Warnings = append(snap.Warnings, failedWarning(feeds.Failed))
		}
		if tracker != nil {
			shown := append(append([]fetcher.Hazard{}, snap.Cyclones...), snap.Alerts...)
			messages = tracker.Observe(Candidates(shown), b.cfg.Watch, now)
		}
	}

	if snap.Earthquakes == nil {
		snap.Earthquakes = []Quake{}
	}
	if snap.Cyclones == nil {
		snap.Cyclones = []fetcher.Hazard{}
	}
	if snap.Alerts == nil {
		snap.Alerts = []fetcher.Hazard{}
	}
	b.mu.Lock()
	b.snap = snap
	b.mu.Unlock()
	log.Printf("map: %d earthquakes, %d cyclones, %d other alerts", len(snap.Earthquakes), len(snap.Cyclones), len(snap.Alerts))
	return messages, feedErr
}

func toQuakes(events []fetcher.Event, watch config.WatchArea) []Quake {
	quakes := make([]Quake, 0, len(events))
	for _, event := range events {
		quakes = append(quakes, Quake{
			ID:        event.ID,
			Magnitude: event.Magnitude,
			Place:     event.Place,
			Time:      event.Time,
			DepthKm:   event.DepthKm,
			Lat:       event.Latitude,
			Lon:       event.Longitude,
			URL:       event.URL,
			Alert:     event.Alert,
			InWatch:   watch.Configured() && filter.HaversineKm(watch.Latitude, watch.Longitude, event.Latitude, event.Longitude) <= watch.RadiusKm,
		})
	}
	sort.Slice(quakes, func(i, j int) bool {
		return quakes[i].Time.After(quakes[j].Time)
	})
	return quakes
}

func failedWarning(failed []string) string {
	names := map[string]string{
		"TC": "cyclones",
		"FL": "floods",
		"VO": "volcano alerts",
		"TS": "tsunami alerts",
	}
	parts := make([]string, 0, len(failed))
	for _, kind := range failed {
		if name := names[kind]; name != "" {
			parts = append(parts, name)
			continue
		}
		parts = append(parts, kind)
	}
	return "Could not refresh " + strings.Join(parts, ", ") + ". Showing the last copy."
}
