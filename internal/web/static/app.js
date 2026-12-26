// Platen web interface. No framework, no build step: this file is what runs.

import { SUPPORTED_LOCALES, applyTranslations, getLocale, setLocale, t, tp } from './i18n.js';

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];

// h builds DOM nodes: h('div', {class: 'row'}, 'text', h('b', {}, 'more')).
function h(tag, attrs = {}, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v == null || v === false) continue;
    if (k === 'class') el.className = v;
    else if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'style') for (const [p, val] of Object.entries(v)) el.style.setProperty(p, val);
    else el.setAttribute(k, v === true ? '' : v);
  }
  for (const c of children.flat()) if (c != null && c !== false) el.append(c.nodeType ? c : document.createTextNode(c));
  return el;
}

const SVG = 'http://www.w3.org/2000/svg';
function icon(path) {
  const s = document.createElementNS(SVG, 'svg');
  s.setAttribute('viewBox', '0 0 24 24');
  s.setAttribute('aria-hidden', 'true');
  const p = document.createElementNS(SVG, 'path');
  p.setAttribute('d', path);
  s.append(p);
  return s;
}
const ICONS = {
  print: 'M7 9V4h10v5M7 17H5a2 2 0 0 1-2-2v-4a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v4a2 2 0 0 1-2 2h-2M7 14h10v6H7z',
  scan: 'M4 8V6a2 2 0 0 1 2-2h2M16 4h2a2 2 0 0 1 2 2v2M20 16v2a2 2 0 0 1-2 2h-2M8 20H6a2 2 0 0 1-2-2v-2M4 12h16',
  doc: 'M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8zM14 3v5h5M9 13h6M9 17h4',
};

// ---- API ---------------------------------------------------------------------

class ApiError extends Error {
  constructor(status, body) {
    super(body?.error?.message || `HTTP ${status}`);
    this.status = status;
    this.code = body?.error?.code;
    this.details = body?.error?.details;
  }
}

async function api(method, path, body) {
  const opts = { method, headers: { 'X-Platen-Client': 'web' }, credentials: 'same-origin' };
  if (body instanceof FormData) opts.body = body;
  else if (body !== undefined) {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(body);
  }
  const res = await fetch('/api/v1' + path, opts);
  let data = null;
  try { data = await res.json(); } catch { /* no body */ }
  if (res.status === 401) {
    await login();
    return api(method, path, body);
  }
  if (!res.ok) throw new ApiError(res.status, data);
  return data;
}

function login() {
  const dlg = $('#dlg-login');
  return new Promise((resolve) => {
    const form = $('#login-form');
    const submit = async (ev) => {
      ev.preventDefault();
      const res = await fetch('/api/v1/login', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ token: $('#login-token').value }),
      });
      if (res.ok) {
        form.removeEventListener('submit', submit);
        dlg.close();
        resolve();
      } else {
        const err = $('#login-error');
        err.textContent = t('dlg.login.invalid');
        err.hidden = false;
      }
    };
    form.addEventListener('submit', submit);
    if (!dlg.open) dlg.showModal();
  });
}

// ---- small helpers -----------------------------------------------------------

function toast(message, { bad = false, link } = {}) {
  const t = h('div', { class: 'toast' + (bad ? ' bad' : '') }, message);
  if (link) t.append(' ', h('a', { href: link.href, target: '_blank', rel: 'noopener' }, link.text));
  $('#toasts').append(t);
  setTimeout(() => t.remove(), bad ? 8000 : 4500);
}

async function busy(button, fn) {
  if (button.classList.contains('busy')) return;
  button.classList.add('busy');
  try { return await fn(); }
  catch (err) { if (err) toast(err.message, { bad: true }); }
  finally { button.classList.remove('busy'); }
}

function ago(iso) {
  const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (s < 45) return t('time.justNow');
  if (s < 3600) return t('time.minAgo', { n: Math.round(s / 60) });
  if (s < 86400) return t('time.hAgo', { n: Math.round(s / 3600) });
  return new Date(iso).toLocaleDateString(getLocale(), { day: 'numeric', month: 'short' });
}

function bytes(n) {
  if (n < 1024 * 1024) return `${Math.max(1, Math.round(n / 1024))} KB`;
  return `${(n / 1048576).toFixed(1)} MB`;
}

const segAttr = (el) => (el.getAttribute('role') === 'tablist' ? 'aria-selected' : 'aria-pressed');

function seg(el, onChange) {
  const attr = segAttr(el);
  el.addEventListener('click', (ev) => {
    const b = ev.target.closest('button');
    if (!b || b.disabled) return;
    for (const x of $$('button', el)) x.setAttribute(attr, x === b ? 'true' : 'false');
    onChange?.(b.dataset.v ?? b.dataset.source);
  });
  return () => $(`button[${attr}="true"]`, el)?.dataset.v;
}

// setSeg presses the button of a segmented control that carries value.
function setSeg(el, value) {
  const attr = segAttr(el);
  for (const b of $$('button', el)) b.setAttribute(attr, String((b.dataset.v ?? b.dataset.source) === String(value)));
}

function confirmDialog(title, text, okLabel) {
  const dlg = $('#dlg-confirm');
  $('#confirm-title').textContent = title;
  $('#confirm-text').textContent = text;
  $('#confirm-ok').textContent = okLabel;
  dlg.returnValue = 'cancel';
  dlg.showModal();
  return new Promise((resolve) => dlg.addEventListener('close', () => resolve(dlg.returnValue === 'ok'), { once: true }));
}

// ---- state -------------------------------------------------------------------

const state = {
  info: null, printers: [], scanners: [], jobs: [], scans: [],
  devicesKey: '',        // what the device lists looked like when last rendered
  meta: null,            // Paperless tags, correspondents, types
  queues: [],
  found: null,           // the devices search: searching, devices or error
  print: { source: 'file', file: null, paperlessId: 0, copies: 1, check: null },
  scan: null,            // the scan being worked on
  page: null,            // id of the page shown on the stage
  crop: null,            // the crop being drawn: page, rotate and rect in the view
  presets: [],           // scan presets, shown as buttons above the scan settings
  presetRun: null,       // while a preset runs, the ids of the scans that existed before it, so only its new scan is shown as it arrives
};

const stateClass = { idle: 'ok', processing: 'busy', stopped: 'bad', completed: 'ok', pending: 'busy', held: 'warn', canceled: 'warn', aborted: 'bad', unknown: '' };
const isRaw = (p) => p.kind === 'raw';
const languageNames = { pcl: 'PCL', postscript: 'PostScript', escpos: 'ESC/POS' };
const stateText = (s) => t('state.' + (['idle', 'processing', 'stopped', 'completed', 'pending', 'held', 'canceled', 'aborted', 'unknown'].includes(s) ? s : 'unknown'), {});

// ---- home --------------------------------------------------------------------

function tankColor(m) {
  if (m.color) return m.color;
  const n = m.name.toLowerCase();
  if (n.includes('cyan')) return '#00a8e8';
  if (n.includes('magenta')) return '#e6007e';
  if (n.includes('yellow')) return '#f5c400';
  return '#1b1a17';
}

