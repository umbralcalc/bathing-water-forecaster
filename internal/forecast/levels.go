package forecast

import (
	"github.com/umbralcalc/bathing-water-forecaster/internal/bwq"
	"github.com/umbralcalc/bathing-water-forecaster/internal/exceedance"
)

// Levels are the counts (per 100 ml) at which every forecast also gives the chance of
// a higher reading, for both bacteria. The lowest is the usual reporting limit, so
// nearly every sample settles all of them. They describe the forecast distribution;
// the headline probability uses only the cuts.
var Levels = []float64{10, 100, 500, 1000}

// LevelProb is the forecast chance of a count above Level.
type LevelProb struct {
	Level   float64 `json:"level"`
	PExceed float64 `json:"pExceed"`
}

// LevelProbs reads the chance of exceeding each of Levels off a fitted model, averaged
// over the covariate vectors given.
func LevelProbs(fit exceedance.Average, covars ...[]float64) []LevelProb {
	out := make([]LevelProb, len(Levels))
	for i, l := range Levels {
		out[i] = LevelProb{l, MeanProb(fit, covars, l)}
	}
	return out
}

// LevelResult settles one LevelProb against the count that followed it.
type LevelResult struct {
	Determinand string  `json:"determinand"`
	Level       float64 `json:"level"`
	PExceed     float64 `json:"pExceed"`
	Exceeded    bool    `json:"exceeded"`
}

// SettleLevels settles a determinand's level forecasts against its count, leaving out
// any level on which censoring makes the outcome unclear.
func SettleLevels(determinand string, probs []LevelProb, c bwq.Count) []LevelResult {
	var out []LevelResult
	for _, p := range probs {
		if exc, ok := Exceeded(c, p.Level); ok {
			out = append(out, LevelResult{determinand, p.Level, p.PExceed, exc})
		}
	}
	return out
}

// LevelScore aggregates the settled forecasts for one determinand and level.
type LevelScore struct {
	Determinand  string  `json:"determinand"`
	Level        float64 `json:"level"`
	N            int     `json:"n"`
	MeanForecast float64 `json:"meanForecast"`
	Empirical    float64 `json:"empiricalRate"`
	MeanBrier    float64 `json:"meanBrier"`
	MeanLogLoss  float64 `json:"meanLogLoss"`
}

// ScoreLevels scores settled level forecasts by determinand and level, in the order
// they first appear.
func ScoreLevels(rs []LevelResult) []LevelScore {
	type key struct {
		determinand string
		level       float64
	}
	index := map[key]int{}
	var out []LevelScore
	for _, r := range rs {
		k := key{r.Determinand, r.Level}
		i, seen := index[k]
		if !seen {
			i = len(out)
			index[k] = i
			out = append(out, LevelScore{Determinand: r.Determinand, Level: r.Level})
		}
		s := &out[i]
		s.N++
		s.MeanForecast += r.PExceed
		s.Empirical += boolToFloat(r.Exceeded)
		s.MeanBrier += Brier(r.PExceed, r.Exceeded)
		s.MeanLogLoss += logLoss(r.PExceed, r.Exceeded)
	}
	for i := range out {
		s := &out[i]
		n := float64(s.N)
		s.MeanForecast /= n
		s.Empirical /= n
		s.MeanBrier /= n
		s.MeanLogLoss /= n
	}
	return out
}
