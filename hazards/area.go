package hazards

import (
	"math"

	"github.com/ardean/earthquake-notifier/config"
	"github.com/ardean/earthquake-notifier/region"
)

func quakeBox(watch config.WatchArea) region.Box {
	box := region.Land
	if !watch.Configured() {
		return box
	}
	dLat := watch.RadiusKm / 111.0
	cos := math.Cos(watch.Latitude * math.Pi / 180)
	if cos < 0.2 {
		cos = 0.2
	}
	circle := region.Box{
		South: watch.Latitude - dLat,
		North: watch.Latitude + dLat,
		West:  watch.Longitude - dLat/cos,
		East:  watch.Longitude + dLat/cos,
	}
	return box.Union(circle).Pad(0.3).Clamp()
}

func watchView(cfg config.Config) Watch {
	days := int(cfg.MapLookback.Hours() / 24)
	if days < 1 {
		days = 1
	}
	return Watch{
		Lat:            cfg.Watch.Latitude,
		Lon:            cfg.Watch.Longitude,
		RadiusKm:       cfg.Watch.RadiusKm,
		AlertMagnitude: cfg.MinMagnitude,
		MapMagnitude:   cfg.MapMinMagnitude,
		QuakeDays:      days,
		FloodDays:      14,
		VolcanoDays:    90,
	}
}
