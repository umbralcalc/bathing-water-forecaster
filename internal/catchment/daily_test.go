package catchment

import (
	"testing"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/hydro"
)

// The per-day lookup must agree with the window sums the model uses, including at
// the 09:00 GMT rain-day boundary and for readings the filters reject.
func TestUsableByDayMatchesRainfallBetween(t *testing.T) {
	var readings []hydro.Reading
	for i := 0; i < 20; i++ {
		readings = append(readings, hydro.Reading{
			Date: time.Date(2025, 6, 1+i, 0, 0, 0, 0, time.UTC), Value: float64(i), Valid: i != 12,
		})
	}
	readings[14].Value = hydro.MaxDailyRainfallMM + 1
	byDay := UsableByDay(readings)
	for _, hour := range []int{9, 10, 13} {
		at := time.Date(2025, 6, 18, hour, 0, 0, 0, time.UTC)
		for back := 1; back <= 10; back++ {
			total, covered := RainfallBetween(readings, at, back, back)
			got, ok := byDay[RainDay(at, back)]
			if ok != (covered == 1) || got != total {
				t.Errorf("hour %d, %d days back: got %v %v, want %v covered=%d", hour, back, got, ok, total, covered)
			}
		}
	}
}
