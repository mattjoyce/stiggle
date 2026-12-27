import assert from 'node:assert/strict';
import { test } from 'node:test';
import { pick } from '../static/tabs.js';

const tabs = ['__proto__', 'a', 'a.b', 'c'].map((name) => ({ name }));

test('the address gives the tab with that exact name', () => { // SPEC T14
  assert.equal(pick(tabs, '#a', null).name, 'a');
  assert.equal(pick(tabs, '#a.b', 'c').name, 'a.b');
  assert.equal(pick(tabs, '#__proto__', null).name, '__proto__');
});

test('without a correct address the tab that is shown stays', () => {
  assert.equal(pick(tabs, '', 'c').name, 'c');
  assert.equal(pick(tabs, '#%', 'c').name, 'c');
  assert.equal(pick(tabs, '#constructor', 'removed').name, '__proto__');
  assert.equal(pick([], '#a', 'a'), null);
});
