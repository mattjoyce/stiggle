import assert from 'node:assert/strict';
import test from 'node:test';
import { clockDisplay, readClock } from '../static/clock.js';
import { staleSources } from '../static/stale.js';

const start = '2026-12-26T11:00:00.250Z';
const began = Date.parse(start);
const view = (now, since = null) => ({ now: began + now, since: since === null ? null : began + since });
const timer = (elapsed_ms, running = true, started = start) => ({
  type: 'timer', source: 'writer', value: { running, started, elapsed_ms },
});
const countdown = (deadline) => ({ type: 'countdown', value: { deadline } });

test('elapsed time includes the previous count and changes at its own second', () => {
  const running = readClock(timer(1250));
  assert.deepEqual(clockDisplay(running, view(-100)), { text: '0:01', state: 'running', next: began + 750 });
  assert.deepEqual(clockDisplay(running, view(749.5)), { text: '0:01', state: 'running', next: began + 750 });
  assert.deepEqual(clockDisplay(running, view(750)), { text: '0:02', state: 'running', next: began + 1750 });
  assert.deepEqual(clockDisplay(readClock(timer(1250, false)), view(9000)), { text: '0:01', state: 'stopped', next: Infinity });
  assert.equal(clockDisplay(readClock(timer(0, false)), view(9000)).text, '0:00');
});

test('stale and disconnected timers hold at the last time they could count', () => {
  const register = timer(1250);
  const running = readClock(register);
  const tab = { registers: [register], sources: [{ name: 'writer', last_seen: start, ended: false }] };
  const show = (now, since) => ({ ...view(now, since), state: { stale_seconds: 2 } });
  const expected = { text: '0:03', state: 'held', next: Infinity };
  for (const time of [show(2200), show(9000, 4000), show(20_000)]) {
    assert.deepEqual(clockDisplay(running, time, staleSources(time, tab).get(register.source)), expected);
  }
  assert.deepEqual(clockDisplay(running, show(9000, 1000), staleSources(show(9000, 1000), tab).get(register.source)),
    { text: '0:02', state: 'held', next: Infinity });
  tab.sources[0].ended = true;
  assert.equal(clockDisplay(running, show(9000), staleSources(show(9000), tab).get(register.source)).state, 'running');
});

test('the deadline switches from seconds left to seconds overdue at zero', () => {
  const deadline = readClock(countdown(new Date(began + 2500).toISOString()));
  const show = (at, soon, text, state, next) => {
    assert.deepEqual(clockDisplay(deadline, view(at), soon), { text, state, next: began + next });
  };
  show(499, undefined, '0:03', 'left', 500);
  show(500, undefined, '0:02', 'left', 1500);
  show(2499, began + 2000, '0:01', 'left', 2500);
  show(2500, began + 2000, '0:00', 'overdue', 3500);
  show(3499, undefined, '0:00', 'overdue', 3500);
  show(3500, undefined, '0:01', 'overdue', 4500);
  assert.deepEqual(clockDisplay(deadline, view(9000, 2000)), { text: '0:01', state: 'left', next: Infinity });
});

test('clock text has minutes, hours and days, with room for years', () => {
  for (const [seconds, text] of [
    [59, '0:59'], [60, '1:00'], [247, '4:07'], [3599, '59:59'], [3723, '1:02:03'],
    [86400, '1d 00:00:00'], [99_999 * 86400 + 59, '99999d 00:00:59'],
  ]) {
    const stopped = readClock(timer(seconds * 1000, false));
    assert.equal(clockDisplay(stopped, view(0)).text, text);
  }
  assert.equal(clockDisplay(readClock(timer(Number.MAX_SAFE_INTEGER, false)), view(0)).text, '104249991d 08:59:00');
  const distant = readClock(countdown('9999-12-31T23:59:59.999999999Z'));
  assert.match(clockDisplay(distant, view(0)).text, /^\d+d \d\d:\d\d:\d\d$/);
  assert.ok(readClock(countdown('2000-02-29T00:00:00Z')));
});

test('wrong clock values use the text widget', () => {
  for (const register of [
    timer(-1), timer(0.5), timer('500'), timer(Infinity), timer(1e20), timer(0, 'true'),
    timer(0, true, null), timer(0, true, 'yesterday'), { type: 'timer', value: { running: false } },
    countdown(), countdown(0), countdown('2026-02-29T00:00:00Z'), countdown('2000-01-01T24:00:00Z'),
    countdown('12/26/2026'), countdown('10000-01-01T00:00:00Z'),
  ]) {
    assert.equal(readClock(register), null, JSON.stringify(register));
  }
});
