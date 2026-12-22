# bathing-water-forecaster

A calibrated forecaster for bathing-water pollution exceedances at the ~451
designated bathing waters of England, built on Environment Agency open data and
the [stochadex](https://github.com/umbralcalc/stochadex) simulation engine. For
each site it estimates the probability that the next routine in-season sample will
exceed a cut-off for either bacterium the EA counts — 500 *E. coli* or 200
intestinal enterococci per 100 ml — commits that probability before the
sample is taken, and scores itself openly against the right baselines — including
the EA's own operational forecast.

The point of the project is **calibration, not accuracy**: a probability you can
trust, for every designated site, with the honest result stated up front.

## The honest headline

1. **The per-site forecast is close to what its own inputs can give, but that is not the
   limit of what can be forecast.** Exceedances are
   rare (~5% of samples, ~2% for *E. coli* alone) and the truth is observed only weekly and heavily
   censored, so the predictable signal is small and mostly captured by one
   covariate — recent rainfall. A cross-validated "fair oracle" shows
   the apparent gap to a perfect-hindsight model is mostly *unattainable
   over-fitting*; more covariates, recency weighting and coefficient pooling each
   recover little or nothing. Better inputs are another matter: the EA's warnings, which
   also use wind, sunlight and the time of day, [catch more
   exceedances](#against-the-eas-own-warnings) than this model can from the rain known
   when they are issued. What also helps is not committing to one rain window:
   averaging the 1, 2 and 3-day models improves *E. coli* log-loss by about 3%. So
   do the **time of year** and, on the coast, the **tide**: together they improve
   log-loss by a further 5.5% at coastal sites when the hour is known, 4.1% when not.
2. **One thing genuinely adds out-of-sample skill: a shared regional anomaly,
   inferred by sequential Monte Carlo.** Knowing how the rest of the coast is doing
   *this week* — information a per-site model cannot see — improves a held-out
   site's forecast. It is the only lever here that uses anything beyond the site's
   own record.

## The model

The latent log-concentration is Gaussian (log-normal counts — the family the rBWD
classification itself uses):

```
log c = baseline + season(day-of-year) + β·f(antecedent-rain)  (+ λ·regional-anomaly)
P(exceed) = P(log c > log threshold)
```

*E. coli* and enterococci each get their own fit of this model. The chance that
either exceeds is the **larger of the two probabilities** (`forecast.EitherProb`):
they rise together so closely that this scored better than any allowance for
independence between them, both on seasons to 2020, where it was chosen, and on
2021–2026. Where nearly every enterococci count is below the detection limit there
is no usable fit, and the *E. coli* forecast stands alone.

Because the model predicts the whole distribution of each count, `forecast` also records
each bacterium's chance of a count above 10 (the usual detection limit), 100, 500 and
1,000 per 100 ml (`forecast.Levels`). `resolve` and `exceedance-backtest` score them, so
every sample tests the forecast, not just the rare exceedances. No single predicted count
is given: the likely range for one sample is too wide for it to mean much.

The forecast is the plain average of three such models per site, which use the rain
over the last 1, 2 and 3 complete rain days (`exceedance.FitAverage`). Sites really
do differ in how long rain matters, but exceedances are too rare to learn each
site's own window: backtested over the 2016–2026 seasons (416 sites, 62,470
forecasts), choosing a window per site made log-loss **2.6% worse** than a fixed
2-day window, while averaging the same three windows everywhere made it **2.7%
better**, in all 11 seasons. The averaging was found during that test, so later
seasons are its real confirmation.

A forecast made before the sample also uses the rain that has fallen since the last
complete rain day (`forecast.Site.RainAt`). Rain days end at 09:00 GMT, so a forecast
made at 07:30 would otherwise miss nearly a day of rain. It sums the gauge's 15-minute
readings over the last 24, 48 and 72 hours. The fits are unchanged: they are trained on
the rain days complete when each sample was taken, which end a few hours before it, as
the 15-minute windows do for a forecast that morning. `forecast` and `ea-verification`
use it; where the 15-minute readings have a gap, they fall back to complete rain days.

The rain still to fall before the sample enters in a second stage, the same at every site
(`forecast.Adjustment`). ECMWF's forecast made about a day before, read from Open-Meteo's
archive of model runs, gives the rain between the forecast and each hour the sample may be
taken, and `logit p' = −0.65 + 0.84·logit p + 0.66·log(1 + rain mm)`, where `p` is the
site models' chance of either exceedance. The weights were fitted by `ea-verification` on
forecasts made at 07:30 in 2024–2026, the seasons the archive covers; scored on each season
with weights from the other two, they improve log-loss by 1.8% (0.8% to 2.9%). Besides the
rain, the stage recalibrates: on a dry day it lowers the site models' probability by a
fifth to a quarter. Where the EA has published its predicted count for the day, `forecast`
also records the forecast combined with it (`forecast.WithEACount`). Both are in the
ledger next to the site models' own probability (`pSite`). The map on the blog still uses
the site models alone.

In the forecast, rain's effect levels off: `f(r) = 20·log(1 + r/20)` for a total of
`r` mm (`exceedance.RainEffect`), close to `r` for light rain. Pollution stops rising
after very heavy rain, so with a straight line the forecast after 40 mm or more in a
day averaged 56% when 26% exceeded; it now averages 41%. Of 13 levelling shapes,
this was one of the two best on seasons to 2020, and it improved log-loss on
2021–2026 by 1.1% (95% interval 0.2% to 2.4%). `go run ./cmd/calibration` shows what over-prediction is left.

The **time of year** enters as a smooth yearly curve (`forecast.Season`). Coastal sites
also use the tide: the **tidal range** (`tide.RelativeRange`), as counts run higher at
spring tides than at neaps, and the **tide level** at the hour of the sample
(`tide.RelativeLevel`), from low to high water. Counts run a little higher near high
water at the typical site, but the effect varies a lot and is reversed at some. All of
this is known for any date. One site's record is too short to settle effects this weak,
so each site's are held towards the typical site's by priors estimated from seasons to
2020. On 2021–2026, against rain alone:

| log-loss change (95% interval) | coastal, 427 sites | inland |
|---|---|---|
| time of year | −2.7% (−3.9% to −1.5%) | −3.5% (−7.3% to −0.1%) |
| tidal range | −1.4% (−2.5% to −0.2%) | – |
| both | −3.7% (−5.3% to −2.1%) | – |
| both and tide level, hour known | **−5.5%** (−7.1% to −3.8%) | – |
| both and tide level, hour unknown | −4.1% (−5.8% to −2.4%) | – |

With the hour known, tide level improved on the rest by 1.9% (1.3% to 2.5%), and helped in
all 14 seasons scored. The level turns over in hours, so this is the gain for someone
choosing when to swim. The next official sample's hour is not known, so `forecast`
averages over the hours from 10:00 to 15:00, when 84% of coastal samples are taken. That
leaves a gain of only 0.4% (0.0% to 0.8%), and on seasons to 2020 it was 0.3% worse.
`forecast` also has to use the tide of the commit date, so expect less the longer the
wait. The other backtests use the hour each sample was taken.

Time of year and tidal range together helped on the coast in all 14 seasons, though by
almost nothing in 2013. Inland the evidence is thinner: 1,821 samples, and four of
the 14 seasons got worse, two of them by more than 5%. Separate levels for each month in
place of the curve scored 0.6% worse on the coast to 2020 and 0.4% worse after, and a
curve with a second, half-yearly wave did no better either. A tidal-range slope fitted
freely at each site gained 1.2%, with an interval that includes no gain.
`go run ./cmd/covariate-backtest` reproduces the table.

The rain-window comparison above was made before rain's effect levelled off. The single 2-day analyses
below keep the straight line, `f(r) = r`.

`forecast`, `exceedance-backtest`, `vs-ea-prediction`, `explain` and
`export-dashboard` use the average, and so does `calibration`. All of them include the
time of year, the tide and the priors, so the published map shows the same model that
`forecast` commits. The other analyses, the stochadex partition
graph and the configs in `cfg/` study a single 2-day model.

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
| **Either bacterium** (448 sites, 84,570 samples) | 4.9% exceeded; backtest log-loss **0.157** vs base-rate 0.194 vs "did it rain" 0.209. The *E. coli* forecast alone scores 0.173 on the same outcomes |
| **Chance of a count above 10, 100, 500 and 1,000** (448 sites, 84,570 samples) | log-loss 9%, 13%, 16% and 18% lower than the site's own earlier rate for *E. coli*; 10%, 13%, 15% and 18% for enterococci. Forecasts run high in the tail: *E. coli* above 1,000 averaged 1.4% and 0.9% happened |
| **Time of year and tide** (427 coastal sites, 38,638 samples from 2021–2026) | log-loss **0.1570** with both, 0.1662 with rain alone; 0.1594 if the hour of the sample is not known |
| **Calibration, either bacterium** | forecasts under 20% averaged 3.4% and 3.6% exceeded; 20–40%: 27% and 26%; 60–80%: 68.5% and 58.9% |
| **Censoring matters, invisibly** (437 sites) | ignoring it (~61% censored) barely moves Brier but worsens **log-loss +21.8%** |
| **Beats the naive baselines** (448 sites) | backtest log-loss **0.083** vs base-rate 0.111 vs "did it rain" 0.120 |
| **Averaging rain windows** (448 sites) | log-loss **0.0832** vs 0.0875, 0.0847 and 0.0849 for the 1, 2 and 3-day windows alone, on the same 84,571 samples |
| **vs the EA's warnings** (196 EA-forecast sites, 18,479 samples) | the EA warned of 32% of exceedances; with as many warnings this model catches 30%, or **25% using only the rain known before the EA issues**. [Details below](#against-the-eas-own-warnings) |
| **Pooling** (422 sites) | neutral for data-rich sites, helps the sparse ones very slightly (log-loss 0.149 → 0.148) |
| **Skill ceiling** (138 sites) | a cross-validated fair oracle scores *worse than climatology* — ~215% of the apparent gap is over-fitting. This is the limit for rain and season fitted site by site, not for forecasting in general |
| **Regional anomaly (SMC)** (up to 220 sites) | over **48,780 leave-one-out forecasts**, conditioning on the inferred anomaly improves log-loss **−3.1%** |

The first four rows cover both bacteria and include the time of year and the tide, as does the
comparison with the EA; the rest are *E. coli* only, from before they were added. On its own exceedances (4.3% of samples) the
enterococci fit has a log-loss of 0.143.

### Against the EA's own warnings

`go run ./cmd/ea-verification` checks every pollution risk warning the EA issued before a
sample in 2021–2026, at the 196 sites it forecasts (18,479 samples). It replaces an earlier
comparison at four sites, which was too small and made this model look better than it is.

| | *E. coli* > 500 or enterococci > 200 | enterococci > 63, where the EA warns |
|---|---|---|
| samples that exceeded | 1,203 | 3,207 |
| exceedances the EA warned of | **32.1%** | **22.1%** |
| EA warnings followed by an exceedance | 34.4% | 63.1% |
| this model, given as many warnings | 29.8% (−2.2 points, −5.2 to +0.8) | 22.4% (+0.3, −0.9 to +1.5) |
| the same at 07:30, with the rain up to then | **27.8%** (−4.2, −7.1 to −1.0) | **21.9%** (−0.2, −1.5 to +1.0) |
| the same at 07:30, with only complete rain days | 25.1% (−7.0, −10.7 to −3.7) | 20.6% (−1.5, −2.8 to −0.1) |

Brackets are the difference from the EA, with 95% intervals over whole weeks. The EA issues at
about 08:40, so the rows at 07:30 are the fairer test. With the rain up to 07:30, which
the gauges' 15-minute readings gave for 99% of samples, **this model warns as well as the
EA's at the EA's own cut, but catches fewer exceedances at the cuts used here.** Rain days
alone, which end at 09:00 GMT the day before, left a gap nearly twice as wide. The model sees
one rain gauge, the season and the tide; the EA's also uses wind, sunlight, the time of day
and rainfall radar.

What it does offer:

- **It adds to the EA's forecast.** Combined with the warning and each site's past rate, it
  improves log-loss on 2024–2026 by 7.2% at 07:30 (4.4% to 9.9%), against 4.0% with
  complete rain days only. Since May 2024 the EA has also published the count it predicts,
  which ranks samples about as well as this model does at 07:30 (AUC 0.807 and 0.799; 0.747
  with complete rain days only). Combined with that count, the gain at 07:30 is 3.2% (1.6%
  to 5.0%).
- **It covers the sites the EA does not forecast.** At 270 such sites in 2024–2026, a cutoff
  set on 2021–2023 warned on 8.4% of samples, caught 52% of the 490 exceedances and was right 28%
  of the time; at 07:30, 8.5%, 52% and 27%. Much of that is knowing which sites are often bad: the past rate alone
  caught 51% by warning on 11.2%. Where the past rate is under 10%, the model caught
  25% and was right 17% of the time.

All of this is judged only on days when a sample was taken.

**What each change to the model did.** Rerunning the comparison with the changes added in
the order they were made, each forecast made at 07:30 with the rain up to then:

| model | either bacterium | enterococci > 63 | AUC (EA count 0.807) |
|---|---|---|---|
| 2-day rain, straight line, *E. coli* only | 21.4% (−10.6) | 16.5% (−5.6) | 0.725 |
| + average of 1, 2 and 3-day rain | 22.4% (−9.7) | 17.7% (−4.3) | 0.728 |
| + rain's effect levels off | 21.7% (−10.4) | 17.6% (−4.5) | 0.727 |
| + enterococci | 22.9% (−9.1) | 17.6% (−4.5) | 0.750 |
| + tidal range | 24.2% (−7.9) | 18.6% (−3.5) | 0.764 |
| + time of year | 26.7% (−5.4) | 21.3% (−0.8) | 0.785 |
| + tide level | 27.8% (−4.2) | 21.9% (−0.2) | 0.799 |

The first two columns are the exceedances caught with as many warnings as the EA, with the
difference from the EA in points. Each step's interval is about ±3 points, so single steps
are uncertain; the whole climb is not. Rain levelling off was meant to stop over-forecasting
after heavy rain, which this does not measure. Until the time of year was added, the
forecast added nothing to the EA's predicted count; now it improves its log-loss by 3.2%.
The switches for this were made in a scratch copy and are not in the repository.

**Closing the rest of the gap.** Knowing the rain that fell between 07:30 and the sample would
close it: added to the 07:30 forecast it catches 31.9%, against the EA's 32.1%. A weather
model's forecast of that rain recovers only part of it. Screened in the same way on 2024–2026
(the seasons with archived forecasts), only the rain forecast improved log-loss beyond its
interval. Rain falling at 07:30, wind, sunlight, the previous sample's counts and the flow of
nearby rivers did not. Scored by `ea-verification` with weights from the other seasons:

| 2024–2026, EA-forecast sites | either bacterium | enterococci > 63 |
|---|---|---|
| EA warnings | 35.8% | 25.7% |
| this model at 07:30 | 33.5% (−2.3, −8.0 to +1.5) | 25.3% (−0.3, −2.3 to +1.4) |
| adjusted for the rain forecast | 33.6% (−2.1, −6.0 to +2.2) | 24.8% (−0.9, −2.4 to +0.8) |
| the EA's count with this model and the rain forecast | **37.9%** (+1.8, −0.8 to +4.3) | |

The last row is on the 8,840 samples with a published count, where the EA's warnings caught
36.1%. So the rain forecast makes the probabilities better without catching more
exceedances, and this model alone still trails the EA's warnings slightly at the cuts used
here. Combined with the EA's published count, it catches more than the warnings do,
though the interval still includes no gain.

Earlier versions of these results used the rainfall total dated with the sample's own
day, most of which falls after the sample, and included readings from a faulty gauge.
Correcting both improved the backtest log-loss from 0.090 to 0.086 and reduced the
regional anomaly's gain from −4.0% to −3.1% (see [SOURCES.md](SOURCES.md)). Those
figures are for the single 2-day model in use at the time.

The particle filter recovers a synthetic latent trajectory at correlation 0.86
from partly-censored data.

## Dashboard

The interactive map and the per-site explorer are part of the blog post
[What is the probability of bathing water bacterial pollution across England?](https://umbralcalc.github.io/posts/what_is_the_probability_of_bathing_water_bacterial_pollution_across_england.html).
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

The file holds each site's *E. coli* fit (`fits`) and, where usable, its enterococci
fit (`entFits`), with their cuts in `threshold` and `entThreshold`. The post takes
the larger of the two probabilities itself. `levels` lists the other counts to give each
bacterium's chance of exceeding: the same fits give them, with the level in place of the
cut. The post shows them in its site panel and offers them on the map.

The coefficients after the intercept are named in `covariates`. For coastal sites the file
also has the constants to work out the tide at any time (`tide`, a key into `tides`). The
post does that itself with a copy of the calculation in `internal/tide`, so change the two
together.

The post states the rain windows (the last 1, 2 and 3 complete 09:00–09:00 rain days
before the sample) and averages the three fits itself, so edit it as well if the
windows or the form of the model change, and publish the two together.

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
go run ./cmd/exceedance-backtest -cache data/raw/sites  # the same, from the cache
go run ./cmd/covariate-backtest             # what time of year and tide add (uses the cache)
go run ./cmd/fit-tides                      # refit the tidal constants (new sites only)
go run ./cmd/ea-verification                # how well the EA's warnings work, and this model beside them
go run ./cmd/vs-ea-prediction    -all       # the older comparison, with the flag as a probability
go run ./cmd/calibration                    # where it over-predicts, and why (uses the cache)
go run ./cmd/censoring-ablation  -all       # cost of ignoring censoring
go run ./cmd/skill-ceiling       -all       # predictable vs irreducible skill
go run ./cmd/close-gap           -all       # fair-oracle decomposition
go run ./cmd/anomaly-smc         -all       # the cross-site SMC result
```

The proof-of-commit loop (`forecast` → `resolve`) commits each site's `P(exceed)`
for either bacterium, and each one's own, to `data/predictions/` before the sample and settles it after, with no-leakage
checks; pass `-as-of` a past date to exercise it on history.

## Repo structure

```
cmd/                 one binary per analysis / pipeline step
internal/
  bwq/               EA Bathing Water Quality + RiskPrediction client (censoring, dedup, sites)
  hydro/             EA Hydrology rainfall client
  catchment/         site → gauge linkage, antecedent / lagged rainfall
  tide/              tidal range and level from embedded harmonic constants
  exceedance/        censored log-count likelihood, regression, attribution
  pooling/           empirical-Bayes partial pooling
  forecast/          proof-of-commit ledger, censoring-aware resolution, scoring
  compose/           stochadex partition composition (incl. the OU anomaly)
  anomaly/           particle filter for the shared regional factor
  siteload/          site assembly + on-disk cache
  weather/           Open-Meteo archive of weather-model rain forecasts
embeds/              generated plots to paste into the blog post (`make plots`)
data/
  raw/               cached pulls (gitignored)
  predictions/       committed forecasts (the proof-of-commit ledger)
SOURCES.md  README.md
```

## Limitations

Skill is limited by weekly, censored, rare-event observation. Wind, sunlight and river flow,
tried as inputs shared by all sites, added nothing; storm overflows are not used. Where the
EA forecasts, its warnings catch slightly more exceedances than this model's at the cuts used
here, and as many at its own. The rain-forecast stage was fitted and tested on only three
seasons, the ones the forecast archive covers. The model also over-predicts in its rare high-probability forecasts. The usable
record starts in 2012: earlier samples have no *E. coli* count. The cuts (*E. coli* > 500, enterococci > 200) are
working single-sample cut-offs, not statutory limits, since the legal standards are
percentiles over many samples and differ for inland waters (see
[SOURCES.md](SOURCES.md)). Only the forecast, backtest, calibration, EA comparison and
export cover both bacteria; the other analyses (censoring, pooling, skill ceiling,
regional anomaly) are still *E. coli* only. The anomaly is inferred with
fixed, lightly-calibrated process parameters. Proof-of-commit is demonstrated
retrospectively rather than from a live accumulating ledger.

## Attribution

Contains public sector information from the Environment Agency (Bathing Water
Quality, Hydrology and RiskPrediction APIs) licensed under the
Open Government Licence v3.0. Tidal constants were fitted to sea level from the
[Open-Meteo](https://open-meteo.com/) marine API, and rain forecasts are ECMWF's from
Open-Meteo's archive of model runs (both CC BY 4.0). This is a non-commercial public-interest
methodological exercise, is not affiliated with or endorsed by the Environment
Agency, and is **not an official source of advice on bathing-water safety** — for
that, consult the EA's
[Swimfo](https://environment.data.gov.uk/bwq/profiles/) service.
