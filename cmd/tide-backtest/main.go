// Command tide-backtest measures whether the tidal range improves the site forecast.
// On identical samples it runs the expanding-window backtest of the rain model three
// ways: without the tide, with a tide slope fitted freely at each site, and with that
// slope shrunk towards the typical site's.
//
// The shrinkage prior is estimated from seasons up to -choose-to only, so the later
// seasons are a clean test of it; they are reported separately.
//
//	tide-backtest
package main

import (
	"flag"
	"fmt"
	"log"
	"math"
	"math/rand"
	"runtime"
	"sort"
	"sync"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/bwq"
	"github.com/umbralcalc/bathing-water-forecaster/internal/catchment"
	"github.com/umbralcalc/bathing-water-forecaster/internal/exceedance"
	"github.com/umbralcalc/bathing-water-forecaster/internal/forecast"
	"github.com/umbralcalc/bathing-water-forecaster/internal/pooling"
	"github.com/umbralcalc/bathing-water-forecaster/internal/siteload"
	"github.com/umbralcalc/bathing-water-forecaster/internal/tide"
)

var methods = []string{"rain only", "tide, free", "tide, shrunk"}

const nMethods = 3

// scored is one sample's outcome and forecasts, by method.
type scored struct {
	t        time.Time
	tide     float64
	either   [nMethods]float64
	exceeded bool
}

// sample is one usable sample: covariates (rain windows, then tide) and counts.
type sample struct {
	raw    bwq.Sample
	covars []float64
}

func main() {
	cacheDir := flag.String("cache", "data/raw/sites", "directory of cached site pulls")
	window := flag.Int("window", 3, "longest rain window (days)")
	threshold := flag.Float64("threshold", 500, "E. coli exceedance cut (count/100ml)")
	entThreshold := flag.Float64("ent-threshold", 200, "enterococci exceedance cut (count/100ml)")
	minTrain := flag.Int("min-train", 30, "minimum prior samples before a site starts scoring")
	chooseTo := flag.Int("choose-to", 2020, "last season used to estimate the prior")
	limit := flag.Int("limit", 0, "use only this many coastal sites, spread over the coast (0 = all)")
	flag.Parse()

	cached, err := siteload.CachedSites(*cacheDir, *window)
	if err != nil {
		log.Fatal(err)
	}
	var coastal []forecast.Site
	for _, s := range cached {
		if _, ok := tide.At(s.Point); ok {
			coastal = append(coastal, s)
		}
	}
	if *limit > 0 && *limit < len(coastal) {
		thin := make([]forecast.Site, *limit)
		for i := range thin {
			thin[i] = coastal[i*len(coastal) / *limit]
		}
		coastal = thin
	}
	sites := make([][]sample, len(coastal))
	parallel(len(coastal), func(i int) { sites[i] = usable(coastal[i]) })
	cuts := forecast.Cuts(*threshold, *entThreshold)
	log.Printf("%d coastal sites", len(sites))

	priors := make([][]exceedance.Prior, len(cuts)) // by cut, then window
	for j, c := range cuts {
		priors[j] = estimatePriors(sites, c, *window, *chooseTo, *minTrain)
		for k, p := range priors[j] {
			fmt.Printf("%-12s %d-day rain: log-count rises %+.3f per sd of tidal range; between sites sd %.3f\n",
				c.Determinand, k+1, p.Mean, p.SD)
		}
	}

	results := make([][]scored, len(sites))
	parallel(len(sites), func(i int) { results[i] = backtest(sites[i], cuts, priors, *window, *minTrain) })
	var all []scored
	for _, r := range results {
		all = append(all, r...)
	}
	if len(all) == 0 {
		log.Fatal("no samples scored")
	}
	report(all, *chooseTo)
}

// usable keeps the samples with rain on every day of the longest window.
func usable(s forecast.Site) []sample {
	var out []sample
	for _, sm := range s.Samples {
		if !sm.EColi.Present && !sm.Enterococci.Present {
			continue
		}
		rain, ok := catchment.AntecedentTotals(s.Rain, sm.Time, s.WindowDays)
		if !ok {
			continue
		}
		r, _ := tide.RelativeRange(s.Point, sm.Time)
		out = append(out, sample{sm, append(rain, r)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].raw.Time.Before(out[j].raw.Time) })
	return out
}

