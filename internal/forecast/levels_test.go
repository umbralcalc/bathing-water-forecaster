package forecast

import (
	"math"
	"testing"

	"github.com/umbralcalc/bathing-water-forecaster/internal/bwq"
	"github.com/umbralcalc/bathing-water-forecaster/internal/exceedance"
)

func TestLevelProbsMatchTheModelAndFall(t *testing.T) {
	fit := exceedance.Average{{Beta: []float64{3, 0.05}, Sigma: 1.5}, {Beta: []float64{2.5, 0.04}, Sigma: 2}}
	covars := []float64{5, 12}
	probs := LevelProbs(fit, covars)
	if len(probs) != len(Levels) {
		t.Fatalf("got %d levels, want %d", len(probs), len(Levels))
	}
	for i, p := range probs {
		if p.Level != Levels[i] || p.PExceed != fit.ExceedanceProb(covars, p.Level) {
			t.Errorf("level %v: got %+v", Levels[i], p)
		}
		if i > 0 && p.PExceed >= probs[i-1].PExceed {
			t.Errorf("chance of exceeding %v is not below that of %v", p.Level, probs[i-1].Level)
		}
	}
}

func TestSettleLevelsHonoursCensoring(t *testing.T) {
	probs := []LevelProb{{10, 0.4}, {100, 0.2}, {500, 0.1}}
	cases := []struct {
		name string
		c    bwq.Count
		want map[float64]bool // settled levels and whether exceeded
	}{
		{"below detection", count(10, bwq.LessThan), map[float64]bool{10: false, 100: false, 500: false}},
		{"measured", count(150, bwq.Actual), map[float64]bool{10: true, 100: true, 500: false}},
		{"raised reporting limit", count(100, bwq.LessThan), map[float64]bool{100: false, 500: false}},
		{"missing", bwq.Count{}, map[float64]bool{}},
	}
	for _, tc := range cases {
		got := SettleLevels(EColi, probs, tc.c)
		if len(got) != len(tc.want) {
			t.Errorf("%s: settled %+v, want %v", tc.name, got, tc.want)
		}
		for _, r := range got {
			if want, ok := tc.want[r.Level]; !ok || r.Exceeded != want {
				t.Errorf("%s: level %v exceeded = %v, want %v (settled %v)", tc.name, r.Level, r.Exceeded, want, ok)
			}
		}
	}
}

func TestResolveAndAggregateScoreLevels(t *testing.T) {
	p := Prediction{CommitTime: at("2025-07-01"), PExceed: 0.1, Components: []Component{
		{Determinand: EColi, Threshold: 500, Levels: []LevelProb{{10, 0.6}, {100, 0.2}}},
		{Determinand: Enterococci, Threshold: 200, Levels: []LevelProb{{10, 0.4}}},
	}}
	var rs []Resolution
	for _, ec := range []float64{50, 150} {
		res, ok := Resolve(p, Site{Samples: []bwq.Sample{{
			Time: at("2025-07-03"), EColi: count(ec, bwq.Actual), Enterococci: count(10, bwq.LessThan)}}})
		if !ok {
			t.Fatal("expected a resolution")
		}
		rs = append(rs, res)
	}
	got := Aggregate(rs).Levels
	if len(got) != 3 {
		t.Fatalf("got %+v, want three scores", got)
	}
	s := got[1] // E. coli over 100: forecast 20%, one of two exceeded
	if s.Determinand != EColi || s.Level != 100 || s.N != 2 || s.Empirical != 0.5 {
		t.Errorf("score = %+v", s)
	}
	if want := (0.04 + 0.64) / 2; math.Abs(s.MeanBrier-want) > 1e-12 {
		t.Errorf("Brier = %v, want %v", s.MeanBrier, want)
	}
	if want := -(math.Log(0.8) + math.Log(0.2)) / 2; math.Abs(s.MeanLogLoss-want) > 1e-12 {
		t.Errorf("log-loss = %v, want %v", s.MeanLogLoss, want)
	}
}
