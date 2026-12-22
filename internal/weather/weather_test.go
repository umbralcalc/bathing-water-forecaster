package weather

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDayBeforeReadsHourEndings(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		w.Write([]byte(`{"hourly":{"time":["2025-07-01T00:00","2025-07-01T01:00","2025-07-01T02:00","2025-07-01T03:00"],
			"precipitation_previous_day1":[0.5,1,null,2]}}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	day := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	h, err := c.DayBefore(context.Background(), 50.62, -3.41, day, day)
	if err != nil {
		t.Fatal(err)
	}
	if want := "latitude=50.5&longitude=-3.5"; !strings.Contains(query, want) {
		t.Errorf("query %q should ask for the grid cell, %s", query, want)
	}
	at := func(h, m int) time.Time { return time.Date(2025, 7, 1, h, m, 0, 0, time.UTC) }

	// 00:30 to 01:15 touches the hours ending 01:00 and 02:00, and the latter has none.
	if _, ok := h.Total(at(0, 30), at(1, 15)); ok {
		t.Error("an hour without a forecast should make the total unknown")
	}
	// 23:30 the day before to 00:45: the hours ending 00:00 and 01:00.
	if mm, ok := h.Total(at(0, 0).Add(-30*time.Minute), at(0, 45)); !ok || mm != 1.5 {
		t.Errorf("total = %v, %v; want 1.5", mm, ok)
	}
	// 02:00 to 03:00 exactly is the hour ending 03:00.
	if mm, ok := h.Total(at(2, 0), at(3, 0)); !ok || mm != 2 {
		t.Errorf("total = %v, %v; want 2", mm, ok)
	}
	if mm, ok := h.Total(at(3, 0), at(1, 0)); !ok || mm != 0 {
		t.Errorf("an empty interval should hold no rain, got %v, %v", mm, ok)
	}
	if _, ok := h.Total(at(2, 0), at(4, 0)); ok {
		t.Error("an interval past the series should be unknown")
	}
	if !h.Covers(at(0, 0), at(3, 0)) || h.Covers(at(0, 0), at(5, 0)) {
		t.Error("Covers is wrong at the end of the series")
	}
}
