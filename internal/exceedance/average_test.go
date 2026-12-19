package exceedance

import (
	"math"
	"testing"

	"github.com/umbralcalc/bathing-water-forecaster/internal/bwq"
)

// averageObs is a small record with three rain-window columns and one shared one.
func averageObs() []CovObservation {
	var obs []CovObservation
	for i := 0; i < 60; i++ {
		r1 := float64(i % 7)
		r2 := r1 + float64(i%5)
		r3 := r2 + float64(i%3)
		s := math.Sin(float64(i))
		v := 2 + 0.2*r2 + 0.3*s + 0.5*math.Cos(float64(3*i))
		o := CovObservation{LogValue: v, Covars: []float64{r1, r2, r3, s}}
		if v < 2.3 {
			o.LogValue, o.Censoring = 2.3, bwq.LessThan
		}
		obs = append(obs, o)
	}
	return obs
}

// Each member must be exactly the single-window fit, and the forecast their mean.
func TestAverageIsMeanOfSingleWindowFits(t *testing.T) {
	obs := averageObs()
	avg := FitAverage(obs, 3)
	x := []float64{4, 7, 9, 0.5}
	var want float64
	for k := 0; k < 3; k++ {
		var own []CovObservation
		for _, o := range obs {
			own = append(own, CovObservation{LogValue: o.LogValue, Censoring: o.Censoring, Covars: []float64{RainEffect(o.Covars[k]), o.Covars[3]}})
		}
		want += FitRegression(own, 2).ExceedanceProb([]float64{RainEffect(x[k]), x[3]}, 20) / 3
	}
	if got := avg.ExceedanceProb(x, 20); math.Abs(got-want) > 1e-12 {
		t.Errorf("P = %v, want the mean of the single-window fits %v", got, want)
	}
}

func TestAverageAttributionSumsToForecast(t *testing.T) {
	avg := FitAverage(averageObs(), 3)
	x, neutral := []float64{4, 7, 9, 0.5}, make([]float64, 4)
	a := avg.AttributeExceedance(x, neutral, []Feature{{Name: "rain", Cols: []int{0, 1, 2}}, {Name: "season", Cols: []int{3}}}, 20)
	if got := a.Baseline + a.Contrib["rain"] + a.Contrib["season"]; math.Abs(got-a.Total) > 1e-12 {
		t.Errorf("parts sum to %v, want %v", got, a.Total)
	}
	if want := avg.ExceedanceProb(x, 20); math.Abs(a.Total-want) > 1e-12 {
		t.Errorf("total = %v, want the forecast %v", a.Total, want)
	}
}

// Light rain should count almost in full and each further mm for less.
func TestRainEffectLevelsOff(t *testing.T) {
	if RainEffect(0) != 0 || math.Abs(RainEffect(0.2)-0.2) > 0.002 {
		t.Errorf("light rain: RainEffect(0) = %v, RainEffect(0.2) = %v", RainEffect(0), RainEffect(0.2))
	}
	last := math.Inf(1)
	for mm := 0.0; mm < 200; mm += 10 {
		step := RainEffect(mm+10) - RainEffect(mm)
		if step <= 0 || step >= last {
			t.Fatalf("step from %v mm = %v, want positive and below %v", mm, step, last)
		}
		last = step
	}
}
