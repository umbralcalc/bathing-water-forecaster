package forecast

import (
	"testing"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/bwq"
	"github.com/umbralcalc/bathing-water-forecaster/internal/hydro"
)

func TestEitherExceeded(t *testing.T) {
	low, unclear := count(10, bwq.LessThan), count(600, bwq.LessThan)
	cases := []struct {
		name             string
		ec, ent          bwq.Count
		wantExc, wantDet bool
	}{
		{"neither", count(100, bwq.Actual), low, false, true},
		{"E. coli only", count(501, bwq.Actual), low, true, true},
		{"enterococci only", low, count(201, bwq.Actual), true, true},
		{"enterococci between the two cuts", low, count(400, bwq.Actual), true, true},
		{"E. coli between the two cuts", count(400, bwq.Actual), low, false, true},
		{"unclear but the other exceeds", unclear, count(300, bwq.Actual), true, true},
		{"unclear and the other does not", unclear, low, false, false},
		{"enterococci missing", low, bwq.Count{}, false, false},
		{"enterococci missing, E. coli high", count(900, bwq.Actual), bwq.Count{}, false, false},
	}
	for _, tc := range cases {
		exc, det := EitherExceeded(bwq.Sample{EColi: tc.ec, Enterococci: tc.ent}, Cuts(500, 200))
		if exc != tc.wantExc || det != tc.wantDet {
			t.Errorf("%s: got (%v,%v), want (%v,%v)", tc.name, exc, det, tc.wantExc, tc.wantDet)
		}
	}
	if _, det := EitherExceeded(bwq.Sample{EColi: low, Enterococci: low}, nil); det {
		t.Error("no cuts should settle nothing")
	}
}

func TestEitherProbIsTheLargest(t *testing.T) {
	if p := EitherProb(0.1, 0.3); p != 0.3 {
		t.Errorf("EitherProb(0.1, 0.3) = %v, want 0.3", p)
	}
}

func TestResolveCountsEnterococci(t *testing.T) {
	site := Site{Samples: []bwq.Sample{{Time: at("2025-07-03"), EColi: count(20, bwq.Actual), Enterococci: count(350, bwq.Actual)}}}
	res, ok := Resolve(Prediction{CommitTime: at("2025-07-01"), Components: both, PExceed: 0.4}, site)
	if !ok || !res.Exceeded {
		t.Fatalf("enterococci 350 > 200 should settle as an exceedance, got %+v, %v", res, ok)
	}
	if len(res.Readings) != 2 || res.Readings[1] != (Reading{Enterococci, 350, "="}) {
		t.Errorf("readings = %+v", res.Readings)
	}
}

func TestTrainingSetUsesItsOwnDeterminand(t *testing.T) {
	site := Site{
		WindowDays: 1,
		Samples:    []bwq.Sample{{Time: at("2025-06-20").Add(10 * time.Hour), EColi: count(100, bwq.Actual), Enterococci: count(7, bwq.LessThan)}},
		Rain:       []hydro.Reading{{Date: at("2025-06-19"), Value: 3, Valid: true}},
	}
	obs := site.TrainingSet(at("2025-07-01"), Cuts(500, 200)[1])
	if len(obs) != 1 || obs[0].Censoring != bwq.LessThan {
		t.Errorf("want the enterococci reading, got %+v", obs)
	}
}
