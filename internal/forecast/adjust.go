package forecast

import (
	"math"
	"time"
)

// Adjustment is the forecast's second stage, the same at every site. It shifts a site's
// probability of either exceedance by the rain a weather model forecasts between the
// forecast and the sample and, where the EA has published one, by the EA's predicted
// enterococci count:
//
//	logit p' = Intercept + Site·logit p + RainAhead·log(1 + rain mm) + EACount·log(count)
//
// The site models know the rain only up to the forecast; the rain still to fall before
// the sample was what most separated them from the EA's warnings. ea-verification fits
// the weights, on forecasts made at 07:30 and the weather model's forecasts from about a
// day before, and scores them on seasons left out of the fit.
type Adjustment struct {
	Intercept, Site, RainAhead, EACount float64
}

// RainAhead adjusts for the rain forecast, fitted on 2024 to 2026 at all sites.
var RainAhead = Adjustment{Intercept: -0.65, Site: 0.84, RainAhead: 0.66}

// WithEACount combines the forecast with the EA's predicted count, fitted on 2024 to
// 2026 at the sites the EA forecasts.
var WithEACount = Adjustment{Intercept: -4.21, Site: 0.54, RainAhead: 0.38, EACount: 0.85}

// Prob is the adjusted probability. eaCount is ignored when nil or when the adjustment
// gives it no weight.
func (a Adjustment) Prob(p, rainAheadMM float64, eaCount *float64) float64 {
	z := a.Intercept + a.Site*logit(p) + a.RainAhead*math.Log1p(math.Max(rainAheadMM, 0))
	if a.EACount != 0 && eaCount != nil {
		z += a.EACount * math.Log(math.Max(*eaCount, 1))
	}
	return 1 / (1 + math.Exp(-z))
}

func logit(p float64) float64 {
	p = math.Min(math.Max(p, 1e-4), 1-1e-4)
	return math.Log(p / (1 - p))
}

// Instant is the moment a clock time stands for. Sample and commit times are UK clock
// times labelled UTC.
func Instant(clock time.Time) time.Time { return instant(clock) }

// SamplingInstants are the moments of SamplingHours, at half past, on the day of clock
// time t, as TideLevels takes them.
func SamplingInstants(t time.Time) []time.Time {
	out := make([]time.Time, len(SamplingHours))
	for i, h := range SamplingHours {
		out[i] = instant(time.Date(t.Year(), t.Month(), t.Day(), h, 30, 0, 0, time.UTC))
	}
	return out
}
