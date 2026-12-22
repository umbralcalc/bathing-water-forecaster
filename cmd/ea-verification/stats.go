package main

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"

	"github.com/umbralcalc/bathing-water-forecaster/internal/forecast"
)

// pick chooses which outcome of a sample is being scored.
type pick func(row) outcome

// feature is one forecast of a sample, higher meaning more likely to exceed.
type feature struct {
	name string
	of   func(r row, o outcome) float64
}

var (
	model    = feature{"forecast", func(_ row, o outcome) float64 { return logit(o.model) }}
	early    = feature{"complete days at 07:30", func(_ row, o outcome) float64 { return logit(o.early) }}
	morning  = feature{"morning rain at 07:30", func(_ row, o outcome) float64 { return logit(o.morning) }}
	siteRate = feature{"site's rate", func(_ row, o outcome) float64 { return logit(o.siteRate) }}
	warning  = feature{"EA warning", func(r row, _ outcome) float64 {
		if r.warned {
			return 1
		}
		return 0
	}}
	predicted = feature{"EA count", func(r row, _ outcome) float64 { return math.Log(*r.predictedIE) }}
	rainAhead = feature{"rain forecast", func(r row, _ outcome) float64 { return math.Log1p(r.rainAhead) }}
	adjusted  = feature{"with the rain forecast", func(_ row, o outcome) float64 { return logit(o.ahead) }}
	withEA    = feature{"EA count + forecast", func(_ row, o outcome) float64 { return logit(o.withEA) }}
)

func logit(p float64) float64 {
	p = math.Min(math.Max(p, 1e-4), 1-1e-4)
	return math.Log(p / (1 - p))
}

func filter(rs []row, keep func(row) bool) []row {
	var out []row
	for _, r := range rs {
		if keep(r) {
			out = append(out, r)
		}
	}
	return out
}

func seasons(rs []row) []int {
	seen := map[int]bool{}
	var out []int
	for _, r := range rs {
		if y := r.t.Year(); !seen[y] {
			seen[y] = true
			out = append(out, y)
		}
	}
	sort.Ints(out)
	return out
}

func siteCount(rs []row) int {
	sites := map[string]bool{}
	for _, r := range rs {
		sites[r.point] = true
	}
	return len(sites)
}

// tally counts how warnings fell against exceedances.
type tally struct{ n, exceeded, warned, hits int }

func (c tally) hitRate() float64    { return ratio(c.hits, c.exceeded) }
func (c tally) precision() float64  { return ratio(c.hits, c.warned) }
func (c tally) falseAlarm() float64 { return ratio(c.warned-c.hits, c.n-c.exceeded) }

func ratio(a, b int) float64 {
	if b == 0 {
		return math.NaN()
	}
	return float64(a) / float64(b)
}

func countIf(rs []row, of pick, warned func(row) bool) tally {
	var c tally
	for _, r := range rs {
		exceeded, w := of(r).exceeded, warned(r)
		c.n++
		if exceeded {
			c.exceeded++
		}
		if w {
			c.warned++
		}
		if exceeded && w {
			c.hits++
		}
	}
	return c
}

func count(rs []row, of pick) tally { return countIf(rs, of, func(r row) bool { return r.warned }) }

// caught is the share of exceedances found when f gives as many warnings as the EA did,
// to the samples it puts highest.
func caught(rs []row, of pick, f feature) float64 {
	c := count(rs, of)
	type scored struct {
		p        float64
		exceeded bool
	}
	s := make([]scored, len(rs))
	for i, r := range rs {
		s[i] = scored{f.of(r, of(r)), of(r).exceeded}
	}
	sort.SliceStable(s, func(i, j int) bool { return s[i].p > s[j].p })
	hits := 0
	for _, v := range s[:c.warned] {
		if v.exceeded {
			hits++
		}
	}
	return ratio(hits, c.exceeded)
}

