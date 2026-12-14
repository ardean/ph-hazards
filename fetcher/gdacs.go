package fetcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ardean/ph-hazards/region"
)

const (
	gdacsAttempts       = 3
	gdacsAttemptTimeout = 15 * time.Second
	gdacsRetryWait      = 400 * time.Millisecond
)

const gdacsSearchURL = "https://www.gdacs.org/gdacsapi/api/events/geteventlist/SEARCH"

type GDACS struct {
	httpClient     *http.Client
	attemptTimeout time.Duration
}

func NewGDACS() *GDACS {
	return &GDACS{
		httpClient:     &http.Client{Timeout: 20 * time.Second},
		attemptTimeout: gdacsAttemptTimeout,
	}
}

type Feeds struct {
	Hazards []Hazard
	Failed  []string
}

type Hazard struct {
	Type        string         `json:"type"`
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Alert       string         `json:"alert"`
	Current     bool           `json:"current"`
	Severity    string         `json:"severity,omitempty"`
	From        string         `json:"from,omitempty"`
	To          string         `json:"to,omitempty"`
	Report      string         `json:"report,omitempty"`
	Country     string         `json:"country,omitempty"`
	Lat         float64        `json:"lat"`
	Lon         float64        `json:"lon"`
	Tracks      [][]TrackPoint `json:"tracks,omitempty"`
	Cone        []Point        `json:"cone,omitempty"`
	Wind        []WindPolygon  `json:"wind,omitempty"`
	Area        []Point        `json:"area,omitempty"`
	Score       int            `json:"-"`
	GeometryURL string         `json:"-"`
	Countries   []string       `json:"-"`
	toAt        time.Time
}

type TrackPoint struct {
	Lat   float64 `json:"lat"`
	Lon   float64 `json:"lon"`
	Label string  `json:"label,omitempty"`
}

type Point struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

type WindPolygon struct {
	Label  string  `json:"label"`
	Level  string  `json:"level"`
	Points []Point `json:"points"`
}

func (h Hazard) ToTime() time.Time { return h.toAt }

func (h Hazard) WithEnd(t time.Time) Hazard {
	h.toAt = t.UTC()
	if !t.IsZero() {
		h.To = t.UTC().Format(time.RFC3339)
	}
	return h
}

func (h Hazard) ActiveAt(now time.Time, keep time.Duration) bool {
	if h.Current {
		return true
	}
	if h.toAt.IsZero() {
		return false
	}
	if h.toAt.After(now) {
		return true
	}
	return now.Sub(h.toAt) <= keep
}

func (h Hazard) MentionsPhilippines() bool {
	if strings.Contains(strings.ToLower(h.Country), "philippines") {
		return true
	}
	if strings.Contains(strings.ToLower(h.Name), "philippines") {
		return true
	}
	for _, country := range h.Countries {
		switch strings.ToLower(strings.TrimSpace(country)) {
		case "philippines", "phl", "ph":
			return true
		}
	}
	return false
}

func (h Hazard) Hits(box region.Box) bool {
	if box.Contains(h.Lat, h.Lon) {
		return true
	}
	for _, track := range h.Tracks {
		for _, p := range track {
			if box.Contains(p.Lat, p.Lon) {
				return true
			}
		}
	}
	if ringHits(box, h.Cone) || ringHits(box, h.Area) {
		return true
	}
	for _, wind := range h.Wind {
		if ringHits(box, wind.Points) {
			return true
		}
	}
	return false
}

func ringHits(box region.Box, points []Point) bool {
	for _, p := range points {
		if box.Contains(p.Lat, p.Lon) {
			return true
		}
	}
	return false
}