function printerCard(p, detail = false) {
  const card = h('article', { class: 'card device' });
  const pillClass = p.online ? (stateClass[p.state] ?? '') : 'bad';
  const reasons = (p.state_reasons || []).map((r) => r.replace(/-(warning|report|error)$/, '').replaceAll('-', ' '));
  card.append(
    h('div', { class: 'device-head' },
      h('div', {}, h('div', { class: 'device-name' }, p.name), h('div', { class: 'device-model' }, p.online ? (p.make_and_model || (isRaw(p) ? t('printer.raw', { language: languageNames[p.language] ?? p.language }) : t('printer.defaultName'))) : t('printer.notReachable'))),
      h('span', { class: `pill ${pillClass}` }, p.online ? (stateText(p.state) || p.state) : t('state.offline'))),
  );
  const kind = h('span', {}, t('devices.kind') + ' ', h('b', {}, isRaw(p) ? t('devices.kind.raw', { language: languageNames[p.language] ?? p.language }) : 'IPP'));
  const uri = detail && state.info?.ipp_uris?.[p.id];
  if (uri) card.append(h('div', { class: 'device-uri' }, h('span', { class: 'device-model' }, t('devices.ippURI')), h('code', {}, uri), copyButton(uri)));
  if (!p.online) {
    if (detail) card.append(h('div', { class: 'device-meta' }, kind));
    card.append(h('p', { class: 'note' }, p.error || t('printer.noAnswer')));
    return card;
  }
  if (p.markers?.length) {
    card.append(h('div', { class: 'tanks', role: 'group', 'aria-label': t('printer.inkLevels') }, p.markers.map((m) => {
      const known = m.level >= 0;
      const low = known && m.level <= Math.max(m.low, 10);
      return h('div', { class: 'tank' + (low ? ' low' : ''), title: `${m.name}: ${known ? m.level + '%' : t('printer.inkUnknown')}` },
        h('div', { class: 'tank-glass' }, h('div', { class: 'tank-liquid', style: { '--level': known ? m.level : 0, '--tank': tankColor(m) } })),
        h('span', { class: 'tank-pct' }, known ? `${m.level}%` : '?'),
        h('span', { class: 'tank-name' }, m.name.replace(/\(.*\)/, '').trim()));
    })));
  }
  const meta = h('div', { class: 'device-meta' });
  if (detail) meta.append(kind);
  if (p.media_labels?.length) meta.append(h('span', {}, t('printer.paper') + ' ', h('b', {}, [...new Set(p.media_labels)].slice(0, 2).join(', '))));
  if (!isRaw(p)) meta.append(h('span', {}, t('printer.queue') + ' ', h('b', {}, String(p.queued_jobs))));
  if ((p.sides || []).length > 1) meta.append(h('span', {}, h('b', {}, t('printer.twoSided'))));
  if (reasons.length) meta.append(h('span', {}, h('b', {}, reasons.join(', '))));
  card.append(meta, h('div', { class: 'device-actions' },
    h('a', { class: 'btn primary', href: '#/print' }, t('printer.print')),
    !isRaw(p) && h('button', { class: 'btn ghost', type: 'button', title: t('printer.findIt.title'),
      onclick: (ev) => busy(ev.currentTarget, async () => { await api('POST', `/printers/${p.id}/identify`); toast(t('printer.flashing', { name: p.name })); }) }, t('printer.findIt')),
    h('button', { class: 'btn ghost', type: 'button', title: t('printer.testPage.title'),
      onclick: (ev) => busy(ev.currentTarget, async () => { await api('POST', `/printers/${p.id}/test-page`); toast(t('printer.testPageSent', { name: p.name })); }) }, t('printer.testPage')),
    p.admin_url && h('a', { class: 'btn ghost', href: p.admin_url, target: '_blank', rel: 'noopener', title: t('printer.maintenance.title') }, t('printer.maintenance'))));
  return card;
}

function scannerCard(s) {
  const card = h('article', { class: 'card device' });
  const busyNow = s.state === 'Processing';
  card.append(h('div', { class: 'device-head' },
    h('div', {}, h('div', { class: 'device-name' }, s.name), h('div', { class: 'device-model' }, s.online ? (s.make_and_model || t('scanner.defaultName')) : t('scanner.notReachable'))),
    h('span', { class: `pill ${s.online ? (busyNow ? 'busy' : 'ok') : 'bad'}` }, s.online ? (busyNow ? t('scanner.scanning') : t('scanner.ready')) : t('state.offline'))));
  if (!s.online) {
    card.append(h('p', { class: 'note' }, s.error || t('scanner.noAnswer')));
    return card;
  }
  const meta = h('div', { class: 'device-meta' });
  if (s.max_width_mm) meta.append(h('span', {}, t('scanner.glass') + ' ', h('b', {}, `${Math.round(s.max_width_mm)} × ${Math.round(s.max_height_mm)} mm`)));
  if (s.resolutions?.length) meta.append(h('span', {}, t('scanner.upTo') + ' ', h('b', {}, t('scanner.dpiValue', { dpi: Math.max(...s.resolutions) }))));
  if (s.sources?.includes('feeder')) meta.append(h('span', {}, h('b', {}, t('scanner.feeder'))));
  card.append(meta, h('div', { class: 'device-actions' }, h('a', { class: 'btn primary', href: '#/scan' }, t('scanner.scan'))));
  return card;
}

function paperlessCard() {
  const card = h('article', { class: 'card device' });
  card.append(h('div', { class: 'device-head' },
    h('div', {}, h('div', { class: 'device-name' }, 'Paperless-ngx'), h('div', { class: 'device-model' }, t('paperless.ready'))),
    h('span', { class: 'pill ok' }, t('paperless.connected'))));
  const meta = h('div', { class: 'device-meta' });
  if (state.meta) meta.append(h('span', {}, h('b', {}, String(state.meta.tags?.length || 0)), ' ' + t('paperless.tagsCount')), h('span', {}, h('b', {}, String(state.meta.correspondents?.length || 0)), ' ' + t('paperless.correspondentsCount')));
  card.append(meta, h('div', { class: 'device-actions' }, h('a', { class: 'btn', href: state.info.paperless_url, target: '_blank', rel: 'noopener' }, t('paperless.open'))));
  return card;
}

async function copyText(text) {
  if (navigator.clipboard && window.isSecureContext) return navigator.clipboard.writeText(text);
  const area = h('textarea', { readonly: true, style: { position: 'fixed', opacity: '0' } }, text);
  document.body.append(area);
  area.select();
  const ok = document.execCommand('copy');
  area.remove();
  if (!ok) throw new Error(t('devices.copyFailed'));
}

function copyButton(text) {
  return h('button', { class: 'btn ghost', type: 'button',
    onclick: (ev) => busy(ev.currentTarget, async () => { await copyText(text); toast(t('devices.copied')); }) }, t('devices.copy'));
}

function renderHome() {
  const grid = $('#device-grid');
  grid.replaceChildren(...state.printers.map(printerCard), ...state.scanners.map(scannerCard), ...(state.info?.paperless ? [paperlessCard()] : []));
  if (!state.printers.length && !state.scanners.length) {
    grid.prepend(h('div', { class: 'empty' }, t('home.noDevices')));
  }
  const recent = [
    ...state.jobs.slice(0, 4).map((j) => ({ at: j.created_at, row: jobRow(j) })),
    ...state.scans.slice(0, 4).map((s) => ({ at: s.created_at, row: scanRow(s) })),
  ].sort((a, b) => new Date(b.at) - new Date(a.at)).slice(0, 5).map((x) => x.row);
  $('#recent-list').replaceChildren(...(recent.length ? recent : [h('div', { class: 'empty' }, t('home.noRecent'))]));
}

// ---- devices -----------------------------------------------------------------

const serviceNames = { '_ipp._tcp': 'IPP', '_ipps._tcp': 'IPPS', '_uscan._tcp': 'eSCL', '_uscans._tcp': 'eSCL (TLS)', wsd: 'WSD' };

function foundCard(d) {
  return h('article', { class: 'card device' },
    h('div', { class: 'device-head' },
      h('div', {}, h('div', { class: 'device-name' }, d.name), h('div', { class: 'device-model' }, d.model || d.host)),
      h('span', { class: 'pill' }, t(d.kind === 'scanner' ? 'devices.kind.scanner' : 'devices.kind.printer'))),
    h('div', { class: 'device-meta' },
      h('span', {}, t('devices.via') + ' ', h('b', {}, serviceNames[d.service] ?? t('devices.service.raw'))),
      h('span', {}, h('b', {}, [...new Set([d.host, ...d.addresses])].join(' · ')))),
    h('pre', { class: 'code' }, d.config),
    h('div', { class: 'device-actions' }, copyButton(d.config)));
}

