package main

import (
	"fmt"
	"math"
	"sort"

	"github.com/umbralcalc/bathing-water-forecaster/internal/catchment"
	"github.com/umbralcalc/bathing-water-forecaster/internal/forecast"
)

const (
	lagDays = 14
	// Counts are reported as "below 10" under this limit, so lower values are
	// tied there rather than ranked by the limit a lab happened to quote.
	detectionLimit = 10
)

// lagSite is one site's rank correlations (x100) with rain 1 to lagDays days back.
type lagSite struct {
	name         string
	lat, long    float64
	n            int // usable samples at the least-covered lag
	ecoli, enter [lagDays]float64
}

type lagSummary struct {
	sites   []lagSite
	leftOut int
}

func lagCorrelations(sites []forecast.Site, minSamples int) lagSummary {
	var sum lagSummary
	names := map[string]int{}
	var points []string
	for _, s := range sites {
		ls, sampled, ok := correlate(s, minSamples)
		if !sampled {
			continue
		}
		names[s.Name]++
		if !ok {
			sum.leftOut++
			continue
		}
		sum.sites = append(sum.sites, ls)
		points = append(points, s.Point)
	}
	for i := range sum.sites {
		if names[sum.sites[i].name] > 1 { // tell apart sites that share a name
			sum.sites[i].name += fmt.Sprintf(" (%s)", points[i])
		}
	}
	sort.Slice(sum.sites, func(i, j int) bool { return sum.sites[i].name < sum.sites[j].name })
	return sum
}

// correlate returns a site's lag correlations. sampled is false if no sample has
// both counts; ok is false if any lag has too few samples to use.
func correlate(s forecast.Site, minSamples int) (out lagSite, sampled, ok bool) {
	out = lagSite{name: s.Name, lat: s.Lat, long: s.Long, n: math.MaxInt}
	byDay := catchment.UsableByDay(s.Rain)
	ok = true
	for k := 0; k < lagDays; k++ {
		var rain, ecoli, enter []float64
		for _, sm := range s.Samples {
			if !sm.EColi.Present || !sm.Enterococci.Present {
				continue
			}
			sampled = true
			mm, covered := byDay[catchment.RainDay(sm.Time, k+1)]
			if !covered {
				continue
			}
			rain = append(rain, mm)
			ecoli = append(ecoli, math.Max(sm.EColi.Value, detectionLimit))
			enter = append(enter, math.Max(sm.Enterococci.Value, detectionLimit))
		}
		out.n = min(out.n, len(rain))
		out.ecoli[k], out.enter[k] = 100*spearman(ecoli, rain), 100*spearman(enter, rain)
		if len(rain) < minSamples || math.IsNaN(out.ecoli[k]) || math.IsNaN(out.enter[k]) {
			ok = false
		}
	}
	return out, sampled, ok
}

func (s lagSummary) values() map[string]string {
	rows := make([][]any, len(s.sites))
	lo, hi := 20.0, 60.0 // the least the correlation axis spans, as -lo to hi
	typical := make([]float64, lagDays)
	var all [lagDays][]float64
	for i, ls := range s.sites {
		a, b := make([]float64, lagDays), make([]float64, lagDays)
		for k := range a {
			a[k], b[k] = round(ls.ecoli[k], 0), round(ls.enter[k], 0)
			lo = max(lo, 5*math.Ceil(-min(a[k], b[k])/5))
			hi = max(hi, 5*math.Ceil(max(a[k], b[k])/5))
			all[k] = append(all[k], a[k])
		}
		rows[i] = []any{ls.name, round(ls.lat, 3), round(ls.long, 3), ls.n, a, b}
	}
	for k := range typical {
		typical[k] = round(quartiles(all[k])[1], 0)
	}
	return map[string]string{
		"SITES":   js(rows),
		"TYPICAL": js(typical),
		"LO":      fmt.Sprint(lo),
		"HI":      fmt.Sprint(hi),
	}
}
