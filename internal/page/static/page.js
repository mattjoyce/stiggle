// The start of the page. It connects the live data to the parts.
//
// Each part has one element, one module and one style sheet, and changes
// nothing outside its element:
//
//   tabs.js     #strip      which tab, and the address
//   widgets.js  #registers  the registers of the tab
//   log.js      #log        the log of the tab
//   split.js    #split      the division, with a button in #tools
//   remove.js   #tools      two buttons, and the dialog for all removals
//
// A part is made one time with its element. Then update(view) is called when
// something changed, a maximum of 10 times each second, and also each second
// when nothing changed. The view is:
//
//   view.state  the full state, in the shape of GET /api/state (store.js)
//   view.tab    the tab to show: one of view.state.tabs, or null
//   view.live   false if the state is old. The page already shows this.
//   view.now    the time on the server clock, in ms. Use it for ages, not
//               Date.now().
//
// The state is read only. The same object always means the same contents, so a
// part can compare with === to skip work, and keeps its elements.
import './library.js';
import { clockTime, setText } from './dom.js';
import { follow } from './live.js';
import { createLog } from './log.js';
import { createRemoval } from './remove.js';
import { createSplit } from './split.js';
import { createTabs, pick } from './tabs.js';
import { createWidgets } from './widgets.js';

const DRAW_INTERVAL = 100; // ms

const byId = (id) => document.getElementById(id);
const connection = byId('connection');
createSplit(byId('split'), byId('tools'));
const removal = createRemoval(byId('tools'));
const parts = [
  createTabs(byId('strip')), createWidgets(byId('registers'), removal.register), createLog(byId('log')), removal,
];

let shown = null; // The name of the tab.
let waiting = false;
let drawn = -DRAW_INTERVAL;
let connected = false;
let program = null;

const feed = follow(() => {
  if (feed.live && !connected) checkProgram();
  connected = feed.live;
  schedule();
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
  const tab = pick(feed.state.tabs, location.hash, shown);
  shown = tab?.name ?? null;
  const view = { state: feed.state, tab, live: feed.live, now: feed.now() };
  let fault = false;
  for (const part of parts) {
    try {
      part.update(view);
    } catch (err) {
      fault = true;
      console.error(err);
    }
  }
  showConnection(fault);
  byId('empty').hidden = !feed.live || tab !== null;
  byId('split').hidden = tab === null;
}

function showConnection(fault) {
  const old = !feed.live || fault;
  document.body.classList.toggle('old', old);
  connection.hidden = !old;
  document.title = old ? 'Stiggle (not live)' : 'Stiggle';
  if (fault) setText(connection, 'The page has a fault and does not show all values. Load it again.');
  else if (feed.since) setText(connection, `Not connected since ${clockTime(feed.since)}. The values are old. The page tries again.`);
}

// checkProgram loads the page again if the server now has a different version
// of it. A page can stay open for longer than a program.
async function checkProgram() {
  const reply = await fetch('./', { method: 'HEAD', cache: 'no-store' }).catch(() => null);
  const version = reply?.ok && reply.headers.get('ETag');
  if (!version) return;
  program ??= version;
  if (version !== program) location.reload();
}
