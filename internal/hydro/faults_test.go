package hydro

import (
	"testing"
	"time"
)

func TestUsableRejectsImpossibleReadings(t *testing.T) {
	for _, tc := range []struct {
		r    Reading
		want bool
	}{
		{Reading{Value: 0, Valid: true}, true},
		{Reading{Value: MaxDailyRainfallMM, Valid: true}, true},
		{Reading{Value: 712, Valid: true}, false},
		{Reading{Value: -1, Valid: true}, false},
		{Reading{Value: 5, Valid: false}, false},
	} {
		if got := tc.r.Usable(); got != tc.want {
			t.Errorf("%+v Usable = %v, want %v", tc.r, got, tc.want)
		}
	}
}

func TestKnownFaultsHaveValidDates(t *testing.T) {
	for _, f := range knownFaults {
		from, err1 := time.Parse("2006-01-02", f.from)
		to, err2 := time.Parse("2006-01-02", f.to)
		if err1 != nil || err2 != nil || to.Before(from) {
			t.Errorf("bad fault period: %+v", f)
		}
	}
}

func TestExcludeKnownFaults(t *testing.T) {
	make := func() []Reading {
		var rs []Reading
		for _, d := range []string{"2015-08-31", "2015-09-01", "2015-09-30", "2015-10-01"} {
			tm, _ := time.Parse("2006-01-02", d)
			rs = append(rs, Reading{Date: tm, Value: 1, Valid: true})
		}
		return rs
	}
	want := []bool{true, false, false, true}
	for i, r := range ExcludeKnownFaults("Ferry", make()) {
		if r.Valid != want[i] {
			t.Errorf("Ferry %s valid = %v, want %v", r.Date.Format("2006-01-02"), r.Valid, want[i])
		}
	}
	for _, r := range ExcludeKnownFaults("Berwick", make()) {
		if !r.Valid {
			t.Errorf("other gauges must be untouched, lost %s", r.Date.Format("2006-01-02"))
		}
	}
}
