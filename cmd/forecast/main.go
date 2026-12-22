// Command forecast commits a calibrated P(exceedance) for every site in a region
// before its next weekly sample: the probability that E. coli or enterococci
// exceed their cuts, with each one's own forecast recorded too, along with its chance
// of exceeding each of forecast.Levels. It writes an immutable ledger to data/predictions/.
//
//	forecast -region northumberland -points 04700,04800,04600 -as-of 2025-07-01
//
// Everything used to form a commitment — training samples and the antecedent-
// rainfall covariate — is bounded strictly before the commit time, so a forecast
// can never see its own outcome. The time of year and, on the coast, the tidal
// range are those at the commit time. Both are known for any date, but the date of the next sample is not. Nor is
// its hour, so the forecast is averaged over the tide levels at the usual sampling hours. With -as-of in the past this reproduces a
// historical commitment for backtesting the loop; with the default (now) it is a
// live in-season forecast.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/bwq"
	"github.com/umbralcalc/bathing-water-forecaster/internal/forecast"
	"github.com/umbralcalc/bathing-water-forecaster/internal/hydro"
	"github.com/umbralcalc/bathing-water-forecaster/internal/siteload"
)

func main() {
	region := flag.String("region", "demo", "region label for the ledger filename")
	pointsCSV := flag.String("points", "04700,04800,04600", "comma-separated sampling point notations (ignored when -all)")
	all := flag.Bool("all", false, "forecast every designated England site (overrides -points)")
	limit := flag.Int("limit", 0, "cap the number of sites when -all (0 = no cap)")
	asOf := flag.String("as-of", "", "commit date YYYY-MM-DD (default: today)")
	dist := flag.Float64("dist", 15, "rain-gauge search radius (km)")
	window := flag.Int("window", 3, "longest rain window (days); the forecast averages windows of 1 to this many days")
	threshold := flag.Float64("threshold", 500, "E. coli exceedance cut (count/100ml)")
	entThreshold := flag.Float64("ent-threshold", 200, "enterococci exceedance cut (count/100ml)")
	dir := flag.String("dir", "data/predictions", "ledger output directory")
	flag.Parse()
	if *window < 1 {
		log.Fatal("-window must be at least 1")
	}

	// Sample times are UK clock times labelled UTC, and the covariates read times that
	// way, so the commit time is too.
	now := time.Now().In(london)
	commitTime := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), now.Minute(), now.Second(), 0, time.UTC)
	if *asOf != "" {
		t, err := time.Parse("2006-01-02", *asOf)
		if err != nil {
			log.Fatalf("bad -as-of: %v", err)
		}
		commitTime = t
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	bw := bwq.New()
	hy := hydro.New()

	targets, err := resolveTargets(ctx, bw, *all, *limit, *pointsCSV)
	if err != nil {
		log.Fatalf("resolve targets: %v", err)
	}
	log.Printf("forecasting %d site(s) for %s as of %s", len(targets), *region, commitTime.Format("2006-01-02"))

	commit := forecast.Commit{Region: *region, CommitTime: commitTime}
	for _, tgt := range targets {
		site, err := siteload.Load(ctx, bw, hy, tgt.Notation, tgt.Lat, tgt.Long, tgt.Name, *dist, *window)
		if err != nil {
			log.Printf("skip %s: %v", tgt.Notation, err)
			continue
		}
		point := tgt.Notation

		// The rain up to the commit time, where the gauge's 15-minute readings have it;
		// otherwise the rain days complete by then.
		if site.SubDaily, err = siteload.SubDailyLive(ctx, hy, site, []time.Time{commitTime}, *dist); err != nil {
			log.Printf("%s (%s): no 15-minute rain (%v)", point, site.Name, err)
		}
		covars, morning, ok := site.ForecastCovariates(commitTime)
		if !ok {
			log.Printf("skip %s (%s): no rainfall coverage for the commit window", point, site.Name)
			continue
		}
		if !morning {
			log.Printf("%s (%s): 15-minute rain incomplete; using complete rain days", point, site.Name)
		}
		rain := covars[0][:*window]
		var tidalRange *float64
		if levels := forecast.TideLevels(point, commitTime); levels != nil {
			tidalRange = &covars[0][*window+2] // after the rain and the season
		}

		components, fewest := fitComponents(site, commitTime, covars, forecast.Cuts(*threshold, *entThreshold))
		if fewest < 20 {
			log.Printf("skip %s (%s): only %d training samples before %s",
				point, site.Name, fewest, commitTime.Format("2006-01-02"))
			continue
		}
		ec, ent := components[0], components[1]
		p := forecast.EitherProb(ec.PExceed, ent.PExceed)

		commit.Predictions = append(commit.Predictions, forecast.Prediction{
			Point:            point,
			Name:             site.Name,
			CommitTime:       commitTime,
			PExceed:          p,
			WindowDays:       *window,
			AntecedentRainMM: rain,
			MorningRain:      morning,
			TidalRange:       tidalRange,
			TideLevels:       forecast.TideLevels(point, commitTime),
			Gauge:            site.Gauge,
			Components:       components,
		})
		fmt.Printf("  %s  %-28s  %d-day rain %5.1fmm  P(either) = %5.1f%%  (E.coli>%.0f %5.1f%%, enterococci>%.0f %5.1f%%, n=%d)\n",
			point, trunc(site.Name, 28), *window, rain[len(rain)-1], 100*p,
			ec.Threshold, 100*ec.PExceed, ent.Threshold, 100*ent.PExceed, ec.TrainN)
		for _, c := range components {
			fmt.Printf("         %-12s", c.Determinand)
			for _, l := range c.Levels {
				fmt.Printf("  >%.0f %5.1f%%", l.Level, 100*l.PExceed)
			}
			fmt.Println()
		}
	}

	if len(commit.Predictions) == 0 {
		log.Fatal("no sites could be committed")
	}
	path, err := forecast.WriteCommit(*dir, commit)
	if err != nil {
		log.Fatalf("write ledger: %v", err)
	}
	fmt.Printf("\nCommitted %d sites for %s at %s\n  → %s\n",
		len(commit.Predictions), *region, commitTime.Format("2006-01-02"), path)
}

