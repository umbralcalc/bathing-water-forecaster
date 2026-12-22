package catchment

import (
	"math"
	"testing"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/hydro"
)

func TestHaversineKm(t *testing.T) {
	// Spittal bathing water to the Berwick rain gauge ~3 km away.
	d := HaversineKm(55.756857, -1.988831, 55.765373, -2.031043)
	if d < 2 || d > 4 {
		t.Errorf("Spittal→Berwick distance = %.2f km, want ~3 km", d)
	}
	// Zero distance to self.
	if d0 := HaversineKm(51.5, -0.1, 51.5, -0.1); d0 > 1e-9 {
		t.Errorf("self-distance = %v, want 0", d0)
	}
	// A known ~half-degree-of-latitude span (~55.6 km).
	if d := HaversineKm(51.0, 0, 51.5, 0); math.Abs(d-55.6) > 1.0 {
		t.Errorf("0.5° latitude = %.2f km, want ~55.6 km", d)
	}
}

func day(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

func TestAntecedentRainfall(t *testing.T) {
	readings := []hydro.Reading{
		{Date: day("2026-05-30"), Value: 0.6, Valid: true},
		{Date: day("2026-05-31"), Value: 0.2, Valid: true},
		{Date: day("2026-06-01"), Value: 6.1, Valid: true},
		{Date: day("2026-06-02"), Value: 24.2, Valid: true},
		{Date: day("2026-06-03"), Value: 3.4, Valid: true},
	}
	sample := day("2026-06-02").Add(12 * time.Hour) // sampled mid-day

	// 1-day window = the rain day that ended that morning, dated the day before.
	if total, cov := AntecedentRainfall(readings, sample, 1); total != 6.1 || cov != 1 {
		t.Errorf("1-day = %.1f (cov %d), want 6.1 (1)", total, cov)
	}
	// 2-day window adds the day before that; must not include the sample day's
	// own total (24.2), most of which falls after the sample.
	if total, cov := AntecedentRainfall(readings, sample, 2); math.Abs(total-6.3) > 1e-9 || cov != 2 {
		t.Errorf("2-day = %.1f (cov %d), want 6.3 (2)", total, cov)
	}
	// 3-day window reaches back to 2026-05-30.
	if total, cov := AntecedentRainfall(readings, sample, 3); math.Abs(total-6.9) > 1e-9 || cov != 3 {
		t.Errorf("3-day = %.1f (cov %d), want 6.9 (3)", total, cov)
	}
}

func TestAntecedentRainfallRespectsRainDayBoundary(t *testing.T) {
	readings := []hydro.Reading{
		{Date: day("2026-05-31"), Value: 1, Valid: true},
		{Date: day("2026-06-01"), Value: 10, Valid: true},
		{Date: day("2026-06-02"), Value: 100, Valid: true},
	}
	// The total dated 1 June closes at 10:00 BST on 2 June.
	before := day("2026-06-02").Add(9*time.Hour + 59*time.Minute)
	if total, _ := AntecedentRainfall(readings, before, 1); total != 1 {
		t.Errorf("before the rain day closes = %.0f, want 1", total)
	}
	after := day("2026-06-02").Add(10 * time.Hour)
	if total, _ := AntecedentRainfall(readings, after, 1); total != 10 {
		t.Errorf("once the rain day has closed = %.0f, want 10", total)
	}
}

func TestRainfallBetweenLaggedWindow(t *testing.T) {
	readings := []hydro.Reading{
		{Date: day("2026-05-30"), Value: 0.6, Valid: true},
		{Date: day("2026-05-31"), Value: 0.2, Valid: true},
		{Date: day("2026-06-01"), Value: 6.1, Valid: true},
		{Date: day("2026-06-02"), Value: 24.2, Valid: true},
	}
	sample := day("2026-06-02").Add(12 * time.Hour)

	// Days 2–4 back = 2026-05-29..05-31 → only 05-30 and 05-31 present.
	if total, cov := RainfallBetween(readings, sample, 4, 2); math.Abs(total-0.8) > 1e-9 || cov != 2 {
		t.Errorf("lag[4..2] = %.1f (cov %d), want 0.8 (2)", total, cov)
	}
	// The rain day in progress must be refused.
	if total, cov := RainfallBetween(readings, sample, 1, 0); total != 0 || cov != 0 {
		t.Errorf("window including the sample's own rain day = %.1f (cov %d), want refusal", total, cov)
	}
}

func TestAntecedentRainfallSkipsUnusable(t *testing.T) {
	readings := []hydro.Reading{
		{Date: day("2026-05-30"), Value: 712, Valid: true}, // impossible — above the UK record
		{Date: day("2026-05-31"), Value: 6.1, Valid: true},
		{Date: day("2026-06-01"), Value: 99, Valid: false}, // missing/invalid
	}
	total, cov := AntecedentRainfall(readings, day("2026-06-02").Add(12*time.Hour), 3)
	if total != 6.1 || cov != 1 {
		t.Errorf("unusable readings not skipped: total=%.1f cov=%d, want 6.1/1", total, cov)
	}
}

func TestLinkRainGaugesSortsByDistance(t *testing.T) {
	stations := []hydro.Station{
		{ID: "far", Lat: 55.9, Long: -2.2, Measures: []hydro.Measure{{ID: "far-m", Parameter: "rainfall", PeriodSec: 86400}}},
		{ID: "near", Lat: 55.765, Long: -2.031, Measures: []hydro.Measure{{ID: "near-m", Parameter: "rainfall", PeriodSec: 86400}}},
		{ID: "nodaily", Lat: 55.76, Long: -2.0, Measures: []hydro.Measure{{ID: "x", Parameter: "rainfall", PeriodSec: 900}}},
	}
	gauges := LinkRainGauges(stations, 55.756857, -1.988831)
	if len(gauges) != 2 {
		t.Fatalf("expected 2 daily-rainfall gauges (nodaily skipped), got %d", len(gauges))
	}
	if gauges[0].Station.ID != "near" {
		t.Errorf("nearest should be 'near', got %q", gauges[0].Station.ID)
	}
	if gauges[0].DistanceKm > gauges[1].DistanceKm {
		t.Errorf("gauges not sorted by distance")
	}
	if gauges[0].DailyMeasureID != "near-m" {
		t.Errorf("wrong daily measure id: %q", gauges[0].DailyMeasureID)
	}
}

func TestAntecedentTotals(t *testing.T) {
	readings := []hydro.Reading{
		{Date: day("2026-06-01"), Value: 4, Valid: true},
		{Date: day("2026-06-02"), Value: 2, Valid: true},
		{Date: day("2026-06-03"), Value: 1, Valid: true},
		{Date: day("2026-06-04"), Value: 50, Valid: true}, // still in progress at the sample
	}
	sample := day("2026-06-04").Add(12 * time.Hour)
	got, ok := AntecedentTotals(readings, sample, 3)
	if !ok || len(got) != 3 || got[0] != 1 || got[1] != 3 || got[2] != 7 {
		t.Errorf("totals = %v ok=%v, want [1 3 7]", got, ok)
	}
	if _, ok := AntecedentTotals(readings, sample, 4); ok {
		t.Error("a window with a missing day must not be ok")
	}
}

// quarterHours returns 15-minute readings from start, one per value.
func quarterHours(start time.Time, values ...float64) []hydro.Reading {
	out := make([]hydro.Reading, len(values))
	for i, v := range values {
		out[i] = hydro.Reading{Date: start.Add(time.Duration(i) * 15 * time.Minute), Value: v, Valid: true}
	}
	return out
}

func TestRollingTotals(t *testing.T) {
	start := day("2025-07-01")
	values := make([]float64, 3*96)
	for i := range values {
		values[i] = 0.1
	}
	values[len(values)-1] = 5 // 23:45 on 3 July, the last interval before midnight
	readings := quarterHours(start, values...)
	step := 15 * time.Minute

	totals, ok := RollingTotals(readings, day("2025-07-04"), 2, step)
	if !ok || math.Abs(totals[0]-(95*0.1+5)) > 1e-9 || math.Abs(totals[1]-(191*0.1+5)) > 1e-9 {
		t.Fatalf("totals = %v, %v; want 14.5 and 24.1", totals, ok)
	}
	// Ten minutes earlier, the 23:45 interval is not over and a day further back is in.
	totals, ok = RollingTotals(readings, day("2025-07-04").Add(-10*time.Minute), 2, step)
	if !ok || math.Abs(totals[0]-9.6) > 1e-9 {
		t.Fatalf("totals before the last interval ends = %v, %v; want 9.6 first", totals, ok)
	}
	// A gap anywhere in the longest window refuses it.
	readings[10].Valid = false
	if _, ok := RollingTotals(readings, day("2025-07-04"), 3, step); ok {
		t.Error("a window with a missing reading should be refused")
	}
}
