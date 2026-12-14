package hazards

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ardean/earthquake-notifier/config"
	"github.com/ardean/earthquake-notifier/fetcher"
	"github.com/ardean/earthquake-notifier/filter"
)

type Snapshot struct {
	Updated     time.Time        `json:"updated"`
	Warnings    []string         `json:"warnings,omitempty"`
	Watch       Watch            `json:"watch"`
	Earthquakes []Quake          `json:"earthquakes"`
	Cyclones    []fetcher.Hazard `json:"cyclones"`
	Alerts      []fetcher.Hazard `json:"alerts"`
	Volcanoes   []Volcano        `json:"volcanoes"`
}

type Watch struct {
	Lat            float64 `json:"lat"`
	Lon            float64 `json:"lon"`
	RadiusKm       float64 `json:"radiusKm"`
	AlertMagnitude float64 `json:"alertMagnitude"`
	MapMagnitude   float64 `json:"mapMagnitude"`
	QuakeDays      int     `json:"quakeDays"`
	FloodDays      int     `json:"floodDays"`
	VolcanoDays    int     `json:"volcanoDays"`
}

type Quake struct {
	ID        string    `json:"id"`
	Magnitude float64   `json:"magnitude"`
	Place     string    `json:"place"`
	Time      time.Time `json:"time"`
	DepthKm   float64   `json:"depthKm"`
	Lat       float64   `json:"lat"`
	Lon       float64   `json:"lon"`
	URL       string    `json:"url,omitempty"`
	Alert     string    `json:"alert,omitempty"`
	InWatch   bool      `json:"inWatch"`
}

func emptySnapshot(watch Watch) Snapshot {
	return Snapshot{
		Watch:       watch,
		Earthquakes: []Quake{},
		Cyclones:    []fetcher.Hazard{},
		Alerts:      []fetcher.Hazard{},
		Volcanoes:   volcanoList(),
	}
}

func Split(in []fetcher.Hazard) (cyclones, alerts []fetcher.Hazard) {
	var volcanoes []fetcher.Hazard
	for _, item := range in {
		switch item.Type {
		case "TC":
			cyclones = append(cyclones, item)
		case "VO":
			volcanoes = append(volcanoes, item)
		default:
			alerts = append(alerts, item)
		}
	}
	alerts = append(alerts, collapseVolcanoes(volcanoes)...)
	sort.Slice(cyclones, func(i, j int) bool {
		if cyclones[i].Current != cyclones[j].Current {
			return cyclones[i].Current
		}
		if cyclones[i].Score != cyclones[j].Score {
			return cyclones[i].Score > cyclones[j].Score
		}
		return cyclones[i].Name < cyclones[j].Name
	})
	sort.Slice(alerts, func(i, j int) bool {
		if alerts[i].Current != alerts[j].Current {
			return alerts[i].Current
		}
		if alerts[i].Score != alerts[j].Score {
			return alerts[i].Score > alerts[j].Score
		}
		return alerts[i].Name < alerts[j].Name
	})
	if cyclones == nil {
		cyclones = []fetcher.Hazard{}
	}
	if alerts == nil {
		alerts = []fetcher.Hazard{}
	}
	return cyclones, alerts
}

func collapseVolcanoes(in []fetcher.Hazard) []fetcher.Hazard {
	best := map[string]fetcher.Hazard{}
	var order []string
	for _, item := range in {
		key := volcanoKey(item.Name)
		prev, ok := best[key]
		if !ok {
			order = append(order, key)
			best[key] = item
			continue
		}
		best[key] = newerHazard(prev, item)
	}
	out := make([]fetcher.Hazard, 0, len(order))
	for _, key := range order {
		out = append(out, best[key])
	}
	return out
}

func newerHazard(a, b fetcher.Hazard) fetcher.Hazard {
	if a.Current != b.Current {
		if a.Current {
			return a
		}
		return b
	}
	if b.ToTime().After(a.ToTime()) {
		return b
	}
	return a
}

func volcanoKey(name string) string {
	n := strings.ToLower(name)
	n = strings.TrimPrefix(n, "eruption")
	return strings.Join(strings.Fields(n), " ")
}

func mergeKinds(next, prev []fetcher.Hazard, failed []string) []fetcher.Hazard {
	if len(failed) == 0 {
		return next
	}
	bad := map[string]bool{}
	for _, kind := range failed {
		bad[kind] = true
	}
	out := append([]fetcher.Hazard{}, next...)
	for _, item := range prev {
		if bad[item.Type] {
			out = append(out, item)
		}
	}
	return out
}

func Candidates(in []fetcher.Hazard) []fetcher.Hazard {
	out := make([]fetcher.Hazard, 0)
	for _, item := range in {
		if !item.Current {
			continue
		}
		if item.Type == "TC" || item.Score >= 2 {
			out = append(out, item)
		}
	}
	return out
}

func Format(h fetcher.Hazard, watch config.WatchArea, raised bool) string {
	name := h.Name
	if name == "" {
		name = h.Type
	}
	head := name + " — " + h.Alert + " alert"
	if raised {
		head = name + " — alert raised to " + h.Alert
	}
	lines := []string{head}
	if h.Severity != "" {
		lines = append(lines, h.Severity)
	}
	if h.Country != "" && !strings.Contains(strings.ToLower(name), strings.ToLower(h.Country)) {
		lines = append(lines, h.Country)
	}
	if watch.Configured() && (h.Lat != 0 || h.Lon != 0) {
		km := filter.HaversineKm(watch.Latitude, watch.Longitude, h.Lat, h.Lon)
		lines = append(lines, fmt.Sprintf("%.0f km from home", km))
	}
	if h.Report != "" {
		lines = append(lines, h.Report)
	}
	return strings.Join(lines, "\n")
}