// fitComponents fits and forecasts each determinand from samples and covariates
// strictly before the commit time, so there is no leakage. fewest is the smallest
// training set; below two samples nothing is fitted.
var london = func() *time.Location {
	l, err := time.LoadLocation("Europe/London")
	if err != nil {
		log.Fatal(err)
	}
	return l
}()

func fitComponents(site forecast.Site, commitTime time.Time, covars [][]float64, cuts []forecast.Cut) (out []forecast.Component, fewest int) {
	for i, cut := range cuts {
		train := site.TrainingSet(commitTime, cut)
		if i == 0 || len(train) < fewest {
			fewest = len(train)
		}
		if len(train) < 2 {
			return nil, fewest
		}
		fit := site.Fit(train, cut)
		models := make([]forecast.ModelParams, len(fit))
		for k, r := range fit {
			models[k] = forecast.ModelParams{Beta: r.Beta, Sigma: r.Sigma}
		}
		out = append(out, forecast.Component{
			Determinand: cut.Determinand,
			Threshold:   cut.Threshold,
			PExceed:     forecast.MeanProb(fit, covars, cut.Threshold),
			Levels:      forecast.LevelProbs(fit, covars...),
			TrainN:      len(train),
			Models:      models,
		})
	}
	return out, fewest
}

// resolveTargets produces the sites to forecast: every designated site (with
// coordinates already attached) when all is set, otherwise the explicit -points
// list (coordinates filled in later by siteload).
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
	for _, p := range splitCSV(pointsCSV) {
		out = append(out, bwq.SamplingPoint{Notation: p})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no -points given and -all not set")
	}
	return out, nil
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
