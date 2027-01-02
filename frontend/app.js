import { hue, image } from './art.js';

const api = window.go.main.App;
const STATUS = { waiting: 'Needs you', busy: 'Working', idle: 'Idle', closed: 'Closed' };
const EMPTY = { waiting: 'No chat needs you.', busy: 'No chat is working.', idle: 'No idle chats.', closed: 'No chats closed in the last 7 days.' };
const SORTS = {
  newest: ['Last activity, newest first', (a, b) => b.lastActivity - a.lastActivity],
  oldest: ['Last activity, oldest first', (a, b) => a.lastActivity - b.lastActivity],
  title: ['Title', (a, b) => plain(a.title).localeCompare(plain(b.title))],
  project: ['Project', (a, b) => a.project.localeCompare(b.project) || b.lastActivity - a.lastActivity],
};
const APPS = { vscode: 'VS Code', paseo: 'Paseo' };
const MODES = { default: 'Ask before changes', acceptEdits: 'Accept edits', plan: 'Plan', bypassPermissions: 'Allow everything', auto: 'Auto', dontAsk: 'Do not ask' };

const $ = (id) => document.getElementById(id);
const board = $('board');
const search = $('search');
const details = $('details');
const form = $('settings-form');

let sessions = [];
let projects = new Map(); // folder -> project
let sounds = [];
let settings;
let hasToken = false;
let version;
let update = ''; // version of the update, if there is one
const cards = new Map(); // session ID -> card element
const opening = new Set();

// Small helpers

const plain = (title) => title.replace(/^[^\p{L}\p{N}]+/u, ''); // no emoji at the start
const number = new Intl.NumberFormat('en');
const short = new Intl.NumberFormat('en', { notation: 'compact', maximumSignificantDigits: 3 });
const dateTime = new Intl.DateTimeFormat('en-GB', { dateStyle: 'medium', timeStyle: 'short' });
const day = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short' });
const clock = new Intl.DateTimeFormat('en-GB', { timeStyle: 'short' });

function el(tag, props = {}, ...children) {
  const node = Object.assign(document.createElement(tag), props);
  node.append(...children.filter((c) => c !== null && c !== undefined));
  return node;
}

function icon(name) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  const use = document.createElementNS('http://www.w3.org/2000/svg', 'use');
  use.setAttribute('href', `#i-${name}`);
  svg.setAttribute('aria-hidden', 'true');
  svg.append(use);
  return svg;
}

function ago(ms) {
  const min = Math.floor((Date.now() - ms) / 60000);
  if (min < 1) return 'now';
  if (min < 60) return `${min} min`;
  if (min < 24 * 60) return `${Math.floor(min / 60)} h`;
  return `${Math.floor(min / 60 / 24)} d`;
}

const since = (ms) => (Date.now() - ms < 60000 ? 'Just now' : `${ago(ms)} ago`);

function startTime(ms) {
  const days = Math.round((new Date().setHours(0, 0, 0, 0) - new Date(ms).setHours(0, 0, 0, 0)) / 864e5);
  if (days > 300) return dateTime.format(ms);
  return `${['Today', 'Yesterday'][days] ?? day.format(ms)} at ${clock.format(ms)}`;
}

/** "claude-opus-5-6" -> "Opus 5.6". An ID with another form does not change. */
function modelName(id) {
  const [, name, major, minor] = id.match(/^claude-([a-z]+)-(\d{1,2})(?:-(\d{1,2}))?(?:-\d{8})?$/) ?? [];
  return name ? `${name[0].toUpperCase()}${name.slice(1)} ${minor ? `${major}.${minor}` : major}` : id;
}

let messageTimer;
function showMessage(text) {
  $('message').textContent = text;
  $('message').hidden = !text;
  clearTimeout(messageTimer);
  if (text) messageTimer = setTimeout(() => showMessage(''), 10000);
}

const errorText = (e) => String(e?.message ?? e);

async function save() {
  try {
    await api.SaveSettings(settings);
    return true;
  } catch (e) {
    showMessage(`Could not save the settings: ${errorText(e)}`);
    return false;
  }
}

// Board

const inFilter = (s) => settings.columns.includes(s.status) && settings.sources.includes(s.source) && (!settings.projects.length || settings.projects.includes(s.projectDir));

function visibleSessions() {
  const words = search.value.toLowerCase().split(/\s+/).filter(Boolean);
  return sessions
    .filter(inFilter)
    .filter((s) => words.every((w) => `${s.title} ${s.project} ${APPS[s.source]} ${s.id}`.toLowerCase().includes(w)))
    .sort(SORTS[settings.sort][1]);
}

// While the user moves the mouse on the board, no card changes its place. Otherwise a card
// can move away just before the click. The cards still show their new status and text.
const HOLD_MS = 10000; // a mouse that only rests on the board must not stop it
let holdTimer;
let mouseAt = '';
let shownView = ''; // filter, search and sort of the cards on the board

function hold(e) {
  // The browser can also send this event when the page changes below a mouse that does not move.
  const at = `${e.screenX},${e.screenY}`;
  if (e.type === 'pointermove' && at === mouseAt) return;
  mouseAt = at;
  clearTimeout(holdTimer);
  holdTimer = setTimeout(release, HOLD_MS);
}

