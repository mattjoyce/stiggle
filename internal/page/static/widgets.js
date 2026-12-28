// The register panes of one tab (SPEC.md 10.3 and 10.4).
//
// Each instance owns the inside of its scroll pane and shows the registers
// of view.tab in sequence order. layout.js gives each cell its place.
// pace.js has the rule for the rate,
// words.js the text of numbers, stale.js the rule for stale registers, trend.js
// the points of the trend line.
//
// A cell shows a register on a fixed area. If something does not fit, the cell
// can get the focus, with the mouse or the keyboard, and then shows all of it.
//
// Nothing here is a live region: a screen reader can read the cells, but it
// does not hear each update.
import { clockDisplay, readClock } from './clock.js';
import { element, keyed, setText } from './dom.js';
import { layout } from './layout.js';
import { pace, secondsLeft } from './pace.js';
import { knownUntil, staleSources } from './stale.js';
import { trendPoints } from './trend.js';
import { countText, durationText, numberText, percentText, rateText } from './words.js';

// The states and their icons. A Map, because a state is text from outside.
const icons = new Map([
  ['idle', 'pause'],
  ['running', 'play'],
  ['ok', 'check'],
  ['warn', 'triangle-exclamation'],
  ['error', 'circle-xmark'],
  ['blocked', 'hand'],
]);

// createWidgets makes one set of panes. update(view) is called for each drawing,
// also each second when nothing changed, so that a rate or an age can change.
// Refer to page.js for the view. remove(tab, register) is called with two names
// when the user removes a register. redraw() asks for a drawing of the page. All
// of the page is then from one moment, also when a clock causes the drawing.
export function createWidgets(pane, remove, redraw) {
  const grid = element('div', 'register-grid');
  grid.setAttribute('role', 'list');
  pane.classList.add('register-viewport');
  pane.append(grid);

  let view;
  let stale; // The sources with stale registers.
  let next; // When the first clock shows its next second.
  let tick;
  let previous = [];
  let positions = [];

  const made = new WeakMap(); // The parts of each cell.
  const cells = keyed(grid, {
    // The tab is in the key, so that no cell goes from one tab to the next. A
    // different kind gets a new cell. A name has no "/".
    key: (register) => `${view.tab.name}/${register.name}/${kind(register)}`,
    create: (register) => {
      const cell = element('div', `cell ${kind(register)}`);
      cell.setAttribute('role', 'listitem');
      const card = element('div', 'card');
      const head = element('div', 'head');
      const name = element('span', 'name');
      const source = element('span', 'source');
      const age = element('span', 'age'); // In the head only while the register is stale.
      head.append(name, source);
      card.append(head);
      const cross = element('button', 'remove');
      cross.type = 'button';
      cross.title = `Remove ${register.name}`;
      cross.setAttribute('aria-label', cross.title);
      cell.append(card, cross);
      const tab = view.tab.name;
      cross.addEventListener('click', () => remove(tab, register.name));
      const { texts, draw } = kinds[kind(register)](card, cell);
      made.set(cell, { head, name, source, age, texts: [name, source, age, ...texts], draw });
      return cell;
    },
    update: (cell, register, index) => {
      const parts = made.get(cell);
      const position = positions[index];
      if (parts.position !== position) {
        cell.style.gridColumn = `${position.column} / span ${position.width}`;
        cell.style.gridRow = `${position.row} / span ${position.height}`;
        parts.position = position;
      }
      const { head, name, source, age, draw } = parts;
      setText(name, register.name);
      setText(source, register.source);
      const staleAt = stale.get(register.source);
      cell.classList.toggle('stale', staleAt !== undefined);
      if (staleAt !== undefined) {
        setText(age, `${durationText((knownUntil(view) - Date.parse(register.updated)) / 1000)} ago`);
        if (!age.parentNode) head.append(age);
      } else {
        age.remove();
      }
      next = Math.min(next, draw(register, view, staleAt) ?? Infinity);
    },
  });

  pane.addEventListener('focusin', ({ target }) => {
    target.closest('.cell')?.firstChild.scrollIntoView({ block: 'nearest' });
  });
  pane.addEventListener('keydown', ({ key }) => {
    if (key === 'Escape' && grid.contains(document.activeElement)) document.activeElement.blur();
  });

  return {
    update(newest) {
      view = newest;
      stale = view.tab && staleSources(view, view.tab);
      next = Infinity;
      const registers = view.tab?.registers ?? [];
      if (registers !== previous && !sameLayout(registers, previous)) {
        const panes = layout(registers);
        positions = [];
        // Four rows per pane, including any empty rows of the last pane.
        // Keep all cells in one list: a cell can fill a gap in an earlier pane
        // while it stays after the preceding register in the reading order.
        grid.style.setProperty('--register-rows', Math.max(1, panes.length) * 4);
        panes.forEach((cells, pane) => {
          for (const { index, x, y, width, height } of cells) {
            positions[index] = { column: x + 1, row: pane * 4 + y + 1, width, height };
          }
        });
      }
      previous = registers;
      cells(registers);
      clearTimeout(tick);
      // The page also draws each second. That can be on either side of the second
      // of a clock, and show the same value two times.
      if (next - view.now <= 1000) tick = setTimeout(redraw, Math.ceil(next - view.now));
      // Measure after all changes, so that the browser makes one layout. The
      // open cell shows all of its text, so it stays as it is.
      for (const cell of grid.children) {
        if (cell === document.activeElement) continue;
        if (made.get(cell).texts.some(isCut)) cell.setAttribute('tabindex', '0');
        else cell.removeAttribute('tabindex');
      }
    },
  };
}

