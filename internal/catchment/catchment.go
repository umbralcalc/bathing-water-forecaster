// Package catchment links a bathing-water sampling point to the upstream rain
// (and, later, flow) gauges whose antecedent readings drive its exceedance risk.
//
// This first cut links by distance: the nearest rainfall gauges to the site's
// coordinates. A fuller linkage would use each water's published zone of
// influence and named storm-overflow/outfall features to choose hydrologically
// upstream gauges rather than merely near ones; that refinement layers on top of
// the same types and the same antecedent-rainfall machinery established here.
package catchment

import (
	"math"
	"sort"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/hydro"
)

// RainGauge is a rainfall station linked to a site, with its distance and the
// daily-rainfall measure to read.
type RainGauge struct {
	Station        hydro.Station
	DistanceKm     float64
	DailyMeasureID string
}

// LinkRainGauges returns the rainfall gauges reporting a daily total within
// distKm of (lat, long), nearest first. Gauges without a daily-rainfall measure
// are skipped.
func LinkRainGauges(stations []hydro.Station, lat, long float64) []RainGauge {
	var gauges []RainGauge
	for _, s := range stations {
		m, ok := s.DailyRainfall()
		if !ok {
			continue
		}
		gauges = append(gauges, RainGauge{
			Station:        s,
			DistanceKm:     HaversineKm(lat, long, s.Lat, s.Long),
			DailyMeasureID: m.ID,
		})
	}
	sort.Slice(gauges, func(i, j int) bool { return gauges[i].DistanceKm < gauges[j].DistanceKm })
	return gauges
}

// rainDayEndHour is the clock hour at which an EA daily rainfall total closes.
// Each total runs 09:00–09:00 GMT and is dated by the day it STARTS, so the
// total dated D is only complete at 09:00 GMT on D+1. Sample times are local
// clock times and the season falls in British Summer Time, where that is 10:00.
const rainDayEndHour = 10

// AntecedentRainfall sums usable daily rainfall over the last `days` rain days
// that were complete when the sample was taken. For a midday sample on day D,
// days=1 is the total dated D−1 (which ends that morning) and days=2 adds D−2.
// The total dated D is never used: most of it falls after the sample. It reports
// the total and how many of the window's days had a usable reading, so callers
// can reject windows with gaps.
func AntecedentRainfall(readings []hydro.Reading, sampleTime time.Time, days int) (total float64, covered int) {
	if days < 1 {
		return 0, 0
	}
	return RainfallBetween(readings, sampleTime, days, 1)
}

// AntecedentTotals returns the antecedent rainfall over each window of 1 to
// `days` complete rain days, the covariates of the averaged forecast model. ok is
// false unless every one of those days has a usable reading.
func AntecedentTotals(readings []hydro.Reading, sampleTime time.Time, days int) (totals []float64, ok bool) {
	totals = make([]float64, days)
	for k := range totals {
		total, covered := AntecedentRainfall(readings, sampleTime, k+1)
		if covered != k+1 {
			return nil, false
		}
		totals[k] = total
	}
	return totals, days > 0
}

// RainfallBetween sums usable daily rainfall over a lagged window of rain days,
// counted back from the one in progress at the sample time: startDaysBack ≥
// endDaysBack ≥ 1, where 1 is the most recent complete rain day. Windows reaching
// the rain day in progress (0) are refused, as they would leak rain that fell
// after the sample. It is the building block for several rain-lag covariates —
// RainfallBetween(.,.,2,1) is the 2-day antecedent total and
// RainfallBetween(.,.,7,3) the "prior-week" lag before it, letting a model
// separate fresh runoff from earlier catchment wetting.
func RainfallBetween(readings []hydro.Reading, sampleTime time.Time, startDaysBack, endDaysBack int) (total float64, covered int) {
	if startDaysBack < endDaysBack || endDaysBack < 1 {
		return 0, 0
	}
	inProgress := truncateDay(sampleTime.Add(-rainDayEndHour * time.Hour))
	lo := inProgress.AddDate(0, 0, -startDaysBack)
	hi := inProgress.AddDate(0, 0, -endDaysBack)
	for _, r := range readings {
		if !r.Usable() {
			continue
		}
		d := truncateDay(r.Date)
		if !d.Before(lo) && !d.After(hi) {
			total += r.Value
			covered++
		}
	}
	return total, covered
}

// RollingTotals returns the rain over the last 24, 48, ... hours up to `days` days
// before end, a true instant, summed from sub-daily readings. A reading counts if its
// whole interval lies in the window: Date is when the interval starts, and every
// interval is `step` long. ok is false unless every interval in the longest window has
// a usable reading.
func RollingTotals(readings []hydro.Reading, end time.Time, days int, step time.Duration) (totals []float64, ok bool) {
	if days < 1 || step <= 0 {
		return nil, false
	}
	byStart := make(map[int64]float64, len(readings))
	for _, r := range readings {
		if r.Usable() {
			byStart[r.Date.Unix()] = r.Value
		}
	}
	perDay := int(24 * time.Hour / step)
	last := end.Truncate(step).Add(-step) // the latest interval complete by end
	totals = make([]float64, days)
	var sum float64
	for i := 0; i < days*perDay; i++ {
		v, present := byStart[last.Add(-time.Duration(i)*step).Unix()]
		if !present {
			return nil, false
		}
		sum += v
		if (i+1)%perDay == 0 {
			totals[(i+1)/perDay-1] = sum
		}
	}
	return totals, true
}

// HaversineKm returns the great-circle distance in kilometres between two
// WGS84 points.
func HaversineKm(lat1, long1, lat2, long2 float64) float64 {
	const earthKm = 6371.0088
	φ1, φ2 := rad(lat1), rad(lat2)
	dφ := rad(lat2 - lat1)
	dλ := rad(long2 - long1)
	a := math.Sin(dφ/2)*math.Sin(dφ/2) +
		math.Cos(φ1)*math.Cos(φ2)*math.Sin(dλ/2)*math.Sin(dλ/2)
	return earthKm * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

func rad(deg float64) float64 { return deg * math.Pi / 180 }

func truncateDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
