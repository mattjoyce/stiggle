// The numbers on the tabs (SPEC.md 10.6). No DOM and no clock.
//
// The counts are { blocked, error, stale }. A stale register in state error
// counts in both: the error is still there, and the writer is silent.
import { staleSources } from './stale.js';

export const KINDS = ['blocked', 'error', 'stale'];

// countTab gives the counts of the registers of a tab. Refer to page.js for the
// view.
export function countTab(view, tab) {
  const stale = staleSources(view, tab);
  const counts = { blocked: 0, error: 0, stale: 0 };
  for (const register of tab.registers) {
    if (isIn(register, 'blocked')) counts.blocked++;
    else if (isIn(register, 'error')) counts.error++;
    if (stale.has(register.source)) counts.stale++;
  }
  return counts;
}

// sum adds counts, for a group. A part of the list can be undefined.
export function sum(list) {
  const all = { blocked: 0, error: 0, stale: 0 };
  for (const counts of list) for (const kind of KINDS) all[kind] += counts?.[kind] ?? 0;
  return all;
}

// countBlocked gives the number of blocked registers in all tabs. It does not
// depend on the time.
export function countBlocked(tabs) {
  let count = 0;
  for (const { registers } of tabs) for (const register of registers) if (isIn(register, 'blocked')) count++;
  return count;
}

// badgeText gives the words for one number, for example "2 errors".
export function badgeText(kind, count) {
  return `${count} ${kind}${kind === 'error' && count > 1 ? 's' : ''}`;
}

// A value from a newer server can have any shape.
function isIn({ type, value }, state) {
  return type === 'status' && value?.state === state;
}
