// The start of the page. It connects the live data to the parts.
//
// Each part has one element, one module and one style sheet, and changes
// nothing outside its element:
//
//   tabs.js     #Strip      which tab, and the address
//   widgets.js  #Registers  the registers of the tab
//   log.js      #Log        the log of the tab
//   group.js    #Group      the registers of each tab of a group
//   split.js    #Split      the division, with a button in #Tools
//   remove.js   #Tools      two buttons, and the dialog for all removals
//
// A part is made one time with its element. Then update(view) is called when
// something changed, a maximum of 10 times each second, and also each second
// when nothing changed. It can give the time (server clock, ms) at which the
// part changes without an event. The page has the one timer for that, so that
// all of the page is from one moment. A part can also have measure(). It is
// called after all updates, so that the browser makes one layout. The view is:
//
//   view.state  the full state, in the shape of GET /api/state (store.js)
//   view.tab    the tab to show: one of view.state.tabs, or null
//   view.group  the group to show: { name, tabs }, or null. Not a tab and a
//               group at the same time.
//   view.notice why this is not what the address says, or ''. For tabs.js.
//   view.stay   true if the address must stay as it is. For tabs.js.
//   view.live   false if the state is old. The page already shows this.
//   view.now    the time on the server clock, in ms. Use it for ages, not
//               Date.now().
//   view.since  the time when the connection was lost, on the same clock, or
//               null. For stale.js, which decides what is stale.
//
// The state is read only. The same object always means the same contents, so a
// part can compare with === to skip work, and keeps its elements.
import './library.js';
import { countBlocked } from './badges.js';
import { clockTime, keepScroll, setText } from './dom.js';
import { createGroup } from './group.js';
import { follow } from './live.js';
import { createLog } from './log.js';
import { createRemoval } from './remove.js';
import { createSplit } from './split.js';
import { createTabs, pick } from './tabs.js';
import { createWidgets } from './widgets.js';

const DRAW_INTERVAL = 100; // ms
const LOADED_FOR = 'stiggle-loaded-for';

const byId = (id) => document.getElementById(id);
const connection = byId('Connection');
createSplit(byId('Split'), byId('Tools'));
const removal = createRemoval(byId('Tools'));
const place = keepScroll(byId('Registers'));
const parts = [
  createTabs(byId('Strip')),
  { update: ({ tab }) => place.show(tab?.name ?? null), measure: place.restore },
  createWidgets(byId('Registers'), removal.register, schedule),
  createLog(byId('Log')),
  createGroup(byId('Group'), removal.register, schedule),
  removal,
];

let shown = null; // The tab or the group. Refer to pick.
let waiting = false;
let tick;
let drawn = -DRAW_INTERVAL;
let connected = false;
let removed = null;
let fault = false;
let titleWaits = false;

const feed = follow(() => {
  if (feed.live && !connected) checkProgram();
  if (!feed.live && connected) removal.invalidate(null);
  if (feed.live && connected && feed.state.removed !== removed) removal.invalidate(feed.state.removed.at(-1));
  removed = feed.state.removed;
  connected = feed.live;
  schedule();
  scheduleTitle();
});
addEventListener('hashchange', schedule);
setInterval(schedule, 1000);

// schedule makes one drawing for all changes in the interval. A page that
// nobody sees gets no animation frame, so it only keeps its state.
function schedule() {
  if (waiting) return;
  waiting = true;
  const wait = Math.max(0, drawn + DRAW_INTERVAL - performance.now());
  setTimeout(() => requestAnimationFrame(draw), wait);
}

function draw() {
  waiting = false;
  drawn = performance.now();
  const { tab, group, notice, stay } = pick(feed.state, location.hash, shown);
  shown = group ? { name: group.name, group: true } : tab && { name: tab.name, group: false };
  const view = { state: feed.state, tab, group, notice, stay, live: feed.live, now: feed.now(), since: feed.since };
  const wasInGroup = byId('Group').contains(document.activeElement);
  let next = Infinity;
  fault = false;
  eachPart((part) => {
    next = Math.min(next, part.update(view) ?? Infinity);
  });
  byId('Empty').hidden = !feed.live || tab !== null || group !== null;
  byId('Split').hidden = tab === null;
  byId('Group').hidden = group === null;
  byId('Tools').hidden = group !== null; // They are for a log, a division and one tab.
  // The user opened a tab from its heading, which is then not there any more.
  if (wasInGroup && group === null) byId('Strip').querySelector('[aria-current="page"]')?.focus();
  eachPart((part) => part.measure?.());
  showConnection();
  clearTimeout(tick);
  // The drawing of each second can be on either side of the second of a clock,
  // and show the same value two times.
  if (next - view.now <= 1000) tick = setTimeout(schedule, Math.ceil(next - view.now));
}

// eachPart continues after a fault: the other parts still show their values.
function eachPart(step) {
  for (const part of parts) {
    try {
      step(part);
    } catch (err) {
      fault = true;
      console.error(err);
    }
  }
}

function showConnection() {
  const old = !feed.live || fault;
  document.body.classList.toggle('old', old);
  connection.hidden = !old;
  showTitle();
  if (fault) setText(connection, 'The page has a fault and does not show all values. Load it again.');
  else if (feed.since) setText(connection, `Not connected since ${clockTime(feed.since)}. The values are old. The page tries again.`);
}

// scheduleTitle does not wait for a drawing: the title is the only part that the
// user sees while they look at a different page, and then there are no drawings.
function scheduleTitle() {
  if (titleWaits) return;
  titleWaits = true;
  setTimeout(() => {
    titleWaits = false;
    showTitle();
  }, DRAW_INTERVAL);
}

function showTitle() {
  const count = countBlocked(feed.state.tabs);
  if (!feed.live || fault) document.title = 'Stiggle (not live)';
  else document.title = count > 0 ? `(${count}) Stiggle` : 'Stiggle';
}

// checkProgram loads the page again if the server now has a different version
// of it. A page can stay open for longer than a program. If the check fails, the
// next connection checks again.
async function checkProgram() {
  const reply = await fetch('./', { method: 'HEAD', cache: 'no-store' }).catch(() => null);
  const version = reply?.ok && reply.headers.get('ETag');
  // A proxy can add a mark to the tag, or replace it. Then a new load does not
  // help, so there is only one for each tag.
  if (!version) return;
  try {
    if (version.includes(document.documentElement.dataset.version)) {
      sessionStorage.removeItem(LOADED_FOR);
      return;
    }
    if (sessionStorage.getItem(LOADED_FOR) === version) return;
    sessionStorage.setItem(LOADED_FOR, version);
  } catch {
    return;
  }
  location.reload();
}
