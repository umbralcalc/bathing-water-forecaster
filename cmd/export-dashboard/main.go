// Command export-dashboard fits the averaged rain+season model for a set of sites and
// writes their coefficients, locations, and recent resolved samples as
// JSON to the data file behind the blog post that presents them
// (umbralcalc.github.io). The post computes P(exceedance) client-side from these
// coefficients — the idea of shipping the fitted model to the reader so the
// rainfall→exceedance explorer runs live.
//
//	export-dashboard -all -out ../umbralcalc.github.io/data/bathing-water-forecaster.json
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/bwq"
	"github.com/umbralcalc/bathing-water-forecaster/internal/catchment"
	"github.com/umbralcalc/bathing-water-forecaster/internal/exceedance"
	"github.com/umbralcalc/bathing-water-forecaster/internal/forecast"
	"github.com/umbralcalc/bathing-water-forecaster/internal/hydro"
	"github.com/umbralcalc/bathing-water-forecaster/internal/siteload"
)

type sampleOut struct {
	Date  string  `json:"date"`
	Rain  float64 `json:"rain"`  // over the last complete rain day
	State int     `json:"state"` // 1 exceeded, 0 ok, -1 censored-below (definitely ok)
}

type siteOut struct {
	Point  string      `json:"point"`
	Name   string      `json:"name"`
	Region string      `json:"region"`
	Lat    float64     `json:"lat"`
	Long   float64     `json:"long"`
	Gauge  string      `json:"gauge"`
	Fits   []fitOut    `json:"fits"` // one per window; P(exceed) is their mean
	N      int         `json:"n"`
	Sample []sampleOut `json:"samples"`
}

type fitOut struct {
	Beta  [4]float64 `json:"beta"` // [intercept, rain, sin, cos]
	Sigma float64    `json:"sigma"`
}

type dataOut struct {
	Generated string    `json:"generated"`
	Threshold float64   `json:"threshold"`
	Windows   []int     `json:"windows"` // days of rain each of a site's fits uses
	Sites     []siteOut `json:"sites"`
}

func main() {
	pointsCSV := flag.String("points", "", "comma-separated points (default: -all)")
	all := flag.Bool("all", true, "use every designated England site")
	limit := flag.Int("limit", 0, "cap sites when -all (0 = all)")
	dist := flag.Float64("dist", 15, "rain-gauge search radius (km)")
	window := flag.Int("window", 3, "longest rain window (days); the forecast averages windows of 1 to this many days")
	threshold := flag.Float64("threshold", 500, "E. coli exceedance cut")
	recent := flag.Int("recent", 24, "recent resolved samples to include per site")
	workers := flag.Int("workers", 8, "concurrent site fetches (higher risks EA API throttling)")
	cacheDir := flag.String("cache", "data/raw/sites", "directory for cached site pulls (\"\" disables)")
	maxAge := flag.Duration("max-age", 7*24*time.Hour, "refetch a cached site once it is older than this (0 = never)")
	refresh := flag.Bool("refresh", false, "ignore the cache and refetch every site")
	minKeep := flag.Float64("min-keep", 0.9, "refuse to overwrite -out if the run exports less than this fraction of the sites already in it (0 disables)")
	out := flag.String("out", "../umbralcalc.github.io/data/bathing-water-forecaster.json", "output file")
	flag.Parse()
	if *window < 1 {
		log.Fatal("-window must be at least 1")
	}
	if *pointsCSV != "" {
		*all = false
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
	defer cancel()
	bw, hy := bwq.New(), hydro.New()

	targets, err := resolveTargets(ctx, bw, *all, *limit, *pointsCSV)
	if err != nil {
		log.Fatalf("targets: %v", err)
	}
	log.Printf("exporting %d site(s) with %d workers", len(targets), *workers)

	windows := make([]int, *window)
	for k := range windows {
		windows[k] = k + 1
	}
	data := dataOut{
		Generated: time.Now().UTC().Format("2006-01-02"),
		Threshold: *threshold,
		Windows:   windows,
	}

	// The per-site work is independent and network-bound, so fan it out across a
	// worker pool; results are collected on the main goroutine (no shared state).
	jobs := make(chan bwq.SamplingPoint)
	results := make(chan siteOut)
	var hits, fresh, failed int64
	var wg sync.WaitGroup
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for tgt := range jobs {
				site, cached, err := siteload.LoadCached(ctx, bw, hy, tgt.Notation, tgt.Lat, tgt.Long, tgt.Name, *dist, *window, *cacheDir, *maxAge, *refresh)
				if err != nil {
					atomic.AddInt64(&failed, 1)
					log.Printf("  skipping %s (%s): %v", tgt.Notation, tgt.Name, err)
					continue
				}
				if cached {
					atomic.AddInt64(&hits, 1)
				} else {
					atomic.AddInt64(&fresh, 1)
				}
				if so, ok := exportSite(site, *window, *threshold, *recent); ok {
					results <- so
				}
			}
		}()
	}
	go func() {
		for _, tgt := range targets {
			jobs <- tgt
		}
		close(jobs)
	}()
	go func() { wg.Wait(); close(results) }()

	done := 0
	for so := range results {
		data.Sites = append(data.Sites, so)
		if done++; done%50 == 0 {
			log.Printf("  %d sites fetched", done)
		}
	}
	if len(data.Sites) == 0 {
		log.Fatal("no sites exported")
	}
	if failed > 0 {
		log.Printf("%d of %d site(s) could not be fetched", failed, len(targets))
	}
	// A throttled or half-offline run still produces a valid-looking file, just
	// a much emptier one — and the dashboard then silently ships a map missing
	// most of its locations. Compare against what is already published and stop
	// rather than overwrite a fuller export with a worse one.
	if prev, ok := publishedSiteCount(*out); ok && *minKeep > 0 && float64(len(data.Sites)) < *minKeep*float64(prev) {
		log.Fatalf("refusing to overwrite %s: exported %d sites but it already holds %d "+
			"(likely a throttled or failed run; rerun, or pass -min-keep 0 to overwrite anyway)",
			*out, len(data.Sites), prev)
	}
	sort.Slice(data.Sites, func(i, j int) bool { return data.Sites[i].Name < data.Sites[j].Name })

	blob, err := json.MarshalIndent(data, "", " ")
	if err != nil {
		log.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(*out, append(blob, '\n'), 0o644); err != nil {
		log.Fatalf("write: %v", err)
	}
	fmt.Printf("wrote %d sites to %s (%d from cache, %d freshly fetched, %d unavailable)\n",
		len(data.Sites), *out, hits, fresh, failed)
}