// auc is the chance that f puts an exceedance above a sample that did not exceed.
func auc(rs []row, of pick, f feature) float64 {
	type scored struct {
		p        float64
		exceeded bool
	}
	s := make([]scored, len(rs))
	n := 0
	for i, r := range rs {
		s[i] = scored{f.of(r, of(r)), of(r).exceeded}
		if s[i].exceeded {
			n++
		}
	}
	sort.Slice(s, func(i, j int) bool { return s[i].p < s[j].p })
	var ranks float64
	for i := 0; i < len(s); {
		j := i
		for j < len(s) && s[j].p == s[i].p {
			j++
		}
		for k := i; k < j; k++ { // ties share their mean rank
			if s[k].exceeded {
				ranks += float64(i+j+1) / 2
			}
		}
		i = j
	}
	return (ranks - float64(n*(n+1))/2) / float64(n*(len(s)-n))
}

// intervals bootstraps 95% intervals for statistics of rs, drawing whole sites and then
// whole weeks: exceedances cluster in both.
func intervals(rs []row, f func([]row) []float64) (bySite, byWeek [][2]float64) {
	return interval(rs, func(r row) string { return r.point }, f),
		interval(rs, func(r row) string { y, w := r.t.ISOWeek(); return fmt.Sprint(y, "-", w) }, f)
}

func interval(rs []row, block func(row) string, f func([]row) []float64) [][2]float64 {
	groups := map[string][]row{}
	var keys []string
	for _, r := range rs {
		k := block(r)
		if groups[k] == nil {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], r)
	}
	const n = 1000
	draws := make([][]float64, n)
	parallel(n, 8, func(i int) {
		rng := rand.New(rand.NewSource(int64(i)))
		sample := make([]row, 0, len(rs))
		for range keys {
			sample = append(sample, groups[keys[rng.Intn(len(keys))]]...)
		}
		draws[i] = f(sample)
	})
	out := make([][2]float64, len(draws[0]))
	for j := range out {
		v := make([]float64, n)
		for i := range draws {
			v[i] = draws[i][j]
		}
		sort.Float64s(v)
		out[j] = [2]float64{v[n/40], v[n-1-n/40]}
	}
	return out
}

func span(v [2]float64) string { return fmt.Sprintf("%+.1f to %+.1f", 100*v[0], 100*v[1]) }

func verify(rs []row, of pick, fs ...feature) {
	c := count(rs, of)
	fmt.Printf("  %d sites, %d samples, %d exceeded, %d on days with a warning\n", siteCount(rs), c.n, c.exceeded, c.warned)
	fmt.Printf("  EA: warned of %.1f%% of exceedances; %.1f%% of warnings right; false alarms on %.1f%% of other samples\n",
		100*c.hitRate(), 100*c.precision(), 100*c.falseAlarm())
	bySite, byWeek := intervals(rs, func(b []row) []float64 {
		out := make([]float64, len(fs))
		for i, f := range fs {
			out[i] = caught(b, of, f) - count(b, of).hitRate()
		}
		return out
	})
	for i, f := range fs {
		p := caught(rs, of, f)
		fmt.Printf("  %-22s same number of warnings: %.1f%%, against the EA %+.1f points [95%% by site %s; by week %s]\n",
			f.name, 100*p, 100*(p-c.hitRate()), span(bySite[i]), span(byWeek[i]))
	}
}

// fitLogistic weights features to predict an outcome, with the constant first.
func fitLogistic(rs []row, of pick, fs []feature) []float64 {
	n := len(fs) + 1
	b := make([]float64, n)
	for iter := 0; iter < 50; iter++ {
		grad, hess := make([]float64, n), make([][]float64, n)
		for i := range hess {
			hess[i] = make([]float64, n)
			hess[i][i] = 1e-6
		}
		for _, r := range rs {
			x := inputs(r, of, fs)
			p, y := sigmoid(x, b), 0.0
			if of(r).exceeded {
				y = 1
			}
			for i := range x {
				grad[i] += x[i] * (y - p)
				for j := range x {
					hess[i][j] += x[i] * x[j] * p * (1 - p)
				}
			}
		}
		for i, d := range solve(hess, grad) {
			b[i] += d
		}
	}
	return b
}

