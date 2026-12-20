package tide

import (
	"math"
	"testing"
	"time"
)

func at(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// A day's highest and lowest readings at the EA's Ilfracombe tide gauge (mAOD), from
// months after the period the constants were fitted to. Only the rise between them is
// compared: weather lifts or lowers the whole day's sea, by 0.9 m on the last of these.
// The modelled tide is about 7% too small here, which a standardised range cancels.
func TestRiseMatchesIlfracombeGauge(t *testing.T) {
	p, ok := At("34600")
	if !ok {
		t.Fatal("no constants for point 34600")
	}
	for _, day := range []struct {
		high, low           string
		highLevel, lowLevel float64
	}{
		{"2026-12-02T12:15:00Z", "2026-12-02T18:30:00Z", 2.891, -2.236},
		{"2026-12-11T07:15:00Z", "2026-12-11T00:45:00Z", 3.749, -3.155},
		{"2026-12-18T12:15:00Z", "2026-12-18T18:15:00Z", 2.656, -1.620},
	} {
		want := day.highLevel - day.lowLevel
		got := p.Constants.Height(at(t, day.high)) - p.Constants.Height(at(t, day.low))
		if math.Abs(got-want) > 0.12*want {
			t.Errorf("%s to %s: predicted %.2f m, gauge %.2f m", day.high, day.low, got, want)
		}
	}
}

func TestRelativeRangeFollowsSpringsAndNeaps(t *testing.T) {
	// Late May 2013 had a full moon at perigee; 27 August 2020 was near a quarter moon.
	spring, ok := RelativeRange("41900", at(t, "2013-05-27T11:00:00Z"))
	if !ok || spring < 1 {
		t.Errorf("spring tide: relative range = %v, %v; want above 1", spring, ok)
	}
	if neap, _ := RelativeRange("41900", at(t, "2020-08-27T11:00:00Z")); neap > -0.5 {
		t.Errorf("neap tide: relative range = %v, want below -0.5", neap)
	}
}

func TestNoTideInland(t *testing.T) {
	for _, point := range []string{"11940", "45650", "unknown"} { // Serpentine, Windermere
		if _, ok := RelativeRange(point, at(t, "2025-07-01T11:00:00Z")); ok {
			t.Errorf("point %s has a tide", point)
		}
	}
}

func TestRelativeLevelRunsFromLowToHighWater(t *testing.T) {
	// The gauge's high and low water at Ilfracombe on one day.
	high, ok := RelativeLevel("34600", at(t, "2026-12-02T12:15:00Z"))
	if !ok || high < 0.95 {
		t.Errorf("high water: relative level = %v, %v; want about 1", high, ok)
	}
	if low, _ := RelativeLevel("34600", at(t, "2026-12-02T18:30:00Z")); low > -0.95 {
		t.Errorf("low water: relative level = %v, want about -1", low)
	}
}