function release() {
  clearTimeout(holdTimer);
  holdTimer = undefined;
  render();
}

function render() {
  const visible = visibleSessions();
  const view = JSON.stringify([settings.columns, settings.sources, settings.projects, settings.sort, search.value]);
  const held = holdTimer && view === shownView; // a change by the user always shows at once
  shownView = view;
  const shown = Object.keys(STATUS).filter((status) => settings.columns.includes(status));

  if ([...board.children].map((c) => c.dataset.status).join() !== shown.join()) {
    board.replaceChildren(...shown.map((status) => {
      const column = el('section', { className: 'column' }, el('h2', {}, STATUS[status], el('span')), el('div', { className: 'cards' }));
      column.dataset.status = status;
      return column;
    }));
  }
  const focused = document.activeElement?.closest?.('.card')?.dataset.id;
  for (const column of board.children) {
    const { status } = column.dataset;
    const group = visible.filter((s) => s.status === status);
    column.querySelector('h2 span').textContent = group.length;
    if (held) continue;
    const nodes = group.length ? group.map(card) : [emptyColumn(status)];
    const box = column.querySelector('.cards');
    // Keep the elements that are already correct, so nothing flickers.
    if (nodes.length !== box.children.length || nodes.some((n, i) => n !== box.children[i])) box.replaceChildren(...nodes);
  }
  if (held) for (const s of sessions) if (cards.has(s.id)) card(s);
  const ids = new Set(sessions.map((s) => s.id));
  for (const id of cards.keys()) if (!ids.has(id)) cards.delete(id);
  if (focused && !document.activeElement.closest?.('.card')) focusCard(cards.get(focused));
  renderFilterCount();
  if (!held) renderHiddenWaiting(); // this line moves the board down
  renderMuted();
}

const emptyNodes = {};
function emptyColumn(status) {
  const node = (emptyNodes[status] ??= el('p', { className: 'none' }));
  const text = search.value || settings.projects.length || settings.sources.length < 2 ? 'No match.' : EMPTY[status];
  if (node.textContent !== text) node.textContent = text;
  return node;
}

function card(s) {
  let node = cards.get(s.id);
  const project = projects.get(s.projectDir);
  const state = JSON.stringify([s.title, s.project, s.source, s.status, s.detail, ago(s.lastActivity), settings.cardStyle, project, opening.has(s.id)]);
  if (node?.dataset.state === state) return node;
  if (!node) {
    node = el('article');
    node.dataset.id = s.id;
    cards.set(s.id, node);
  }
  const focused = node.contains(document.activeElement) && [...node.children].indexOf(document.activeElement);
  node.dataset.state = state;
  node.className = `card ${s.status}`;
  decorate(node, project, s.status === 'waiting');
  const main = el('button', { className: 'main', dir: 'auto', onclick: () => openChat(s.id) }, el('span', { textContent: s.title }));
  const info = el('button', { className: 'icon show-details', title: 'Show details', ariaLabel: `Show details: ${s.title}`, onclick: () => showDetails(s.id) }, icon('info'));
  const parts = [main, info];
  if (s.status === 'busy') parts.push(el('div', { className: 'bar' }));
  const about = opening.has(s.id) ? 'Opening…' : [s.project, s.source === 'paseo' && 'Paseo', s.detail].filter(Boolean).join(', ');
  parts.push(el('div', { className: 'meta' }, el('span', { textContent: about, title: s.folder }), el('time', { textContent: ago(s.lastActivity) })));
  if (settings.cardStyle === 'image') parts.push(el('div', { className: 'art', innerHTML: image(project) }));
  node.replaceChildren(...parts);
  if (focused !== false) node.children[focused]?.focus({ preventScroll: true });
  return node;
}

/** Gives a card or a preview the color of its project. */
function decorate(node, project, waiting) {
  if (settings.cardStyle !== 'plain' && !waiting) node.style.setProperty('--art', hue(project));
  else node.style.removeProperty('--art');
  node.classList.toggle('colored', settings.cardStyle === 'color');
  node.classList.toggle('pictured', settings.cardStyle === 'image');
}

async function openChat(id) {
  if (opening.has(id)) return;
  opening.add(id);
  showMessage('');
  render();
  try {
    await api.Open(id);
  } catch (e) {
    showMessage(`Could not open the chat: ${errorText(e)}`);
  }
  opening.delete(id);
  render();
}

// Details

let detailsID;
let technicalOpen = false;

async function showDetails(id) {
  detailsID = id;
  try {
    renderDetails(await api.Details(id));
    if (!details.open) {
      details.showModal();
      details.querySelector('.scroll').focus({ preventScroll: true });
    }
  } catch (e) {
    showMessage(`Could not read the chat: ${errorText(e)}`);
  }
}

function section(title, text) {
  return text ? [el('h2', { textContent: title }), el('p', { className: 'text', dir: 'auto', textContent: text })] : [];
}

