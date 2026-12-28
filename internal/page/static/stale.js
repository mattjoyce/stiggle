// Which registers are stale (SPEC.md section 6, rules 4 and 7). No DOM and no
// clock.
//
//   const stale = staleSources(view, tab);
//   stale.has(register.source)  true if the register is stale
//   stale.get(register.source)  the time when it became stale, in ms. A clock
//                               that stops there is the same on all pages.
//
// Silence belongs to a source in a tab, not to a register. All registers of a
// source are stale, or none. Thus ask one time for each tab and drawing, then
// use the answer for each register.
//
// All times are on the server clock. Refer to page.js for the view.

// staleSources gives a Map of the sources of the tab whose registers are stale:
// silent, not ended, and with no status in state blocked in this tab.
export function staleSources(view, tab) {
  const known = knownUntil(view);
  const waits = new Set(); // For the user, so the silence is correct.
  for (const { type, value, source } of tab.registers) {
    if (type === 'status' && value?.state === 'blocked') waits.add(source);
  }
  const stale = new Map();
  for (const { name, last_seen: seen, ended } of tab.sources) {
    const since = Date.parse(seen) + view.state.stale_seconds * 1000;
    if (known >= since && !ended && !waits.has(name)) stale.set(name, since);
  }
  return stale;
}

// knownUntil gives the time until which the page knows all updates, in ms.
// Without a connection, that time stands still: a source can send updates that
// the page does not get, so nothing new becomes stale and no age increases.
export function knownUntil({ now, since }) {
  return since ?? now;
}
