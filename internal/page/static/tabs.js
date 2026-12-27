// The tab strip and the addresses (SPEC.md 10.1 and 10.7, card R3.3).
//
// It owns all that is inside #strip, tabs.css, and the meaning of the address.
// The address (location.hash) is the only place that holds the selection: to
// select a tab, change the address. The page then calls pick and update.
//
// This is a placeholder: a flat list of links, with no groups.
import { keyed, setText } from './dom.js';

// pick gives the tab to show, or null if there are no tabs. It has no DOM.
//   tabs    all tabs, in the sequence of their names
//   hash    location.hash, for example "#a.b". Anybody can write a link, so it
//           can be any text.
//   shown   the name of the tab that the page showed last, or null. It stays
//           when the address gives no tab; a new tab must not take its place.
export function pick(tabs, hash, shown) {
  const named = (name) => tabs.find((tab) => tab.name === name);
  return named(hash.slice(1)) ?? named(shown) ?? tabs[0] ?? null;
}

// createTabs is called one time. update(view) is called for each drawing.
// Refer to page.js for the view.
export function createTabs(strip) {
  let selected = null;
  const links = keyed(strip, {
    key: (tab) => tab.name,
    create: () => document.createElement('a'),
    update: (link, tab) => {
      setText(link, tab.name);
      link.href = `#${tab.name}`;
      if (tab === selected) link.setAttribute('aria-current', 'page');
      else link.removeAttribute('aria-current');
    },
  });
  return {
    update(view) {
      selected = view.tab;
      links(view.state.tabs);
    },
  };
}
