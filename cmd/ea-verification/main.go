// Command ea-verification checks the Environment Agency's pollution risk warnings
// against the samples taken on the same days, at every site, and sets the site forecast
// beside them. vs-ea-prediction is the older comparison at a handful of sites.
//
// Only what the EA had issued before a sample counts, and only its pollution risk
// forecasts: incidents raise the same flag but are not predictions. To compare a
// probability with a yes/no warning, the forecast is allowed as many warnings as the EA
// gave and spends them on its highest probabilities. The site forecast sees rain up to
// the sample, so it is also scored as of 07:30, before the EA's issue, in two ways: with
// only the rain days complete by then, which end at 09:00 GMT the day before, and with
// the gauge's 15-minute readings up to 07:30 ("morning rain", forecast.Site.RainAt).
//
// From 2024, when the archive of weather-model forecasts begins, it also fits and scores
// the forecast's second stage: the morning forecast adjusted for the rain forecast to
// fall before the sample (forecast.RainAhead), and that combined with the EA's predicted
// count (forecast.WithEACount). It prints the weights those use.
//
// The first run fetches the EA's history and the 15-minute rain for every site (about
// twenty minutes); later runs use the cache.
//
//	ea-verification
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"runtime"
	"sort"
	"sync"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/bwq"
	"github.com/umbralcalc/bathing-water-forecaster/internal/exceedance"
	"github.com/umbralcalc/bathing-water-forecaster/internal/forecast"
	"github.com/umbralcalc/bathing-water-forecaster/internal/hydro"
	"github.com/umbralcalc/bathing-water-forecaster/internal/siteload"
	"github.com/umbralcalc/bathing-water-forecaster/internal/weather"
)

// eaCut is the enterococci count per 100 ml at which the EA warns.
const eaCut = 63

// outcome is whether a sample exceeded, with the forecasts of it.
type outcome struct {
	exceeded, known bool
	model           float64 // the site forecast, with rain up to the sample
	early           float64 // the same, trained and forecast with the rain days complete at 07:30
	morning         float64 // the forecast trained as model, with the rain up to 07:30 (RainAt)
	siteRate        float64 // the site's own earlier rate, shrunk
	ahead           float64 // morning adjusted for the rain forecast, weighted on other seasons
	withEA          float64 // morning combined with the rain forecast and the EA's count, likewise
}

// row is one sample on a day with an EA issue.
type row struct {
	point       string
	t           time.Time
	either      outcome // E. coli or enterococci over the project's cuts
	own         outcome // enterococci over the EA's own cut
	covered     bool    // the EA was forecasting this site this season
	warned      bool
	predictedIE *float64
	hasMorning  bool    // the 15-minute readings covered the morning; else morning is from complete rain days
	rainAhead   float64 // rain forecast a day ahead from 07:30 to the sample (mm)
	hasAhead    bool    // the archive of forecasts covers the sample
}

func main() {
	cacheDir := flag.String("cache", "data/raw/sites", "directory of cached site pulls")
	riskDir := flag.String("risk-cache", "data/raw/risk", "directory of cached EA risk predictions")
	refresh := flag.Bool("refresh", false, "fetch the EA risk predictions again")
	subDailyDir := flag.String("subdaily-cache", "data/raw/subdaily", "directory of cached 15-minute rainfall")
	weatherDir := flag.String("weather-cache", "data/raw/weather", "directory of cached rain forecasts")
	dist := flag.Float64("dist", 15, "rain-gauge search radius (km), to find each site's gauge again")
	window := flag.Int("window", 3, "longest rain window (days)")
	threshold := flag.Float64("threshold", 500, "E. coli exceedance cut (count/100ml)")
	entThreshold := flag.Float64("ent-threshold", 200, "enterococci exceedance cut (count/100ml)")
	minTrain := flag.Int("min-train", 30, "minimum prior samples before a site starts scoring")
	from := flag.Int("from", 2021, "first season scored; the forecast's priors used seasons to 2020")
	split := flag.Int("split", 2023, "last season used to set warning cutoffs and weights")
	flag.Parse()

	sites, err := siteload.CachedSites(*cacheDir, *window)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("%d sites: loading EA risk predictions", len(sites))
	issues := make([][]bwq.RiskPrediction, len(sites))
	errs := make([]error, len(sites))
	bw := bwq.New()
	bw15 := hydro.New()
	parallel(len(sites), 3, func(i int) { // the API throttles bursts
		issues[i], errs[i] = siteload.RiskCached(context.Background(), bw, sites[i].Point, *riskDir, *refresh)
	})
	for i, err := range errs {
		if err != nil {
			log.Fatalf("EA risk predictions for %s: %v", sites[i].Point, err)
		}
	}

	log.Print("loading the 15-minute rain before each scored sample")
	noSubDaily := 0
	parallel(len(sites), 3, func(i int) {
		var times []time.Time
		for _, s := range sites[i].Samples {
			if s.Time.Year() >= *from {
				times = append(times, issueTime(s.Time))
			}
		}
		sites[i].SubDaily, errs[i] = siteload.SubDailyCached(context.Background(), bw15, sites[i], times, *dist, *subDailyDir)
		if errs[i] != nil {
			log.Printf("no 15-minute rain for %s: %v", sites[i].Point, errs[i])
		}
	})
	for _, err := range errs {
		if err != nil {
			noSubDaily++
		}
	}
	log.Printf("%d sites without 15-minute rain", noSubDaily)

	wx, err := loadWeather(sites, *weatherDir)
	if err != nil {
		log.Fatal(err)
	}

	log.Print("backtesting the site forecast")
	cuts := forecast.Cuts(*threshold, *entThreshold)
	perSite := make([][]row, len(sites))
	parallel(len(sites), runtime.GOMAXPROCS(0), func(i int) {
		perSite[i] = siteRows(sites[i], issues[i], wx[i], cuts, *minTrain, *from)
	})
	var all []row
	for _, rs := range perSite {
		all = append(all, rs...)
	}
	if len(all) == 0 {
		log.Fatal("no samples matched an EA issue")
	}
	report(all, cuts, *split)
}

