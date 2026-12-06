// Widgets drawn by script, the same in the designer (frontend/src/WidgetView.svelte imports this file) and in the
// generated GUI (codegen/generate.cgr copies it into gui.js, without the word export). The generated markup of such a
// widget is an empty <div data-widget="Kind" data-props="{...}">; buildWidget draws it from its properties, and
// wireWidget makes it react to the user. Property names are those of the design and of gui/gui.cgr.
//
// Plain JavaScript, no imports: it must run as it is in both places.

const esc = (s) =>
  String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]);
const lines = (v) => (Array.isArray(v) ? v.map(String) : String(v ?? '').split('\n')).map((s) => s.trim()).filter((s) => s !== '');
const num = (v, d) => (typeof v === 'number' && isFinite(v) ? v : v !== '' && v !== null && v !== undefined && isFinite(Number(v)) ? Number(v) : d);
const int = (v, d) => Math.round(num(v, d));
const word = (v, words) => (words.includes(v) ? v : words[0]);
const VARIANTS = ['primary', 'secondary', 'success', 'warning', 'error', 'info', 'neutral'];
const STATUS = ['success', 'warning', 'error', 'info', 'neutral'];
const ICONS = {
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01"/>',
  success: '<circle cx="12" cy="12" r="9"/><path d="M8 12.5l2.5 2.5L16 9.5"/>',
  warning: '<path d="M12 3l9.5 17h-19z"/><path d="M12 10v4M12 17h.01"/>',
  error: '<circle cx="12" cy="12" r="9"/><path d="M9 9l6 6M15 9l-6 6"/>',
};
const icon = (name) =>
  `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${ICONS[name]}</svg>`;

/** The rows of a Table: from the program as lists, from the design as lines with cells separated by |. */
function tableRows(v) {
  if (Array.isArray(v)) return v.map((r) => (Array.isArray(r) ? r.map(String) : [String(r)]));
  return lines(v).map((l) => l.split('|').map((c) => c.trim()));
}

/** The page numbers of a Pagination: all of them, or the first, the last and those around page, with … between. */
function pageList(page, pages) {
  if (pages <= 7) return Array.from({ length: pages }, (_, i) => i + 1);
  const out = [1];
  const from = Math.max(2, Math.min(page - 1, pages - 4));
  const to = Math.min(pages - 1, Math.max(page + 1, 5));
  if (from > 2) out.push(0);
  for (let i = from; i <= to; i++) out.push(i);
  if (to < pages - 1) out.push(0);
  out.push(pages);
  return out;
}

/** A date as "2026-11-25" (from a Date, without time zone shifts), and back; parseDay gives null for anything else. */
const dayText = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
function parseDay(s) {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(String(s ?? ''));
  if (!m) return null;
  const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  return d.getMonth() === Number(m[2]) - 1 ? d : null;
}
/** A date for people, in the language of the system: 25 Nov 2026. */
const dayLabel = (s) => {
  const d = parseDay(s);
  return d ? d.toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' }) : '';
};

/** The ends of the range a DateRange shows, in order: from and to, or from and the day under the pointer. */
function rangeEnds(p, hover) {
  const from = String(p.from ?? '');
  const to = String(p.to ?? '') || (from && hover ? hover : '');
  return from && to && to < from ? [to, from] : [from, to];
}
/** The classes of day t of a DateRange calendar for the range lo..hi. */
function dayClass(t, lo, hi) {
  const cls = ['wf-cal-day'];
  if (t === dayText(new Date())) cls.push('wf-today');
  if (lo && hi && t > lo && t < hi) cls.push('wf-in');
  if (t === lo || t === hi) cls.push('wf-end');
  if (t === lo && hi && hi !== lo) cls.push('wf-start');
  if (t === hi && lo && hi !== lo) cls.push('wf-stop');
  return cls.join(' ');
}
/** The two months of a DateRange popup, from the month of first: a grid of days each, the chosen range marked. */
function rangeMonths(first, p) {
  const [lo, hi] = rangeEnds(p, '');
  const monday = p.weekStart !== 'sunday';
  const names = [];
  for (let i = 0; i < 7; i++) names.push(new Date(2024, 0, (monday ? 1 : 7) + i).toLocaleDateString(undefined, { weekday: 'narrow' }));
  let out = '';
  for (let k = 0; k < 2; k++) {
    const m = new Date(first.getFullYear(), first.getMonth() + k, 1);
    out += `<div class="wf-cal-month"><div class="wf-cal-title">${esc(m.toLocaleDateString(undefined, { month: 'long', year: 'numeric' }))}</div>`;
    out += '<div class="wf-cal-grid">' + names.map((n) => `<span class="wf-cal-wd">${esc(n)}</span>`).join('');
    const skip = (m.getDay() + (monday ? 6 : 0)) % 7;
    for (let i = 0; i < skip; i++) out += '<span></span>';
    for (let d = new Date(m); d.getMonth() === m.getMonth(); d.setDate(d.getDate() + 1)) {
      const t = dayText(d);
      out += `<button type="button" class="${dayClass(t, lo, hi)}" data-day="${t}">${d.getDate()}</button>`;
    }
    out += '</div></div>';
  }
  return out;
}

/**
 * A column of a DataGrid, from its line: "Name", or with its type and flags after |: "Age | number", "Paid | check",
 * "Id | number, readonly". Types: text (the default), number, date, check.
 */
const GRID_TYPES = ['text', 'number', 'date', 'check'];
function gridColumn(spec) {
  const parts = String(spec).split('|');
  const flags = parts.slice(1).join(',').toLowerCase().split(/[\s,]+/).filter((f) => f);
  return { title: parts[0].trim(), type: flags.find((f) => GRID_TYPES.includes(f)) || 'text', readonly: flags.includes('readonly') };
}
const gridTrue = (v) => ['true', '1', 'yes', 'x', '✓'].includes(String(v).trim().toLowerCase());
/** Compares two cells of a column of type t, for sorting. */
function gridCompare(t, a, b) {
  if (t === 'number') return (num(a, -Infinity) - num(b, -Infinity)) || 0;
  if (t === 'check') return Number(gridTrue(a)) - Number(gridTrue(b));
  return String(a).localeCompare(String(b), undefined, { numeric: true, sensitivity: 'base' });
}
/**
 * Whether a cell passes the filter f of its column: text that it contains (any case); for numbers and dates also
 * > < >= <= = and != with a value ("> 30", "<= 2026-06-30"); for a check column "yes" or "no".
 */
function gridMatch(t, cell, f) {
  f = String(f ?? '').trim();
  if (!f) return true;
  if (t === 'check') return f === 'yes' ? gridTrue(cell) : f === 'no' ? !gridTrue(cell) : true;
  const m = /^(>=|<=|!=|>|<|=)\s*(.*)$/.exec(f);
  if (m && (t === 'number' || t === 'date')) {
    const c = t === 'number' ? gridCompare(t, cell, m[2]) : String(cell).localeCompare(m[2].trim());
    return { '>': c > 0, '<': c < 0, '>=': c >= 0, '<=': c <= 0, '=': c === 0, '!=': c !== 0 }[m[1]];
  }
  return String(cell).toLowerCase().includes(f.toLowerCase());
}
/** The rows a DataGrid shows, as indexes into its data: filtered, then sorted (p.wfSort: [column, 1 or -1]). */
function gridView(p) {
  const cols = lines(p.columns).map(gridColumn);
  const rows = tableRows(p.rows);
  const filters = p.wfFilters || [];
  let out = rows.map((_, i) => i).filter((i) => cols.every((c, k) => gridMatch(c.type, rows[i][k] ?? '', filters[k])));
  const [col, dir] = p.wfSort || [-1, 0];
  if (col >= 0 && col < cols.length && dir) out.sort((a, b) => dir * gridCompare(cols[col].type, rows[a][col] ?? '', rows[b][col] ?? '') || a - b);
  return out;
}
/** The rows of a DataGrid (the body of its table). */
function gridBody(p) {
  const cols = lines(p.columns).map(gridColumn);
  const rows = tableRows(p.rows);
  const sel = int(p.itemIndex, -1);
  const edit = p.editable !== false;
  const view = gridView(p);
  if (!view.length) return `<tr class="wf-grid-none"><td colspan="${cols.length || 1}">${rows.length ? 'No rows match the filter' : 'No rows'}</td></tr>`;
  return view
    .map((i) => {
      const cells = cols
        .map((c, k) => {
          const v = rows[i][k] ?? '';
          const ro = !edit || c.readonly;
          if (c.type === 'check')
            return `<td class="wf-grid-check" data-c="${k}"><input type="checkbox"${gridTrue(v) ? ' checked' : ''}${ro ? ' disabled' : ''} tabindex="-1"></td>`;
          return `<td data-c="${k}" class="${c.type === 'number' ? 'wf-grid-num' : ''}${ro ? ' wf-ro' : ''}">${esc(v)}</td>`;
        })
        .join('');
      return `<tr data-i="${i}"${i === sel ? ' class="wf-on"' : ''}>${cells}</tr>`;
    })
    .join('');
}

/** The colours of the series of a Chart: from the theme first. */
const CHART_COLORS = ['var(--wgd-brand-primary, #2563eb)', 'var(--wgd-status-success, #16a34a)', 'var(--wgd-status-warning, #d97706)',
  'var(--wgd-status-error, #dc2626)', 'var(--wgd-status-info, #0891b2)', '#7c3aed', '#db2777', '#65a30d', '#0d9488', '#9333ea'];
const CHART_KINDS = ['line', 'bar', 'stackedBar', 'pie', 'donut', 'timeSeries', 'heatMap', 'radar', 'rose', 'scatter', 'sankey'];
/** A time as in a TimeSeries ("2026-01-05", "2026-01-05 14:30", "2026-01-05T14:30"), as milliseconds; NaN if not. */
function chartTime(s) {
  const m = /^(\d{4})-(\d{2})-(\d{2})(?:[T ](\d{1,2}):(\d{2})(?::(\d{2}))?)?$/.exec(String(s ?? '').trim());
  return m ? new Date(+m[1], +m[2] - 1, +m[3], +(m[4] || 0), +(m[5] || 0), +(m[6] || 0)).getTime() : NaN;
}
/**
 * The series of a Chart, from its lines: "Name | 12, 19, 15" (a value per label; a TimeSeries may also give each
 * value its own time: "Name | 2026-01-05: 12, 2026-02-10 08:00: 19").
 */
