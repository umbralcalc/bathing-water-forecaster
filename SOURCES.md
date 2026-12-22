# SOURCES

Data sources, their licences, and the **verified** API surface for the
bathing-water-forecaster. Everything here is Environment Agency open data under
the **Open Government Licence v3.0**, except the tide model (section 5) and the rain
forecasts (section 6). No source
needs an API key or registration.

Entries marked ✅ have been smoke-tested live against the API (see the
"Verified" notes). Entries marked ⏳ are planned/expected and not yet confirmed.

## Licence

Contains public sector information from the Environment Agency licensed under the
Open Government Licence v3.0
(`http://reference.data.gov.uk/id/open-government-licence`). The in-season dataset
self-declares this licence in its metadata.

---

## 1. Resolution layer — EA Bathing Water Quality API ✅

Epimorphics linked-data API (ELDA), base `https://environment.data.gov.uk`.
Content negotiation by extension: `.json`, `.csv`, `.ttl`, `.xml`. The `/doc/...`
prefix returns rendered items; the `/data/...` prefix returns dataset/cube
descriptions (and 400s on item-list queries — use `/doc/...` for items).

### In-season SampleAssessment feed (the forecast target) ✅

```
GET /doc/bathing-water-quality/in-season/sample.json?_pageSize=N
```

- Paging: `_pageSize`, `_page`. Sorting: `_sort=-sampleDateTime`.
- Per-site filter (dotted-path property filter — the working form):
  `?bwq_samplingPoint.samplePointNotation=36071`
  (the path-selector `/sample/point/36071.json` 404s; a bare `samplePointNotation`
  param returns 0 items.)

Verified item shape (point 36071, 2025-W35):

| Field | Example | Notes |
|---|---|---|
| `bwq_bathingWater.eubwidNotation` | `ukg2200-36071` | designated water id |
| `bwq_bathingWater.name._value` | `River Severn in Shrewsbury` | |
| `bwq_samplingPoint.samplePointNotation` | `36071` | the join key |
| `sampleDateTime.inXSDDateTime._value` | `2025-08-28T10:05:00` | |
| `sampleWeek.label` | `British Week:2025-W35` | |
| `escherichiaColiCount` | `150` | colony count /100ml |
| `escherichiaColiQualifier.countQualifierNotation` | `=` | **censoring flag** |
| `intestinalEnterococciCount` | `73` | |
| `intestinalEnterococciQualifier.countQualifierNotation` | `<` | **censoring flag** |
| `discountable` | `false` | boolean (abnormal-weather discount) |

**Censoring is real and dominant (verified).** `countQualifierNotation` ∈
`{ =, <, > }` mapping to actual / lessThan / greaterThan
(`def/bathing-water-quality/{actual,lessThan,greaterThan}`). In the 300
most-recent samples: E. coli `<`×180, `=`×119, `>`×1; enterococci `<`×193,
`=`×107. **>60% of observations are left-censored** ("below reporting limit").
Treating these as point values is not an option — the censored likelihood is
load-bearing (see `cmd/censoring-ablation`).

**Republished revisions — must dedupe (verified).** The same physical sample is
published multiple times under different `recordDate` values as the lab result is
confirmed/corrected — the item URI ends `.../date/20190614/time/101000/recordDate/
20210412`. Point 03600 returns 834 records for 785 distinct samples (4 revisions
of the 2019-06-14 sample alone). The client dedupes by (samplePoint,
sampleDateTime) keeping the latest `recordDate`; skipping this double-counts every
downstream statistic and the backtest.

**History depth — samples from 1988, *E. coli* only from 2012 (verified).**
Established sites return samples back to **1988** — e.g. points 03600/04200/04800/
10500/20100/30100/03700 each return **650–834** in-season samples spanning
1988-05 → 2026-06. Short records (point 36071: 44 samples from 2024; point 04220:
5 from 2026) are *newly-designated* sites, not a feed limitation.