// siteRows backtests one site with an expanding window and matches each scored sample to
// what the EA had issued.
func siteRows(site forecast.Site, issues []bwq.RiskPrediction, wx weather.Hourly, cuts []forecast.Cut, minTrain, from int) []row {
	samples := append([]bwq.Sample(nil), site.Samples...)
	sort.Slice(samples, func(i, j int) bool { return samples[i].Time.Before(samples[j].Time) })
	byDay, covered := index(issues)

	at := backtest(site, samples, cuts, minTrain, from, false)
	before := backtest(site, samples, cuts, minTrain, from, true)

	var out []row
	var either, own rate
	for i, s := range samples {
		r := row{point: s.SamplePoint, t: s.Time, covered: covered[s.Time.Year()]}
		r.either.exceeded, r.either.known = forecast.EitherExceeded(s, cuts)
		r.own.exceeded, r.own.known = forecast.Exceeded(s.Enterococci, eaCut)
		r.either.siteRate, r.own.siteRate = either.shrunk(), own.shrunk()
		either.add(r.either)
		own.add(r.own)

		issue, issued := lastBefore(byDay[s.Time.Format(time.DateOnly)], s.Time)
		p, ok := at[i]
		e, okEarly := before[i]
		if !ok || !okEarly || !issued {
			continue
		}
		r.either.model, r.either.early, r.either.morning = p.either, e.either, p.morningEither
		r.own.model, r.own.early, r.own.morning = p.own, e.own, p.morningOwn
		r.hasMorning = p.hasMorning
		r.warned, r.predictedIE = issue.Warning(), issue.PredictedIE
		if !s.Time.Before(siteload.WeatherFrom) {
			r.rainAhead, r.hasAhead = wx.Total(forecast.Instant(issueTime(s.Time)), forecast.Instant(s.Time))
		}
		out = append(out, r)
	}
	return out
}

// rate is a site's running exceedance record.
type rate struct{ exceeded, n float64 }

func (r *rate) add(o outcome) {
	if o.known {
		r.n++
		if o.exceeded {
			r.exceeded++
		}
	}
}

// shrunk pulls the rate towards 5%, as if ten more samples had been taken.
func (r rate) shrunk() float64 { return (r.exceeded + 0.5) / (r.n + 10) }

// index groups issues by the day they apply to, and finds the seasons in which the EA
// was forecasting the site. A season counts even if no warning was ever given in it:
// leaving those out would hide exceedances the EA missed.
func index(issues []bwq.RiskPrediction) (byDay map[string][]bwq.RiskPrediction, covered map[int]bool) {
	byDay, covered = map[string][]bwq.RiskPrediction{}, map[int]bool{}
	for _, p := range issues {
		if p.Date.IsZero() || p.PublishedAt.IsZero() {
			continue
		}
		day := p.Date.Format(time.DateOnly)
		byDay[day] = append(byDay[day], p)
		if p.Forecast() {
			covered[p.Date.Year()] = true
		}
	}
	return byDay, covered
}

