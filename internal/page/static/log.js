// The log pane (SPEC.md 10.2, card R3.5).
//
// It owns all that is inside #log, the scroll position of #log, and log.css.
// It shows the log of view.tab. The divider is in split.js.
//
// This is a placeholder: plain lines, and it follows the newest line only when
// the user is at the end.
import { clockTime, element, keyed } from './dom.js';

const NONE = [];

// createLog is called one time. update(view) is called for each drawing. Refer
// to page.js for the view.
export function createLog(pane) {
  // A line never changes, so the line itself is the key. Do not use its id: the
  // numbers can start again when the server starts again.
  const lines = keyed(pane, {
    key: (line) => line,
    create: (line) => element('div', `line ${line.level}`, `${clockTime(line.time)} ${line.source} ${line.text}`),
  });
  let shown = NONE;
  let tabName;
  return {
    update(view) {
      const log = view.tab?.log ?? NONE;
      if (log === shown) return;
      const atEnd = pane.scrollHeight - pane.scrollTop - pane.clientHeight < 4;
      const otherTab = view.tab?.name !== tabName;
      lines(log);
      if (atEnd || otherTab) pane.scrollTop = pane.scrollHeight;
      shown = log;
      tabName = view.tab?.name;
    },
  };
}
