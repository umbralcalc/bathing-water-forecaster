// Command covariate-backtest measures what the time of year and the tide add to
// the rain in the site forecast, by running the expanding-window backtest with and
// without them on identical samples. Coastal and inland sites are reported separately.
//
// Their effects are held towards a typical site's by priors, estimated from seasons up
// to -choose-to only, so the later seasons are a clean test and are reported apart. The
// tidal range is also tried with its slope fitted freely at each site, and the tide level
// also as a forecast must use it when the hour of the sample is unknown: averaged over
// the usual sampling hours.
//
//	covariate-backtest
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

// Columns after the rain windows.
const (
	colSin = iota
	colCos
	colRange
	colLevel
	nShared
)

// method is one version of the model: the shared columns it uses, and whether their
// slopes are left to each site's own data. With anyHour it is the previous method's fit,
// forecasting without the hour of the sample.
type method struct {
	name    string
	cols    []int
	free    bool
	anyHour bool
}

var methods = [nMethods]method{
	{name: "rain only"},
	{name: "range, free", cols: []int{colRange}, free: true},
	{name: "range", cols: []int{colRange}},
	{name: "season", cols: []int{colSin, colCos}},
	{name: "season+range", cols: []int{colSin, colCos, colRange}},
	{name: "+level", cols: []int{colSin, colCos, colRange, colLevel}},
	{name: "+level, any hour", cols: []int{colSin, colCos, colRange, colLevel}, anyHour: true},
}

const (
	nMethods  = 7
	withRange = 4 // the method that the tide level is added to
)

// covars picks a method's covariates for one rain window: the levelled rain, then its
// shared columns.
func (m method) covars(all []float64, window, windows int) []float64 {
	x := make([]float64, 0, 1+len(m.cols))
	x = append(x, exceedance.RainEffect(all[window]))
	for _, c := range m.cols {
		x = append(x, all[windows+c])
	}
	return x
}

// scored is one sample's outcome and forecasts, by method.
type scored struct {
	t        time.Time
	tide     float64
	either   [nMethods]float64
	exceeded bool
}

// sample is one usable sample: covariates (rain windows, then the shared columns) and counts.
type sample struct {
	raw    bwq.Sample
	covars []float64
	levels []float64 // the tide level at each usual sampling hour that day
}

func main() {
	cacheDir := flag.String("cache", "data/raw/sites", "directory of cached site pulls")
	window := flag.Int("window", 3, "longest rain window (days)")
	threshold := flag.Float64("threshold", 500, "E. coli exceedance cut (count/100ml)")
	entThreshold := flag.Float64("ent-threshold", 200, "enterococci exceedance cut (count/100ml)")
	minTrain := flag.Int("min-train", 30, "minimum prior samples before a site starts scoring")
	chooseTo := flag.Int("choose-to", 2020, "last season used to estimate the prior")
	limit := flag.Int("limit", 0, "use only this many sites, spread over the country (0 = all)")
	flag.Parse()

	cached, err := siteload.CachedSites(*cacheDir, *window)
	if err != nil {
		log.Fatal(err)
	}
	if *limit > 0 && *limit < len(cached) {
		thin := make([]forecast.Site, *limit)
		for i := range thin {
			thin[i] = cached[i*len(cached) / *limit]
		}
		cached = thin
	}
	sites := make([][]sample, len(cached))
	parallel(len(cached), func(i int) { sites[i] = usable(cached[i]) })
	cuts := forecast.Cuts(*threshold, *entThreshold)
	log.Printf("%d sites", len(sites))

	// The priors come from the coast, where nearly all the sites are. Inland sites use
	// those on the season.
	var coastal [][]sample
	for i, s := range cached {
		if _, ok := tide.At(s.Point); ok {
			coastal = append(coastal, sites[i])
		}
	}
	priors := make([][nMethods][][]exceedance.Prior, len(cuts)) // by cut, method, window and covariate
	for j, c := range cuts {
		for m, v := range methods {
			priors[j][m] = make([][]exceedance.Prior, *window)
			if v.free || v.anyHour || len(v.cols) == 0 {
				continue
			}
			priors[j][m] = estimatePriors(coastal, c, v, *window, *chooseTo, *minTrain)
			for k, ps := range priors[j][m] {
				fmt.Printf("%-12s %-12s %d-day rain:", c.Determinand, v.name, k+1)
				for _, p := range ps[1:] {
					fmt.Printf("  %+.3f (between sites sd %.3f)", p.Mean, p.SD)
				}
				fmt.Println()
			}
		}
	}

	results := make([][]scored, len(sites))
	parallel(len(sites), func(i int) { results[i] = backtest(sites[i], cuts, priors, *window, *minTrain) })
	var coast, inland []scored
	for i, r := range results {
		if _, ok := tide.At(cached[i].Point); ok {
			coast = append(coast, r...)
		} else {
			inland = append(inland, r...)
		}
	}
	if len(coast)+len(inland) == 0 {
		log.Fatal("no samples scored")
	}
	report("coastal", coast, *chooseTo)
	report("inland", inland, *chooseTo)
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
		all, _ := s.Covariates(sm.Time)
		shared := make([]float64, nShared) // the tide is 0 inland, so ignored there
		copy(shared, all[s.WindowDays:])
		out = append(out, sample{sm, append(rain, shared...), forecast.TideLevels(s.Point, sm.Time)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].raw.Time.Before(out[j].raw.Time) })
	return out
}

