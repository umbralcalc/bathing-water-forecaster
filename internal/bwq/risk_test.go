package bwq

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestParseRiskPredictions(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "risk-prediction.json"))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	items, err := decodeItems(b)
	if err != nil {
		t.Fatalf("decodeItems: %v", err)
	}
	if len(items) == 0 {
		t.Fatal("no risk predictions in fixture")
	}
	var r rawRisk
	if err := json.Unmarshal(items[0], &r); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	p := r.toRiskPrediction()
	if p.SamplePoint != "04700" {
		t.Errorf("samplePoint = %q, want 04700", p.SamplePoint)
	}
	if p.Date.IsZero() {
		t.Error("predictedOn date should parse")
	}
	if p.Level != RiskNormal && p.Level != RiskIncreased && p.Level != RiskUnknown {
		t.Errorf("unexpected risk level %v", p.Level)
	}
	if p.PredictedIE == nil || *p.PredictedIE != 13.868 {
		t.Errorf("predicted enterococci = %v, want 13.868", p.PredictedIE)
	}
	if !p.Forecast() || p.Warning() {
		t.Errorf("%q should be a forecast without a warning", p.Comment)
	}
}

func TestWarningExcludesIncidents(t *testing.T) {
	for _, c := range []struct {
		level             RiskLevel
		comment           string
		warning, forecast bool
	}{
		{RiskIncreased, "Advice against bathing: pollution risk warning", true, true},
		{RiskIncreased, "Risk of reduced water quality due to sewage", false, false},
		{RiskIncreased, "Advice against bathing: pollution incident", false, false},
		{RiskNormal, "No warnings in place", false, true},
		{RiskNormal, "No pollution incidents reported", false, false},
	} {
		p := RiskPrediction{Level: c.level, Comment: c.comment}
		if p.Warning() != c.warning || p.Forecast() != c.forecast {
			t.Errorf("%q: warning %v, forecast %v; want %v, %v", c.comment, p.Warning(), p.Forecast(), c.warning, c.forecast)
		}
	}
}

func TestParseRiskLevel(t *testing.T) {
	cases := map[string]RiskLevel{
		"http://environment.data.gov.uk/def/bwq-stp/normal":    RiskNormal,
		"http://environment.data.gov.uk/def/bwq-stp/increased": RiskIncreased,
		"http://environment.data.gov.uk/def/bwq-stp/unknown":   RiskUnknown,
	}
	for uri, want := range cases {
		if got := parseRiskLevel(uri); got != want {
			t.Errorf("parseRiskLevel(%q) = %v, want %v", uri, got, want)
		}
	}
}
