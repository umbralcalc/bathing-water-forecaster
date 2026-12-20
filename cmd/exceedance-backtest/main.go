// Command exceedance-backtest runs an expanding-window, no-leakage backtest of
// the exceedance model (rain, season and tide) — the chance that E. coli or enterococci
// exceed their cuts — and scores it against the two baselines
// that set the bar: a per-site seasonal base rate, and the naive "did it
// rain recently" rule.
//
//	exceedance-backtest -points 04700,04600,03600 -window 3 -threshold 500
//	exceedance-backtest -all -limit 50
//	exceedance-backtest -cache data/raw/sites
//
// For each sample in time order, the model is refitted on that site's strictly
// earlier samples (the expanding window), the antecedent rainfall up to the
// sample is used as the covariate, and the committed probability is scored
// against the sample's own censoring-resolved outcome. The same eligible samples
// score every method, so the comparison is apples-to-apples. The model averages
// rain windows of 1 to -window days; each window is also scored on its own, as is
// each bacterium. Each bacterium's chance of exceeding every one of forecast.Levels is
// scored too, against how often the site's earlier samples did.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/bwq"
	"github.com/umbralcalc/bathing-water-forecaster/internal/exceedance"
	"github.com/umbralcalc/bathing-water-forecaster/internal/forecast"
	"github.com/umbralcalc/bathing-water-forecaster/internal/hydro"
	"github.com/umbralcalc/bathing-water-forecaster/internal/siteload"
)

// row is one sample reduced to what the backtest needs.
type row struct {
	t           time.Time
	counts      []count   // one per cut
	covars      []float64 // forecast.Site.Covariates: rain over 1..WindowDays days first
	rainOK      bool
	exceeded    bool // either determinand
	determinate bool
}

// count is one determinand's reading in a sample.
type count struct {
	raw                   bwq.Count
	obs                   exceedance.Observation
	present               bool
	exceeded, determinate bool
}

func main() {
	pointsCSV := flag.String("points", "04700,04600,04800,03600,10500", "comma-separated sampling points (ignored when -all)")
	all := flag.Bool("all", false, "backtest every designated England site")
	limit := flag.Int("limit", 0, "cap sites when -all (0 = no cap)")
	dist := flag.Float64("dist", 15, "rain-gauge search radius (km)")
	window := flag.Int("window", 3, "longest rain window (days); the forecast averages windows of 1 to this many days")
	threshold := flag.Float64("threshold", 500, "E. coli exceedance cut (count/100ml)")
	entThreshold := flag.Float64("ent-threshold", 200, "enterococci exceedance cut (count/100ml)")
	cacheDir := flag.String("cache", "", "read every site from this directory of cached pulls (data/raw/sites) instead of the network")
	minTrain := flag.Int("min-train", 30, "minimum prior samples before a site starts scoring")
	wetCut := flag.Float64("wet-cut", 5, "antecedent mm dividing the rain rule's wet/dry buckets")
	flag.Parse()
	if *window < 1 {
		log.Fatal("-window must be at least 1")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
	defer cancel()

	bw := bwq.New()
	hy := hydro.New()

	var targets []bwq.SamplingPoint
	var cached []forecast.Site
	var err error
	if *cacheDir != "" {
		cached, err = siteload.CachedSites(*cacheDir, *window)
		targets = make([]bwq.SamplingPoint, len(cached))
	} else {
		targets, err = resolveTargets(ctx, bw, *all, *limit, *pointsCSV)
	}
	if err != nil {
		log.Fatalf("resolve targets: %v", err)
	}
	log.Printf("backtesting %d site(s)", len(targets))
	cuts := forecast.Cuts(*threshold, *entThreshold)

	// Sites are loaded one at a time, to go easy on the API, and scored in parallel.
	scores := make([]siteScores, len(targets))
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for i, tgt := range targets {
		var site forecast.Site
		if cached != nil {
			site = cached[i]
		} else if site, err = siteload.Load(ctx, bw, hy, tgt.Notation, tgt.Lat, tgt.Long, tgt.Name, *dist, *window); err != nil {
			log.Printf("skip %s: %v", tgt.Notation, err)
			continue
		}
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			scores[i] = backtestSite(site, cuts, *minTrain, *wetCut)
			if n := len(scores[i].model); n > 0 {
				log.Printf("  %-26s scored %d samples", trunc(site.Name, 26), n)
			}
		}()
	}
	wg.Wait()

	pooled := newScores(*window, len(cuts))
	nSites := 0
	for _, s := range scores {
		if len(s.model) == 0 {
			continue
		}
		nSites++
		pooled.model = append(pooled.model, s.model...)
		pooled.base = append(pooled.base, s.base...)
		pooled.rain = append(pooled.rain, s.rain...)
		pooled.levels = append(pooled.levels, s.levels...)
		pooled.levelBase = append(pooled.levelBase, s.levelBase...)
		for k := range pooled.windows {
			pooled.windows[k] = append(pooled.windows[k], s.windows[k]...)
		}
		for j := range cuts {
			pooled.single[j] = append(pooled.single[j], s.single[j]...)
			pooled.own[j] = append(pooled.own[j], s.own[j]...)
		}
	}
	if nSites == 0 {
		log.Fatal("no samples scored — try more sites or a lower -min-train")
	}
	report(cuts, nSites, pooled)
}

