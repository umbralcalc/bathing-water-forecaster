// Command fit-tides fits the harmonic tidal constants embedded in internal/tide.
// For each stretch of coast with a cached bathing water it fetches about six months
// of hourly modelled sea level from Open-Meteo's marine API and fits the tide to it
// by least squares. The model's sea level starts in January 2026; the fitted tide
// then extends to any date.
//
//	fit-tides
//
// The constants only need refitting when bathing waters are designated. Responses are
// kept in -raw, so a rerun fetches only new stretches of coast.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/httpx"
	"github.com/umbralcalc/bathing-water-forecaster/internal/siteload"
	"github.com/umbralcalc/bathing-water-forecaster/internal/tide"
)

const (
	from, to = "2026-01-10", "2026-07-24"
	// Each hourly level is a mean over the hour that its time stamp starts. Taken as
	// levels at the stamp, the fitted tide ran 30 minutes early at the EA's gauges.
	stampOffset = 30 * time.Minute
	minHours    = 3000
)

// inland picks out fresh waters close enough to the sea to be given a tide.
var inland = regexp.MustCompile(`Windermere|Coniston|Henleaze|River Fowey`)

type response struct {
	Hourly struct {
		Time  []string   `json:"time"`
		Level []*float64 `json:"sea_level_height_msl"`
	} `json:"hourly"`
}

func main() {
	cacheDir := flag.String("cache", "data/raw/sites", "directory of cached site pulls")
	raw := flag.String("raw", "data/raw/marine", "directory of cached sea-level responses")
	out := flag.String("out", "internal/tide/constants.json", "output file")
	flag.Parse()

	sites, err := siteload.CachedSites(*cacheDir, 1)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(*raw, 0o755); err != nil {
		log.Fatal(err)
	}
	file := tide.File{Places: map[string]tide.Place{}, Points: map[string]string{}}
	none := map[string]bool{} // stretches without sea level
	for _, s := range sites {
		if inland.MatchString(s.Name) {
			continue
		}
		place := fmt.Sprintf("%.1f_%.1f", s.Lat, s.Long)
		if none[place] {
			continue
		}
		if _, done := file.Places[place]; !done {
			r, err := seaLevel(filepath.Join(*raw, place+".json"), s.Lat, s.Long)
			if err != nil {
				log.Fatalf("%s: %v", s.Name, err)
			}
			c, ok, err := fit(r)
			if err != nil {
				log.Fatalf("%s: %v", s.Name, err)
			}
			if !ok {
				none[place] = true
				continue
			}
			mean, sd := c.Typical()
			file.Places[place] = tide.Place{Constants: c, RangeMean: round4(mean), RangeSD: round4(sd)}
		}
		file.Points[s.Point] = place
	}
	b, err := json.Marshal(file)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("wrote %s: %d places for %d of %d sites", *out, len(file.Places), len(file.Points), len(sites))
}

// seaLevel reads a cached response, fetching it first if needed.
func seaLevel(path string, lat, long float64) (r response, err error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		u := fmt.Sprintf("https://marine-api.open-meteo.com/v1/marine?latitude=%.4f&longitude=%.4f"+
			"&hourly=sea_level_height_msl&start_date=%s&end_date=%s", lat, long, from, to)
		if b, err = httpx.Get(context.Background(), http.DefaultClient, "open-meteo", u); err == nil {
			err = os.WriteFile(path, b, 0o644)
		}
	}
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(b, &r)
}

// fit solves the normal equations for the harmonic constants. ok is false where the
// model has too little sea level, as it does inland.
func fit(r response) (c tide.Constants, ok bool, err error) {
	n := tide.Terms
	a := make([][]float64, n) // augmented with the right-hand side
	for i := range a {
		a[i] = make([]float64, n+1)
	}
	hours := 0
	for i, level := range r.Hourly.Level {
		if level == nil {
			continue
		}
		t, err := time.Parse("2006-01-02T15:04", r.Hourly.Time[i])
		if err != nil {
			return nil, false, err
		}
		hours++
		x := tide.Design(t.Add(stampOffset))
		for j := range x {
			for k := range x {
				a[j][k] += x[j] * x[k]
			}
			a[j][n] += x[j] * *level
		}
	}
	if hours < minHours {
		return nil, false, nil
	}
	// Gaussian elimination; the matrix is symmetric positive definite.
	for p := range a {
		if a[p][p] < 1e-6 {
			return nil, false, errors.New("singular tidal fit")
		}
		for i := p + 1; i < n; i++ {
			f := a[i][p] / a[p][p]
			for k := p; k <= n; k++ {
				a[i][k] -= f * a[p][k]
			}
		}
	}
	c = make(tide.Constants, n)
	for i := n - 1; i >= 0; i-- {
		v := a[i][n]
		for k := i + 1; k < n; k++ {
			v -= a[i][k] * c[k]
		}
		c[i] = v / a[i][i]
	}
	for i := range c {
		c[i] = round4(c[i])
	}
	return c, true, nil
}

// round4 keeps four decimals, which is 0.1 mm.
func round4(x float64) float64 { return math.Round(x*1e4) / 1e4 }
