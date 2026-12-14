package fetcher

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSearchURLRoundTripsLists(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	raw := searchURL("TC", from, to, 2)
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := parsed.Query()
	if q.Get("eventlist") != "TC" || q.Get("alertlevel") != "green;orange;red" {
		t.Fatalf("query = %s", raw)
	}
	if q.Get("pagenumber") != "2" {
		t.Fatalf("page = %s", q.Get("pagenumber"))
	}
}

func TestParseSearchStringFlags(t *testing.T) {
	body := []byte(`{
	  "type": "FeatureCollection",
	  "features": [{
	    "type": "Feature",
	    "geometry": {"type": "Point", "coordinates": [120.9842, 14.5995]},
	    "properties": {
	      "eventtype": "FL",
	      "eventid": 42,
	      "name": "Flood in Philippines",
	      "alertlevel": "Green",
	      "iscurrent": "false",
	      "country": "Philippines",
	      "fromdate": "2026-11-29T01:00:00",
	      "todate": "2026-12-01T01:00:00",
	      "url": {"report": "https://www.gdacs.org/report.aspx?eventtype=FL&eventid=42", "geometry": "https://www.gdacs.org/gdacsapi/api/polygons/getgeometry?eventtype=FL&eventid=42"},
	      "severitydata": {"severitytext": "Moderate flood"},
	      "affectedcountries": [{"iso3": "PHL", "countryname": "Philippines"}]
	    }
	  }]
	}`)
	items, err := parseSearch(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %d", len(items))
	}
	item := items[0]
	if item.ID != "FL-42" || item.Current || item.Score != 1 {
		t.Fatalf("item = %+v", item)
	}
	if !item.MentionsPhilippines() {
		t.Fatal("expected Philippines")
	}
	if item.Severity != "Moderate flood" {
		t.Fatalf("severity = %q", item.Severity)
	}
	if item.Lat != 14.5995 || item.Lon != 120.9842 {
		t.Fatalf("point = %v,%v", item.Lat, item.Lon)
	}
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	if !Keep(item, now) {
		t.Fatal("recent Philippines flood should stay on the map")
	}
	item.toAt = time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	if Keep(item, now) {
		t.Fatal("old flood should drop off the map")
	}
}

func TestCleanSeverityDropsZeroMagnitude(t *testing.T) {
	if cleanSeverity("Magnitude 0") != "" {
		t.Fatal("zero magnitude should be dropped")
	}
	if cleanSeverity("Moderate flood") != "Moderate flood" {
		t.Fatal("real severity should stay")
	}
}

func TestKeepCycloneByTrack(t *testing.T) {
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	storm := Hazard{
		Type:    "TC",
		Current: true,
		Lat:     28,
		Lon:     140,
		Tracks: [][]TrackPoint{{
			{Lat: 28, Lon: 140},
			{Lat: 18, Lon: 128},
		}},
	}
	if !Keep(storm, now) {
		t.Fatal("track into the Philippine Sea should be kept")
	}
	atlantic := Hazard{Type: "TC", Current: true, Lat: 20, Lon: -60}
	if Keep(atlantic, now) {
		t.Fatal("Atlantic storm should be ignored")
	}
	etna := Hazard{Type: "VO", Name: "Eruption Etna", Country: "Italy", Lat: 37.7, Lon: 15, Current: true}
	if Keep(etna, now) {
		t.Fatal("Etna should be ignored")
	}
}

func TestStitchTrackOrientsTowardCurrentPosition(t *testing.T) {
	segments := []segment{
		{A: Point{Lat: 24.0, Lon: 134.9}, B: Point{Lat: 24.3, Lon: 135.3}, Label: "HU", Index: 0},
		{A: Point{Lat: 23.8, Lon: 135.0}, B: Point{Lat: 24.0, Lon: 134.9}, Label: "HU", Index: 1},
		{A: Point{Lat: 24.3, Lon: 135.3}, B: Point{Lat: 24.6, Lon: 136.6}, Label: "HU", Index: 2},
	}
	chains := stitchTracks(segments, 24.6, 136.6)
	if len(chains) != 1 {
		t.Fatalf("chains = %d", len(chains))
	}
	chain := chains[0]
	if len(chain) != 4 {
		t.Fatalf("points = %d", len(chain))
	}
	last := chain[len(chain)-1]
	if last.Lat != 24.6 || last.Lon != 136.6 {
		t.Fatalf("last = %+v", last)
	}
}

