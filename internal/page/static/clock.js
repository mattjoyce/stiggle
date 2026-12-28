// Clock values and their next change on the server clock. No DOM and no clock.
import { knownUntil } from './stale.js';

const SECOND = 1000;
const DAY = 86_400;
const utc = /^\d{4}-\d\d-\d\dT(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d{1,9})?Z$/;

function utcTime(text) {
  if (typeof text !== 'string' || !utc.test(text)) return null;
  const time = Date.parse(text);
  // Date.parse can move a day outside its month into the next month.
  return Number.isFinite(time) && new Date(time).toISOString().slice(0, 10) === text.slice(0, 10) ? time : null;
}

export function readClock({ type, value }) {
  if (type === 'countdown') {
    const deadline = utcTime(value?.deadline);
    return deadline === null ? null : { deadline };
  }
  if (type !== 'timer' || typeof value?.running !== 'boolean') return null;
  const elapsed = value.elapsed_ms;
  if (!Number.isSafeInteger(elapsed) || elapsed < 0) return null;
  const started = value.running ? utcTime(value.started) : null;
  return value.running && started === null ? null : { started, elapsed };
}

export function clockDisplay(clock, view, staleAt) {
  const now = knownUntil(view);
  if ('deadline' in clock) {
    const left = clock.deadline - now;
    const before = left > 0;
    const seconds = before ? Math.ceil(left / SECOND) : Math.floor(-left / SECOND);
    const next = clock.deadline + (before ? 1 - seconds : seconds + 1) * SECOND;
    return display(seconds, before ? 'left' : 'overdue', view.since == null ? next : Infinity);
  }

  const { started, elapsed } = clock;
  if (started === null) return display(Math.floor(elapsed / SECOND), 'stopped', Infinity);
  const held = staleAt != null || view.since != null;
  const until = staleAt ?? now;
  // Keep the whole seconds apart so that adding time cannot lose milliseconds
  // from a large elapsed value.
  const ms = elapsed % SECOND + Math.max(0, until - started);
  const seconds = Math.floor(elapsed / SECOND) + Math.floor(ms / SECOND);
  const next = Math.max(now, started) + SECOND - ms % SECOND;
  return display(seconds, held ? 'held' : 'running', held ? Infinity : next);
}

function display(seconds, state, next) {
  const days = Math.floor(seconds / DAY);
  const hours = Math.floor(seconds / 3600) % 24;
  const minutes = Math.floor(seconds / 60) % 60;
  const tail = `${days || hours ? pad(minutes) : minutes}:${pad(seconds % 60)}`;
  const text = days ? `${days}d ${pad(hours)}:${tail}` : hours ? `${hours}:${tail}` : tail;
  return { text, state, next };
}

const pad = (value) => String(value).padStart(2, '0');
