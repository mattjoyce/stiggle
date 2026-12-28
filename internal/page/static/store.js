// The rules that change the state. It has no DOM, no network and no clock.
//
// The state has the shape of GET /api/state (SPEC.md section 8.3) and the same
// sequence of tabs, registers, sources and log lines. It is never changed in
// place: a change makes new objects for the item, its list and its tab, and
// keeps all others. Thus the same object always means the same contents, and a
// reader finds what changed with ===. This is also true after a new load.

// The server keeps the same number (MaxLogLines in internal/state).
const MAX_LOG_LINES = 500;
const MAX_REMOVED = 100;

// removed is ours. It has the names of the tabs that an event removed since the
// last load. A tab that a new load does not have is not removed: possibly the
// server started again, and the writer comes back.
export const EMPTY = { seq: 0, tabs: [], removed: [] };

// load gives the state of a reply of GET /api/state. It keeps the objects of
// old that did not change, so that the page does not draw all of it again.
export function load(old, reply) {
  const before = new Map(old.tabs.map((tab) => [tab.name, tab]));
  const tabs = reply.tabs.map((tab) => {
    const had = before.get(tab.name);
    if (!had) return tab;
    const registers = keep(had.registers, tab.registers, 'name');
    const sources = keep(had.sources, tab.sources, 'name');
    const log = keep(had.log, tab.log, 'id');
    const same = registers === had.registers && sources === had.sources && log === had.log;
    return same ? had : { ...tab, registers, sources, log };
  });
  return { ...reply, tabs, removed: [] };
}

// apply gives the state after one event of GET /api/stream. An event that the
// state already contains changes nothing. It gives null if an event is
// missing; load the state again.
export function apply(state, event) {
  if (event.seq <= state.seq) return state;
  if (event.seq !== state.seq + 1) return null;
  const had = state.tabs.find((tab) => tab.name === event.tab);
  const tab = had ?? { name: event.tab, sources: [], registers: [], log: [] };
  let next;
  switch (event.kind) {
    case 'register':
      next = { ...tab, registers: put(tab.registers, event.register, 'order') };
      break;
    case 'register_removed':
      next = { ...tab, registers: tab.registers.filter((register) => register.name !== event.name) };
      break;
    case 'source':
      next = { ...tab, sources: put(tab.sources, event.source, 'name') };
      break;
    case 'log':
      next = { ...tab, log: [...tab.log, event.log].slice(-MAX_LOG_LINES) };
      break;
    case 'log_cleared':
      next = { ...tab, log: [] };
      break;
    case 'tab_removed':
      return {
        ...state, seq: event.seq, tabs: state.tabs.filter((other) => other !== had),
        removed: [...state.removed.filter((name) => name !== event.tab), event.tab].slice(-MAX_REMOVED),
      };
    default: // A newer server. The page loads itself again after it connects.
      return { ...state, seq: event.seq };
  }
  return { ...state, seq: event.seq, tabs: put(state.tabs, next, 'name') };
}

// put replaces the item with the same name, or adds it. The list stays in the
// sequence of the given field.
function put(list, item, field) {
  const rest = list.filter((other) => other.name !== item.name);
  const at = rest.findIndex((other) => item[field] < other[field]);
  rest.splice(at < 0 ? rest.length : at, 0, item);
  return rest;
}

function keep(old, list, field) {
  const before = new Map(old.map((item) => [item[field], item]));
  const kept = list.map((item) => {
    const had = before.get(item[field]);
    return had && JSON.stringify(had) === JSON.stringify(item) ? had : item;
  });
  const same = kept.length === old.length && kept.every((item, i) => item === old[i]);
  return same ? old : kept;
}