function chartSeries(v) {
  return lines(v).map((l, k) => {
    const bar = l.indexOf('|');
    const name = bar < 0 ? `Series ${k + 1}` : l.slice(0, bar).trim();
    const points = (bar < 0 ? l : l.slice(bar + 1))
      .split(/[,;]/)
      .map((x) => x.trim())
      .filter((x) => x)
      .map((x) => {
        // a point of a scatter plot: "x y"
        const xy = /^(-?[\d.]+(?:e-?\d+)?)\s+(-?[\d.]+(?:e-?\d+)?)$/i.exec(x);
        if (xy) return { x: Number(xy[1]), v: Number(xy[2]) };
        const c = x.lastIndexOf(':');
        const t = c > 0 ? chartTime(x.slice(0, c)) : NaN;
        return isNaN(t) ? { v: num(x, NaN) } : { t, v: num(x.slice(c + 1), NaN) };
      });
    return { name, points };
  });
}
/** About n round steps from lo to hi: [first, step, last]. */
function niceScale(lo, hi, n) {
  if (lo === hi) [lo, hi] = lo === 0 ? [0, 1] : [Math.min(0, lo), Math.max(0, hi)];
  const raw = (hi - lo) / n;
  const mag = Math.pow(10, Math.floor(Math.log10(raw)));
  const step = [1, 2, 2.5, 5, 10].map((f) => f * mag).find((s) => s >= raw) || 10 * mag;
  return [Math.floor(lo / step) * step, step, Math.ceil(hi / step) * step];
}
const fmtNum = (v) => (Math.abs(v) >= 1e6 ? `${+(v / 1e6).toFixed(1)}M` : Math.abs(v) >= 1e4 ? `${+(v / 1e3).toFixed(1)}k` : String(+v.toFixed(2)));
/** A line through the points, straight or smooth (Catmull-Rom as Bézier curves). */
function chartPath(pts, smooth) {
  if (!pts.length) return '';
  if (!smooth || pts.length < 3) return 'M' + pts.map((q) => `${q[0].toFixed(1)},${q[1].toFixed(1)}`).join('L');
  let d = `M${pts[0][0].toFixed(1)},${pts[0][1].toFixed(1)}`;
  for (let i = 0; i < pts.length - 1; i++) {
    const [p0, p1, p2, p3] = [pts[i - 1] || pts[i], pts[i], pts[i + 1], pts[i + 2] || pts[i + 1]];
    const c1 = [p1[0] + (p2[0] - p0[0]) / 6, p1[1] + (p2[1] - p0[1]) / 6];
    const c2 = [p2[0] - (p3[0] - p1[0]) / 6, p2[1] - (p3[1] - p1[1]) / 6];
    d += `C${c1[0].toFixed(1)},${c1[1].toFixed(1)} ${c2[0].toFixed(1)},${c2[1].toFixed(1)} ${p2[0].toFixed(1)},${p2[1].toFixed(1)}`;
  }
  return d;
}
/** The SVG of a Chart of width W and height H. Every mark has data-s (series) and data-i (point) for the tooltip. */
function chartSvg(p, W, H) {
  const kind = word(p.kind, CHART_KINDS);
  const labels = lines(p.labels);
  const series = chartSeries(p.series);
  const svg = (body) => `<svg width="${W}" height="${H}" viewBox="0 0 ${W} ${H}">${body}</svg>`;
  const empty = (why) => svg(`<text x="${W / 2}" y="${H / 2}" text-anchor="middle" class="wf-chart-muted">${esc(why)}</text>`);
  if (W < 20 || H < 20) return '';
  if (!series.length) return empty('No series');
  if (kind === 'pie' || kind === 'donut') {
    const pts = series[0].points.map((q, i) => ({ v: Math.max(0, q.v || 0), i })).filter((q) => q.v > 0);
    const total = pts.reduce((a, q) => a + q.v, 0);
    if (!total) return empty('No values');
    const r = Math.min(W, H) / 2 - 6;
    const cx = W / 2;
    const cy = H / 2;
    const r0 = kind === 'donut' ? r * 0.6 : 0;
    let a = -Math.PI / 2;
    let out = '';
    for (const q of pts) {
      const b = a + (q.v / total) * Math.PI * 2;
      const big = b - a > Math.PI ? 1 : 0;
      const pt = (rr, t) => `${(cx + rr * Math.cos(t)).toFixed(2)},${(cy + rr * Math.sin(t)).toFixed(2)}`;
      const d = pts.length === 1
        ? `M${cx - r},${cy}a${r},${r} 0 1,0 ${2 * r},0a${r},${r} 0 1,0 ${-2 * r},0` + (r0 ? `M${cx - r0},${cy}a${r0},${r0} 0 1,1 ${2 * r0},0a${r0},${r0} 0 1,1 ${-2 * r0},0` : '')
        : r0
          ? `M${pt(r, a)}A${r},${r} 0 ${big},1 ${pt(r, b)}L${pt(r0, b)}A${r0},${r0} 0 ${big},0 ${pt(r0, a)}Z`
          : `M${cx},${cy}L${pt(r, a)}A${r},${r} 0 ${big},1 ${pt(r, b)}Z`;
      out += `<path d="${d}" fill="${CHART_COLORS[q.i % CHART_COLORS.length]}" fill-rule="evenodd" class="wf-chart-mark wf-chart-slice" data-s="0" data-i="${q.i}"/>`;
      a = b;
    }
    if (r0) out += `<text x="${cx}" y="${cy}" text-anchor="middle" dominant-baseline="central" class="wf-chart-total">${esc(fmtNum(total))}</text>`;
    return svg(out);
  }
  if (kind === 'rose') {
    // a sector per label, all as wide; the area grows with the value
    const vals = series[0].points.map((q) => Math.max(0, q.v || 0));
    const max = Math.max(0, ...vals);
    if (!max) return empty('No values');
    const R = Math.min(W, H) / 2 - 6;
    const cx = W / 2;
    const cy = H / 2;
    const da = (Math.PI * 2) / vals.length;
    const pt = (rr, t) => `${(cx + rr * Math.cos(t)).toFixed(2)},${(cy + rr * Math.sin(t)).toFixed(2)}`;
    let out = [0.25, 0.5, 0.75, 1].map((f) => `<circle cx="${cx}" cy="${cy}" r="${(R * Math.sqrt(f)).toFixed(1)}" fill="none" class="wf-chart-grid"/>`).join('');
    vals.forEach((v, i) => {
      if (!v) return;
      const r = R * Math.sqrt(v / max);
      const a = -Math.PI / 2 + i * da;
      const d = vals.length === 1 ? `M${cx - r},${cy}a${r},${r} 0 1,0 ${2 * r},0a${r},${r} 0 1,0 ${-2 * r},0` : `M${cx},${cy}L${pt(r, a)}A${r},${r} 0 ${da > Math.PI ? 1 : 0},1 ${pt(r, a + da)}Z`;
      out += `<path d="${d}" fill="${CHART_COLORS[i % CHART_COLORS.length]}" fill-opacity="0.85" class="wf-chart-mark wf-chart-slice" data-s="0" data-i="${i}"/>`;
    });
    return svg(out);
  }
  if (kind === 'radar') {
    // a spoke per label, a polygon per series
    const n = Math.max(labels.length, ...series.map((s) => s.points.length));
    if (n < 3) return empty('A radar chart needs 3 labels or more');
    const vals = series.flatMap((s) => s.points.map((q) => q.v)).filter((v) => !isNaN(v));
    const [, step, top] = niceScale(0, Math.max(0, ...vals), 4);
    const room = Math.min(60, 8 + 6.5 * Math.max(0, ...labels.map((l) => l.length)));
    const R = Math.max(10, Math.min(W / 2 - room, H / 2 - 18));
    const cx = W / 2;
    const cy = H / 2;
    const at = (i, f) => [cx + R * f * Math.sin((i * 2 * Math.PI) / n), cy - R * f * Math.cos((i * 2 * Math.PI) / n)];
    const poly = (f) => Array.from({ length: n }, (_, i) => at(i, f).map((c) => c.toFixed(1)).join(',')).join(' ');
    let out = '';
    for (let v = step; v <= top + step / 2; v += step) {
      out += `<polygon points="${poly(v / top)}" fill="none" class="wf-chart-grid"/>`;
      out += `<text x="${cx + 3}" y="${(cy - (R * v) / top).toFixed(1)}" dominant-baseline="central" class="wf-chart-axis wf-chart-small">${esc(fmtNum(+v.toFixed(10)))}</text>`;
    }
    for (let i = 0; i < n; i++) {
      const [x, y] = at(i, 1);
      const [lx, ly] = at(i, 1 + 14 / R);
      out += `<line x1="${cx}" y1="${cy}" x2="${x.toFixed(1)}" y2="${y.toFixed(1)}" class="wf-chart-grid"/>`;
      const anchor = Math.abs(lx - cx) < 4 ? 'middle' : lx > cx ? 'start' : 'end';
      out += `<text x="${lx.toFixed(1)}" y="${ly.toFixed(1)}" text-anchor="${anchor}" dominant-baseline="central" class="wf-chart-axis">${esc(labels[i] ?? '')}</text>`;
    }
    series.forEach((s, k) => {
      const c = CHART_COLORS[k % CHART_COLORS.length];
      const pts = Array.from({ length: n }, (_, i) => at(i, Math.max(0, s.points[i]?.v || 0) / top));
      out += `<polygon points="${pts.map((q) => q.map((c2) => c2.toFixed(1)).join(',')).join(' ')}" fill="${c}" fill-opacity="0.18" stroke="${c}" stroke-width="2" stroke-linejoin="round"/>`;
      out += pts.map((q, i) => (s.points[i] ? `<circle cx="${q[0].toFixed(1)}" cy="${q[1].toFixed(1)}" r="3.5" fill="${c}" class="wf-chart-mark wf-chart-dot" data-s="${k}" data-i="${i}"/>` : '')).join('');
    });
    return svg(out);
  }
  if (kind === 'sankey') return sankeySvg(series, W, H) || empty('No flows: write From -> To | 12');
  if (kind === 'scatter') {
    const pts = series.flatMap((s) => s.points.filter((q) => q.x !== undefined && !isNaN(q.v)));
    if (!pts.length) return empty('No points: write Name | 1 2, 3 4.5');
    const xs = pts.map((q) => q.x);
    const [x0, xstep, x1] = niceScale(Math.min(...xs), Math.max(...xs), Math.max(2, Math.min(8, Math.floor(W / 70))));
    const [y0, ystep, y1] = niceScale(Math.min(...pts.map((q) => q.v)), Math.max(...pts.map((q) => q.v)), Math.max(2, Math.min(6, Math.floor(H / 40))));
    const yt = [];
    for (let v = y0; v <= y1 + ystep / 2; v += ystep) yt.push(+v.toFixed(10));
    const left = 10 + 7 * Math.max(...yt.map((t) => fmtNum(t).length));
    const right = W - 12;
    const top = 8;
    const bottom = H - 22;
    const X = (v) => left + ((v - x0) / (x1 - x0)) * (right - left);
    const Y = (v) => bottom - ((v - y0) / (y1 - y0)) * (bottom - top);
    let out = yt.map((t) => `<line x1="${left}" x2="${right}" y1="${Y(t).toFixed(1)}" y2="${Y(t).toFixed(1)}" class="wf-chart-grid"/><text x="${left - 6}" y="${Y(t).toFixed(1)}" text-anchor="end" dominant-baseline="central" class="wf-chart-axis">${esc(fmtNum(t))}</text>`).join('');
    for (let v = x0; v <= x1 + xstep / 2; v += xstep) {
      const t = +v.toFixed(10);
      out += `<line x1="${X(t).toFixed(1)}" x2="${X(t).toFixed(1)}" y1="${top}" y2="${bottom}" class="wf-chart-grid"/><text x="${X(t).toFixed(1)}" y="${H - 6}" text-anchor="middle" class="wf-chart-axis">${esc(fmtNum(t))}</text>`;
    }
    series.forEach((s, k) => {
      s.points.forEach((q, i) => {
        if (q.x === undefined || isNaN(q.v)) return;
        out += `<circle cx="${X(q.x).toFixed(1)}" cy="${Y(q.v).toFixed(1)}" r="4.5" fill="${CHART_COLORS[k % CHART_COLORS.length]}" fill-opacity="0.8" class="wf-chart-mark wf-chart-dot" data-s="${k}" data-i="${i}"/>`;
      });
    });
    return svg(out);
  }
  if (kind === 'heatMap') {
    const cols = Math.max(labels.length, ...series.map((s) => s.points.length));
    const vals = series.flatMap((s) => s.points.map((q) => q.v)).filter((v) => !isNaN(v));
    if (!cols || !vals.length) return empty('No values');
    const lo = Math.min(...vals);
    const hi = Math.max(...vals);
    const left = Math.min(W / 3, 8 + 7 * Math.max(...series.map((s) => s.name.length)));
    const top = labels.length ? 20 : 4;
    const cw = (W - left - 4) / cols;
    const ch = (H - top - 4) / series.length;
    let out = labels.map((l, j) => `<text x="${left + cw * (j + 0.5)}" y="14" text-anchor="middle" class="wf-chart-axis">${esc(l)}</text>`).join('');
    series.forEach((s, k) => {
      out += `<text x="${left - 6}" y="${top + ch * (k + 0.5)}" text-anchor="end" dominant-baseline="central" class="wf-chart-axis">${esc(s.name)}</text>`;
      s.points.forEach((q, j) => {
        if (isNaN(q.v)) return;
        const f = hi > lo ? (q.v - lo) / (hi - lo) : 1;
        out += `<rect x="${(left + cw * j + 1).toFixed(1)}" y="${(top + ch * k + 1).toFixed(1)}" width="${Math.max(0, cw - 2).toFixed(1)}" height="${Math.max(0, ch - 2).toFixed(1)}" rx="3" fill="${CHART_COLORS[0]}" fill-opacity="${(0.1 + f * 0.85).toFixed(2)}" class="wf-chart-mark" data-s="${k}" data-i="${j}"/>`;
        if (cw > 26 && ch > 16)
          out += `<text x="${left + cw * (j + 0.5)}" y="${top + ch * (k + 0.5)}" text-anchor="middle" dominant-baseline="central" class="wf-chart-cell${f > 0.55 ? ' wf-on' : ''}">${esc(fmtNum(q.v))}</text>`;
      });
    });
    return svg(out);
  }
  // Charts with axes: line, bar, stackedBar, timeSeries.
  const n = Math.max(labels.length, ...series.map((s) => s.points.length));
  if (!n) return empty('No values');
  const stacked = kind === 'stackedBar';
  let lo = 0;
  let hi = 0;
  for (let i = 0; i < n; i++) {
    let pos = 0;
    let neg = 0;
    for (const s of series) {
      const v = s.points[i]?.v;
      if (v === undefined || isNaN(v)) continue;
      if (stacked) v >= 0 ? (pos += v) : (neg += v);
      else [lo, hi] = [Math.min(lo, v), Math.max(hi, v)];
    }
    if (stacked) [lo, hi] = [Math.min(lo, neg), Math.max(hi, pos)];
  }
  const [y0, step, y1] = niceScale(lo, hi, Math.max(2, Math.min(6, Math.floor(H / 40))));
  const ticks = [];
  for (let v = y0; v <= y1 + step / 2; v += step) ticks.push(+v.toFixed(10));
  const left = 10 + 7 * Math.max(...ticks.map((t) => fmtNum(t).length));
  const top = 8;
  const bottom = H - 22;
  const right = W - 10;
  const y = (v) => bottom - ((v - y0) / (y1 - y0)) * (bottom - top);
  let out = ticks
    .map((t) => `<line x1="${left}" x2="${right}" y1="${y(t).toFixed(1)}" y2="${y(t).toFixed(1)}" class="wf-chart-grid${t === 0 ? ' wf-zero' : ''}"/>` +
      `<text x="${left - 6}" y="${y(t).toFixed(1)}" text-anchor="end" dominant-baseline="central" class="wf-chart-axis">${esc(fmtNum(t))}</text>`)
    .join('');
  // x: the labels evenly; a TimeSeries by time (the labels or the times of the points)
  const times = kind === 'timeSeries' ? series.flatMap((s) => s.points.map((q, i) => q.t ?? chartTime(labels[i]))).filter((t) => !isNaN(t)) : [];
  const timed = times.length > 0;
  const [t0, t1] = timed ? [Math.min(...times), Math.max(...times)] : [0, 0];
  const band = (right - left) / n;
  const xAt = (s, i) => {
    if (timed) {
      const t = s.points[i]?.t ?? chartTime(labels[i]);
      return isNaN(t) ? NaN : t1 > t0 ? left + ((t - t0) / (t1 - t0)) * (right - left) : (left + right) / 2;
    }
    return kind === 'line' || kind === 'timeSeries' ? (n > 1 ? left + (i * (right - left)) / (n - 1) : (left + right) / 2) : left + band * (i + 0.5);
  };
  if (timed) {
    const span = t1 - t0;
    const k = Math.max(2, Math.min(6, Math.floor((right - left) / 90)));
    for (let j = 0; j <= k; j++) {
      const t = t0 + (span * j) / k;
      const d = new Date(t);
      const text = span < 2 * 864e5 ? d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' }) : d.toLocaleDateString(undefined, { day: 'numeric', month: 'short' });
      out += `<text x="${left + ((right - left) * j) / k}" y="${H - 6}" text-anchor="${j === 0 ? 'start' : j === k ? 'end' : 'middle'}" class="wf-chart-axis">${esc(text)}</text>`;
    }
  } else {
    const every = Math.max(1, Math.ceil((n * 46) / (right - left)));
    labels.forEach((l, i) => {
      if (i % every === 0) out += `<text x="${xAt(series[0], i).toFixed(1)}" y="${H - 6}" text-anchor="middle" class="wf-chart-axis">${esc(l)}</text>`;
    });
  }
  if (kind === 'bar' || stacked) {
    const pos = new Array(n).fill(0);
    const neg = new Array(n).fill(0);
    const bw = stacked ? band * 0.6 : (band * 0.75) / series.length;
    series.forEach((s, k) => {
      s.points.forEach((q, i) => {
        if (isNaN(q.v) || i >= n) return;
        let from;
        let to;
        if (stacked) {
          const base = q.v >= 0 ? pos[i] : neg[i];
          [from, to] = [base, base + q.v];
          q.v >= 0 ? (pos[i] = to) : (neg[i] = to);
        } else [from, to] = [0, q.v];
        const x = stacked ? left + band * (i + 0.2) : left + band * (i + 0.125) + bw * k;
        const ya = y(Math.max(from, to));
        out += `<rect x="${x.toFixed(1)}" y="${ya.toFixed(1)}" width="${Math.max(1, bw - (stacked ? 0 : 1)).toFixed(1)}" height="${Math.max(0, y(Math.min(from, to)) - ya).toFixed(1)}" rx="${stacked ? 0 : 2}" fill="${CHART_COLORS[k % CHART_COLORS.length]}" class="wf-chart-mark" data-s="${k}" data-i="${i}"/>`;
      });
    });
    return svg(out);
  }
  series.forEach((s, k) => {
    const pts = s.points.map((q, i) => [xAt(s, i), isNaN(q.v) ? NaN : y(q.v), i]).filter((q) => !isNaN(q[0]) && !isNaN(q[1]));
    if (timed) pts.sort((a, b) => a[0] - b[0]);
    const c = CHART_COLORS[k % CHART_COLORS.length];
    out += `<path d="${chartPath(pts, !!p.smooth)}" fill="none" stroke="${c}" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"/>`;
    out += pts.map((q) => `<circle cx="${q[0].toFixed(1)}" cy="${q[1].toFixed(1)}" r="3.5" fill="${c}" class="wf-chart-mark wf-chart-dot" data-s="${k}" data-i="${q[2]}"/>`).join('');
  });
  return svg(out);
}
/**
 * The SVG of a Sankey diagram: every series is a flow "From -> To | value"; the nodes stand in columns, from the
 * sources on the left to the ends on the right, as high as what flows through them.
 */
