package forecast

import (
	"math"
	"testing"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/bwq"
	"github.com/umbralcalc/bathing-water-forecaster/internal/hydro"
)

// seasonSite has a dry, mostly censored record every fourth day of one season.
func seasonSite(point string) Site {
	s := Site{Point: point, WindowDays: 2}
	for d := 0; d < 120; d++ {
		day := at("2025-05-01").AddDate(0, 0, d)
		s.Rain = append(s.Rain, hydro.Reading{Date: day, Value: float64(d % 3), Valid: true})
		if d >= 3 && d%4 == 0 {
			s.Samples = append(s.Samples, bwq.Sample{Time: day.Add(11 * time.Hour),
				EColi: count(float64(20+10*(d%5)), bwq.Actual), Enterococci: count(10, bwq.LessThan)})
		}
	}
	return s
}

func TestCovariatesIncludeSeasonAndOnTheCoastTide(t *testing.T) {
	cut := Cuts(500, 200)[0]
	for _, c := range []struct {
		point  string
		covars int // two rain windows, two for season, and two for the tide if any
	}{{"41900", 6}, {"11940", 4}} { // St Annes North; the Serpentine
		site := seasonSite(c.point)
		obs := site.TrainingSet(at("2025-08-20"), cut)
		x, ok := site.Covariates(at("2025-08-20"))
		if !ok || len(x) != c.covars || len(obs) == 0 || len(obs[0].Covars) != c.covars {
			t.Fatalf("%s: %d covariates now, %d training samples; want %d covariates in each", c.point, len(x), len(obs), c.covars)
		}
		fit := site.Fit(obs, cut)
		if got := len(fit[0].Beta); got != c.covars { // intercept, own rain window, season, tide
			t.Errorf("%s: %d coefficients, want %d", c.point, got, c.covars)
		}
		if p := fit.ExceedanceProb(x, cut.Threshold); !(p >= 0 && p < 0.5) {
			t.Errorf("%s: P(exceed) = %v for a clean record", c.point, p)
		}
	}
}

func TestInstantReadsClockTimes(t *testing.T) {
	for clock, want := range map[string]string{
		"2025-07-01T11:00:00Z": "2025-07-01T10:00:00Z", // British Summer Time
		"2025-12-01T11:00:00Z": "2025-12-01T11:00:00Z",
	} {
		c, _ := time.Parse(time.RFC3339, clock)
		if got := instant(c).UTC().Format(time.RFC3339); got != want {
			t.Errorf("clock time %s is %s, want %s", clock, got, want)
		}
	}
}

func TestForecastAheadAveragesOverTheTide(t *testing.T) {
	cut := Cuts(500, 200)[0]
	for point, hours := range map[string]int{"41900": len(SamplingHours), "11940": 1} {
		site := seasonSite(point)
		ahead, ok := site.CovariatesAhead(at("2025-08-20"))
		if !ok || len(ahead) != hours {
			t.Fatalf("%s: %d covariate vectors, want %d", point, len(ahead), hours)
		}
		fit := site.Fit(site.TrainingSet(at("2025-08-20"), cut), cut)
		lo, hi := 1.0, 0.0
		for _, x := range ahead {
			p := fit.ExceedanceProb(x, cut.Threshold)
			lo, hi = min(lo, p), max(hi, p)
		}
		if p := MeanProb(fit, ahead, cut.Threshold); p < lo-1e-12 || p > hi+1e-12 {
			t.Errorf("%s: mean %v outside the hours' range %v to %v", point, p, lo, hi)
		}
	}
}

func TestRainAtReadsClockTimes(t *testing.T) {
	s := Site{WindowDays: 1}
	// One reading of 1 mm in each quarter hour of 1 July, GMT.
	for i := 0; i < 96; i++ {
		s.SubDaily = append(s.SubDaily, hydro.Reading{Date: at("2025-07-01").Add(time.Duration(i) * 15 * time.Minute), Value: 1, Valid: true})
	}
	s.SubDaily = append(s.SubDaily, hydro.Reading{Date: at("2025-07-02"), Value: 50, Valid: true}) // 00:00–00:15 GMT on 2 July
	// 01:00 clock time in summer is midnight GMT: the day's 96 readings and not the next.
	rain, ok := s.RainAt(at("2025-07-02").Add(time.Hour))
	if !ok || rain[0] != 96 {
		t.Fatalf("rain = %v, %v; want 96", rain, ok)
	}
	x := [][]float64{{7, 0.5, 0.5}}
	got, replaced := s.WithRainAt(x, at("2025-07-02").Add(time.Hour))
	if !replaced || got[0][0] != 96 || got[0][1] != 0.5 || x[0][0] != 7 {
		t.Errorf("WithRainAt = %v (replaced %v), and left the input as %v", got, replaced, x)
	}
}

func TestForecastCovariatesNeedNoDailyTotals(t *testing.T) {
	s := seasonSite("11940") // inland, so one vector
	commit := at("2025-09-10").Add(7 * time.Hour)
	// No daily totals reach the commit: they stop at the end of August.
	if _, ok := s.CovariatesAhead(commit); ok {
		t.Fatal("the daily totals should not cover the commit")
	}
	for q := 0; q < 4*96; q++ {
		s.SubDaily = append(s.SubDaily, hydro.Reading{Date: at("2025-09-07").Add(time.Duration(q) * 15 * time.Minute), Value: 0.5, Valid: true})
	}
	covars, morning, ok := s.ForecastCovariates(commit)
	if !ok || !morning || len(covars) != 1 || covars[0][0] != 48 || len(covars[0]) != 4 {
		t.Fatalf("covariates = %v, morning %v, ok %v; want 48 mm in the last day, then the season", covars, morning, ok)
	}
	// Without the 15-minute readings it falls back to the daily totals, which run out.
	s.SubDaily = nil
	if _, _, ok := s.ForecastCovariates(commit); ok {
		t.Error("with neither source the forecast should be refused")
	}
	if _, morning, ok := s.ForecastCovariates(at("2025-08-20")); !ok || morning {
		t.Errorf("within the daily totals: morning %v, ok %v; want the daily totals", morning, ok)
	}
}

func TestAdjustmentOnlyMovesWithItsInputs(t *testing.T) {
	a := Adjustment{Site: 1}
	if p := a.Prob(0.2, 30, nil); math.Abs(p-0.2) > 1e-9 {
		t.Errorf("with only the site weight, p = %v; want 0.2", p)
	}
	b := Adjustment{Site: 1, RainAhead: 0.5}
	if b.Prob(0.2, 5, nil) <= b.Prob(0.2, 0, nil) {
		t.Error("forecast rain should raise the probability")
	}
	count := 500.0
	if b.Prob(0.2, 0, &count) != b.Prob(0.2, 0, nil) {
		t.Error("a count with no weight should change nothing")
	}
	c := Adjustment{Site: 1, EACount: 1}
	if c.Prob(0.2, 0, &count) <= c.Prob(0.2, 0, nil) {
		t.Error("a count with weight should move the probability")
	}
}
