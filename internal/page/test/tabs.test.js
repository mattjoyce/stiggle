import assert from 'node:assert/strict';
import { test } from 'node:test';
import { pick as pickFrom } from '../static/tabs.js';

// shown is the address of what the page showed last, without the "#".
const shownAs = (text) => text === null ? null : { name: text.replace(/\/$/, ''), group: text.endsWith('/') };
const choose = (state, hash, shown) => pickFrom(state, hash, shownAs(shown));
// pick gives the name of the tab, or the name of the group with a slash.
const pick = (tabs, hash, shown, removed = []) => {
  const { tab, group } = choose({ tabs, removed }, hash, shown);
  assert.ok(!tab || !group, 'not a tab and a group');
  return group ? `${group.name}/` : tab?.name ?? null;
};
const list = (...names) => names.map((name) => ({ name }));

test('the address gives the tab with that exact name (T14)', () => {
  const tabs = list('__proto__', 'a', 'a.b', 'a.b.c', 'constructor', 'slash/');
  assert.equal(choose({ tabs, removed: [] }, '#a', null).tab, tabs[1]);
  assert.equal(pick(tabs, '#a', 'a/'), 'a');
  assert.equal(pick(tabs, '#%61%2Eb%2Ec', 'a'), 'a.b.c');
  assert.equal(pick(tabs, '#__proto__', null), '__proto__');
  assert.equal(pick(tabs, '#constructor', null), 'constructor');
  assert.equal(pick(tabs, '#slash%2F', null), 'slash/');
});

test('a group address gives the group with all its tabs, also when a tab has its name (T30)', () => {
  const tabs = list('a', 'a.b', 'a.b.c', 'ab.c', 'build.linux.arm', 'build.windows', 'solo');
  assert.deepEqual(choose({ tabs, removed: [] }, '#a/', 'a.b'), {
    tab: null, group: { name: 'a', tabs: tabs.slice(0, 3) }, notice: '', stay: false,
  });
  assert.deepEqual(choose({ tabs, removed: [] }, '#build/', null).group, { name: 'build', tabs: tabs.slice(4, 6) });
  assert.equal(pick(tabs, '', 'a/'), 'a/');
});

test('there are only two levels, and a tab without a dot is not a group', () => {
  const tabs = list('a', 'a.b', 'a.b.c', 'solo');
  for (const hash of ['#a.b/', '#solo/', '#__proto__/']) {
    const { tab, group, notice, stay } = choose({ tabs, removed: [] }, hash, 'solo');
    assert.deepEqual([tab, group, notice, stay], [tabs[3], null, 'Tab or group not found', true], hash);
  }
});

test('an unresolved address can keep the view and resolve later', () => {
  const tabs = list('a', 'c', 'g.one');
  for (const hash of ['#late', '#job/', '#A', '#%', '#%C0%AF']) {
    assert.equal(pick(tabs, hash, 'c'), 'c');
    assert.equal(pick(tabs, hash, 'g/'), 'g/');
  }
  assert.equal(pick(list('a', 'c', 'late'), '#late', 'c'), 'late');
  assert.equal(pick(list('a', 'c', 'job.first'), '#job/', 'c'), 'job/');
  assert.equal(pick([], '#late', null), null);
});

test('adding earlier tabs keeps the shown or addressed tab', () => {
  const tabs = list('a', 'job', 'job.first', 'job.second');
  assert.equal(pick(tabs, '', 'job.second'), 'job.second');
  assert.equal(pick(tabs, '#job.second', 'job.second'), 'job.second');
});

test('removal goes to the next or previous tab in the group, then to a nearby group', () => {
  const tabs = list('a', 'job', 'job.first', 'job.third', 'z');
  assert.equal(pick(tabs, '#job.second', 'job.second', ['job.second']), 'job.third');
  assert.equal(pick(tabs, '#job.z', 'job.z', ['job.z']), 'job.third');
  assert.equal(pick(list('job.first', 'z'), '#job', 'job', ['job']), 'job.first', 'the tab beside it, not the group');
  assert.equal(pick(list('a', 'z'), '#job.first', 'job.first', ['job.first']), 'z');
  assert.equal(pick(list('a', 'z'), '#zz', 'zz', ['zz']), 'z');
  assert.equal(pick([], '#a', 'a', ['a']), null);
});

test('an open group stays until its last tab is removed, then the page shows the tab beside it', () => {
  const after = (tabs, hash = '#job/') => {
    const { tab, group, notice, stay } = choose({ tabs, removed: ['job.first', 'job.second'] }, hash, 'job/');
    return [group ? `${group.name}/` : tab?.name ?? null, notice, stay];
  };
  assert.deepEqual(after(list('a', 'job.third', 'z')), ['job/', '', false]);
  assert.deepEqual(after(list('a', 'job', 'z')), ['job', '', false], 'the tab with the name of the group is no group');
  assert.deepEqual(after(list('a', 'z')), ['z', '', false]);
  assert.deepEqual(after(list('a')), ['a', '', false]);
  assert.deepEqual(after([]), [null, '', false]);
  assert.deepEqual(after(list('a.one', 'a.two')), ['a.two', '', false], 'the last tab of the group before it');
  assert.deepEqual(after(list('k-tools', 'k.one')), ['k.one', '', false], 'the sequence of the groups, not of the full names');
  assert.deepEqual(after(list('a', 'z'), '#job'), ['z', '', false]);
});

test('a group that is only missing keeps its address, and comes back', () => {
  const state = (...names) => ({ tabs: list(...names), removed: [] });
  for (const hash of ['#job/', '#job']) {
    const { tab, notice, stay } = choose(state('a', 'z'), hash, 'job/');
    assert.deepEqual([tab?.name, notice, stay], ['z', 'Tab or group not found', true]);
    assert.equal(choose(state('a', 'job.first', 'z'), hash, 'z').group.name, 'job');
  }
});

test('a tab that is only missing keeps its address, and comes back (T8)', () => {
  const state = (...names) => ({ tabs: list(...names), removed: [] });
  assert.deepEqual(choose(state(), '#job.two', 'job.two'), { tab: null, group: null, notice: 'Tab or group not found', stay: true });
  assert.deepEqual(choose(state('a'), '#job.two', 'job.two'), { tab: { name: 'a' }, group: null, notice: 'Tab or group not found', stay: true });
  assert.deepEqual(choose(state('a', 'job.two'), '#job.two', 'a'), { tab: { name: 'job.two' }, group: null, notice: '', stay: false });
});

test('an address without a slash opens the group and waits for the tab', () => {
  const state = (...names) => ({ tabs: list(...names), removed: [] });
  for (const shown of ['a', 'a.b', 'a/', null]) {
    const { group, notice, stay } = choose(state('a.a', 'a.b'), '#a', shown);
    assert.deepEqual([group?.name, notice, stay], ['a', '', true], String(shown));
  }
  // The tab was removed before the user opened the address.
  assert.equal(choose({ ...state('a.a'), removed: ['a'] }, '#a', 'z').group.name, 'a');
  assert.equal(choose({ ...state('a.a'), removed: ['a'] }, '#a', 'a/').group.name, 'a');
  assert.deepEqual(choose(state('a', 'a.b'), '#a', 'a/'), { tab: { name: 'a' }, group: null, notice: '', stay: false });
});
