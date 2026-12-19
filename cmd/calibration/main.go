// Command calibration measures where the published forecast over-predicts, and
// why. It produces the figures quoted in the blog post, along with the rain
// limits its map warns beyond.
//
// Every sample is forecast from the same site's strictly earlier samples with the
// model the map uses, then compared with what the lab found. Two further columns
// separate the causes:
//
//   - in-sample: the fit to all of the site's samples, scored on those samples.
//     Over-prediction that is absent here comes from learning from too few samples.
//   - levelled: the same backtest with the rain effect capped. Over-prediction
//     that is absent here comes from assuming that rain's effect never levels off.
//
// It reads the site cache that `make data` fills, and takes a few minutes.
package main

import (
	"flag"
	"fmt"
	"log"
	"math"
	"runtime"
	"sort"
	"sync"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/catchment"
	"github.com/umbralcalc/bathing-water-forecaster/internal/exceedance"
	"github.com/umbralcalc/bathing-water-forecaster/internal/forecast"
	"github.com/umbralcalc/bathing-water-forecaster/internal/siteload"
)

const (
	windows  = 3
	minTrain = 40 // as many samples as a site needs to be on the map

	// The limits the post's map warns beyond (mm).
	maxLastDay, maxEarlier, maxTotal = 30, 40, 50
)

type sample struct {
	t             time.Time
	obs, levelled exceedance.CovObservation
	exceeded, det bool
}

type scored struct {
	lastDay, earlier             float64
	backtest, inSample, levelled float64
	exceeded                     bool
}

func (s scored) withinLimits() bool {
	return s.lastDay <= maxLastDay && s.earlier <= maxEarlier && s.lastDay+s.earlier <= maxTotal
}

func main() {
	cacheDir := flag.String("cache", "data/raw/sites", "directory of cached site pulls")
	threshold := flag.Float64("threshold", 500, "E. coli exceedance cut (count/100ml)")
	flag.Parse()

	sites, err := siteload.CachedSites(*cacheDir, windows)
	if err != nil {
		log.Fatal(err)
	}
	results := make([][]scored, len(sites))
	var samples, wet []float64 // per site on the map
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for i, site := range sites {
		rows := siteSamples(site, *threshold)
		if len(rows) < minTrain {
			continue
		}
		full := exceedance.FitAverage(observations(rows), windows)
		if !plausible(full) {
			continue
		}
		n := 0
		for _, r := range rows {
			if r.obs.Covars[0] >= 20 {
				n++
			}
		}
		samples, wet = append(samples, float64(len(rows))), append(wet, float64(n))
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			results[i] = score(rows, full, *threshold)
		}()
	}
	wg.Wait()

	var all []scored
	for _, r := range results {
		all = append(all, r...)
	}
	if len(all) == 0 {
		log.Fatal("no samples scored")
	}
	report(all, samples, wet)
}

// siteSamples returns a site's usable samples in time order, with covariates
// [rain over 1, 2 and 3 days, sin, cos].
func siteSamples(site forecast.Site, threshold float64) []sample {
	var rows []sample
	for _, s := range site.Samples {
		o, ok := exceedance.ObservationFromCount(s.EColi)
		if !ok {
			continue
		}
		rain, ok := catchment.AntecedentTotals(site.Rain, s.Time, windows)
		if !ok {
			continue
		}
		angle := 2 * math.Pi * float64(s.Time.YearDay()) / 365.25
		row := sample{t: s.Time}
		row.exceeded, row.det = forecast.Exceeded(s.EColi, threshold)
		row.obs = exceedance.CovObservation{LogValue: o.LogValue, Censoring: o.Censoring,
			Covars: append(append([]float64(nil), rain...), math.Sin(angle), math.Cos(angle))}
		row.levelled = row.obs
		row.levelled.Covars = level(row.obs.Covars)
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].t.Before(rows[j].t) })
	return rows
}

// level caps each window's rain total: 20 mm over one day, 5 mm more for each
// further day.
func level(covars []float64) []float64 {
	out := append([]float64(nil), covars...)
	for k := 0; k < windows; k++ {
		out[k] = math.Min(out[k], float64(20+5*k))
	}
	return out
}

