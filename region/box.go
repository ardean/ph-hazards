package region

import "math"

// Land is the Philippine islands, with a little water around the coasts.
var Land = Box{South: 4.4, West: 116.0, North: 21.3, East: 126.8}

// Approach is the sea around the Philippines where a cyclone can still matter:
// the Philippine Sea to the east, and the waters west toward the South China Sea.
var Approach = Box{South: 2, West: 112, North: 25, East: 150}

type Box struct {
	South float64
	West  float64
	North float64
	East  float64
}

func (b Box) Contains(lat, lon float64) bool {
	return lat >= b.South && lat <= b.North && lon >= b.West && lon <= b.East
}

func (b Box) Union(o Box) Box {
	return Box{
		South: math.Min(b.South, o.South),
		West:  math.Min(b.West, o.West),
		North: math.Max(b.North, o.North),
		East:  math.Max(b.East, o.East),
	}
}

func (b Box) Pad(degrees float64) Box {
	return Box{
		South: b.South - degrees,
		West:  b.West - degrees,
		North: b.North + degrees,
		East:  b.East + degrees,
	}
}

func (b Box) Clamp() Box {
	if b.South < -90 {
		b.South = -90
	}
	if b.North > 90 {
		b.North = 90
	}
	if b.West < -180 {
		b.West = -180
	}
	if b.East > 180 {
		b.East = 180
	}
	return b
}