// plausibleFit rejects degenerate fits — typically sites where nearly every
// count is censored ("< limit"), so the latent mean is unidentifiable and the
// optimiser collapses σ→0 with exploding coefficients. Such a fit produces a
// meaningless step-function forecast, so it is excluded from the dashboard rather
// than shown. Bounds are deliberately generous; real bacterial log-counts have
// σ ≈ 1–3, per-mm rain effects well under 1, and seasonal swings under ~e⁴×.
func plausibleFit(f exceedance.Regression) bool {
	seasonAmp := math.Hypot(f.Beta[2], f.Beta[3])
	return f.Sigma >= 0.3 && f.Sigma <= 10 &&
		math.Abs(f.Beta[0]) <= 20 &&
		math.Abs(f.Beta[1]) <= 1.0 &&
		seasonAmp <= 4
}

func exportSite(site forecast.Site, window int, threshold float64, recent int) (siteOut, bool) {
	type meta struct {
		t     time.Time
		rain  float64
		state int
	}
	var obs []exceedance.CovObservation
	var rows []meta
	for _, s := range site.Samples {
		o, ok := exceedance.ObservationFromCount(s.EColi)
		if !ok {
			continue
		}
		rain, ok := catchment.AntecedentTotals(site.Rain, s.Time, window)
		if !ok {
			continue
		}
		ang := 2 * math.Pi * float64(s.Time.YearDay()) / 365.25
		obs = append(obs, exceedance.CovObservation{LogValue: o.LogValue, Censoring: o.Censoring, Covars: append(append([]float64(nil), rain...), math.Sin(ang), math.Cos(ang))})
		exc, det := forecast.Exceeded(s.EColi, threshold)
		st := 0
		switch {
		case !det:
			st = -1
		case exc:
			st = 1
		}
		rows = append(rows, meta{s.Time, rain[0], st})
	}
	if len(obs) < 40 {
		return siteOut{}, false
	}
	var fits []fitOut
	for _, f := range exceedance.FitAverage(obs, window) {
		if !plausibleFit(f) {
			return siteOut{}, false // degenerate fit (e.g. all-censored site, σ→0)
		}
		fits = append(fits, fitOut{
			Beta:  [4]float64{round4(f.Beta[0]), round5(f.Beta[1]), round4(f.Beta[2]), round4(f.Beta[3])},
			Sigma: round4(f.Sigma),
		})
	}

	// Most-recent resolved samples for the overlay.
	sort.Slice(rows, func(i, j int) bool { return rows[i].t.After(rows[j].t) })
	if len(rows) > recent {
		rows = rows[:recent]
	}
	samples := make([]sampleOut, 0, len(rows))
	for _, m := range rows {
		samples = append(samples, sampleOut{Date: m.t.Format("2006-01-02"), Rain: round1(m.rain), State: m.state})
	}

	region := ""
	if len(site.Samples) > 0 {
		region = bwq.RegionOf(site.Samples[0].BathingWaterID)
	}
	return siteOut{
		Point: site.Point, Name: site.Name, Region: region,
		Lat: round4(site.Lat), Long: round4(site.Long), Gauge: site.Gauge,
		Fits: fits, N: len(obs), Sample: samples,
	}, true
}

// publishedSiteCount reads the site count out of an existing export.
func publishedSiteCount(path string) (int, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	var prev struct {
		Sites []json.RawMessage `json:"sites"`
	}
	if json.Unmarshal(b, &prev) != nil {
		return 0, false
	}
	return len(prev.Sites), true
}

func round1(x float64) float64 { return math.Round(x*10) / 10 }
func round4(x float64) float64 { return math.Round(x*1e4) / 1e4 }
func round5(x float64) float64 { return math.Round(x*1e5) / 1e5 }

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
	return out, nil
}
