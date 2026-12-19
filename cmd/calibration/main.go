// Command calibration measures where the published forecast over-predicts, and
// why. It produces the figures quoted in the blog post, along with the rain
// limit its map warns beyond.
//
// A sample exceeds if E. coli or enterococci pass their cuts. Every sample is forecast from the same site's strictly earlier samples with the
// model the map uses, then compared with what the lab found. Two further columns
// separate the causes:
//
//   - in-sample: the fit to all of the site's samples, scored on those samples.
//     Over-prediction that is absent here comes from learning from too few samples.
//   - straight: the same backtest if every mm of rain counted equally, to show what
//     letting rain's effect level off (exceedance.RainEffect) achieves.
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

	maxLastDay = 40 // the last day's rain (mm) beyond which the post's map warns
)

type sample struct {
	t              time.Time
	rain, straight []float64                // covariates; see siteSamples
	obs            []exceedance.Observation // one per cut
	exceeded, det  bool                     // either determinand
}

type scored struct {
	lastDay, earlier             float64
	backtest, inSample, straight float64
	exceeded                     bool
}

func main() {
	cacheDir := flag.String("cache", "data/raw/sites", "directory of cached site pulls")
	threshold := flag.Float64("threshold", 500, "E. coli exceedance cut (count/100ml)")
	entThreshold := flag.Float64("ent-threshold", 200, "enterococci exceedance cut (count/100ml)")
	flag.Parse()

	sites, err := siteload.CachedSites(*cacheDir, windows)
	if err != nil {
		log.Fatal(err)
	}
	cuts := forecast.Cuts(*threshold, *entThreshold)
	results := make([][]scored, len(sites))
	var samples, wet []float64 // per site on the map
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for i, site := range sites {
		rows := siteSamples(site, cuts)
		if len(rows) < minTrain {
			continue
		}
		full := fitCuts(rows, len(cuts), false)
		if !plausible(full[0]) { // the map needs a usable E. coli fit
			continue
		}
		n := 0
		for _, r := range rows {
			if r.rain[0] >= 20 {
				n++
			}
		}
		samples, wet = append(samples, float64(len(rows))), append(wet, float64(n))
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			results[i] = score(rows, full, cuts)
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

// siteSamples returns a site's samples with both counts and usable rain, in time order, with covariates
// [rain over 1, 2 and 3 days, sin, cos].
func siteSamples(site forecast.Site, cuts []forecast.Cut) []sample {
	var rows []sample
	for _, s := range site.Samples {
		row := sample{t: s.Time}
		for _, c := range cuts {
			if o, ok := exceedance.ObservationFromCount(c.Count(s)); ok {
				row.obs = append(row.obs, o)
			}
		}
		if len(row.obs) < len(cuts) {
			continue
		}
		rain, ok := catchment.AntecedentTotals(site.Rain, s.Time, windows)
		if !ok {
			continue
		}
		angle := 2 * math.Pi * float64(s.Time.YearDay()) / 365.25
		row.exceeded, row.det = forecast.EitherExceeded(s, cuts)
		row.rain = append(append([]float64(nil), rain...), math.Sin(angle), math.Cos(angle))
		row.straight = straighten(row.rain)
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].t.Before(rows[j].t) })
	return rows
}

// straighten undoes exceedance.RainEffect ahead of time, so that the model sees the
// plain rain totals.
func straighten(covars []float64) []float64 {
	out := append([]float64(nil), covars...)
	for k := 0; k < windows; k++ {
		out[k] = exceedance.RainScaleMM * math.Expm1(out[k]/exceedance.RainScaleMM)
	}
	return out
}

// fitCuts fits the model to every determinand, on the plain rain totals if straight.
func fitCuts(rows []sample, cuts int, straight bool) []exceedance.Average {
	fits := make([]exceedance.Average, cuts)
	for j := range fits {
		obs := make([]exceedance.CovObservation, len(rows))
		for i, r := range rows {
			covars := r.rain
			if straight {
				covars = r.straight
			}
			obs[i] = exceedance.CovObservation{LogValue: r.obs[j].LogValue, Censoring: r.obs[j].Censoring, Covars: covars}
		}
		fits[j] = exceedance.FitAverage(obs, windows)
	}
	return fits
}

// either is the published forecast: the larger of the determinands' probabilities,
// leaving out any whose entry in usable is false.
func either(fits []exceedance.Average, usable []bool, covars []float64, cuts []forecast.Cut) float64 {
	var p float64
	for j, c := range cuts {
		if usable[j] {
			p = forecast.EitherProb(p, fits[j].ExceedanceProb(covars, c.Threshold))
		}
	}
	return p
}

func allPlausible(fits []exceedance.Average) []bool {
	out := make([]bool, len(fits))
	for j, f := range fits {
		out[j] = plausible(f)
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

func score(rows []sample, full []exceedance.Average, cuts []forecast.Cut) []scored {
	var out []scored
	fullUsable := allPlausible(full)
	for i, r := range rows {
		if !r.det || i < minTrain {
			continue
		}
		// A fit the map would not have shown is not scored.
		fits := fitCuts(rows[:i], len(cuts), false)
		usable := allPlausible(fits)
		if !usable[0] {
			continue
		}
		out = append(out, scored{
			lastDay:  r.rain[0],
			earlier:  r.rain[windows-1] - r.rain[0],
			backtest: either(fits, usable, r.rain, cuts),
			inSample: either(full, fullUsable, r.rain, cuts),
			straight: either(fitCuts(rows[:i], len(cuts), true), usable, r.straight, cuts),
			exceeded: r.exceeded,
		})
	}
	return out
}

func report(all []scored, samples, wet []float64) {
	fmt.Printf("\n%d sites; a typical one has %.0f samples, %.0f of them after a day with 20 mm or more\n",
		len(samples), median(samples), median(wet))
	fmt.Printf("\nAverage forecast against the share that exceeded (%%)\n\n  %-30s %7s %9s %9s %10s %9s\n",
		"samples", "n", "exceeded", "backtest", "in-sample", "straight")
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
		{"last day 40 mm or more", lastDay(maxLastDay, math.Inf(1))},
		{"two days before, 20 to 40 mm", func(s scored) bool { return s.earlier >= 20 && s.earlier < 40 }},
		{"two days before, 40 mm or more", func(s scored) bool { return s.earlier >= 40 }},
	} {
		var n, y, a, b, c float64
		for _, s := range all {
			if g.in(s) {
				n, a, b, c = n+1, a+s.backtest, b+s.inSample, c+s.straight
				if s.exceeded {
					y++
				}
			}
		}
		fmt.Printf("  %-30s %7.0f %9.1f %9.1f %10.1f %9.1f\n", g.name, n, 100*y/n, 100*a/n, 100*b/n, 100*c/n)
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