function sameLayout(a, b) {
  return a.length === b.length && a.every(({ name, size }, i) => name === b[i].name && size === b[i].size);
}

// A high letter can go some pixels out of its line, but that is not a cut.
const isCut = (part) => part.scrollWidth > part.clientWidth || part.scrollHeight > part.clientHeight + 5;

// kind gives the widget for a register. A type that we do not know, or a value
// that is not as expected, comes from a newer server. It shows as text.
function kind({ type, value }) {
  const isNumber = Number.isFinite;
  if (type === 'progress' && isNumber(value?.value) && isNumber(value.total)) return 'progress';
  if (type === 'counter' && isNumber(value?.value)) return 'counter';
  if (type === 'status' && typeof value?.state === 'string') return 'status';
  if (readClock({ type, value })) return type;
  return 'text';
}

// Each kind adds its parts to the card. It gives draw(register, view, staleAt), and
// the parts with text that can be too long. staleAt is the time at which the
// register became stale, or undefined. A draw can give the time (server clock,
// ms) at which it must draw again.
const kinds = {
  progress(card, cell) {
    const main = element('div', 'main');
    const value = element('span', 'value');
    const trend = trendLine();
    const left = element('span', 'left');
    main.append(value, trend.svg, left);
    const bar = element('wa-progress-bar', 'bar');
    bar.setAttribute('aria-hidden', 'true'); // The text says the same, and some readers make a sound for each step.
    const foot = element('div', 'foot');
    const count = element('span', 'count');
    const rate = element('span', 'rate');
    foot.append(count, rate);
    card.append(main, bar, foot);

    let known; // The register for which we know the speed.
    let speed;
    const draw = (register, { tab, live, now }, staleAt) => {
      if (register !== known) speed = pace(register.samples);
      known = register;
      const { value: done, total } = register.value;
      const percent = percentText(done, total);
      const counts = countText(done, total);
      const moves = speed && live && staleAt === undefined && now <= speed.until && done < total && !hasEnded(tab, register.source);
      const seconds = moves ? secondsLeft(speed, done, total, now) : null;

      cell.classList.toggle('complete', percent === '100%');
      setText(value, percent ?? counts);
      setText(left, seconds === null ? '' : `${durationText(seconds)} left`);
      bar.value = percent === null ? 0 : Math.min(100, Math.max(0, (done / total) * 100));
      setText(count, percent === null ? 'nothing to do' : counts);
      setText(rate, moves ? rateText(speed.rate) : '');
      trend.draw(register);
    };
    return { texts: [value, left, count, rate], draw };
  },

  counter(card) {
    const value = element('div', 'value');
    const trend = trendLine();
    card.append(value, trend.svg);
    const draw = (register) => {
      setSized(value, numberText(register.value.value), 11, 17);
      trend.draw(register);
    };
    return { texts: [value], draw };
  },

  status(card, cell) {
    const main = element('div', 'main');
    const icon = element('wa-icon', 'icon');
    const state = element('span', 'value');
    main.append(icon, state);
    const note = element('div', 'note');
    card.append(main, note);
    const draw = ({ value }) => {
      const name = icons.get(value.state) ?? '';
      icon.name = name;
      icon.hidden = name === '';
      cell.dataset.state = name && value.state;
      setText(state, value.state);
      setText(note, value.text ?? '');
    };
    return { texts: [state, note], draw };
  },

  timer: makeClock,
  countdown: makeClock,

  text(card) {
    const value = element('div', 'value');
    card.append(value);
    const draw = ({ value: content }) => {
      const text = typeof content?.value === 'string' ? content.value : JSON.stringify(content) ?? '';
      setSized(value, text, 11, 32);
    };
    return { texts: [value], draw };
  },
};

// trendLine gives an SVG element, and draw(register) for its line. It is there
// also with no line. A screen reader does not get it: the value is already text.
function trendLine() {
  const part = (name) => document.createElementNS('http://www.w3.org/2000/svg', name);
  const svg = part('svg');
  svg.setAttribute('class', 'trend');
  svg.setAttribute('aria-hidden', 'true');
  // The box of the points, with 1 more above and below for half of the line.
  svg.setAttribute('viewBox', '0 -1 100 22');
  svg.setAttribute('preserveAspectRatio', 'none');
  const line = part('polyline');
  line.setAttribute('vector-effect', 'non-scaling-stroke'); // The box is stretched, the line is not.
  svg.append(line);
  let drawn; // The page draws each second. The same register has the same line.
  const draw = (register) => {
    if (register === drawn) return;
    drawn = register;
    line.setAttribute('points', trendPoints(register.samples, 100, 20).join(' '));
  };
  return { svg, draw };
}

function makeClock(card, cell) {
  const main = element('div', 'main clock');
  const value = element('span', 'value');
  const label = element('div', 'foot');
  main.append(value);
  card.append(main, label);
  const draw = (register, view, staleAt) => {
    const { text, state, next } = clockDisplay(readClock(register), view, staleAt);
    if (value.textContent !== text) setSized(value, text, 8, 13);
    setText(label, state);
    if (cell.dataset.clock !== state) cell.dataset.clock = state;
    return next;
  };
  return { texts: [value, label], draw };
}

// setSized gives longer text a smaller size. Refer to widgets.css.
function setSized(part, text, large, medium) {
  setText(part, text);
  part.dataset.size = text.length <= large ? 'large' : text.length <= medium ? 'medium' : 'small';
}

function hasEnded(tab, source) {
  return tab.sources.some(({ name, ended }) => ended && name === source);
}
