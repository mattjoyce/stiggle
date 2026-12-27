import assert from 'node:assert/strict';
import { test } from 'node:test';
import { pace, secondsLeft } from '../static/pace.js';
import { durationText } from '../static/words.js';

const START = Date.parse('2026-01-01T00:00:00Z');
// samples makes samples from pairs of [seconds, value].
const samples = (...pairs) => pairs.map(([seconds, value]) => [new Date(START + seconds * 1000).toISOString(), value]);
const steps = (count, interval, size, from = 0) => Array.from({ length: count }, (_, i) => [i * interval, from + i * size]);
const near = (got, want, part = 0.01) => assert.ok(Math.abs(got - want) <= want * part, `${got}, want ${want}`);

test('a steady job has its rate and its time', () => {
  const speed = pace(samples(...steps(10, 2, 3)));
  near(speed.rate, 1.5);
  const now = START + 18_000;
  near(secondsLeft(speed, 27, 57, now), 20);
  near(secondsLeft(speed, 27, 57, now + 5000), 15); // It counts down.
  near(secondsLeft(speed, 27, 87, now), 40); // The total changed.
  assert.equal(secondsLeft(speed, 27, 57, now + 21_000), null); // It is late, so we do not know.
  near(secondsLeft(speed, 27, 57, now - 300), 20); // The clocks do not agree fully.
});

test('there is no rate without sufficient samples', () => {
  for (const given of [undefined, null, [], [null, 3, {}], samples([0, 1]), samples([0, 1], [60, 2]),
    samples(...steps(60, 0.05, 1)), samples([0, 1], [0, 2], [0, 3]), [['x', 1], ['y', 2], ['z', 3]]]) {
    assert.equal(pace(given), null, JSON.stringify(given));
  }
  near(pace(samples(...steps(3, 60, 1))).rate, 1 / 60);
});

test('a decrease is a new start', () => {
  const first = steps(20, 1, 10);
  assert.equal(pace(samples(...first, [20, 0], [21, 1])), null);
  const second = steps(8, 1, 2).map(([seconds, value]) => [seconds + 20, value]);
  const speed = pace(samples(...first, ...second));
  near(speed.rate, 2);
  near(speed.span, 7);
});

test('a job that does not move has no rate', () => {
  assert.equal(pace(samples(...steps(20, 5, 0, 7))), null);
  assert.equal(pace(samples([0, 0], [5, 0], [10, 0], [15, 50])), null); // One step says nothing.
  const stopped = [...steps(20, 1, 1), ...Array.from({ length: 40 }, (_, i) => [20 + i, 19])];
  assert.equal(pace(samples(...stopped)), null);
});

test('a job that continues at 5000 does not have a false rate', () => {
  assert.equal(pace(samples([0, 0], [10, 5000], [20, 5001])), null);
  near(pace(samples([0, 0], ...steps(12, 10, 1, 5000).map(([s, v]) => [s + 10, v]))).rate, 0.1);
});

test('bursts and equal updates do not hide the rate', () => {
  const bursts = [0, 60, 120, 180, 240].flatMap((at, n) => [0, 1, 2, 3].map((i) => [at + i * 0.1, n * 4 + i]));
  const speed = pace(samples(...bursts));
  near(speed.rate, 4 / 60, 0.1);
  assert.ok(speed.until > START + 300_000, 'the rate stays between two bursts');
  const slow = Array.from({ length: 60 }, (_, i) => [i * 10, Math.floor(i / 6) * 10]);
  near(pace(samples(...slow)).rate, 1 / 6, 0.1);
});

test('the rate ends when the writer is silent', () => {
  assert.equal(pace(samples(...steps(20, 1, 1))).until, START + 29_000);
  assert.equal(pace(samples(...steps(5, 60, 1))).until, START + 360_000);
});

test('there is no estimate far beyond what the samples show', () => {
  const speed = pace(samples(...steps(11, 1, 1)));
  near(secondsLeft(speed, 10, 1000, START + 10_000), 990);
  assert.equal(secondsLeft(speed, 10, 1100, START + 10_000), null);
});

test('an estimate does not jump when the steps are not equal', () => {
  let random = 1; // The same numbers in each run.
  const next = () => (random = (random * 48_271) % 2_147_483_647) / 2_147_483_647;
  let time = 0;
  let value = 0;
  const all = [];
  let old = null;
  let changes = 0;
  let most = 0;
  let shown = 0;
  while (value < 600) {
    time += 0.5 + next(); // About 1 second, plus or minus 50%.
    value += 1;
    all.push([time, value]);
    const speed = pace(samples(...all.slice(-60)));
    const left = speed && secondsLeft(speed, value, 600, START + time * 1000);
    if (left === null || value < 20) continue;
    const text = durationText(left);
    if (text !== old?.text) changes++;
    if (old) most = Math.max(most, Math.abs(left - old.left) / old.left);
    old = left > 30 ? { text, left } : null;
    shown++;
    near(left, 600 - value, 0.25);
  }
  assert.ok(shown > 570, `${shown} of 580`);
  assert.ok(most < 0.05, `the largest step is ${most}`);
  assert.ok(changes < 120, `the text changes ${changes} times`);
});
