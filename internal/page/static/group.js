// The group view: the registers of each tab in a group (SPEC.md 10.5).
//
// It owns all that is inside #Group, the scroll position of #Group, and
// group.css. Three things are apart:
//
//   which tabs show     pick in tabs.js, as view.group
//   how they are placed columns below, and group.css
//   how one tab draws   widgets.js. Each pane has its own instance.
//
// A pane that has a fault says so, and the other panes continue.
import { element, keyed, setText } from './dom.js';
import { address, labelOf } from './tabs.js';
import { createWidgets } from './widgets.js';

// columns gives the number of columns for a number of tabs. A usual window has
// room for one or two rows of panes. If it is too narrow for the columns, the
// style sheet makes fewer.
export function columns(tabs) {
  return tabs <= 3 ? tabs : Math.ceil(tabs / 2);
}

// createGroup is called one time. Refer to page.js for the view, update and
// measure, and to widgets.js for remove and redraw.
export function createGroup(root, remove, redraw) {
  const box = element('div', 'group-panes');
  root.append(box);

  let view;
  let next;
  let shown = null; // The name of the group.
  let arrived = false; // true from the change of the group to the next measure
  const tops = new Map(); // The scroll position of each group that the user left.

  const widgets = new WeakMap(); // By pane.
  const panes = keyed(box, {
    key: (tab) => tab.name,
    create({ name }) {
      const pane = element('div', 'group-pane');
      const heading = element('h2', 'group-heading');
      const link = element('a', '');
      setText(link, labelOf(name));
      link.href = address(name);
      link.title = name;
      heading.append(link);
      pane.append(heading, element('p', 'group-fault', 'The page has a fault and does not show all values of this tab. Load it again.'));
      widgets.set(pane, createWidgets(pane, remove, redraw));
      return pane;
    },
    update(pane, tab) {
      const good = attempt(pane, (one) => {
        next = Math.min(next, one.update({ ...view, tab }));
      });
      if (good === pane.classList.contains('has-fault')) pane.classList.toggle('has-fault');
    },
  });

  // attempt gives false after a fault.
  function attempt(pane, step) {
    try {
      step(widgets.get(pane));
      return true;
    } catch (err) {
      console.error(err);
      return false;
    }
  }

  return {
    update(newest) {
      view = newest;
      next = Infinity;
      const name = view.group?.name ?? null;
      if (name !== shown) {
        if (shown !== null) tops.set(shown, root.scrollTop);
        arrived = name !== null;
        shown = name;
      }
      const tabs = view.group?.tabs ?? [];
      box.style.setProperty('--columns', columns(tabs.length));
      panes(tabs);
      return next;
    },
    measure() {
      for (const pane of box.children) if (!attempt(pane, (one) => one.measure())) pane.classList.add('has-fault');
      if (arrived) root.scrollTop = tops.get(shown) ?? 0;
      arrived = false;
    },
  };
}
