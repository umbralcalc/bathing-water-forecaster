package forecast

import (
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/catchment"
	"github.com/umbralcalc/bathing-water-forecaster/internal/exceedance"
	"github.com/umbralcalc/bathing-water-forecaster/internal/tide"
)

// tidePrior is how much the log-count rises per standard deviation of tidal range at
// a typical coastal site, and how much that varies between sites. cmd/tide-backtest
// estimated both from seasons to 2020. One site's record is too short to settle so
// weak an effect: a slope fitted freely at each site scored worse than one held
// towards these values.
var tidePrior = map[string]exceedance.Prior{
	EColi:       {Mean: 0.28, SD: 0.28},
	Enterococci: {Mean: 0.34, SD: 0.28},
}

// Covariates returns what the model knows about time t: the rain totals over each
// window of 1 to WindowDays rain days complete by then and, at coastal sites, the
// tidal range around t (tide.RelativeRange). Rain is only what had fallen by t, and
// the tide is astronomical, so neither leaks the future. ok is false without rainfall
// on every day.
func (s Site) Covariates(t time.Time) ([]float64, bool) {
	covars, ok := catchment.AntecedentTotals(s.Rain, t, s.WindowDays)
	if !ok {
		return nil, false
	}
	if r, coastal := tide.RelativeRange(s.Point, t); coastal {
		covars = append(covars, r)
	}
	return covars, true
}

// Fit fits the forecast model for one cut to observations whose covariates came from
// Covariates.
func (s Site) Fit(obs []exceedance.CovObservation, cut Cut) exceedance.Average {
	var shared []exceedance.Prior
	if len(obs) > 0 && len(obs[0].Covars) > s.WindowDays {
		shared = []exceedance.Prior{tidePrior[cut.Determinand]}
	}
	return exceedance.FitAveragePrior(obs, s.WindowDays, shared)
}
