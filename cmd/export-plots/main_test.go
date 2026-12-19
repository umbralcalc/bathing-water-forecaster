package main

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/bwq"
	"github.com/umbralcalc/bathing-water-forecaster/internal/forecast"
	"github.com/umbralcalc/bathing-water-forecaster/internal/hydro"
)

func TestStats(t *testing.T) {
	if got := quartiles([]float64{4, 1, 3, 2}); got != [3]float64{1.75, 2.5, 3.25} {
		t.Errorf("quartiles = %v", got)
	}
	// Ranks 1, 2.5, 2.5, 4 against 1, 2, 3, 4.
	if got, want := spearman([]float64{1, 5, 5, 9}, []float64{1, 2, 3, 4}), 4.5/math.Sqrt(4.5*5); math.Abs(got-want) > 1e-12 {
		t.Errorf("spearman with ties = %v, want %v", got, want)
	}
	if !math.IsNaN(spearman([]float64{1, 1}, []float64{1, 2})) {
		t.Error("a constant series should have no correlation")
	}
	if got := js([]any{"A & B </script>", round(-0.001, 0)}); got != `["A & B <\/script>",0]` {
		t.Errorf("js = %s", got)
	}
}

// A site whose E. coli follows the rain two days earlier should show it at day 2.
func TestLagCorrelationsFindsTheLag(t *testing.T) {
	s := forecast.Site{Point: "1", Name: "Testing Sands", Gauge: "G"}
	start := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)
	mm := func(i int) float64 { return float64((i * 7919) % 101) }
	for i := 0; i < 400; i++ {
		s.Rain = append(s.Rain, hydro.Reading{Date: start.AddDate(0, 0, i), Value: mm(i), Valid: true})
	}
	s.Rain[0].Value = 9999 // impossible, so it must not reach the monthly figures
	for i := 20; i < 400; i++ {
		s.Samples = append(s.Samples, bwq.Sample{
			Time:        start.AddDate(0, 0, i).Add(13 * time.Hour),
			EColi:       bwq.Count{Value: 10 + mm(i-2), Present: true},
			Enterococci: bwq.Count{Value: 10 + float64(i%13), Present: true},
		})
	}
	other := s
	other.Point = "2"
	got := lagCorrelations([]forecast.Site{s, other}, 100)
	if len(got.sites) != 2 || got.sites[0].name != "Testing Sands (1)" || got.sites[0].n != 380 {
		t.Fatalf("sites = %+v", got.sites)
	}
	if c := got.sites[0].ecoli; math.Abs(c[1]-100) > 1e-9 || math.Abs(c[0]) > 50 {
		t.Errorf("E. coli correlations = %v, want 100 at day 2", c)
	}

	months, err := monthlyRainfall([]forecast.Site{s, other})
	if err != nil {
		t.Fatal(err)
	}
	if months.gauges != 1 || months.month[0][2] > 5000 {
		t.Errorf("months = %+v", months)
	}
	for name, v := range map[string]map[string]string{"rainfall-by-month.md": months.values(), "rain-lag-by-site.md": got.values()} {
		text, err := fill(name, v)
		if err != nil || strings.Contains(text, "__") || !strings.Contains(text, "```{=html}") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := fill("rainfall-by-month.md", nil); err == nil {
		t.Error("a template with no values should fail")
	}
}
