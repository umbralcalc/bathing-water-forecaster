package forecast

import (
	"math"
	"time"
	_ "time/tzdata" // so that clock times convert on any machine

	"github.com/umbralcalc/bathing-water-forecaster/internal/catchment"
	"github.com/umbralcalc/bathing-water-forecaster/internal/exceedance"
	"github.com/umbralcalc/bathing-water-forecaster/internal/tide"
)

// priors are the effects at a typical site, on the log-count, and how much they vary
// between sites: the sine and cosine of the time of year, one standard deviation of tidal
// range, and the tide level on tide.RelativeLevel's scale. cmd/covariate-backtest
// estimated them from seasons to 2020.
// One site's record is too short to settle effects this weak: a tide slope fitted
// freely at each site scored worse than one held towards these values.
var priors = map[string][]exceedance.Prior{
	EColi:       {{Mean: -0.83, SD: 0.34}, {Mean: -0.37, SD: 0.53}, {Mean: 0.25, SD: 0.25}, {Mean: 0.31, SD: 0.55}},
	Enterococci: {{Mean: -0.96, SD: 0.33}, {Mean: -0.54, SD: 0.57}, {Mean: 0.33, SD: 0.24}, {Mean: 0.35, SD: 0.54}},
}

// Season returns the sine and cosine of the time of year at t, which let a model rise
// and fall smoothly once a year.
func Season(t time.Time) (sin, cos float64) {
	return math.Sincos(2 * math.Pi * float64(t.YearDay()) / 365.25)
}

// SamplingHours are the clock hours in which most samples are taken. They stand in for
// the hour of a sample that has not been taken yet.
var SamplingHours = []int{10, 11, 12, 13, 14}

var london = func() *time.Location {
	l, err := time.LoadLocation("Europe/London")
	if err != nil {
		panic(err) // tzdata is embedded
	}
	return l
}()

// instant converts a clock time as the EA publishes sample times, in UK local time
// though labelled UTC, to the true instant, which is what the tide follows.
func instant(clock time.Time) time.Time {
	y, m, d := clock.Date()
	return time.Date(y, m, d, clock.Hour(), clock.Minute(), clock.Second(), 0, london)
}

// TideLevels is the tide level at a sampling point at each of SamplingHours on the day
// of t, or nil where there is no tide.
func TideLevels(point string, t time.Time) []float64 {
	var out []float64
	for _, h := range SamplingHours {
		level, ok := tide.RelativeLevel(point, instant(time.Date(t.Year(), t.Month(), t.Day(), h, 30, 0, 0, time.UTC)))
		if !ok {
			return nil
		}
		out = append(out, level)
	}
	return out
}

// Covariates returns what the model knows about time t: the rain totals over each
// window of 1 to WindowDays rain days complete by then, the sine and cosine of the
// time of year and, at coastal sites, the tidal range around t (tide.RelativeRange) and
// the tide level at t (tide.RelativeLevel). t is a clock time, like the sample times.
// Rain is only what had fallen by t, and the rest is fixed by the calendar, so none of
// it leaks the future. ok is false without rainfall on every day.
func (s Site) Covariates(t time.Time) ([]float64, bool) {
	rain, ok := catchment.AntecedentTotals(s.Rain, t, s.WindowDays)
	if !ok {
		return nil, false
	}
	return s.withCalendar(rain, t), true
}

// withCalendar appends to the rain what the calendar fixes at t: the time of year and,
// on the coast, the tide.
func (s Site) withCalendar(rain []float64, t time.Time) []float64 {
	covars := append([]float64(nil), rain...)
	sin, cos := Season(t)
	covars = append(covars, sin, cos)
	if r, coastal := tide.RelativeRange(s.Point, instant(t)); coastal {
		level, _ := tide.RelativeLevel(s.Point, instant(t))
		covars = append(covars, r, level)
	}
	return covars
}

// RainAt is the rain over the last 24, 48, ... hours before clock time t, from
// s.SubDaily, for each window of 1 to WindowDays days. Covariates counts only rain days
// complete by t, which end at 09:00 GMT: a forecast made before then would miss nearly a
// day of rain. Fits are trained on Covariates at the time of each sample, whose windows
// end one to five hours before it, and a forecast made early in the morning with RainAt
// ends a few hours before the sample too. ok is false without a reading for every 15
// minutes of the longest window.
func (s Site) RainAt(t time.Time) ([]float64, bool) {
	return catchment.RollingTotals(s.SubDaily, instant(t).UTC(), s.WindowDays, 15*time.Minute)
}

// WithRainAt returns covariates from Covariates, or CovariatesAhead, with the rain
// replaced by RainAt(t) where the sub-daily readings allow. replaced says whether they did.
func (s Site) WithRainAt(covars [][]float64, t time.Time) (out [][]float64, replaced bool) {
	rain, ok := s.RainAt(t)
	if !ok {
		return covars, false
	}
	out = make([][]float64, len(covars))
	for i, x := range covars {
		out[i] = append([]float64(nil), x...)
		copy(out[i], rain)
	}
	return out, true
}

// CovariatesAhead is Covariates for a sample still to come, whose hour is unknown: one
// vector for each hour it may be taken, alike but for the tide level. The forecast is
// the mean over them (MeanProb). Inland the hour does not matter and there is only one.
func (s Site) CovariatesAhead(t time.Time) ([][]float64, bool) {
	covars, ok := s.Covariates(t)
	if !ok {
		return nil, false
	}
	return s.overHours(covars, t), true
}

// ForecastCovariates is CovariatesAhead with the rain up to t from RainAt, where the
// 15-minute readings have it, and from complete rain days where they do not. The
// 15-minute readings are published within the hour; the daily totals take two or three
// days, so a live forecast often has only the former. morning says which was used.
func (s Site) ForecastCovariates(t time.Time) (covars [][]float64, morning, ok bool) {
	rain, morning := s.RainAt(t)
	if !morning {
		if rain, ok = catchment.AntecedentTotals(s.Rain, t, s.WindowDays); !ok {
			return nil, false, false
		}
	}
	return s.overHours(s.withCalendar(rain, t), t), morning, true
}

// overHours expands covariates at t to one vector for each of SamplingHours, alike but
// for the tide level, which comes last. Inland there is only the one.
func (s Site) overHours(covars []float64, t time.Time) [][]float64 {
	levels := TideLevels(s.Point, t)
	if levels == nil {
		return [][]float64{covars}
	}
	out := make([][]float64, len(levels))
	for i, level := range levels {
		out[i] = append([]float64(nil), covars...)
		out[i][len(covars)-1] = level
	}
	return out
}

// MeanProb is the mean chance of exceeding a threshold over several covariate vectors.
func MeanProb(fit exceedance.Average, covars [][]float64, threshold float64) float64 {
	var sum float64
	for _, x := range covars {
		sum += fit.ExceedanceProb(x, threshold)
	}
	return sum / float64(len(covars))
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
