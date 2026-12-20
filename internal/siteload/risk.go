package siteload

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/umbralcalc/bathing-water-forecaster/internal/bwq"
)

// RiskCached returns the EA's risk-prediction history for one sampling point, from
// cacheDir if it is there and otherwise from the API, caching it. refresh always fetches.
func RiskCached(ctx context.Context, bw *bwq.Client, point, cacheDir string, refresh bool) ([]bwq.RiskPrediction, error) {
	path := filepath.Join(cacheDir, point+".json")
	if !refresh {
		if b, err := os.ReadFile(path); err == nil {
			var preds []bwq.RiskPrediction
			if json.Unmarshal(b, &preds) == nil {
				return preds, nil
			}
		}
	}
	preds, err := bw.RiskPredictions(ctx, point)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(preds)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return nil, err
	}
	// Write aside and rename, so that an interrupted run leaves no partial entry.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return nil, err
	}
	return preds, os.Rename(tmp, path)
}