func inputs(r row, of pick, fs []feature) []float64 {
	x := []float64{1}
	for _, f := range fs {
		x = append(x, f.of(r, of(r)))
	}
	return x
}

func sigmoid(x, b []float64) float64 {
	var z float64
	for i := range x {
		z += x[i] * b[i]
	}
	return 1 / (1 + math.Exp(-z))
}

// solve is Gaussian elimination with pivoting. It overwrites its arguments.
func solve(a [][]float64, y []float64) []float64 {
	n := len(y)
	for c := 0; c < n; c++ {
		best := c
		for r := c + 1; r < n; r++ {
			if math.Abs(a[r][c]) > math.Abs(a[best][c]) {
				best = r
			}
		}
		a[c], a[best], y[c], y[best] = a[best], a[c], y[best], y[c]
		for r := c + 1; r < n; r++ {
			m := a[r][c] / a[c][c]
			for k := c; k < n; k++ {
				a[r][k] -= m * a[c][k]
			}
			y[r] -= m * y[c]
		}
	}
	for r := n - 1; r >= 0; r-- {
		for k := r + 1; k < n; k++ {
			y[r] -= a[r][k] * y[k]
		}
		y[r] /= a[r][r]
	}
	return y
}

// compared is a sample scored with and without the added forecast.
type compared struct {
	row
	without, with float64 // log-loss
}

func compare(train, test []row, without, with []feature) []compared {
	either := func(r row) outcome { return r.either }
	b0, b1 := fitLogistic(train, either, without), fitLogistic(train, either, with)
	out := make([]compared, len(test))
	for i, r := range test {
		out[i] = compared{r,
			forecast.LogLoss(sigmoid(inputs(r, either, without), b0), r.either.exceeded),
			forecast.LogLoss(sigmoid(inputs(r, either, with), b1), r.either.exceeded)}
	}
	return out
}

func combine(train, test []row, without, with []feature) {
	if len(train) == 0 || len(test) == 0 {
		return
	}
	reportGain(compare(train, test, without, with), without, with)
}

func leaveSeasonOut(rs []row, without, with []feature) {
	var all []compared
	for _, y := range seasons(rs) {
		all = append(all, compare(
			filter(rs, func(r row) bool { return r.t.Year() != y }),
			filter(rs, func(r row) bool { return r.t.Year() == y }), without, with)...)
	}
	reportGain(all, without, with)
}

func reportGain(cs []compared, without, with []feature) {
	// The scores ride along in the outcome so that the bootstrap can resample rows.
	rs := make([]row, len(cs))
	for i, c := range cs {
		rs[i] = c.row
		rs[i].own = outcome{model: c.with, siteRate: c.without}
	}
	change := func(b []row) []float64 {
		var w0, w1 float64
		for _, r := range b {
			w0, w1 = w0+r.own.siteRate, w1+r.own.model
		}
		return []float64{w1/w0 - 1}
	}
	var mean float64
	for _, c := range cs {
		mean += c.without / float64(len(cs))
	}
	d := change(rs)[0]
	bySite, byWeek := intervals(rs, change)
	names := make([]string, len(without))
	for i, f := range without {
		names[i] = f.name
	}
	fmt.Printf("  %s: log-loss %.4f; adding %s: %.4f, %+.1f%% [95%% by site %s; by week %s]\n",
		strings.Join(names, " + "), mean, with[len(with)-1].name, mean*(1+d), 100*d, span(bySite[0]), span(byWeek[0]))
}

