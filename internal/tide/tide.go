// Package tide predicts the astronomical tide at the coastal bathing waters from
// harmonic constants, and from it the tidal range: how far the sea rises and falls
// around a given time, large at spring tides and small at neaps.
//
// The constants were fitted by cmd/fit-tides to modelled sea level and are embedded
// in the binary, so a prediction needs no network and works for any date. The range
// is fixed by astronomy, which makes it known ahead of a sample and free of leakage.
package tide

import (
	_ "embed"
	"encoding/json"
	"math"
	"sync"
	"time"
)

// constituent is one harmonic of the tide. speed gives its argument as multiples of
// the hour angle of the mean sun, the mean longitudes of the moon, sun and lunar
// perigee, and the solar perigee; nodal is its 18.6-year modulation.
type constituent struct {
	name  string
	speed [5]float64
	nodal func(node float64) (amplitude, phaseDeg float64)
}

var constituents = []constituent{
	{"M2", [5]float64{2, -2, 2, 0, 0}, nodalM2},
	{"S2", [5]float64{2, 0, 0, 0, 0}, nodalNone},
	{"N2", [5]float64{2, -3, 2, 1, 0}, nodalM2},
	{"K2", [5]float64{2, 0, 2, 0, 0}, nodalK2},
	{"NU2", [5]float64{2, -3, 4, -1, 0}, nodalM2},
	{"MU2", [5]float64{2, -4, 4, 0, 0}, nodalM2},
	{"2N2", [5]float64{2, -4, 2, 2, 0}, nodalM2},
	{"L2", [5]float64{2, -1, 2, -1, 0}, nodalM2},
	{"T2", [5]float64{2, 0, -1, 0, 1}, nodalNone},
	{"K1", [5]float64{1, 0, 1, 0, 0}, nodalK1},
	{"O1", [5]float64{1, -2, 1, 0, 0}, nodalO1},
	{"P1", [5]float64{1, 0, -1, 0, 0}, nodalNone},
	{"Q1", [5]float64{1, -3, 1, 1, 0}, nodalO1},
	{"M4", [5]float64{4, -4, 4, 0, 0}, nodalPower(2)},
	{"MS4", [5]float64{4, -2, 2, 0, 0}, nodalM2},
	{"MN4", [5]float64{4, -5, 4, 1, 0}, nodalPower(2)},
	{"M6", [5]float64{6, -6, 6, 0, 0}, nodalPower(3)},
	{"2MS6", [5]float64{6, -4, 4, 0, 0}, nodalPower(2)},
	{"S4", [5]float64{4, 0, 0, 0, 0}, nodalNone},
}

func nodalNone(float64) (float64, float64) { return 1, 0 }

func nodalM2(n float64) (float64, float64) {
	return 1 - 0.037*math.Cos(n), -2.1 * math.Sin(n)
}

func nodalPower(k float64) func(float64) (float64, float64) {
	return func(n float64) (float64, float64) {
		f, u := nodalM2(n)
		return math.Pow(f, k), k * u
	}
}

func nodalO1(n float64) (float64, float64) {
	return 1.009 + 0.187*math.Cos(n) - 0.015*math.Cos(2*n), 10.8*math.Sin(n) - 1.3*math.Sin(2*n)
}

func nodalK1(n float64) (float64, float64) {
	return 1.006 + 0.115*math.Cos(n) - 0.009*math.Cos(2*n), -8.9*math.Sin(n) + 0.7*math.Sin(2*n)
}

func nodalK2(n float64) (float64, float64) {
	return 1.024 + 0.286*math.Cos(n) + 0.008*math.Cos(2*n), -17.7*math.Sin(n) + 0.7*math.Sin(2*n)
}

// Terms is the length of a design row and of a set of constants.
var Terms = 1 + 2*len(constituents)

var epoch = time.Date(2000, 1, 1, 12, 0, 0, 0, time.UTC)

// Design returns the harmonic basis at t: a constant, then a cosine and a sine per
// constituent. The tide is its dot product with a place's constants.
func Design(t time.Time) []float64 {
	t = t.UTC()
	days := t.Sub(epoch).Seconds() / 86400
	c := days / 36525
	hours := float64(t.Hour()) + float64(t.Minute())/60 + float64(t.Second())/3600
	args := [5]float64{
		15*hours + 180,
		218.3164477 + 481267.88123421*c,
		280.46646 + 36000.76983*c,
		83.3532465 + 4069.0137287*c,
		282.93735 + 1.71946*c,
	}
	node := (125.04452 - 1934.136261*c) * math.Pi / 180
	row := make([]float64, 0, Terms)
	row = append(row, 1)
	for _, k := range constituents {
		f, v := k.nodal(node)
		for i, m := range k.speed {
			v += m * args[i]
		}
		s, co := math.Sincos(math.Mod(v, 360) * math.Pi / 180)
		row = append(row, f*co, f*s)
	}
	return row
}

