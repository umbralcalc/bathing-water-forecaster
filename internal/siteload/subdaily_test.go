package siteload

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/umbralcalc/bathing-water-forecaster/internal/forecast"
	"github.com/umbralcalc/bathing-water-forecaster/internal/hydro"
)

// gaugeServer serves one gauge, Seaview, whose 15-minute series reads 0.25 mm in every
// quarter hour. It counts the requests for readings.
func gaugeServer(t *testing.T, reads *atomic.Int32) *hydro.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/id/stations"):
			fmt.Fprint(w, `{"items":[{"notation":"g1","label":"Seaview","lat":50,"long":-1,"measures":[
				{"@id":"http://x/hydrology/id/measures/g1-rainfall-t-86400-mm-qualified","parameter":"rainfall","period":86400},
				{"@id":"http://x/hydrology/id/measures/g1-rainfall-t-900-mm-qualified","parameter":"rainfall","period":900}]}]}`)
		case strings.HasSuffix(r.URL.Path, "/g1-rainfall-t-900-mm-qualified/readings"):
			reads.Add(1)
			from, _ := time.Parse(time.DateOnly, r.URL.Query().Get("mineq-date"))
			to, _ := time.Parse(time.DateOnly, r.URL.Query().Get("max-date"))
			var items []string
			for t := from; t.Before(to); t = t.Add(15 * time.Minute) {
				items = append(items, fmt.Sprintf(`{"date":%q,"dateTime":%q,"value":0.25}`, t.Format(time.DateOnly), t.Format("2006-01-02T15:04:05")))
			}
			fmt.Fprintf(w, `{"items":[%s]}`, strings.Join(items, ","))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	hy := hydro.New()
	hy.BaseURL = srv.URL
	return hy
}

func TestSubDailyCachedFetchesOnce(t *testing.T) {
	var reads atomic.Int32
	hy := gaugeServer(t, &reads)
	site := forecast.Site{Point: "01234", Gauge: "Seaview", Lat: 50, Long: -1, WindowDays: 3}
	morning := time.Date(2025, 7, 10, 7, 30, 0, 0, time.UTC)
	dir := t.TempDir()

	for run := 0; run < 2; run++ {
		readings, err := SubDailyCached(context.Background(), hy, site, []time.Time{morning}, 15, dir)
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		site.SubDaily = readings
		rain, ok := site.RainAt(morning)
		if !ok || rain[2] != 72*4*0.25 {
			t.Fatalf("run %d: rain = %v, %v; want 72 mm over three days", run, rain, ok)
		}
	}
	if n := reads.Load(); n != 1 {
		t.Errorf("%d requests for readings, want 1: the second run should use the cache", n)
	}
}