// estimatePriors fits each site freely on the early seasons and returns, for each
// rain window, the mean and spread of the sites' true tide slopes.
func estimatePriors(sites [][]sample, cut forecast.Cut, window, lastSeason, minTrain int) []exceedance.Prior {
	ests := make([][]pooling.Estimate, window)
	var mu sync.Mutex
	parallel(len(sites), func(i int) {
		var obs []exceedance.CovObservation
		uncensored := 0
		for _, s := range sites[i] {
			if s.raw.Time.Year() > lastSeason {
				break
			}
			if o, ok := observe(s, cut); ok {
				obs = append(obs, o)
				if o.Censoring == bwq.Actual {
					uncensored++
				}
			}
		}
		if len(obs) < minTrain || uncensored < 15 {
			return
		}
		for k := 0; k < window; k++ {
			own := make([]exceedance.CovObservation, len(obs))
			for n, o := range obs {
				own[n] = o
				own[n].Covars = []float64{exceedance.RainEffect(o.Covars[k]), o.Covars[window]}
			}
			fit := exceedance.FitRegression(own, 2)
			v := fit.CoefVariances(own)[2]
			if math.IsInf(v, 0) || math.IsNaN(v) || v <= 0 {
				continue
			}
			mu.Lock()
			ests[k] = append(ests[k], pooling.Estimate{Value: fit.Beta[2], Variance: v})
			mu.Unlock()
		}
	})
	out := make([]exceedance.Prior, window)
	for k := range out {
		h, _ := pooling.Pool(ests[k])
		out[k] = exceedance.Prior{Mean: h.Mean, SD: math.Max(math.Sqrt(h.Tau2), 1e-3)}
	}
	return out
}

func observe(s sample, cut forecast.Cut) (exceedance.CovObservation, bool) {
	o, ok := exceedance.ObservationFromCount(cut.Count(s.raw))
	return exceedance.CovObservation{LogValue: o.LogValue, Censoring: o.Censoring, Covars: s.covars}, ok
}

func backtest(samples []sample, cuts []forecast.Cut, priors [][]exceedance.Prior, window, minTrain int) []scored {
	train := make([][]exceedance.CovObservation, len(cuts))
	var out []scored
	settled := 0
	for _, s := range samples {
		exc, det := forecast.EitherExceeded(s.raw, cuts)
		ready := settled > 0
		for j := range cuts {
			ready = ready && len(train[j]) >= minTrain
		}
		if det && ready {
			r := scored{t: s.raw.Time, tide: s.covars[window], exceeded: exc}
			for j, c := range cuts {
				var p [nMethods]float64
				for k := 0; k < window; k++ {
					x := []float64{exceedance.RainEffect(s.covars[k]), s.covars[window]}
					own := make([]exceedance.CovObservation, len(train[j]))
					dry := make([]exceedance.CovObservation, len(train[j])) // without the tide
					for i, o := range train[j] {
						own[i], dry[i] = o, o
						own[i].Covars = []float64{exceedance.RainEffect(o.Covars[k]), o.Covars[window]}
						dry[i].Covars = own[i].Covars[:1]
					}
					shrunk := []exceedance.Prior{{}, priors[j][k]}
					p[1] += exceedance.FitRegression(own, 2).ExceedanceProb(x, c.Threshold)
					p[2] += exceedance.FitRegressionPrior(own, 2, shrunk).ExceedanceProb(x, c.Threshold)
					p[0] += exceedance.FitRegression(dry, 1).ExceedanceProb(x[:1], c.Threshold)
				}
				for m := range p {
					r.either[m] = forecast.EitherProb(r.either[m], p[m]/float64(window))
				}
			}
			out = append(out, r)
		}
		for j, c := range cuts {
			if o, ok := observe(s, c); ok {
				train[j] = append(train[j], o)
			}
		}
		if det {
			settled++
		}
	}
	return out
}

