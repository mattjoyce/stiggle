// The register pane (SPEC.md 10.3, card R3.4).
//
// It owns all that is inside #registers, and widgets.css. It shows the
// registers of view.tab in their sequence.
//
// This is a placeholder: each value is plain text.
import { element, keyed, setText } from './dom.js';

// createWidgets is called one time. update(view) is called for each drawing,
// also each second when nothing changed, so that a rate or an age can change.
// Refer to page.js for the view.
export function createWidgets(pane) {
  let tabName = '';
  const cells = keyed(pane, {
    // The tab is in the key, or the bar of one tab would move to the value of
    // a register with the same name in the next tab. A different type gets a
    // new cell. A name has no "/".
    key: (register) => `${tabName}/${register.name}/${register.type}`,
    create: () => {
      const cell = element('div', 'cell');
      cell.append(element('span', 'source'), element('div', 'name'), element('div', 'value'));
      return cell;
    },
    update: (cell, register) => {
      const [source, name, value] = cell.children;
      setText(source, register.source);
      setText(name, register.name);
      setText(value, plain(register));
    },
  });
  return {
    update(view) {
      tabName = view.tab?.name ?? '';
      cells(view.tab?.registers ?? []);
    },
  };
}

function plain({ type, value }) {
  switch (type) {
    case 'progress':
      return `${value.value} / ${value.total}`;
    case 'status':
      return value.text ? `${value.state}: ${value.text}` : value.state;
    default:
      return value.value;
  }
}