function sankeySvg(series, W, H) {
  const links = [];
  const names = [];
  const node = (n) => (names.includes(n) ? names.indexOf(n) : names.push(n) - 1);
  series.forEach((s, k) => {
    const m = /^(.*?)\s*(?:->|→)\s*(.*)$/.exec(s.name);
    const v = s.points[0]?.v;
    if (m && m[1] && m[2] && v > 0) links.push({ s: node(m[1].trim()), t: node(m[2].trim()), v, k });
  });
  if (!links.length) return '';
  const n = names.length;
  // columns: the longest way from a source (a loop is cut off after n steps)
  const depth = new Array(n).fill(0);
  for (let r = 0; r < n; r++) for (const l of links) if (depth[l.t] < depth[l.s] + 1 && depth[l.s] + 1 < n) depth[l.t] = depth[l.s] + 1;
  // nodes without a way out go to the last column
  const cols = Math.max(...depth) + 1;
  names.forEach((_, i) => {
    if (!links.some((l) => l.s === i)) depth[i] = cols - 1;
  });
  const value = names.map((_, i) => Math.max(links.filter((l) => l.t === i).reduce((a, l) => a + l.v, 0), links.filter((l) => l.s === i).reduce((a, l) => a + l.v, 0)));
  const pad = 10;
  const nw = 12;
  const top = 6;
  const bottom = H - 6;
  const column = (c) => names.map((_, i) => i).filter((i) => depth[i] === c);
  let scale = Infinity;
  for (let c = 0; c < cols; c++) {
    const ns = column(c);
    if (ns.length) scale = Math.min(scale, (bottom - top - pad * (ns.length - 1)) / ns.reduce((a, i) => a + value[i], 0));
  }
  const x0 = 4;
  const x1 = W - 4 - nw;
  const X = (c) => (cols > 1 ? x0 + ((x1 - x0) * c) / (cols - 1) : W / 2 - nw / 2);
  const Y = new Array(n);
  for (let c = 0; c < cols; c++) {
    const ns = column(c);
    const h = ns.reduce((a, i) => a + value[i] * scale, 0) + pad * (ns.length - 1);
    let y = top + (bottom - top - h) / 2;
    for (const i of ns) {
      Y[i] = y;
      y += value[i] * scale + pad;
    }
  }
  // where each flow leaves and arrives: in the order of the other end, top to bottom
  const outAt = Y.slice();
  const inAt = Y.slice();
  const order = links.slice().sort((a, b) => Y[a.t] - Y[b.t] || Y[a.s] - Y[b.s]);
  const ends = new Map();
  for (const l of order) {
    ends.set(l, { sy: outAt[l.s] });
    outAt[l.s] += l.v * scale;
  }
  for (const l of links.slice().sort((a, b) => Y[a.s] - Y[b.s])) {
    ends.get(l).ty = inAt[l.t];
    inAt[l.t] += l.v * scale;
  }
  let out = '';
  for (const l of links) {
    const { sy, ty } = ends.get(l);
    const h = l.v * scale;
    const xa = X(depth[l.s]) + nw;
    const xb = X(depth[l.t]);
    const xm = (xa + xb) / 2;
    const f = (v) => v.toFixed(1);
    out += `<path d="M${f(xa)},${f(sy)}C${f(xm)},${f(sy)} ${f(xm)},${f(ty)} ${f(xb)},${f(ty)}L${f(xb)},${f(ty + h)}C${f(xm)},${f(ty + h)} ${f(xm)},${f(sy + h)} ${f(xa)},${f(sy + h)}Z" fill="${CHART_COLORS[l.s % CHART_COLORS.length]}" fill-opacity="0.35" class="wf-chart-mark wf-chart-flow" data-s="${l.k}" data-i="0"/>`;
  }
  names.forEach((name, i) => {
    const x = X(depth[i]);
    const h = Math.max(1, value[i] * scale);
    out += `<rect x="${x.toFixed(1)}" y="${Y[i].toFixed(1)}" width="${nw}" height="${h.toFixed(1)}" rx="2" fill="${CHART_COLORS[i % CHART_COLORS.length]}"/>`;
    const last = depth[i] === cols - 1 && cols > 1;
    out += `<text x="${(last ? x - 6 : x + nw + 6).toFixed(1)}" y="${(Y[i] + h / 2).toFixed(1)}" text-anchor="${last ? 'end' : 'start'}" dominant-baseline="central" class="wf-chart-axis wf-chart-node">${esc(name)}</text>`;
  });
  return `<svg width="${W}" height="${H}" viewBox="0 0 ${W} ${H}">${out}</svg>`;
}

/** The legend of a Chart: the series, or for a pie or donut the labels. */
function chartLegend(p) {
  const kind = word(p.kind, CHART_KINDS);
  if (p.legend === false || kind === 'heatMap' || kind === 'sankey') return '';
  const names = kind === 'pie' || kind === 'donut' || kind === 'rose' ? lines(p.labels) : chartSeries(p.series).map((s) => s.name);
  return names.map((n, k) => `<span><i style="background:${CHART_COLORS[k % CHART_COLORS.length]}"></i>${esc(n)}</span>`).join('');
}

/**
 * The nodes of a TreeView, from its lines: the indentation (two spaces or a tab per level) makes a line a child of
 * the line above it with less indentation. Each node has its text, level, parent (index, -1 at the top), path (the
 * texts from the top, joined with /) and kids.
 */
function treeNodes(v) {
  const raw = (Array.isArray(v) ? v.map(String) : String(v ?? '').split('\n')).filter((l) => l.trim() !== '');
  const nodes = [];
  const stack = [];
  for (const l of raw) {
    const indent = /^[ \t]*/.exec(l)[0].replace(/\t/g, '  ').length;
    let level = Math.floor(indent / 2);
    level = Math.min(level, stack.length);
    stack.length = level;
    const parent = level ? stack[level - 1] : -1;
    const text = l.trim();
    const node = { text, level, parent, path: parent >= 0 ? `${nodes[parent].path}/${text}` : text, kids: [] };
    nodes.push(node);
    if (parent >= 0) nodes[parent].kids.push(nodes.length - 1);
    stack.push(nodes.length - 1);
  }
  return nodes;
}
/** The ticks of a TreeView made whole: a ticked branch has all below it ticked, and a branch with all its children ticked is ticked. */
function treeTicks(nodes, ticked) {
  const on = new Set(Array.isArray(ticked) ? ticked.map(String) : lines(ticked));
  const t = nodes.map((n) => on.has(n.path));
  nodes.forEach((n, i) => {
    if (t[i]) for (const k of n.kids) t[k] = true;
  });
  for (let i = nodes.length - 1; i >= 0; i--) if (nodes[i].kids.length) t[i] = nodes[i].kids.every((k) => t[k]);
  return t;
}
/** Whether node i of a TreeView shows: all the branches above it are open. */
function treeShown(nodes, i, open) {
  for (let q = nodes[i].parent; q >= 0; q = nodes[q].parent) if (!open.has(nodes[q].path)) return false;
  return true;
}
const TREE_FOLDER = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M1.5 4.5v8h13v-7H7.5L6 4H2z" fill="currentColor" fill-opacity=".25" stroke="currentColor"/></svg>';
const TREE_FILE = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3.5 1.5h6l3 3v10h-9z" fill="none" stroke="currentColor"/><path d="M9.5 1.5v3h3" fill="none" stroke="currentColor"/></svg>';