// estimatePriors fits each site freely on the early seasons and returns, for each rain
// window, the mean and spread of the sites' true effects. The rain is left without a prior.
func estimatePriors(sites [][]sample, cut forecast.Cut, m method, window, lastSeason, minTrain int) [][]exceedance.Prior {
	nCov := 1 + len(m.cols)
	ests := make([][][]pooling.Estimate, window)
	for k := range ests {
		ests[k] = make([][]pooling.Estimate, nCov)
	}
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
		if len(obs) < 2*minTrain || uncensored < 25 {
			return
		}
		for k := range ests {
			own := m.train(obs, k, window)
			fit := exceedance.FitRegression(own, nCov)
			vars := fit.CoefVariances(own)
			mu.Lock()
			for q := 1; q < nCov; q++ {
				if v := vars[q+1]; v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v) {
					ests[k][q] = append(ests[k][q], pooling.Estimate{Value: fit.Beta[q+1], Variance: v})
				}
			}
			mu.Unlock()
		}
	})
	out := make([][]exceedance.Prior, window)
	for k := range out {
		out[k] = make([]exceedance.Prior, nCov)
		for q := 1; q < nCov; q++ {
			h, _ := pooling.Pool(ests[k][q])
			out[k][q] = exceedance.Prior{Mean: h.Mean, SD: math.Max(math.Sqrt(h.Tau2), 0.02)}
		}
	}
	return out
}

// train swaps each observation's covariates for the method's own.
func (m method) train(obs []exceedance.CovObservation, window, windows int) []exceedance.CovObservation {
	own := make([]exceedance.CovObservation, len(obs))
	for i, o := range obs {
		own[i] = o
		own[i].Covars = m.covars(o.Covars, window, windows)
	}
	return own
}

func observe(s sample, cut forecast.Cut) (exceedance.CovObservation, bool) {
	o, ok := exceedance.ObservationFromCount(cut.Count(s.raw))
	return exceedance.CovObservation{LogValue: o.LogValue, Censoring: o.Censoring, Covars: s.covars}, ok
}

func backtest(samples []sample, cuts []forecast.Cut, priors [][nMethods][][]exceedance.Prior, window, minTrain int) []scored {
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
			r := scored{t: s.raw.Time, tide: s.covars[window+colRange], exceeded: exc}
			for j, c := range cuts {
				var p [nMethods]float64
				fits := make([]exceedance.Regression, window)
				for m, v := range methods {
					for k := range fits {
						x := v.covars(s.covars, k, window)
						if v.anyHour {
							p[m] += overHours(fits[k], x, s.levels, c.Threshold)
							continue
						}
						fits[k] = exceedance.FitRegressionPrior(v.train(train[j], k, window), 1+len(v.cols), priors[j][m][k])
						p[m] += fits[k].ExceedanceProb(x, c.Threshold)
					}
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

// overHours averages a forecast over the tide levels the sample may be taken at. The
// level is the last covariate. Inland there are none and the forecast stands.
func overHours(fit exceedance.Regression, x, levels []float64, threshold float64) float64 {
	if len(levels) == 0 {
		return fit.ExceedanceProb(x, threshold)
	}
	var sum float64
	for _, level := range levels {
		x[len(x)-1] = level
		sum += fit.ExceedanceProb(x, threshold)
	}
	return sum / float64(len(levels))
}

func report(where string, all []scored, chooseTo int) {
	if len(all) == 0 {
		return
	}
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
		fmt.Printf("\n%s, %s: %d samples, %.1f%% exceeded\n", where, g.name, len(g.rs), 100*rate(g.rs))
		base, _ := scores(g.rs, 0)
		for m, v := range methods {
			ll, br := scores(g.rs, m)
			fmt.Printf("  %-16s log-loss %.5f  Brier %.5f", v.name, ll, br)
			if m > 0 {
				lo, hi := interval(g.rs, 0, m)
				fmt.Printf("  change %+.2f%% [95%% interval %+.2f%% to %+.2f%%]", 100*(ll/base-1), 100*lo, 100*hi)
			}
			if m > withRange {
				without, _ := scores(g.rs, withRange)
				lo, hi := interval(g.rs, withRange, m)
				fmt.Printf("  on %s %+.2f%% [%+.2f%% to %+.2f%%]", methods[withRange].name, 100*(ll/without-1), 100*lo, 100*hi)
			}
			fmt.Println()
		}
	}

	fmt.Printf("\n%s: log-loss change against rain only, by season\n", where)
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
			fmt.Printf("  %s %+.2f%%", methods[m].name, 100*(ll/base-1))
		}
		fmt.Println()
	}

	if len(late) == 0 || where == "inland" {
		return
	}
	fmt.Println("\nmean forecast and observed rate in the test seasons, by fifth of tidal range")
	sort.Slice(late, func(i, j int) bool { return late[i].tide < late[j].tide })
	for q := 0; q < 5; q++ {
		g := late[q*len(late)/5 : (q+1)*len(late)/5]
		fmt.Printf("  %d  observed %.2f%%", q+1, 100*rate(g))
		for m, v := range methods {
			var p float64
			for _, r := range g {
				p += r.either[m]
			}
			fmt.Printf("  %s %.2f%%", v.name, 100*p/float64(len(g)))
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

// interval bootstraps the relative log-loss change from base to m over whole weeks, because the
// sites sampled in one week share its weather and tides.
func interval(rs []scored, base, m int) (lo, hi float64) {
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
		b[0] += forecast.LogLoss(r.either[base], r.exceeded)
		b[1] += forecast.LogLoss(r.either[m], r.exceeded)
	}
	rng := rand.New(rand.NewSource(1))
	draws := make([]float64, 2000)
	for i := range draws {
		var without, with float64
		for range blocks {
			b := blocks[rng.Intn(len(blocks))]
			without, with = without+b[0], with+b[1]
		}
		draws[i] = with/without - 1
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
