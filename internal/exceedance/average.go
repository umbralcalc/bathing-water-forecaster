package exceedance

import "math"

// Average is the forecast model: one [Regression] per antecedent-rain window,
// each fitted on its own, with P(exceedance) taken as their plain mean. How long
// rain keeps affecting a water is uncertain, and with exceedances at ~2% of
// samples no site has the data to settle it: choosing one window per site scores
// worse than a fixed window, while averaging the same windows everywhere scores
// better.
//
// Each member's rain total enters through [RainEffect], so its slope is the effect
// per mm of light rain.
//
// Covariate vectors hold the rain total of every window first (one column per
// member), then the covariates the members share, such as the seasonal terms.
type Average []Regression

// RainScaleMM sets how quickly rain's effect levels off. Backtested on seasons to
// 2020, scales of 20 and 40 mm scored best overall and 10 mm best after wet spells;
// 20 mm then beat a straight line on 2021–2026. The scores barely differ between
// neighbouring scales, so it is fixed here and not fitted.
const RainScaleMM = 20

// RainEffect maps a rain total (mm) to the covariate the forecast model uses. It is
// close to the total itself for light rain, then grows ever more slowly: 20 mm
// counts as 14 and 60 mm as 28. With a straight line, forecasts after the heaviest
// rain ran to about twice the rate that was observed.
func RainEffect(mm float64) float64 {
	return RainScaleMM * math.Log1p(mm/RainScaleMM)
}

// FitAverage fits one member per rain window. The first nWindows columns of each
// observation are the window totals in mm; any remaining columns go to every member.
func FitAverage(obs []CovObservation, nWindows int) Average {
	return FitAveragePrior(obs, nWindows, nil)
}

// FitAveragePrior is [FitAverage] with priors on the coefficients of the shared
// columns, in their order. The rain slopes are always left to the data.
func FitAveragePrior(obs []CovObservation, nWindows int, shared []Prior) Average {
	priors := append([]Prior{{}}, shared...)
	avg := make(Average, nWindows)
	for k := range avg {
		own := make([]CovObservation, len(obs))
		nCov := 1
		for i, o := range obs {
			own[i] = CovObservation{LogValue: o.LogValue, Censoring: o.Censoring, Covars: memberCovars(o.Covars, k, nWindows)}
			nCov = len(own[i].Covars)
		}
		avg[k] = FitRegressionPrior(own, nCov, priors)
	}
	return avg
}

// ExceedanceProb is the mean of the members' P(count > threshold).
func (a Average) ExceedanceProb(covars []float64, threshold float64) float64 {
	if len(a) == 0 {
		return 0
	}
	var sum float64
	for k, r := range a {
		sum += r.ExceedanceProb(memberCovars(covars, k, len(a)), threshold)
	}
	return sum / float64(len(a))
}

// AttributeExceedance decomposes the averaged probability exactly as
// [Regression.AttributeExceedance] does for one model. Rain is one feature
// spanning every window column, so moving it moves all members together.
func (a Average) AttributeExceedance(covars, neutral []float64, features []Feature, threshold float64) Attribution {
	return attribute(func(x []float64) float64 { return a.ExceedanceProb(x, threshold) }, covars, neutral, features)
}

// memberCovars picks member k's own rain total, levelled, and the shared columns.
func memberCovars(covars []float64, k, nWindows int) []float64 {
	own := make([]float64, 0, 1+len(covars)-nWindows)
	own = append(own, RainEffect(covars[k]))
	return append(own, covars[nWindows:]...)
}
