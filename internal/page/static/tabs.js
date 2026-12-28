// The tab strip with its numbers, and the addresses (SPEC.md 10.1, 10.6 and
// 10.7). badges.js has the rule for the numbers.
//
// The address holds the selection: a tab, or a group. The page calls pick before
// each drawing, and passes what it last showed, so that a tab or a group that is
// removed can have a neighbour.
import { KINDS, badgeText, countTab, sum } from './badges.js';
import { element, keyed, setText } from './dom.js';

function groupOf(name) {
  const dot = name.indexOf('.');
  return dot < 0 ? name : name.slice(0, dot);
}

// labelOf gives the name of a tab without its group. The tab with the name of
// the group keeps it.
export function labelOf(name) {
  return name.slice(name.indexOf('.') + 1);
}

export function address(name, group = false) {
  return '#' + encodeURIComponent(name) + (group ? '/' : '');
}

function readAddress(hash) {
  if (!hash.startsWith('#')) return null;
  // An encoded slash belongs to the name. Only a literal slash ends a group link.
  const group = hash.endsWith('/');
  try {
    return { name: decodeURIComponent(hash.slice(1, group ? -1 : undefined)), group };
  } catch {
    return null;
  }
}

const membersOf = (tabs, group) => tabs.filter((tab) => groupOf(tab.name) === group);

// openGroup gives { name, tabs }, or null if there is no such group. A tab
// without a dot is not a group.
function openGroup(tabs, name) {
  const members = membersOf(tabs, name);
  return members.some((tab) => tab.name !== name) ? { name, tabs: members } : null;
}

// neighbour gives the tab beside a tab or a group that is not there: in its
// group, or else in the group beside it. The strip has the same sequence.
function neighbour(tabs, name) {
  const own = groupOf(name);
  const groups = [...new Set(tabs.map((tab) => groupOf(tab.name)))].sort();
  const group = groups.find((other) => other >= own) ?? groups.at(-1);
  const members = membersOf(tabs, group);
  if (group !== own) return members.at(group > own ? 0 : -1) ?? null;
  return members.find((tab) => tab.name >= name) ?? members.at(-1);
}

// pick gives { tab, group, notice, stay }:
//
//   tab     the tab to show, or null
//   group   the group to show, as { name, tabs }, or null. Not both.
//   notice  why this is not what the address says, or ''
//   stay    true if the address must stay, because the page waits for its tab
//
// state is from store.js, with its tabs in name order. hash can be any text.
// shown is what the page showed last, as { name, group }, or null. Its group is
// true or false, as in an address.
export function pick({ tabs, removed }, hash, shown) {
  const give = ({ tab = null, group = null }, notice = '', stay = false) => ({ tab, group, notice, stay });
  const nearest = () => {
    const group = shown?.group ? openGroup(tabs, shown.name) : null;
    return group ? { group } : { tab: shown ? neighbour(tabs, shown.name) : tabs[0] };
  };

  if (!hash || hash === '#') return give(nearest());
  const target = readAddress(hash);
  if (!target) return give(nearest(), 'Invalid address', true);

  if (!target.group) {
    const tab = tabs.find(({ name }) => name === target.name);
    if (tab) return give({ tab });
    if (shown && !shown.group && shown.name === target.name && removed.includes(target.name)) return give(nearest());
  }
  // Without the slash, a tab with that exact name can still come (back).
  const group = openGroup(tabs, target.name);
  if (group) return give({ group }, '', !target.group);
  // The last tab of the open group was removed. After a restart of the server
  // nothing is removed, and the group can come back.
  if (shown?.group && shown.name === target.name && removed.some((name) => groupOf(name) === target.name)) return give(nearest());
  return give(nearest(), 'Tab or group not found', true);
}

const icons = { blocked: 'hand', error: 'circle-xmark', stale: 'clock' };

// badgesIn gives a function that shows counts, without those that are zero.
function badgesIn(parent) {
  const show = keyed(parent, {
    key: ({ kind }) => kind,
    create: ({ kind }) => {
      const badge = element('span', `badge badge-${kind}`);
      const icon = element('wa-icon', 'badge-icon');
      icon.name = icons[kind];
      badge.append(icon, element('span', 'badge-count'));
      return badge;
    },
    update(badge, { kind, count }) {
      setText(badge.lastChild, count);
      badge.title = badgeText(kind, count);
    },
  });
  return (counts) => show(KINDS.filter((kind) => counts[kind] > 0).map((kind) => ({ kind, count: counts[kind] })));
}

