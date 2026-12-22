// Package weather reads the rain a weather model forecast, from Open-Meteo's archive of
// earlier model runs (https://open-meteo.com/en/docs/previous-runs-api).
//
// The forecast uses the rain expected between the time it is made and the sample. To
// test that honestly, the backtest needs what was forecast before each sample, not what
// fell: the archive keeps, for every hour, the forecast made about a day before
// (precipitation_previous_day1). It starts in February 2024. A live forecast reads the
// same quantity for the day ahead, so it sees what the backtest saw.
package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/httpx"
)

// DefaultBaseURL is the archive of earlier runs.
const DefaultBaseURL = "https://previous-runs-api.open-meteo.com/v1/forecast"

// Model is the weather model read: ECMWF's IFS at 0.25°, whose archive of runs a day
// ahead is complete from 2024. The Met Office model has no such archive there.
const Model = "ecmwf_ifs025"

// GridDeg is the model's grid spacing. Sites in one cell share a forecast.
const GridDeg = 0.25

// Client talks to the archive.
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
}

// New returns a Client pointed at the live archive.
func New() *Client {
	return &Client{BaseURL: DefaultBaseURL, HTTPClient: &http.Client{Timeout: 120 * time.Second}}
}

// Hourly is a series of hourly rain totals in mm, each over the hour ending at its time.
type Hourly struct {
	Start time.Time  `json:"start"` // UTC; the end of the first hour
	MM    []*float64 `json:"mm"`    // nil where the archive has no forecast
}

// Cell rounds a position to the model's grid.
func Cell(lat, long float64) (float64, float64) {
	r := func(v float64) float64 { return math.Round(v/GridDeg) * GridDeg }
	return r(lat), r(long)
}

// DayBefore returns the rain forecast about a day ahead for each hour of the UTC days
// from first to last, at the grid cell holding lat, long.
func (c *Client) DayBefore(ctx context.Context, lat, long float64, first, last time.Time) (Hourly, error) {
	lat, long = Cell(lat, long)
	q := url.Values{}
	q.Set("latitude", fmt.Sprint(lat))
	q.Set("longitude", fmt.Sprint(long))
	q.Set("hourly", "precipitation_previous_day1")
	q.Set("models", Model)
	q.Set("start_date", first.UTC().Format(time.DateOnly))
	q.Set("end_date", last.UTC().Format(time.DateOnly))
	q.Set("timezone", "UTC")
	body, err := httpx.Get(ctx, c.HTTPClient, "open-meteo", c.BaseURL+"?"+q.Encode())
	if err != nil {
		return Hourly{}, err
	}
	return decode(body)
}

func decode(body []byte) (Hourly, error) {
	var raw struct {
		Hourly struct {
			Time []string   `json:"time"`
			Rain []*float64 `json:"precipitation_previous_day1"`
		} `json:"hourly"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Hourly{}, fmt.Errorf("open-meteo: %w", err)
	}
	h := raw.Hourly
	if len(h.Time) == 0 || len(h.Time) != len(h.Rain) {
		return Hourly{}, fmt.Errorf("open-meteo: %d times for %d values", len(h.Time), len(h.Rain))
	}
	start, err := time.Parse("2006-01-02T15:04", h.Time[0])
	if err != nil {
		return Hourly{}, fmt.Errorf("open-meteo: %w", err)
	}
	return Hourly{Start: start, MM: h.Rain}, nil
}

// Covers reports whether the series runs over the instants from first to last.
func (h Hourly) Covers(first, last time.Time) bool {
	end := h.Start.Add(time.Duration(len(h.MM)-1) * time.Hour)
	return len(h.MM) > 0 && !first.Before(h.Start.Add(-time.Hour)) && !last.After(end)
}

// Total is the forecast rain over the hours that overlap the interval from one instant
// to another: from 07:30 to 11:45, say, it adds the hours ending at 08:00 to 12:00.
// An empty interval holds no rain. ok is false if any of those hours has no forecast.
func (h Hourly) Total(from, to time.Time) (mm float64, ok bool) {
	if !to.After(from) {
		return 0, true
	}
	first := int(math.Floor(from.Sub(h.Start).Hours())) + 1
	last := int(math.Ceil(to.Sub(h.Start).Hours()))
	if first < 0 || last >= len(h.MM) {
		return 0, false
	}
	for k := first; k <= last; k++ {
		if h.MM[k] == nil {
			return 0, false
		}
		mm += *h.MM[k]
	}
	return mm, true
}
