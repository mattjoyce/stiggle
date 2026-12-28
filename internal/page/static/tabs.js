// The tab strip and the addresses (SPEC.md 10.1 and 10.7, card R3.3).
//
// The address holds the selection. The page calls pick before each drawing,
// and passes the tab it last showed so a removed tab can have a neighbour.
import { element, keyed, setText } from './dom.js';

function groupOf(name) {
  const dot = name.indexOf('.');
  return dot < 0 ? name : name.slice(0, dot);
}

function address(name, group = false) {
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

function neighbour(tabs, shown) {
  if (shown === null) return tabs[0] ?? null;
  const group = groupOf(shown);
  const peers = tabs.filter((tab) => groupOf(tab.name) === group);
  const choices = peers.length ? peers : tabs;
  return choices.find((tab) => tab.name >= shown) ?? choices.at(-1) ?? null;
}

// pick gives { tab, notice, stay }: the tab to show or null, why it is not the
// tab of the address, and if the address must stay because the page waits for its
// tab. state is from store.js, with its tabs in name order. hash can be any
// text. shown is a name or null.
export function pick({ tabs, removed }, hash, shown) {
  const nearest = () => tabs.find((tab) => tab.name === shown) ?? neighbour(tabs, shown);

  if (!hash || hash === '#') return { tab: nearest(), notice: '', stay: false };
  const target = readAddress(hash);
  if (!target) return { tab: nearest(), notice: 'Invalid address', stay: true };

  if (!target.group) {
    const exact = tabs.find((tab) => tab.name === target.name);
    if (exact) return { tab: exact, notice: '', stay: false };
    if (target.name === shown && removed.includes(shown)) return { tab: nearest(), notice: '', stay: false };
  }

  const members = tabs.filter((tab) => groupOf(tab.name) === target.name);
  if (members.some((tab) => tab.name !== target.name)) {
    // Without the slash, a tab with that exact name can still come (back).
    if (target.group) return { tab: members[0], notice: '', stay: false };
    const inGroup = shown !== null && groupOf(shown) === target.name;
    return { tab: inGroup ? nearest() : members[0], notice: '', stay: true };
  }

  return { tab: nearest(), notice: 'Tab or group not found', stay: true };
}

function linksIn(row) {
  return keyed(row, {
    key: (item) => item.name,
    create: () => {
      const link = element('a', 'strip-link');
      link.append(element('span', 'strip-label'));
      return link;
    },
    update(link, item) {
      setText(link.firstChild, item.label);
      link.href = address(item.name, item.group);
      link.classList.toggle('strip-group', item.group);
      // A tab can have the name of its group.
      if (item.group) link.setAttribute('aria-label', `${item.name}, group`);
      else link.removeAttribute('aria-label');
      if (item.current) link.setAttribute('aria-current', item.group ? 'true' : 'page');
      else link.removeAttribute('aria-current');
    },
  });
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
  let shown = null;
  return {
    update(view) {
      const tabs = view.state.tabs;
      const selected = view.tab?.name ?? null;
      const hash = location.hash;
      setText(status, view.live ? view.notice : ''); // Old values cannot tell what exists.
      if (!view.stay) {
        // Keep the tab when an earlier tab arrives. Keep Back for user clicks.
        const next = selected === null ? '' : address(selected);
        if (next !== hash) history.replaceState(history.state, '', next || location.pathname + location.search);
      }

      if (shown === selected && tabs.length === names.length &&
          tabs.every((tab, i) => tab.name === names[i])) return;
      // A change of the list must not scroll away from the place of the user:
      // the link with the focus, or else the current tab, if all of it is visible.
      const moved = shown !== selected;
      const stays = rows.map((row) => [document.activeElement, currentIn(row)]
        .find((link) => row.contains(link) && isVisible(row, link)));
      shown = selected;
      names = tabs.map((tab) => tab.name);

      const groups = new Map();
      for (const name of names) {
        const group = groupOf(name);
        if (!groups.has(group)) groups.set(group, []);
        groups.get(group).push(name);
      }
      const activeGroup = selected === null ? null : groupOf(selected);
      const focused = document.activeElement;
      const hadFocus = strip.contains(focused);
      upperLinks([...groups.keys()].sort().map((name) => ({
        name, label: name, group: groups.get(name).some((tab) => tab !== name), current: name === activeGroup,
      })));
      const members = groups.get(activeGroup) ?? [];
      lower.hidden = !members.some((name) => name !== activeGroup);
      lowerLinks(lower.hidden ? [] : members.map((name) => ({
        name, label: name === activeGroup ? name : name.slice(activeGroup.length + 1), group: false, current: name === selected,
      })));
      if (hadFocus && !focused.isConnected) {
        (lower.querySelector('[aria-current]') ?? upper.querySelector('[aria-current]'))?.focus({ preventScroll: true });
      }
      if (moved) reveal();
      else rows.forEach((row, i) => show(row, stays[i]?.isConnected ? stays[i] : null));
    },
  };
}
