package main

import (
	"fmt"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/catchment"
	"github.com/umbralcalc/bathing-water-forecaster/internal/forecast"
)

// monthSummary holds rainfall by calendar month (index 0 is January), each
// gauge-day counted once however many sites share the gauge.
type monthSummary struct {
	gauges            int
	firstYear, toYear int
	month, day        [12][3]float64 // lower quartile, median, upper quartile (mm)
	dry               [12]float64    // percentage of days with no rain
}

func monthlyRainfall(sites []forecast.Site) (monthSummary, error) {
	byGauge := map[string]map[time.Time]float64{}
	for _, s := range sites {
		g := byGauge[s.Gauge]
		if g == nil {
			g = map[time.Time]float64{}
			byGauge[s.Gauge] = g
		}
		for d, v := range catchment.UsableByDay(s.Rain) {
			g[d] = v
		}
	}

	sum := monthSummary{firstYear: 9999}
	var days, totals [12][]float64
	for _, g := range byGauge {
		if len(g) > 0 {
			sum.gauges++
		}
		type tally struct {
			total float64
			days  int
		}
		months := map[time.Time]tally{}
		for d, v := range g {
			m := int(d.Month()) - 1
			days[m] = append(days[m], v)
			if v == 0 {
				sum.dry[m]++
			}
			sum.firstYear, sum.toYear = min(sum.firstYear, d.Year()), max(sum.toYear, d.Year())
			start := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
			t := months[start]
			months[start] = tally{t.total + v, t.days + 1}
		}
		for start, t := range months {
			if t.days == start.AddDate(0, 1, -1).Day() { // complete months only
				m := int(start.Month()) - 1
				totals[m] = append(totals[m], t.total)
			}
		}
	}
	for m := range days {
		if len(days[m]) == 0 || len(totals[m]) == 0 {
			return sum, fmt.Errorf("no complete rainfall record for %s", time.Month(m+1))
		}
		sum.dry[m] *= 100 / float64(len(days[m]))
		sum.day[m] = quartiles(days[m])
		sum.month[m] = quartiles(totals[m])
	}
	return sum, nil
}

func (s monthSummary) values() map[string]string {
	rows := func(q [12][3]float64, digits int) string {
		out := make([][]float64, len(q))
		for m, r := range q {
			out[m] = []float64{round(r[0], digits), round(r[1], digits), round(r[2], digits)}
		}
		return js(out)
	}
	dry := make([]float64, len(s.dry))
	for m, v := range s.dry {
		dry[m] = round(v, 1)
	}
	return map[string]string{
		"GAUGES": fmt.Sprint(s.gauges),
		"YEARS":  fmt.Sprintf("%d-%d", s.firstYear, s.toYear),
		"MONTH":  rows(s.month, 1),
		"DAY":    rows(s.day, 2),
		"DRY":    js(dry),
	}
}
