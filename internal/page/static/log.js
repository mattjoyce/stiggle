// The log pane (SPEC.md 10.2, card R3.5).
//
// It owns all that is inside #Log, the scroll position of #Log, and log.css.
// It shows the log of view.tab. The divider is in split.js.
//
// Each tab has its own place: it follows the newest line, or it stays at the
// line that the user reads. A place is a line object, not a number of pixels,
// so that it survives lines that come and go, and a different width.
import { clockTime, element, keyed, setText } from './dom.js';

const NONE = [];
const SIGNS = { warn: ['!', 'warning'], error: ['✕', 'error'] }; // Not only colour.
const AT_END = 4; // px
const date = new Intl.DateTimeFormat('en-GB', { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric' });

// createLog is called one time. update(view) is called for each drawing. Refer
// to page.js for the view.
export function createLog(pane) {
  // A screen reader can read the lines, but new lines must not interrupt it.
  const box = element('div', 'lines');
  box.setAttribute('role', 'log');
  box.setAttribute('aria-live', 'off');
  box.setAttribute('aria-label', 'Log lines');
  const newest = element('div', 'newest');
  const button = element('button', '');
  button.type = 'button';
  button.hidden = true;
  newest.append(button);
  pane.append(box, newest);

  // A line never changes, so the line itself is the key. Do not use its id: the
  // numbers can start again when the server starts again.
  const lines = keyed(box, { key: (line) => line, create });
  const days = new WeakMap();

  const places = new Map(); // By the name of the tab.
  let place = fresh();
  let tabName;
  let today;
  // What we saw last, to know if the user or the page moved the view.
  let seen = { top: 0, width: 0, height: 0 };

  const atEnd = () => pane.scrollHeight - pane.scrollTop - pane.clientHeight < AT_END;
  const resized = () => pane.clientWidth !== seen.width || pane.clientHeight !== seen.height;
  const look = () => {
    seen = { top: pane.scrollTop, width: pane.clientWidth, height: pane.clientHeight };
  };

  // note reads what the user did. After a change of size the position says
  // nothing about the user.
  function note() {
    if (!pane.clientHeight || resized() || Math.abs(pane.scrollTop - seen.top) < 1) return;
    place.follow = atEnd();
    if (!place.follow) remember();
    look();
    showButton();
  }

  // remember keeps the first line that the user sees, and where it is.
  function remember() {
    const edge = pane.getBoundingClientRect().top;
    let low = 0;
    let high = box.children.length - 1;
    while (low < high) {
      const middle = (low + high) >> 1;
      if (box.children[middle].getBoundingClientRect().bottom > edge) high = middle;
      else low = middle + 1;
    }
    const text = box.children[low]?.lastChild;
    if (!text) return;
    const { top, height } = text.getBoundingClientRect();
    place.anchor = { line: place.log[low], top: top - edge, height };
  }

  // settle puts the view at its place.
  function settle() {
    if (!pane.clientHeight) return; // Hidden. The observer calls again.
    if (pane.scrollHeight <= pane.clientHeight) place.follow = true;
    if (place.follow) {
      place.added = 0;
      pane.scrollTop = pane.scrollHeight;
    } else {
      const { line, top, height } = place.anchor ?? {};
      const text = box.children[place.log.indexOf(line)]?.lastChild;
      if (text) {
        const now = text.getBoundingClientRect();
        // A line that is partly above the edge keeps the same part there.
        const want = top < 0 ? (top * now.height) / height : top;
        pane.scrollTop += now.top - pane.getBoundingClientRect().top - want;
      } else {
        // The limit removed the line. The oldest lines are the nearest.
        pane.scrollTop = 0;
        remember();
      }
    }
    look();
    showButton();
  }

  function showButton() {
    const show = !place.follow && place.added > 0;
    button.hidden = !show;
    setText(button, show ? `↓ ${place.added} new ${place.added === 1 ? 'line' : 'lines'}` : '');
  }

  function create(line) {
    const sign = SIGNS[line.level];
    const made = element('div', sign ? `line ${line.level}` : 'line');
    if (sign) {
      const mark = element('span', 'mark', sign[0]);
      mark.setAttribute('role', 'img');
      mark.setAttribute('aria-label', sign[1]);
      made.append(mark);
    }
    made.append(element('span', 'time', clockTime(line.time)), ' ', element('span', 'source', line.source), ' ', element('span', 'text', line.text));
    return made;
  }

  // showDays puts the date on each line that starts a different day. The time
  // alone says today.
  function showDays(log) {
    let before = today;
    log.forEach((line, i) => {
      let day = days.get(line);
      if (!day) days.set(line, (day = date.format(new Date(line.time))));
      const made = box.children[i];
      if (day === before) delete made.dataset.day;
      else if (made.dataset.day !== day) made.dataset.day = day;
      before = day;
    });
  }

  pane.addEventListener('scroll', note, { passive: true });
  // A new width or height (divider, window, direction) moves the lines.
  const observer = new ResizeObserver(settle);
  observer.observe(pane);
  observer.observe(box);
  button.addEventListener('click', () => {
    place.follow = true;
    pane.focus({ preventScroll: true }); // The button goes away.
    settle();
  });

  return {
    update(view) {
      const name = view.tab?.name;
      const log = view.tab?.log ?? NONE;
      const day = date.format(view.now);
      if (name === tabName && log === place.log && day === today) return;
      note(); // A scroll event can still be on its way.
      if (name !== tabName) {
        const names = new Set(view.state.tabs.map((tab) => tab.name));
        for (const old of places.keys()) if (!names.has(old)) places.delete(old);
        place = places.get(name) ?? fresh();
        if (name !== undefined) places.set(name, place);
        tabName = name;
      }
      if (!place.follow && log !== place.log) {
        const at = log.lastIndexOf(place.log.at(-1));
        // None of the lines stayed: a removed log, or a new server.
        if (at < 0) place.follow = true;
        else place.added += log.length - 1 - at;
      }
      place.log = log;
      today = day;
      lines(log);
      showDays(log);
      settle();
    },
  };
}

function fresh() {
  return { follow: true, added: 0, anchor: null, log: NONE };
}