function renderDevices() {
  const grid = $('#devices-grid');
  grid.replaceChildren(...state.printers.map((p) => printerCard(p, true)), ...state.scanners.map(scannerCard));
  if (!state.printers.length && !state.scanners.length) grid.append(h('div', { class: 'empty' }, t('home.noDevices')));
  const f = state.found;
  $('#btn-discover').disabled = !f || !!f.searching;
  const empty = (key, vars) => [h('div', { class: 'empty' }, t(key, vars))];
  $('#found-grid').replaceChildren(...(!f || f.searching ? empty('devices.searching')
    : f.error ? empty('devices.searchFailed', { error: f.error })
      : f.devices.length ? f.devices.map(foundCard) : empty('devices.noneFound')));
}

async function discover() {
  if (state.found?.searching) return;
  state.found = { searching: true };
  renderDevices();
  try { state.found = { devices: (await api('GET', '/devices/discover')).devices }; }
  catch (err) { state.found = { error: err.message }; }
  renderDevices();
}

// ---- activity ----------------------------------------------------------------

function jobRow(j) {
  const active = ['pending', 'processing', 'held', 'stopped'].includes(j.state);
  const meta = [tp(j.pages * j.copies, 'unit.page.one', 'unit.page.many'), tp(j.sheets, 'unit.sheet.one', 'unit.sheet.many'), j.via, ago(j.created_at)].filter(Boolean).join(' · ');
  return h('div', { class: 'row' },
    h('div', { class: 'row-icon' }, icon(ICONS.print)),
    h('div', { style: { 'min-width': '0' } }, h('div', { class: 'row-title' }, j.title), h('div', { class: 'row-meta' }, meta)),
    h('div', { class: 'row-end' },
      h('span', { class: `pill ${stateClass[j.state] ?? ''}` }, stateText(j.state) ?? j.state),
      active && h('button', { class: 'link-btn', type: 'button', onclick: (ev) => busy(ev.currentTarget, async () => { await api('DELETE', `/jobs/${j.id}`); await refreshJobs(); }) }, t('activity.cancel'))));
}

function scanRow(s) {
  const first = s.pages[0];
  const filed = s.paperless;
  const meta = [tp(s.pages.length, 'unit.page.one', 'unit.page.many'), t('scanner.dpiValue', { dpi: s.dpi }), s.via, ago(s.created_at)].filter(Boolean).join(' · ');
  return h('div', { class: 'row' },
    h('div', { class: 'row-icon' }, first ? h('img', { src: pageSrc(s.id, first, 480), alt: '', loading: 'lazy' }) : icon(ICONS.scan)),
    h('div', { style: { 'min-width': '0' } }, h('div', { class: 'row-title' }, s.title || t('scan.untitled')), h('div', { class: 'row-meta' }, meta)),
    h('div', { class: 'row-end' },
      filed?.url ? h('a', { class: 'link-btn', href: filed.url, target: '_blank', rel: 'noopener' }, 'Paperless')
        : filed ? h('span', { class: `pill ${filed.status === 'failure' ? 'bad' : 'busy'}` }, filed.status === 'failure' ? t('activity.notFiled') : t('activity.filing')) : null,
      h('a', { class: 'link-btn', href: `#/scan/${s.id}` }, t('activity.open')),
      h('a', { class: 'link-btn', href: `/api/v1/scans/${s.id}/document` }, 'PDF')));
}

function queueRow(p, j) {
  const meta = [p.name, j.user, j.created_at && ago(j.created_at)].filter(Boolean).join(' · ');
  return h('div', { class: 'row' },
    h('div', { class: 'row-icon' }, icon(ICONS.print)),
    h('div', { style: { 'min-width': '0' } }, h('div', { class: 'row-title' }, j.name || t('activity.privateJob')), h('div', { class: 'row-meta' }, meta)),
    h('div', { class: 'row-end' },
      h('span', { class: `pill ${stateClass[j.state] ?? ''}` }, stateText(j.state) ?? j.state),
      h('button', { class: 'link-btn', type: 'button', onclick: (ev) => busy(ev.currentTarget, async () => { await api('DELETE', `/printers/${p.id}/queue/${j.id}`); await Promise.all([refreshQueues(), refreshJobs()]); }) }, t('activity.cancel'))));
}

function renderQueues() {
  $('#queue-block').hidden = !state.printers.some((p) => !isRaw(p));
  const ours = new Set(state.jobs.map((j) => `${j.printer}:${j.printer_job_id}`));
  const rows = state.queues.flatMap(({ printer, jobs, error }) => error
    ? [h('div', { class: 'row' }, h('div', { class: 'row-meta' }, t('activity.queueError', { printer: printer.name, error })))]
    : jobs.filter((j) => !['completed', 'canceled', 'aborted'].includes(j.state) && !ours.has(`${printer.id}:${j.id}`)).map((j) => queueRow(printer, j)));
  $('#queue-list').replaceChildren(...(rows.length ? rows : [h('div', { class: 'empty' }, t('activity.queueEmpty'))]));
}

function renderActivity() {
  $('#job-list').replaceChildren(...(state.jobs.length ? state.jobs.map(jobRow) : [h('div', { class: 'empty' }, t('activity.noJobs'))]));
  $('#scan-list').replaceChildren(...(state.scans.length ? state.scans.map(scanRow) : [h('div', { class: 'empty' }, t('activity.noScans'))]));
  renderQueues();
}

// ---- print -------------------------------------------------------------------

const getDuplex = seg($('#opt-duplex'), () => checkPrint());
const getColor = seg($('#opt-color'), () => checkPrint());
const getQuality = seg($('#opt-quality'), () => checkPrint());

function currentPrinter() {
  const id = $('#opt-printer').value;
  return state.printers.find((p) => p.id === id) || state.printers.find((p) => p.default) || state.printers[0];
}

function mediaLabel(name) {
  const parts = name.split('_');
  if (parts.length < 3) return name;
  const known = { a4: 'A4', a5: 'A5', a6: 'A6', a3: 'A3', letter: t('media.letter'), legal: t('media.legal'), b5: 'B5', 'index-4x6': t('media.photo4x6'), '5x7': t('media.photo5x7') };
  return known[parts[1]] || `${parts[1]} (${parts[2]})`;
}

function renderPrintOptions() {
  const sel = $('#opt-printer');
  const keep = sel.value;
  sel.replaceChildren(...state.printers.map((p) => h('option', { value: p.id, selected: keep ? p.id === keep : p.default }, p.name + (p.online ? '' : t('print.printer.offline')))));
  $('#opt-printer-wrap').hidden = state.printers.length < 2;
  const p = currentPrinter();
  const duplex = (p?.sides || []).some((s) => s.startsWith('two-sided'));
  $('#opt-duplex-wrap').hidden = !duplex;
  const media = $('#opt-media');
  const keepMedia = media.value;
  const names = p?.media || [];
  const first = ['iso_a4_210x297mm', 'na_letter_8.5x11in', 'na_legal_8.5x14in', 'iso_a5_148x210mm', 'na_index-4x6_4x6in', 'na_5x7_5x7in'].filter((n) => names.includes(n));
  const rest = names.filter((n) => !first.includes(n) && !n.includes('borderless'));
  media.replaceChildren(h('option', { value: '' }, p?.media_default ? t('print.paper.loaded', { media: mediaLabel(p.media_default) }) : t('print.paper.default')),
    ...[...first, ...rest].map((n) => h('option', { value: n, selected: n === keepMedia }, mediaLabel(n))));
  $('#tab-paperless').hidden = !state.info?.paperless;
}

function printSource() {
  const src = state.print.source;
  if (src === 'file') return state.print.file ? { file: state.print.file } : null;
  if (src === 'url') { const v = $('#print-url').value.trim(); return v ? { url: v } : null; }
  if (src === 'text') { const v = $('#print-text').value; return v.trim() ? { text: v } : null; }
  if (src === 'paperless') return state.print.paperlessId ? { paperless_id: state.print.paperlessId } : null;
  return null;
}

