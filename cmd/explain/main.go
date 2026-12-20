// Command explain demonstrates the attribution layer: for a bathing water it
// fits the forecast's exceedance model and, for illustrative samples, breaks each
// P(exceedance) forecast into a baseline plus the pushes from antecedent rain, the
// season and, on the coast, the tide — the "why" behind a number, computed exactly through the
// nonlinear link by Shapley attribution (the parts sum to the forecast).
//
// This is the explainability proof-of-concept that the stochadex partition
// composition would later generalise: here the components are columns of one
// regression; there they become separately-simulated processes (baseline,
// season, rainfall, a shared regional anomaly), each independently attributable.
//
//	explain -point 04700
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"sort"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/bwq"
	"github.com/umbralcalc/bathing-water-forecaster/internal/exceedance"
	"github.com/umbralcalc/bathing-water-forecaster/internal/forecast"
	"github.com/umbralcalc/bathing-water-forecaster/internal/hydro"
	"github.com/umbralcalc/bathing-water-forecaster/internal/siteload"
)

func main() {
	point := flag.String("point", "04700", "sampling point notation")
	dist := flag.Float64("dist", 15, "rain-gauge search radius (km)")
	window := flag.Int("window", 3, "longest rain window (days); the forecast averages windows of 1 to this many days")
	threshold := flag.Float64("threshold", 500, "E. coli exceedance cut (count/100ml)")
	flag.Parse()
	if *window < 1 {
		log.Fatal("-window must be at least 1")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	site, err := siteload.Load(ctx, bwq.New(), hydro.New(), *point, 0, 0, "", *dist, *window)
	if err != nil {
		log.Fatalf("load: %v", err)
	}

	type row struct {
		t        time.Time
		covars   []float64 // see forecast.Site.Covariates; the rain windows come first
		exceeded bool
		det      bool
	}
	var obs []exceedance.CovObservation
	var rows []row
	for _, s := range site.Samples {
		o, ok := exceedance.ObservationFromCount(s.EColi)
		if !ok {
			continue
		}
		covars, ok := site.Covariates(s.Time)
		if !ok {
			continue
		}
		exc, det := forecast.Exceeded(s.EColi, *threshold)
		obs = append(obs, exceedance.CovObservation{LogValue: o.LogValue, Censoring: o.Censoring, Covars: covars})
		rows = append(rows, row{s.Time, covars, exc, det})
	}
	if len(obs) < 40 {
		log.Fatalf("only %d usable samples for %s", len(obs), *point)
	}

	w := *window
	fit := site.Fit(obs, forecast.Cut{Determinand: forecast.EColi, Threshold: *threshold})
	rainCols := make([]int, w)
	for k := range rainCols {
		rainCols[k] = k
	}
	features := []exceedance.Feature{{Name: "rain", Cols: rainCols}, {Name: "season", Cols: []int{w, w + 1}}}
	if len(obs[0].Covars) > w+2 {
		features = append(features, exceedance.Feature{Name: "tide", Cols: []int{w + 2, w + 3}})
	}
	neutral := make([]float64, len(obs[0].Covars)) // no rain, average season, mid-tide of usual range

	fmt.Printf("Site %s — %s   (gauge %s, averaging rain windows of 1 to %d days)\n", *point, site.Name, site.Gauge, w)
	for k, r := range fit {
		fmt.Printf("Fitted: log E.coli ~ Normal(%.2f + %.4f·levelled(rain%dd) + season + tide, %.2f)\n",
			r.Beta[0], r.Beta[1], k+1, r.Sigma)
	}
	base := fit.ExceedanceProb(neutral, *threshold)
	fmt.Printf("Dry, average-season baseline P(E.coli > %.0f) = %.1f%%\n\n", *threshold, 100*base)

	// Pick illustrative cases: wettest, a typical dry day, and the latest few.
	sort.Slice(rows, func(i, j int) bool { return rows[i].covars[w-1] > rows[j].covars[w-1] })
	picks := map[int]bool{0: true, 1: true} // two wettest
	picks[len(rows)/2] = true               // a median-rain day
	picks[len(rows)-1] = true               // a driest day
	idx := make([]int, 0, len(picks))
	for i := range picks {
		idx = append(idx, i)
	}
	sort.Ints(idx)

	fmt.Printf("  %-12s %6s   %9s = %8s + %7s + %7s + %7s   %s\n",
		"date", fmt.Sprintf("rain%dd", w), "P(exc)", "baseline", "rain", "season", "tide", "outcome")
	for _, i := range idx {
		r := rows[i]
		a := fit.AttributeExceedance(r.covars, neutral, features, *threshold)
		fmt.Printf("  %-12s %5.1fmm  %8.1f%% = %7.1f%% + %+6.1f%% + %+6.1f%% + %+6.1f%%   %s\n",
			r.t.Format("2006-01-02"), r.covars[w-1],
			100*a.Total, 100*a.Baseline, 100*a.Contrib["rain"], 100*a.Contrib["season"], 100*a.Contrib["tide"],
			outcome(r.det, r.exceeded))
	}

	fmt.Printf("\nReading: each forecast = dry baseline + the pushes from recent rain, the season\n")
	fmt.Printf("and the tide (none inland). They sum exactly to P(exceed); rain is the transient\n")
	fmt.Printf("driver, baseline the site's structural level.\n")
}

func outcome(det, exceeded bool) string {
	switch {
	case !det:
		return "(censored)"
	case exceeded:
		return "EXCEEDED"
	default:
		return "ok"
	}
}
