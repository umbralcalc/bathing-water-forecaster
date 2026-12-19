package catchment

import (
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/hydro"
)

// UsableByDay indexes the usable daily totals by rain day, for analyses that look
// up many individual days. Days without a usable reading are absent.
func UsableByDay(readings []hydro.Reading) map[time.Time]float64 {
	byDay := make(map[time.Time]float64, len(readings))
	for _, r := range readings {
		if r.Usable() {
			byDay[truncateDay(r.Date)] = r.Value
		}
	}
	return byDay
}

// RainDay returns the rain day `daysBack` before the one in progress at the sample
// time, counted as in RainfallBetween: 1 is the most recent complete rain day.
func RainDay(sampleTime time.Time, daysBack int) time.Time {
	return truncateDay(sampleTime.Add(-rainDayEndHour*time.Hour)).AddDate(0, 0, -daysBack)
}