function printBody(extra = {}) {
  const src = printSource();
  if (!src) return null;
  const opts = {
    printer: $('#opt-printer').value || '', copies: state.print.copies, duplex: $('#opt-duplex-wrap').hidden ? 'off' : getDuplex(),
    color: getColor(), quality: getQuality(), media: $('#opt-media').value, pages: $('#opt-pages').value.trim(), ...extra,
  };
  if (src.file) {
    const form = new FormData();
    form.append('file', src.file);
    for (const [k, v] of Object.entries(opts)) form.append(k, String(v));
    return form;
  }
  return { ...opts, source: src };
}

let checkTimer;
function checkPrint() {
  clearTimeout(checkTimer);
  checkTimer = setTimeout(async () => {
    const summary = $('#print-summary');
    const body = printBody({ dry_run: true });
    $('#btn-print').disabled = !body;
    summary.classList.remove('bad');
    if (!body) { summary.textContent = t('print.summary.empty'); return; }
    summary.textContent = t('print.summary.checking');
    try {
      const r = await api('POST', '/print', body);
      state.print.check = r;
      const p = r.pages * r.copies;
      summary.replaceChildren(h('b', {}, tp(p, 'unit.page.one', 'unit.page.many')), t('print.summary.on'), h('b', {}, tp(r.sheets, 'unit.sheet.one', 'unit.sheet.many')), t('print.summary.of', { media: mediaLabel(r.media) }),
        r.document_pages !== r.pages ? t('print.summary.docPages', { n: r.document_pages }) : '',
        r.format === 'image/pwg-raster' ? t('print.summary.raster') : '.');
    } catch (err) {
      $('#btn-print').disabled = true;
      summary.classList.add('bad');
      summary.textContent = err.message;
    }
  }, 350);
}

function setFile(file) {
  state.print.file = file;
  const drop = $('#drop');
  drop.classList.toggle('has-file', !!file);
  $('#drop-title').textContent = file ? file.name : t('print.drop.title');
  $('#drop-hint').textContent = file ? t('print.drop.selectedHint', { size: bytes(file.size) }) : t('print.drop.hint');
  checkPrint();
}

async function doPrint(button) {
  await busy(button, async () => {
    let body = printBody();
    if (!body) return;
    let res;
    try {
      res = await api('POST', '/print', body);
    } catch (err) {
      if (err.code !== 'confirmation_required') throw err;
      const d = err.details;
      const sheets = tp(d.sheets, 'unit.sheet.one', 'unit.sheet.many');
      const pages = tp(d.pages, 'unit.page.one', 'unit.page.many');
      const copies = tp(d.copies, 'unit.copy.one', 'unit.copy.many');
      const ok = await confirmDialog(t('print.confirm.title'), t('print.confirm.text', { sheets, pages, copies }), t('print.confirm.ok', { sheets }));
      if (!ok) return;
      body = printBody({ confirm: true });
      res = await api('POST', '/print', body);
    }
    toast(res.message);
    await refreshAfterPrint();
  });
}

let plTimer;
function searchPaperless() {
  clearTimeout(plTimer);
  plTimer = setTimeout(async () => {
    const box = $('#pl-results');
    try {
      const r = await api('GET', '/paperless/documents?limit=8&query=' + encodeURIComponent($('#pl-query').value));
      box.replaceChildren(...(r.documents.length ? r.documents.map((d) => h('div', {
        class: 'row', role: 'option', tabindex: '0', 'aria-selected': String(d.id === state.print.paperlessId),
        onclick: () => { state.print.paperlessId = d.id; searchPaperless(); checkPrint(); },
        onkeydown: (ev) => { if (ev.key === 'Enter' || ev.key === ' ') ev.currentTarget.click(); },
      }, h('div', { class: 'row-icon' }, icon(ICONS.doc)),
        h('div', { style: { 'min-width': '0' } }, h('div', { class: 'row-title' }, d.title), h('div', { class: 'row-meta' }, [d.created, d.page_count && tp(d.page_count, 'unit.page.one', 'unit.page.many')].filter(Boolean).join(' · '))),
        h('div', {}))) : [h('div', { class: 'empty' }, t('print.pl.empty'))]));
    } catch (err) {
      box.replaceChildren(h('div', { class: 'empty' }, err.message));
    }
  }, 250);
}

function initPrint() {
  seg($('#print-source'), (source) => {
    state.print.source = source;
    for (const pane of $$('.source')) pane.hidden = pane.dataset.pane !== source;
    if (source === 'paperless') searchPaperless();
    checkPrint();
  });
  $('#file').addEventListener('change', (ev) => setFile(ev.target.files[0] || null));
  const drop = $('#drop');
  for (const type of ['dragenter', 'dragover']) drop.addEventListener(type, (ev) => { ev.preventDefault(); drop.classList.add('over'); });
  for (const type of ['dragleave', 'drop']) drop.addEventListener(type, (ev) => { ev.preventDefault(); drop.classList.remove('over'); });
  drop.addEventListener('drop', (ev) => { if (ev.dataTransfer.files[0]) setFile(ev.dataTransfer.files[0]); });
  document.addEventListener('paste', (ev) => {
    if (location.hash !== '#/print') return;
    const file = [...(ev.clipboardData?.files || [])][0];
    if (file) setFile(file);
  });
  for (const id of ['print-url', 'print-text', 'opt-pages']) $('#' + id).addEventListener('input', checkPrint);
  for (const id of ['opt-printer', 'opt-media']) $('#' + id).addEventListener('change', () => { if (id === 'opt-printer') renderPrintOptions(); checkPrint(); });
  $('#pl-query').addEventListener('input', searchPaperless);
  const copies = (d) => {
    const max = state.info?.limits.max_copies || 10;
    state.print.copies = Math.min(max, Math.max(1, state.print.copies + d));
    $('#copies').textContent = state.print.copies;
    checkPrint();
  };
  $('#copies-minus').addEventListener('click', () => copies(-1));
  $('#copies-plus').addEventListener('click', () => copies(1));
  $('#btn-print').addEventListener('click', (ev) => doPrint(ev.currentTarget));
}

// ---- scan --------------------------------------------------------------------

const getScanColor = seg($('#scan-color'));
const getScanDpi = seg($('#scan-dpi'));
const getScanSource = seg($('#scan-source'), () => renderScanSource());
const getScanSides = seg($('#scan-sides'), () => renderScanSource());
const getCopySides = seg($('#copy-sides'));

// scanSource is where the scanner takes the paper from: the choice when it
// has both a glass and a feeder, otherwise the one it has.
function scanSource() {
  const sources = currentScanner()?.sources || [];
  return sources.length > 1 ? getScanSource() : sources[0];
}

function renderScanSource() {
  const s = currentScanner();
  const sources = s?.sources || [];
  if (sources.length > 1 && !sources.includes(getScanSource())) setSeg($('#scan-source'), sources[0]);
  $('#scan-source-wrap').hidden = sources.length < 2;
  $('#scan-sides-wrap').hidden = !(scanSource() === 'feeder' && s?.feeder_duplex);
  $('#scan-blank-wrap').hidden = scanSource() !== 'feeder';
  $('#scan-idcard-wrap').hidden = scanSource() !== 'flatbed';
  renderScanDpi();
  renderCopyMode();
}

function idCardMode() {
  return !$('#scan-idcard-wrap').hidden && $('#scan-idcard').getAttribute('aria-pressed') === 'true';
}

function copyPrinter() {
  return state.printers.find((p) => p.default) || state.printers[0];
}

function twoSidedCopy(sc) {
  if (!sc?.duplex || idCardMode()) return '';
  if (!(copyPrinter()?.sides || []).includes('two-sided-long-edge')) return 'printer';
  if (sc.skipped_blank) return 'skipped';
  if (sc.pages.length % 2) return 'odd';
  return 'ok';
}