// Keep reports whether a parsed GDACS event belongs on the Philippines map.
func Keep(h Hazard, now time.Time) bool {
	switch h.Type {
	case "TC":
		if !h.ActiveAt(now, 48*time.Hour) {
			return false
		}
		return h.Hits(region.Approach) || h.MentionsPhilippines()
	case "FL", "TS":
		if !h.ActiveAt(now, 14*24*time.Hour) {
			return false
		}
		return h.MentionsPhilippines() || h.Hits(region.Land.Pad(0.5))
	case "VO":
		if !h.ActiveAt(now, 90*24*time.Hour) {
			return false
		}
		return h.MentionsPhilippines() || h.Hits(region.Land.Pad(0.5))
	default:
		return false
	}
}

func (c *GDACS) Collect(ctx context.Context, now time.Time) (Feeds, error) {
	specs := []struct {
		kind string
		days int
	}{
		{"TC", 14},
		{"FL", 30},
		{"VO", 90},
		{"TS", 30},
	}

	out := make([]struct {
		items []Hazard
		err   error
	}, len(specs))
	var wg sync.WaitGroup
	for i, spec := range specs {
		wg.Add(1)
		go func(i int, kind string, days int) {
			defer wg.Done()
			from := now.AddDate(0, 0, -days)
			to := now.Add(48 * time.Hour)
			items, err := c.search(ctx, kind, from, to)
			if err != nil {
				log.Printf("gdacs %s: %v", kind, err)
			}
			out[i] = struct {
				items []Hazard
				err   error
			}{items, err}
		}(i, spec.kind, spec.days)
	}
	wg.Wait()

	var (
		all    []Hazard
		failed []string
	)
	for i, spec := range specs {
		if out[i].err != nil {
			failed = append(failed, spec.kind)
			continue
		}
		all = append(all, out[i].items...)
	}
	if len(all) == 0 && len(failed) == len(specs) {
		return Feeds{}, fmt.Errorf("gdacs: %s", strings.Join(failed, ", "))
	}

	c.attachGeometry(ctx, all, now)

	kept := make([]Hazard, 0)
	for _, item := range all {
		if Keep(item, now) {
			kept = append(kept, item)
		}
	}
	return Feeds{Hazards: kept, Failed: failed}, nil
}

func (c *GDACS) search(ctx context.Context, kind string, from, to time.Time) ([]Hazard, error) {
	seen := map[string]bool{}
	var all []Hazard
	for page := 1; page <= 3; page++ {
		body, err := c.getAttempts(ctx, searchURL(kind, from, to, page), kind)
		if err != nil {
			return nil, err
		}
		if len(strings.TrimSpace(string(body))) == 0 {
			break
		}
		items, err := parseSearch(body)
		if err != nil {
			return nil, err
		}
		if len(items) == 0 {
			break
		}
		for _, item := range items {
			if item.ID == "" || seen[item.ID] {
				continue
			}
			seen[item.ID] = true
			all = append(all, item)
		}
		if len(items) < 100 {
			break
		}
	}
	return all, nil
}

func searchURL(kind string, from, to time.Time, page int) string {
	params := url.Values{}
	params.Set("eventlist", kind)
	params.Set("alertlevel", "green;orange;red")
	params.Set("fromdate", from.UTC().Format("2006-01-02"))
	params.Set("todate", to.UTC().Format("2006-01-02"))
	if page > 1 {
		params.Set("pagenumber", fmt.Sprintf("%d", page))
	}
	return gdacsSearchURL + "?" + params.Encode()
}

func (c *GDACS) getAttempts(ctx context.Context, rawURL, label string) ([]byte, error) {
	var last error
	for attempt := 1; attempt <= gdacsAttempts; attempt++ {
		if attempt > 1 {
			if err := wait(ctx, gdacsRetryWait); err != nil {
				return nil, err
			}
		}
		attemptCtx, cancel := context.WithTimeout(ctx, c.attemptTimeout)
		body, err := c.getOnce(attemptCtx, rawURL)
		cancel()
		if err == nil {
			return body, nil
		}
		last = err
		if ctx.Err() != nil || attempt == gdacsAttempts || !retryable(err) {
			return nil, err
		}
		log.Printf("gdacs %s: retrying after %v", label, err)
	}
	return nil, last
}

func wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func retryable(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var status *httpStatusError
	if errors.As(err, &status) {
		return status.code == http.StatusTooManyRequests || status.code >= 500
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

type httpStatusError struct {
	code int
	body string
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("status %d: %s", e.code, e.body)
}

func (c *GDACS) get(ctx context.Context, rawURL string) ([]byte, error) {
	if !allowedGDACS(rawURL) {
		return nil, fmt.Errorf("refusing %s", rawURL)
	}
	return c.getOnce(ctx, rawURL)
}

func (c *GDACS) getOnce(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ph-hazards")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 160 {
			snippet = snippet[:160]
		}
		return nil, &httpStatusError{code: resp.StatusCode, body: snippet}
	}
	if len(body) >= 8<<20 {
		return nil, fmt.Errorf("response too large")
	}
	return body, nil
}

func allowedGDACS(rawURL string) bool {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" {
		return false
	}
	host := strings.ToLower(parsed.Host)
	return host == "www.gdacs.org" || host == "gdacs.org"
}

func (c *GDACS) attachGeometry(ctx context.Context, items []Hazard, now time.Time) {
	indexes := make([]int, 0)
	for i := range items {
		if wantGeometry(items[i], now) && allowedGDACS(items[i].GeometryURL) {
			indexes = append(indexes, i)
		}
	}
	sort.SliceStable(indexes, func(a, b int) bool {
		return geometryRank(items[indexes[a]]) < geometryRank(items[indexes[b]])
	})
	if len(indexes) > 16 {
		indexes = indexes[:16]
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, idx := range indexes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			body, err := c.get(ctx, items[i].GeometryURL)
			if err != nil {
				log.Printf("gdacs geometry %s: %v", items[i].ID, err)
				return
			}
			if err := applyGeometry(&items[i], body); err != nil {
				log.Printf("gdacs geometry %s: %v", items[i].ID, err)
			}
		}(idx)
	}
	wg.Wait()
}

func geometryRank(h Hazard) int {
	if h.MentionsPhilippines() || region.Approach.Contains(h.Lat, h.Lon) {
		return 0
	}
	return 1
}

func wantGeometry(h Hazard, now time.Time) bool {
	switch h.Type {
	case "TC":
		if !h.ActiveAt(now, 48*time.Hour) {
			return false
		}
		return region.Approach.Pad(10).Contains(h.Lat, h.Lon) || h.MentionsPhilippines()
	case "FL", "VO", "TS":
		keep := 14 * 24 * time.Hour
		if h.Type == "VO" {
			keep = 90 * 24 * time.Hour
		}
		if !h.ActiveAt(now, keep) {
			return false
		}
		return h.MentionsPhilippines() || region.Land.Pad(1).Contains(h.Lat, h.Lon)
	default:
		return false
	}
}

type featureCollection struct {
	Features []gdacsFeature `json:"features"`
}

type gdacsFeature struct {
	Geometry   gdacsGeometry `json:"geometry"`
	Properties gdacsProps    `json:"properties"`
}

type gdacsGeometry struct {
	Type        string          `json:"type"`
	Coordinates json.RawMessage `json:"coordinates"`
}

type gdacsProps struct {
	EventType    string         `json:"eventtype"`
	EventID      flexID         `json:"eventid"`
	Name         string         `json:"name"`
	AlertLevel   string         `json:"alertlevel"`
	IsCurrent    flexBool       `json:"iscurrent"`
	Country      string         `json:"country"`
	FromDate     string         `json:"fromdate"`
	ToDate       string         `json:"todate"`
	URL          gdacsURLs      `json:"url"`
	Severity     gdacsSeverity  `json:"severitydata"`
	Affected     []gdacsCountry `json:"affectedcountries"`
	Class        string         `json:"Class"`
	PolygonLabel string         `json:"polygonlabel"`
}