The earlier samples do **not** extend the usable record, though. Across the
451-site cache, none of the ~181,000 samples before 2012 has an `escherichiaColiCount`.
Pre-2012 items checked at point 03600 instead carry `totalColiformCount` and
`faecalColiformCount`, the measures of the older directive, which the client does
not decode. The model and every backtest therefore use **2012 onwards**: of
287,173 cached samples, 105,826 have an *E. coli* count and 97,271 of those also
have complete, usable 2-day rainfall. (The `source` of the 1988 rows is a 2011 baseline
file, so they are a loaded historical series, not contemporaneous publication.)

**Abnormal-weather flag — use `discountable` (verified).** Recent items carry the
`discountable` boolean (a sample eligible to be discounted from the annual
classification under abnormal-situation rules, `def/.../AbnormalSituation`) and no
`abnormalWeatherException`. That older field does appear on the 1988 items checked
at point 03600. `discountable` is uniformly `false` across the 1000 most-recent
samples when checked, but `true` on 1,781 samples in the full cache. ⏳ Confirm its
semantics against those examples.
`SuspensionOfMonitoring` / `PollutionIncident` are not surfaced on the
in-season sample item — ⏳ locate them (likely separate concepts/endpoints).

### Thresholds — from the regulations, NOT an endpoint ✅

All `/{def,doc}/.../threshold` paths 404. The classification standards are in
[Schedule 5 of the Bathing Water Regulations 2013](https://www.legislation.gov.uk/uksi/2013/1675/schedule/5),
in cfu/100 ml:

| Water type | Determinand | Excellent (95th pct) | Good (95th pct) | Sufficient (90th pct) |
|---|---|---|---|---|
| Coastal / transitional | *E. coli* | 250 | 500 | 500 |
| Coastal / transitional | Intestinal enterococci | 100 | 200 | 185 |
| Inland | *E. coli* | 500 | 1,000 | 900 |
| Inland | Intestinal enterococci | 200 | 400 | 330 |

These are **percentile standards over a set of samples, not single-sample limits**.
The project's *E. coli* > 500 and enterococci > 200 cuts (the `-threshold` and
`-ent-threshold` defaults) are working single-sample cut-offs. They borrow the
coastal Good values and are applied to every site, inland ones included.

### Annual ComplianceAssessment — TWO cubes, two regimes (verified) ✅

The annual ground truth splits across two datasets by classification regime.
Both filter by `?bwq_samplingPoint.samplePointNotation=NNNNN` and carry the
sampling point's **lat/long/easting/northing** (directly useful for catchment
linkage, check #2).

- **Historic EEC-directive** — `GET /doc/bathing-water-quality/compliance.json`.
  Years **1988–2014**. Codes (`def/bathing-water-quality/{I,G,F,C}`):
  `I` Minimum (Imperative), `G` Higher (Guideline), `F` Fail, `C` Closed.
  *Not* the rBWD 4-class system — do not use for the season-class projection
  target; useful only as long-run context.
- **Modern rBWD 4-class** — `GET /doc/bathing-water-quality/compliance-rBWD.json`.
  Years **2015–2025** (latest = 2025, ~400 sites). Codes
  (`def/bwq-cc-2015/{1,2,3,4,11}`): **`1` Excellent, `2` Good, `3` Sufficient,
  `4` Poor**, `11` Closed. **This is the season-class projection ground truth.**
  2025 distribution (~400 sites): Excellent 287, Good 80, Poor 18, Sufficient 13,
  Closed 2 — i.e. exceedance/Poor is a *rare* outcome at the season level too,
  reinforcing the rare-event framing.

Sort with the nested key `_sort=-sampleYear.ordinalYear` (a bare `_sort=-sampleYear`
mis-sorts; year filters like `?sampleYear.ordinalYear=2024` return 0 — filter by
point or page, not by year).

---

## 2. Incumbent baseline — EA RiskPrediction (PRF) ✅

The official daily short-term pollution-risk flag. Used **only** as a head-to-head
comparison baseline (`cmd/ea-verification`, `cmd/vs-ea-prediction`), never as a model input.