/** The icons of IconButton (24×24, drawn with lines): the name and the inside of an <svg>. */
const LOOK_ICON = {
  new: '<path d="M14 3H6v18h12V7z"/><path d="M14 3v4h4M12 11v6M9 14h6"/>',
  open: '<path d="M3 19V5h6l2 2h7v3"/><path d="M3 19l3-8h16l-3 8z"/>',
  save: '<path d="M5 3h11l3 3v15H5z"/><path d="M8 3v5h7V3"/><path d="M8 21v-7h8v7"/>',
  print: '<path d="M7 9V3h10v6"/><rect x="3" y="9" width="18" height="8" rx="1"/><path d="M7 14h10v7H7z"/>',
  cut: '<circle cx="6" cy="18" r="3"/><circle cx="18" cy="18" r="3"/><path d="M8 16L19 4M16 16L5 4"/>',
  copy: '<rect x="8" y="8" width="13" height="13" rx="2"/><path d="M16 8V3H3v13h5"/>',
  paste: '<path d="M9 4H5v17h14V4h-4"/><path d="M9 2h6v4H9z"/>',
  undo: '<path d="M9 14L4 9l5-5"/><path d="M4 9h11a5 5 0 010 10h-3"/>',
  redo: '<path d="M15 14l5-5-5-5"/><path d="M20 9H9a5 5 0 000 10h3"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="M21 21l-5-5"/>',
  zoomIn: '<circle cx="11" cy="11" r="7"/><path d="M21 21l-5-5M8 11h6M11 8v6"/>',
  zoomOut: '<circle cx="11" cy="11" r="7"/><path d="M21 21l-5-5M8 11h6"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M12 2v3M12 19v3M2 12h3M19 12h3M4.9 4.9L7 7M17 17l2.1 2.1M4.9 19.1L7 17M17 7l2.1-2.1"/>',
  add: '<path d="M12 5v14M5 12h14"/>',
  remove: '<path d="M5 12h14"/>',
  delete: '<path d="M4 7h16M10 11v6M14 11v6"/><path d="M6 7l1 14h10l1-14M9 7V4h6v3"/>',
  edit: '<path d="M4 20h4L19 9l-4-4L4 16z"/><path d="M13 7l4 4"/>',
  close: '<path d="M6 6l12 12M18 6L6 18"/>',
  check: '<path d="M5 12l5 5L20 7"/>',
  refresh: '<path d="M20 11a8 8 0 10-2.3 5.7"/><path d="M20 4v7h-7"/>',
  home: '<path d="M3 11l9-8 9 8"/><path d="M5 10v10h5v-6h4v6h5V10"/>',
  user: '<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0116 0"/>',
  mail: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M3 7l9 6 9-6"/>',
  calendar: '<rect x="3" y="5" width="18" height="16" rx="2"/><path d="M3 10h18M8 3v4M16 3v4"/>',
  folder: '<path d="M3 6h6l2 2h10v11H3z"/>',
  file: '<path d="M14 3H6v18h12V7z"/><path d="M14 3v4h4"/>',
  image: '<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="9" cy="10" r="2"/><path d="M21 16l-5-5-9 9"/>',
  link: '<path d="M10 14a4 4 0 006 0l3-3a4 4 0 00-6-6l-1 1M14 10a4 4 0 00-6 0l-3 3a4 4 0 006 6l1-1"/>',
  lock: '<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V7a4 4 0 018 0v4"/>',
  download: '<path d="M12 4v11M7 10l5 5 5-5M5 20h14"/>',
  upload: '<path d="M12 16V5M7 10l5-5 5 5M5 20h14"/>',
  filter: '<path d="M3 5h18l-7 8v6l-4 2v-8z"/>',
  sort: '<path d="M7 4v16M4 17l3 3 3-3M17 20V4M14 7l3-3 3 3"/>',
  list: '<path d="M9 6h11M9 12h11M9 18h11M4.5 6h.01M4.5 12h.01M4.5 18h.01"/>',
  grid: '<path d="M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z"/>',
  menu: '<path d="M4 6h16M4 12h16M4 18h16"/>',
  more: '<path d="M5 12h.01M12 12h.01M19 12h.01"/>',
  bold: '<path d="M7 4h6a4 4 0 010 8H7zM7 12h7a4 4 0 010 8H7z"/>',
  italic: '<path d="M10 4h8M6 20h8M14 4l-4 16"/>',
  underline: '<path d="M7 4v7a5 5 0 0010 0V4M5 21h14"/>',
  alignLeft: '<path d="M4 6h16M4 10h10M4 14h16M4 18h10"/>',
  alignCenter: '<path d="M4 6h16M7 10h10M4 14h16M7 18h10"/>',
  alignRight: '<path d="M4 6h16M10 10h10M4 14h16M10 18h10"/>',
  play: '<path d="M7 4l13 8-13 8z"/>',
  pause: '<path d="M8 5v14M16 5v14"/>',
  stop: '<rect x="6" y="6" width="12" height="12" rx="1"/>',
  previous: '<path d="M15 5l-7 7 7 7"/>',
  next: '<path d="M9 5l7 7-7 7"/>',
  up: '<path d="M5 15l7-7 7 7"/>',
  down: '<path d="M5 9l7 7 7-7"/>',
  star: '<path d="M12 3l2.8 5.8 6.2.9-4.5 4.4 1.1 6.2L12 17.3l-5.6 3 1.1-6.2L3 9.7l6.2-.9z"/>',
  heart: '<path d="M12 20s-8-5-8-11a4.5 4.5 0 018-2.8A4.5 4.5 0 0120 9c0 6-8 11-8 11z"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7.5h.01"/>',
  help: '<circle cx="12" cy="12" r="9"/><path d="M9.5 9a2.5 2.5 0 114 2c-1 .7-1.5 1.2-1.5 2.5M12 17h.01"/>',
  warning: '<path d="M12 3l10 18H2z"/><path d="M12 10v4M12 17.5h.01"/>',
  bell: '<path d="M6 16V11a6 6 0 0112 0v5l2 2H4z"/><path d="M10 20a2 2 0 004 0"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M2 12h2M20 12h2M5 5l1.5 1.5M17.5 17.5L19 19M5 19l1.5-1.5M17.5 6.5L19 5"/>',
  moon: '<path d="M20 14A8 8 0 0110 4a8 8 0 1010 10z"/>',
  power: '<path d="M12 3v9"/><path d="M6.3 7a8 8 0 1011.4 0"/>',
};
/** The names of the icons of IconButton, in order. */
export const ICON_NAMES = Object.keys(LOOK_ICON);
/** Icon name as an <svg> (an unknown name: none). */
const iconSvg = (name) =>
  LOOK_ICON[name]
    ? `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${LOOK_ICON[name]}</svg>`
    : '';

/**
 * A list that opens under element el (fixed, so no container clips it): items are [value, html]; pick(value) is
 * called with the one chosen. Gives an object to move the choice (move(+1/-1)), choose it (enter()), and close it.
 */
function popupList(el, items, pick) {
  const pop = document.createElement('div');
  pop.className = 'wf-pop';
  pop.setAttribute('role', 'listbox');
  pop.innerHTML = items.map(([v, html], i) => `<div class="wf-pop-item" role="option" data-i="${i}">${html}</div>`).join('');
  (el.closest('.wf-gui') || document.body).appendChild(pop);
  pop.style.left = '0px';
  pop.style.top = '0px';
  const o = pop.getBoundingClientRect();
  const r = el.getBoundingClientRect();
  pop.style.minWidth = `${r.width}px`;
  const h = pop.offsetHeight;
  const below = r.bottom + 2 + h <= window.innerHeight || r.top - 2 - h < 0;
  pop.style.left = `${Math.max(4, Math.min(r.left, window.innerWidth - pop.offsetWidth - 4)) - o.left}px`;
  pop.style.top = `${(below ? r.bottom + 2 : r.top - 2 - h) - o.top}px`;
  let at = -1;
  const mark = () => pop.querySelectorAll('.wf-pop-item').forEach((d, i) => {
    d.classList.toggle('wf-on', i === at);
    if (i === at) d.scrollIntoView({ block: 'nearest' });
  });
  pop.addEventListener('pointerdown', (e) => e.preventDefault()); // (the field keeps the focus)
  pop.addEventListener('click', (e) => {
    const d = e.target.closest('[data-i]');
    if (d) pick(items[Number(d.dataset.i)][0]);
  });
  pop.addEventListener('mousemove', (e) => {
    const d = e.target.closest('[data-i]');
    if (d && Number(d.dataset.i) !== at) {
      at = Number(d.dataset.i);
      mark();
    }
  });
  return {
    move: (k) => {
      at = Math.max(0, Math.min(items.length - 1, at + k));
      mark();
    },
    enter: () => (at >= 0 ? (pick(items[at][0]), true) : false),
    close: () => pop.remove(),
  };
}
/** A colour as #rrggbb for <input type="color">: #rgb widened; anything else black. */
function hexOf(c) {
  const m = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(String(c ?? '').trim());
  if (!m) return '#000000';
  const h = m[1].length === 3 ? m[1].replace(/./g, (x) => x + x) : m[1];
  return `#${h.toLowerCase()}`;
}
/** HTML of an HtmlView made safe to show: no scripts, frames or event handlers, no javascript: links. */
function safeHtml(html) {
  const doc = new DOMParser().parseFromString(`<body>${String(html ?? '')}</body>`, 'text/html');
  doc.querySelectorAll('script, iframe, object, embed, link, meta, base, form').forEach((e) => e.remove());
  doc.querySelectorAll('*').forEach((e) => {
    for (const a of [...e.attributes]) {
      const v = a.value.trim().toLowerCase();
      if (a.name.startsWith('on') || ((a.name === 'href' || a.name === 'src') && v.startsWith('javascript:'))) e.removeAttribute(a.name);
    }
  });
  return doc.body.innerHTML;
}

/**
 * The widgets: their class, the properties that draw them (in data-props), the property the user changes (state,
 * reported to the program), how they are drawn (html), and how they react (wire: changed() reports a change by the
 * user and sends the change event; report(prop, value) reports another property).
 */
