// The web app: reads the JSON API, draws, and sends corrections. Statistics are computed by the
// server; nothing here decides what counts.

const MESSAGES = JSON.parse(document.getElementById('messages').textContent);
const CSRF = document.querySelector('meta[name=csrf]').content;
const LANG = document.documentElement.lang;
const app = document.getElementById('app'), tip = document.getElementById('tip'), notice = document.getElementById('notice');
const SLOTS = ['breakfast', 'lunch', 'dinner', 'snack'];
/** Qualities of a night, with their color and messages: one night, several. */
const QUALITY = { good: ['--night', 'goodNight', 'goodNights'], average: ['--fair', 'fairNight', 'fairNights'], bad: ['--bad', 'badNight', 'badNights'] };

// ---------------------------------------------------------------------------
// Text

/** Message of a key. "one|many" is chosen by n; {n} and the other names are replaced. */
function m(key, vars = {}) {
  let s = MESSAGES[key] ?? key;
  if (s.includes('|')) s = s.split('|')[(LANG === 'fr' ? vars.n < 2 : vars.n === 1) ? 0 : 1];
  return s.replace(/\{(\w+)\}/g, (_, k) => k === 'n' ? num(vars.n) : vars[k]);
}
/** Message that differs between week, month and year. */
const byPeriod = (key, p) => MESSAGES[key].split('|')[['week', 'month', 'year'].indexOf(p)];
const esc = (s) => String(s ?? '').replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);
const cap = (s) => s.charAt(0).toUpperCase() + s.slice(1);
const num = (n) => n.toLocaleString(LANG, { maximumFractionDigits: 1 });
const kcal = (n) => '≈ ' + m('kcal', { n });
const kcalAvg = (n) => kcal(Math.round(n / 10) * 10);
const dur = (min) => min < 60 ? `${min} min` : `${Math.floor(min / 60)} h${min % 60 ? ' ' + String(min % 60).padStart(2, '0') : ''}`;

// ---------------------------------------------------------------------------
// Days are YYYY-MM-DD strings: they compare and sort as they are.

const toDate = (d) => new Date(d + 'T12:00:00Z');
const addDays = (d, n) => new Date(+toDate(d) + n * 864e5).toISOString().slice(0, 10);
const daysBetween = (a, b) => Math.round((toDate(b) - toDate(a)) / 864e5);
const weekday = (d) => (toDate(d).getUTCDay() + 6) % 7; // Monday is 0
const fmt = (d, o) => new Intl.DateTimeFormat(LANG, { timeZone: 'UTC', ...o }).format(toDate(d));
const shortDay = (d) => fmt(d, { day: 'numeric', month: 'short' });
const monthName = (d) => cap(fmt(d, { month: 'long', year: 'numeric' }));
const startOfMonth = (d) => d.slice(0, 8) + '01';
const monthLetter = (d) => fmt(d, { month: 'narrow' });
const endOfMonth = (d) => { const t = toDate(d); return new Date(Date.UTC(t.getUTCFullYear(), t.getUTCMonth() + 1, 0, 12)).toISOString().slice(0, 10); };
function dayName(d) {
  if (d === state.today) return m('today');
  if (d === addDays(state.today, -1)) return m('yesterday');
  return cap(fmt(d, { weekday: 'long', day: 'numeric', month: 'long', ...(d.slice(0, 4) === state.today.slice(0, 4) ? {} : { year: 'numeric' }) }));
}
const ago = (n) => n == null ? m('never') : n === 0 ? m('today').toLowerCase() : n === 1 ? m('yesterday').toLowerCase() : m('daysAgo', { n });

// ---------------------------------------------------------------------------
// Server

class SessionEnded extends Error {}

async function api(method, path, body) {
  let res;
  try {
    res = await fetch(path, { method, headers: { 'X-CSRF-Token': CSRF, ...(body ? { 'Content-Type': 'application/json' } : {}) }, body: body && JSON.stringify(body) });
  } catch { throw new Error(m('offline')); }
  if (res.status === 401) { location.assign('/login'); throw new SessionEnded(); }
  const data = await res.json().catch(() => null);
  if (!res.ok) throw new Error(data?.error || m('offline'));
  return data;
}
const get = (path, params) => api('GET', path + (params ? '?' + new URLSearchParams(params) : ''));

// ---------------------------------------------------------------------------
// State. The address says which view and period are shown: #/activity/3?p=month&at=2026-11-30

let state = null;   // activities, today: shared by every view
let data = {};      // what the current view has loaded
// picked and month: the day and the month chosen in the calendar, when they are not the period's own.
const ui = { edit: null, draft: null, picked: null, month: null, token: null, open: new Set(), sinceStart: false };