// siteScores holds the per-sample resolutions of every method over the identical
// set of eligible samples.
type siteScores struct {
	model, base, rain []forecast.Resolution
	windows           [][]forecast.Resolution // each rain window on its own
	single            [][]forecast.Resolution // each determinand's forecast, against the same outcome
	own               [][]forecast.Resolution // each determinand's forecast, against its own outcome
	levels, levelBase []forecast.LevelResult  // the model and the site's earlier rate, at each level
}

func newScores(windows, cuts int) siteScores {
	return siteScores{
		windows: make([][]forecast.Resolution, windows),
		single:  make([][]forecast.Resolution, cuts),
		own:     make([][]forecast.Resolution, cuts),
	}
}

// backtestSite runs the expanding-window backtest for one site, returning the
// per-sample resolutions for the model, its single-window members and the two
// baselines.
func backtestSite(site forecast.Site, cuts []forecast.Cut, minTrain int, wetCut float64) siteScores {
	out := newScores(site.WindowDays, len(cuts))
	ruleCol := min(2, site.WindowDays) - 1 // the rain rule reads the 2-day total
	// Reduce samples to time-ordered rows with covariate and outcome.
	rows := make([]row, 0, len(site.Samples))
	for _, s := range site.Samples {
		counts := make([]count, len(cuts))
		for j, c := range cuts {
			counts[j].raw = c.Count(s)
			counts[j].obs, counts[j].present = exceedance.ObservationFromCount(c.Count(s))
			counts[j].exceeded, counts[j].determinate = forecast.Exceeded(c.Count(s), c.Threshold)
		}
		covars, rainOK := site.Covariates(s.Time)
		exc, det := forecast.EitherExceeded(s, cuts)
		rows = append(rows, row{
			t: s.Time, counts: counts,
			covars: covars, rainOK: rainOK,
			exceeded: exc, determinate: det,
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].t.Before(rows[j].t) })

	train := make([][]exceedance.CovObservation, len(cuts))
	var detN, detExc, wetN, wetExc, dryN, dryExc int
	past := make([][]tally, len(cuts)) // by cut and level
	for j := range past {
		past[j] = make([]tally, len(forecast.Levels))
	}

	for _, cur := range rows {
		// Evaluate the target using only priors, before folding it in.
		if cur.rainOK && cur.determinate && smallest(train) >= minTrain && detN > 0 {
			var pModel float64
			pWindow := make([]float64, site.WindowDays)
			for j, c := range cuts {
				fit := site.Fit(train[j], c)
				p := fit.ExceedanceProb(cur.covars, c.Threshold)
				pModel = forecast.EitherProb(pModel, p)
				for k, r := range fit {
					own := append([]float64{exceedance.RainEffect(cur.covars[k])}, cur.covars[site.WindowDays:]...)
					pWindow[k] = forecast.EitherProb(pWindow[k], r.ExceedanceProb(own, c.Threshold))
				}
				out.levels = append(out.levels, forecast.SettleLevels(c.Determinand, forecast.LevelProbs(fit, cur.covars), cur.counts[j].raw)...)
				out.levelBase = append(out.levelBase, forecast.SettleLevels(c.Determinand, pastRates(past[j]), cur.counts[j].raw)...)
				out.single[j] = append(out.single[j], resolution(p, cur.exceeded))
				if cur.counts[j].determinate {
					out.own[j] = append(out.own[j], resolution(p, cur.counts[j].exceeded))
				}
			}
			pBase := float64(detExc) / float64(detN)
			pRain := rainRuleProb(cur.covars[ruleCol], wetCut, wetN, wetExc, dryN, dryExc, pBase)

			out.model = append(out.model, resolution(pModel, cur.exceeded))
			out.base = append(out.base, resolution(pBase, cur.exceeded))
			out.rain = append(out.rain, resolution(pRain, cur.exceeded))
			for k, p := range pWindow {
				out.windows[k] = append(out.windows[k], resolution(p, cur.exceeded))
			}
		}

		// Fold the sample into the priors for subsequent targets.
		if cur.rainOK {
			for j, c := range cur.counts {
				if c.present {
					train[j] = append(train[j], exceedance.CovObservation{
						LogValue: c.obs.LogValue, Censoring: c.obs.Censoring, Covars: cur.covars,
					})
				}
				for l, level := range forecast.Levels {
					if exc, ok := forecast.Exceeded(c.raw, level); ok {
						past[j][l].add(exc)
					}
				}
			}
		}
		if cur.rainOK && cur.determinate {
			detN++
			if cur.exceeded {
				detExc++
			}
			if cur.covars[ruleCol] >= wetCut {
				wetN++
				if cur.exceeded {
					wetExc++
				}
			} else {
				dryN++
				if cur.exceeded {
					dryExc++
				}
			}
		}
	}
	return out
}