export const WIDGETS = {
  Switch: {
    cls: 'wf-switch', props: ['caption', 'checked'], state: 'checked',
    html: (p) =>
      `<label class="wf-switch-label"><input type="checkbox" role="switch"${p.checked ? ' checked' : ''}>` +
      `<span class="wf-switch-track"></span><span class="wf-switch-text">${esc(p.caption)}</span></label>`,
    wire: (el, changed) =>
      el.addEventListener('change', (e) => {
        if (e.target === el) return;
        e.stopImmediatePropagation();
        el.wfProps.checked = e.target.checked;
        changed();
      }),
  },
  NumberEdit: {
    cls: 'wf-number', props: ['value', 'min', 'max', 'step'], state: 'value',
    fix: (p) => (p.value = Math.min(Math.max(num(p.min, 0), num(p.max, 100)), Math.max(num(p.min, 0), num(p.value, 0)))),
    html: (p) =>
      `<button type="button" class="wf-number-step" data-step="-1" aria-label="Less">−</button>` +
      `<input type="number" value="${num(p.value, 0)}" min="${num(p.min, 0)}" max="${num(p.max, 100)}" step="${num(p.step, 1)}">` +
      `<button type="button" class="wf-number-step" data-step="1" aria-label="More">+</button>`,
    wire: (el, changed) => {
      const set = (v) => {
        const p = el.wfProps;
        const lo = num(p.min, 0);
        const hi = Math.max(lo, num(p.max, 100));
        v = Math.min(hi, Math.max(lo, num(v, lo)));
        el.querySelector('input').value = String(v);
        if (v !== num(p.value, 0)) {
          p.value = v;
          changed();
        }
      };
      el.addEventListener('click', (e) => {
        const b = e.target.closest('[data-step]');
        if (b) set(num(el.wfProps.value, 0) + Number(b.dataset.step) * num(el.wfProps.step, 1));
      });
      el.addEventListener('input', (e) => e.target !== el && e.stopImmediatePropagation());
      el.addEventListener('change', (e) => {
        if (e.target === el) return;
        e.stopImmediatePropagation();
        set(e.target.value);
      });
    },
  },
  DateEdit: {
    cls: 'wf-date', props: ['mode', 'value'], state: 'value',
    html: (p) => `<input type="${word(p.mode, ['date', 'time', 'datetime-local', 'month', 'week'])}" value="${esc(p.value)}">`,
    wire: (el, changed) => {
      el.addEventListener('input', (e) => e.target !== el && e.stopImmediatePropagation());
      el.addEventListener('change', (e) => {
        if (e.target === el) return;
        e.stopImmediatePropagation();
        el.wfProps.value = e.target.value;
        changed();
      });
    },
  },
  DateRange: {
    cls: 'wf-daterange', props: ['from', 'to', 'placeholder', 'weekStart'], state: 'from',
    // A range the wrong way round is turned; a date that is not one is left out.
    fix: (p) => {
      p.from = parseDay(p.from) ? p.from : '';
      p.to = parseDay(p.to) ? p.to : '';
      if (p.from && p.to && p.to < p.from) [p.from, p.to] = [p.to, p.from];
    },
    html: (p) => {
      const text = p.from ? `${dayLabel(p.from)} – ${p.to ? dayLabel(p.to) : '…'}` : '';
      return (
        `<button type="button" class="wf-daterange-field"><span class="wf-daterange-text${text ? '' : ' wf-placeholder'}">` +
        `${esc(text || p.placeholder || '')}</span><svg viewBox="0 0 16 16" aria-hidden="true"><rect x="2" y="3" width="12" height="11" rx="1.5" fill="none" stroke="currentColor"/>` +
        `<path d="M2 6.5h12M5 1.5v3M11 1.5v3" stroke="currentColor"/></svg></button>`
      );
    },
    // A click opens a calendar of two months under the field: the first click chooses the start, the second the end
    // (then it closes and OnChange runs). Esc or a click elsewhere closes it and keeps the range it had.
    wire: (el, changed, report) => {
      let pop = null;
      let first = null;
      let picking = null; // the start chosen, while the end is still to come
      const shown = () => ({ ...el.wfProps, ...(picking ? { from: picking, to: '' } : {}) });
      const draw = () => (pop.querySelector('.wf-cal-months').innerHTML = rangeMonths(first, shown()));
      // While the end is chosen, the range up to the day under the pointer (only the classes change, so the day
      // under the pointer stays the same element).
      const mark = (hover) => {
        const [lo, hi] = rangeEnds(shown(), hover);
        pop.querySelectorAll('[data-day]').forEach((b) => (b.className = dayClass(b.dataset.day, lo, hi)));
      };
      const close = () => {
        if (!pop) return;
        pop.remove();
        pop = null;
        picking = null;
        document.removeEventListener('pointerdown', outside, true);
        document.removeEventListener('keydown', key, true);
      };
      const outside = (e) => !el.contains(e.target) && !(pop && pop.contains(e.target)) && close();
      const key = (e) => {
        if (e.key === 'Escape') {
          e.stopPropagation();
          close();
          el.querySelector('button')?.focus();
        }
      };
      const place = () => {
        // Fixed, so no container clips it; measured once at 0,0 for a container that moves fixed elements.
        pop.style.left = '0px';
        pop.style.top = '0px';
        const o = pop.getBoundingClientRect();
        const r = el.getBoundingClientRect();
        const w = pop.offsetWidth;
        const h = pop.offsetHeight;
        const below = r.bottom + 4 + h <= window.innerHeight || r.top - 4 - h < 0;
        const x = Math.max(4, Math.min(r.left, window.innerWidth - w - 4));
        const y = below ? r.bottom + 4 : r.top - 4 - h;
        pop.style.left = `${x - o.left}px`;
        pop.style.top = `${y - o.top}px`;
      };
      const set = (from, to) => {
        const p = el.wfProps;
        if (from === p.from && to === p.to) return;
        p.from = from;
        p.to = to;
        el.innerHTML = WIDGETS.DateRange.html(p);
        report('to', to);
        changed();
      };
      const open = () => {
        const start = parseDay(el.wfProps.from) || new Date();
        first = new Date(start.getFullYear(), start.getMonth(), 1);
        pop = document.createElement('div');
        pop.className = 'wf-cal';
        pop.innerHTML =
          '<div class="wf-cal-nav"><button type="button" data-nav="-1" aria-label="Previous month">‹</button>' +
          '<button type="button" data-nav="1" aria-label="Next month">›</button></div><div class="wf-cal-months"></div>' +
          '<div class="wf-cal-foot"><button type="button" data-clear>Clear</button></div>';
        // In the element of the GUI, so the theme and fonts apply.
        (el.closest('.wf-gui') || document.body).appendChild(pop);
        draw();
        place();
        pop.addEventListener('click', (e) => {
          const nav = e.target.closest('[data-nav]');
          if (nav) {
            first = new Date(first.getFullYear(), first.getMonth() + Number(nav.dataset.nav), 1);
            return draw();
          }
          if (e.target.closest('[data-clear]')) {
            close();
            return set('', '');
          }
          const day = e.target.closest('[data-day]');
          if (!day) return;
          if (!picking) {
            picking = day.dataset.day;
            return mark('');
          }
          const [a, b] = picking <= day.dataset.day ? [picking, day.dataset.day] : [day.dataset.day, picking];
          close();
          set(a, b);
        });
        pop.addEventListener('mouseover', (e) => {
          const day = e.target.closest('[data-day]');
          if (picking && day) mark(day.dataset.day);
        });
        document.addEventListener('pointerdown', outside, true);
        document.addEventListener('keydown', key, true);
      };
      el.addEventListener('click', (e) => {
        if (!e.target.closest('.wf-daterange-field')) return;
        if (pop) close();
        else open();
      });
    },
  },
  Rating: {
    cls: 'wf-rating', props: ['value', 'max'], state: 'value',
    fix: (p) => (p.value = Math.min(Math.max(1, int(p.max, 5)), Math.max(0, int(p.value, 0)))),
    html: (p) => {
      const v = int(p.value, 0);
      let out = '';
      for (let i = 1; i <= Math.min(20, Math.max(1, int(p.max, 5))); i++)
        out += `<button type="button" class="wf-star${i <= v ? ' wf-on' : ''}" data-v="${i}" aria-label="${i}">★</button>`;
      return out;
    },
    wire: (el, changed) =>
      el.addEventListener('click', (e) => {
        const b = e.target.closest('[data-v]');
        if (!b) return;
        // Clicking the stars given takes them away again.
        const v = Number(b.dataset.v) === int(el.wfProps.value, 0) ? 0 : Number(b.dataset.v);
        el.wfProps.value = v;
        el.innerHTML = WIDGETS.Rating.html(el.wfProps);
        changed();
      }),
  },
  PinInput: {
    cls: 'wf-pin', props: ['length', 'text', 'password'], state: 'text',
    html: (p) => {
      const n = Math.min(12, Math.max(1, int(p.length, 4)));
      const t = String(p.text ?? '');
      let out = '';
      for (let i = 0; i < n; i++)
        out += `<input type="${p.password ? 'password' : 'text'}" maxlength="1" autocomplete="off" aria-label="${i + 1}" value="${esc(t[i] ?? '')}">`;
      return out;
    },
    wire: (el, changed) => {
      const boxes = () => [...el.querySelectorAll('input')];
      const update = () => {
        const t = boxes().map((b) => b.value).join('');
        if (t !== el.wfProps.text) {
          el.wfProps.text = t;
          changed();
        }
      };
      el.addEventListener('input', (e) => {
        if (e.target === el) return;
        e.stopImmediatePropagation();
        const b = e.target;
        b.value = b.value.slice(-1);
        if (b.value) b.nextElementSibling?.focus();
        update();
      });
      el.addEventListener('change', (e) => e.target !== el && e.stopImmediatePropagation());
      el.addEventListener('keydown', (e) => {
        if (e.key === 'Backspace' && !e.target.value) e.target.previousElementSibling?.focus();
      });
      el.addEventListener('paste', (e) => {
        const text = (e.clipboardData?.getData('text') ?? '').replace(/\s/g, '');
        if (!text) return;
        e.preventDefault();
        boxes().forEach((b, i) => (b.value = text[i] ?? b.value));
        boxes()[Math.min(text.length, boxes().length) - 1]?.focus();
        update();
      });
    },
  },
  Tabs: {
    cls: 'wf-tabs', props: ['items', 'itemIndex'], state: 'itemIndex',
    fix: (p) => (p.itemIndex = Math.min(lines(p.items).length - 1, int(p.itemIndex, 0))),
    html: (p) =>
      lines(p.items)
        .map((t, i) => `<button type="button" role="tab" class="wf-tab${i === int(p.itemIndex, 0) ? ' wf-on' : ''}" data-i="${i}">${esc(t)}</button>`)
        .join(''),
    wire: (el, changed) =>
      el.addEventListener('click', (e) => {
        const b = e.target.closest('[data-i]');
        if (!b || Number(b.dataset.i) === int(el.wfProps.itemIndex, 0)) return;
        el.wfProps.itemIndex = Number(b.dataset.i);
        el.innerHTML = WIDGETS.Tabs.html(el.wfProps);
        changed();
      }),
  },
  Pagination: {
    cls: 'wf-pages', props: ['pages', 'page'], state: 'page',
    fix: (p) => (p.page = Math.min(Math.max(1, int(p.pages, 5)), Math.max(1, int(p.page, 1)))),
    html: (p) => {
      const pages = Math.max(1, int(p.pages, 5));
      const page = Math.min(pages, Math.max(1, int(p.page, 1)));
      const btn = (to, label, on, off) =>
        `<button type="button" class="wf-page${on ? ' wf-on' : ''}" data-p="${to}"${off ? ' disabled' : ''}>${label}</button>`;
      return (
        btn(page - 1, '‹', false, page === 1) +
        pageList(page, pages).map((n) => (n ? btn(n, n, n === page, false) : '<span class="wf-page-gap">…</span>')).join('') +
        btn(page + 1, '›', false, page === pages)
      );
    },
    wire: (el, changed) =>
      el.addEventListener('click', (e) => {
        const b = e.target.closest('[data-p]');
        if (!b || b.disabled || Number(b.dataset.p) === int(el.wfProps.page, 1)) return;
        el.wfProps.page = Number(b.dataset.p);
        el.innerHTML = WIDGETS.Pagination.html(el.wfProps);
        changed();
      }),
  },
  MenuButton: {
    cls: 'wf-menu', props: ['caption', 'items', 'itemIndex'], state: 'itemIndex',
    fix: (p) => (p.itemIndex = int(p.itemIndex, -1) < lines(p.items).length ? int(p.itemIndex, -1) : -1),
    html: (p) =>
      `<button type="button" class="wf-menu-button" aria-haspopup="menu">${esc(p.caption)}<span class="wf-caret"></span></button>` +
      `<div class="wf-menu-list" role="menu" hidden>${lines(p.items).map((t, i) => `<button type="button" role="menuitem" data-i="${i}">${esc(t)}</button>`).join('')}</div>`,
    wire: (el, changed) => {
      const list = () => el.querySelector('.wf-menu-list');
      el.addEventListener('click', (e) => {
        if (e.target.closest('.wf-menu-button')) return void (list().hidden = !list().hidden);
        const b = e.target.closest('[data-i]');
        if (!b) return;
        list().hidden = true;
        el.wfProps.itemIndex = Number(b.dataset.i);
        changed();
      });
      document.addEventListener('pointerdown', (e) => {
        if (!el.contains(e.target) && list()) list().hidden = true;
      });
      el.addEventListener('keydown', (e) => {
        if (e.key === 'Escape' && list()) list().hidden = true;
      });
    },
  },
  Link: {
    cls: 'wf-link', props: ['caption', 'url'],
    html: (p) => `<a href="#">${esc(p.caption)}</a>`,
    wire: (el) =>
      el.addEventListener('click', (e) => {
        e.preventDefault();
        // An address opens in the browser of the system (the program does that: GUI.openURL).
        const url = el.wfProps.url;
        if (url && window.GUI && typeof window.GUI.openURL === 'function') window.GUI.openURL(String(url));
      }),
  },
  Badge: {
    cls: 'wf-badge', props: ['caption', 'variant', 'look'],
    html: (p) =>
      `<span class="wf-badge-pill wf-v-${word(p.variant, VARIANTS)} wf-look-${word(p.look, ['solid', 'soft', 'outline'])}">${esc(p.caption)}</span>`,
  },
  Alert: {
    cls: 'wf-alert', props: ['caption', 'variant', 'closable'],
    html: (p) => {
      const v = word(p.variant, ['info', 'success', 'warning', 'error']);
      return (
        `<div class="wf-alert-box wf-v-${v}" role="alert">${icon(v)}<span class="wf-alert-text">${lines(p.caption).map(esc).join('<br>')}</span>` +
        (p.closable ? '<button type="button" class="wf-alert-x" aria-label="Close">&times;</button>' : '') +
        '</div>'
      );
    },
    wire: (el, _changed, report) =>
      el.addEventListener('click', (e) => {
        if (!e.target.closest('.wf-alert-x')) return;
        el.style.display = 'none';
        report('visible', false);
        el.dispatchEvent(new Event('close'));
      }),
  },
  Avatar: {
    cls: 'wf-avatar', props: ['src', 'text', 'shape'],
    html: (p) => {
      const shape = word(p.shape, ['circle', 'rounded', 'square']);
      return p.src
        ? `<img class="wf-avatar-face wf-shape-${shape}" src="${esc(p.src)}" alt="${esc(p.text)}" draggable="false">`
        : `<span class="wf-avatar-face wf-shape-${shape}">${esc(p.text)}</span>`;
    },
  },
  Kbd: {
    cls: 'wf-kbd', props: ['caption'],
    html: (p) =>
      String(p.caption ?? '')
        .split('+')
        .map((k) => k.trim())
        .filter((k) => k)
        .map((k) => `<kbd>${esc(k)}</kbd>`)
        .join('<span class="wf-kbd-plus">+</span>'),
  },
  Divider: {
    cls: 'wf-divider', props: ['caption', 'orientation'],
    html: (p) =>
      `<div class="wf-divider-box wf-${word(p.orientation, ['horizontal', 'vertical'])}"><span class="wf-divider-line"></span>` +
      (p.caption ? `<span class="wf-divider-text">${esc(p.caption)}</span><span class="wf-divider-line"></span>` : '') +
      '</div>',
  },
  Stat: {
    cls: 'wf-stat', props: ['caption', 'text', 'description'],
    html: (p) =>
      `<div class="wf-stat-title">${esc(p.caption)}</div><div class="wf-stat-value">${esc(p.text)}</div>` +
      `<div class="wf-stat-desc">${esc(p.description)}</div>`,
  },
  Status: {
    cls: 'wf-status', props: ['caption', 'variant', 'pulse'],
    html: (p) =>
      `<span class="wf-status-dot wf-v-${word(p.variant, STATUS)}${p.pulse ? ' wf-pulse' : ''}"></span>` +
      (p.caption ? `<span class="wf-status-text">${esc(p.caption)}</span>` : ''),
  },
  Skeleton: {
    cls: 'wf-skeleton', props: ['shape'],
    html: (p) => {
      const shape = word(p.shape, ['box', 'circle', 'lines']);
      if (shape === 'lines') return '<div class="wf-skel"></div><div class="wf-skel"></div><div class="wf-skel wf-short"></div>';
      return `<div class="wf-skel wf-${shape}"></div>`;
    },
  },
  RadialProgress: {
    cls: 'wf-radial', props: ['value', 'max', 'showText'],
    html: (p) => {
      const max = Math.max(0, num(p.max, 100));
      const pct = max > 0 ? Math.round((Math.min(max, Math.max(0, num(p.value, 0))) / max) * 100) : 0;
      return `<div class="wf-radial-ring" style="--wf-p:${pct}" role="progressbar" aria-valuenow="${pct}" aria-valuemin="0" aria-valuemax="100">` +
        (p.showText === false ? '' : `<span>${pct}%</span>`) +
        '</div>';
    },
  },
  Steps: {
    cls: 'wf-steps', props: ['items', 'current', 'vertical'],
    html: (p) => {
      const cur = int(p.current, 0);
      return (
        `<ol class="wf-steps-list${p.vertical ? ' wf-vertical' : ''}">` +
        lines(p.items)
          .map((t, i) => `<li class="${i < cur ? 'wf-done' : i === cur ? 'wf-on' : ''}"><span class="wf-step-dot">${i < cur ? '✓' : i + 1}</span><span class="wf-step-text">${esc(t)}</span></li>`)
          .join('') +
        '</ol>'
      );
    },
  },
  IconButton: {
    cls: 'wf-iconbtn', props: ['icon', 'caption', 'toggle', 'checked', 'look'], state: 'checked',
    html: (p) =>
      `<button type="button" class="wf-look-${word(p.look, ['ghost', 'outline', 'solid'])}${p.toggle && p.checked ? ' wf-on' : ''}"` +
      `${p.toggle ? ` aria-pressed="${!!p.checked}"` : ''}${p.caption ? '' : ` aria-label="${esc(p.icon)}"`}>` +
      `${iconSvg(p.icon)}${p.caption ? `<span>${esc(p.caption)}</span>` : ''}</button>`,
    // A toggle button stays pressed (checked) until it is clicked again; its change comes before OnClick.
    wire: (el, changed) =>
      el.addEventListener('click', () => {
        const p = el.wfProps;
        if (!p.toggle) return;
        p.checked = !p.checked;
        el.innerHTML = WIDGETS.IconButton.html(p);
        changed();
      }),
  },
  Autocomplete: {
    cls: 'wf-auto', props: ['items', 'text', 'placeholder', 'maxShown'], state: 'text',
    // Sent with every event too: the text typed so far (OnType).
    more: ['typed'],
    // The program changes it while the user types: the field stays, new items show at once.
    update: (el, prop) => {
      const input = el.querySelector('input');
      if (!input) return false;
      if (prop === 'text') input.value = el.wfProps.text ?? '';
      else if (prop === 'placeholder') input.placeholder = el.wfProps.placeholder ?? '';
      else if (prop === 'items' || prop === 'maxShown') el.wfRefresh?.();
      else return false;
      return true;
    },
    html: (p) =>
      `<input type="text" autocomplete="off" role="combobox" aria-autocomplete="list" value="${esc(p.text)}" placeholder="${esc(p.placeholder)}">` +
      '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="M21 21l-5-5"/></svg>',
    // Typing shows the items that contain the text (OnType runs a moment after, so a handler can give new items);
    // the arrows and Enter, or a click, choose one (OnChange). Enter or leaving the field also keeps typed text.
    wire: (el, changed) => {
      let list = null;
      let typed = 0;
      const input = () => el.querySelector('input');
      const close = () => {
        list?.close();
        list = null;
      };
      const commit = (v) => {
        close();
        input().value = v;
        if (v === el.wfProps.text) return;
        el.wfProps.text = v;
        changed();
      };
      const open = () => {
        close();
        const q = input().value.trim().toLowerCase();
        const max = Math.max(1, int(el.wfProps.maxShown, 8));
        const hits = lines(el.wfProps.items).filter((it) => !q || it.toLowerCase().includes(q)).slice(0, max);
        if (!hits.length || (hits.length === 1 && hits[0].toLowerCase() === q)) return;
        const mark = (it) => {
          const i = q ? it.toLowerCase().indexOf(q) : -1;
          return i < 0 ? esc(it) : `${esc(it.slice(0, i))}<b>${esc(it.slice(i, i + q.length))}</b>${esc(it.slice(i + q.length))}`;
        };
        list = popupList(el, hits.map((it) => [it, mark(it)]), commit);
      };
      el.addEventListener('input', (e) => {
        if (e.target === el) return;
        e.stopImmediatePropagation();
        open();
        // OnType: the text typed so far, for a handler that looks up items
        clearTimeout(typed);
        typed = setTimeout(() => {
          el.wfProps.typed = input().value;
          el.dispatchEvent(new Event('type'));
        }, 250);
      });
      el.addEventListener('change', (e) => e.target !== el && e.stopImmediatePropagation());
      el.addEventListener('keydown', (e) => {
        if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
          if (!list) open();
          list?.move(e.key === 'ArrowDown' ? 1 : -1);
        } else if (e.key === 'Enter') {
          if (!list || !list.enter()) commit(input().value);
        } else if (e.key === 'Escape' && list) close();
        else return;
        e.preventDefault();
        e.stopPropagation();
      });
      el.addEventListener('focusout', () => setTimeout(() => {
        if (!el.contains(document.activeElement)) commit(input().value);
      }));
      el.addEventListener('click', () => !list && open());
      // New items from the program while the list is open: show them.
      el.wfRefresh = () => document.activeElement === input() && open();
    },
  },
  ChipSet: {
    cls: 'wf-chips', props: ['items', 'placeholder', 'editable', 'variant'], state: 'items',
    html: (p) =>
      lines(p.items)
        .map((t, i) => `<span class="wf-chip wf-${word(p.variant, VARIANTS)}">${esc(t)}${p.editable === false ? '' : `<button type="button" data-x="${i}" aria-label="Remove ${esc(t)}">×</button>`}</span>`)
        .join('') + (p.editable === false ? '' : `<input type="text" placeholder="${esc(p.placeholder)}" aria-label="${esc(p.placeholder || 'Add')}">`),
    // × removes a chip; in the field Enter (or a comma) adds one, Backspace in the empty field removes the last.
    wire: (el, changed) => {
      const set = (items, focus) => {
        el.wfProps.items = items;
        el.innerHTML = WIDGETS.ChipSet.html(el.wfProps);
        if (focus) el.querySelector('input')?.focus();
        changed();
      };
      el.addEventListener('click', (e) => {
        const x = e.target.closest('[data-x]');
        if (x) return set(lines(el.wfProps.items).filter((_, i) => i !== Number(x.dataset.x)), true);
        if (e.target === el) el.querySelector('input')?.focus();
      });
      el.addEventListener('keydown', (e) => {
        const f = e.target.closest('input');
        if (!f) return;
        const items = lines(el.wfProps.items);
        if ((e.key === 'Enter' || e.key === ',') && f.value.trim()) {
          e.preventDefault();
          const t = f.value.trim();
          if (!items.includes(t)) set([...items, t], true);
          else f.value = '';
        } else if (e.key === 'Backspace' && f.value === '' && items.length) {
          set(items.slice(0, -1), true);
        }
      });
      el.addEventListener('input', (e) => e.target !== el && e.stopImmediatePropagation());
      el.addEventListener('change', (e) => e.target !== el && e.stopImmediatePropagation());
    },
  },
  ColorPicker: {
    cls: 'wf-colorpick', props: ['value'], state: 'value',
    html: (p) =>
      `<label class="wf-swatch" style="background:${esc(hexOf(p.value))}"><input type="color" value="${hexOf(p.value)}" aria-label="Choose a colour"></label>` +
      `<input type="text" value="${esc(p.value)}" spellcheck="false" aria-label="Colour">`,
    // The swatch opens the colour dialog of the system; the text takes #rrggbb (or #rgb).
    wire: (el, changed) => {
      const set = (v) => {
        const ok = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.test(v.trim());
        const text = el.querySelector('input[type=text]');
        if (!ok) return void (text.value = el.wfProps.value ?? '');
        v = hexOf(v);
        text.value = v;
        el.querySelector('.wf-swatch').style.background = v;
        el.querySelector('input[type=color]').value = v;
        if (v === el.wfProps.value) return;
        el.wfProps.value = v;
        changed();
      };
      el.addEventListener('input', (e) => {
        if (e.target === el) return;
        e.stopImmediatePropagation();
        if (e.target.type === 'color') set(e.target.value);
      });
      el.addEventListener('change', (e) => {
        if (e.target === el) return;
        e.stopImmediatePropagation();
        set(e.target.value);
      });
      el.addEventListener('keydown', (e) => e.key === 'Enter' && e.target.type === 'text' && set(e.target.value));
    },
  },
  HtmlView: {
    cls: 'wf-html', props: ['html'],
    html: (p) => safeHtml(p.html),
    // Links open in the browser of the system (GUI.openURL); #name scrolls to that part.
    wire: (el) =>
      el.addEventListener('click', (e) => {
        const a = e.target.closest('a[href]');
        if (!a) return;
        e.preventDefault();
        const href = a.getAttribute('href');
        if (href.startsWith('#')) return el.querySelector(`[id="${CSS.escape(href.slice(1))}"], [name="${CSS.escape(href.slice(1))}"]`)?.scrollIntoView();
        if (window.GUI && typeof window.GUI.openURL === 'function') window.GUI.openURL(href);
      }),
  },
  TreeView: {
    cls: 'wf-tree', props: ['items', 'itemIndex', 'checkboxes', 'ticked', 'expanded', 'icons'], state: 'itemIndex',
    // Sent with every event too: the ticked items, by path.
    more: ['ticked'],
    fix: (p) => {
      const nodes = treeNodes(p.items);
      if (int(p.itemIndex, -1) >= nodes.length) p.itemIndex = -1;
      const t = treeTicks(nodes, p.ticked);
      p.ticked = nodes.filter((_, k) => t[k]).map((n) => n.path);
      // When the items change, branches open by their path stay open.
      if (p.wfOpen) p.wfOpen = p.wfOpen.filter((path) => nodes.some((n) => n.path === path));
    },
    html: (p) => {
      const nodes = treeNodes(p.items);
      if (!p.wfOpen || p.wfOpenAll !== !!p.expanded) {
        // Expanded: every branch open at first (and again when the program changes it).
        p.wfOpen = p.expanded ? nodes.filter((n) => n.kids.length).map((n) => n.path) : [];
        p.wfOpenAll = !!p.expanded;
      }
      const open = new Set(p.wfOpen);
      const sel = int(p.itemIndex, -1);
      const t = treeTicks(nodes, p.ticked);
      let out = '';
      nodes.forEach((n, i) => {
        if (!treeShown(nodes, i, open)) return;
        const branch = n.kids.length > 0;
        const some = branch && !t[i] && n.kids.some(function anyTicked(k) { return t[k] || nodes[k].kids.some(anyTicked); });
        out +=
          `<div class="wf-tree-row${i === sel ? ' wf-on' : ''}" data-n="${i}" role="treeitem" aria-level="${n.level + 1}"` +
          `${branch ? ` aria-expanded="${open.has(n.path)}"` : ''} style="padding-left:${4 + n.level * 18}px">` +
          (branch ? `<span class="wf-tree-caret${open.has(n.path) ? ' wf-open' : ''}" data-toggle></span>` : '<span class="wf-tree-caret wf-none"></span>') +
          (p.checkboxes ? `<input type="checkbox" tabindex="-1" data-tick${t[i] ? ' checked' : ''}${some ? ' data-some' : ''}>` : '') +
          (p.icons ? `<span class="wf-tree-icon">${branch ? TREE_FOLDER : TREE_FILE}</span>` : '') +
          `<span class="wf-tree-text">${esc(n.text)}</span></div>`;
      });
      return out || '<div class="wf-tree-none">No items</div>';
    },
    // (a branch with some of its items ticked shows a dash)
    draw: (el) => el.querySelectorAll('[data-some]').forEach((b) => (b.indeterminate = true)),
    // A click on a row selects it (OnChange), on its arrow (or a double click) opens or closes it; a tick box ticks it
    // with all below it (OnCheck). Keys: arrows up and down, right opens, left closes or goes to the branch above,
    // Space ticks.
    wire: (el, changed, report) => {
      const p = () => el.wfProps;
      const redraw = () => {
        el.innerHTML = WIDGETS.TreeView.html(p());
        WIDGETS.TreeView.draw(el);
      };
      el.tabIndex = 0;
      el.setAttribute('role', 'tree');
      const toggle = (i, to) => {
        const n = treeNodes(p().items)[i];
        if (!n || !n.kids.length) return;
        const open = new Set(p().wfOpen);
        const now = to ?? !open.has(n.path);
        if (now) open.add(n.path);
        else open.delete(n.path);
        p().wfOpen = [...open];
        redraw();
      };
      const select = (i) => {
        if (i === int(p().itemIndex, -1)) return;
        p().itemIndex = i;
        redraw();
        el.querySelector('.wf-tree-row.wf-on')?.scrollIntoView({ block: 'nearest' });
        changed();
      };
      const tick = (i) => {
        const nodes = treeNodes(p().items);
        const t = treeTicks(nodes, p().ticked);
        const to = !t[i];
        const mark = (k) => {
          t[k] = to;
          nodes[k].kids.forEach(mark);
        };
        mark(i);
        for (let q = nodes[i].parent; q >= 0; q = nodes[q].parent) t[q] = nodes[q].kids.every((k) => t[k]);
        p().ticked = nodes.filter((_, k) => t[k]).map((n) => n.path);
        redraw();
        report('ticked', p().ticked);
        el.dispatchEvent(new Event('check'));
      };
      el.addEventListener('click', (e) => {
        const row = e.target.closest('[data-n]');
        if (!row) return;
        const i = Number(row.dataset.n);
        if (e.target.closest('[data-toggle]')) return toggle(i);
        if (e.target.closest('[data-tick]')) {
          e.preventDefault();
          select(i);
          return tick(i);
        }
        select(i);
      });
      el.addEventListener('dblclick', (e) => {
        const row = e.target.closest('[data-n]');
        if (row && !e.target.closest('[data-toggle], [data-tick]')) toggle(Number(row.dataset.n));
      });
      el.addEventListener('change', (e) => e.target !== el && e.stopImmediatePropagation());
      el.addEventListener('keydown', (e) => {
        const rows = [...el.querySelectorAll('[data-n]')].map((r) => Number(r.dataset.n));
        const i = int(p().itemIndex, -1);
        const at = rows.indexOf(i);
        const n = treeNodes(p().items)[i];
        if (e.key === 'ArrowDown') select(rows[Math.min(rows.length - 1, at + 1)] ?? rows[0]);
        else if (e.key === 'ArrowUp') select(rows[Math.max(0, at - 1)] ?? rows[0]);
        else if (e.key === 'ArrowRight' && n) n.kids.length && !p().wfOpen.includes(n.path) ? toggle(i, true) : n.kids.length && select(n.kids[0]);
        else if (e.key === 'ArrowLeft' && n) n.kids.length && p().wfOpen.includes(n.path) ? toggle(i, false) : n.parent >= 0 && select(n.parent);
        else if (e.key === 'Enter' && n) toggle(i);
        else if (e.key === ' ' && n && p().checkboxes) tick(i);
        else return;
        e.preventDefault();
      });
    },
  },
  Chart: {
    cls: 'wf-chart', props: ['kind', 'labels', 'series', 'legend', 'smooth'],
    // The point the user clicked last: [series, index] (OnSelect).
    more: ['picked'],
    html: (p) => `<div class="wf-chart-plot"></div><div class="wf-chart-legend">${chartLegend(p)}</div><div class="wf-chart-tip" hidden></div>`,
    // Drawn for its size, again when that changes.
    draw: (el) => {
      const plot = el.querySelector('.wf-chart-plot');
      if (plot) plot.innerHTML = chartSvg(el.wfProps, plot.clientWidth, plot.clientHeight);
    },
    // Pointing at a mark shows its value; clicking it runs OnSelect.
    wire: (el, _changed, report) => {
      const info = (m) => {
        const p = el.wfProps;
        const series = chartSeries(p.series);
        const s = series[Number(m.dataset.s)];
        const i = Number(m.dataset.i);
        const q = s?.points[i];
        if (!q) return '';
        const kind = word(p.kind, CHART_KINDS);
        if (kind === 'sankey') return `${esc(s.name.replace(/\s*(->|→)\s*/, ' → '))}: ${esc(fmtNum(q.v))}`;
        if (q.x !== undefined) return `<b>${esc(s.name)}</b> ${esc(fmtNum(q.x))}, ${esc(fmtNum(q.v))}`;
        const label = !isNaN(q.t ?? NaN) ? new Date(q.t).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: q.t % 864e5 ? 'short' : undefined }) : lines(p.labels)[i] ?? '';
        return (kind === 'pie' || kind === 'donut' || kind === 'rose' ? '' : `<b>${esc(s.name)}</b> `) + `${esc(label)}${label ? ': ' : ''}${esc(fmtNum(q.v))}`;
      };
      el.addEventListener('mousemove', (e) => {
        const tip = el.querySelector('.wf-chart-tip');
        const m = e.target.closest?.('.wf-chart-mark');
        if (!tip) return;
        if (!m) return void (tip.hidden = true);
        tip.innerHTML = info(m);
        tip.hidden = false;
        const r = el.getBoundingClientRect();
        const x = e.clientX - r.left;
        tip.style.left = `${Math.min(x + 12, Math.max(0, r.width - tip.offsetWidth - 4))}px`;
        tip.style.top = `${Math.max(0, e.clientY - r.top - tip.offsetHeight - 10)}px`;
      });
      el.addEventListener('mouseleave', () => {
        const tip = el.querySelector('.wf-chart-tip');
        if (tip) tip.hidden = true;
      });
      el.addEventListener('click', (e) => {
        const m = e.target.closest?.('.wf-chart-mark');
        if (!m) return;
        const picked = [Number(m.dataset.s), Number(m.dataset.i)];
        el.wfProps.picked = picked;
        report('picked', picked);
        el.dispatchEvent(new Event('wfselect'));
      });
    },
  },
  DataGrid: {
    cls: 'wf-datagrid', props: ['columns', 'rows', 'itemIndex', 'editable', 'sortable', 'filterable', 'striped'], state: 'itemIndex',
    // Sent with every event too: the rows as the user edited them, and the cell changed last ([row, column]).
    more: ['rows', 'edited'],
    fix: (p) => (p.itemIndex = int(p.itemIndex, -1) < tableRows(p.rows).length ? int(p.itemIndex, -1) : -1),
    html: (p) => {
      const cols = lines(p.columns).map(gridColumn);
      const [sc, dir] = p.wfSort || [-1, 0];
      const head = cols
        .map((c, k) => {
          const arrow = k === sc && dir ? (dir > 0 ? ' ▲' : ' ▼') : '';
          return `<th data-c="${k}"${p.sortable === false ? '' : ' class="wf-sortable"'}${c.type === 'number' ? ' style="text-align:right"' : ''}>${esc(c.title)}<span class="wf-sort">${arrow}</span></th>`;
        })
        .join('');
      const filters = p.wfFilters || [];
      const filterRow =
        p.filterable === false
          ? ''
          : '<tr class="wf-grid-filters">' +
            cols
              .map((c, k) =>
                c.type === 'check'
                  ? `<th><select data-f="${k}" aria-label="Filter ${esc(c.title)}"><option value="">All</option>` +
                    ['yes', 'no'].map((o) => `<option${filters[k] === o ? ' selected' : ''}>${o}</option>`).join('') + '</select></th>'
                  : `<th><input data-f="${k}" placeholder="Filter" aria-label="Filter ${esc(c.title)}" value="${esc(filters[k] ?? '')}"></th>`,
              )
              .join('') +
            '</tr>';
      return `<table class="${p.striped === false ? '' : 'wf-striped'}"><thead><tr>${head}</tr>${filterRow}</thead><tbody>${gridBody(p)}</tbody></table>`;
    },
    // A click selects a row (OnChange); a double click, Enter or F2 edits a cell, Enter or leaving it keeps the value,
    // Esc puts it back, Tab goes to the next cell (OnEdit after every change). A click on a header sorts by it: up,
    // down, then as the data is. The fields under the headers filter.
    wire: (el, changed, report) => {
      const p = () => el.wfProps;
      const body = () => (el.querySelector('tbody').innerHTML = gridBody(p()));
      const select = (i) => {
        if (i === int(p().itemIndex, -1)) return;
        p().itemIndex = i;
        el.querySelectorAll('tbody tr.wf-on').forEach((r) => r.classList.remove('wf-on'));
        el.querySelector(`tbody tr[data-i="${i}"]`)?.classList.add('wf-on');
        changed();
      };
      const store = (i, k, v) => {
        const rows = tableRows(p().rows);
        while (rows[i].length <= k) rows[i].push('');
        if (rows[i][k] === v) return false;
        rows[i][k] = v;
        p().rows = rows;
        p().edited = [i, k];
        report('rows', rows);
        report('edited', [i, k]);
        el.dispatchEvent(new Event('edit'));
        return true;
      };
      let editing = null;
      const editable = (td) => {
        const c = gridColumn(lines(p().columns)[Number(td.dataset.c)] ?? '');
        return p().editable !== false && !c.readonly && c.type !== 'check';
      };
      const startEdit = (td) => {
        if (!td || !editable(td)) return;
        const i = Number(td.parentElement.dataset.i);
        const k = Number(td.dataset.c);
        const c = gridColumn(lines(p().columns)[k]);
        const old = tableRows(p().rows)[i][k] ?? '';
        const input = document.createElement('input');
        input.type = c.type === 'number' ? 'number' : c.type === 'date' ? 'date' : 'text';
        if (c.type === 'number') input.step = 'any';
        input.value = old;
        input.className = 'wf-grid-editor';
        td.textContent = '';
        td.classList.add('wf-editing');
        td.appendChild(input);
        input.focus();
        if (input.type !== 'date') input.select();
        editing = { td, i, k, input, done: false };
      };
      // Ends the editing: keeps the value (unless cancel), draws the rows again, and moves to the cell next to it.
      const endEdit = (keep, move = 0) => {
        const e = editing;
        if (!e || e.done) return;
        e.done = true;
        editing = null;
        if (keep) store(e.i, e.k, e.input.value);
        body();
        if (!move) return el.focus();
        // Tab: the next (Shift+Tab: the previous) editable cell in the rows as shown.
        const cells = [...el.querySelectorAll('tbody td[data-c]')].filter(editable);
        const at = cells.findIndex((td) => Number(td.parentElement.dataset.i) === e.i && Number(td.dataset.c) === e.k);
        const next = cells[at + move];
        if (next) {
          select(Number(next.parentElement.dataset.i));
          startEdit(el.querySelector(`tbody tr[data-i="${next.parentElement.dataset.i}"] td[data-c="${next.dataset.c}"]`));
        }
      };
      el.tabIndex = 0;
      el.addEventListener('click', (e) => {
        const th = e.target.closest('thead tr:first-child th[data-c]');
        if (th && p().sortable !== false) {
          const k = Number(th.dataset.c);
          const [sc, dir] = p().wfSort || [-1, 0];
          p().wfSort = sc !== k ? [k, 1] : dir === 1 ? [k, -1] : [-1, 0];
          el.querySelectorAll('thead tr:first-child th').forEach((h, j) => {
            const [c2, d2] = p().wfSort;
            h.querySelector('.wf-sort').textContent = j === c2 && d2 ? (d2 > 0 ? ' ▲' : ' ▼') : '';
          });
          return body();
        }
        const tr = e.target.closest('tbody tr[data-i]');
        if (!tr) return;
        select(Number(tr.dataset.i));
        const box = e.target.closest('td.wf-grid-check input');
        if (box && !box.disabled) store(Number(tr.dataset.i), Number(box.closest('td').dataset.c), box.checked ? 'true' : 'false');
      });
      el.addEventListener('dblclick', (e) => {
        const td = e.target.closest('tbody td[data-c]');
        if (td && !td.classList.contains('wf-editing')) startEdit(td);
      });
      el.addEventListener('keydown', (e) => {
        if (editing && e.target === editing.input) {
          if (e.key === 'Enter') endEdit(true);
          else if (e.key === 'Escape') endEdit(false);
          else if (e.key === 'Tab') endEdit(true, e.shiftKey ? -1 : 1);
          else return;
          e.preventDefault();
          e.stopPropagation();
          return;
        }
        if (e.target.closest('thead')) return;
        // The selected row: arrows move it, Enter or F2 edits its first editable cell.
        const view = gridView(p());
        const at = view.indexOf(int(p().itemIndex, -1));
        if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
          const to = view[Math.min(view.length - 1, Math.max(0, at + (e.key === 'ArrowDown' ? 1 : -1)))];
          if (to !== undefined) select(to);
          el.querySelector('tbody tr.wf-on')?.scrollIntoView({ block: 'nearest' });
        } else if ((e.key === 'Enter' || e.key === 'F2') && at >= 0) {
          startEdit([...el.querySelectorAll('tbody tr.wf-on td[data-c]')].find(editable));
        } else return;
        e.preventDefault();
      });
      el.addEventListener('focusout', (e) => {
        if (editing && e.target === editing.input) endEdit(true);
      });
      // The filters: they change what is shown, not the data.
      const filter = (e) => {
        const f = e.target.closest('[data-f]');
        if (!f) return;
        e.stopImmediatePropagation();
        (p().wfFilters ||= [])[Number(f.dataset.f)] = f.value;
        body();
      };
      el.addEventListener('input', filter);
      el.addEventListener('change', (e) => {
        if (e.target === el) return;
        e.stopImmediatePropagation();
        if (e.target.closest('[data-f]')) filter(e);
      });
    },
  },
  Table: {
    cls: 'wf-table', props: ['columns', 'rows', 'itemIndex', 'striped'], state: 'itemIndex',
    fix: (p) => (p.itemIndex = int(p.itemIndex, -1) < tableRows(p.rows).length ? int(p.itemIndex, -1) : -1),
    html: (p) => {
      const sel = int(p.itemIndex, -1);
      return (
        `<table class="${p.striped === false ? '' : 'wf-striped'}"><thead><tr>${lines(p.columns).map((c) => `<th>${esc(c)}</th>`).join('')}</tr></thead><tbody>` +
        tableRows(p.rows)
          .map((r, i) => `<tr data-i="${i}"${i === sel ? ' class="wf-on"' : ''}>${r.map((c) => `<td>${esc(c)}</td>`).join('')}</tr>`)
          .join('') +
        '</tbody></table>'
      );
    },
    wire: (el, changed) =>
      el.addEventListener('click', (e) => {
        const tr = e.target.closest('tr[data-i]');
        if (!tr || Number(tr.dataset.i) === int(el.wfProps.itemIndex, -1)) return;
        el.wfProps.itemIndex = Number(tr.dataset.i);
        el.querySelectorAll('tr.wf-on').forEach((r) => r.classList.remove('wf-on'));
        tr.classList.add('wf-on');
        changed();
      }),
  },
};