function renderCopyMode() {
  const sc = state.scan;
  const pages = sc?.pages || [];
  const idCard = idCardMode();
  const guide = $('#scan-idcard-note');
  guide.hidden = !idCard;
  if (idCard) guide.textContent = t(['scan.idCard.front', 'scan.idCard.back', 'scan.idCard.ready'][pages.length] || 'scan.idCard.tooMany');
  const copy = $('#btn-copy');
  copy.textContent = t(idCard ? 'scan.idCard.print' : 'scan.printCopy');
  copy.disabled = idCard && pages.length !== 2;
  const sides = pages.length ? twoSidedCopy(sc) : '';
  $('#copy-sides-wrap').hidden = sides !== 'ok';
  const note = $('#copy-sides-note');
  note.hidden = !sides || sides === 'ok';
  if (!note.hidden) note.textContent = t(`scan.copySides.${sides}`);
}

// scanSourceDetail is what the chosen source offers; a two-sided feeder scan
// may offer less than a one-sided one.
function scanSourceDetail() {
  const d = currentScanner()?.sources_detail || {};
  if (scanSource() !== 'feeder') return d.flatbed;
  return (!$('#scan-sides-wrap').hidden && getScanSides() === 'two' && d.feeder_duplex) || d.feeder;
}

const NAMED_DPI = [150, 300, 600];

// renderScanDpi offers every resolution of the chosen source. The choice is
// kept while the source offers it, otherwise the one nearest to 300 dpi is
// taken. An open scan shows the resolution it was made with.
function renderScanDpi() {
  const el = $('#scan-dpi');
  const offered = scanSourceDetail()?.resolutions?.length ? scanSourceDetail().resolutions : NAMED_DPI;
  const want = state.scan?.dpi;
  const values = want && !offered.includes(want) ? [...offered, want].sort((a, b) => a - b) : offered;
  const key = `${getLocale()}:${values.join(',')}`;
  const current = Number(getScanDpi());
  if (el.dataset.values !== key) {
    el.dataset.values = key;
    const disabled = (state.scan?.pages || []).length > 0;
    el.replaceChildren(...values.map((dpi) => h('button', {
      type: 'button', 'data-v': String(dpi), disabled,
      title: NAMED_DPI.includes(dpi) ? t(`scan.dpi.${dpi}.title`) : null,
    }, NAMED_DPI.includes(dpi) ? t(`scan.dpi.${dpi}`) : t('scanner.dpiValue', { dpi }))));
  }
  const nearest = values.reduce((a, b) => (Math.abs(b - 300) < Math.abs(a - 300) ? b : a));
  setSeg(el, want || (values.includes(current) ? current : nearest));
}

function pageSrc(scanId, p, size) {
  const v = encodeURIComponent(JSON.stringify(p.adjust || {}));
  return `/api/v1/scans/${scanId}/pages/${p.id}/image?size=${size}&v=${v}`;
}

function pageAdjust() {
  const p = state.scan?.pages.find((x) => x.id === state.page);
  return { trim: false, deskew: false, rotate: 0, auto_levels: false, brightness: 0, contrast: 0, ...(p?.adjust || {}) };
}

function showPage(pageId) {
  state.page = pageId;
  const img = $('#stage-img');
  const sc = state.scan;
  const page = sc?.pages.find((p) => p.id === pageId);
  img.hidden = !page;
  $('#stage-empty').hidden = !!page;
  $('#adjust-bar').hidden = !page || !!state.crop;
  const src = page ? pageSrc(sc.id, page, 1400) : '';
  if (page && img.getAttribute('src') !== src) img.src = src;
  for (const t of $$('.thumb')) t.setAttribute('aria-current', String(t.dataset.page === pageId));
  if (state.crop && state.crop.page !== pageId) closeCrop();
  const a = pageAdjust();
  $('#adj-crop').setAttribute('aria-pressed', String(!!a.crop));
  $('#adj-trim').setAttribute('aria-pressed', String(a.trim));
  $('#adj-deskew').setAttribute('aria-pressed', String(a.deskew));
  $('#adj-levels').setAttribute('aria-pressed', String(a.auto_levels));
  $('#adj-brightness').value = a.brightness;
  $('#adj-contrast').value = a.contrast;
}

async function adjustPage(change) {
  const sc = state.scan;
  if (!sc || !state.page) return;
  try {
    state.scan = await api('POST', `/scans/${sc.id}/pages/${state.page}/adjust`, { ...pageAdjust(), ...change });
    renderScan();
    refreshScans().catch(() => {});
  } catch (err) { toast(err.message, { bad: true }); }
}

// ---- crop tool ---------------------------------------------------------------
//
// A crop is kept in fractions of the page as scanned, so the tool draws on the
// scanned original, turned the way the page is shown. The rectangle is drawn
// in the turned view and turned back when it is applied.

const MIN_CROP = 0.03;

// cropFromView turns a rectangle in a view rotated clockwise by rotate degrees
// into the same rectangle on the unrotated page.
function cropFromView(r, rotate) {
  switch (rotate) {
    case 90: return { x: r.y, y: 1 - r.x - r.w, w: r.h, h: r.w };
    case 180: return { x: 1 - r.x - r.w, y: 1 - r.y - r.h, w: r.w, h: r.h };
    case 270: return { x: 1 - r.y - r.h, y: r.x, w: r.h, h: r.w };
    default: return { ...r };
  }
}
const cropToView = (r, rotate) => cropFromView(r, (360 - rotate) % 360);

function roundedCrop(r) {
  const q = (v) => Math.round(Math.min(1, Math.max(0, v)) * 10000) / 10000;
  const x = q(r.x), y = q(r.y);
  return { x, y, w: q(r.x + r.w) - x, h: q(r.y + r.h) - y };
}

async function openCrop() {
  const sc = state.scan;
  const page = sc?.pages.find((p) => p.id === state.page);
  if (!page) return;
  const a = pageAdjust();
  const img = new Image();
  img.src = `/api/v1/scans/${sc.id}/pages/${page.id}/image?size=1400&original=true`;
  try { await img.decode(); } catch { toast(t('scan.cropLoadError'), { bad: true }); return; }
  const turned = a.rotate === 90 || a.rotate === 270;
  const canvas = $('#crop-canvas');
  canvas.width = turned ? img.naturalHeight : img.naturalWidth;
  canvas.height = turned ? img.naturalWidth : img.naturalHeight;
  const ctx = canvas.getContext('2d');
  ctx.translate(canvas.width / 2, canvas.height / 2);
  ctx.rotate(a.rotate * Math.PI / 180);
  ctx.drawImage(img, -img.naturalWidth / 2, -img.naturalHeight / 2);
  state.crop = { page: page.id, rotate: a.rotate, rect: a.crop ? cropToView(a.crop, a.rotate) : { x: 0, y: 0, w: 1, h: 1 } };
  $('#crop').hidden = false;
  $('#crop-bar').hidden = false;
  $('#adjust-bar').hidden = true;
  fitCrop();
}

function closeCrop() {
  state.crop = null;
  $('#crop').hidden = true;
  $('#crop-bar').hidden = true;
  $('#adjust-bar').hidden = !state.page;
}

// fitCrop sizes the frame to the page as it fits on the stage, and places
// the rectangle on it.
function fitCrop() {
  if (!state.crop) return;
  const canvas = $('#crop-canvas');
  const stage = $('#stage');
  const scale = Math.min(stage.clientWidth / canvas.width, stage.clientHeight / canvas.height);
  const frame = $('#crop-frame');
  frame.style.width = `${canvas.width * scale}px`;
  frame.style.height = `${canvas.height * scale}px`;
  const r = state.crop.rect;
  Object.assign($('#crop-box').style, { left: `${r.x * 100}%`, top: `${r.y * 100}%`, width: `${r.w * 100}%`, height: `${r.h * 100}%` });
}