function route() {
  const [path, query] = location.hash.replace(/^#\/?/, '').split('?');
  const [view, id] = path.split('/'), q = new URLSearchParams(query);
  return { view: view || 'overview', id: +id || 0, p: q.get('p') || 'week', at: q.get('at') || '' };
}
function link(changes) {
  const r = { ...route(), ...changes }, q = new URLSearchParams();
  if (r.p !== 'week') q.set('p', r.p);
  if (r.at && r.at < state.today) q.set('at', r.at);
  return '#/' + (r.view === 'overview' ? '' : r.view) + (r.id && (r.view === 'activity' || r.view === 'subject') ? '/' + r.id : '') + (q.size ? '?' + q : '');
}
const go = (changes) => { location.hash = link(changes); };

let loading = 0;
async function load() {
  const turn = ++loading, r = route();
  try {
    const s = await get('/api/state');
    const at = r.at && r.at < s.today ? r.at : s.today, next = {};
    if (r.view === 'settings') next.trash = await get('/api/entries', { trash: 1 });
    else if (r.view === 'review') next.review = await get('/api/review', { at });
    else {
      const path = r.view === 'activity' || r.view === 'subject' ? (r.view === 'subject' ? '/api/stats/subjects/' : '/api/stats/activities/') + r.id : r.view === 'meals' ? '/api/stats/meals' : r.view === 'sleep' ? '/api/stats/sleep' : '/api/stats';
      next.stats = await get(path, { period: r.p, at });
      const through = next.stats.through, year = through.slice(0, 4), month = ui.month || startOfMonth(through), end = endOfMonth(month);
      next.month = month;
      next.day = ui.picked || (through >= month && through <= end ? through : end < s.today ? end : s.today);
      [next.monthDays, next.entries, next.days] = await Promise.all([get('/api/days', { from: month, to: end }), get('/api/entries', { from: next.day, to: next.day }),
        r.view === 'overview' || r.view === 'subject' ? null : get('/api/days', { from: year + '-01-01', to: year + '-12-31' })]);
    }
    if (turn !== loading) return; // another view was asked for meanwhile
    state = s; data = next;
    render();
  } catch (e) { if (turn === loading) fail(e); }
}

function fail(e) {
  if (e instanceof SessionEnded) return;
  say(e.message);
  if (!state) app.innerHTML = `<p class="empty">${esc(e.message)}</p>`;
}
let noticeTimer;
function say(text, action = '') {
  notice.innerHTML = `<span>${esc(text)}</span>${action}`;
  notice.hidden = false;
  clearTimeout(noticeTimer);
  noticeTimer = setTimeout(() => { notice.hidden = true; }, 8000);
}

// ---------------------------------------------------------------------------
// Drawing. Inline styles are forbidden by the page's security policy: templates write them in
// data-s and paint() applies them through the DOM.

function paint(root) { for (const el of root.querySelectorAll('[data-s]')) el.style.cssText = el.dataset.s; }

const VIEWS = { overview, activity, subject, meals, sleep, review, settings };

let shownPage = '';
function render() {
  shownPage = route().view + route().id;
  const r = route(), active = document.activeElement, keep = active && app.contains(active) && active.dataset.act ? { ...active.dataset } : null;
  const scroll = document.querySelector('.heatwrap')?.scrollLeft;
  app.innerHTML = (VIEWS[r.view] || overview)(r);
  paint(app);
  for (const h of app.querySelectorAll('.heatwrap')) h.scrollLeft = scroll ?? h.scrollWidth * (daysBetween((r.at || state.today).slice(0, 4) + '-01-01', r.at || state.today) / 365) - h.clientWidth / 2;
  const tab = app.querySelector('.chips [aria-current]');
  if (tab) tab.parentElement.scrollLeft = tab.offsetLeft - 60;
  tip.hidden = true;
  if (keep) [...app.querySelectorAll(`[data-act="${keep.act}"]`)].find((b) => ['k', 'd', 'n', 'id'].every((a) => b.dataset[a] === keep[a]))?.focus({ preventScroll: true });
}

const color = (i) => `--c:var(--a${i})`;
const tagColor = (name) => color(state.tags.find((t) => t.name === name)?.color ?? 0);
const ACT = (id) => state.activities.find((a) => a.id === id);
const GEAR = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h9M17 7h3M4 17h3M11 17h9"/><circle cx="15" cy="7" r="2"/><circle cx="9" cy="17" r="2"/></svg>';

function header(r) {
  const inSubject = r.view === 'subject' && data.stats.activity_id;
  const tab = (view, name, id) => `<a href="${link({ view, id })}" ${view === (inSubject ? 'activity' : r.view) && (id || 0) === (inSubject || r.id) ? 'aria-current="page"' : ''}>${esc(name)}</a>`;
  return `<div class="head"><h1>${esc(document.title)}</h1><div class="right"><a class="icon" href="#/settings" aria-label="${m('settings')}">${GEAR}</a><button class="main" data-act="new">${m('add')}</button></div></div>
    <nav class="chips">${tab('overview', m('overview'))}${state.activities.filter((a) => !a.archived || (inSubject || r.view === 'activity' && r.id) === a.id).map((a) => tab('activity', a.name, a.id)).join('')}${tab('meals', m('meals'))}${tab('sleep', m('sleep'))}${tab('review', m('review'))}</nav>`;
}
function period(s, choose = true) {
  const name = s.period === 'year' ? s.from.slice(0, 4) : s.period === 'month' ? monthName(s.from) : s.current ? m('thisWeek')
    : cap(new Intl.DateTimeFormat(LANG, { timeZone: 'UTC', day: 'numeric', month: 'long', year: 'numeric' }).formatRange(toDate(s.from), toDate(s.to)));
  return `<div class="period"><div class="nav"><button data-act="shift" data-d="${addDays(s.from, -1)}" data-n="-1" aria-label="${m('previous')}">‹</button><h2>${name}</h2><button data-act="shift" data-d="${addDays(s.to, 1)}" data-n="1" aria-label="${m('next')}" ${s.current ? 'disabled' : ''}>›</button></div>
    ${choose ? `<div class="seg">${['week', 'month', 'year'].map((p) => `<button data-act="period" data-k="${p}" aria-pressed="${s.period === p}">${m(p)}</button>`).join('')}</div>` : ''}</div>${ui.edit === 'new' ? form(ui.draft) : ''}`;
}

/** Bars from the same baseline. Items: { v, dim, tip, t (label under the bar), c (its own color) }. */
function bars(items, height, { c, ref, line, ticks = true }) {
  const max = Math.max(1, ref || 0, ...items.map((i) => i.v), ...(line || []).filter((v) => v != null)) * 1.08;
  // The line stops where there is no average, and starts again after.
  const runs = [[]];
  (line || []).forEach((v, i) => v == null ? runs.push([]) : runs.at(-1).push(`${i + .5},${100 - v / max * 100}`));
  const lines = runs.filter((p) => p.length > 1).map((p) => `<polyline points="${p.join(' ')}"/>`).join('');
  return `<div class="plot" data-s="height:${height}px;${c}">${items.map((i) => `<span class="col ${i.dim ? 'dim' : ''}" data-tip="${esc(i.tip)}"><i data-s="height:${i.v / max * 100}%;${i.c ? `--c:var(${i.c})` : ''}"></i></span>`).join('')}
    ${ref ? `<div class="ref" data-s="bottom:${ref / max * 100}%"></div>` : ''}${lines ? `<svg viewBox="0 0 ${items.length} 100" preserveAspectRatio="none" aria-hidden="true">${lines}</svg>` : ''}</div>
    ${ticks ? `<div class="ticks ${items.length > 12 ? 'many' : ''}" aria-hidden="true">${items.map((i) => `<span>${i.t || ''}</span>`).join('')}</div>` : ''}`;
}
function trendBars(points, p, measure) {
  const step = p === 'week' ? 4 : 1;
  return points.map((t, i) => {
    const name = p === 'week' ? m('weekOf', { d: fmt(t.from, { day: 'numeric', month: 'long' }) }) : monthName(t.from);
    return { v: quantity(t, measure), dim: t.current, t: i % step ? '' : p === 'week' ? shortDay(t.from) : monthLetter(t.from),
      tip: `${name}${t.current ? ', ' + m('inProgress') : ''}\n${amount(t, measure)}` };
  });
}
function calorieBars(days) {
  return days.map((d, i) => ({ v: d.calories, dim: !d.counted, t: (days.length - 1 - i) % 7 ? '' : shortDay(d.day),
    tip: `${cap(fmt(d.day, { weekday: 'long', day: 'numeric', month: 'long' }))}\n${d.meals ? `${kcal(d.calories)}, ${m('mealCount', { n: d.meals })}` : m('nothing')}${d.counted || !d.meals ? '' : '\n' + m('dayNotCounted')}` }));
}

function nightBars(days) {
  return days.map((d, i) => ({ v: d.minutes ?? (hasNight(d) ? 45 : 0), dim: hasNight(d) && d.minutes == null, c: QUALITY[d.quality]?.[0] || '--unrated', t: (days.length - 1 - i) % 7 ? '' : shortDay(d.day),
    tip: `${cap(fmt(d.day, { weekday: 'long', day: 'numeric', month: 'long' }))}\n${hasNight(d) ? nightText(d) : m('nothing')}` }));
}
const hasNight = (d) => d.quality || d.bedtime || d.wake_time;
const nightHours = (n) => n.bedtime || n.wake_time ? `${n.bedtime || '?'} → ${n.wake_time || '?'}` : '';
const nightText = (n) => [m(QUALITY[n.quality]?.[1] || 'night'), n.minutes ? dur(n.minutes) : m('noTimes'), nightHours(n)].filter(Boolean).join(', ');
const nightKeys = () => `<div class="keys">${[...Object.values(QUALITY).map(([c, one]) => [c, one]), ['--unrated', 'unrated']].map(([c, name]) => `<span data-s="--c:var(${c})"><span class="dot"></span>${m(name)}</span>`).join('')}</div>`;

/** Year calendar, one square per day, darker with time spent or calories. keys replaces its scale. */
function heat(year, c, level, keys) {
  const first = `${year}-01-01`, offset = weekday(first), last = `${year}-12-31` < state.today ? `${year}-12-31` : state.today;
  const byDay = new Map(data.days.map((d) => [d.day, d]));
  let h = '';
  for (let mo = 1; mo <= 12; mo++) {
    const d = `${year}-${String(mo).padStart(2, '0')}-01`, at = daysBetween(first, d) + offset;
    h += `<span class="m" data-s="grid-column:${Math.floor(at / 7) + (at % 7 ? 2 : 1)}">${fmt(d, { month: 'short' })}</span>`;
  }
  for (let d = first; d <= last; d = addDays(d, 1)) {
    const at = daysBetween(first, d) + offset, { cls = '', text } = level(byDay.get(d));
    const name = cap(fmt(d, { weekday: 'short', day: 'numeric', month: 'long' }));
    h += `<button data-act="pick" data-d="${d}" class="${cls} ${data.day === d ? 'sel' : ''}" data-s="grid-area:${at % 7 + 2}/${Math.floor(at / 7) + 1}" data-tip="${esc(name + '\n' + text)}" aria-label="${esc(name + ', ' + text)}"></button>`;
  }
  return `<div class="heatwrap" data-s="${c}"><div class="heat">${h}</div></div>${keys || `<div class="scale" data-s="${c}">${m('less')} <i></i>${[1, 2, 3, 4].map((l) => `<i class="l${l}"></i>`).join('')} ${m('moreScale')}</div>`}`;
}
const timeLevel = (id) => (d) => {
  const l = (d?.sessions || []).filter((s) => s.activity_id === id), t = l.reduce((n, s) => n + (s.minutes || 0), 0);
  if (isCounted(ACT(id).measure)) return { cls: ['', 'l2', 'l3'][l.length] ?? 'l4', text: l.map(sessionText).join('\n') || m('nothing') };
  return { cls: !l.length ? '' : t <= 25 ? 'l1' : t <= 45 ? 'l2' : t <= 75 ? 'l3' : 'l4', text: l.map(sessionText).join('\n') || m('nothing') };
};
const mealLevel = (d) => !d?.meals ? { text: m('nothing') } : {
  cls: !d.counted ? 'hollow' : d.calories < 1500 ? 'l1' : d.calories < 1900 ? 'l2' : d.calories < 2200 ? 'l3' : 'l4',
  text: `${kcal(d.calories)}${d.counted ? '' : '\n' + m('dayNotCounted')}` };
const nightLevel = (d) => d?.night ? { cls: `q ${d.night.quality || 'unrated'}`, text: nightText(d.night) } : { text: m('nothing') };
/** "Dune 45 min". An activity counted in times says nothing about a missing duration. */
const sessionText = (s) => `${s.subject || ACT(s.activity_id)?.name || ''} ${untimed(s)}`.trim();
const untimed = (s) => s.minutes ? dur(s.minutes) : isCounted(ACT(s.activity_id)?.measure) ? '' : m('untimed');

// ---------------------------------------------------------------------------
// Entries and their form

function entry(e, trash = false) {
  if (ui.edit === e.id) return form(ui.draft);
  const s = e.kind === 'session', n = e.kind === 'night';
  const sub = [trash && dayName(e.day), s ? e.activity : n ? m('sleep') : m(e.slot), n ? nightHours(e) : e.time, e.note, e.breakdown].filter(Boolean).map(esc).join(' · ');
  const body = `<span class="t"><span class="dot"></span>${esc(s ? e.subject || e.activity : n ? m(QUALITY[e.quality]?.[1] || 'night') : e.menu)}</span>
    <span class="v num">${n ? (e.minutes ? dur(e.minutes) : '') : s ? untimed(e) : e.estimated_calories == null ? m('notEstimated') : kcal(e.estimated_calories)}</span><span class="sub">${sub}</span>${e.tags?.length ? `<span class="pills">${e.tags.map((t) => `<span data-s="${tagColor(t)}">${esc(t)}</span>`).join('')}</span>` : ''}`;
  const c = s ? color(ACT(e.activity_id)?.color ?? 0) : n ? `--c:var(${QUALITY[e.quality]?.[0] || '--unrated'})` : '--c:var(--meal)';
  return trash ? `<div class="entry" data-s="${c}">${body}<button class="plain small" data-act="restore" data-id="${e.id}">${m('restore')}</button></div>`
    : `<button class="entry" data-act="edit" data-id="${e.id}" data-s="${c}">${body}</button>`;
}

/** The month, one cell per day, and the entries of the chosen day. sessions says which ones the
 * cells show, food whether they show calories, nights whether they are about sleep. */
function calendar(s, { sessions = () => true, food: showFood = true, nights = false } = {}) {
  const byDay = new Map(data.monthDays.map((d) => [d.day, d])), end = endOfMonth(data.month);
  let cells = '';
  for (let d = data.month; d <= end; d = addDays(d, 1)) {
    const x = byDay.get(d), l = (x?.sessions || []).filter(sessions), food = x?.calories && showFood;
    const night = x?.night;
    const text = [night && (nights || showFood) ? nightText(night) : '', ...l.map(sessionText), food ? mealLevel(x).text : ''].filter(Boolean).join('\n') || m('nothing');
    const inWeek = s.period === 'week' && d >= s.from && d <= s.to;
    cells += `<button data-act="pick" data-d="${d}" class="${d === data.day ? 'sel' : ''} ${inWeek ? 'in' : ''}" ${d === data.month ? `data-s="grid-column:${weekday(d) + 1}"` : ''} ${d > state.today ? 'disabled' : `data-tip="${esc(dayName(d) + '\n' + text)}" aria-label="${esc(dayName(d) + ', ' + text)}"`}>
      <span class="d num">${+d.slice(8)}</span>${l.slice(0, 5).map((e) => `<i data-s="${color(ACT(e.activity_id)?.color ?? 0)};width:${Math.min(100, 18 + (e.minutes || 0) * .82)}%"></i>`).join('')}${nights && night ? `<i data-s="--c:var(${QUALITY[night.quality]?.[0] || '--unrated'});width:${Math.min(100, (night.minutes || 120) / 6)}%"></i>` : ''}<span class="k num ${x?.counted || nights ? '' : 'dim'}">${nights ? (night?.minutes ? dur(night.minutes) : '') : food ? num(x.calories) : ''}</span></button>`;
  }
  const monday = addDays(state.today, -weekday(state.today));
  return `<section><div class="nav"><button data-act="month" data-d="${startOfMonth(addDays(data.month, -1))}" data-n="-1" aria-label="${m('previous')}">‹</button><h2>${monthName(data.month)}</h2><button data-act="month" data-d="${addDays(end, 1)}" data-n="1" aria-label="${m('next')}" ${end >= state.today ? 'disabled' : ''}>›</button></div>
    <div class="bgrid"><div class="cal">${Array.from({ length: 7 }, (_, i) => `<span class="dow">${fmt(addDays(monday, i), { weekday: 'short' })}</span>`).join('')}${cells}</div>
    <div class="day"><h3>${dayName(data.day)}</h3>${data.entries.map((e) => entry(e)).join('') || `<p class="soft small">${m('nothing')}</p>`}</div></div></section>`;
}

function form(e) {
  const s = e.kind === 'session', n = e.kind === 'night';
  const field = (label, html, cls = '') => `<label class="${cls}">${label}${html}</label>`;
  return `<form class="edit" data-form="entry">
    ${field(m('type'), `<select name="type">${state.activities.filter((x) => !x.archived || x.id === e.activity_id).map((x) => `<option value="${x.id}" ${s && x.id === e.activity_id ? 'selected' : ''}>${esc(x.name)}</option>`).join('')}<option value="meal" ${s || n ? '' : 'selected'}>${m('meal')}</option><option value="night" ${n ? 'selected' : ''}>${m('night')}</option></select>`)}
    ${field(m(n ? 'wakeDay' : 'date'), `<input type="date" name="day" required max="${state.today}" value="${e.day}">`)}
    ${s ? `<div class="combo"><label for="subject">${m('subject')}</label><input id="subject" name="subject" maxlength="80" autocomplete="off" role="combobox" aria-expanded="false" aria-autocomplete="list" aria-controls="options" value="${esc(e.subject)}"><ul id="options" role="listbox" hidden></ul></div>
      ${field(m('minutes'), `<input name="minutes" type="number" inputmode="numeric" min="1" max="1440" value="${e.minutes ?? ''}">`)}`
    : n ? `${field(m('bedtime'), `<input type="time" name="bedtime" value="${e.bedtime || ''}">`)}
      ${field(m('wakeTime'), `<input type="time" name="wake_time" value="${e.wake_time || ''}">`)}
      ${field(m('quality'), `<select name="quality"><option value="">—</option>${Object.entries(QUALITY).map(([k, q]) => `<option value="${k}" ${e.quality === k ? 'selected' : ''}>${m(q[1])}</option>`).join('')}</select>`)}`
    : `${field(m('slot'), `<select name="slot">${SLOTS.map((x) => `<option value="${x}" ${e.slot === x ? 'selected' : ''}>${m(x)}</option>`).join('')}</select>`)}
      ${field(m('calories'), `<input name="calories" type="number" inputmode="numeric" min="0" max="20000" value="${e.calories ?? ''}">`)}
      ${field(m('menu'), `<textarea name="menu" rows="2" maxlength="1000" required>${esc(e.menu)}</textarea>`, 'wide')}
      ${field(m('breakdown'), `<textarea name="breakdown" rows="2" maxlength="2000">${esc(e.breakdown)}</textarea>`, 'wide')}
      ${state.tags.length ? `<fieldset class="wide"><legend>${m('tags')}</legend>${state.tags.map((t) => `<label><input type="checkbox" name="tags" value="${esc(t.name)}" ${e.tags?.includes(t.name) ? 'checked' : ''}><span>${esc(t.name)}</span></label>`).join('')}</fieldset>` : ''}`}
    ${n ? '' : field(m('hour'), `<input type="time" name="time" value="${e.time || ''}">`)}
    ${field(m('note'), `<input name="note" maxlength="1000" value="${esc(e.note)}">`)}
    <div class="wide row"><button class="main">${m('save')}</button><button type="button" class="plain" data-act="cancel">${m('cancel')}</button>${e.id ? `<button type="button" class="plain danger push" data-act="delete" data-id="${e.id}">${m('delete')}</button>` : ''}</div></form>`;
}
/** Reads the open form back into the draft, so that changing the type loses nothing. */
function readForm(f) {
  const v = new FormData(f), d = ui.draft, n = (k) => v.get(k) === '' ? null : +v.get(k);
  for (const k of ['day', 'time', 'note', 'subject', 'slot', 'menu', 'breakdown', 'bedtime', 'wake_time', 'quality']) if (v.has(k)) d[k] = v.get(k);
  if (v.has('menu')) d.tags = v.getAll('tags');
  for (const k of ['minutes', 'calories']) if (v.has(k)) d[k] = n(k);
  const type = v.get('type');
  if (type === 'meal' || type === 'night') d.kind = type; else { d.kind = 'session'; d.activity_id = +v.get('type'); }
}
function openForm(draft, id) {
  ui.edit = id; ui.draft = draft;
  render();
  const f = app.querySelector('form.edit');
  f?.scrollIntoView({ block: 'nearest' });
  f?.querySelector('[name=subject], [name=menu], [name=bedtime]')?.focus({ preventScroll: true });
}

// ---------------------------------------------------------------------------
// Views

/** "usually 1.3 sessions, 56 min by now". Empty while the journal is too young to compare. */
const usually = (s, current) => s.usual_pace_at_this_stage ? m(current ? 'usualStage' : 'usual', { v: isCounted(s.measure) ? amount(s.usual_pace_at_this_stage, s.measure) : `${m('sessions', { n: s.usual_pace_at_this_stage.sessions })}, ${dur(s.usual_pace_at_this_stage.minutes)}` }) : '';
const countWord = (n, measure) => m(UNIT[measure]?.[1] ?? 'sessionWord', { n });
const sessionsTimeFirst = (s) => isCounted(s.measure) ? amount(s, s.measure) : s.minutes ? `${dur(s.minutes)}</span> <span class="soft small">${m('sessions', { n: s.sessions })}` : m('sessions', { n: s.sessions });
/** What sums up an activity: its time, how many times, or how many days. */
const UNIT = { times: ['times', 'timesWord', 'sessions'], days: ['dayCount', 'dayWord', 'days'] };
const isCounted = (measure) => measure in UNIT;
const quantity = (s, measure) => s[UNIT[measure]?.[2] ?? 'minutes'];
const inUnit = (n, measure) => isCounted(measure) ? m(UNIT[measure][0], { n }) : dur(n);
/** "3 sessions, 2 h", "3 times" or "3 days". */
const amount = (s, measure) => isCounted(measure) ? inUnit(quantity(s, measure), measure) : `${m('sessions', { n: s.sessions })}${s.minutes ? ', ' + dur(s.minutes) : ''}`;
const sessionsTime = (s) => amount(s, s.measure);

/** The current week is too short for an average: the last seven days stand in for it. */
const mealAverage = (s) => s.period === 'week' && s.current
  ? { v: s.meals.average_last_7_days, n: s.meals.counted_last_7_days, name: m('average7') }
  : { v: s.meals.average_estimated_calories, n: s.meals.counted_days, name: m('averagePeriod') };

function overview(r) {
  const s = data.stats;
  if (!data.entries.length && state.first_day === state.today) return `${header(r)}${ui.edit === 'new' ? form(ui.draft) : ''}<div class="empty"><h2>${m('empty')}</h2><p class="soft">${m('emptyHint')}</p><p><a href="#/settings">${m('settings')}</a></p></div>`;
  const a = mealAverage(s);
  return `${header(r)}${period(s)}<section>
    ${s.activities.filter((x) => x.measure !== 'days' || x.days).map((x) => `<a class="over" href="${link({ view: 'activity', id: x.activity_id })}" data-s="${color(x.color)}">
      <span class="name"><span class="dot"></span>${esc(x.name)}</span>
      <span><span class="big num">${sessionsTime(x)}</span><br><span class="soft small">${usually(x, s.current)}${x.usual_pace_at_this_stage ? '<br>' : ''}${m('last', { t: ago(x.days_since_last_session) })}</span></span>
      <span>${bars(trendBars(x.trend, s.period, x.measure), 44, { c: color(x.color), ticks: false })}</span></a>`).join('')}
    <a class="over" href="${link({ view: 'meals', id: 0 })}" data-s="--c:var(--meal)"><span class="name"><span class="dot"></span>${m('meals')}</span>
      <span><span class="big num">${a.v == null ? m('noAverage') : `${kcalAvg(a.v)} ${m('perDay')}`}</span><br><span class="soft small">${a.name}, ${m('countedDays', { n: a.n })}</span></span>
      <span>${bars(calorieBars(s.calories), 44, { c: '--c:var(--meal)', ticks: false })}</span></a>
    <a class="over" href="${link({ view: 'sleep', id: 0 })}" data-s="--c:var(--night)"><span class="name"><span class="dot"></span>${m('sleep')}</span>
      <span><span class="big num">${s.sleep.average_minutes == null ? m('nightCount', { n: s.sleep.nights }) : `${dur(s.sleep.average_minutes)} ${m('asleep')}`}</span><br><span class="soft small">${s.sleep.usual_average_minutes == null ? '' : m('usual', { v: dur(s.sleep.usual_average_minutes) }) + '<br>'}${qualities(s.sleep) || m('nightCount', { n: s.sleep.nights })}</span></span>
      <span>${bars(nightBars(s.nights), 44, { c: '--c:var(--night)', ticks: false })}</span></a>
    </section><p class="soft small keys">${byPeriod('trendNote', s.period)}</p>${calendar(s)}`;
}

/** "3 good nights, 1 bad night", without those there are none of. */
const qualities = (s) => [[s.good_nights, 'good'], [s.average_nights, 'average'], [s.bad_nights, 'bad']].filter(([n]) => n).map(([n, q]) => `${num(n)} ${m(QUALITY[q][n > 1 ? 2 : 1]).toLowerCase()}`).join(', ');

/** Time per subject, longest first. Each name leads to the page of the subject. */
function split(list, measure) {
  const timed = !isCounted(measure) && list.some((x) => x.minutes), size = (x) => timed || isCounted(measure) ? quantity(x, measure) : x.sessions;
  const shown = list.filter((x) => x.sessions).sort((a, b) => size(b) - size(a)).slice(0, 20), top = Math.max(1, ...shown.map(size));
  return shown.map((x) => `<span>${x.id ? `<a href="${link({ view: 'subject', id: x.id, at: '' })}">${esc(x.name)}</a>` : `<span class="soft">${m('noSubject')}</span>`}</span><i data-s="width:${size(x) / top * 100}%" data-tip="${esc(x.name || m('noSubject'))}\n${esc(amount(x, measure))}"></i><span class="num soft">${timed ? dur(x.minutes) : num(size(x))}</span>`).join('')
    || `<span class="soft wide">${m(ui.sinceStart ? 'noMatch' : 'nothing')}</span>`;
}

/** One book, one game, one sport: everything since the start. */
function subject(r) {
  const { activity_id: id, subject: s, trend } = data.stats, a = ACT(id), long = new Intl.DateTimeFormat(LANG, { timeZone: 'UTC', dateStyle: 'long' });
  return `${header(r)}${ui.edit === 'new' ? form(ui.draft) : ''}<p class="back daygroup"><a href="#/activity/${id}">← ${esc(a.name)}</a></p><h2 class="title">${esc(s.name)}</h2>
    <div class="figures">${isCounted(a.measure) ? '' : `<div><b class="num">${s.minutes ? dur(s.minutes) : '—'}</b>${m('total')}${s.sessions_without_duration ? ` <span class="soft small">(${m('untimedCount', { n: s.sessions_without_duration })})</span>` : ''}</div>`}
      <div><b class="num">${num(a.measure === 'days' ? s.days : s.sessions)}</b>${countWord(a.measure === 'days' ? s.days : s.sessions, a.measure)}${s.first_day ? `<br><span class="soft small">${long.formatRange(toDate(s.first_day), toDate(s.last_day))}</span>` : ''}</div>
      <div><b>${cap(ago(s.last_day ? daysBetween(s.last_day, state.today) : null))}</b>${m(isCounted(a.measure) ? 'lastTime' : 'lastSession')}</div></div>
    <section><h2>${m(isCounted(a.measure) ? 'howOften' : 'timeSpent')}</h2>${bars(trendBars(trend, 'month', a.measure), 150, { c: color(a.color) })}</section>
    ${calendar({}, { sessions: (e) => e.activity_id === id && e.subject === s.name, food: false })}`;
}

function activity(r) {
  const d = data.stats, s = d.stats, u = s.usual_pace_at_this_stage, c = color(s.color);
  const { measure } = s, times = isCounted(measure), whole = s.usual_pace_whole_period, main = measure === 'days' ? 'days' : 'sessions';
  const ref = d.period === 'year' ? 0 : whole && quantity(whole, measure); // a year is drawn by month
  const usual = (v) => u ? `<br><span class="soft small">${m(d.current ? 'usualStage' : 'usual', { v })}</span>` : '';
  const year = d.through.slice(0, 4);
  return `${header(r)}${period(d)}
    <div class="figures"><div><b class="num">${num(s[main])}</b>${countWord(s[main], measure)}${usual(u && num(u[main]))}</div>
      ${times ? '' : `<div><b class="num">${dur(s.minutes)}</b>${m('total')}${s.sessions_without_duration ? ` <span class="soft small">(${m('untimedCount', { n: s.sessions_without_duration })})</span>` : ''}${usual(u && dur(u.minutes))}</div>`}
      <div><b>${cap(ago(s.days_since_last_session))}</b>${m(times ? 'lastTime' : 'lastSession')}</div></div>
    <section><div class="titlebar"><h2>${m(times ? 'howOften' : 'timeSpent')}</h2>${ref ? `<span class="soft small">┄ ${m('usual', { v: inUnit(ref, measure) })}</span>` : ''}</div>${bars(trendBars(s.trend, d.period, measure), 150, { c, ref })}</section>
    ${ACT(r.id).subjects.length || d.subjects.length ? `<section><div class="titlebar"><h2>${m('bySubject')}</h2><div class="seg">${[false, true].map((x) => `<button data-act="scope" data-k="${x ? 1 : ''}" aria-pressed="${ui.sinceStart === x}">${m(x ? 'sinceStart' : 'inPeriod')}</button>`).join('')}</div></div>
      ${ui.sinceStart ? `<input type="search" class="search" placeholder="${m('search')}" aria-label="${m('search')}">` : ''}<div class="split" data-s="${c}">${split(ui.sinceStart ? ACT(r.id).subjects : d.subjects, measure)}</div></section>` : ''}
    <section><h2>${year}</h2>${heat(year, c, timeLevel(r.id))}</section>${calendar(d, { sessions: (e) => e.activity_id === r.id, food: false })}`;
}

function meals(r) {
  const d = data.stats, a = mealAverage({ ...d, meals: d.stats }), year = d.through.slice(0, 4), c = '--c:color-mix(in oklab, var(--meal) 52%, var(--paper))';
  const chart = d.months
    ? bars(d.months.map((x) => ({ v: x.average || 0, t: monthLetter(x.from), tip: `${monthName(x.from)}\n${x.average == null ? m('noAverage') : `${kcalAvg(x.average)} ${m('perDay')}\n${m('countedDays', { n: x.counted_days })}`}` })), 170, { c: '--c:var(--meal)' })
    : `${bars(calorieBars(d.days), 170, { c, line: d.days.map((x) => x.rolling) })}<div class="keys"><span>━ ${m('line7')}</span><span>${m('countedHint')}</span></div>`;
  return `${header(r)}${period(d)}
    <div class="figures"><div><b class="num">${a.v == null ? '—' : kcalAvg(a.v)}</b>${a.v == null ? m('noAverage') : `${m('perDay')}, ${a.name}`}<br><span class="soft small">${m('countedDays', { n: a.n })}</span></div>
      ${d.stats.usual_average == null ? '' : `<div><b class="num">${kcalAvg(d.stats.usual_average)}</b>${byPeriod('before', d.period)}</div>`}</div>
    <section><h2>${m(d.months ? 'caloriesByMonth' : 'caloriesByDay')}</h2>${chart}</section>
    ${d.stats.meals && d.tags.some((x) => x.meals) ? `<section><h2>${m('byTag')}</h2><div class="split">${d.tags.map((x) => `<span>${esc(x.name)}</span><i data-s="${tagColor(x.name)};width:${x.meals / d.stats.meals * 100}%" data-tip="${esc(x.name)}\n${m('mealCount', { n: x.meals })} / ${num(d.stats.meals)}"></i><span class="num soft">${Math.round(x.meals / d.stats.meals * 100)} %</span>`).join('')}</div></section>` : ''}
    <section><h2>${year}</h2>${heat(year, '--c:var(--meal)', mealLevel)}</section>${calendar(d, { sessions: () => false })}`;
}

/** How the owner slept: length, times, quality. */
function sleep(r) {
  const d = data.stats, s = d.stats, year = d.through.slice(0, 4), rated = s.good_nights + s.average_nights + s.bad_nights;
  const chart = d.months
    ? bars(d.months.map((x) => ({ v: x.average_minutes || 0, t: monthLetter(x.from), tip: `${monthName(x.from)}\n${x.average_minutes == null ? m('nightCount', { n: x.nights }) : `${dur(x.average_minutes)} ${m('asleep')}`}${qualities(x) ? '\n' + qualities(x) : ''}` })), 170, { c: '--c:var(--night)', ref: s.average_minutes })
    : `${bars(nightBars(d.days), 170, { c: '--c:var(--night)', ref: s.average_minutes })}${nightKeys()}`;
  const row = ([c, , name], n) => `<span>${m(name)}</span><i data-s="--c:var(${c});width:${n / rated * 100}%"></i><span class="num soft">${num(n)} · ${Math.round(n / rated * 100)} %</span>`;
  return `${header(r)}${period(d)}
    <div class="figures"><div><b class="num">${s.average_minutes == null ? '—' : dur(s.average_minutes)}</b>${m('asleep')}${s.usual_average_minutes == null ? '' : `<br><span class="soft small">${m('usual', { v: dur(s.usual_average_minutes) })}</span>`}</div>
      ${s.average_bedtime ? `<div><b class="num">${s.average_bedtime}</b>${m('toBed')}</div>` : ''}${s.average_wake_time ? `<div><b class="num">${s.average_wake_time}</b>${m('upAt')}</div>` : ''}
      <div><b class="num">${num(s.nights)}</b>${m('nightWord', { n: s.nights })}</div></div>
    <section><div class="titlebar"><h2>${m(d.months ? 'sleepByMonth' : 'sleepByDay')}</h2>${s.average_minutes == null ? '' : `<span class="soft small">┄ ${m('averageLine', { v: dur(s.average_minutes) })}</span>`}</div>${chart}</section>
    ${rated ? `<section><h2>${m('qualityTitle')}</h2><div class="split">${row(QUALITY.good, s.good_nights)}${row(QUALITY.average, s.average_nights)}${row(QUALITY.bad, s.bad_nights)}</div></section>` : ''}
    <section><h2>${year}</h2>${heat(year, '--c:var(--night)', nightLevel, nightKeys())}</section>${calendar(d, { sessions: () => false, food: false, nights: true })}`;
}

/** "5 books", "1 book": the owner gives the plural, the last letter goes for one. */
const counted = (n, plural) => `${num(n)} ${esc((LANG === 'fr' ? n < 2 : n === 1) ? plural.replace(/[sx]$/, '') : plural)}`;

/** A year: what was eaten, the books, films and games, then the time given to the rest. */
function review(r) {
  const { review: x, previous_year_at_the_same_date: old, ...s } = data.review, y = +s.from.slice(0, 4) - 1;
  const head = `${header(r)}${period(s, false)}`;
  if (!x.logged_days) return `${head}<p class="empty soft">${m('nothing')}</p>`;
  const before = (v) => v ? `<span class="soft small">${m('lastYear', { y, v })}</span>` : '';
  const oldActivity = (a) => old?.activities.find((o) => o.activity_id === a.activity_id);
  const link_ = (view, id, text) => `<a href="${link({ view, id, p: view === 'activity' ? 'year' : 'week', at: view === 'activity' ? s.to : '' })}">${esc(text)}</a>`;
  const months = (values, show) => bars(values.map((v, i) => { const d = `${s.from.slice(0, 4)}-${String(i + 1).padStart(2, '0')}-01`; return { v, t: monthLetter(d), tip: `${monthName(d)}\n${show(v)}` }; }), 44, { c: '', ticks: false });

  const tags = x.tags.filter((t) => t.meals), names = (whole) => tags.filter((t) => t.counts_whole_days === whole).map((t) => t.name).join(', ');
  const eaten = tags.map((t) => `<div class="fact" data-s="${tagColor(t.name)}"><h3>${esc(t.name)}</h3><b class="num">${m('dayCount', { n: t.counted_days })}</b>${before(old?.tags.find((o) => o.name === t.name)?.counted_days)}${months(t.counted_days_by_month, (n) => m('dayCount', { n }))}</div>`);
  if (x.average_estimated_calories_per_day != null) eaten.push(`<div class="fact" data-s="--c:var(--meal)"><h3>${m('caloriesWord')}</h3><b class="num">${kcalAvg(x.average_estimated_calories_per_day)}</b><span class="soft small">${m('perDay')}</span>${months(x.average_calories_by_month.map((v) => v || 0), (v) => v ? `${kcalAvg(v)} ${m('perDay')}` : m('noAverage'))}</div>`);

  const z = x.sleep, oldSleep = old?.sleep, slept = [];
  const nights = (q, n, was, byMonth) => slept.push(`<div class="fact" data-s="--c:var(${QUALITY[q][0]})"><h3>${m(QUALITY[q][2])}</h3><b class="num">${num(n)}</b>${before(was)}${months(byMonth, (v) => m('nightCount', { n: v }))}</div>`);
  if (z.average_minutes != null) slept.push(`<div class="fact" data-s="--c:var(--night)"><h3>${m('sleepLength')}</h3><b class="num">${dur(z.average_minutes)}</b>${before(oldSleep?.average_minutes && dur(oldSleep.average_minutes))}${months(z.average_minutes_by_month.map((v) => v || 0), (v) => v ? `${dur(v)} ${m('asleep')}` : m('nothing'))}</div>`);
  if (z.average_bedtime || z.average_wake_time) slept.push(`<div class="fact"><h3>${m('sleepTimes')}</h3><b class="num">${nightHours({ bedtime: z.average_bedtime, wake_time: z.average_wake_time })}</b>${before(oldSleep && nightHours({ bedtime: oldSleep.average_bedtime, wake_time: oldSleep.average_wake_time }))}</div>`);
  if (z.good_nights + z.average_nights + z.bad_nights) { nights('good', z.good_nights, oldSleep?.good_nights, z.good_nights_by_month); nights('bad', z.bad_nights, oldSleep?.bad_nights, z.bad_nights_by_month); }

  const titled = x.activities.filter((a) => a.counts && a.different_titles), others = x.activities.filter((a) => !titled.includes(a)), shown = 6;
  const shelf = (a) => { const o = oldActivity(a), rest = a.different_titles - Math.min(shown, a.titles.length);
    return `<div class="shelf" data-s="${color(a.color)}"><b class="num"><span class="dot"></span>${counted(a.different_titles, a.counts)}</b><p>${[a.minutes && dur(a.minutes), before(o && [o.different_titles && counted(o.different_titles, a.counts), o.minutes && dur(o.minutes)].filter(Boolean).join(', '))].filter(Boolean).join(' · ')}</p>
      <ul>${a.titles.slice(0, shown).map((t) => `<li><span>${link_('subject', t.id, t.name)}</span><span class="soft num">${t.minutes ? dur(t.minutes) : m('untimed')}</span></li>`).join('')}${rest > 0 ? `<li>${link_('activity', a.activity_id, m('others', { n: rest }))}</li>` : ''}</ul></div>`; };
  const practice = (a) => `<div class="over" data-s="${color(a.color)}"><span class="name"><span class="dot"></span>${link_('activity', a.activity_id, a.name)}</span>
      <span><span class="big num">${sessionsTimeFirst(a)}</span>${oldActivity(a) && quantity(oldActivity(a), a.measure) ? ' · ' + before(isCounted(a.measure) ? num(quantity(oldActivity(a), a.measure)) : dur(oldActivity(a).minutes)) : ''}${a.titles.length > 1 ? `<br><span class="soft small">${a.titles.toSorted((p, q) => quantity(q, a.measure) - quantity(p, a.measure)).slice(0, 4).map((t) => `${esc(t.name)} ${isCounted(a.measure) ? num(quantity(t, a.measure)) : t.minutes ? dur(t.minutes) : ''}`.trim()).join(', ')}</span>` : ''}</span>
      <span>${isCounted(a.measure) || a.minutes ? months(a[{ times: 'sessions_by_month', days: 'days_by_month' }[a.measure] ?? 'minutes_by_month'], (n) => inUnit(n, a.measure)) : ''}</span></div>`;

  return `${head}${old ? `<p class="soft small">${m(s.current ? 'comparedStage' : 'compared', { y })}</p>` : ''}
    ${eaten.length ? `<section><h2>${m('meals')}</h2><div class="facts">${eaten.join('')}</div>
      <p class="soft small keys">${[names(true) && m('wholeHint', { v: esc(names(true)), n: x.days_with_two_meals_or_more }), names(false) && m('someHint', { v: esc(names(false)) })].filter(Boolean).join(' ')}</p></section>` : ''}
    ${slept.length ? `<section><h2>${m('sleep')}</h2><div class="facts">${slept.join('')}</div></section>` : ''}
    ${titled.length ? `<section><h2>${esc(cap(titled.map((a) => a.counts).join(', ')))}</h2><div class="shelves">${titled.map(shelf).join('')}</div></section>` : ''}
    ${others.length ? `<section><h2>${m('activities')}</h2>${others.map(practice).join('')}</section>` : ''}`;
}

const swatches = (where, x) => `<div class="swatches">${Array.from({ length: 8 }, (_, i) => `<button data-act="color" data-k="${where}" data-id="${x.id}" data-n="${i}" data-s="${color(i)}" aria-pressed="${x.color === i}" aria-label="${m('color', { n: i + 1 })}"></button>`).join('')}</div>`;

function settings() {
  const command = ui.token && `claude mcp add --transport http --scope user journal ${state.mcp_url} \\\n  --header "Authorization: Bearer ${ui.token}"`;
  return `<div class="settings"><p class="back"><a href="#/">← ${m('back')}</a></p><h1>${m('settings')}</h1>
    <section><h2>${m('activities')}</h2>${state.activities.map((a) => `<details data-key="activity${a.id}" ${ui.open.has('activity' + a.id) ? 'open' : ''}><summary data-s="${color(a.color)}"><span class="dot"></span>${esc(a.name)}${a.archived ? `&nbsp;<span class="soft small">(${m('archived')})</span>` : ''}</summary><div class="body">
        <input aria-label="${m('activities')}" maxlength="80" value="${esc(a.name)}" data-save="activity" data-id="${a.id}">
        <label>${m('counts')}<input maxlength="80" value="${esc(a.counts)}" data-save="counts" data-id="${a.id}"></label>
        <label>${m('measure')}<select data-save="measure" data-id="${a.id}">${[['time', 'byTime'], ['times', 'byTimes'], ['days', 'byDays']].map(([k, name]) => `<option value="${k}" ${a.measure === k ? 'selected' : ''}>${m(name)}</option>`).join('')}</select></label>
        ${swatches('activities', a)}
        <div><p>${m('subjects')}</p><p class="soft small">${m('subjectsHint')}</p>${a.subjects.map((x) => `<div class="subject"><input aria-label="${esc(x.name)}" maxlength="80" value="${esc(x.name)}" data-save="subject" data-id="${x.id}">${x.sessions ? `<span class="soft small">${isCounted(a.measure) ? amount(x, a.measure) : m('sessions', { n: x.sessions })}</span>` : `<button class="plain small danger" data-act="dropSubject" data-id="${x.id}">${m('delete')}</button>`}</div>`).join('')}
          <form class="subject" data-form="subject" data-id="${a.id}"><input name="name" maxlength="80" required placeholder="${m('newKind')}" aria-label="${m('newKind')}"><button class="plain small">${m('add')}</button></form></div>
        <div class="row"><button class="plain" data-act="archive" data-id="${a.id}" data-k="${a.archived ? '' : '1'}">${m(a.archived ? 'unarchive' : 'archive')}</button>${a.entries ? '' : `<button class="plain danger" data-act="drop" data-id="${a.id}">${m('delete')}</button>`}</div></div></details>`).join('')}
      <form class="add" data-form="activity"><input name="name" maxlength="80" required placeholder="${m('newActivity')}" aria-label="${m('newActivity')}"><button class="plain">${m('add')}</button></form></section>
    <section><h2>${m('tags')}</h2><p class="soft small hint">${m('tagsHint')}</p>${state.tags.map((t) => `<details data-key="tag${t.id}" ${ui.open.has('tag' + t.id) ? 'open' : ''}><summary data-s="${color(t.color)}"><span class="dot"></span>${esc(t.name)}&nbsp;<span class="soft small">${m('mealCount', { n: t.meals })}</span></summary><div class="body"><input aria-label="${esc(t.name)}" maxlength="80" value="${esc(t.name)}" data-save="tag" data-id="${t.id}">
        <textarea rows="2" maxlength="1000" placeholder="${m('meaning')}" aria-label="${esc(t.name)}, ${m('meaning')}" data-save="meaning" data-id="${t.id}">${esc(t.meaning)}</textarea>
        <label>${m('tagCounts')}<select data-save="whole_days" data-id="${t.id}"><option value="1" ${t.whole_days ? 'selected' : ''}>${m('tagWhole')}</option><option value="" ${t.whole_days ? '' : 'selected'}>${m('tagSome')}</option></select></label>
        ${swatches('tags', t)}
        <div class="row"><button class="plain danger" data-act="dropTag" data-id="${t.id}" data-n="${t.meals}">${m('delete')}</button></div></div></details>`).join('')}
      <form class="add" data-form="tag"><input name="name" maxlength="80" required placeholder="${m('newTag')}" aria-label="${m('newTag')}"><button class="plain">${m('add')}</button></form></section>
    <section><h2>${m('agent')}</h2><p class="soft">${m('agentHint')}</p>
      ${ui.token ? `<p class="daygroup">${m('tokenOnce')}</p><pre>${esc(command)}</pre>` : `<p class="daygroup">${state.token_created ? m('tokenSince', { d: fmt(state.token_created, { dateStyle: 'long' }) }) : m('tokenNone')}</p>`}
      <div class="row daygroup"><button class="plain" data-act="token">${m(state.token_created ? 'tokenReplace' : 'tokenCreate')}</button>${state.token_created ? `<button class="plain danger" data-act="revoke">${m('tokenRevoke')}</button>` : ''}</div></section>
    <section><h2>${m('trash')}</h2><p class="soft small">${m('trashHint')}</p>${data.trash.map((e) => entry(e, true)).join('') || `<p class="soft">${m('trashEmpty')}</p>`}</section>
    <section><h2>${m('password')}</h2><p class="soft small">${m('changePasswordHint')}</p><form class="stack-form" data-form="password"><input name="username" value="journal" autocomplete="username" hidden>
      <label>${m('currentPassword')}<input type="password" name="current" required autocomplete="current-password"></label><label>${m('newPassword')}<input type="password" name="new" required minlength="15" maxlength="1024" autocomplete="new-password"></label><button class="plain">${m('changePassword')}</button></form></section>
    <section><h2>${m('data')}</h2><div class="row"><a class="plain" href="/api/export" download>${m('export')}</a><button class="plain push" data-act="logout">${m('logout')}</button></div><p class="soft small daygroup">giga-simple-habit-tracker ${esc(state.version)}</p></section></div>`;
}

// ---------------------------------------------------------------------------
// Actions

/** The calendar follows the period until a day or a month is chosen in it. */
const showPeriod = () => { ui.picked = ui.month = null; };
const showDay = (d) => { ui.picked = d; ui.month = startOfMonth(d); };
const closeForm = () => { ui.edit = ui.draft = null; };
const clone = (e) => ({ ...e, calories: e.estimated_calories });

const ACTIONS = {
  new() {
    const r = route(), first = state.activities.find((a) => !a.archived), of = data.stats?.subject;
    const a = r.view === 'activity' ? ACT(r.id) : of ? ACT(data.stats.activity_id) : first;
    const base = { day: ui.picked || state.today, slot: 'lunch' };
    openForm(r.view === 'sleep' ? { ...base, kind: 'night' } : r.view === 'meals' || !a ? { ...base, kind: 'meal' } : { ...base, kind: 'session', activity_id: a.id, subject: of?.name }, 'new');
  },
  edit: (d) => openForm(clone(data.entries.find((e) => e.id === +d.id)), +d.id),
  cancel() { closeForm(); render(); },
  async delete(d) {
    await api('DELETE', '/api/entries/' + d.id);
    closeForm();
    say(m('deleted'), `<button data-act="restore" data-id="${d.id}">${m('undo')}</button>`);
    await load();
  },
  async restore(d) { await api('POST', `/api/entries/${d.id}/restore`); await load(); },
  shift(d) { showPeriod(); go({ at: d.d }); },
  scope(d) { ui.sinceStart = !!d.k; render(); },
  period(d) { showPeriod(); go({ p: d.k }); },
  async pick(d) { showDay(d.d); closeForm(); await load(); },
  async month(d) { ui.month = d.d; ui.picked = null; closeForm(); await load(); },
  async color(d) { await api('PATCH', `/api/${d.k}/${d.id}`, { color: +d.n }); await load(); },
  async archive(d) { await api('PATCH', '/api/activities/' + d.id, { archived: !!d.k }); await load(); },
  async drop(d) { await api('DELETE', '/api/activities/' + d.id); await load(); },
  async dropSubject(d) { await api('DELETE', '/api/subjects/' + d.id); await load(); },
  async dropTag(d) { if (+d.n && !confirm(m('dropTag', { n: +d.n }))) return; await api('DELETE', '/api/tags/' + d.id); await load(); },
  async token() { ui.token = (await api('POST', '/api/token')).token; await load(); },
  async revoke() { await api('DELETE', '/api/token'); ui.token = null; await load(); },
  async logout() { await api('POST', '/api/logout'); location.assign('/login'); },
};
const FORMS = {
  async entry(f) {
    readForm(f);
    const d = ui.draft, s = d.kind === 'session';
    const body = { kind: d.kind, day: d.day, time: d.time || '', note: d.note || '', ...(d.kind === 'night' ? { bedtime: d.bedtime || '', wake_time: d.wake_time || '', quality: d.quality || '' } : s ? { activity_id: d.activity_id, subject: d.subject || '', minutes: d.minutes ?? null }
      : { slot: d.slot || 'lunch', menu: d.menu || '', calories: d.calories ?? null, breakdown: d.breakdown || '', tags: d.tags || [] }) };
    await api(d.id ? 'PUT' : 'POST', '/api/entries' + (d.id ? '/' + d.id : ''), body);
    closeForm();
    showDay(d.day);
    await load();
  },
  async activity(f) { await api('POST', '/api/activities', { name: f.elements.name.value }); await load(); },
  async subject(f) { await api('POST', '/api/subjects', { activity_id: +f.dataset.id, name: f.elements.name.value }); await load(); },
  async tag(f) { ui.open.add('tag' + (await api('POST', '/api/tags', { name: f.elements.name.value })).id); await load(); },
  async password(f) { await api('POST', '/api/password', { current: f.elements.current.value, new: f.elements.new.value }); location.assign('/login'); },
};
/** A field of the settings, saved as soon as it changes. */
function saveField(field, id, value) {
  const [where, key] = { activity: ['activities', 'name'], counts: ['activities', 'counts'], subject: ['subjects', 'name'], tag: ['tags', 'name'], meaning: ['tags', 'meaning'], whole_days: ['tags', 'whole_days'], measure: ['activities', 'measure'] }[field];
  return api('PATCH', `/api/${where}/${id}`, { [key]: key === 'whole_days' ? !!value : value });
}
/** Runs an action once at a time: a double click must not add an entry twice. */
let busy = false;
async function perform(fn, ...args) {
  if (busy) return;
  busy = true;
  notice.hidden = true;
  try { await fn(...args); } catch (e) { fail(e); } finally { busy = false; }
}

document.addEventListener('click', (e) => {
  const b = e.target.closest('[data-act]');
  if (b) perform(ACTIONS[b.dataset.act], b.dataset);
});
document.addEventListener('submit', (e) => { e.preventDefault(); perform(FORMS[e.target.dataset.form], e.target); });
document.addEventListener('change', (e) => {
  const t = e.target;
  if (t.name === 'type') { readForm(t.form); openForm(ui.draft, ui.edit); }
  if (t.dataset.save) perform(async () => { try { await saveField(t.dataset.save, t.dataset.id, t.value); } finally { await load(); } });
});
document.addEventListener('toggle', (e) => { const key = e.target.dataset?.key; if (key) e.target.open ? ui.open.add(key) : ui.open.delete(key); }, true);
window.addEventListener('hashchange', () => {
  if (route().view !== 'settings') ui.token = null;
  if (route().view + route().id !== shownPage) showPeriod();
  closeForm(); load();
});
// The agent writes while the app is in the background: reload when it comes back.
document.addEventListener('visibilitychange', () => { if (!document.hidden && !ui.edit && !ui.token) load(); });

function showTip(e) {
  const t = e.target.closest?.('[data-tip]');
  if (!t) { tip.hidden = true; return; }
  tip.textContent = t.dataset.tip; tip.hidden = false;
  const r = t.getBoundingClientRect(), w = tip.offsetWidth, h = tip.offsetHeight;
  tip.style.left = Math.max(6, Math.min(innerWidth - w - 6, r.left + Math.min(r.width, 200) / 2 - w / 2)) + scrollX + 'px';
  tip.style.top = (r.top > h + 10 ? r.top - h - 6 : r.bottom + 6) + scrollY + 'px';
}
// ---------------------------------------------------------------------------
// Search in what is already there, to reuse a title instead of writing it another way

const fold = (s) => s.normalize('NFD').replace(/\p{Mn}/gu, '').toLowerCase().trim();
/** Same rule as the server: each word typed is somewhere in the name. */
function search(list, text) {
  const words = fold(text).split(/\s+/).filter(Boolean);
  return list.filter((x) => { const name = fold(x.name); return words.every((w) => name.includes(w)); });
}
const combo = () => ({ input: document.getElementById('subject'), list: document.getElementById('options') });
function closeOptions() {
  const { input, list } = combo();
  if (!list) return;
  list.hidden = true;
  input.setAttribute('aria-expanded', 'false');
  input.removeAttribute('aria-activedescendant');
}
function openOptions() {
  const { input, list } = combo(), text = input.value.trim(), a = ACT(+input.form.elements.type.value), all = a?.subjects || [];
  const known = all.some((x) => fold(x.name) === fold(text)), found = known ? [] : search(all, text).slice(0, 8);
  list.innerHTML = found.map((x, i) => `<li role="option" id="option-${i}" aria-selected="false" data-v="${esc(x.name)}"><span>${esc(x.name)}</span><span class="soft small num">${x.sessions ? esc(amount(x, a.measure)) : ''}</span></li>`).join('')
    + (text && !known ? `<li class="soft small">${esc(m('newSubject', { v: text }))}</li>` : '');
  list.hidden = !list.innerHTML;
  input.setAttribute('aria-expanded', String(!list.hidden));
  input.removeAttribute('aria-activedescendant');
}
function choose(option) { combo().input.value = option.dataset.v; closeOptions(); }
document.addEventListener('input', (e) => {
  if (e.target.id === 'subject') openOptions();
  if (e.target.matches('.search')) { const box = app.querySelector('.split'); const a = ACT(route().id); box.innerHTML = split(search(a.subjects, e.target.value), a.measure); paint(box); }
});
document.addEventListener('focusin', (e) => { if (e.target.id === 'subject') openOptions(); });
document.addEventListener('focusout', (e) => { if (e.target.id === 'subject') closeOptions(); });
document.addEventListener('pointerdown', (e) => { const o = e.target.closest('#options [role=option]'); if (e.target.closest('#options')) e.preventDefault(); if (o) choose(o); });
document.addEventListener('keydown', (e) => {
  if (e.target.id !== 'subject') return;
  const { input, list } = combo(), options = [...list.querySelectorAll('[role=option]')], at = options.findIndex((o) => o.ariaSelected === 'true');
  if (e.key === 'Escape') closeOptions();
  else if (e.key === 'Enter' && at >= 0 && !list.hidden) { e.preventDefault(); choose(options[at]); }
  else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    if (list.hidden) { openOptions(); return; }
    const next = options[(at + (e.key === 'ArrowDown' ? 1 : at < 0 ? 0 : -1) + options.length) % options.length];
    for (const o of options) o.ariaSelected = String(o === next);
    if (next) input.setAttribute('aria-activedescendant', next.id);
  }
});

document.addEventListener('mouseover', showTip);
document.addEventListener('focusin', showTip);

load();
