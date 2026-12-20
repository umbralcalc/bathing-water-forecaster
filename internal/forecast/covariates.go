package forecast

import (
	"math"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/catchment"
	"github.com/umbralcalc/bathing-water-forecaster/internal/exceedance"
	"github.com/umbralcalc/bathing-water-forecaster/internal/tide"
)

// priors are the effects at a typical site, on the log-count, and how much they vary
// between sites: first the sine and cosine of the time of year, then one standard
// deviation of tidal range. cmd/covariate-backtest estimated them from seasons to 2020.
// One site's record is too short to settle effects this weak: a tide slope fitted
// freely at each site scored worse than one held towards these values.
var priors = map[string][]exceedance.Prior{
	EColi:       {{Mean: -0.84, SD: 0.35}, {Mean: -0.39, SD: 0.57}, {Mean: 0.26, SD: 0.29}},
	Enterococci: {{Mean: -0.97, SD: 0.34}, {Mean: -0.57, SD: 0.61}, {Mean: 0.32, SD: 0.28}},
}

// Season returns the sine and cosine of the time of year at t, which let a model rise
// and fall smoothly once a year.
func Season(t time.Time) (sin, cos float64) {
	return math.Sincos(2 * math.Pi * float64(t.YearDay()) / 365.25)
}

// Covariates returns what the model knows about time t: the rain totals over each
// window of 1 to WindowDays rain days complete by then, the sine and cosine of the
// time of year and, at coastal sites, the tidal range around t (tide.RelativeRange).
// Rain is only what had fallen by t, and the rest is fixed by the calendar, so none of
// it leaks the future. ok is false without rainfall on every day.
func (s Site) Covariates(t time.Time) ([]float64, bool) {
	covars, ok := catchment.AntecedentTotals(s.Rain, t, s.WindowDays)
	if !ok {
		return nil, false
	}
	sin, cos := Season(t)
	covars = append(covars, sin, cos)
	if r, coastal := tide.RelativeRange(s.Point, t); coastal {
		covars = append(covars, r)
	}
	return covars, true
}

// Fit fits the forecast model for one cut to observations whose covariates came from
// Covariates.
func (s Site) Fit(obs []exceedance.CovObservation, cut Cut) exceedance.Average {
	shared := priors[cut.Determinand]
	if len(obs) > 0 {
		shared = shared[:len(obs[0].Covars)-s.WindowDays] // the tide comes last, and is absent inland
	}
	return exceedance.FitAveragePrior(obs, s.WindowDays, shared)
}