func observations(rows []sample) []exceedance.CovObservation {
	out := make([]exceedance.CovObservation, len(rows))
	for i, r := range rows {
		out[i] = r.obs
	}
	return out
}

func plausible(fits exceedance.Average) bool {
	for _, f := range fits {
		if !f.Plausible() {
			return false
		}
	}
	return true
}

func score(rows []sample, full exceedance.Average, threshold float64) []scored {
	var out []scored
	var train, levelled []exceedance.CovObservation
	for _, r := range rows {
		if r.det && len(train) >= minTrain {
			// A fit the map would not have shown is not scored.
			if fit := exceedance.FitAverage(train, windows); plausible(fit) {
				out = append(out, scored{
					lastDay:  r.obs.Covars[0],
					earlier:  r.obs.Covars[windows-1] - r.obs.Covars[0],
					backtest: fit.ExceedanceProb(r.obs.Covars, threshold),
					inSample: full.ExceedanceProb(r.obs.Covars, threshold),
					levelled: exceedance.FitAverage(levelled, windows).ExceedanceProb(r.levelled.Covars, threshold),
					exceeded: r.exceeded,
				})
			}
		}
		train, levelled = append(train, r.obs), append(levelled, r.levelled)
	}
	return out
}

func report(all []scored, samples, wet []float64) {
	fmt.Printf("\n%d sites; a typical one has %.0f samples, %.0f of them after a day with 20 mm or more\n",
		len(samples), median(samples), median(wet))
	fmt.Printf("\nAverage forecast against the share that exceeded (%%)\n\n  %-28s %7s %9s %9s %10s %9s\n",
		"samples", "n", "exceeded", "backtest", "in-sample", "levelled")
	lastDay := func(lo, hi float64) func(scored) bool {
		return func(s scored) bool { return s.lastDay >= lo && s.lastDay < hi }
	}
	for _, g := range []struct {
		name string
		in   func(scored) bool
	}{
		{"all", func(scored) bool { return true }},
		{"last day under 20 mm", lastDay(0, 20)},
		{"last day 20 to 30 mm", lastDay(20, 30)},
		{"last day 30 to 40 mm", lastDay(30, 40)},
		{"last day 40 mm or more", lastDay(40, math.Inf(1))},
		{"two days before, over 40 mm", func(s scored) bool { return s.earlier > maxEarlier }},
		{"three days, over 50 mm", func(s scored) bool { return s.lastDay+s.earlier > maxTotal }},
		{"within the map's limits", scored.withinLimits},
		{"beyond the map's limits", func(s scored) bool { return !s.withinLimits() }},
	} {
		var n, y, a, b, c float64
		for _, s := range all {
			if g.in(s) {
				n, a, b, c = n+1, a+s.backtest, b+s.inSample, c+s.levelled
				if s.exceeded {
					y++
				}
			}
		}
		fmt.Printf("  %-28s %7.0f %9.1f %9.1f %10.1f %9.1f\n", g.name, n, 100*y/n, 100*a/n, 100*b/n, 100*c/n)
	}

	fmt.Printf("\nForecasts of 50%% or more (%%)\n\n  %-28s %7s %9s %9s\n", "scored", "n", "forecast", "exceeded")
	for _, g := range []struct {
		name string
		p    func(scored) float64
	}{
		{"on unseen samples", func(s scored) float64 { return s.backtest }},
		{"on the samples it was fitted to", func(s scored) float64 { return s.inSample }},
	} {
		var n, p, y float64
		for _, s := range all {
			if v := g.p(s); v >= 0.5 {
				n, p = n+1, p+v
				if s.exceeded {
					y++
				}
			}
		}
		fmt.Printf("  %-31s %4.0f %9.1f %9.1f\n", g.name, n, 100*p/n, 100*y/n)
	}
}

func median(x []float64) float64 {
	s := append([]float64(nil), x...)
	sort.Float64s(s)
	if n := len(s); n%2 == 0 {
		return (s[n/2-1] + s[n/2]) / 2
	}
	return s[len(s)/2]
}
