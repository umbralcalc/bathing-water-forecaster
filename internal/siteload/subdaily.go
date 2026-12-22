package siteload

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/forecast"
	"github.com/umbralcalc/bathing-water-forecaster/internal/hydro"
)

// ErrNoSubDaily is returned for a site whose gauge has no 15-minute rainfall series.
var ErrNoSubDaily = errors.New("the gauge has no 15-minute rainfall")

const step = 15 * time.Minute

// noMeasure marks a cached site whose gauge has no 15-minute series.
const noMeasure = "none"

// SubDailyMeasure finds the 15-minute rainfall measure of the gauge a site was linked
// to. The site records only the gauge's name, so this looks the gauge up again.
func SubDailyMeasure(ctx context.Context, hy *hydro.Client, site forecast.Site, distKm float64) (string, error) {
	stations, err := hy.NearbyStations(ctx, "rainfall", site.Lat, site.Long, distKm)
	if err != nil {
		return "", err
	}
	for _, s := range stations {
		if s.Label != site.Gauge {
			continue
		}
		if m, ok := s.SubDailyRainfall(); ok {
			return m.ID, nil
		}
		return "", ErrNoSubDaily
	}
	return "", fmt.Errorf("gauge %q not found within %g km", site.Gauge, distKm)
}

// neededDays lists the days whose 15-minute readings windows of `window` days ending at
// each of times can touch. The times are clock times; a day either side is enough
// for the shift to GMT.
func neededDays(times []time.Time, window int) []time.Time {
	seen := map[time.Time]bool{}
	var out []time.Time
	for _, t := range times {
		end := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		for d := -window - 1; d <= 1; d++ {
			if day := end.AddDate(0, 0, d); !seen[day] {
				seen[day] = true
				out = append(out, day)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Before(out[j]) })
	return out
}

// SubDailyRain fetches the 15-minute readings that windows of site.WindowDays days
// ending at each of times need, one request per year.
func SubDailyRain(ctx context.Context, hy *hydro.Client, measure string, days []time.Time) ([]hydro.Reading, error) {
	want := map[time.Time]bool{}
	for _, d := range days {
		want[d] = true
	}
	var out []hydro.Reading
	for i := 0; i < len(days); {
		j := i
		for j < len(days) && days[j].Year() == days[i].Year() {
			j++
		}
		readings, err := hy.SubDailyReadings(ctx, measure, days[i], days[j-1].AddDate(0, 0, 1))
		if err != nil {
			return nil, err
		}
		for _, r := range readings {
			d := r.Date.Truncate(24 * time.Hour)
			if want[d] {
				out = append(out, r)
			}
		}
		i = j
	}
	return out, nil
}

// SubDailyLive fetches, without a cache, the 15-minute readings that windows ending at
// each of times need, for a forecast.
func SubDailyLive(ctx context.Context, hy *hydro.Client, site forecast.Site, times []time.Time, distKm float64) ([]hydro.Reading, error) {
	m, err := SubDailyMeasure(ctx, hy, site, distKm)
	if err != nil {
		return nil, err
	}
	return SubDailyRain(ctx, hy, m, neededDays(times, site.WindowDays))
}

// subDailyEntry is the cache of one site's 15-minute readings: for each day fetched,
// one value per 15 minutes from midnight GMT, null where there is none.
type subDailyEntry struct {
	Measure string                `json:"measure"`
	Days    map[string][]*float64 `json:"days"`
}

// SubDailyCached is SubDailyRain for a cached site, keeping the readings in cacheDir
// and fetching only days not already there. Days without readings are cached as empty,
// so that they are not asked for again.
func SubDailyCached(ctx context.Context, hy *hydro.Client, site forecast.Site, times []time.Time, distKm float64, cacheDir string) ([]hydro.Reading, error) {
	path := filepath.Join(cacheDir, site.Point+".json")
	e := subDailyEntry{Days: map[string][]*float64{}}
	if b, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(b, &e) != nil || e.Days == nil {
			e = subDailyEntry{Days: map[string][]*float64{}}
		}
	}
	days := neededDays(times, site.WindowDays)
	var missing []time.Time
	for _, d := range days {
		if _, ok := e.Days[d.Format(time.DateOnly)]; !ok {
			missing = append(missing, d)
		}
	}
	if len(missing) > 0 {
		if e.Measure == "" {
			m, err := SubDailyMeasure(ctx, hy, site, distKm)
			switch {
			case errors.Is(err, ErrNoSubDaily):
				m = noMeasure
			case err != nil:
				return nil, err
			}
			e.Measure = m
		}
		var readings []hydro.Reading
		if e.Measure != noMeasure {
			var err error
			if readings, err = SubDailyRain(ctx, hy, e.Measure, missing); err != nil {
				return nil, err
			}
		}
		perDay := int(24 * time.Hour / step)
		for _, d := range missing {
			e.Days[d.Format(time.DateOnly)] = make([]*float64, perDay)
		}
		for _, r := range readings {
			day := e.Days[r.Date.Format(time.DateOnly)]
			if i := int(r.Date.Sub(r.Date.Truncate(24*time.Hour)) / step); day != nil && r.Valid && i < perDay {
				v := r.Value
				day[i] = &v
			}
		}
		if err := writeAtomic(path, e); err != nil {
			return nil, err
		}
	}
	var out []hydro.Reading
	for _, d := range days {
		for i, v := range e.Days[d.Format(time.DateOnly)] {
			if v != nil {
				out = append(out, hydro.Reading{Date: d.Add(time.Duration(i) * step), Value: *v, Valid: true})
			}
		}
	}
	return out, nil
}

func writeAtomic(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