function pendingTool(tool) {
  const box = el('div', { className: 'ask' });
  if (tool.name === 'AskUserQuestion' && Array.isArray(tool.input?.questions)) {
    for (const q of tool.input.questions) {
      box.append(el('p', { dir: 'auto' }, el('b', { textContent: q.question })), el('ul', {}, ...(q.options ?? []).map((o) => el('li', { dir: 'auto' }, el('b', { textContent: o.label }), o.description ? `: ${o.description}` : null))));
    }
    return box;
  }
  const { command, file_path: file, url, plan, description } = tool.input ?? {};
  box.append(el('p', {}, 'Claude uses ', el('b', { textContent: tool.name })));
  if (description) box.append(el('p', { textContent: description }));
  box.append(el('pre', { textContent: command ?? file ?? url ?? plan ?? JSON.stringify(tool.input, null, 2) }));
  return box;
}

/** A path on one line. When it is too long, the start gets shorter, not the last folder. */
function path(full) {
  const text = full.replace(/^\/Users\/[^/]+/, '~');
  const cut = text.lastIndexOf('/') + 1;
  const parts = cut > 5 ? [text.slice(0, cut), text.slice(cut)] : [text];
  return el('span', { className: 'path', title: full }, ...parts.map((part) => el('span', { textContent: part })));
}

const rows = (list) => list.filter(([, value]) => value).flatMap(([name, value]) => [el('dt', { textContent: name }), el('dd', {}, value)]);

function renderDetails(d) {
  const scroll = details.querySelector('.scroll')?.scrollTop ?? 0;
  const same = details.dataset.id === d.id;
  const focus = same && document.activeElement?.dataset?.focus;
  details.dataset.id = d.id;

  const button = (focusName, className, props, ...children) => {
    const node = el('button', { className, ...props }, ...children);
    node.dataset.focus = focusName;
    return node;
  };
  const copy = (label, text) => button(label, 'small', {
    textContent: label,
    onclick: async (e) => {
      await window.runtime.ClipboardSetText(text);
      e.target.textContent = 'Copied';
    },
  });

  const text = el('div', {},
    el('div', { className: `status ${d.status}` }, icon(d.status), d.detail ? `${STATUS[d.status]}: ${d.detail}` : STATUS[d.status]),
    ...(d.pending?.length ? [el('h2', { textContent: d.status === 'waiting' ? 'Claude waits for this' : 'In progress' }), ...d.pending.map(pendingTool)] : []),
    ...section('Background agents', (d.agents ?? []).join('\n')),
    ...section('Last message from Claude', d.lastReply),
    ...section('Your last message', d.lastPrompt),
    ...section('Your first message', d.firstPrompt === d.lastPrompt ? '' : d.firstPrompt),
  );
  const copyIcon = (label, text) => button(label, 'icon', {
    title: label,
    ariaLabel: label,
    onclick: async (e) => {
      const node = e.currentTarget;
      await window.runtime.ClipboardSetText(text);
      node.replaceChildren(icon('check'));
      node.ariaLabel = node.title = 'Copied';
    },
  }, icon('copy'));

  const place = el('div', { className: 'place' },
    button('folder', 'folder', { title: `Show in Finder: ${d.folder}`, onclick: () => api.ShowFolder(d.id).catch((e) => showMessage(errorText(e))) },
      icon('projects'), el('span', {}, el('b', { textContent: d.project }), path(d.folder)), icon('open')),
    d.branch ? el('div', { className: 'ref', title: 'Branch' }, icon('branch'), el('span', { textContent: d.branch })) : null,
    ...(d.pullRequests ?? []).map((p) => el('div', { className: 'ref' }, icon('pull'), button(p.url, 'link', { textContent: `${p.repository} #${p.number}`, onclick: () => window.runtime.BrowserOpenURL(p.url) }))));

  const activity = el('time', { textContent: since(d.lastActivity), title: dateTime.format(d.lastActivity) });
  activity.dataset.since = d.lastActivity;
  const facts = rows([
    ['Last activity', activity],
    ['Started', d.startedAt && el('span', { textContent: startTime(d.startedAt), title: dateTime.format(d.startedAt) })],
    ['Model', d.model && el('span', { textContent: modelName(d.model) + (d.effort ? `, ${d.effort} effort` : ''), title: d.model })],
    ['Permissions', d.permissionMode && el('span', { className: d.permissionMode === 'bypassPermissions' ? 'risk' : '', textContent: MODES[d.permissionMode] ?? d.permissionMode })],
    ['Workspace', d.workspace],
  ]);

  const numbers = [
    ['Your messages', d.prompts && number.format(d.prompts)],
    ['Tool uses', d.toolCalls && number.format(d.toolCalls)],
    ['Context tokens', d.contextTokens && short.format(d.contextTokens), number.format(d.contextTokens)],
    ['Cost', d.costUsd && `$${d.costUsd.toFixed(2)}`],
    ['Lines changed', (d.linesAdded || d.linesRemoved) && `+${number.format(d.linesAdded)} −${number.format(d.linesRemoved)}`],
  ].filter(([, value]) => value);

  const summary = el('summary', {}, icon('chevron'), 'Technical details');
  summary.dataset.focus = 'technical';
  const technical = el('details', { className: 'technical', open: technicalOpen, ontoggle: (e) => { technicalOpen = e.target.open; } }, summary,
    el('dl', { className: 'facts' }, ...rows([
      ['Claude Code', d.version],
      ['Process ID', d.pid && String(d.pid)],
      ['Chat ID', el('span', { className: 'copy' }, el('span', { className: 'cut', textContent: d.id, title: d.id }), copyIcon('Copy chat ID', d.id))],
      ['Folder', el('span', { className: 'copy' }, path(d.folder), copyIcon('Copy folder path', d.folder))],
      ['Record', d.transcript && el('span', { className: 'copy' }, path(d.transcript), copyIcon('Copy record path', d.transcript))],
    ])));

  const side = el('div', { className: 'side' },
    place,
    el('dl', { className: 'facts' }, ...facts),
    numbers.length ? el('dl', { className: 'numbers' }, ...numbers.map(([name, value, title = '']) => el('div', { title, className: value.length > 9 ? 'wide' : '' }, el('dt', { textContent: name }), el('dd', { textContent: value })))) : null,
    copy('Copy resume command', `cd '${d.folder.replaceAll("'", "'\\''")}' && claude --resume ${d.id}`),
    technical);

  details.replaceChildren(
    el('div', { className: 'top' },
      el('h1', { id: 'details-title', dir: 'auto', textContent: d.title }),
      button('open', 'primary', { onclick: () => { details.close(); openChat(d.id); } }, icon('open'), `Open in ${APPS[d.source]}`),
      button('close', 'icon', { ariaLabel: 'Close', onclick: () => details.close() }, icon('close'))),
    el('div', { className: 'scroll', tabIndex: -1 }, el('div', { className: 'info' }, text, side)));
  if (same) details.querySelector('.scroll').scrollTop = scroll;
  // By default the text has the focus, so the up and down keys scroll it.
  (focus ? details.querySelector(`[data-focus="${CSS.escape(focus)}"]`) : details.querySelector('.scroll'))?.focus({ preventScroll: true });
}

