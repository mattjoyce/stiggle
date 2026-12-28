// The start of the page. It connects the live data to the parts.
//
// Each part has one element, one module and one style sheet, and changes
// nothing outside its element:
//
//   tabs.js     #Strip      which tab, and the address
//   widgets.js  #Registers  the registers of the tab
//   log.js      #Log        the log of the tab
//   split.js    #Split      the division, with a button in #Tools
//   remove.js   #Tools      two buttons, and the dialog for all removals
//
// A part is made one time with its element. Then update(view) is called when
// something changed, a maximum of 10 times each second, and also each second
// when nothing changed. The view is:
//
//   view.state  the full state, in the shape of GET /api/state (store.js)
//   view.tab    the tab to show: one of view.state.tabs, or null
//   view.notice why view.tab is not the tab of the address, or ''. For tabs.js.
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
import { clockTime, setText } from './dom.js';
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
const parts = [
  createTabs(byId('Strip')),
  createWidgets(byId('Registers'), removal.register, () => feed.now()),
  createLog(byId('Log')),
  removal,
];

let shown = null; // The name of the tab.
let waiting = false;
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
  const { tab, notice, stay } = pick(feed.state, location.hash, shown);
  shown = tab?.name ?? null;
  const view = { state: feed.state, tab, notice, stay, live: feed.live, now: feed.now(), since: feed.since };
  fault = false;
  for (const part of parts) {
    try {
      part.update(view);
    } catch (err) {
      fault = true;
      console.error(err);
    }
  }
  showConnection();
  byId('Empty').hidden = !feed.live || tab !== null;
  byId('Split').hidden = tab === null;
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
