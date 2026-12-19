```{=html}
<style>
    .rain-months { --blue: #3c78d8; --ink: #1a1a1a; --slate: #2c3e50; --line: #e0e0e0; position: relative; margin: 1.25rem 0; }
    .rain-months .views { display: flex; flex-wrap: wrap; gap: .5rem; margin-bottom: .75rem; }
    .rain-months button { font: 600 .9rem 'Open Sans', sans-serif; color: var(--slate); background: #fff; border: 1px solid var(--line); border-radius: 0; padding: .4rem .9rem; cursor: pointer; }
    .rain-months button:hover { border-color: var(--blue); }
    .rain-months button[aria-pressed=true] { background: var(--blue); border-color: var(--blue); color: #fff; }
    .rain-months svg { display: block; width: 100%; touch-action: pan-y; }
    .rain-months svg text { font: 12px 'Open Sans', sans-serif; fill: #666; }
    .rain-months svg:focus:not(:focus-visible) { outline: none; }
    .rain-months button:focus-visible, .rain-months svg:focus-visible { outline: 2px solid var(--blue); outline-offset: 2px; }
    .rain-months .tip { position: absolute; visibility: hidden; pointer-events: none; width: 168px; background: #fff; border: 1px solid var(--line); padding: .5rem .75rem; font-size: .8rem; line-height: 1.6; color: #555; }
    .rain-months .tip div { display: flex; justify-content: space-between; }
    .rain-months .tip b { font-weight: 600; color: var(--ink); font-variant-numeric: tabular-nums; }
</style>
<div class="rain-months">
    <div class="views" role="group" aria-label="Rainfall measure">
      <button type="button" data-view="month" aria-pressed="true">Rain per month</button>
      <button type="button" data-view="day" aria-pressed="false">Rain per day</button>
    </div>
    <svg tabindex="0" role="img" aria-label="Median and quartiles of rainfall by calendar month, with the bathing season from 15 May to 30 September shaded. Use the left and right arrow keys to read each month."></svg>
    <div class="tip" aria-live="polite"></div>
</div>
<script>
(() => {
  // Daily totals at the 164 Environment Agency gauges nearest to England's
  // bathing waters, 1988-2026, as [lower quartile, median, upper quartile] in mm.
  // Faulty readings are left out; monthly totals use complete months only.
  const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];
  const VIEWS = {
    month: { label: 'Rain per month (mm)', max: 150, step: 30, digits: 0,
      q: [[46.2,77.8,113.1],[34.4,56.4,89.9],[27.4,46.2,73.8],[17,35.6,65.2],[28.4,45.5,68.4],[27.4,46.4,75.2],[30,52.2,80.6],[36.6,58.8,87.5],[35.6,61,90.8],[55,84,125.8],[53.8,85.8,131.8],[52.6,84.8,127.9]] },
    day: { label: 'Rain per day (mm)', max: 5, step: 1, digits: 1,
      q: [[0,0.4,3.4],[0,0.4,3],[0,0.16,1.8],[0,0,1.2],[0,0,1.4],[0,0,1.4],[0,0,1.4],[0,0,1.8],[0,0.01,1.8],[0,0.4,3.4],[0,0.6,4.2],[0,0.6,4]],
      dry: [33.8,37.5,48.1,56.5,55.7,55.9,54.8,50.9,49.9,38.3,31.8,33.1] },
  };

  const root = document.currentScript.previousElementSibling;
  const svg = root.querySelector('svg'), tip = root.querySelector('.tip'), buttons = root.querySelectorAll('button');
  const BLUE = '#3c78d8', T = 26, B = 320, H = 350, L = 36;
  let view = 'month', current = -1, W = 0, R = 0, slot = 0, narrow = false;

  const X = i => L + slot * (i + 0.5);
  const Y = v => B - (B - T) * v / VIEWS[view].max;
  const pt = (i, v) => X(i).toFixed(1) + ' ' + Y(v).toFixed(1);

  function draw() {
    // Drawn at the real pixel width, so text stays readable on a phone.
    W = svg.clientWidth;
    if (!W) return;
    narrow = W < 520;
    R = W - (narrow ? 8 : 98);
    slot = (R - L) / 12;
    svg.setAttribute('viewBox', `0 0 ${W} ${H}`);
    svg.style.height = H + 'px';
    const d = VIEWS[view], line = k => 'M' + d.q.map((q, i) => pt(i, q[k])).join('L');

    let g = `<rect x="${X(4)}" y="${T}" width="${slot * 4.5}" height="${B - T}" fill="#b0447a" opacity="0.1"/>`
          + `<text x="${X(4) + slot * 2.25}" y="${T + 18}" text-anchor="middle">Bathing season</text>`
          + `<text x="0" y="12">${d.label}</text>`;
    for (let v = 0; v <= d.max; v += d.step) {
      g += `<line x1="${L}" x2="${R}" y1="${Y(v)}" y2="${Y(v)}" stroke="${v ? '#e8e8e8' : '#ccc'}"/>`
         + `<text x="${L - 8}" y="${Y(v) + 4}" text-anchor="end">${v}</text>`;
    }
    g += `<path d="${line(2)}L${d.q.map((q, i) => pt(i, q[0])).reverse().join('L')}Z" fill="${BLUE}" opacity="0.16"/>`
       + `<path d="${line(0)}" fill="none" stroke="${BLUE}" stroke-width="1.2"/>`
       + `<path d="${line(2)}" fill="none" stroke="${BLUE}" stroke-width="1.2"/>`
       + `<line class="cursor" y1="${T}" y2="${B}" stroke="#bbb" stroke-dasharray="3 3" visibility="hidden"/>`
       + `<path d="${line(1)}" fill="none" stroke="${BLUE}" stroke-width="2.5" stroke-linejoin="round"/>`;
    d.q.forEach((q, i) => {
      g += `<circle cx="${X(i)}" cy="${Y(q[1])}" r="4.5" fill="${BLUE}" stroke="#fff" stroke-width="1.5"/>`
         + `<text x="${X(i)}" y="${B + 20}" text-anchor="middle">${MONTHS[i].slice(0, narrow ? 1 : 3)}</text>`;
    });
    if (!narrow) ['Lower quartile', 'Median', 'Upper quartile'].forEach((name, k) => {
      g += `<text x="${X(11) + 12}" y="${Y(d.q[11][k]) + (view === 'day' && k === 0 ? -6 : 4)}">${name}</text>`;
    });
    svg.innerHTML = g;
    if (current >= 0) show(current);
  }

  function show(i) {
    current = i;
    const d = VIEWS[view], q = d.q[i];
    const mm = v => (v > 0 && v < 0.05 ? '&lt;0.1' : v.toFixed(d.digits)) + ' mm';
    const cursor = svg.querySelector('.cursor');
    cursor.setAttribute('x1', X(i));
    cursor.setAttribute('x2', X(i));
    cursor.setAttribute('visibility', 'visible');
    svg.querySelectorAll('circle').forEach((c, j) => c.setAttribute('r', j === i ? 6.5 : 4.5));
    const rows = [['Upper quartile', mm(q[2])], ['Median', mm(q[1])], ['Lower quartile', mm(q[0])]];
    if (d.dry) rows.push(['Dry days', Math.round(d.dry[i]) + '%']);
    tip.innerHTML = `<b>${MONTHS[i]}</b>` + rows.map(([k, v]) => `<div><span>${k}</span><b>${v}</b></div>`).join('');
    const left = i < 6 ? X(i) + 12 : X(i) - 12 - tip.offsetWidth;
    tip.style.left = Math.max(0, Math.min(W - tip.offsetWidth, left)) + 'px';
    tip.style.top = (svg.getBoundingClientRect().top - root.getBoundingClientRect().top + T + 26) + 'px';
    tip.style.visibility = 'visible';
  }

  function hide() { current = -1; tip.style.visibility = 'hidden'; draw(); }

  function point(e) {
    const x = e.clientX - svg.getBoundingClientRect().left;
    show(Math.max(0, Math.min(11, Math.floor((x - L) / slot))));
  }

  svg.addEventListener('pointermove', point);
  svg.addEventListener('pointerdown', point);
  svg.addEventListener('pointerleave', e => { if (e.pointerType === 'mouse') hide(); });
  svg.addEventListener('blur', hide);
  svg.addEventListener('keydown', e => {
    if (e.key === 'Escape') hide();
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    e.preventDefault();
    show(current < 0 ? 0 : (current + (e.key === 'ArrowRight' ? 1 : 11)) % 12);
  });
  buttons.forEach(b => b.addEventListener('click', () => {
    view = b.dataset.view;
    buttons.forEach(o => o.setAttribute('aria-pressed', o === b));
    draw();
  }));
  new ResizeObserver(() => { if (svg.clientWidth !== W) draw(); }).observe(root);
  draw();
})();
</script>
```
