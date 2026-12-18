package hydro

import "time"

// gaugeFault is a period when a gauge's daily totals are known to be wrong,
// though individually below MaxDailyRainfallMM and not flagged by the API.
type gaugeFault struct {
	label    string
	from, to string // inclusive, YYYY-MM-DD
}

// knownFaults were found by comparing each gauge's monthly totals with its
// nearest neighbours, using rainfall alone (never forecast scores).
var knownFaults = []gaugeFault{
	// 965–2081 mm a month in autumn 2022 against 108–237 mm nearby; the months
	// at either end read far too low.
	{"Trebrownbridge Blackadon", "2022-08-01", "2023-09-30"},
	// 1051 mm in the month against 66 mm nearby.
	{"Ferry", "2015-09-01", "2015-09-30"},
}

// ExcludeKnownFaults marks readings inside a known fault period of the named
// gauge as invalid, in place, and returns the slice.
func ExcludeKnownFaults(label string, readings []Reading) []Reading {
	for _, f := range knownFaults {
		if f.label != label {
			continue
		}
		from, _ := time.Parse("2006-01-02", f.from)
		to, _ := time.Parse("2006-01-02", f.to)
		end := to.AddDate(0, 0, 1)
		for i, r := range readings {
			if !r.Date.Before(from) && r.Date.Before(end) {
				readings[i].Valid = false
			}
		}
	}
	return readings
}
