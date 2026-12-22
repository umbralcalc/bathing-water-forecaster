package siteload

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/weather"
)

// WeatherFrom is the first day of the archive of forecasts a day ahead.
var WeatherFrom = time.Date(2024, 2, 4, 0, 0, 0, 0, time.UTC)

// WeatherCached returns the rain forecast a day ahead over the days from WeatherFrom to
// last, at the grid cell holding lat, long. Cells are cached in cacheDir, and fetched
// again only when the cache ends before last.
func WeatherCached(ctx context.Context, c *weather.Client, lat, long float64, last time.Time, cacheDir string) (weather.Hourly, error) {
	cellLat, cellLong := weather.Cell(lat, long)
	path := filepath.Join(cacheDir, fmt.Sprintf("%.2f_%.2f.json", cellLat, cellLong))
	end := time.Date(last.Year(), last.Month(), last.Day(), 23, 0, 0, 0, time.UTC)
	if b, err := os.ReadFile(path); err == nil {
		var h weather.Hourly
		if json.Unmarshal(b, &h) == nil && h.Covers(WeatherFrom, end) {
			return h, nil
		}
	}
	h, err := c.DayBefore(ctx, cellLat, cellLong, WeatherFrom, last)
	if err != nil {
		return weather.Hourly{}, err
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return weather.Hourly{}, err
	}
	return h, writeAtomic(path, h)
}