/**
 * The tooltips of the items in root: an item with data-hint shows it in a box beside it (data-hint-place: top, the
 * default, bottom, left or right; the other side when there is no room) after the pointer rests on it a moment, or
 * at once when it gets the focus from the keyboard. A click, a key or scrolling takes it away.
 */
export function wireHints(root) {
  if (root.wfHints) return;
  root.wfHints = true;
  let tip = null;
  let timer = 0;
  let over = null;
  const hide = () => {
    clearTimeout(timer);
    over = null;
    if (tip) tip.hidden = true;
  };
  const show = (el) => {
    const text = el.dataset.hint;
    if (!text || !el.isConnected || !root.contains(el)) return;
    if (!tip) {
      tip = document.createElement('div');
      tip.className = 'wf-hint';
      tip.setAttribute('role', 'tooltip');
      root.appendChild(tip);
    }
    tip.textContent = text;
    tip.hidden = false;
    // Fixed, so no container clips it; measured once at 0,0 for a container that moves fixed elements.
    tip.style.left = '0px';
    tip.style.top = '0px';
    const o = tip.getBoundingClientRect();
    const r = el.getBoundingClientRect();
    const w = tip.offsetWidth;
    const h = tip.offsetHeight;
    const gap = 8;
    const fits = {
      top: r.top - gap - h >= 0,
      bottom: r.bottom + gap + h <= window.innerHeight,
      left: r.left - gap - w >= 0,
      right: r.right + gap + w <= window.innerWidth,
    };
    const other = { top: 'bottom', bottom: 'top', left: 'right', right: 'left' };
    const want = ['top', 'bottom', 'left', 'right'].includes(el.dataset.hintPlace) ? el.dataset.hintPlace : 'top';
    // the side asked for, else the other side, else any side with room
    const place = [want, other[want], 'top', 'bottom', 'right', 'left'].find((q) => fits[q]) || want;
    let x = place === 'left' ? r.left - gap - w : place === 'right' ? r.right + gap : r.left + r.width / 2 - w / 2;
    let y = place === 'top' ? r.top - gap - h : place === 'bottom' ? r.bottom + gap : r.top + r.height / 2 - h / 2;
    x = Math.max(4, Math.min(x, window.innerWidth - w - 4));
    y = Math.max(4, Math.min(y, window.innerHeight - h - 4));
    // the arrow points at the middle of the item, also when the box was moved to stay in the window
    tip.style.setProperty('--wf-hint-arrow', place === 'top' || place === 'bottom' ? `${Math.max(10, Math.min(w - 10, r.left + r.width / 2 - x))}px` : `${Math.max(8, Math.min(h - 8, r.top + r.height / 2 - y))}px`);
    tip.dataset.place = place;
    tip.style.left = `${x - o.left}px`;
    tip.style.top = `${y - o.top}px`;
  };
  root.addEventListener('pointerover', (e) => {
    const el = e.target.closest?.('[data-hint]');
    if (el === over) return;
    hide();
    if (!el || !root.contains(el) || e.pointerType === 'touch') return;
    over = el;
    timer = setTimeout(() => show(el), 450);
  });
  root.addEventListener('pointerout', (e) => {
    if (over && !over.contains(e.relatedTarget)) hide();
  });
  root.addEventListener('focusin', (e) => {
    const el = e.target.closest?.('[data-hint]');
    if (el && e.target.matches(':focus-visible')) {
      over = el;
      show(el);
    }
  });
  root.addEventListener('focusout', hide);
  root.addEventListener('pointerdown', hide, true);
  root.addEventListener('keydown', (e) => e.key !== 'Tab' && hide(), true);
  window.addEventListener('scroll', hide, true);
}