function neighbour(step) {
  const ids = [...board.querySelectorAll('.card')].map((c) => c.dataset.id);
  const i = ids.indexOf(detailsID);
  if (ids.length) showDetails(ids[(i + step + ids.length) % ids.length]);
}

// Menus

function check(type, name, label, checked, count, onchange) {
  return el('label', {}, el('input', { type, name, checked, onchange }), el('span', { textContent: label }), count === null ? null : el('span', { className: 'count', textContent: count }));
}

function applyFilter(change) {
  Object.assign(settings, change);
  render();
  save();
}

const clearFilters = () => applyFilter({ columns: ['waiting', 'busy', 'idle'], projects: [], sources: Object.keys(APPS) });

function renderFilterMenu() {
  const toggle = (list, value) => (list.includes(value) ? list.filter((x) => x !== value) : [...list, value]);
  $('filter-menu').replaceChildren(
    el('h2', { textContent: 'Status' }),
    ...Object.entries(STATUS).map(([status, label]) => check('checkbox', '', label, settings.columns.includes(status), sessions.filter((s) => s.status === status).length, (e) => {
      const columns = toggle(settings.columns, status);
      if (columns.length) applyFilter({ columns });
      else e.target.checked = true; // one column must stay
    })),
    el('h2', { textContent: 'App' }),
    ...Object.entries(APPS).map(([source, label]) => check('checkbox', '', label, settings.sources.includes(source), sessions.filter((s) => s.source === source).length, (e) => {
      const sources = toggle(settings.sources, source);
      if (sources.length) applyFilter({ sources });
      else e.target.checked = true; // one app must stay
    })),
    el('h2', { textContent: 'Project' }),
    ...[...projects.values()].map(({ dir, name }) => {
      const node = check('checkbox', '', name, settings.projects.includes(dir), sessions.filter((s) => s.projectDir === dir).length, () => applyFilter({ projects: toggle(settings.projects, dir) }));
      node.title = dir;
      return node;
    }),
    el('hr'),
    el('button', { textContent: 'Clear filters', onclick: () => { clearFilters(); renderFilterMenu(); } }),
  );
}

function renderFilterCount() {
  const n = settings.projects.length + (settings.sources.length < 2 ? 1 : 0) + (['waiting', 'busy', 'idle'].every((c) => settings.columns.includes(c)) ? 0 : 1);
  $('filter-count').hidden = !n;
  $('filter-count').textContent = n;
}

/** A chat that needs the user must not stay unseen because of a filter. */
function renderHiddenWaiting() {
  const n = sessions.filter((s) => s.status === 'waiting' && !inFilter(s)).length;
  const text = n === 1 ? '1 chat that needs you is hidden by the filter.' : `${n} chats that need you are hidden by the filter.`;
  const note = $('hidden-waiting');
  const label = note.querySelector('span');
  if (label.textContent !== text) label.textContent = text;
  note.hidden = !n;
}

function renderMuted() {
  const { muted } = settings;
  const button = $('mute-button');
  button.ariaPressed = muted;
  button.title = muted ? 'Muted: no sounds, notifications and Telegram messages. Click to turn them on (M).' : 'Mute sounds, notifications and Telegram messages (M)';
  button.querySelector('use').setAttribute('href', muted ? '#i-muted' : '#i-bell');
  button.querySelector('span').hidden = !muted;
}

function renderSortMenu() {
  $('sort-menu').replaceChildren(...Object.entries(SORTS).map(([key, [label]]) => check('radio', 'sort', label, settings.sort === key, null, () => {
    settings.sort = key;
    render();
    save();
  })));
}

