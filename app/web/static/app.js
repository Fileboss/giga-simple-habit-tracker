// The web app: reads the JSON API, draws, and sends corrections. Statistics are computed by the
// server; nothing here decides what counts.

const MESSAGES = JSON.parse(document.getElementById('messages').textContent);
const CSRF = document.querySelector('meta[name=csrf]').content;
const LANG = document.documentElement.lang;
const app = document.getElementById('app'), tip = document.getElementById('tip'), notice = document.getElementById('notice');
const SLOTS = ['breakfast', 'lunch', 'dinner', 'snack'];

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
const ui = { edit: null, draft: null, picked: null, window: 0, token: null, open: new Set() };

function route() {
  const [path, query] = location.hash.replace(/^#\/?/, '').split('?');
  const [view, id] = path.split('/'), q = new URLSearchParams(query);
  return { view: view || 'overview', id: +id || 0, p: q.get('p') || 'week', at: q.get('at') || '' };
}
function link(changes) {
  const r = { ...route(), ...changes }, q = new URLSearchParams();
  if (r.p !== 'week') q.set('p', r.p);
  if (r.at && r.at < state.today) q.set('at', r.at);
  return '#/' + (r.view === 'overview' ? '' : r.view) + (r.view === 'activity' ? '/' + r.id : '') + (q.size ? '?' + q : '');
}
const go = (changes) => { location.hash = link(changes); };

/** Days of entries shown before "show more". */
const firstWindow = (r) => r.view === 'activity' ? 366 : 7;

let loading = 0;
async function load() {
  const turn = ++loading, r = route();
  try {
    const s = await get('/api/state');
    const at = r.at && r.at < s.today ? r.at : s.today, range = { period: r.p, at };
    const year = { from: at.slice(0, 4) + '-01-01', to: at.slice(0, 4) + '-12-31' };
    const list = (d, extra) => { const from = addDays(d.through, 1 - (ui.window || firstWindow(r))); return get('/api/entries', { from: from > d.from ? from : d.from, to: d.to, ...extra }); };
    const next = {};
    if (r.view === 'settings') next.trash = await get('/api/entries', { trash: 1 });
    else if (r.view === 'calendar') {
      const day = ui.picked && ui.picked.slice(0, 7) === at.slice(0, 7) ? ui.picked : at;
      ui.picked = day;
      [next.stats, next.days, next.entries] = await Promise.all([get('/api/stats', { period: 'month', at }), get('/api/days', year), get('/api/entries', { from: day, to: day })]);
    } else {
      const activity = r.view === 'activity', meals = r.view === 'meals';
      const path = activity ? '/api/stats/activities/' + r.id : meals ? '/api/stats/meals' : '/api/stats';
      [next.stats, next.days] = await Promise.all([get(path, range), activity || meals ? get('/api/days', year) : null]);
      next.entries = await list(next.stats, activity ? { activity: r.id } : meals ? { kind: 'meal' } : {});
      if (ui.picked) next.picked = await get('/api/entries', { from: ui.picked, to: ui.picked });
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

const VIEWS = { overview, activity, meals, calendar, settings };

function render() {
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
const ACT = (id) => state.activities.find((a) => a.id === id);
const GEAR = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h9M17 7h3M4 17h3M11 17h9"/><circle cx="15" cy="7" r="2"/><circle cx="9" cy="17" r="2"/></svg>';

function header(r) {
  const tab = (view, name, id) => `<a href="${link({ view, id })}" ${r.view === view && r.id === (id || 0) ? 'aria-current="page"' : ''}>${esc(name)}</a>`;
  return `<div class="head"><h1>${esc(document.title)}</h1><div class="right"><a class="icon" href="#/settings" aria-label="${m('settings')}">${GEAR}</a><button class="main" data-act="new">${m('add')}</button></div></div>
    <nav class="chips">${tab('overview', m('overview'))}${state.activities.filter((a) => !a.archived || (r.view === 'activity' && r.id === a.id)).map((a) => tab('activity', a.name, a.id)).join('')}${tab('meals', m('meals'))}${tab('calendar', m('calendar'))}</nav>`;
}
function period(s, choose = true) {
  const name = s.period === 'year' ? s.from.slice(0, 4) : s.period === 'month' ? monthName(s.from) : s.current ? m('thisWeek')
    : cap(new Intl.DateTimeFormat(LANG, { timeZone: 'UTC', day: 'numeric', month: 'long', year: 'numeric' }).formatRange(toDate(s.from), toDate(s.to)));
  return `<div class="period"><div class="nav"><button data-act="shift" data-d="${addDays(s.from, -1)}" data-n="-1" aria-label="${m('previous')}">‹</button><h2>${name}</h2><button data-act="shift" data-d="${addDays(s.to, 1)}" data-n="1" aria-label="${m('next')}" ${s.current ? 'disabled' : ''}>›</button></div>
    ${choose ? `<div class="seg">${['week', 'month', 'year'].map((p) => `<button data-act="period" data-k="${p}" aria-pressed="${s.period === p}">${m(p)}</button>`).join('')}</div>` : ''}</div>${ui.edit === 'new' ? form(ui.draft) : ''}`;
}

/** Bars from the same baseline. Items: { v, dim, tip, t (label under the bar) }. */
function bars(items, height, { c, ref, line, ticks = true }) {
  const max = Math.max(1, ref || 0, ...items.map((i) => i.v), ...(line || []).filter((v) => v != null)) * 1.08;
  // The line stops where there is no average, and starts again after.
  const runs = [[]];
  (line || []).forEach((v, i) => v == null ? runs.push([]) : runs.at(-1).push(`${i + .5},${100 - v / max * 100}`));
  const lines = runs.filter((p) => p.length > 1).map((p) => `<polyline points="${p.join(' ')}"/>`).join('');
  return `<div class="plot" data-s="height:${height}px;${c}">${items.map((i) => `<span class="col ${i.dim ? 'dim' : ''}" data-tip="${esc(i.tip)}"><i data-s="height:${i.v / max * 100}%"></i></span>`).join('')}
    ${ref ? `<div class="ref" data-s="bottom:${ref / max * 100}%"></div>` : ''}${lines ? `<svg viewBox="0 0 ${items.length} 100" preserveAspectRatio="none" aria-hidden="true">${lines}</svg>` : ''}</div>
    ${ticks ? `<div class="ticks ${items.length > 12 ? 'many' : ''}" aria-hidden="true">${items.map((i) => `<span>${i.t || ''}</span>`).join('')}</div>` : ''}`;
}
function trendBars(points, p) {
  const step = p === 'week' ? 4 : 1;
  return points.map((t, i) => {
    const name = p === 'week' ? m('weekOf', { d: fmt(t.from, { day: 'numeric', month: 'long' }) }) : monthName(t.from);
    return { v: t.minutes, dim: t.current, t: i % step ? '' : p === 'week' ? shortDay(t.from) : monthLetter(t.from),
      tip: `${name}${t.current ? ', ' + m('inProgress') : ''}\n${m('sessions', { n: t.sessions })}, ${dur(t.minutes)}` };
  });
}
function calorieBars(days) {
  return days.map((d, i) => ({ v: d.calories, dim: !d.counted, t: (days.length - 1 - i) % 7 ? '' : shortDay(d.day),
    tip: `${cap(fmt(d.day, { weekday: 'long', day: 'numeric', month: 'long' }))}\n${d.meals ? `${kcal(d.calories)}, ${m('mealCount', { n: d.meals })}` : m('nothing')}${d.counted || !d.meals ? '' : '\n' + m('dayNotCounted')}` }));
}

/** Year calendar, one square per day, darker with time spent or calories. */
function heat(year, c, level) {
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
    h += `<button data-act="pick" data-d="${d}" class="${cls} ${ui.picked === d ? 'sel' : ''}" data-s="grid-area:${at % 7 + 2}/${Math.floor(at / 7) + 1}" data-tip="${esc(name + '\n' + text)}" aria-label="${esc(name + ', ' + text)}"></button>`;
  }
  return `<div class="heatwrap" data-s="${c}"><div class="heat">${h}</div></div><div class="scale" data-s="${c}">${m('less')} <i></i>${[1, 2, 3, 4].map((l) => `<i class="l${l}"></i>`).join('')} ${m('moreScale')}</div>`;
}
const timeLevel = (id) => (d) => {
  const l = (d?.sessions || []).filter((s) => s.activity_id === id), t = l.reduce((n, s) => n + (s.minutes || 0), 0);
  return { cls: !l.length ? '' : t <= 25 ? 'l1' : t <= 45 ? 'l2' : t <= 75 ? 'l3' : 'l4', text: l.map(sessionText).join('\n') || m('nothing') };
};
const mealLevel = (d) => !d?.meals ? { text: m('nothing') } : {
  cls: !d.counted ? 'hollow' : d.calories < 1500 ? 'l1' : d.calories < 1900 ? 'l2' : d.calories < 2200 ? 'l3' : 'l4',
  text: `${kcal(d.calories)}${d.counted ? '' : '\n' + m('dayNotCounted')}` };
const sessionText = (s) => `${s.subject || ACT(s.activity_id)?.name || ''} ${s.minutes ? dur(s.minutes) : m('untimed')}`;

// ---------------------------------------------------------------------------
// Entries and their form

/** One entry. On its activity's page the day replaces the name of the activity. */
function entry(e, { trash = false, dated = false } = {}) {
  if (ui.edit === e.id) return form(ui.draft);
  const s = e.kind === 'session';
  const sub = [dated ? dayName(e.day) : s ? e.activity : m(e.slot), e.time, e.note, e.breakdown].filter(Boolean).map(esc).join(' · ');
  const body = `<span class="t"><span class="dot"></span>${esc(s ? e.subject || e.activity : e.menu)}</span>
    <span class="v num">${s ? (e.minutes ? dur(e.minutes) : m('untimed')) : e.estimated_calories == null ? m('notEstimated') : kcal(e.estimated_calories)}</span><span class="sub">${sub}</span>`;
  const c = s ? color(ACT(e.activity_id)?.color ?? 0) : '--c:var(--meal)';
  return trash ? `<div class="entry" data-s="${c}">${body}<button class="plain small" data-act="restore" data-id="${e.id}">${m('restore')}</button></div>`
    : `<button class="entry" data-act="edit" data-id="${e.id}" data-s="${c}">${body}</button>`;
}
const day = (d, list) => `<div class="daygroup"><h3>${dayName(d)}</h3>${list.map((e) => entry(e)).join('') || `<p class="soft small">${m('nothing')}</p>`}</div>`;

function entryList(s) {
  const groups = Map.groupBy(data.entries, (e) => e.day), shown = ui.window || firstWindow(route());
  const more = addDays(s.through, 1 - shown) > s.from && s.from <= state.today && addDays(s.through, 1 - shown) > state.first_day;
  const dated = route().view === 'activity';
  return `<section><h2>${m('entries')}</h2>${(dated ? data.entries.map((e) => entry(e, { dated })) : [...groups].map(([d, l]) => day(d, l))).join('') || `<p class="soft">${m('nothingPeriod')}</p>`}
    ${more ? `<div class="row daygroup"><button class="plain" data-act="more">${m('more')}</button></div>` : ''}</section>`;
}
const picked = () => ui.picked && data.picked ? day(ui.picked, data.picked) : '';

function form(e) {
  const s = e.kind === 'session', a = ACT(e.activity_id);
  const field = (label, html, cls = '') => `<label class="${cls}">${label}${html}</label>`;
  return `<form class="edit" data-form="entry">
    ${field(m('type'), `<select name="type">${state.activities.filter((x) => !x.archived || x.id === e.activity_id).map((x) => `<option value="${x.id}" ${s && x.id === e.activity_id ? 'selected' : ''}>${esc(x.name)}</option>`).join('')}<option value="meal" ${s ? '' : 'selected'}>${m('meal')}</option></select>`)}
    ${field(m('date'), `<input type="date" name="day" required max="${state.today}" value="${e.day}">`)}
    ${s ? `${field(m('subject'), `<input name="subject" maxlength="80" list="subjects" autocomplete="off" value="${esc(e.subject)}"><datalist id="subjects">${(a?.subjects || []).map((x) => `<option>${esc(x.name)}</option>`).join('')}</datalist>`)}
      ${field(m('minutes'), `<input name="minutes" type="number" inputmode="numeric" min="1" max="1440" value="${e.minutes ?? ''}">`)}`
    : `${field(m('slot'), `<select name="slot">${SLOTS.map((x) => `<option value="${x}" ${e.slot === x ? 'selected' : ''}>${m(x)}</option>`).join('')}</select>`)}
      ${field(m('calories'), `<input name="calories" type="number" inputmode="numeric" min="0" max="20000" value="${e.calories ?? ''}">`)}
      ${field(m('menu'), `<textarea name="menu" rows="2" maxlength="1000" required>${esc(e.menu)}</textarea>`, 'wide')}
      ${field(m('breakdown'), `<textarea name="breakdown" rows="2" maxlength="2000">${esc(e.breakdown)}</textarea>`, 'wide')}`}
    ${field(m('hour'), `<input type="time" name="time" value="${e.time || ''}">`)}
    ${field(m('note'), `<input name="note" maxlength="1000" value="${esc(e.note)}">`)}
    <div class="wide row"><button class="main">${m('save')}</button><button type="button" class="plain" data-act="cancel">${m('cancel')}</button>${e.id ? `<button type="button" class="plain danger push" data-act="delete" data-id="${e.id}">${m('delete')}</button>` : ''}</div></form>`;
}
/** Reads the open form back into the draft, so that changing the type loses nothing. */
function readForm(f) {
  const v = new FormData(f), d = ui.draft, n = (k) => v.get(k) === '' ? null : +v.get(k);
  for (const k of ['day', 'time', 'note', 'subject', 'slot', 'menu', 'breakdown']) if (v.has(k)) d[k] = v.get(k);
  for (const k of ['minutes', 'calories']) if (v.has(k)) d[k] = n(k);
  if (v.get('type') === 'meal') d.kind = 'meal'; else { d.kind = 'session'; d.activity_id = +v.get('type'); }
}
function openForm(draft, id) {
  ui.edit = id; ui.draft = draft;
  render();
  const f = app.querySelector('form.edit');
  f?.scrollIntoView({ block: 'nearest' });
  f?.querySelector('[name=subject], [name=menu]')?.focus({ preventScroll: true });
}

// ---------------------------------------------------------------------------
// Views

/** "usually 1.3 sessions, 56 min by now". Empty while the journal is too young to compare. */
const usually = (s, current) => s.usual_pace_at_this_stage ? m(current ? 'usualStage' : 'usual', { v: `${m('sessions', { n: s.usual_pace_at_this_stage.sessions })}, ${dur(s.usual_pace_at_this_stage.minutes)}` }) : '';
const sessionsTime = (s) => `${m('sessions', { n: s.sessions })}${s.minutes ? ', ' + dur(s.minutes) : ''}`;

/** The current week is too short for an average: the last seven days stand in for it. */
const mealAverage = (s) => s.period === 'week' && s.current
  ? { v: s.meals.average_last_7_days, n: s.meals.counted_last_7_days, name: m('average7') }
  : { v: s.meals.average_estimated_calories, n: s.meals.counted_days, name: m('averagePeriod') };

function overview(r) {
  const s = data.stats;
  if (!data.entries.length && state.first_day === state.today) return `${header(r)}${ui.edit === 'new' ? form(ui.draft) : ''}<div class="empty"><h2>${m('empty')}</h2><p class="soft">${m('emptyHint')}</p><p><a href="#/settings">${m('settings')}</a></p></div>`;
  const a = mealAverage(s);
  return `${header(r)}${period(s)}<section>
    ${s.activities.map((x) => `<a class="over" href="${link({ view: 'activity', id: x.activity_id })}" data-s="${color(x.color)}">
      <span class="name"><span class="dot"></span>${esc(x.name)}</span>
      <span><span class="big num">${sessionsTime(x)}</span><br><span class="soft small">${usually(x, s.current)}${x.usual_pace_at_this_stage ? '<br>' : ''}${m('last', { t: ago(x.days_since_last_session) })}</span></span>
      <span>${bars(trendBars(x.trend, s.period), 44, { c: color(x.color), ticks: false })}</span></a>`).join('')}
    <a class="over" href="${link({ view: 'meals', id: 0 })}" data-s="--c:var(--meal)"><span class="name"><span class="dot"></span>${m('meals')}</span>
      <span><span class="big num">${a.v == null ? m('noAverage') : `${kcalAvg(a.v)} ${m('perDay')}`}</span><br><span class="soft small">${a.name}, ${m('countedDays', { n: a.n })}</span></span>
      <span>${bars(calorieBars(s.calories), 44, { c: '--c:var(--meal)', ticks: false })}</span></a>
    </section><p class="soft small keys">${byPeriod('trendNote', s.period)}</p>${entryList(s)}`;
}

function activity(r) {
  const d = data.stats, s = d.stats, u = s.usual_pace_at_this_stage, c = color(s.color);
  const ref = d.period === 'year' ? 0 : s.usual_pace_whole_period?.minutes; // a year is drawn by month
  const usual = (v) => u ? `<br><span class="soft small">${m(d.current ? 'usualStage' : 'usual', { v })}</span>` : '';
  const top = Math.max(1, ...d.subjects.map((x) => x.minutes || x.sessions)), timed = d.subjects.some((x) => x.minutes);
  const size = (x) => timed ? x.minutes : x.sessions, year = d.through.slice(0, 4);
  return `${header(r)}${period(d)}
    <div class="kpis"><div><b class="num">${num(s.sessions)}</b>${MESSAGES.sessionWord.split('|')[(LANG === 'fr' ? s.sessions < 2 : s.sessions === 1) ? 0 : 1]}${usual(u && num(u.sessions))}</div>
      <div><b class="num">${dur(s.minutes)}</b>${m('time')}${s.sessions_without_duration ? ` <span class="soft small">(${m('untimedCount', { n: s.sessions_without_duration })})</span>` : ''}${usual(u && dur(u.minutes))}</div>
      <div><b>${cap(ago(s.days_since_last_session))}</b>${m('lastSession')}</div></div>
    <section><div class="titlebar"><h2>${m('timeSpent')}</h2>${ref ? `<span class="soft small">┄ ${m('usual', { v: dur(ref) })}</span>` : ''}</div>${bars(trendBars(s.trend, d.period), 150, { c, ref })}</section>
    ${d.subjects.length ? `<section><h2>${m('bySubject')}</h2><div class="split" data-s="${c}">${d.subjects.map((x) => `<span>${esc(x.name || m('noSubject'))}</span><i data-s="width:${size(x) / top * 100}%" data-tip="${esc(x.name || m('noSubject'))}\n${esc(sessionsTime(x))}"></i><span class="num soft">${timed ? dur(x.minutes) : num(x.sessions)}</span>`).join('')}</div></section>` : ''}
    <section><h2>${year}</h2>${heat(year, c, timeLevel(r.id))}${picked()}</section>${entryList(d)}`;
}

function meals(r) {
  const d = data.stats, a = mealAverage({ ...d, meals: d.stats }), year = d.through.slice(0, 4), c = '--c:color-mix(in oklab, var(--meal) 52%, var(--paper))';
  const chart = d.months
    ? bars(d.months.map((x) => ({ v: x.average || 0, t: monthLetter(x.from), tip: `${monthName(x.from)}\n${x.average == null ? m('noAverage') : `${kcalAvg(x.average)} ${m('perDay')}\n${m('countedDays', { n: x.counted_days })}`}` })), 170, { c: '--c:var(--meal)' })
    : `${bars(calorieBars(d.days), 170, { c, line: d.days.map((x) => x.rolling) })}<div class="keys"><span>━ ${m('line7')}</span><span>${m('countedHint')}</span></div>`;
  return `${header(r)}${period(d)}
    <div class="kpis"><div><b class="num">${a.v == null ? '—' : kcalAvg(a.v)}</b>${a.v == null ? m('noAverage') : `${m('perDay')}, ${a.name}`}<br><span class="soft small">${m('countedDays', { n: a.n })}</span></div>
      ${d.stats.usual_average == null ? '' : `<div><b class="num">${kcalAvg(d.stats.usual_average)}</b>${byPeriod('before', d.period)}</div>`}</div>
    <section><h2>${m(d.months ? 'caloriesByMonth' : 'caloriesByDay')}</h2>${chart}</section>
    <section><h2>${year}</h2>${heat(year, '--c:var(--meal)', mealLevel)}${picked()}</section>${entryList(d)}`;
}

function calendar(r) {
  const s = data.stats, byDay = new Map(data.days.map((d) => [d.day, d])), monday = addDays(state.today, -weekday(state.today));
  let cells = '';
  for (let d = s.from; d <= s.to; d = addDays(d, 1)) {
    const x = byDay.get(d), l = x?.sessions || [], future = d > state.today;
    const text = [...l.map(sessionText), x?.meals ? mealLevel(x).text : ''].filter(Boolean).join('\n') || m('nothing');
    cells += `<button data-act="day" data-d="${d}" class="${d === ui.picked ? 'sel' : ''}" ${d === s.from ? `data-s="grid-column:${weekday(d) + 1}"` : ''} ${future ? 'disabled' : `data-tip="${esc(dayName(d) + '\n' + text)}" aria-label="${esc(dayName(d) + ', ' + text)}"`}>
      <span class="d num">${+d.slice(8)}</span>${l.slice(0, 4).map((e) => `<i data-s="${color(ACT(e.activity_id)?.color ?? 0)};width:${Math.min(100, 18 + (e.minutes || 0) * .82)}%"></i>`).join('')}<span class="k num ${x?.counted ? '' : 'dim'}">${x?.calories ? num(x.calories) : ''}</span></button>`;
  }
  const months = Array.from({ length: 12 }, (_, i) => {
    const from = `${s.from.slice(0, 4)}-${String(i + 1).padStart(2, '0')}`, sums = new Map();
    for (const d of data.days) if (d.day.startsWith(from)) for (const e of d.sessions || []) sums.set(e.activity_id, (sums.get(e.activity_id) || 0) + (e.minutes || 0));
    return { from: from + '-01', sums };
  });
  const seen = state.activities.filter((a) => months.some((x) => x.sums.has(a.id)));
  const max = Math.max(1, ...months.map((x) => [...x.sums.values()].reduce((a, b) => a + b, 0)));
  return `${header(r)}${period(s, false)}
    <div class="legend">${s.activities.map((x) => `<div data-s="${color(x.color)}">${esc(x.name)}<br><span class="num">${sessionsTime(x)}</span><br><span class="soft small">${m('last', { t: ago(x.days_since_last_session) })}</span></div>`).join('')}
      <div data-s="--c:var(--meal)">${m('meals')}<br><span class="num">${s.meals.average_estimated_calories == null ? m('noAverage') : `${kcalAvg(s.meals.average_estimated_calories)} ${m('perDay')}`}</span><br><span class="soft small">${m('countedDays', { n: s.meals.counted_days })}</span></div></div>
    <div class="bgrid"><div class="cal">${Array.from({ length: 7 }, (_, i) => `<span class="dow">${fmt(addDays(monday, i), { weekday: 'short' })}</span>`).join('')}${cells}</div>${day(ui.picked, data.entries)}</div>
    ${seen.length ? `<section><h2>${m('timeByMonth')}</h2><div class="months">${months.map((x) => `<button data-act="shift" data-d="${endOfMonth(x.from)}" data-n="0" aria-pressed="${x.from === s.from}" ${x.from > state.today ? 'disabled' : ''} data-tip="${esc(monthName(x.from) + '\n' + (seen.filter((a) => x.sums.has(a.id)).map((a) => `${a.name} ${dur(x.sums.get(a.id))}`).join('\n') || m('nothing')))}">
      <span class="stack">${seen.filter((a) => x.sums.get(a.id)).map((a) => `<i data-s="${color(a.color)};height:${x.sums.get(a.id) / max * 84}px"></i>`).join('')}</span>${monthLetter(x.from)}</button>`).join('')}</div>
      <div class="keys">${seen.map((a) => `<span data-s="${color(a.color)}"><span class="dot"></span>${esc(a.name)}</span>`).join('')}</div></section>` : ''}`;
}

function settings() {
  const command = ui.token && `claude mcp add --transport http --scope user journal ${state.mcp_url} \\\n  --header "Authorization: Bearer ${ui.token}"`;
  return `<div class="settings"><p class="back"><a href="#/">← ${m('back')}</a></p><h1>${m('settings')}</h1>
    <section><h2>${m('activities')}</h2>${state.activities.map((a) => `<details data-id="${a.id}" ${ui.open.has(a.id) ? 'open' : ''}><summary data-s="${color(a.color)}"><span class="dot"></span>${esc(a.name)}${a.archived ? `&nbsp;<span class="soft small">(${m('archived')})</span>` : ''}</summary><div class="body">
        <input aria-label="${m('activities')}" maxlength="80" value="${esc(a.name)}" data-save="activity" data-id="${a.id}">
        <div class="swatches">${Array.from({ length: 8 }, (_, i) => `<button data-act="color" data-id="${a.id}" data-n="${i}" data-s="${color(i)}" aria-pressed="${a.color === i}" aria-label="${m('color', { n: i + 1 })}"></button>`).join('')}</div>
        ${a.subjects.length ? `<div><p>${m('subjects')}</p><p class="soft small">${m('subjectsHint')}</p>${a.subjects.map((x) => `<div class="subject"><input aria-label="${esc(x.name)}" maxlength="80" value="${esc(x.name)}" data-save="subject" data-id="${x.id}"><span class="soft small">${m('sessions', { n: x.sessions })}</span></div>`).join('')}</div>` : ''}
        <div class="row"><button class="plain" data-act="archive" data-id="${a.id}" data-k="${a.archived ? '' : '1'}">${m(a.archived ? 'unarchive' : 'archive')}</button>${a.entries ? '' : `<button class="plain danger" data-act="drop" data-id="${a.id}">${m('delete')}</button>`}</div></div></details>`).join('')}
      <form class="add" data-form="activity"><input name="name" maxlength="80" required placeholder="${m('newActivity')}" aria-label="${m('newActivity')}"><button class="plain">${m('add')}</button></form></section>
    <section><h2>${m('agent')}</h2><p class="soft">${m('agentHint')}</p>
      ${ui.token ? `<p class="daygroup">${m('tokenOnce')}</p><pre>${esc(command)}</pre>` : `<p class="daygroup">${state.token_created ? m('tokenSince', { d: fmt(state.token_created, { dateStyle: 'long' }) }) : m('tokenNone')}</p>`}
      <div class="row daygroup"><button class="plain" data-act="token">${m(state.token_created ? 'tokenReplace' : 'tokenCreate')}</button>${state.token_created ? `<button class="plain danger" data-act="revoke">${m('tokenRevoke')}</button>` : ''}</div></section>
    <section><h2>${m('trash')}</h2><p class="soft small">${m('trashHint')}</p>${data.trash.map((e) => entry(e, { trash: true })).join('') || `<p class="soft">${m('trashEmpty')}</p>`}</section>
    <section><h2>${m('password')}</h2><p class="soft small">${m('changePasswordHint')}</p><form class="stack-form" data-form="password"><input name="username" value="journal" autocomplete="username" hidden>
      <label>${m('currentPassword')}<input type="password" name="current" required autocomplete="current-password"></label><label>${m('newPassword')}<input type="password" name="new" required minlength="15" maxlength="1024" autocomplete="new-password"></label><button class="plain">${m('changePassword')}</button></form></section>
    <section><h2>${m('data')}</h2><div class="row"><a class="plain" href="/api/export" download>${m('export')}</a><button class="plain push" data-act="logout">${m('logout')}</button></div><p class="soft small daygroup">giga-simple-habit-tracker ${esc(state.version)}</p></section></div>`;
}

// ---------------------------------------------------------------------------
// Actions

const closeForm = () => { ui.edit = ui.draft = null; };
const clone = (e) => ({ ...e, calories: e.estimated_calories });
const known = (id) => [...(data.entries || []), ...(data.picked || [])].find((e) => e.id === id);

const ACTIONS = {
  new() {
    const r = route(), first = state.activities.find((a) => !a.archived), a = r.view === 'activity' ? ACT(r.id) : first;
    const base = { day: r.view === 'calendar' ? ui.picked : state.today, slot: 'lunch' };
    openForm(r.view === 'meals' || !a ? { ...base, kind: 'meal' } : { ...base, kind: 'session', activity_id: a.id }, 'new');
  },
  edit: (d) => openForm(clone(known(+d.id)), +d.id),
  cancel() { closeForm(); render(); },
  async delete(d) {
    await api('DELETE', '/api/entries/' + d.id);
    closeForm();
    say(m('deleted'), `<button data-act="restore" data-id="${d.id}">${m('undo')}</button>`);
    await load();
  },
  async restore(d) { await api('POST', `/api/entries/${d.id}/restore`); await load(); },
  shift(d) { ui.picked = null; go({ at: d.d }); },
  period: (d) => go({ p: d.k }),
  async more() { ui.window = (ui.window || firstWindow(route())) + 31; await load(); },
  async pick(d) { ui.picked = ui.picked === d.d ? null : d.d; closeForm(); await load(); },
  async day(d) { ui.picked = d.d; closeForm(); await load(); },
  async color(d) { await api('PATCH', '/api/activities/' + d.id, { color: +d.n }); await load(); },
  async archive(d) { await api('PATCH', '/api/activities/' + d.id, { archived: !!d.k }); await load(); },
  async drop(d) { await api('DELETE', '/api/activities/' + d.id); await load(); },
  async token() { ui.token = (await api('POST', '/api/token')).token; await load(); },
  async revoke() { await api('DELETE', '/api/token'); ui.token = null; await load(); },
  async logout() { await api('POST', '/api/logout'); location.assign('/login'); },
};
const FORMS = {
  async entry(f) {
    readForm(f);
    const d = ui.draft, s = d.kind === 'session';
    const body = { kind: d.kind, day: d.day, time: d.time || '', note: d.note || '', ...(s ? { activity_id: d.activity_id, subject: d.subject || '', minutes: d.minutes ?? null }
      : { slot: d.slot || 'lunch', menu: d.menu || '', calories: d.calories ?? null, breakdown: d.breakdown || '' }) };
    await api(d.id ? 'PUT' : 'POST', '/api/entries' + (d.id ? '/' + d.id : ''), body);
    closeForm();
    if (route().view === 'calendar') ui.picked = d.day;
    await load();
  },
  async activity(f) { await api('POST', '/api/activities', { name: f.elements.name.value }); await load(); },
  async password(f) { await api('POST', '/api/password', { current: f.elements.current.value, new: f.elements.new.value }); location.assign('/login'); },
};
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
  if (t.dataset.save) perform(async () => { try { await api('PATCH', `/api/${t.dataset.save === 'subject' ? 'subjects' : 'activities'}/${t.dataset.id}`, { name: t.value }); } finally { await load(); } });
});
document.addEventListener('toggle', (e) => { const id = +e.target.dataset?.id; if (id) e.target.open ? ui.open.add(id) : ui.open.delete(id); }, true);
window.addEventListener('hashchange', () => {
  if (route().view !== 'calendar') ui.picked = null;
  if (route().view !== 'settings') ui.token = null;
  ui.window = 0; closeForm(); load();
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
document.addEventListener('mouseover', showTip);
document.addEventListener('focusin', showTip);

load();
