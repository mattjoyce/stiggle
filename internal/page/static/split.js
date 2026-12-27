// The division between the panes (SPEC.md 10.2 rule 4, card R3.5).
//
// It owns the attributes of #split (not its two children) and its own button
// in #tools. It does not depend on the state, so it has no update.
//
// The words here are about the panes. The library names the orientation after
// the movement of the divider: "vertical" puts one pane above the other.

const KEY = 'stiggle.split';
const ORIENTATION = { stacked: 'vertical', beside: 'horizontal' };
// The register pane in percent. The limits are --min and --max of page.css.
const START = { stacked: 65, beside: 60 };
const LEAST = 10;
const MOST = 90;
const NARROW = '(max-width: 640px)'; // A phone in the hand.

const within = (position) => Math.min(MOST, Math.max(LEAST, position));

// load gives the settings of the user. The storage can fail or contain
// anything; each part that is not usable gets its default.
function load() {
  let kept;
  try {
    kept = JSON.parse(localStorage.getItem(KEY));
  } catch { /* Defaults. */ }
  const settings = { direction: Object.hasOwn(ORIENTATION, kept?.direction) ? kept.direction : 'stacked' };
  for (const [direction, start] of Object.entries(START)) {
    settings[direction] = Number.isFinite(kept?.[direction]) ? within(kept[direction]) : start;
  }
  return settings;
}

// createSplit is called one time.
export function createSplit(split, tools) {
  const settings = load();
  const narrow = matchMedia(NARROW);
  const direction = () => (narrow.matches ? 'stacked' : settings.direction);
  const save = () => {
    try {
      localStorage.setItem(KEY, JSON.stringify(settings));
    } catch { /* The setting lasts until the page loads again. */ }
  };

  const button = document.createElement('wa-button');
  button.size = 'xs';
  button.appearance = 'plain';
  const icon = document.createElement('wa-icon');
  icon.name = 'table-columns';
  button.append(icon);
  tools.append(button);

  async function show() {
    const now = direction();
    const other = now === 'stacked' ? 'beside' : 'stacked';
    button.hidden = narrow.matches;
    icon.label = `Put the log ${other === 'beside' ? 'beside' : 'below'} the registers`;
    button.title = icon.label;
    icon.style.rotate = other === 'stacked' ? '90deg' : '';
    const changed = split.orientation !== ORIENTATION[now];
    split.orientation = ORIENTATION[now];
    split.position = settings[now];
    if (!changed) return;
    await split.updateComplete;
    // Version 3.16.0 measures itself only when it enters the page. Without
    // this, the divider moves in the wrong direction. The panes lose their
    // scroll position when they leave the page.
    const panes = [...split.children].map((pane) => [pane, pane.scrollTop]);
    split.replaceWith(split);
    for (const [pane, top] of panes) pane.scrollTop = top;
  }

  // The library permits 0 and 100, and only draws the limit. Keep the value in
  // the limit also, or the keys seem to do nothing there.
  split.addEventListener('wa-reposition', () => {
    const now = direction();
    if (split.orientation !== ORIENTATION[now]) return;
    // A panel with no size gives no number.
    if (!Number.isFinite(split.position)) split.position = settings[now];
    else if (split.position !== within(split.position)) split.position = within(split.position);
    else if (Math.abs(split.position - settings[now]) > 0.01) {
      settings[now] = split.position;
      save();
    }
  });
  button.addEventListener('click', () => {
    settings.direction = direction() === 'stacked' ? 'beside' : 'stacked';
    save();
    show();
  });
  narrow.addEventListener('change', show);
  show();
}