for (const [menu, button, fill] of [['filter-menu', 'filter-button', renderFilterMenu], ['sort-menu', 'sort-button', renderSortMenu], ['more-menu', 'more-button', () => {}]]) {
  $(menu).addEventListener('beforetoggle', (e) => {
    if (e.newState !== 'open') return;
    fill();
    $(menu).style.right = `${Math.max(8, innerWidth - $(button).getBoundingClientRect().right)}px`;
  });
  $(menu).addEventListener('toggle', (e) => {
    if (e.newState === 'open') ($(menu).querySelector(':checked') ?? $(menu).querySelector('input, button'))?.focus();
  });
}

function setTheme(theme) {
  settings.theme = theme;
  document.documentElement.style.colorScheme = theme === 'system' ? 'light dark' : theme;
  document.querySelector(`[name=theme][value=${theme}]`).checked = true;
}

// Projects

function setProjects(list) {
  projects = new Map(list.map((p) => [p.dir, p]));
  // A project without chats is not in the list, so its filter cannot be turned off there.
  settings.projects = settings.projects.filter((dir) => projects.has(dir));
}

let shownProjects = '';

function renderProjects() {
  const chats = (dir) => {
    const mine = sessions.filter((s) => s.projectDir === dir);
    const parts = Object.entries(STATUS).map(([status, label]) => [mine.filter((s) => s.status === status).length, label.toLowerCase()]);
    return parts.filter(([n]) => n).map(([n, label]) => `${n} ${label}`).join(', ');
  };
  // A project without chats is there because the user added it. Its first chat opens in VS Code.
  const lastApp = (dir) => APPS[sessions.filter((s) => s.projectDir === dir).sort(SORTS.newest[1])[0]?.source];
  const rows = [...projects.values()].map((p) => [p, chats(p.dir), lastApp(p.dir)]);
  const state = JSON.stringify([rows, settings.cardStyle, settings.sound]);
  $('all-sound').textContent = settings.sound ? `Same sound for all: ${settings.sound}` : EACH_SOUND;
  if (state === shownProjects) return;
  // The open menu belongs to a button in the list, so the button must stay.
  if ($('sound-menu').matches(':popover-open') && $('project-list').contains(soundOpener)) return;
  shownProjects = state;
  const list = $('project-list');
  const focus = list.contains(document.activeElement) && document.activeElement.dataset.focus;

  list.replaceChildren(...rows.map(([p, summary, app]) => {
    const kind = settings.cardStyle === 'color' ? 'color' : 'image';
    const preview = el('div', { className: 'thumb' }, kind === 'image' ? el('div', { className: 'art', innerHTML: image(p) }) : null);
    preview.style.setProperty('--art', hue(p));
    preview.classList.toggle('colored', kind === 'color');
    const name = el('button', { textContent: p.name, title: 'Show only this project on the board', onclick: () => showOnly(p.dir) });
    const sound = settings.sound ? null : el('button', { className: 'icon', title: `Sound: ${p.sound}`, ariaLabel: `Sound of ${p.name}: ${p.sound}`, popoverTargetElement: $('sound-menu'), onclick: () => { soundOpener = sound; soundDir = p.dir; } }, icon('sound'));
    const again = el('button', { className: 'icon again', title: `New ${kind}`, ariaLabel: `New ${kind} for ${p.name}`, onclick: () => changeProject(p.dir, () => api.NewProjectImage(p.dir), (project) => { project.image += 1; }) }, icon('again'));
    preview.append(again);
    const remove = app ? null : el('button', { className: 'small', textContent: 'Remove', title: 'Remove this project from the list. The folder stays.', ariaLabel: `Remove ${p.name} from the list`, onclick: () => removeProject(p.dir) });
    const chatApp = app ?? APPS.vscode;
    const chat = el('button', { className: 'small strong', textContent: 'New chat', title: `Open a new chat in ${chatApp}`, ariaLabel: `New chat for ${p.name} in ${chatApp}`, onclick: () => newChat(p.dir, chat) });
    for (const [key, node] of Object.entries({ name, sound, again, remove, chat })) if (node) node.dataset.focus = `${key} ${p.dir}`;
    return el('li', {}, preview, el('div', { className: 'about' }, name, el('p', { textContent: app ? `${summary}. Last used: ${app}` : 'No chats yet' }), el('p', { textContent: p.dir, title: p.dir })), el('span', { className: 'group' }, sound, remove, chat));
  }));
  if (!rows.length) list.append(el('p', { className: 'none', textContent: 'A project appears here when it has a chat, or when you add it.' }));
  if (focus) list.querySelector(`[data-focus="${CSS.escape(focus)}"]`)?.focus({ preventScroll: true });
}

// The sound menu is for one project, or for all when soundDir is empty.
// It stays open after a click, so the user can try many sounds.
const EACH_SOUND = 'Different sound for each project';
let soundOpener;
let soundDir = '';

$('all-sound').onclick = () => { soundOpener = $('all-sound'); soundDir = ''; };