func TestApplyGeometryReadsTrackConeAndWind(t *testing.T) {
	body := []byte(`{
	  "type": "FeatureCollection",
	  "features": [
	    {"type":"Feature","geometry":{"type":"LineString","coordinates":[[135.3,24.3],[136.6,24.6]]},"properties":{"Class":"Line_Line_2","polygonlabel":"HU"}},
	    {"type":"Feature","geometry":{"type":"LineString","coordinates":[[134.9,24.0],[135.3,24.3]]},"properties":{"Class":"Line_Line_0","polygonlabel":"TS"}},
	    {"type":"Feature","geometry":{"type":"Polygon","coordinates":[[[134,24],[137,24],[137,25],[134,24]]]},"properties":{"Class":"Poly_Cones","polygonlabel":"Uncertainty Cones"}},
	    {"type":"Feature","geometry":{"type":"Polygon","coordinates":[[[134,23],[137,23],[137,26],[134,23]]]},"properties":{"Class":"Poly_Green","polygonlabel":"60 km/h"}},
	    {"type":"Feature","geometry":{"type":"Polygon","coordinates":[[[134,23],[135,23],[135,24],[134,23]]]},"properties":{"Class":"Poly_Green","polygonlabel":"12/11 12:00"}}
	  ]
	}`)
	h := Hazard{Type: "TC", Lat: 24.6, Lon: 136.6}
	if err := applyGeometry(&h, body); err != nil {
		t.Fatal(err)
	}
	if len(h.Tracks) != 1 || len(h.Tracks[0]) != 3 {
		t.Fatalf("tracks = %#v", h.Tracks)
	}
	if len(h.Cone) < 3 {
		t.Fatalf("cone = %d", len(h.Cone))
	}
	if len(h.Wind) != 1 || !strings.Contains(h.Wind[0].Label, "km/h") || h.Wind[0].Level != "Green" {
		t.Fatalf("wind = %#v", h.Wind)
	}
}

func TestGetAttemptsRetriesAStallThenSucceeds(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) < 3 {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)

	client := NewGDACS()
	client.attemptTimeout = 30 * time.Millisecond
	body, err := client.getAttempts(context.Background(), srv.URL, "TC")
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"ok":true}` {
		t.Fatalf("body = %s", body)
	}
	if hits.Load() != 3 {
		t.Fatalf("hits = %d", hits.Load())
	}
}

func TestGetAttemptsDoesNotRetryNotFound(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "missing", http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)

	client := NewGDACS()
	client.attemptTimeout = time.Second
	_, err := client.getAttempts(context.Background(), srv.URL, "VO")
	if err == nil {
		t.Fatal("expected an error")
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d", hits.Load())
	}
}

func TestRetryable(t *testing.T) {
	if !retryable(context.DeadlineExceeded) {
		t.Fatal("timeout should retry")
	}
	if retryable(context.Canceled) {
		t.Fatal("cancel should not retry")
	}
	if !retryable(&httpStatusError{code: 503}) {
		t.Fatal("503 should retry")
	}
	if retryable(&httpStatusError{code: 404}) {
		t.Fatal("404 should not retry")
	}
	if retryable(errors.New("response too large")) {
		t.Fatal("oversized body should not retry")
	}
}

func TestAllowedGDACSHost(t *testing.T) {
	if !allowedGDACS("https://www.gdacs.org/gdacsapi/api/polygons/getgeometry?eventtype=TC&eventid=1") {
		t.Fatal("expected GDACS host")
	}
	if allowedGDACS("http://www.gdacs.org/x") || allowedGDACS("https://example.com/x") {
		t.Fatal("rejected host was allowed")
	}
}