/**
 * Shows a short message at the bottom right of root that goes away by itself (Snackbar): variant is info, success,
 * warning, error or "" (neutral); seconds 0 keeps it until it is closed.
 */
export function showToast(root, text, variant, seconds) {
  let stack = root.querySelector(':scope > .wf-toasts');
  if (!stack) {
    stack = document.createElement('div');
    stack.className = 'wf-toasts';
    stack.setAttribute('role', 'status');
    stack.setAttribute('aria-live', 'polite');
    root.appendChild(stack);
  }
  const v = ['info', 'success', 'warning', 'error'].includes(variant) ? variant : '';
  const t = document.createElement('div');
  t.className = `wf-toast${v ? ` wf-${v}` : ''}`;
  t.innerHTML = `${v ? `<span class="wf-toast-icon">${icon(v)}</span>` : ''}<span class="wf-toast-text"></span><button type="button" aria-label="Close">×</button>`;
  t.querySelector('.wf-toast-text').textContent = text;
  const close = () => {
    t.classList.add('wf-gone');
    setTimeout(() => t.remove(), 200);
  };
  t.querySelector('button').addEventListener('click', close);
  stack.appendChild(t);
  // at most five at a time: the oldest go first
  while (stack.children.length > 5) stack.firstElementChild.remove();
  const s = num(seconds, 4);
  if (s > 0) setTimeout(close, s * 1000);
}