function renderSoundMenu() {
  const now = soundDir ? projects.get(soundDir)?.sound : settings.sound;
  const item = (sound, label = sound) => {
    const node = check('radio', 'sound', label, sound === now, null, () => setSound(soundDir, sound));
    if (sound) node.firstChild.onclick = () => api.PlaySound(sound); // also when it is already selected
    return node;
  };
  const sorted = [...sounds].sort();
  $('sound-menu').replaceChildren(
    ...(soundDir ? [] : [item('', EACH_SOUND)]),
    el('h2', { textContent: 'Tunes' }), ...sorted.filter((s) => s.includes(' ')).map((s) => item(s)),
    el('h2', { textContent: 'macOS' }), ...sorted.filter((s) => !s.includes(' ')).map((s) => item(s)),
  );
}

async function setSound(dir, sound) {
  if (dir) return changeProject(dir, () => api.SetProjectSound(dir, sound), (project) => { project.sound = sound; });
  const old = settings.sound;
  settings.sound = sound;
  if (!await save()) {
    settings.sound = old;
    $('sound-menu').hidePopover(); // it shows the sound that was not saved
  }
  renderProjects();
}

$('sound-menu').addEventListener('beforetoggle', (e) => {
  soundOpener.classList.toggle('on', e.newState === 'open');
  if (e.newState !== 'open') return;
  renderSoundMenu();
  // Below the button, or above it when there is more space.
  const r = soundOpener.getBoundingClientRect();
  const below = innerHeight - r.bottom;
  const up = below < 320 && r.top > below;
  Object.assign($('sound-menu').style, {
    top: up ? 'auto' : `${r.bottom + 4}px`,
    bottom: up ? `${innerHeight - r.top + 4}px` : 'auto',
    right: `${innerWidth - Math.max(r.right, 278)}px`, // 270 wide, 8 from the edge
    maxHeight: `${Math.min(400, (up ? r.top : below) - 12)}px`,
  });
});
$('sound-menu').addEventListener('toggle', (e) => {
  if (e.newState === 'open') ($('sound-menu').querySelector(':checked') ?? $('sound-menu').querySelector('input')).focus();
  else renderProjects();
});
$('projects').addEventListener('close', () => $('sound-menu').hidePopover());

async function changeProject(dir, request, apply) {
  try {
    await request();
    apply(projects.get(dir)); // a live update can replace the objects
  } catch (e) {
    showMessage(`Could not change the project: ${errorText(e)}`);
  }
  renderProjects();
  render();
}

async function addProject() {
  try {
    const dir = await api.AddProject();
    if (!dir) return; // the user closed the dialog
    await reloadProjects();
    const name = $('project-list').querySelector(`[data-focus="${CSS.escape(`name ${dir}`)}"]`);
    name?.focus();
    name?.scrollIntoView({ block: 'nearest' });
  } catch (e) {
    $('projects').close(); // the message is behind the panel
    showMessage(`Could not add the project: ${errorText(e)}`);
  }
}

async function removeProject(dir) {
  try {
    await api.RemoveProject(dir);
    await reloadProjects();
  } catch (e) {
    $('projects').close();
    showMessage(`Could not remove the project: ${errorText(e)}`);
  }
}

async function reloadProjects() {
  setProjects((await api.State()).projects);
  renderProjects();
  render();
}

async function newChat(dir, button) {
  button.disabled = true;
  try {
    await api.NewChat(dir);
    $('projects').close();
  } catch (e) {
    $('projects').close(); // the message is behind the panel
    showMessage(`Could not open a new chat: ${errorText(e)}`);
  }
  button.disabled = false;
}

function showOnly(dir) {
  $('projects').close();
  settings.projects = [dir];
  render();
  save();
}

function showProjects() {
  for (const d of document.querySelectorAll('dialog[open]')) d.close();
  renderProjects();
  $('projects').showModal();
}

// Settings

const read = (name) => name.split('.').reduce((o, key) => o[key], settings);
function write(name, value) {
  const keys = name.split('.');
  const last = keys.pop();
  keys.reduce((o, key) => o[key], settings)[last] = value;
}

function fillSettings() {
  for (const input of form.querySelectorAll('[name]')) {
    const value = read(input.name);
    if (input.type === 'checkbox') input.checked = value;
    else if (input.type === 'radio') input.checked = input.value === value;
    else input.value = value;
  }
  fillMute();
  $('telegram-fields').hidden = !settings.telegram.enabled;
  fillToken();
}

function fillToken() {
  $('token').placeholder = hasToken ? 'Saved in the keychain' : '123456:ABC…';
}

// The settings have seconds; the window shows full minutes as minutes.
function fillMute() {
  const secs = settings.minWorkSecs;
  const unit = $('mute-unit');
  if (secs) unit.value = secs % 60 ? 1 : 60;
  const time = secs / unit.value;
  $('mute-time').value = time;
  unit.options[0].text = time === 1 ? 'second' : 'seconds';
  unit.options[1].text = time === 1 ? 'minute' : 'minutes';
}

function telegramState(text, bad = false) {
  $('telegram-state').textContent = text;
  $('telegram-state').classList.toggle('bad', bad);
}

function showPanel(id) {
  for (const d of document.querySelectorAll('dialog[open]')) d.close();
  $(id).showModal();
}

const showAbout = () => showPanel('about');
const showNews = () => showPanel('news');

