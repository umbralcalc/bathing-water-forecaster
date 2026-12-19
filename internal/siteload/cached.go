package siteload

import (
	"fmt"
	"path/filepath"

	"github.com/umbralcalc/bathing-water-forecaster/internal/forecast"
)

// CachedSites reads every site already in cacheDir, in sampling-point order and
// with known gauge faults excluded, without touching the network.
func CachedSites(cacheDir string, window int) ([]forecast.Site, error) {
	paths, err := filepath.Glob(filepath.Join(cacheDir, "*.json"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no cached sites in %s; run `make data` first", cacheDir)
	}
	sites := make([]forecast.Site, 0, len(paths))
	for _, path := range paths {
		e, ok := readEntry(path, window)
		if !ok {
			return nil, fmt.Errorf("unusable cache entry %s", path)
		}
		sites = append(sites, e.Site)
	}
	return sites, nil
}
