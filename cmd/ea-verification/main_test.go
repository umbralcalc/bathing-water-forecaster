package main

import (
	"math"
	"math/rand"
	"testing"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/bwq"
)

func either(r row) outcome { return r.either }

func at(s string) time.Time {
	t, err := time.Parse("2006-01-02T15:04", s)
	if err != nil {
		panic(err)
	}
	return t
}

func made(p float64, exceeded, warned bool) row {
	return row{either: outcome{exceeded: exceeded, known: true, model: p}, warned: warned}
}

func TestLastBeforeIgnoresLaterIssues(t *testing.T) {
	issues := []bwq.RiskPrediction{
		{PublishedAt: at("2025-07-01T08:40"), Comment: "first"},
		{PublishedAt: at("2025-07-01T14:00"), Comment: "after the sample"},
		{PublishedAt: at("2025-07-01T10:00"), Comment: "second"},
	}
	if p, ok := lastBefore(issues, at("2025-07-01T11:30")); !ok || p.Comment != "second" {
		t.Errorf("got %q, %v; want the second issue", p.Comment, ok)
	}
	if _, ok := lastBefore(issues, at("2025-07-01T08:00")); ok {
		t.Error("nothing had been issued by 08:00")
	}
}

func TestSeasonWithoutWarningsIsCovered(t *testing.T) {
	day := func(s, comment string) bwq.RiskPrediction {
		d := at(s + "T08:40")
		return bwq.RiskPrediction{Date: d, PublishedAt: d, Comment: comment}
	}
	_, covered := index([]bwq.RiskPrediction{
		day("2024-06-01", "No pollution incidents reported"),
		day("2025-06-01", "No warnings in place"),
	})
	if covered[2024] || !covered[2025] {
		t.Errorf("covered = %v, want 2025 only", covered)
	}
}

func TestCountAndCaught(t *testing.T) {
	rs := []row{
		made(0.9, true, false),
		made(0.8, true, true),
		made(0.3, false, true),
		made(0.1, true, false),
		made(0.2, false, false),
	}
	c := count(rs, either)
	if c != (tally{n: 5, exceeded: 3, warned: 2, hits: 1}) {
		t.Fatalf("tally = %+v", c)
	}
	if got := c.falseAlarm(); got != 0.5 {
		t.Errorf("false alarm rate = %v, want 0.5", got)
	}
	// Two warnings, as the EA gave, go to 0.9 and 0.8: two of three exceedances.
	if got := caught(rs, either, model); math.Abs(got-2.0/3) > 1e-12 {
		t.Errorf("caught = %v, want 2/3", got)
	}
}

func TestAUCSharesTies(t *testing.T) {
	// Pairs: 0.9 beats both; 0.2 ties one and beats the other.
	rs := []row{made(0.9, true, false), made(0.2, true, false), made(0.2, false, false), made(0.1, false, false)}
	if got := auc(rs, either, model); math.Abs(got-3.5/4) > 1e-12 {
		t.Errorf("AUC = %v, want 0.875", got)
	}
}

func TestLogisticRecoversWeights(t *testing.T) {
	either := func(r row) outcome { return r.either }
	rng := rand.New(rand.NewSource(1))
	want := []float64{-1, 0.8, 1.5}
	rs := make([]row, 60000)
	for i := range rs {
		r := row{warned: rng.Float64() < 0.2, either: outcome{model: 0.02 + 0.6*rng.Float64()}}
		r.either.exceeded = rng.Float64() < sigmoid(inputs(r, either, []feature{model, warning}), want)
		rs[i] = r
	}
	for i, b := range fitLogistic(rs, either, []feature{model, warning}) {
		if math.Abs(b-want[i]) > 0.08 {
			t.Errorf("weight %d = %.3f, want %.1f", i, b, want[i])
		}
	}
}