function updateState(text, bad = false) {
  $('update-state').textContent = text;
  $('update-state').classList.toggle('bad', bad);
}

function renderUpdate() {
  const own = version === 'dev';
  $('version').textContent = own ? 'Your own build, without updates' : `Version ${version}`;
  $('about-version').textContent = own ? 'Your own build' : `Version ${version}`;
  $('update-button').hidden = !update;
  $('update-button').title = `Install version ${update} and restart Sarban`;
  $('check-update').hidden = own;
  $('check-update').dataset.action = update ? 'install-update' : 'check-update';
  $('check-update').textContent = update ? `Update to ${update} and restart` : 'Check for updates';
}

async function showSettings() {
  for (const d of document.querySelectorAll('dialog[open]')) d.close();
  try {
    const state = await api.State();
    hasToken = state.hasToken;
    telegramState(settings.telegram.enabled ? state.telegramError : '', true);
  } catch (e) {
    showMessage(errorText(e));
  }
  fillSettings();
  $('settings').showModal();
}

// From the menus: shows the part of the settings with the result.
async function showUpdates() {
  await showSettings();
  $('update-state').scrollIntoView({ block: 'end' });
  if (version !== 'dev' && !$('check-update').disabled) ACTIONS['check-update']();
}

form.addEventListener('submit', (e) => e.preventDefault());
form.addEventListener('change', async (e) => {
  const input = e.target;
  const mute = input.id === 'mute-time' || input.id === 'mute-unit';
  const name = mute ? 'minWorkSecs' : input.name;
  if (!name) return;
  if (!input.checkValidity()) return fillSettings(); // for example an empty number
  const old = read(name);
  const value = mute ? Math.round($('mute-time').value * $('mute-unit').value) : input.type === 'checkbox' ? input.checked : 'number' in input.dataset ? Number(input.value) : input.value.trim();
  write(name, value);
  try {
    await api.SaveSettings(settings);
    if (name.startsWith('telegram.')) telegramState(name !== 'telegram.chatId' ? '' : value ? 'Chat ID saved.' : 'The chat ID is removed.');
  } catch (error) {
    write(name, old);
    if (name.startsWith('telegram.')) telegramState(errorText(error), true);
    else showMessage(errorText(error));
  }
  fillSettings();
  render();
  if (name === 'soundVolume') api.PlaySound(settings.sound || sounds[0]);
});

const ACTIONS = {
  settings: showSettings,
  projects: showProjects,
  'add-project': addProject,
  shortcuts: () => $('shortcuts').showModal(),
  about: showAbout,
  news: showNews,
  updates: showUpdates,
  'clear-filters': clearFilters,
  async mute() {
    settings.muted = !settings.muted;
    render();
    if (await save()) return;
    settings.muted = !settings.muted;
    render();
  },
  github: () => window.runtime.BrowserOpenURL('https://github.com/mort3za/sarban'),
  'test-notification': () => api.TestNotification(),
  async 'save-token'() {
    telegramState('Checking the token…');
    const name = await api.SetToken($('token').value.trim());
    hasToken = Boolean(name);
    $('token').value = '';
    fillToken(); // not all fields: the user can be typing the chat ID now
    telegramState(name ? `Connected to @${name}.` : 'The token is removed.');
  },
  async 'find-chat'() {
    telegramState('Send “hello” to your bot in Telegram now. Waiting up to 30 seconds…');
    const button = form.querySelector('[data-action=find-chat]');
    button.disabled = true; // Telegram stops the first search when a second one starts
    try {
      settings.telegram.chatId = await api.FindTelegramChat();
    } finally {
      button.disabled = false;
    }
    await api.SaveSettings(settings);
    fillSettings();
    telegramState('Found your chat.');
  },
  async 'test-telegram'() {
    telegramState('Sending…');
    await api.TestTelegram();
    telegramState('Sent. Look at Telegram.');
  },
  async 'check-update'() {
    $('check-update').disabled = true;
    updateState('Checking…');
    try {
      update = await api.CheckUpdate();
      updateState(update ? '' : 'You have the newest version.');
    } catch (e) {
      updateState(errorText(e), true);
    }
    $('check-update').disabled = false;
    renderUpdate();
  },
  async 'install-update'() {
    const buttons = [$('update-button'), $('check-update')];
    for (const b of buttons) b.disabled = true;
    updateState('Downloading the update. Sarban restarts when it is ready.');
    try {
      await api.InstallUpdate(); // then the app closes
    } catch (e) {
      updateState(errorText(e), true);
      if (!$('settings').open) showMessage(errorText(e));
      for (const b of buttons) b.disabled = false;
    }
  },
};

document.addEventListener('click', async (e) => {
  if (e.target.closest('[data-close]')) e.target.closest('dialog').close();
  if (e.target.matches('dialog')) {
    const r = e.target.getBoundingClientRect();
    if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) e.target.close();
  }
  const action = e.target.closest('[data-action]')?.dataset.action;
  if (!action) return;
  $('more-menu').hidePopover();
  try {
    await ACTIONS[action]();
  } catch (error) {
    telegramState(errorText(error), true);
  }
});
$('theme').addEventListener('change', (e) => {
  setTheme(e.target.value);
  save();
});

