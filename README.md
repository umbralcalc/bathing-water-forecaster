# bathing-water-forecaster

A calibrated forecaster for bathing-water pollution exceedances at the ~451
designated bathing waters of England, built on Environment Agency open data and
the [stochadex](https://github.com/umbralcalc/stochadex) simulation engine. For
each site it estimates the probability that the next routine in-season sample will
exceed an *E. coli* cut-off of 500 per 100 ml, commits that probability before the
sample is taken, and scores itself openly against the right baselines — including
the EA's own operational forecast.

The point of the project is **calibration, not accuracy**: a probability you can
trust, for every designated site, with the honest result stated up front.

## The honest headline

1. **The per-site forecast is at its attainable skill ceiling.** Exceedances are
   rare (~2–3% of samples) and the truth is observed only weekly and heavily
   censored, so the predictable signal is small and mostly captured by one
   covariate — 2-day antecedent rainfall. A cross-validated "fair oracle" shows
   the apparent gap to a perfect-hindsight model is mostly *unattainable
   over-fitting*; more covariates, recency weighting and coefficient pooling each
   recover little or nothing.
2. **One thing genuinely adds out-of-sample skill: a shared regional anomaly,
   inferred by sequential Monte Carlo.** Knowing how the rest of the coast is doing
   *this week* — information a per-site model cannot see — improves a held-out
   site's forecast. It is the only lever here that beats the per-site ceiling.

## The model

The latent log-concentration is Gaussian (log-normal counts — the family the rBWD
classification itself uses):

```
log c = baseline + season(day-of-year) + β·antecedent-rain  (+ λ·regional-anomaly)
P(exceed) = P(log c > log threshold)
```

- **Censoring is first-class.** Most counts are `< reporting limit`; the likelihood
  treats them as interval observations (density / CDF / survival terms), proven by
  synthetic parameter recovery. Ignoring it is invisible to accuracy but wrecks
  calibration (see results).
- Fit per site by maximum likelihood; baselines and slopes **partially pooled**
  toward regional/national means by empirical Bayes.
- Also expressed as a **stochadex partition graph** (`internal/compose`) that
  reproduces the regression to machine precision and makes each component a
  separately-attributable series; the regional anomaly is an Ornstein–Uhlenbeck
  partition inferred by a **particle filter** (`internal/anomaly`).

Data sources and the verified EA API surface are in [SOURCES.md](SOURCES.md).

## Results

All scores are out-of-sample, using rain that had fallen before each sample was
taken. Site counts differ by analysis and are given in the table.

| finding | result |
|---|---|
| **Censoring matters, invisibly** (437 sites) | ignoring it (~61% censored) barely moves Brier but worsens **log-loss +21.8%** |
| **Beats the naive baselines** (437 sites) | backtest log-loss **0.086** vs base-rate 0.111 vs "did it rain" 0.121 |
| **vs the EA flag** (4 EA-forecast sites, 902 samples) | level on Brier (0.023 each), **better on log-loss (0.093 vs 0.149)**; 13 of 22 exceedances landed on days the EA called `normal` |
| **Pooling** (422 sites) | neutral for data-rich sites, helps the sparse ones very slightly (log-loss 0.149 → 0.148) |
| **Skill ceiling** (138 sites) | a cross-validated fair oracle scores *worse than climatology* — ~215% of the apparent gap is over-fitting; the model already sits at the attainable frontier |
| **Regional anomaly (SMC)** (up to 220 sites) | over **48,780 leave-one-out forecasts**, conditioning on the inferred anomaly improves log-loss **−3.1%** |

Earlier versions of these results used the rainfall total dated with the sample's own
day, most of which falls after the sample, and included readings from a faulty gauge.
Correcting both improved the backtest log-loss from 0.090 to 0.086 and reduced the
regional anomaly's gain from −4.0% to −3.1% (see [SOURCES.md](SOURCES.md)).

The particle filter recovers a synthetic latent trajectory at correlation 0.86
from partly-censored data.

## Dashboard

The interactive map and the per-site explorer are part of the blog post
[What is the probability of bathing water pollution across England?](https://umbralcalc.github.io/posts/what_is_the_probability_of_bathing_water_pollution_across_england.html).
The post computes everything client-side from the fitted coefficients this
repository exports, so a refit only has to replace one file in the blog's
repository, `data/bathing-water-forecaster.json`.

Refit and write that file in one command (cached per site under `data/raw/`, so
re-runs are fast — only sites whose cache is stale hit the network):

```bash
make data                                    # blog checked out alongside this repo
make data BLOG=path/to/umbralcalc.github.io  # or somewhere else
```

Then review the change in the blog's repository and publish it from there. The
export refuses to replace the file if it has lost more than 10% of its sites, as
happens when a run is throttled. `make data-refresh` forces a full refetch;
`make help` lists every target.

The post states the 2-day rainfall window (the last two 09:00–09:00 rain days
complete before the sample) and the form of the model itself, so
edit it as well if either of those changes.

### Rainfall plots

The post's two interactive rainfall plots are generated here as well:

```bash
make plots   # reads the cache that `make data` fills; no network
```

This writes `embeds/rainfall-by-month.md` (quartiles of rainfall by calendar month)
and `embeds/rain-lag-by-site.md` (each site's rank correlation with rain on each of
the 14 days before sampling), with the same rainfall filters as the model. Each file
is one HTML block: paste it over the matching block in the post. The page code is in
`cmd/export-plots/templates/`; edit it there, not in `embeds/`.

## Using it

```bash
go build ./...
go test ./...
```

Every analysis command takes `-points a,b,c` or `-all -limit N`:

```bash
go run ./cmd/fit-site        -point 04700   # fit one site, print the model
go run ./cmd/explain         -point 04700   # decompose a forecast (Shapley)
go run ./cmd/exceedance-backtest -all       # expanding-window backtest vs baselines
go run ./cmd/vs-ea-prediction    -all       # head-to-head vs the EA flag
go run ./cmd/censoring-ablation  -all       # cost of ignoring censoring
go run ./cmd/skill-ceiling       -all       # predictable vs irreducible skill
go run ./cmd/close-gap           -all       # fair-oracle decomposition
go run ./cmd/anomaly-smc         -all       # the cross-site SMC result
```

The proof-of-commit loop (`forecast` → `resolve`) commits each site's `P(exceed)`
to `data/predictions/` before the sample and settles it after, with no-leakage
checks; pass `-as-of` a past date to exercise it on history.

## Repo structure

```
cmd/                 one binary per analysis / pipeline step
internal/
  bwq/               EA Bathing Water Quality + RiskPrediction client (censoring, dedup, sites)
  hydro/             EA Hydrology rainfall client
  catchment/         site → gauge linkage, antecedent / lagged rainfall
  exceedance/        censored log-count likelihood, regression, attribution
  pooling/           empirical-Bayes partial pooling
  forecast/          proof-of-commit ledger, censoring-aware resolution, scoring
  compose/           stochadex partition composition (incl. the OU anomaly)
  anomaly/           particle filter for the shared regional factor
  siteload/          site assembly + on-disk cache
embeds/              generated plots to paste into the blog post (`make plots`)
data/
  raw/               cached pulls (gitignored)
  predictions/       committed forecasts (the proof-of-commit ledger)
SOURCES.md  README.md
```

## Limitations

Sampling-limited — skill is capped by weekly, censored, rare-event observation,
and the model over-predicts in its rare high-probability forecasts. The usable
record starts in 2012: earlier samples have no *E. coli* count. A single determinand
and threshold (*E. coli* > 500) so far; that threshold is a working single-sample
cut-off, not a statutory limit, since the legal standards are percentiles over many
samples and differ for inland waters (see [SOURCES.md](SOURCES.md)). The anomaly is inferred with
fixed, lightly-calibrated process parameters. Proof-of-commit is demonstrated
retrospectively rather than from a live accumulating ledger.

## Attribution

Contains public sector information from the Environment Agency (Bathing Water
Quality, Hydrology and RiskPrediction APIs) licensed under the
Open Government Licence v3.0. This is a non-commercial public-interest
methodological exercise, is not affiliated with or endorsed by the Environment
Agency, and is **not an official source of advice on bathing-water safety** — for
that, consult the EA's
[Swimfo](https://environment.data.gov.uk/bwq/profiles/) service.