type gdacsURLs struct {
	Geometry string `json:"geometry"`
	Report   string `json:"report"`
}

type gdacsSeverity struct {
	Text string `json:"severitytext"`
}

type gdacsCountry struct {
	ISO3 string `json:"iso3"`
	ISO2 string `json:"iso2"`
	Name string `json:"countryname"`
}

type flexBool bool

func (b *flexBool) UnmarshalJSON(data []byte) error {
	s := strings.ToLower(strings.Trim(string(data), `"`))
	*b = s == "true" || s == "1"
	return nil
}

type flexID string

func (f *flexID) UnmarshalJSON(data []byte) error {
	s := strings.Trim(string(data), `"`)
	if s == "null" {
		s = ""
	}
	*f = flexID(s)
	return nil
}

func parseSearch(body []byte) ([]Hazard, error) {
	var payload featureCollection
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode events: %w", err)
	}
	items := make([]Hazard, 0, len(payload.Features))
	for _, feature := range payload.Features {
		item, ok := hazardFromFeature(feature)
		if !ok {
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

func hazardFromFeature(feature gdacsFeature) (Hazard, bool) {
	kind := strings.ToUpper(strings.TrimSpace(feature.Properties.EventType))
	id := strings.TrimSpace(string(feature.Properties.EventID))
	if kind == "" || id == "" {
		return Hazard{}, false
	}
	lat, lon, ok := pointLatLon(feature.Geometry)
	if !ok {
		return Hazard{}, false
	}

	fromAt := parseWhen(feature.Properties.FromDate)
	toAt := parseWhen(feature.Properties.ToDate)
	countries := make([]string, 0, len(feature.Properties.Affected)*2)
	for _, country := range feature.Properties.Affected {
		if country.Name != "" {
			countries = append(countries, country.Name)
		}
		if country.ISO3 != "" {
			countries = append(countries, country.ISO3)
		}
		if country.ISO2 != "" {
			countries = append(countries, country.ISO2)
		}
	}

	return Hazard{
		Type:        kind,
		ID:          kind + "-" + id,
		Name:        strings.Join(strings.Fields(feature.Properties.Name), " "),
		Alert:       strings.TrimSpace(feature.Properties.AlertLevel),
		Current:     bool(feature.Properties.IsCurrent),
		Severity:    cleanSeverity(feature.Properties.Severity.Text),
		From:        displayWhen(fromAt, feature.Properties.FromDate),
		To:          displayWhen(toAt, feature.Properties.ToDate),
		Report:      strings.TrimSpace(feature.Properties.URL.Report),
		Country:     strings.Join(strings.Fields(feature.Properties.Country), " "),
		Lat:         lat,
		Lon:         lon,
		Score:       alertScore(feature.Properties.AlertLevel),
		GeometryURL: strings.TrimSpace(feature.Properties.URL.Geometry),
		Countries:   countries,
		toAt:        toAt,
	}, true
}

func cleanSeverity(text string) string {
	text = strings.TrimSpace(text)
	switch strings.ToLower(strings.Join(strings.Fields(text), " ")) {
	case "", "magnitude 0", "magnitude 0.0", "magnitude 0m":
		return ""
	default:
		return text
	}
}

func alertScore(level string) int {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "red":
		return 3
	case "orange":
		return 2
	case "green":
		return 1
	default:
		return 0
	}
}

func displayWhen(parsed time.Time, raw string) string {
	if !parsed.IsZero() {
		return parsed.Format(time.RFC3339)
	}
	return strings.TrimSpace(raw)
}

func parseWhen(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range []string{
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02",
	} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.UTC()
		}
	}
	return time.Time{}
}

func pointLatLon(geom gdacsGeometry) (float64, float64, bool) {
	if !strings.EqualFold(geom.Type, "Point") || len(geom.Coordinates) == 0 {
		return 0, 0, false
	}
	var coords []float64
	if err := json.Unmarshal(geom.Coordinates, &coords); err != nil || len(coords) < 2 {
		return 0, 0, false
	}
	lon, lat := coords[0], coords[1]
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return 0, 0, false
	}
	return lat, lon, true
}