function initCropTool() {
  const frame = $('#crop-frame');
  let drag = null;
  const at = (ev) => {
    const b = frame.getBoundingClientRect();
    return { x: Math.min(1, Math.max(0, (ev.clientX - b.left) / b.width)), y: Math.min(1, Math.max(0, (ev.clientY - b.top) / b.height)) };
  };
  frame.addEventListener('pointerdown', (ev) => {
    if (!state.crop || ev.button > 0) return;
    ev.preventDefault();
    frame.setPointerCapture(ev.pointerId);
    const p = at(ev);
    const r = state.crop.rect;
    const handle = ev.target.dataset.h;
    if (handle) {
      drag = { anchor: { x: handle.includes('w') ? r.x + r.w : r.x, y: handle.includes('n') ? r.y + r.h : r.y } };
    } else if (ev.target === $('#crop-box')) {
      drag = { move: { dx: p.x - r.x, dy: p.y - r.y } };
    } else {
      drag = { anchor: p };
    }
  });
  frame.addEventListener('pointermove', (ev) => {
    if (!drag || !state.crop) return;
    const p = at(ev);
    const r = state.crop.rect;
    if (drag.move) {
      r.x = Math.min(1 - r.w, Math.max(0, p.x - drag.move.dx));
      r.y = Math.min(1 - r.h, Math.max(0, p.y - drag.move.dy));
    } else {
      const a = drag.anchor;
      state.crop.rect = { x: Math.min(a.x, p.x), y: Math.min(a.y, p.y), w: Math.abs(p.x - a.x), h: Math.abs(p.y - a.y) };
    }
    fitCrop();
  });
  const end = () => {
    if (!drag || !state.crop) return;
    drag = null;
    const r = state.crop.rect;
    if (r.w < MIN_CROP || r.h < MIN_CROP) state.crop.rect = { x: 0, y: 0, w: 1, h: 1 };
    fitCrop();
  };
  frame.addEventListener('pointerup', end);
  frame.addEventListener('pointercancel', end);
  window.addEventListener('resize', fitCrop);
  document.addEventListener('keydown', (ev) => { if (ev.key === 'Escape' && state.crop) closeCrop(); });
  $('#adj-crop').addEventListener('click', openCrop);
  $('#crop-cancel').addEventListener('click', closeCrop);
  $('#crop-whole').addEventListener('click', () => { closeCrop(); adjustPage({ crop: undefined }); });
  $('#crop-apply').addEventListener('click', () => {
    const r = state.crop.rect;
    const whole = r.x <= 0 && r.y <= 0 && r.w >= 1 && r.h >= 1;
    const crop = whole ? undefined : roundedCrop(cropFromView(r, state.crop.rotate));
    closeCrop();
    adjustPage({ crop });
  });
}

// applyScanSettings shows the settings a scan was made with, so that a scan
// opened from the list (or continued later) reads as it is, not as the defaults.
function applyScanSettings(sc, { title = true } = {}) {
  if (!sc) return;
  if (sc.scanner && $('#scan-scanner').value !== sc.scanner) { $('#scan-scanner').value = sc.scanner; renderScanners(); }
  setSeg($('#scan-color'), sc.color);
  if (sc.source) setSeg($('#scan-source'), sc.source);
  setSeg($('#scan-sides'), sc.duplex ? 'two' : 'one');
  $('#scan-skip-blank').setAttribute('aria-pressed', String(!!sc.skip_blank));
  renderScanSource();
  const paper = $('#scan-paper');
  if (sc.paper && ![...paper.options].some((o) => o.value === sc.paper)) paper.append(h('option', { value: sc.paper }, `${sc.paper} mm`));
  if (sc.paper) paper.value = sc.paper;
  if (title) $('#scan-title').value = sc.title || '';
}

function renderScan() {
  const sc = state.scan;
  const strip = $('#strip');
  const pages = sc?.pages || [];
  // The title is left alone while it is being typed.
  applyScanSettings(sc, { title: document.activeElement !== $('#scan-title') });
  strip.replaceChildren(...pages.map((p, i) => h('div', { class: 'thumb', 'data-page': p.id, 'aria-current': String(p.id === state.page), onclick: () => showPage(p.id) },
    h('img', { src: pageSrc(sc.id, p, 480), alt: t('scan.pageN', { n: i + 1 }) }),
    h('span', { class: 'thumb-n' }, String(i + 1)),
    h('div', { class: 'thumb-tools' },
      h('button', { type: 'button', title: t('scan.moveEarlier'), disabled: i === 0, onclick: (ev) => { ev.stopPropagation(); movePage(p.id, i - 1); } }, '‹'),
      h('button', { type: 'button', class: 'del', title: t('scan.removePage'), onclick: (ev) => { ev.stopPropagation(); removePage(p.id); } }, '×'),
      h('button', { type: 'button', title: t('scan.moveLater'), disabled: i === pages.length - 1, onclick: (ev) => { ev.stopPropagation(); movePage(p.id, i + 1); } }, '›')))));
  strip.hidden = pages.length === 0;
  showPage(pages.some((p) => p.id === state.page) ? state.page : pages.at(-1)?.id || null);
  $('#btn-scan').textContent = pages.length ? t('scan.addPage') : t('scan.button');
  $('#scan-after').hidden = pages.length === 0;
  $('#btn-download').href = sc ? documentHref(sc.id) : '#';
  $('#btn-file').hidden = !state.info?.paperless;
  $('#btn-email').hidden = !state.info?.email;
  $('#btn-copy').hidden = state.printers.length === 0;
  renderCopyMode();
  for (const el of [...$$('#scan-color button'), ...$$('#scan-dpi button'), ...$$('#scan-source button'), ...$$('#scan-sides button'), $('#scan-skip-blank'), $('#scan-paper')]) el.disabled = pages.length > 0;
  const skipped = $('#scan-skipped');
  skipped.hidden = !sc?.skipped_blank;
  if (sc?.skipped_blank) skipped.textContent = sc.skipped_blank === 1 ? t('scan.skipped.one') : t('scan.skipped.many', { n: sc.skipped_blank });
  const note = $('#scan-note');
  const filed = sc?.paperless;
  note.hidden = !filed;
  if (filed) {
    note.replaceChildren(filed.status === 'success' ? t('scan.filed') : filed.status === 'failure' ? t('scan.refused', { message: filed.message }) : filed.status === 'unknown' ? `${filed.message}. ` : t('scan.importing'),
      filed.url ? h('a', { href: filed.url, target: '_blank', rel: 'noopener' }, t('scan.openDoc')) : '');
  }
}

// documentHref downloads a scan in the chosen format: a PDF, or pictures
// (one, or a ZIP of one per page).
function documentHref(id) {
  const format = $('#scan-format').value;
  return `/api/v1/scans/${id}/document` + (format === 'pdf' ? '' : `?format=${format}`);
}

async function doScan(button) {
  await busy(button, async () => {
    $('#beam').hidden = false;
    try {
      if (!state.scan) {
        state.scan = await api('POST', '/scans', {
          scanner: $('#scan-scanner').value || '', source: scanSource(), duplex: !$('#scan-sides-wrap').hidden && getScanSides() === 'two', skip_blank: !$('#scan-blank-wrap').hidden && $('#scan-skip-blank').getAttribute('aria-pressed') === 'true', color: getScanColor(), resolution: Number(getScanDpi()), paper: $('#scan-paper').value, title: $('#scan-title').value.trim(),
        });
      } else {
        state.scan = await api('POST', `/scans/${state.scan.id}/pages`);
      }
      state.page = state.scan.pages.at(-1)?.id;
      history.replaceState(null, '', `#/scan/${state.scan.id}`);
    } finally {
      $('#beam').hidden = true;
    }
    renderScan();
    refreshScans();
  });
}

// presetSummary says in a few words what a preset does, for its button.
function presetSummary(p) {
  const parts = [];
  if (p.source === 'feeder') parts.push(p.duplex ? t('scan.preset.feederBoth') : t('scan.preset.feeder'));
  if (p.resolution) parts.push(`${p.resolution} dpi`);
  if (p.color === 'gray') parts.push(t('scan.color.gray'));
  parts.push(t('scan.preset.to.' + p.destination));
  return parts.join(' · ');
}