// lastBefore is the latest issue published by t. Both are clock times.
func lastBefore(issues []bwq.RiskPrediction, t time.Time) (last bwq.RiskPrediction, ok bool) {
	for _, p := range issues {
		if !p.PublishedAt.After(t) && (!ok || p.PublishedAt.After(last.PublishedAt)) {
			last, ok = p, true
		}
	}
	return last, ok
}

// loadWeather reads the rain forecast a day ahead at each site's grid cell, for the
// sites with samples since the archive began. Sites in one cell share a fetch.
func loadWeather(sites []forecast.Site, cacheDir string) ([]weather.Hourly, error) {
	type cell struct{ lat, long float64 }
	last := map[cell]time.Time{}
	of := make([]cell, len(sites))
	for i, s := range sites {
		lat, long := weather.Cell(s.Lat, s.Long)
		of[i] = cell{lat, long}
		for _, smp := range s.Samples {
			if t := smp.Time.AddDate(0, 0, 1); !smp.Time.Before(siteload.WeatherFrom) && t.After(last[of[i]]) {
				last[of[i]] = t
			}
		}
	}
	var cells []cell
	for c := range last {
		cells = append(cells, c)
	}
	log.Printf("loading the rain forecast at %d grid cells", len(cells))
	got := make([]weather.Hourly, len(cells))
	errs := make([]error, len(cells))
	wc := weather.New()
	parallel(len(cells), 3, func(i int) {
		c := cells[i]
		got[i], errs[i] = siteload.WeatherCached(context.Background(), wc, c.lat, c.long, last[c], cacheDir)
	})
	byCell := map[cell]weather.Hourly{}
	for i, c := range cells {
		if errs[i] != nil {
			return nil, fmt.Errorf("rain forecast at %v: %w", c, errs[i])
		}
		byCell[c] = got[i]
	}
	out := make([]weather.Hourly, len(sites))
	for i := range sites {
		out[i] = byCell[of[i]]
	}
	return out, nil
}

// issueTime is 07:30 on the day of a sample, before the EA issues at about 08:40.
func issueTime(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 7, 30, 0, 0, t.Location())
}

// forecasts are one sample's: the chance of either bacterium over its cut, and of
// enterococci over the EA's, then both again from the rain up to issueTime where the
// 15-minute readings cover it.
type forecasts struct {
	either, own               float64
	morningEither, morningOwn float64
	hasMorning                bool
}

// backtest forecasts each sample from season from onwards using earlier samples only.
// With early, the rain is the rain days complete at issueTime, in training as well.
func backtest(site forecast.Site, samples []bwq.Sample, cuts []forecast.Cut, minTrain, from int, early bool) map[int]forecasts {
	out := map[int]forecasts{}
	train := make([][]exceedance.CovObservation, len(cuts))
	for i, s := range samples {
		x, ok := site.Covariates(s.Time)
		if !ok {
			continue
		}
		if early {
			t := s.Time
			before, ok := site.Covariates(time.Date(t.Year(), t.Month(), t.Day(), 7, 30, 0, 0, t.Location()))
			if !ok {
				continue
			}
			copy(x, before[:site.WindowDays]) // the rain comes first; the rest is fixed by the calendar
		}
		obs := make([]exceedance.CovObservation, len(cuts))
		for j, c := range cuts {
			o, present := exceedance.ObservationFromCount(c.Count(s))
			obs[j] = exceedance.CovObservation{LogValue: o.LogValue, Censoring: o.Censoring, Covars: x}
			ok = ok && present
		}
		if !ok {
			continue
		}
		if s.Time.Year() >= from && len(train[0]) >= minTrain {
			// Without 15-minute readings the morning forecast uses the rain days
			// complete at issueTime, as a forecast made then would have to.
			morning, hasMorning := site.WithRainAt([][]float64{x}, issueTime(s.Time))
			if !hasMorning {
				// Samples without these rain days are left out: the early backtest
				// has no forecast for them.
				if stale, ok := site.Covariates(issueTime(s.Time)); ok {
					morning = [][]float64{append(append([]float64(nil), stale[:site.WindowDays]...), x[site.WindowDays:]...)}
				}
			}
			f := forecasts{hasMorning: hasMorning}
			for j, c := range cuts {
				fit := site.Fit(train[j], c)
				f.either = forecast.EitherProb(f.either, fit.ExceedanceProb(x, c.Threshold))
				f.morningEither = forecast.EitherProb(f.morningEither, fit.ExceedanceProb(morning[0], c.Threshold))
				if c.Determinand == forecast.Enterococci {
					f.own = fit.ExceedanceProb(x, eaCut)
					f.morningOwn = fit.ExceedanceProb(morning[0], eaCut)
				}
			}
			out[i] = f
		}
		for j := range cuts {
			train[j] = append(train[j], obs[j])
		}
	}
	return out
}

