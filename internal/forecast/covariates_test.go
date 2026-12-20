package forecast

import (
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
		covars int // two rain windows, two for season, and the tide if any
	}{{"41900", 5}, {"11940", 4}} { // St Annes North; the Serpentine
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
