```{=html}
<style>
    .rain-lag { --blue: #3c78d8; --magenta: #b0447a; --ink: #1a1a1a; --slate: #2c3e50; --line: #e0e0e0; margin: 1.25rem 0; }
    .rain-lag .bar { display: flex; flex-wrap: wrap; gap: .5rem; align-items: center; margin-bottom: .75rem; }
    .rain-lag button { font: 600 .85rem 'Open Sans', sans-serif; color: var(--slate); background: #fff; border: 1px solid var(--line); border-radius: 0; padding: .4rem .8rem; cursor: pointer; }
    .rain-lag button:hover { border-color: var(--blue); }
    .rain-lag button[aria-pressed=true] { background: var(--blue); border-color: var(--blue); color: #fff; }
    .rain-lag svg:focus:not(:focus-visible) { outline: none; }
    .rain-lag :focus-visible { outline: 2px solid var(--blue); outline-offset: 1px; }
    .rain-lag .cols { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 1.5rem; }
    .rain-lag svg { display: block; width: 100%; }
    .rain-lag svg text { font: 12px 'Open Sans', sans-serif; fill: #666; }
    .rain-lag .map { cursor: pointer; touch-action: manipulation; }
    .rain-lag .note { font-size: .8rem; line-height: 1.5; color: #666; }
    .rain-lag .ramp { display: flex; align-items: center; gap: .5rem; margin-top: .25rem; }
    .rain-lag .ramp i { flex: 0 0 90px; height: 10px; background: linear-gradient(90deg, #3c78d8, #9c6fb0, #b0447a); }
    .rain-lag .name { font-family: 'Merriweather', serif; font-weight: 700; font-size: 1.15rem; line-height: 1.3; color: var(--slate); }
    .rain-lag .key { display: flex; flex-wrap: wrap; gap: .1rem .9rem; margin: .5rem 0 .25rem; }
    .rain-lag .key span { display: inline-flex; align-items: center; gap: .35rem; }
    .rain-lag .key svg { width: 18px; height: 10px; }
    .rain-lag .read { min-height: 3em; }
    @media (max-width: 640px) { .rain-lag .cols { grid-template-columns: minmax(0, 1fr); } }
</style>
<div class="rain-lag">
    <div class="bar" role="group" aria-label="Colour the map by">
      <button type="button" data-view="strength" aria-pressed="true">How strongly rain matters</button>
      <button type="button" data-view="memory" aria-pressed="false">How long it lasts</button>
    </div>
    <div class="cols">
      <div>
        <svg class="map" tabindex="0" role="img" aria-label="Map of bathing waters in England. Click a site, or use the left and right arrow keys to step through them."></svg>
        <div class="ramp note"><span class="lo"></span><i></i><span class="hi"></span></div>
        <div class="note what"></div>
      </div>
      <div>
        <div class="name"></div>
        <div class="note meta"></div>
        <div class="key note">
          <span><svg viewBox="0 0 18 10"><path d="M0 5H18" stroke="#3c78d8" stroke-width="2.5"/><circle cx="9" cy="5" r="4" fill="#3c78d8"/></svg>E. coli</span>
          <span><svg viewBox="0 0 18 10"><path d="M0 5H18" stroke="#b0447a" stroke-width="2.5"/><rect x="5.5" y="1.5" width="7" height="7" fill="#b0447a"/></svg>Enterococci</span>
          <span><svg viewBox="0 0 18 10"><path d="M0 5H18" stroke="#888" stroke-width="1.5" stroke-dasharray="3 3"/></svg>Typical site, E. coli</span>
          <span><svg viewBox="0 0 18 10"><rect width="18" height="10" fill="#e9e9e9"/></svg>Could be chance</span>
        </div>
        <svg class="lags" tabindex="0" role="img" aria-label="Rank correlation with rainfall by days before the sample. Use the left and right arrow keys to read each day."></svg>
        <div class="note read" aria-live="polite"></div>
      </div>
    </div>
</div>
<script>
(() => {
  // Spearman rank correlation between each lab count and one day's rain at the
  // nearest gauge, for rain days ending 1 to 14 days back (day 1 ends at about
  // 10am on the sampling day). Correlations are stored x100.
  // Each site: [name, lat, lon, samples, [E. coli by day], [enterococci by day]]
  const SITES = __SITES__;
  const TYPICAL = __TYPICAL__;
  // Simplified Great Britain coastline, [lon, lat].
  const COAST = [[-3.09,58.711],[-3.862,58.59],[-4.026,58.624],[-4.246,58.565],[-5.032,58.65],[-5.065,58.564],[-5.164,58.495],[-5.153,58.446],[-5.243,58.389],[-5.24,58.301],[-5.433,58.276],[-5.383,58.129],[-5.474,58.133],[-5.532,57.982],[-5.864,57.874],[-5.831,57.613],[-5.889,57.534],[-5.897,57.374],[-5.949,57.347],[-5.982,57.418],[-5.949,57.598],[-6.119,57.469],[-6.078,57.545],[-6.108,57.603],[-6.312,57.739],[-6.468,57.657],[-6.419,57.59],[-6.441,57.548],[-6.515,57.615],[-6.669,57.632],[-6.696,57.529],[-6.812,57.466],[-6.823,57.418],[-6.754,57.364],[-6.54,57.324],[-6.29,57.117],[-6.034,57.135],[-6.067,57.05],[-6.037,57.011],[-5.836,57.056],[-5.952,56.896],[-5.842,56.858],[-6.262,56.744],[-6.257,56.695],[-6.18,56.665],[-6.342,56.621],[-6.515,56.44],[-6.364,56.472],[-6.419,56.428],[-6.213,56.423],[-6.243,56.362],[-6.485,56.356],[-6.504,56.277],[-6.295,56.239],[-5.776,56.307],[-5.595,56.438],[-5.49,56.453],[-5.853,56.228],[-5.768,56.202],[-5.787,56.136],[-5.908,56.1],[-6.062,55.965],[-6.476,55.895],[-6.564,55.682],[-6.534,55.65],[-6.356,55.701],[-6.317,55.661],[-6.375,55.575],[-6.301,55.557],[-6.001,55.642],[-6.004,55.761],[-5.924,55.784],[-5.647,56.093],[-5.773,55.931],[-5.691,55.868],[-5.669,55.752],[-5.839,55.681],[-5.757,55.564],[-5.773,55.457],[-5.839,55.404],[-5.82,55.284],[-5.537,55.263],[-5.435,55.608],[-5.372,55.465],[-5.268,55.415],[-5.078,55.423],[-5.056,55.564],[-5.114,55.67],[-5.29,55.761],[-5.257,55.815],[-4.881,55.622],[-4.738,55.6],[-4.68,55.502],[-5.221,54.984],[-5.21,54.861],[-5.087,54.78],[-5.015,54.658],[-4.826,54.617],[-4.897,54.796],[-4.839,54.826],[-4.389,54.652],[-4.326,54.691],[-4.32,54.815],[-4.18,54.744],[-4.005,54.747],[-3.59,54.851],[-3.527,54.943],[-3.337,54.938],[-3.546,54.744],[-3.678,54.499],[-3.48,54.345],[-3.491,54.3],[-3.304,54.158],[-3.312,54.093],[-3.235,54.03],[-3.051,54.092],[-3.04,54.135],[-2.873,54.162],[-2.862,54.113],[-2.95,54.034],[-2.925,53.963],[-3.076,53.927],[-3.087,53.734],[-2.988,53.711],[-3.156,53.547],[-3.095,53.472],[-3.26,53.398],[-3.211,53.331],[-3.296,53.377],[-3.562,53.319],[-3.856,53.359],[-3.917,53.346],[-3.895,53.303],[-4.178,53.319],[-4.238,53.419],[-4.436,53.442],[-4.598,53.423],[-4.612,53.334],[-4.735,53.321],[-4.73,53.282],[-4.373,53.086],[-4.757,52.872],[-4.842,52.763],[-4.82,52.726],[-4.606,52.803],[-4.524,52.761],[-4.433,52.808],[-4.447,52.838],[-4.191,52.886],[-4.092,52.71],[-4.161,52.658],[-4.092,52.513],[-4.153,52.377],[-4.287,52.253],[-4.812,52.078],[-5.103,52.037],[-5.122,51.987],[-5.383,51.876],[-5.37,51.836],[-5.147,51.844],[-5.155,51.797],[-5.334,51.754],[-5.337,51.698],[-5.1,51.637],[-5.109,51.606],[-4.897,51.575],[-4.853,51.618],[-4.655,51.621],[-4.658,51.7],[-4.548,51.719],[-4.389,51.69],[-4.356,51.563],[-4.257,51.521],[-3.842,51.584],[-3.755,51.476],[-3.557,51.377],[-3.167,51.38],[-3.046,51.5],[-2.741,51.538],[-2.988,51.409],[-3.054,51.336],[-3.06,51.234],[-4.219,51.24],[-4.296,51.148],[-4.254,51.093],[-4.293,51.048],[-4.37,51.014],[-4.554,51.047],[-4.601,50.929],[-4.581,50.813],[-4.809,50.637],[-5.051,50.557],[-5.078,50.463],[-5.175,50.426],[-5.177,50.361],[-5.438,50.226],[-5.51,50.244],[-5.71,50.168],[-5.74,50.061],[-5.702,50.015],[-5.485,50.098],[-5.334,50.05],[-5.262,49.939],[-5.177,49.939],[-5.087,49.979],[-5.045,50.091],[-4.785,50.202],[-4.708,50.303],[-4.406,50.333],[-3.908,50.259],[-3.928,50.228],[-3.705,50.18],[-3.496,50.333],[-3.461,50.4],[-3.527,50.433],[-3.439,50.437],[-3.472,50.517],[-3.417,50.583],[-2.903,50.7],[-2.681,50.648],[-2.488,50.554],[-2.464,50.492],[-2.379,50.554],[-2.42,50.608],[-2.082,50.554],[-1.939,50.578],[-1.884,50.672],[-1.689,50.705],[-1.601,50.691],[-1.637,50.646],[-1.425,50.613],[-1.324,50.548],[-1.162,50.583],[-1.041,50.691],[-1.088,50.752],[-0.937,50.759],[-0.786,50.705],[-0.711,50.75],[-0.176,50.808],[0.272,50.714],[0.387,50.806],[0.604,50.823],[0.758,50.903],[1.003,50.896],[1.008,50.995],[1.425,51.148],[1.414,51.303],[1.472,51.391],[0.994,51.365],[0.758,51.469],[0.981,51.613],[0.989,51.751],[1.203,51.77],[1.343,51.851],[1.329,51.907],[1.607,52.076],[1.664,52.268],[1.788,52.458],[1.794,52.6],[1.717,52.751],[1.274,52.962],[1.057,52.988],[0.47,52.975],[0.363,52.848],[0.272,52.841],[0.113,52.924],[0.417,53.134],[0.19,53.503],[0.036,53.589],[0.165,53.573],[0.135,53.674],[-0.173,54.005],[-0.159,54.069],[-0.033,54.132],[-0.211,54.201],[-0.706,54.561],[-1.121,54.661],[-1.241,54.761],[-1.324,54.962],[-1.489,55.154],[-1.461,55.193],[-1.535,55.281],[-1.524,55.346],[-1.568,55.373],[-1.535,55.427],[-1.596,55.547],[-1.772,55.702],[-1.868,55.707],[-2.082,55.909],[-2.554,56.023],[-2.579,56.069],[-2.881,56.057],[-2.947,55.989],[-3.065,55.963],[-3.233,55.995],[-3.249,56.028],[-3.101,56.034],[-3.134,56.098],[-2.931,56.191],[-2.791,56.176],[-2.554,56.281],[-2.774,56.352],[-2.769,56.453],[-2.483,56.588],[-2.488,56.652],[-2.178,56.888],[-2.178,56.963],[-2.021,57.139],[-2.054,57.181],[-1.958,57.309],[-1.75,57.452],[-1.805,57.62],[-2.093,57.726],[-2.417,57.694],[-2.865,57.723],[-3.038,57.684],[-3.296,57.745],[-3.87,57.61],[-4.043,57.61],[-3.73,57.883],[-3.958,57.87],[-3.958,57.938],[-3.131,58.308],[-3.01,58.456],[-3.095,58.507],[-2.991,58.65],[-3.09,58.711]];

  const root = document.currentScript.previousElementSibling, $ = s => root.querySelector(s);
  const map = $('.map'), lags = $('.lags');
  const DAYS = TYPICAL.length, noise = s => 196 / Math.sqrt(s[3]);
  // Days in a row, from day 1, on which E. coli stands clear of chance.
  const memory = s => { const k = s[4].findIndex(v => v <= noise(s)); return k < 0 ? DAYS : k; };
  const VIEWS = {
    strength: { value: s => s[4][0] / 40, lo: '0', hi: '0.4 or more', what: 'Rank correlation of E. coli with the last day of rain before the sample.' },
    memory: { value: s => memory(s) / 5, lo: '0 days', hi: '5 or more', what: 'Days in a row, counting back from the sample, that rain still shows up in E. coli.' },
  };
  let view = 'strength', site = Math.max(0, SITES.findIndex(s => s[0] === 'Wembury')), day = 0, dots = [], W = 0;

  const RAMP = [[60, 120, 216], [156, 111, 176], [176, 68, 122]];
  function colour(t) {
    t = 2 * Math.max(0, Math.min(1, t));
    const i = Math.min(1, Math.floor(t));
    return `rgb(${RAMP[i].map((c, k) => Math.round(c + (RAMP[i + 1][k] - c) * (t - i)))})`;
  }

  const lats = SITES.map(s => s[1]), lons = SITES.map(s => s[2]);
  const north = Math.max(...lats) + 0.15, south = Math.min(...lats) - 0.2, west = Math.min(...lons) - 0.15, east = Math.max(...lons) + 0.15;
  const squash = Math.cos((north + south) / 2 * Math.PI / 180);

  function drawMap() {
    const w = map.clientWidth, k = w / ((east - west) * squash), h = (north - south) * k;
    const xy = (lon, lat) => [(lon - west) * squash * k, (north - lat) * k];
    map.setAttribute('viewBox', `0 0 ${w} ${h}`);
    map.style.height = h + 'px';
    dots = SITES.map(s => xy(s[2], s[1]));
    const v = VIEWS[view], order = SITES.map((s, i) => i).sort((a, b) => v.value(SITES[a]) - v.value(SITES[b]));
    const dot = (i, r, edge, width) => `<circle cx="${dots[i][0].toFixed(1)}" cy="${dots[i][1].toFixed(1)}" r="${r}" fill="${colour(v.value(SITES[i]))}" stroke="${edge}" stroke-width="${width}"><title>${SITES[i][0].replace(/&/g, '&amp;').replace(/</g, '&lt;')}</title></circle>`;
    map.innerHTML = `<path d="M${COAST.map(c => xy(...c).map(n => n.toFixed(1)).join(' ')).join('L')}Z" fill="#edf0f4" stroke="#cfd6df" stroke-width="0.8"/>`
      + order.map(i => dot(i, 3.8, '#fff', 0.7)).join('') + dot(site, 7, '#1a1a1a', 2);
    $('.lo').textContent = v.lo;
    $('.hi').textContent = v.hi;
    $('.what').textContent = v.what;
  }

  function drawLags() {
    const s = SITES[site], w = lags.clientWidth, H = 290, L = 34, R = w - 8, T = 24, B = 244;
    const step = (R - L) / DAYS, X = i => L + step * (i + 0.5), Y = v => B - (B - T) * (v + __LO__) / (__HI__ + __LO__);
    const path = a => 'M' + a.map((v, i) => X(i).toFixed(1) + ' ' + Y(v).toFixed(1)).join('L');
    const n = noise(s);
    lags.setAttribute('viewBox', `0 0 ${w} ${H}`);
    lags.style.height = H + 'px';
    let g = `<text x="0" y="12">Rank correlation with rain</text><rect x="${L}" y="${Y(n)}" width="${R - L}" height="${Y(-n) - Y(n)}" fill="#e9e9e9" opacity="0.75"/>`;
    for (let v = -20; v <= __HI__; v += 20) g += `<line x1="${L}" x2="${R}" y1="${Y(v)}" y2="${Y(v)}" stroke="${v ? '#e8e8e8' : '#aaa'}"/><text x="${L - 6}" y="${Y(v) + 4}" text-anchor="end">${(v / 100).toFixed(1).replace('-', '−')}</text>`;
    for (let i = 0; i < DAYS; i++) if (w > 420 || i % 2 === 0) g += `<text x="${X(i)}" y="${B + 18}" text-anchor="middle">${i + 1}</text>`;
    g += `<text x="${(L + R) / 2}" y="${H - 6}" text-anchor="middle">Days before the sample</text>`
       + `<line x1="${X(day)}" x2="${X(day)}" y1="${T}" y2="${B}" stroke="#bbb" stroke-dasharray="3 3"/>`
       + `<path d="${path(TYPICAL)}" fill="none" stroke="#888" stroke-width="1.5" stroke-dasharray="3 3"/>`
       + `<path d="${path(s[5])}" fill="none" stroke="#b0447a" stroke-width="2"/><path d="${path(s[4])}" fill="none" stroke="#3c78d8" stroke-width="2.5"/>`;
    s[5].forEach((v, i) => { const r = i === day ? 5 : 3.5; g += `<rect x="${X(i) - r}" y="${Y(v) - r}" width="${2 * r}" height="${2 * r}" fill="#b0447a" stroke="#fff"/>`; });
    s[4].forEach((v, i) => { g += `<circle cx="${X(i)}" cy="${Y(v)}" r="${i === day ? 6 : 4}" fill="#3c78d8" stroke="#fff"/>`; });
    lags.innerHTML = g;
    const f = v => (v / 100).toFixed(2).replace('-', '−'), m = memory(s);
    $('.name').textContent = s[0];
    $('.meta').textContent = `${s[3]} samples. ` + (m ? `Rain shows up in E. coli for ${m} day${m > 1 ? 's' : ''} in a row.` : 'No clear E. coli response to the last day of rain.');
    $('.read').textContent = `Rain ${day + 1} day${day ? 's' : ''} before: E. coli ${f(s[4][day])}, enterococci ${f(s[5][day])}. Within ±${f(n)} could be chance.`;
  }

  function choose(i) { site = i; drawMap(); drawLags(); }

  // The nearest dot wins, so crowded stretches of coast don't need precise aim.
  map.addEventListener('click', e => {
    const b = map.getBoundingClientRect(), x = e.clientX - b.left, y = e.clientY - b.top;
    let best = -1, d = 30 * 30;
    dots.forEach(([a, c], i) => { const q = (a - x) ** 2 + (c - y) ** 2; if (q < d) { d = q; best = i; } });
    if (best >= 0) choose(best);
  });
  map.addEventListener('keydown', e => {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    e.preventDefault();
    choose((site + (e.key === 'ArrowRight' ? 1 : SITES.length - 1)) % SITES.length);
  });
  function setDay(i) { i = Math.max(0, Math.min(DAYS - 1, i)); if (i !== day) { day = i; drawLags(); } }
  const point = e => setDay(Math.floor((e.clientX - lags.getBoundingClientRect().left - 34) / ((lags.clientWidth - 42) / DAYS)));
  lags.addEventListener('pointermove', point);
  lags.addEventListener('pointerdown', point);
  lags.addEventListener('keydown', e => {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    e.preventDefault();
    setDay(day + (e.key === 'ArrowRight' ? 1 : -1));
  });
  root.querySelectorAll('button').forEach(b => b.addEventListener('click', () => {
    view = b.dataset.view;
    root.querySelectorAll('button').forEach(o => o.setAttribute('aria-pressed', o === b));
    drawMap();
  }));
  const draw = () => { W = root.clientWidth; if (W) { drawMap(); drawLags(); } };
  new ResizeObserver(() => { if (root.clientWidth !== W) draw(); }).observe(root);
  draw();
})();
</script>
```