// parallel runs f for 0 to n-1, at most width at a time.
func parallel(n, width int, f func(int)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, width)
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

func report(all []row, cuts []forecast.Cut, split int) {
	either := func(r row) outcome { return r.either }
	own := func(r row) outcome { return r.own }
	covered := filter(all, func(r row) bool { return r.covered && r.either.known })
	uncovered := filter(all, func(r row) bool { return !r.covered && r.either.known })

	fs := []feature{model, early, morning, siteRate}
	fmt.Printf("\nEA-forecast sites, E. coli over %.0f or enterococci over %.0f\n", cuts[0].Threshold, cuts[1].Threshold)
	verify(covered, either, fs...)
	fmt.Printf("\nEA-forecast sites, enterococci over %d, where the EA warns\n", eaCut)
	verify(filter(all, func(r row) bool { return r.covered && r.own.known }), own, fs...)

	withMorning := len(filter(covered, func(r row) bool { return r.hasMorning }))
	fmt.Printf("\n15-minute rain covered the morning of %d of the %d samples (%.0f%%); the rest use the rain days complete at 07:30\n",
		withMorning, len(covered), 100*float64(withMorning)/float64(len(covered)))

	fmt.Println("\nBy season, either bacterium: share of exceedances warned of")
	for _, y := range seasons(covered) {
		rs := filter(covered, func(r row) bool { return r.t.Year() == y })
		c := count(rs, either)
		fmt.Printf("  %d  %5d samples  %4d exceeded  %4d warnings  EA %3.0f%%  forecast %3.0f%%  complete days at 07:30 %3.0f%%  morning rain %3.0f%%  right when warned %3.0f%%\n",
			y, c.n, c.exceeded, c.warned, 100*c.hitRate(), 100*caught(rs, either, model), 100*caught(rs, either, early), 100*caught(rs, either, morning), 100*c.precision())
	}

	fmt.Printf("\nDoes the forecast add to the warning? Weights from seasons to %d, scored after\n", split)
	train := filter(covered, func(r row) bool { return r.t.Year() <= split })
	test := filter(covered, func(r row) bool { return r.t.Year() > split })
	flagOnly := []feature{siteRate, warning}
	combine(train, test, flagOnly, []feature{siteRate, warning, model})
	combine(train, test, flagOnly, []feature{siteRate, warning, early})
	combine(train, test, flagOnly, []feature{siteRate, warning, morning})

	published := filter(covered, func(r row) bool { return r.predictedIE != nil && *r.predictedIE > 0 })
	if ys := seasons(published); len(ys) > 1 {
		fmt.Printf("\nAgainst the EA's predicted count: %d samples, %d exceeded, seasons %d to %d\n",
			len(published), count(published, either).exceeded, ys[0], ys[len(ys)-1])
		fmt.Printf("  ranking of samples (AUC): EA count %.3f, forecast %.3f, complete days at 07:30 %.3f, morning rain %.3f, site's rate %.3f\n",
			auc(published, either, predicted), auc(published, either, model), auc(published, either, early), auc(published, either, morning), auc(published, either, siteRate))
		fmt.Println("  weights from the other seasons, scored on each in turn:")
		countOnly := []feature{siteRate, predicted}
		leaveSeasonOut(published, countOnly, []feature{siteRate, predicted, model})
		leaveSeasonOut(published, countOnly, []feature{siteRate, predicted, early})
		leaveSeasonOut(published, countOnly, []feature{siteRate, predicted, morning})
	}

	reportAhead(all, either, own)

	fmt.Printf("\nSites without an EA forecast: cutoff set on seasons to %d, applied after\n", split)
	train = filter(uncovered, func(r row) bool { return r.t.Year() <= split })
	test = filter(uncovered, func(r row) bool { return r.t.Year() > split })
	clean := func(r row) bool { return r.either.siteRate < 0.1 }
	for _, g := range []struct {
		name string
		keep func(row) bool
	}{{"all", func(row) bool { return true }}, {"past rate under 10%", clean}, {"past rate 10% or more", func(r row) bool { return !clean(r) }}} {
		warnAbove(g.name, filter(train, g.keep), filter(test, g.keep))
	}
}
