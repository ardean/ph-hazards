package region

import "testing"

func TestContainsAndPad(t *testing.T) {
	if !Land.Contains(14.6, 121.0) {
		t.Fatal("Manila should sit inside the land box")
	}
	if Land.Contains(12, 130) {
		t.Fatal("Philippine Sea is outside the land box")
	}
	if !Approach.Contains(12, 130) {
		t.Fatal("Philippine Sea should sit inside the approach box")
	}
	wide := Land.Pad(1)
	if !wide.Contains(Land.South-0.5, Land.West) {
		t.Fatal("pad should expand the box")
	}
}

func TestUnionCoversWatchCircle(t *testing.T) {
	circle := Box{South: 3, West: 121, North: 10, East: 129}
	got := Land.Union(circle)
	if got.South > 3 || got.East < 129 || got.North < Land.North {
		t.Fatalf("union = %+v", got)
	}
}
