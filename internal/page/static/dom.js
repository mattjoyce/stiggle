// Small functions for the parts of the page. All text goes through setText or
// textContent, never innerHTML: writers are not trusted. Do not make a CSS
// selector or a key of a plain object from a name; use keyed or a Map.

// element makes an element with a class, and text if there is some.
export function element(tag, className, text = '') {
  const made = document.createElement(tag);
  made.className = className;
  made.textContent = text;
  return made;
}

// setText changes the text only if it is different. A selection stays then.
export function setText(target, text) {
  const value = String(text);
  if (target.textContent !== value) target.textContent = value;
}

// keyed gives a function that makes the children of parent agree with a list.
// Each item keeps its element for as long as its key is in the list, and an
// element moves only if the sequence changes. Thus focus, scroll position and
// animations stay. The parent must have no other children.
//
//   key(item)              any value, also an object. It must be unique.
//   create(item)           gives the element.
//   update(element, item, index)  optional. Called for each item each time.
export function keyed(parent, { key, create, update = () => {} }) {
  let shown = new Map();
  return (items) => {
    const next = new Map();
    for (const item of items) {
      const id = key(item);
      next.set(id, shown.get(id) ?? create(item));
    }
    for (const [id, child] of shown) if (!next.has(id)) child.remove();
    shown = next;
    let place = parent.firstChild;
    let i = 0;
    for (const child of next.values()) {
      if (child === place) place = place.nextSibling;
      else parent.insertBefore(child, place);
      update(child, items[i], i);
      i++;
    }
  };
}

// keepScroll gives each tab or group its own scroll position in one element.
// Call show(name), or show(null), before a drawing, and restore() after it.
export function keepScroll(root) {
  const places = new Map();
  let shown = null;
  let arrived = false; // true from the change to the next restore
  return {
    show(name) {
      if (name === shown) return;
      if (shown !== null) places.set(shown, [root.scrollLeft, root.scrollTop]);
      shown = name;
      arrived = name !== null;
    },
    restore() {
      if (arrived) root.scrollTo(...(places.get(shown) ?? [0, 0]));
      arrived = false;
    },
  };
}

// clockTime gives the local time of day, for example 09:14:02.
export function clockTime(time) {
  return new Date(time).toLocaleTimeString('en-GB');
}