// ---- Input checks: Required, Min length, Max length, Pattern and Message of an input item ----
// The generated markup has them as data-required, data-min-length, data-max-length, data-pattern and
// data-check-message; a Button with Check input has data-check.

/** The items that have checks. */
const CHECKED = '[data-required], [data-min-length], [data-max-length], [data-pattern]';

/** The regular expression of a Pattern: it must match the whole text. null when it is not one. */
export function checkPattern(pattern) {
  try {
    return new RegExp(`^(?:${pattern})$`, 'u');
  } catch {
    return null;
  }
}

/** The messages of the checks, in English; the program sends them in the language of the user (setCheckTexts). */
const CHECK_TEXTS = {
  fill: 'Please fill this in',
  min: 'Please use at least {min} characters (now {n})',
  max: 'Please use at most {max} characters (now {n})',
  pattern: 'This is not in the right form',
  tick: 'Please tick this',
  choose: 'Please choose one',
  file: 'Please choose a file',
  folder: 'Please choose a folder',
  on: 'Please switch this on',
  range: 'Please choose the first and the last day',
  boxes: 'Please fill in every box',
};

/** Replaces the messages of the checks (fill, min, max, ...: those of CHECK_TEXTS), for the language of the user. */
export function setCheckTexts(texts) {
  for (const [k, v] of Object.entries(texts || {})) if (k in CHECK_TEXTS && typeof v === 'string') CHECK_TEXTS[k] = v;
}

/** The message key of the checks, with {min}, {max} and {n} filled in. */
const checkText = (key, values = {}) => CHECK_TEXTS[key].replace(/\{(\w+)\}/g, (m, k) => (k in values ? String(values[k]) : m));

/** What is wrong with the value of input item el by its checks: a message, or '' when it is right. */
export function checkProblem(el) {
  const d = el.dataset;
  const say = (key, values) => d.checkMessage || checkText(key, values);
  if (el.matches('.wf-edit, .wf-memo')) {
    const v = el.value;
    // Empty is right unless it is Required: the other checks are for what is filled in.
    if (v === '') return d.required !== undefined ? say('fill') : '';
    const n = [...v].length;
    if (d.minLength && n < int(d.minLength, 0)) return say('min', { min: int(d.minLength, 0), n });
    if (d.maxLength && int(d.maxLength, 0) > 0 && n > int(d.maxLength, 0)) return say('max', { max: int(d.maxLength, 0), n });
    const re = d.pattern ? checkPattern(d.pattern) : null;
    if (re && !re.test(v)) return say('pattern');
    return '';
  }
  if (d.required === undefined) return '';
  if (el.matches('.wf-check')) return el.querySelector('input').checked ? '' : say('tick');
  if (el.matches('.wf-list')) return el.selectedIndex >= 0 ? '' : say('choose');
  if (el.matches('.wf-file')) return (el.wfFiles || []).length ? '' : say(el.dataset.mode === 'folder' ? 'folder' : 'file');
  const p = el.wfProps || {};
  switch (el.wfKind) {
    case 'Switch':
      return p.checked ? '' : say('on');
    case 'DateEdit':
    case 'Autocomplete':
      return String(p[el.wfKind === 'DateEdit' ? 'value' : 'text'] ?? '') !== '' ? '' : say('fill');
    case 'DateRange':
      return p.from && p.to ? '' : say('range');
    case 'PinInput':
      return String(p.text ?? '').length >= Math.min(12, Math.max(1, int(p.length, 4))) ? '' : say('boxes');
  }
  return '';
}

/** Whether item el takes part in a check: shown (also its containers) and usable. */
function checkable(el) {
  if (!el.isConnected || el.getClientRects().length === 0) return false;
  if (el.closest('[inert], .wf-disabled')) return false;
  const field = el.matches('input, select, textarea') ? el : el.querySelector('input, select, textarea, button');
  return !(field && field.disabled);
}

/**
 * Makes the input checks work in root (the GUI). It returns check(scope), which checks the items in scope (an
 * element: a container or Dialog, or root for everything outside the Dialogs), marks those that are wrong, shows the
 * message of the first and gives whether all are right; clear(scope), which takes the marks away; and recheck(el),
 * for an item the program changed. A marked item is checked again whenever the user changes it, until it is right.
 */
export function wireChecks(root) {
  if (root.wfChecks) return root.wfChecks;
  let tip = null;
  /** The marked item whose message shows. */
  let shown = null;
  const place = () => {
    if (!tip || !shown) return;
    if (!shown.isConnected || !shown.classList.contains('wf-invalid') || shown.getClientRects().length === 0) return hideTip();
    tip.style.left = '0px';
    tip.style.top = '0px';
    const o = tip.getBoundingClientRect();
    const r = shown.getBoundingClientRect();
    const w = tip.offsetWidth;
    const h = tip.offsetHeight;
    const below = r.bottom + 8 + h <= window.innerHeight;
    const x = Math.max(4, Math.min(r.left, window.innerWidth - w - 4));
    const y = below ? r.bottom + 8 : Math.max(4, r.top - 8 - h);
    tip.dataset.place = below ? 'bottom' : 'top';
    tip.style.setProperty('--wf-hint-arrow', `${Math.max(10, Math.min(w - 10, r.left + Math.min(r.width / 2, 24) - x))}px`);
    tip.style.left = `${x - o.left}px`;
    tip.style.top = `${y - o.top}px`;
  };
  const hideTip = () => {
    shown = null;
    if (tip) tip.hidden = true;
  };
  const showTip = (el) => {
    if (!tip) {
      tip = document.createElement('div');
      tip.className = 'wf-hint wf-check-tip';
      tip.setAttribute('role', 'alert');
      root.appendChild(tip);
    }
    shown = el;
    tip.textContent = el.wfProblem || '';
    tip.hidden = false;
    place();
  };
  const mark = (el, problem) => {
    el.wfProblem = problem;
    el.classList.toggle('wf-invalid', problem !== '');
    if (problem) el.setAttribute('aria-invalid', 'true');
    else el.removeAttribute('aria-invalid');
    if (shown === el) {
      if (problem) showTip(el);
      else hideTip();
    }
  };
  /** The items with checks in scope; for root not those in its Dialogs. */
  const itemsIn = (scope) =>
    [...scope.querySelectorAll(CHECKED)].filter((el) => scope !== root || !el.closest('dialog'));
  const check = (scope) => {
    let first = null;
    for (const el of itemsIn(scope)) {
      const problem = checkable(el) ? checkProblem(el) : '';
      mark(el, problem);
      if (problem && !first) first = el;
    }
    if (!first) {
      if (shown && scope.contains(shown)) hideTip();
      return true;
    }
    showTip(first);
    const field = first.matches('input, select, textarea') ? first : first.querySelector('input, select, textarea, button');
    field?.focus({ preventScroll: false });
    return false;
  };
  const clear = (scope) => {
    for (const el of scope.querySelectorAll('.wf-invalid')) mark(el, '');
    if (!shown || !shown.isConnected || scope.contains(shown)) hideTip();
  };
  const recheck = (el) => {
    if (el && el.classList.contains('wf-invalid')) mark(el, checkable(el) ? checkProblem(el) : '');
  };
  // What the user changes: checked again once the item has handled it (a widget updates its value then).
  const later = (e) => {
    const el = e.target.closest?.('.wf-invalid');
    if (el && root.contains(el)) setTimeout(() => recheck(el));
  };
  for (const type of ['input', 'change', 'click', 'keyup']) root.addEventListener(type, later, true);
  // The message of the marked item that gets the focus.
  root.addEventListener('focusin', (e) => {
    const el = e.target.closest?.('.wf-invalid');
    if (el && root.contains(el)) showTip(el);
  });
  window.addEventListener('resize', place);
  window.addEventListener('scroll', place, true);
  root.wfChecks = { check, clear, recheck };
  return root.wfChecks;
}

/** Draws widget el of type kind with props (keeping them for later changes). */
export function buildWidget(el, kind, props) {
  el.wfKind = kind;
  el.wfProps = { ...props };
  el.innerHTML = WIDGETS[kind].html(el.wfProps);
  drawWidget(el);
}

/** For a widget drawn for its size (a Chart): draws it, and again whenever its size changes. */
function drawWidget(el) {
  const w = WIDGETS[el.wfKind];
  if (!w || !w.draw) return;
  w.draw(el);
  if (!el.wfResize && typeof ResizeObserver !== 'undefined') {
    el.wfResize = new ResizeObserver(() => WIDGETS[el.wfKind]?.draw?.(el));
    el.wfResize.observe(el);
  }
}

/**
 * Makes widget el react to the user. A change of its state sends the event change (whose listeners read it with
 * widgetState); report(prop, value) tells the program about another property the user changed.
 */
export function wireWidget(el, report) {
  const w = WIDGETS[el.wfKind];
  if (w.wire) w.wire(el, () => el.dispatchEvent(new Event('change')), report);
}

/** Changes one property of widget el and draws it again. Returns false for a property it does not have. */
export function setWidgetProp(el, prop, value) {
  const w = WIDGETS[el.wfKind];
  if (!w || !w.props.includes(prop)) return false;
  el.wfProps[prop] = value;
  // Its state stays valid: no choice past the end of the list, a number within its limits.
  if (w.fix) w.fix(el.wfProps);
  if (w.update && w.update(el, prop)) return true;
  el.innerHTML = w.html(el.wfProps);
  drawWidget(el);
  return true;
}

/** The property of widget el that the user changes, and its value; null when it has none. */
export function widgetState(el) {
  const w = WIDGETS[el.wfKind];
  return w && w.state ? [w.state, el.wfProps[w.state]] : null;
}

/** All the properties of widget el that the user changes (the state and the more of a DataGrid), by name. */
export function widgetValues(el) {
  const w = WIDGETS[el.wfKind];
  if (!w || (!w.state && !w.more)) return null;
  const out = w.state ? { [w.state]: el.wfProps[w.state] } : {};
  for (const k of w.more || []) if (el.wfProps[k] !== undefined) out[k] = el.wfProps[k];
  return out;
}
