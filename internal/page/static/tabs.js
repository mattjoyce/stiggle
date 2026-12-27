// The tab strip and the addresses (SPEC.md 10.1 and 10.7, card R3.3).
//
// The address holds the selection. The page calls pick before each drawing,
// and passes the tab it last showed so a missing tab can have a neighbour.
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

function resolve(tabs, hash, shown) {
  const current = tabs.find((tab) => tab.name === shown);
  const fallback = () => current ?? neighbour(tabs, shown);

  if (!hash || hash === '#') return { tab: fallback() };
  const target = readAddress(hash);
  if (!target) return { tab: fallback(), notice: 'Invalid address' };

  if (!target.group) {
    const exact = tabs.find((tab) => tab.name === target.name);
    if (exact) return { tab: exact };
    if (target.name === shown) return { tab: fallback() };
  }

  const members = tabs.filter((tab) => groupOf(tab.name) === target.name);
  if (members.some((tab) => tab.name !== target.name)) return { tab: members[0] };

  return { tab: fallback(), notice: 'Tab or group not found' };
}

// tabs are in name order. hash can be any text. shown is a name or null.
export function pick(tabs, hash, shown) {
  return resolve(tabs, hash, shown).tab;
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
      if (item.current) link.setAttribute('aria-current', item.group ? 'true' : 'page');
      else link.removeAttribute('aria-current');
    },
  });
}

function showCurrent(row) {
  const link = row.querySelector('[aria-current]');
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
  const reveal = () => {
    showCurrent(upper);
    showCurrent(lower);
  };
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
      const { notice = '' } = resolve(tabs, hash, shown);
      setText(status, notice);
      if (!notice) {
        // Keep the tab when an earlier tab arrives. Keep Back for user clicks.
        const next = selected === null ? '' : address(selected);
        if (next !== hash) history.replaceState(history.state, '', next || location.pathname + location.search);
      }

      if (shown === selected && tabs.length === names.length &&
          tabs.every((tab, i) => tab.name === names[i])) return;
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
      reveal();
    },
  };
}
