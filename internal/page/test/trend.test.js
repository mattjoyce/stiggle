import assert from 'node:assert/strict';
import { test } from 'node:test';
import { trendPoints } from '../static/trend.js';

const START = Date.parse('2026-01-01T00:00:00Z');
// samples makes samples from pairs of [seconds, value].
const samples = (...pairs) => pairs.map(([seconds, value]) => [new Date(START + seconds * 1000).toISOString(), value]);
const line = (...pairs) => trendPoints(samples(...pairs), 100, 20);

test('x is the time and y the value, with the highest value at the top', () => {
  assert.deepEqual(line([0, 10], [1, 20], [10, 30]), [[0, 20], [10, 10], [100, 0]]);
  assert.deepEqual(line([0, 5], [5, -5], [10, 0]), [[0, 0], [50, 20], [100, 10]]);
});

test('there is no line without samples at 2 different times', () => {
  for (const given of [undefined, null, {}, 'text', [], samples([0, 1]), samples([5, 1], [5, 9]),
    [null, 3, {}, [], ['x', 1]], [...samples([0, 1]), ['not a time', 2], ['2026-01-01T00:01:00Z', 'x']]]) {
    assert.deepEqual(trendPoints(given, 100, 20), [], JSON.stringify(given));
  }
  assert.equal(line([0, 1], [1, 2]).length, 2);
});

test('broken samples are left out', () => {
  const given = [null, ...samples([0, 0]), ['x', 500], ...samples([5, null], [5, '9'], [5, NaN], [5, Infinity]),
    [null, 3], [], samples([10, 4])[0]];
  assert.deepEqual(trendPoints(given, 100, 20), [[0, 20], [100, 0]]);
});

test('equal values give a flat line in the middle', () => {
  assert.deepEqual(line([0, 7], [2, 7], [4, 7]), [[0, 10], [50, 10], [100, 10]]);
  assert.deepEqual(line([0, 0], [1, 0]), [[0, 10], [100, 10]]);
});

test('samples at the same time are at the same place', () => {
  assert.deepEqual(line([0, 0], [1, 0], [1, 4], [2, 4]), [[0, 20], [50, 20], [50, 0], [100, 0]]);
});

test('very large, very small and negative values stay in the box', () => {
  const huge = Number.MAX_VALUE;
  assert.deepEqual(line([0, -huge], [1, 0], [2, huge]), [[0, 20], [50, 10], [100, 0]]);
  assert.deepEqual(line([0, 1e300], [1, 1e300]), [[0, 10], [100, 10]]);
  assert.deepEqual(line([0, -1e300], [1, 1e300]), [[0, 20], [100, 0]]);
  assert.deepEqual(line([0, -30], [1, -10]), [[0, 20], [100, 0]]);
  assert.deepEqual(line([0, 0], [1, 5e-324]), [[0, 20], [100, 0]]);
  for (const values of [[1e300, 1.0000000000000002e300], [0, 5e-324], [5e-324, 1e-323], [1e15, 1e15 + 1], [-huge, -huge]]) {
    for (const [x, y] of line([0, values[0]], [1, values[1]])) {
      assert.ok(x >= 0 && x <= 100 && y >= 0 && y <= 20, `${values}: ${x},${y}`);
    }
  }
});