func applyGeometry(h *Hazard, body []byte) error {
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil
	}
	var payload featureCollection
	if err := json.Unmarshal(body, &payload); err != nil {
		return fmt.Errorf("decode geometry: %w", err)
	}

	var (
		segments []segment
		cone     []Point
		wind     []WindPolygon
		area     []Point
	)
	for _, feature := range payload.Features {
		class := strings.ToLower(strings.TrimSpace(feature.Properties.Class))
		label := strings.TrimSpace(feature.Properties.PolygonLabel)
		switch {
		case strings.HasPrefix(class, "line_line_"):
			line := linePoints(feature.Geometry)
			if len(line) < 2 {
				continue
			}
			segments = append(segments, segment{
				A:     line[0],
				B:     line[len(line)-1],
				Label: label,
				Index: lineIndex(class),
			})
		case class == "poly_cones":
			if ring := longestRing(feature.Geometry); len(ring) >= 3 {
				cone = simplify(ring, 160)
			}
		case strings.HasPrefix(class, "poly_") && strings.Contains(strings.ToLower(label), "km/h"):
			ring := longestRing(feature.Geometry)
			if len(ring) < 3 {
				continue
			}
			wind = append(wind, WindPolygon{
				Label:  label,
				Level:  windLevel(class),
				Points: simplify(ring, 160),
			})
		case h.Type != "TC" && (strings.EqualFold(feature.Geometry.Type, "Polygon") || strings.EqualFold(feature.Geometry.Type, "MultiPolygon")):
			if ring := longestRing(feature.Geometry); len(ring) > len(area) {
				area = simplify(ring, 160)
			}
		}
	}

	if h.Type == "TC" {
		h.Tracks = stitchTracks(segments, h.Lat, h.Lon)
		h.Cone = cone
		h.Wind = dedupeWind(wind)
		return nil
	}
	h.Area = area
	return nil
}

func windLevel(class string) string {
	switch {
	case strings.Contains(class, "red"):
		return "Red"
	case strings.Contains(class, "orange"):
		return "Orange"
	default:
		return "Green"
	}
}

func lineIndex(class string) int {
	n := 0
	fmt.Sscanf(strings.TrimPrefix(class, "line_line_"), "%d", &n)
	return n
}

func dedupeWind(in []WindPolygon) []WindPolygon {
	best := map[string]WindPolygon{}
	var order []string
	for _, poly := range in {
		key := strings.ToLower(poly.Label)
		prev, ok := best[key]
		if !ok {
			order = append(order, key)
			best[key] = poly
			continue
		}
		if len(poly.Points) > len(prev.Points) {
			best[key] = poly
		}
	}
	out := make([]WindPolygon, 0, len(order))
	for _, key := range order {
		out = append(out, best[key])
	}
	return out
}

type segment struct {
	A     Point
	B     Point
	Label string
	Index int
}

func linePoints(geom gdacsGeometry) []Point {
	if !strings.EqualFold(geom.Type, "LineString") {
		return nil
	}
	var raw [][]float64
	if err := json.Unmarshal(geom.Coordinates, &raw); err != nil {
		return nil
	}
	return pairsToPoints(raw)
}

func longestRing(geom gdacsGeometry) []Point {
	rings := ringsOf(geom)
	var best []Point
	for _, ring := range rings {
		if len(ring) > len(best) {
			best = ring
		}
	}
	return best
}

func ringsOf(geom gdacsGeometry) [][]Point {
	switch strings.ToLower(geom.Type) {
	case "polygon":
		var raw [][][]float64
		if err := json.Unmarshal(geom.Coordinates, &raw); err != nil {
			return nil
		}
		return convertRings(raw)
	case "multipolygon":
		var raw [][][][]float64
		if err := json.Unmarshal(geom.Coordinates, &raw); err != nil {
			return nil
		}
		var rings [][]Point
		for _, poly := range raw {
			rings = append(rings, convertRings(poly)...)
		}
		return rings
	default:
		return nil
	}
}

