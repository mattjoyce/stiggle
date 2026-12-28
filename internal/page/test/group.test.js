import assert from 'node:assert/strict';
import { test } from 'node:test';
import { columns } from '../static/group.js';

test('up to three tabs are in one row, and more tabs in two rows', () => {
  assert.deepEqual([1, 2, 3, 4, 5, 6, 7, 12, 100].map(columns), [1, 2, 3, 2, 3, 3, 4, 6, 50]);
  for (let tabs = 1; tabs <= 100; tabs++) {
    assert.ok(Math.ceil(tabs / columns(tabs)) <= 2 && columns(tabs) <= tabs, `${tabs} tabs`);
  }
});