// warnAbove sets a cutoff that would have warned on 5% of the training samples, and
// reports how it does on the test samples, for the forecast and for the site's rate alone.
func warnAbove(name string, train, test []row) {
	if len(train) == 0 || len(test) == 0 {
		return
	}
	either := func(r row) outcome { return r.either }
	fmt.Printf("  %s: %d sites, %d samples, %d exceeded\n", name, siteCount(test), len(test), count(test, either).exceeded)
	for _, f := range []feature{model, early, morning, siteRate} {
		v := make([]float64, len(train))
		for i, r := range train {
			v[i] = f.of(r, r.either)
		}
		sort.Float64s(v)
		cut := v[len(v)-1-len(v)/20]
		c := countIf(test, either, func(r row) bool { return f.of(r, r.either) > cut })
		fmt.Printf("    %-22s warns on %4.1f%%, catches %4.1f%%, right %4.1f%%  (AUC %.3f)\n",
			f.name, 100*ratio(c.warned, c.n), 100*c.hitRate(), 100*c.precision(), auc(test, either, f))
	}
}

// heldOut is the chance of an outcome from features weighted on the other seasons, for
// each row in turn.
func heldOut(rs []row, of pick, fs []feature) []float64 {
	out := make([]float64, len(rs))
	for _, y := range seasons(rs) {
		b := fitLogistic(filter(rs, func(r row) bool { return r.t.Year() != y }), of, fs)
		for i, r := range rs {
			if r.t.Year() == y {
				out[i] = sigmoid(inputs(r, of, fs), b)
			}
		}
	}
	return out
}

// reportAhead scores the forecast adjusted for the rain forecast to fall between 07:30
// and the sample (forecast.RainAhead), and combined with the EA's count as well
// (forecast.WithEACount), with weights from the other seasons. It prints the weights
// fitted on all of them, which the forecast uses.
func reportAhead(all []row, either, own pick) {
	rs := filter(all, func(r row) bool { return r.hasAhead && r.either.known })
	ys := seasons(rs)
	if len(ys) < 2 {
		return
	}
	fmt.Printf("\nWith the rain forecast a day ahead for 07:30 to the sample: %d samples at %d sites, seasons %d to %d\n",
		len(rs), siteCount(rs), ys[0], ys[len(ys)-1])
	fmt.Println("  weights from the other seasons, scored on each in turn")
	for i, p := range heldOut(rs, either, []feature{morning, rainAhead}) {
		rs[i].either.ahead = p
	}
	b := fitLogistic(rs, either, []feature{morning, rainAhead})
	fmt.Printf("  weights on all seasons, all sites: %.2f, forecast %.2f, rain %.2f (forecast.RainAhead)\n", b[0], b[1], b[2])

	covered := filter(rs, func(r row) bool { return r.covered })
	fmt.Println("  EA-forecast sites, either bacterium:")
	verify(covered, either, morning, adjusted)
	ownRows := filter(all, func(r row) bool { return r.hasAhead && r.own.known })
	for i, p := range heldOut(ownRows, own, []feature{morning, rainAhead}) {
		ownRows[i].own.ahead = p
	}
	fmt.Printf("  EA-forecast sites, enterococci over %d:\n", eaCut)
	verify(filter(ownRows, func(r row) bool { return r.covered }), own, morning, adjusted)
	fmt.Println("  all sites, either bacterium:")
	leaveSeasonOut(rs, []feature{morning}, []feature{morning, rainAhead})
	uncovered := filter(rs, func(r row) bool { return !r.covered })
	fmt.Printf("  sites without an EA forecast, ranking (AUC): morning rain %.3f, with the rain forecast %.3f\n",
		auc(uncovered, either, morning), auc(uncovered, either, adjusted))

	published := filter(covered, func(r row) bool { return r.predictedIE != nil && *r.predictedIE > 0 })
	if len(seasons(published)) < 2 {
		return
	}
	fs := []feature{predicted, morning, rainAhead}
	for i, p := range heldOut(published, either, fs) {
		published[i].either.withEA = p
	}
	b = fitLogistic(published, either, fs)
	fmt.Printf("  with the EA's predicted count, %d samples; weights on all seasons: %.2f, count %.2f, forecast %.2f, rain %.2f (forecast.WithEACount)\n",
		len(published), b[0], b[1], b[2], b[3])
	verify(published, either, predicted, adjusted, withEA)
}