func convertRings(raw [][][]float64) [][]Point {
	rings := make([][]Point, 0, len(raw))
	for _, ring := range raw {
		points := pairsToPoints(ring)
		if len(points) > 0 {
			rings = append(rings, points)
		}
	}
	return rings
}

func pairsToPoints(raw [][]float64) []Point {
	points := make([]Point, 0, len(raw))
	for _, pair := range raw {
		if len(pair) < 2 {
			continue
		}
		lon, lat := pair[0], pair[1]
		if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			continue
		}
		points = append(points, Point{Lat: lat, Lon: lon})
	}
	return points
}

func simplify(points []Point, max int) []Point {
	if max < 2 || len(points) <= max {
		return points
	}
	out := make([]Point, 0, max)
	step := float64(len(points)-1) / float64(max-1)
	last := -1
	for i := 0; i < max; i++ {
		idx := int(math.Round(float64(i) * step))
		if idx >= len(points) {
			idx = len(points) - 1
		}
		if idx == last {
			continue
		}
		last = idx
		out = append(out, points[idx])
	}
	return out
}

func stitchTracks(segments []segment, lat, lon float64) [][]TrackPoint {
	sort.SliceStable(segments, func(i, j int) bool {
		return segments[i].Index < segments[j].Index
	})
	unused := make(map[int]segment, len(segments))
	for i, seg := range segments {
		unused[i] = seg
	}

	var chains [][]TrackPoint
	for len(unused) > 0 {
		var id int
		var seg segment
		for id, seg = range unused {
			break
		}
		delete(unused, id)
		chain := []TrackPoint{
			{Lat: seg.A.Lat, Lon: seg.A.Lon, Label: seg.Label},
			{Lat: seg.B.Lat, Lon: seg.B.Lon, Label: seg.Label},
		}
		grew := true
		for grew {
			grew = false
			for nextID, next := range unused {
				head := chain[0]
				tail := chain[len(chain)-1]
				switch {
				case nearPoint(next.A, tail):
					chain = append(chain, TrackPoint{Lat: next.B.Lat, Lon: next.B.Lon, Label: next.Label})
				case nearPoint(next.B, tail):
					chain = append(chain, TrackPoint{Lat: next.A.Lat, Lon: next.A.Lon, Label: next.Label})
				case nearPoint(next.B, head):
					chain = append([]TrackPoint{{Lat: next.A.Lat, Lon: next.A.Lon, Label: next.Label}}, chain...)
				case nearPoint(next.A, head):
					chain = append([]TrackPoint{{Lat: next.B.Lat, Lon: next.B.Lon, Label: next.Label}}, chain...)
				default:
					continue
				}
				delete(unused, nextID)
				grew = true
				break
			}
		}
		if len(chain) >= 2 {
			chains = append(chains, orientTrack(chain, lat, lon))
		}
	}
	return chains
}

func nearPoint(a Point, b TrackPoint) bool {
	return math.Abs(a.Lat-b.Lat) < 0.15 && math.Abs(a.Lon-b.Lon) < 0.15
}

func orientTrack(chain []TrackPoint, lat, lon float64) []TrackPoint {
	if len(chain) < 2 {
		return chain
	}
	start := dist2(chain[0].Lat, chain[0].Lon, lat, lon)
	end := dist2(chain[len(chain)-1].Lat, chain[len(chain)-1].Lon, lat, lon)
	if start < end {
		reverseTrack(chain)
	}
	return chain
}

func reverseTrack(chain []TrackPoint) {
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
}

func dist2(lat1, lon1, lat2, lon2 float64) float64 {
	dLat := lat1 - lat2
	dLon := lon1 - lon2
	return dLat*dLat + dLon*dLon
}