// Constants are one place's harmonic constants, in metres, in the order of Design.
type Constants []float64

// Height is the predicted sea level at t in metres, relative to the model's datum.
func (c Constants) Height(t time.Time) float64 {
	var z float64
	for i, x := range Design(t) {
		z += x * c[i]
	}
	return z
}

// around returns the predicted level at t, and the lowest and highest within about half
// a tidal cycle either side.
func (c Constants) around(t time.Time) (now, lo, hi float64) {
	const step, steps = 20 * time.Minute, 19
	lo, hi = math.Inf(1), math.Inf(-1)
	for i := -steps; i <= steps; i++ {
		z := c.Height(t.Add(time.Duration(i) * step))
		lo, hi = min(lo, z), max(hi, z)
		if i == 0 {
			now = z
		}
	}
	return now, lo, hi
}

// Range is the predicted tidal range around t in metres: the highest less the lowest
// level within about half a tidal cycle either side.
func (c Constants) Range(t time.Time) float64 {
	_, lo, hi := c.around(t)
	return hi - lo
}

// Place is a stretch of coast: its harmonic constants, and the mean and standard
// deviation of its tidal range over the bathing season (see Typical).
type Place struct {
	Constants Constants `json:"constants"`
	RangeMean float64   `json:"rangeMean"`
	RangeSD   float64   `json:"rangeSD"`
}

// File is the layout of constants.json. Nearby sampling points share a place.
type File struct {
	Places map[string]Place  `json:"places"`
	Points map[string]string `json:"points"` // sampling point to place
}

//go:embed constants.json
var embedded []byte

var load = sync.OnceValue(func() (f File) {
	if err := json.Unmarshal(embedded, &f); err != nil {
		panic("tide: embedded constants: " + err.Error())
	}
	return f
})

// Typical returns the mean and standard deviation of the range over the bathing
// seasons of a fixed period, so that a standardised range means the same thing
// whatever samples a site has.
func (c Constants) Typical() (mean, sd float64) {
	var n, sum, sq float64
	for year := 2012; year <= 2030; year += 2 { // a whole 18.6-year cycle
		end := time.Date(year, 10, 1, 0, 0, 0, 0, time.UTC)
		for t := time.Date(year, 5, 1, 11, 0, 0, 0, time.UTC); t.Before(end); t = t.AddDate(0, 0, 2) {
			r := c.Range(t)
			n, sum, sq = n+1, sum+r, sq+r*r
		}
	}
	mean = sum / n
	return mean, math.Sqrt(sq/n - mean*mean)
}

// At returns the place of a sampling point; ok is false at inland waters and any
// point without a fit.
func At(point string) (p Place, ok bool) {
	f := load()
	p, ok = f.Places[f.Points[point]]
	return p, ok
}

// RelativeRange is the tidal range at a sampling point around t, in standard
// deviations from its usual range: about +1.5 at large springs and -1.5 at small
// neaps. ok is false where there is no tide to predict.
func RelativeRange(point string, t time.Time) (float64, bool) {
	p, ok := At(point)
	if !ok {
		return 0, false
	}
	return (p.Constants.Range(t) - p.RangeMean) / p.RangeSD, true
}

// RelativeLevel is how high the tide stands at a sampling point at t, from -1 at low
// water to +1 at high water. Unlike the range it changes by the hour, so t must be the
// true instant and not a clock time mislabelled as UTC. ok is false where there is no
// tide to predict.
func RelativeLevel(point string, t time.Time) (float64, bool) {
	p, ok := At(point)
	if !ok {
		return 0, false
	}
	now, lo, hi := p.Constants.around(t)
	return 2*(now-lo)/(hi-lo) - 1, true
}

// PlaceName is the key in constants.json of a sampling point's place, or "" if it has
// no tide.
func PlaceName(point string) string { return load().Points[point] }

// Constituents names the harmonics in the order of a place's constants, which hold a
// cosine and a sine term for each after the mean level.
func Constituents() []string {
	names := make([]string, len(constituents))
	for i, c := range constituents {
		names[i] = c.name
	}
	return names
}
