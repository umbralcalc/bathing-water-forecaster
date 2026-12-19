package forecast

import "github.com/umbralcalc/bathing-water-forecaster/internal/bwq"

// The two bacteria the Environment Agency counts in every sample.
const (
	EColi       = "E.coli"
	Enterococci = "enterococci"
)

// Cut is a determinand and the count (per 100 ml) above which a sample exceeds.
type Cut struct {
	Determinand string
	Threshold   float64
}

// Cuts returns the two cuts the forecast covers, E. coli first. The defaults of
// the commands, 500 and 200, are the coastal 'Good' standards; those are
// percentiles over many samples, so as single-sample cuts they are only a
// working choice.
func Cuts(eColi, enterococci float64) []Cut {
	return []Cut{{EColi, eColi}, {Enterococci, enterococci}}
}

// Count picks the cut's determinand out of a sample.
func (c Cut) Count(s bwq.Sample) bwq.Count {
	if c.Determinand == Enterococci {
		return s.Enterococci
	}
	return s.EColi
}

// EitherExceeded reports whether a sample exceeds any of the cuts. It is
// determinate only when every count is present, so that samples missing one are
// not kept just when the other is high; given that, one sure exceedance settles
// the outcome even if censoring leaves the other count unclear.
func EitherExceeded(s bwq.Sample, cuts []Cut) (exceeded, determinate bool) {
	determinate = len(cuts) > 0
	for _, c := range cuts {
		count := c.Count(s)
		if !count.Present {
			return false, false
		}
		exc, det := Exceeded(count, c.Threshold)
		exceeded = exceeded || exc
		determinate = determinate && det
	}
	return exceeded, exceeded || determinate
}

// EitherProb turns the determinands' own exceedance probabilities into the
// probability that at least one of them exceeds. It is the largest of them, which
// is exact when the rarer exceedance only happens alongside the commoner one. The
// two bacteria rise together so closely that this backtested better than allowing
// for any independence between them.
func EitherProb(ps ...float64) float64 {
	var p float64
	for _, q := range ps {
		p = max(p, q)
	}
	return p
}