// tally counts a site's earlier samples and how many of them exceeded a level.
type tally struct{ n, exceeded int }

func (t *tally) add(exceeded bool) {
	t.n++
	if exceeded {
		t.exceeded++
	}
}

// pastRates is the baseline for the levels: how often the site's earlier samples
// exceeded each one. Half a sample is added either way, because many sites have never
// exceeded the highest levels and a forecast of exactly zero would score absurdly badly
// the first time one did.
func pastRates(past []tally) []forecast.LevelProb {
	out := make([]forecast.LevelProb, len(past))
	for i, t := range past {
		out[i] = forecast.LevelProb{Level: forecast.Levels[i], PExceed: (float64(t.exceeded) + 0.5) / (float64(t.n) + 1)}
	}
	return out
}

// smallest is the size of the smallest training set.
func smallest(train [][]exceedance.CovObservation) int {
	n := len(train[0])
	for _, t := range train[1:] {
		n = min(n, len(t))
	}
	return n
}

// rainRuleProb is the "did it rain" heuristic as a probability: the prior
// exceedance rate in the target's wet/dry bucket, falling back to the overall
// base rate when that bucket has no prior samples.
func rainRuleProb(rain, wetCut float64, wetN, wetExc, dryN, dryExc int, fallback float64) float64 {
	if rain >= wetCut {
		if wetN == 0 {
			return fallback
		}
		return float64(wetExc) / float64(wetN)
	}
	if dryN == 0 {
		return fallback
	}
	return float64(dryExc) / float64(dryN)
}

func resolution(p float64, exceeded bool) forecast.Resolution {
	return forecast.Resolution{
		Prediction: forecast.Prediction{PExceed: p},
		Exceeded:   exceeded,
		Brier:      forecast.Brier(p, exceeded),
		LogLoss:    forecast.LogLoss(p, exceeded),
	}
}

