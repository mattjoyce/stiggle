import assert from 'node:assert/strict';
import { test } from 'node:test';
import { layout } from '../static/layout.js';

const pack = (...sizes) => layout(sizes.map((size) => ({ size })));
const geometry = (panes) => panes.map((pane) => pane.map(({ index, x, y, width, height }) => [index, x, y, width, height]));

test('T28: wide uses the left or right half of a pane', () => {
  assert.deepEqual(geometry(pack('wide', 'wide', 'wide')), [
    [[0, 0, 0, 2, 4], [1, 2, 0, 2, 4]],
    [[2, 0, 0, 2, 4]],
  ]);
});

test('T29: three registers with no known size each use one eighth of a pane', () => {
  assert.deepEqual(geometry(pack(undefined, 'future-size', 'toString')), [
    [[0, 0, 0, 1, 2], [1, 1, 0, 1, 2], [2, 0, 2, 1, 2]],
  ]);
});

test('keep the given sizes and try the medium default with the actual placement', () => {
  assert.deepEqual(geometry(pack('wide', 'large', 'medium', undefined)), [
    [[0, 0, 0, 2, 4], [1, 2, 0, 2, 2], [2, 2, 2, 1, 2], [3, 3, 2, 1, 2]],
  ]);
  // With the medium default, the last register needs a second pane.
  assert.deepEqual(geometry(pack('small', 'wide', 'large', undefined, undefined)), [
    [[0, 0, 0, 1, 1], [1, 2, 0, 2, 4], [2, 0, 2, 2, 2], [3, 0, 1, 1, 1], [4, 1, 0, 1, 1]],
  ]);
  assert.deepEqual(geometry(pack(undefined, 'wide', 'wide')), [
    [[0, 0, 0, 1, 1], [1, 2, 0, 2, 4]], [[2, 0, 0, 2, 4]],
  ]);
});

test('a later small register can fill the first free cell in an earlier pane', () => {
  assert.deepEqual(geometry(pack('medium', 'wide', 'wide', 'small', 'small')), [
    [[0, 0, 0, 1, 2], [1, 2, 0, 2, 4], [3, 1, 0, 1, 1], [4, 1, 1, 1, 1]],
    [[2, 0, 0, 2, 4]],
  ]);
});

test('empty tabs have no cells and an occupied tab can use as many panes as it needs', () => {
  assert.deepEqual(pack(), []);
  assert.deepEqual(pack(...Array(100).fill('wide')).map((pane) => pane.length), Array(50).fill(2));
  assert.deepEqual(pack(...Array(100)).map((pane) => pane.length), [16, 16, 16, 16, 16, 16, 4]);
});

test('random layouts place every register once, in its pane and without overlap', () => {
  for (const sizes of examples()) {
    const indices = [];
    for (const pane of pack(...sizes)) {
      const occupied = new Set();
      assert.ok(pane.length > 0);
      for (const { index, x, y, width, height } of pane) {
        assert.ok(Number.isInteger(x) && Number.isInteger(y));
        assert.ok(width > 0 && height > 0 && x >= 0 && y >= 0 && x + width <= 4 && y + height <= 4);
        for (let row = y; row < y + height; row++) {
          for (let column = x; column < x + width; column++) {
            const unit = row * 4 + column;
            assert.ok(!occupied.has(unit), `overlap at ${column},${row}`);
            occupied.add(unit);
          }
        }
        indices.push(index);
      }
    }
    assert.deepEqual(indices.sort((a, b) => a - b), sizes.map((_, index) => index));
  }
});

test('adding a register keeps all earlier cells unless the automatic size changes', () => {
  const asSequence = (sizes) => pack(...sizes).flatMap((pane, i) => pane.map((cell) => ({ ...cell, pane: i })))
    .sort((a, b) => a.index - b.index);
  for (const sizes of examples()) {
    const before = asSequence(sizes.slice(0, -1));
    const after = asSequence(sizes).slice(0, -1);
    const automatic = sizes.findIndex((size) => size === undefined || size === 'future-size');
    if (before[automatic]?.height === 2 && after[automatic]?.height === 1) continue;
    assert.deepEqual(after, before);
  }
  assert.deepEqual(pack(...Array(8))[0].map(({ height }) => height), Array(8).fill(2));
  assert.deepEqual(pack(...Array(9))[0].map(({ height }) => height), Array(9).fill(1));
});

function* examples() {
  let seed = 720;
  const random = (limit) => {
    seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0;
    return (seed >>> 16) % limit;
  };
  const choices = [undefined, 'small', 'medium', 'large', 'wide', 'future-size'];
  for (let i = 0; i < 500; i++) {
    yield Array.from({ length: 1 + random(100) }, () => choices[random(choices.length)]);
  }
}