function renderPresets() {
  const list = state.presets || [];
  $('#scan-presets').hidden = list.length === 0;
  $('#preset-list').replaceChildren(...list.map((p) => h('button', { type: 'button', class: 'btn', 'data-preset': p.id, disabled: !!state.presetRun, onclick: (ev) => runPreset(ev.currentTarget, p) },
    p.name, h('small', {}, presetSummary(p)))));
}

// runPreset scans, builds the document and sends it where the preset says, in
// one request. The pages appear as they are scanned, through the scan events.
async function runPreset(button, preset) {
  if (state.scan) resetScan();
  await busy(button, async () => {
    $('#beam').hidden = false;
    state.presetRun = new Set(state.scans.map((s) => s.id));
    for (const b of $$('#preset-list button')) b.disabled = b !== button;
    let run;
    try {
      run = await api('POST', `/presets/${encodeURIComponent(preset.id)}/run`);
    } finally {
      state.presetRun = null;
      for (const b of $$('#preset-list button')) b.disabled = false;
      $('#beam').hidden = true;
      refreshScans().catch(() => {});
    }
    state.scan = run.scan;
    state.page = run.scan.pages.at(-1)?.id;
    history.replaceState(null, '', `#/scan/${run.scan.id}`);
    renderScan();
    const f = run.paperless;
    if (f?.status === 'success') toast(t('scan.filedToast'), { link: f.url && { href: f.url, text: t('scan.open') } });
    else if (f) toast(f.message || t('scan.importPending'));
    else if (run.email) toast(t('scan.emailedToast', { to: run.email.sent_to }));
    else toast(t('scan.preset.done', { name: preset.name }));
  });
}

async function removePage(pageId) {
  try {
    state.scan = await api('DELETE', `/scans/${state.scan.id}/pages/${pageId}`);
    renderScan();
  } catch (err) { toast(err.message, { bad: true }); }
}

async function movePage(pageId, to) {
  try {
    state.scan = await api('POST', `/scans/${state.scan.id}/pages/${pageId}/move`, { to });
    renderScan();
  } catch (err) { toast(err.message, { bad: true }); }
}

async function saveTitle() {
  const sc = state.scan;
  const title = $('#scan-title').value.trim();
  if (sc && title !== (sc.title || '')) state.scan = await api('PATCH', `/scans/${sc.id}`, { title });
}

async function fileScan(button) {
  const dlg = $('#dlg-file');
  if (!state.meta) state.meta = await api('GET', '/paperless').catch(() => null);
  const meta = state.meta || { tags: [], correspondents: [], document_types: [] };
  $('#file-title').value = $('#scan-title').value.trim();
  const fill = (id, list) => $(id).replaceChildren(...(list || []).map((x) => h('option', { value: x.name })));
  fill('#list-tags', meta.tags); fill('#list-correspondents', meta.correspondents); fill('#list-types', meta.document_types);
  $('#tag-suggest').replaceChildren(...(meta.tags || []).filter((t) => !t.name.startsWith('paperless-gpt')).slice(0, 12).map((t) => h('button', {
    type: 'button', class: 'chip', onclick: () => {
      const input = $('#file-tags');
      const have = input.value.split(',').map((s) => s.trim()).filter(Boolean);
      if (!have.includes(t.name)) input.value = [...have, t.name].join(', ');
    },
  }, t.name)));
  dlg.returnValue = 'cancel';
  dlg.showModal();
  const ok = await new Promise((resolve) => dlg.addEventListener('close', () => resolve(dlg.returnValue === 'ok'), { once: true }));
  if (!ok) return;
  await busy(button, async () => {
    await saveTitle();
    state.scan = await api('POST', `/scans/${state.scan.id}/paperless`, {
      title: $('#file-title').value.trim(), tags: $('#file-tags').value.split(',').map((s) => s.trim()).filter(Boolean),
      correspondent: $('#file-correspondent').value.trim(), document_type: $('#file-type').value.trim(), created: $('#file-date').value, wait: true,
    });
    const f = state.scan.paperless;
    if (f?.status === 'success') toast(t('scan.filedToast'), { link: f.url && { href: f.url, text: t('scan.open') } });
    else toast(f?.message || t('scan.importPending'), { bad: f?.status === 'failure' });
    state.meta = null;
    renderScan();
    refreshScans();
  });
}

async function emailScan(button) {
  const dlg = $('#dlg-email');
  if (!$('#email-to').value) $('#email-to').value = state.info?.email_to || '';
  $('#email-subject').value = $('#scan-title').value.trim();
  dlg.returnValue = 'cancel';
  dlg.showModal();
  const ok = await new Promise((resolve) => dlg.addEventListener('close', () => resolve(dlg.returnValue === 'ok'), { once: true }));
  if (!ok) return;
  await busy(button, async () => {
    await saveTitle();
    const res = await api('POST', `/scans/${state.scan.id}/email`, {
      to: $('#email-to').value.trim(), subject: $('#email-subject').value.trim(), message: $('#email-message').value,
    });
    toast(t('scan.emailedToast', { to: res.sent_to }));
  });
}

async function copyScan(button) {
  await busy(button, async () => {
    const gray = state.scan.color === 'gray';
    let body = { printer: copyPrinter()?.id, color: gray ? 'monochrome' : 'auto' };
    if (idCardMode()) body.layout = 'id-card';
    else if (!$('#copy-sides-wrap').hidden) body.duplex = getCopySides();
    let res;
    try { res = await api('POST', `/scans/${state.scan.id}/print`, body); }
    catch (err) {
      if (err.code !== 'confirmation_required') throw err;
      const ok = await confirmDialog(t('print.confirm.title'), t('scan.copyConfirm.text', { sheets: tp(err.details.sheets, 'unit.sheet.one', 'unit.sheet.many') }), t('scan.copyConfirm.ok'));
      if (!ok) return;
      res = await api('POST', `/scans/${state.scan.id}/print`, { ...body, confirm: true });
    }
    toast(res.message);
    await refreshAfterPrint();
  });
}

function resetScan() {
  state.scan = null; state.page = null;
  $('#scan-title').value = '';
  history.replaceState(null, '', '#/scan');
  renderScan();
  renderScanSource();
}

function currentScanner() {
  const id = $('#scan-scanner').value;
  return state.scanners.find((s) => s.id === id) || state.scanners.find((s) => s.default) || state.scanners[0];
}

function renderScanners() {
  const sel = $('#scan-scanner');
  const keep = sel.value;
  sel.replaceChildren(...state.scanners.map((s) => h('option', { value: s.id, selected: keep ? s.id === keep : s.default }, s.name + (s.online ? '' : t('print.printer.offline')))));
  $('#scan-scanner-wrap').hidden = state.scanners.length < 2;
  const s = currentScanner();
  renderScanSource();
  $('#btn-scan').disabled = !s?.online;
  $('#btn-scan').title = s?.online ? '' : t('scanner.unavailable');
}