`GET /doc/bathing-water-quality/stp-risk-prediction.json` (ELDA, same platform).
Per-site filter `?stp_samplingPoint.samplePointNotation=04700` (dotted-path, as on
the sample feed). Item fields: `stp_samplingPoint` (flat URI, point notation in the
trailing segment), `riskLevel` (`def/bwq-stp/{normal,increased,unknown}`),
`predictedOn` (the forecast day), `publishedAt` (disambiguates re-issues for a day),
`prfOriginType` (`PRF_PROVIDED`/`NON_PRF_SITE`/null),
`comment` (the public advice) and `dailyGmie` (the predicted count).

**Coverage (verified).** Cadence is **daily, 2013→2026**. `prfOriginType` is null on most
older rows, so use `comment` to tell whether a site is EA-forecast: forecast sites say "No
warnings in place", the others "No pollution incidents reported"
(`bwq.RiskPrediction.Forecast`). On that test the EA forecast 196 sites with scored
samples in 2021–2026. Looking for `increased` flags instead misses forecast sites
in seasons without a warning, and with them the exceedances the EA missed.

**`increased` is not always a forecast (verified).** Sewage, oil, algae and other incidents
raise it too. Only the comment "Advice against bathing: pollution risk warning" is a forecast
(`bwq.RiskPrediction.Warning`).

