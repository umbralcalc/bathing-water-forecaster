// Command export-plots regenerates the interactive rainfall plots shown in the
// blog post, as HTML blocks to paste into its Markdown:
//
//   - rainfall-by-month.md: quartiles of rainfall by calendar month
//   - rain-lag-by-site.md: each site's rank correlation with rain 1 to 14 days
//     before the sample
//
// It reads the site cache that `make data` fills and applies the same rainfall
// filters as the model (impossible readings and known gauge faults).
package main

import (
	"embed"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/umbralcalc/bathing-water-forecaster/internal/siteload"
)

//go:embed templates/*.md
var templates embed.FS

func main() {
	cacheDir := flag.String("cache", "data/raw/sites", "directory of cached site pulls")
	out := flag.String("out", "embeds", "output directory")
	minSamples := flag.Int("min-samples", 100, "leave a site off the lag plot below this many usable samples")
	flag.Parse()

	sites, err := siteload.CachedSites(*cacheDir, lagDays)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}

	months, err := monthlyRainfall(sites)
	if err != nil {
		log.Fatal(err)
	}
	write(*out, "rainfall-by-month.md", months.values())

	lags := lagCorrelations(sites, *minSamples)
	if len(lags.sites) == 0 {
		log.Fatalf("no site has %d usable samples", *minSamples)
	}
	write(*out, "rain-lag-by-site.md", lags.values())
	log.Printf("%d gauges; %d sites on the lag plot, %d left out with under %d usable samples",
		months.gauges, len(lags.sites), lags.leftOut, *minSamples)
}

func write(dir, name string, values map[string]string) {
	text, err := fill(name, values)
	if err != nil {
		log.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("wrote %s", path)
}

var placeholder = regexp.MustCompile(`__[A-Z]+__`)

// fill puts the values into a template, failing if any placeholder has no value.
func fill(name string, values map[string]string) (string, error) {
	b, err := templates.ReadFile("templates/" + name)
	if err != nil {
		return "", err
	}
	var missing []string
	text := placeholder.ReplaceAllStringFunc(string(b), func(p string) string {
		v, ok := values[strings.Trim(p, "_")]
		if !ok {
			missing = append(missing, p)
		}
		return v
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("%s: no value for %v", name, missing)
	}
	return text, nil
}
