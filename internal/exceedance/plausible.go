package exceedance

import "math"

// Plausible rejects degenerate fits of a [rain, sin, cos] model — typically sites
// where nearly every count is censored ("< limit"), so the latent mean is
// unidentifiable and the optimiser trades an ever lower baseline against ever
// larger coefficients. Such a fit is left out of the published map rather than
// shown. Bounds are deliberately generous; real bacterial log-counts have
// σ ≈ 1–3, per-mm rain effects well under 1, and seasonal swings under ~e⁴×.
func (r Regression) Plausible() bool {
	return r.Sigma >= 0.3 && r.Sigma <= 10 &&
		math.Abs(r.Beta[0]) <= 20 &&
		math.Abs(r.Beta[1]) <= 1.0 &&
		math.Hypot(r.Beta[2], r.Beta[3]) <= 4
}