**The predicted count is published (verified).** Since 21 May 2024, rows at forecast sites
carry `dailyGmie`, the enterococci count the EA's model predicts (the name suggests a
daily geometric mean). Of 75,770 such rows, all 5,593 with a warning are above 63 and all
70,177 without one are below it. That matches the published description of a 63 cfu/100 ml
cutoff, fitted by multiple linear regression on rain, wind, UV, tide and time
([Krupska et al. 2024](https://doi.org/10.1002/wat2.1718)).

**Timing.** Forecasts are published at about 08:40, so count only what was issued before the sample.

**How well the warnings work.** `cmd/ea-verification` checks them at every site; the results
are in the [README](README.md#against-the-eas-own-warnings). We found no published check of
this kind by the EA. An earlier comparison here, at four sites with 22 exceedances, suggested that this
model clearly beat the flag. That did not hold up nationally.

---

## 3. Covariates — EA Hydrology ✅ (Flood-Monitoring ⏳ not yet used)

Same platform, same OGL. Rainfall (and river flow/level) gauges, queried
spatially and read as dated series. Two sibling APIs with a latency/history
trade-off — `internal/hydro` wraps the Hydrology one; the Flood-Monitoring one is
a later live-latency addition behind the same types.

**Hydrology API — long records (used for backtest + association)** ✅
`https://environment.data.gov.uk/hydrology`

- Spatial station search: `GET /id/stations?observedProperty=rainfall&lat=&long=&dist=`
  (dist in km). Items carry `notation`/`stationGuid`, `lat`/`long`, and `measures[]`.
- Each measure id encodes period: `…-rainfall-t-86400-mm-qualified` (daily total)
  and `…-rainfall-t-900-mm-qualified` (15-minute). `period` is 86400 / 900 seconds.
- Readings: `GET /id/measures/{measureID}/readings?mineq-date=YYYY-MM-DD&max-date=
  YYYY-MM-DD&_limit=N`. Items have `date` (daily) or `dateTime` (sub-daily),
  `value`, `quality` ("Unchecked"/"Good"/…), and **string-typed `invalid`/`missing`
  flags ("0"/"1")** — decoded to a validity bool. Berwick gauge: continuous daily
  back to at least 2019.

**Rain days run 09:00–09:00 GMT, dated by the START day (verified).** The total
dated D is only complete on the morning of D+1. Checked against the 15-minute series
at 21 gauges over summer 2025: 09:00 start-dating matched exactly at 18 and was by
far the closest alignment at the other 3. Samples are typically taken around midday,
so the total dated with the sample's own day is mostly rain that fell *after* it.
`catchment.AntecedentRainfall` therefore uses only rain days already complete at the
sample time: for a midday sample on day D, the 2-day window is D−2 and D−1. The
forecast averages the 1, 2 and 3-day windows, so it needs usable readings for D−3 to D−1.

**15-minute rainfall — used for the rain before a forecast (verified, December 2026).**
Every gauge linked to a site has a `…-rainfall-t-900-mm-qualified` measure. Readings are
stamped in GMT with the start of their interval, and over 09:00–09:00 they add up to the
daily total (checked at Berwick on three wet days in July 2025, to 0.01 mm). Each reading
also carries its day in `date`, which `hydro.Client.Readings` uses for daily totals; for
these readings that would date every one at midnight, so `hydro.Client.SubDailyReadings`
uses `dateTime`. Missing intervals come with no value. The series runs to within an hour of
now, while the daily totals take two or three days to appear (on 22 December 2026 the
newest were for 19 and 20 December, the latter marked `Incomplete`). So `forecast` takes
its rain from the 15-minute readings and uses daily totals only where those are missing
(`forecast.Site.ForecastCovariates`), and `siteload.Load` fetches daily totals up to now
rather than to the latest sample. A gauge that stops reporting leaves its sites without a
forecast: Silsden Reservoir, for the Wharfe at Ilkley, had sent nothing since 18 December. `siteload.SubDailyCached` keeps only the days
around the samples, in `data/raw/subdaily/` (about 120 MB for the 2021–2026 samples); a
first fetch takes about 15 minutes. Once, the API stopped answering a run for about 20
minutes; requests from curl in the same period were fine, and a restart went through.

**Impossible totals are served as valid (verified).** Ten cached daily totals exceed
the UK 24-hour record of 341.4 mm
([Met Office](https://www.metoffice.gov.uk/research/climate/maps-and-data/uk-climate-extremes)),
up to 712 mm. `quality` is not a sufficient guard: one such reading is `Suspect` but
another is only `Unchecked`. `hydro.Reading.Usable` rejects anything above the record.

**Two gauge faults are excluded by name.** Some faults stay below the record and are
only marked `Unchecked`. Comparing monthly totals with neighbouring gauges (rainfall
alone, never forecast scores) showed two sustained ones, listed in
`internal/hydro/faults.go`: Trebrownbridge Blackadon from August 2022 to September
2023 (e.g. 2081 mm in November 2022 against 237 mm nearby), which serves four Cornish
sites, and Ferry in September 2015 (1051 mm against 66 mm). Isolated spikes at about a
dozen other gauges are not excluded.

**Flood-Monitoring API — live, ~28-day window** ⏳ (not yet wired; no data from it is used.
The Hydrology API's 15-minute series turned out to be current enough.)
`https://environment.data.gov.uk/flood-monitoring`. Same spatial form
(`/id/stations?parameter=rainfall&lat=&long=&dist=`), 15-min readings, but only a
rolling recent window — right for in-season live forecasting, wrong for history.

**Linkage & association — verified.** `internal/catchment` links a
site (coordinates from the compliance feed) to its nearest daily-rainfall gauge by
haversine distance and sums antecedent rainfall over a day-window before each
sample. `cmd/link-catchment` runs the rain→count sanity check. At the seven sites
below (2-day window, single nearest gauge — the crudest possible linkage), the
association is **present at most sites and absent at Great Yarmouth**:

| Site | Pearson r(rain, log10 E.coli) | wet≥5mm vs dry elevated rate |
|---|---|---|
| Blyth South Beach | +0.67 | 9% vs 0% |
| Bamburgh Castle | +0.62 | 2% vs 0% |
| Seaton Sluice | +0.47 | 12% vs 1% |
| Whitley Bay | +0.44 | 5% vs 0% |
| Spittal (Tweed estuary) | +0.39 | 26% vs 4% |
| Amble Links | +0.34 | 8% vs 1% |
| Great Yarmouth Pier | +0.14 | 0% vs 1% |

These use rain days complete before the sample. An earlier version of this table
included the sample day's own total, which hid the link at Amble (+0.02) and Spittal
(+0.13). The strength still varies by site, motivating zone-of-influence linkage,
rain-lag selection and hierarchical pooling rather than a universal rain rule. At
clean sites most counts are left-censored (`<10`), so the uncensored-only Pearson is
thin there (29 samples at Bamburgh) — the censored model (`internal/exceedance`) is
what recovers signal those rows hold.

⏳ Still to do for the fuller linkage: the published **zone of influence** spatial
entity and profile storm-overflow/outfall features (ESO/SWO/TSO), and river
flow/level gauges for river-mouth sites.

---

## 4. Static site context — Bathing Water Profiles ⏳

Sediment type, sampling frequency, `waterQualityImpactedByHeavyRain`, named
outfall features per site. Priors and pooling structure. ⏳ Locate the profile
endpoint / document source.

---

## 5. Tides — Open-Meteo marine API ✅

`GET https://marine-api.open-meteo.com/v1/marine?latitude=&longitude=&hourly=sea_level_height_msl&start_date=&end_date=`

Data are CC BY 4.0; the free API is for non-commercial use, with limits of 5,000 calls
an hour and 10,000 a day, where a long request counts as several calls. Used once, by
`cmd/fit-tides`, to fit the harmonic constants in `internal/tide/constants.json`. Nothing
calls it when forecasting.

- **Sea level starts in about January 2026 (verified).** Earlier dates return nulls, so
  the tide is fitted to January–July 2026 and calculated for other years, with the
  standard corrections for the moon's 18.6-year cycle.
- **Hourly values are means over the hour that the time stamp starts (inferred).** Taken as
  levels at the stamp, the fitted tide ran about 30 minutes early at almost every EA gauge;
  `fit-tides` shifts them by half an hour.
- **Check against EA tide gauges, December 2026.** Correlation with the Flood-Monitoring
  readings was 0.97 or better at 17 of 21 gauges. It was lower at Lowestoft (0.89),
  Bournemouth (0.88), Weymouth (0.92) and Harwich (0.967), so the tide is least certain
  around there. Only the range relative to its usual size, and the level between
  low and high water, are used, so an error of scale does not matter.
- **Sample times are read as UK clock time (inferred).** The EA labels them UTC, but over
  386 coastal sites the tide level explains the counts of both bacteria best when the
  times are moved an hour earlier, as British Summer Time needs. `forecast.Covariates`
  converts them.
- **Coverage:** 427 of the 464 cached sites. Inland waters have no tide; those near enough
  the coast to be given one (Windermere, Coniston, Henleaze Lake, River Fowey) are
  excluded by name in `fit-tides`.

---

## 6. Rain forecasts — Open-Meteo archive of model runs ✅

`GET https://previous-runs-api.open-meteo.com/v1/forecast?latitude=&longitude=&hourly=precipitation_previous_day1&models=ecmwf_ifs025&start_date=&end_date=&timezone=UTC`

CC BY 4.0, under the same free, non-commercial terms as section 5. Read by
`internal/weather`; `ea-verification` caches it by grid cell in `data/raw/weather/`, and
`forecast` reads the day ahead live.

- **What it holds (verified, December 2026).** For each hour, the value forecast by the run of
  about a day earlier. Each is the total over the hour ending at its stamp. Only ECMWF
  (`ecmwf_ifs025`) and DWD ICON (`icon_seamless`) have it, from February 2024; the Met Office
  model has none. Without `_previous_day1`, values are those of the latest run, from 2022
  for the Met Office model, but they are forecasts only an hour or so ahead, which a forecast
  made at 07:30 could not have had.
- **Why ECMWF.** ICON's grid is finer, but requests for it took ten minutes and more and
  timed out. ECMWF's 0.25° grid puts the 436 sites in 125 cells, each fetched in about a
  second.
- **Its rain from 07:30 to the sample correlates at 0.58 with what the gauges then
  recorded** (logs of both, 2024–2026).

---

## Attribution

Contains public sector information from the Environment Agency (Bathing Water
Quality, RiskPrediction and Hydrology APIs) licensed under the Open
Government Licence v3.0. Sea level and rain forecasts are from Open-Meteo (CC BY 4.0).
This project is a non-commercial public-interest
methodological exercise, is not affiliated with or endorsed by the Environment
Agency, and is not an official source of advice on bathing-water safety.