function initScan() {
  $('#btn-scan').addEventListener('click', (ev) => doScan(ev.currentTarget));
  $('#scan-scanner').addEventListener('change', renderScanners);
  $('#btn-file').addEventListener('click', (ev) => fileScan(ev.currentTarget).catch((err) => toast(err.message, { bad: true })));
  $('#btn-email').addEventListener('click', (ev) => emailScan(ev.currentTarget).catch((err) => toast(err.message, { bad: true })));
  $('#btn-copy').addEventListener('click', (ev) => copyScan(ev.currentTarget));
  $('#btn-newscan').addEventListener('click', resetScan);
  $('#scan-skip-blank').addEventListener('click', (ev) => ev.currentTarget.setAttribute('aria-pressed', String(ev.currentTarget.getAttribute('aria-pressed') !== 'true')));
  $('#scan-idcard').addEventListener('click', (ev) => {
    ev.currentTarget.setAttribute('aria-pressed', String(ev.currentTarget.getAttribute('aria-pressed') !== 'true'));
    renderCopyMode();
  });
  $('#scan-title').addEventListener('change', () => saveTitle().catch((err) => toast(err.message, { bad: true })));
  $('#btn-download').addEventListener('click', () => { saveTitle().catch(() => {}); });
  $('#scan-format').addEventListener('change', () => { if (state.scan) $('#btn-download').href = documentHref(state.scan.id); });
  $('#adj-left').addEventListener('click', () => adjustPage({ rotate: (pageAdjust().rotate + 270) % 360 }));
  $('#adj-right').addEventListener('click', () => adjustPage({ rotate: (pageAdjust().rotate + 90) % 360 }));
  $('#adj-levels').addEventListener('click', () => adjustPage({ auto_levels: !pageAdjust().auto_levels }));
  $('#adj-brightness').addEventListener('change', (ev) => adjustPage({ brightness: Number(ev.target.value) }));
  $('#adj-contrast').addEventListener('change', (ev) => adjustPage({ contrast: Number(ev.target.value) }));
  $('#adj-trim').addEventListener('click', () => adjustPage({ trim: !pageAdjust().trim }));
  $('#adj-deskew').addEventListener('click', () => adjustPage({ deskew: !pageAdjust().deskew }));
  $('#adj-reset').addEventListener('click', () => adjustPage({ crop: undefined, trim: false, deskew: false, rotate: 0, auto_levels: false, brightness: 0, contrast: 0 }));
  initCropTool();
}

// ---- data --------------------------------------------------------------------

async function refreshDevices() {
  const [p, s] = await Promise.all([api('GET', '/printers'), api('GET', '/scanners')]);
  state.printers = p.printers; state.scanners = s.scanners;
  // Nothing is re-rendered while nothing changed, so an open menu or a
  // half-made choice survives the regular refresh.
  const key = JSON.stringify([p.printers, s.scanners]);
  if (key === state.devicesKey) return;
  state.devicesKey = key;
  renderHome(); renderPrintOptions(); renderScanners(); renderDevices();
}
async function refreshJobs() { state.jobs = (await api('GET', '/jobs?limit=30')).jobs; renderHome(); renderActivity(); }
async function refreshQueues() {
  state.queues = await Promise.all(state.printers.filter((printer) => !isRaw(printer)).map((printer) => api('GET', `/printers/${printer.id}/queue?limit=20`)
    .then((r) => ({ printer, jobs: r.jobs || [] }), (err) => ({ printer, jobs: [], error: err.message }))));
  renderQueues();
}
async function refreshScans() { state.scans = (await api('GET', '/scans?limit=30')).scans || []; renderHome(); renderActivity(); }

async function refreshAfterPrint() {
  try { await refreshJobs(); }
  catch { toast(t('print.refreshError'), { bad: true }); }
}

function listen() {
  const es = new EventSource('/api/v1/events');
  let jobTimer, scanTimer;
  es.addEventListener('job', () => { clearTimeout(jobTimer); jobTimer = setTimeout(() => { Promise.all([refreshJobs(), refreshDevices()]).catch(() => {}); }, 200); });
  const onScan = (ev) => {
    const e = JSON.parse(ev.data);
    if (state.presetRun && !state.scan && e.data?.via === 'web' && !state.presetRun.has(e.id)) {
      state.scan = e.data;
      history.replaceState(null, '', `#/scan/${e.id}`);
    }
    if (state.scan && e.id === state.scan.id && e.data) { state.scan = e.data; renderScan(); }
    clearTimeout(scanTimer); scanTimer = setTimeout(() => refreshScans().catch(() => {}), 200);
  };
  es.addEventListener('scan', onScan);
  es.addEventListener('scan.deleted', () => refreshScans().catch(() => {}));
}

// ---- routing -----------------------------------------------------------------

async function route() {
  const [, view = 'home', arg] = location.hash.split('/');
  const name = ['print', 'scan', 'activity', 'devices'].includes(view) ? view : 'home';
  for (const s of $$('.view')) s.hidden = s.id !== `view-${name}`;
  for (const a of $$('[data-view]')) {
    if (a.dataset.view === name) a.setAttribute('aria-current', 'page');
    else a.removeAttribute('aria-current');
  }
  document.title = t('title.' + name);
  if (name === 'scan' && arg && arg !== state.scan?.id) {
    try {
      state.scan = await api('GET', `/scans/${arg}`);
      state.page = state.scan.pages.at(-1)?.id || null;
      applyScanSettings(state.scan);
    } catch { state.scan = null; }
  }
  if (name === 'scan') renderScan();
  if (name === 'print') checkPrint();
  if (name === 'activity') refreshQueues().catch(() => {});
  if (name === 'devices' && !state.found) discover();
  window.scrollTo(0, 0);
}

function applyLocale() {
  applyTranslations();
  if (!state.print.file) {
    $('#drop-title').textContent = t('print.drop.title');
    $('#drop-hint').textContent = t('print.drop.hint');
  } else {
    $('#drop-hint').textContent = t('print.drop.selectedHint', { size: bytes(state.print.file.size) });
  }
  renderHome();
  renderPrintOptions();
  renderScanners();
  renderPresets();
  renderActivity();
  renderDevices();
  renderScan();
  checkPrint();
  const [, view = 'home'] = location.hash.split('/');
  const name = ['print', 'scan', 'activity', 'devices'].includes(view) ? view : 'home';
  document.title = t('title.' + name);
}

function initDevices() {
  $('#btn-discover').addEventListener('click', discover);
}

function initChrome() {
  const root = document.documentElement;
  const saved = localStorage.getItem('platen-theme');
  if (saved) root.dataset.theme = saved;
  const langSelect = $('#select-lang');
  langSelect.replaceChildren(...SUPPORTED_LOCALES.map((l) => h('option', { value: l.code }, l.label)));
  setLocale(getLocale());
  langSelect.value = getLocale();
  applyTranslations();
  langSelect.addEventListener('change', () => {
    setLocale(langSelect.value);
    applyLocale();
  });
  $('#btn-theme').addEventListener('click', () => {
    const dark = root.dataset.theme ? root.dataset.theme === 'dark' : matchMedia('(prefers-color-scheme: dark)').matches;
    root.dataset.theme = dark ? 'light' : 'dark';
    localStorage.setItem('platen-theme', root.dataset.theme);
  });
  $('#btn-connect').addEventListener('click', () => {
    const i = state.info;
    const auth = i.auth ? ' \\\n  --header "Authorization: Bearer <token>"' : '';
    $('#mcp-url').textContent = i.mcp_url;
    $('#mcp-claude').textContent = `claude mcp add --transport http platen ${i.mcp_url}${auth}`;
    $('#api-curl').textContent = `curl ${i.auth ? '-H "Authorization: Bearer <token>" ' : ''}-F file=@document.pdf -F copies=1 ${i.base_url}/api/v1/print`;
    const note = $('#connect-note');
    note.hidden = !i.trusted;
    note.textContent = i.trusted ? t('dlg.connect.trusted') : '';
    $('#dlg-connect').showModal();
  });
}

async function main() {
  initChrome(); initPrint(); initScan(); initDevices();
  window.addEventListener('hashchange', route);
  try {
    state.info = await api('GET', '/info');
    await Promise.all([refreshDevices(), refreshJobs(), refreshScans()]);
    api('GET', '/presets').then((r) => { state.presets = r.presets; renderPresets(); }).catch(() => {});
    if (state.info.paperless) api('GET', '/paperless').then((m) => { state.meta = m; renderHome(); }).catch(() => {});
  } catch (err) {
    toast(err.message, { bad: true });
  }
  await route();
  listen();
  setInterval(() => {
    if (document.hidden) return;
    refreshDevices().catch(() => {});
    if (!$('#view-activity').hidden) refreshQueues().catch(() => {});
  }, 15000);
}

main();