func report(all []scored, chooseTo int) {
	var early, late []scored
	seasons := map[int][]scored{}
	for _, r := range all {
		y := r.t.Year()
		seasons[y] = append(seasons[y], r)
		if y <= chooseTo {
			early = append(early, r)
		} else {
			late = append(late, r)
		}
	}
	for _, g := range []struct {
		name string
		rs   []scored
	}{{fmt.Sprintf("seasons to %d (prior estimated here)", chooseTo), early}, {fmt.Sprintf("seasons after %d (clean test)", chooseTo), late}} {
		if len(g.rs) == 0 {
			continue
		}
		fmt.Printf("\n%s: %d samples, %.1f%% exceeded\n", g.name, len(g.rs), 100*rate(g.rs))
		base, _ := scores(g.rs, 0)
		for m, name := range methods {
			ll, br := scores(g.rs, m)
			fmt.Printf("  %-13s log-loss %.5f  Brier %.5f", name, ll, br)
			if m > 0 {
				lo, hi := interval(g.rs, m)
				fmt.Printf("  change %+.2f%% [95%% interval %+.2f%% to %+.2f%%]", 100*(ll/base-1), 100*lo, 100*hi)
			}
			fmt.Println()
		}
	}

	fmt.Println("\nlog-loss change against rain only, by season")
	var years []int
	for y := range seasons {
		years = append(years, y)
	}
	sort.Ints(years)
	for _, y := range years {
		base, _ := scores(seasons[y], 0)
		fmt.Printf("  %d  n=%5d", y, len(seasons[y]))
		for m := 1; m < nMethods; m++ {
			ll, _ := scores(seasons[y], m)
			fmt.Printf("  %s %+.2f%%", methods[m], 100*(ll/base-1))
		}
		fmt.Println()
	}

	if len(late) == 0 {
		return
	}
	fmt.Println("\nmean forecast and observed rate in the test seasons, by fifth of tidal range")
	sort.Slice(late, func(i, j int) bool { return late[i].tide < late[j].tide })
	for q := 0; q < 5; q++ {
		g := late[q*len(late)/5 : (q+1)*len(late)/5]
		fmt.Printf("  %d  observed %.2f%%", q+1, 100*rate(g))
		for m, name := range methods {
			var p float64
			for _, r := range g {
				p += r.either[m]
			}
			fmt.Printf("  %s %.2f%%", name, 100*p/float64(len(g)))
		}
		fmt.Println()
	}
}

func rate(rs []scored) float64 {
	n := 0
	for _, r := range rs {
		if r.exceeded {
			n++
		}
	}
	return float64(n) / float64(len(rs))
}

func scores(rs []scored, m int) (logLoss, brier float64) {
	for _, r := range rs {
		logLoss += forecast.LogLoss(r.either[m], r.exceeded)
		brier += forecast.Brier(r.either[m], r.exceeded)
	}
	n := float64(len(rs))
	return logLoss / n, brier / n
}

// interval bootstraps the relative log-loss change over whole weeks, because the
// sites sampled in one week share its weather and tides.
func interval(rs []scored, m int) (lo, hi float64) {
	type week struct{ year, week int }
	sums := map[week]*[2]float64{}
	var blocks []*[2]float64
	for _, r := range rs {
		y, w := r.t.ISOWeek()
		b := sums[week{y, w}]
		if b == nil {
			b = new([2]float64)
			sums[week{y, w}] = b
			blocks = append(blocks, b)
		}
		b[0] += forecast.LogLoss(r.either[0], r.exceeded)
		b[1] += forecast.LogLoss(r.either[m], r.exceeded)
	}
	rng := rand.New(rand.NewSource(1))
	draws := make([]float64, 2000)
	for i := range draws {
		var base, with float64
		for range blocks {
			b := blocks[rng.Intn(len(blocks))]
			base, with = base+b[0], with+b[1]
		}
		draws[i] = with/base - 1
	}
	sort.Float64s(draws)
	return draws[len(draws)/40], draws[len(draws)-1-len(draws)/40]
}

// parallel runs f for 0 to n-1 across the available cores.
func parallel(n int, f func(int)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i := 0; i < n; i++ {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			f(i)
		}()
	}
	wg.Wait()
}