func report(cuts []forecast.Cut, nSites int, s siteScores) {
	sm := forecast.Aggregate(s.model)
	sb := forecast.Aggregate(s.base)
	sr := forecast.Aggregate(s.rain)

	fmt.Printf("\nExpanding-window backtest — %d sites, %d samples, %.1f%% exceeded E.coli %.0f or enterococci %.0f\n",
		nSites, sm.N, 100*sm.BaseRate, cuts[0].Threshold, cuts[1].Threshold)
	fmt.Printf("\n  %-16s %8s %9s\n", "method", "Brier", "logloss")
	fmt.Printf("  %-16s %8.4f %9.4f\n", "model", sm.MeanBrier, sm.MeanLogLoss)
	for k, rs := range s.windows {
		sw := forecast.Aggregate(rs)
		fmt.Printf("  %-16s %8.4f %9.4f\n", fmt.Sprintf("%d-day only", k+1), sw.MeanBrier, sw.MeanLogLoss)
	}
	for j, c := range cuts {
		sj := forecast.Aggregate(s.single[j])
		fmt.Printf("  %-16s %8.4f %9.4f\n", c.Determinand+" only", sj.MeanBrier, sj.MeanLogLoss)
	}
	fmt.Printf("  %-16s %8.4f %9.4f\n", "base-rate", sb.MeanBrier, sb.MeanLogLoss)
	fmt.Printf("  %-16s %8.4f %9.4f\n", "rain-rule", sr.MeanBrier, sr.MeanLogLoss)

	fmt.Println("\n  Each bacterium's forecast against its own exceedances:")
	for j, c := range cuts {
		so := forecast.Aggregate(s.own[j])
		fmt.Printf("  %-16s %8.4f %9.4f  (n=%d, %.1f%% exceeded)\n", c.Determinand, so.MeanBrier, so.MeanLogLoss, so.N, 100*so.BaseRate)
	}

	fmt.Println("\n  Each bacterium's chance of a count above each level, against the site's earlier rate:")
	fmt.Printf("  %-12s %6s %9s %9s %9s %9s %8s %9s\n", "", "level", "forecast", "observed", "logloss", "site rate", "Brier", "site rate")
	base := forecast.ScoreLevels(s.levelBase) // the same samples and levels, in the same order
	for i, l := range forecast.ScoreLevels(s.levels) {
		fmt.Printf("  %-12s %6s %8.1f%% %8.1f%% %9.4f %9.4f %8.4f %9.4f\n", l.Determinand, fmt.Sprintf(">%.0f", l.Level),
			100*l.MeanForecast, 100*l.Empirical, l.MeanLogLoss, base[i].MeanLogLoss, l.MeanBrier, base[i].MeanBrier)
	}

	fmt.Printf("\n  Brier skill of model vs base-rate: %+.3f\n", skill(sm.MeanBrier, sb.MeanBrier))
	fmt.Printf("  Brier skill of model vs rain-rule: %+.3f\n", skill(sm.MeanBrier, sr.MeanBrier))

	fmt.Println("\n  Model reliability (forecast band → empirical exceedance rate):")
	for _, b := range sm.ReliabilityBins {
		if b.N == 0 {
			continue
		}
		fmt.Printf("    %3.0f–%3.0f%%  mean %4.1f%%  →  %4.1f%%  (n=%d)\n",
			100*b.Lo, 100*b.Hi, 100*b.MeanP, 100*b.Empirical, b.N)
	}
}

// skill is the Brier skill score of a forecast against a reference: 1 means
// perfect, 0 means no better than the reference, negative means worse.
func skill(brier, ref float64) float64 {
	if ref == 0 {
		return 0
	}
	return 1 - brier/ref
}

func resolveTargets(ctx context.Context, bw *bwq.Client, all bool, limit int, pointsCSV string) ([]bwq.SamplingPoint, error) {
	if all {
		sites, err := bw.DesignatedSites(ctx)
		if err != nil {
			return nil, err
		}
		if limit > 0 && limit < len(sites) {
			sites = sites[:limit]
		}
		return sites, nil
	}
	var out []bwq.SamplingPoint
	for _, p := range strings.Split(pointsCSV, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, bwq.SamplingPoint{Notation: p})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no -points given and -all not set")
	}
	return out, nil
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