// Keyboard

function focusCard(node) {
  node?.querySelector('.main').focus();
  node?.scrollIntoView({ block: 'nearest' });
}

function moveFocus(key) {
  const all = [...board.querySelectorAll('.card')];
  const current = document.activeElement?.closest?.('.card');
  if (!current) return focusCard(all[0]);
  const from = current.getBoundingClientRect();
  const vertical = key === 'ArrowUp' || key === 'ArrowDown';
  const sign = key === 'ArrowDown' || key === 'ArrowRight' ? 1 : -1;
  let best;
  let bestScore = Infinity;
  for (const node of all) {
    const r = node.getBoundingClientRect();
    const ahead = sign * (vertical ? r.top - from.top : r.left - from.left);
    const aside = Math.abs(vertical ? r.left - from.left : r.top - from.top);
    // Up and down stay in the same column of cards.
    if (node === current || ahead < 5 || (vertical && aside > 5)) continue;
    if (ahead + aside * 2 < bestScore) [best, bestScore] = [node, ahead + aside * 2];
  }
  focusCard(best);
}

const KEYS = {
  '/': () => search.select(),
  '?': ACTIONS.shortcuts,
  f: () => $('filter-menu').showPopover(),
  s: () => $('sort-menu').showPopover(),
  p: showProjects,
  m: () => ACTIONS.mute(),
  n: () => focusCard(board.querySelector('.card.waiting')),
  t: () => {
    const dark = settings.theme === 'system' ? matchMedia('(prefers-color-scheme: dark)').matches : settings.theme === 'dark';
    setTheme(dark ? 'light' : 'dark');
    save();
  },
};

document.addEventListener('keydown', (e) => {
  const selected = document.activeElement?.closest?.('.card')?.dataset.id;
  const act = (f, ...args) => {
    e.preventDefault();
    f(...args);
  };
  if (e.metaKey && !e.altKey && !e.ctrlKey) {
    if (e.key === 'f' && !document.querySelector('dialog[open]')) act(() => search.select());
    else if (e.key === ',') act(() => { document.activeElement.blur(); showSettings(); }); // blur saves the field
    else if (e.key === 'w') act(() => { document.activeElement.blur(); window.runtime.WindowHide(); });
    return;
  }
  if (e.ctrlKey || e.altKey) return;
  const isOpenKey = e.key === 'o' || e.key === ' ';
  if (e.target === search) {
    if (e.key === 'Escape') act(() => { search.value ? (search.value = '', render()) : search.blur(); });
    if (e.key === 'ArrowDown' || e.key === 'Enter') act(() => focusCard(board.querySelector('.card')));
    return;
  }
  if (details.open) {
    if (e.key === 'ArrowLeft') act(neighbour, -1);
    if (e.key === 'ArrowRight') act(neighbour, 1);
    // Space on a button or a fold must still press it.
    if (isOpenKey && !(e.key === ' ' && e.target.closest('button, summary, a, input, textarea, select'))) act(() => { details.close(); openChat(detailsID); });
    return;
  }
  if (document.querySelector('dialog[open], :popover-open') || e.target.matches('input, select')) return;
  if (e.key.startsWith('Arrow')) act(moveFocus, e.key);
  else if (e.key === 'Enter' && selected) act(showDetails, selected); // a click opens the chat
  // Space on the details button must still press it.
  else if (isOpenKey && selected && !(e.key === ' ' && e.target.closest('.show-details'))) act(openChat, selected);
  else if (KEYS[e.key]) act(KEYS[e.key]);
});

details.addEventListener('close', () => focusCard(cards.get(detailsID)));
search.addEventListener('input', render);

// Start

async function start() {
  const state = await api.State();
  ({ sessions, settings, hasToken, sounds, version, update } = state);
  $('caps-light').hidden = !state.hasLight;
  setProjects(state.projects);
  setTheme(settings.theme);
  render();
  for (const type of ['pointermove', 'pointerdown', 'wheel']) board.addEventListener(type, hold, { passive: true });
  board.addEventListener('pointerleave', release);
  window.runtime.EventsOn('chats', (list, newProjects) => {
    sessions = list;
    setProjects(newProjects);
    render();
    if ($('projects').open) renderProjects();
    if (details.open && !getSelection().toString()) api.Details(detailsID).then((d) => details.open && d.id === detailsID && renderDetails(d), () => {});
  });
  window.runtime.EventsOn('settings', (changed, token) => { // from the command line
    settings = changed;
    hasToken = token;
    setTheme(settings.theme);
    if ($('settings').open) fillSettings();
    if ($('projects').open) renderProjects();
    render();
  });
  window.runtime.EventsOn('show-settings', showSettings);
  window.runtime.EventsOn('show-about', showAbout);
  window.runtime.EventsOn('show-news', showNews);
  window.runtime.EventsOn('show-updates', showUpdates);
  renderUpdate();
  window.runtime.EventsOn('update', (found) => {
    update = found;
    renderUpdate();
  });
  setInterval(() => {
    render(); // the times on the cards
    for (const node of details.querySelectorAll('[data-since]')) node.textContent = since(+node.dataset.since);
  }, 20000);
}
start().catch((e) => showMessage(`Could not start: ${errorText(e)}`));