// linksIn gives list(items), which shows the links, and count(countsOf), which
// shows their numbers. countsOf gives the counts of an item. An item is
//
//   name, group  its address
//   label        its text
//   all          true for the item of the group view. It has no numbers, because
//                the link of the group above it has them.
//   current      true if the page shows it, or a tab of it
function linksIn(row) {
  let items = [];
  const badges = new WeakMap(); // The function for the numbers of each link.
  const links = keyed(row, {
    key: (item) => (item.all ? null : item.name), // A tab can have the name of its group.
    create: () => {
      const link = element('a', 'strip-link');
      const name = element('span', 'strip-name');
      name.append(element('span', 'strip-label'));
      const numbers = element('span', 'strip-badges');
      link.append(name, numbers);
      badges.set(link, badgesIn(numbers));
      return link;
    },
    update(link, item) {
      setText(link.firstChild.firstChild, item.label);
      link.href = address(item.name, item.group);
      link.classList.toggle('strip-group', item.group && !item.all);
      link.classList.toggle('strip-all', item.all === true);
      if (item.current) link.setAttribute('aria-current', item.group && !item.all ? 'true' : 'page');
      else link.removeAttribute('aria-current');
    },
  });
  return {
    list(next) {
      items = next;
      links(items);
    },
    count(countsOf) {
      items.forEach((item, i) => {
        const link = row.children[i];
        if (item.all) {
          link.setAttribute('aria-label', `all tabs of ${item.name}`);
          return;
        }
        const counts = countsOf(item);
        // A tab can have the name of its group.
        const name = [item.label, ...(item.group ? ['group'] : []),
          ...KINDS.filter((kind) => counts[kind] > 0).map((kind) => badgeText(kind, counts[kind]))].join(', ');
        if (link.getAttribute('aria-label') === name) return; // It contains all that shows here.
        link.setAttribute('aria-label', name);
        badges.get(link)(counts);
      });
    },
  };
}

function isVisible(row, link) {
  const edge = row.getBoundingClientRect();
  const box = link.getBoundingClientRect();
  return box.left >= edge.left - 1 && box.right <= edge.right + 1;
}

function show(row, link) {
  if (!link || row.hidden) return;
  const edge = row.getBoundingClientRect();
  const box = link.getBoundingClientRect();
  if (box.left < edge.left) row.scrollLeft += box.left - edge.left;
  else if (box.right > edge.right) row.scrollLeft += box.right - edge.right;
}

export function createTabs(strip) {
  const upper = element('div', 'strip-row');
  upper.setAttribute('role', 'group');
  upper.setAttribute('aria-label', 'Groups and ungrouped tabs');
  const detail = element('div', 'strip-detail');
  const lower = element('div', 'strip-row');
  lower.setAttribute('role', 'group');
  lower.setAttribute('aria-label', 'Tabs in the current group');
  lower.hidden = true;
  const status = element('p', 'strip-status');
  status.setAttribute('role', 'status');
  detail.append(lower, status);
  strip.append(upper, detail);

  const upperLinks = linksIn(upper);
  const lowerLinks = linksIn(lower);
  const rows = [upper, lower];
  const currentIn = (row) => row.querySelector('[aria-current]');
  const reveal = () => rows.forEach((row) => show(row, currentIn(row)));
  const resize = new ResizeObserver(reveal);
  resize.observe(upper);
  resize.observe(lower);

  let names = [];
  let shown = ''; // The address of what the page shows.
  return {
    update(view) {
      showLinks(view);
      showCounts(view);
    },
  };

  function showCounts(view) {
    const tabs = new Map(view.state.tabs.map((tab) => [tab.name, countTab(view, tab)]));
    const groups = new Map();
    for (const [name, counts] of tabs) {
      const group = groupOf(name);
      groups.set(group, sum([groups.get(group), counts]));
    }
    const countsOf = ({ name, group }) => (group ? groups : tabs).get(name);
    upperLinks.count(countsOf);
    lowerLinks.count(countsOf);
  }

  // showLinks changes the links only if the tabs or the selection changed.
  function showLinks(view) {
    const tabs = view.state.tabs;
    const { tab, group } = view;
    const selected = group ? address(group.name, true) : tab ? address(tab.name) : '';
    setText(status, view.live ? view.notice : ''); // Old values cannot tell what exists.
    // Keep the tab when an earlier tab arrives. Keep Back for user clicks.
    if (!view.stay && selected !== location.hash) {
      history.replaceState(history.state, '', selected || location.pathname + location.search);
    }

    if (shown === selected && tabs.length === names.length &&
        tabs.every(({ name }, i) => name === names[i])) return;
    // A change of the list must not scroll away from the place of the user:
    // the link with the focus, or else the current tab, if all of it is visible.
    const moved = shown !== selected;
    const stays = rows.map((row) => [document.activeElement, currentIn(row)]
      .find((link) => row.contains(link) && isVisible(row, link)));
    shown = selected;
    names = tabs.map(({ name }) => name);

    const groups = new Map();
    for (const name of names) {
      const key = groupOf(name);
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key).push(name);
    }
    const activeGroup = group?.name ?? (tab ? groupOf(tab.name) : null);
    const focused = document.activeElement;
    const hadFocus = strip.contains(focused);
    upperLinks.list([...groups.keys()].sort().map((name) => ({
      name, label: name, group: groups.get(name).some((member) => member !== name), current: name === activeGroup,
    })));
    const members = groups.get(activeGroup) ?? [];
    lower.hidden = !members.some((name) => name !== activeGroup);
    lowerLinks.list(lower.hidden ? [] : [
      { name: activeGroup, label: 'all', group: true, all: true, current: Boolean(group) },
      ...members.map((name) => ({ name, label: labelOf(name), group: false, current: name === tab?.name })),
    ]);
    if (hadFocus && !focused.isConnected) {
      (lower.querySelector('[aria-current]') ?? upper.querySelector('[aria-current]'))?.focus({ preventScroll: true });
    }
    if (moved) reveal();
    else rows.forEach((row, i) => show(row, stays[i]?.isConnected ? stays[i] : null));
  }
}
