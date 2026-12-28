// The removal of a register, a log or a tab (SPEC.md 10.7 rule 4, card R3.6).
//
// It owns its two buttons in #Tools and one dialog. The page does not change
// its own state: the server sends the change to each open page.
//
// There is no undo. A register needs only one step, because its writer makes
// it again with the next update. A log and a tab ask first. With a touch screen, a
// register asks also: a finger that scrolls can hit the button.
import { element, setText } from './dom.js';

const TIME = 10_000; // ms
const touch = matchMedia('(hover: none)');

// createRemoval is called one time. register(tab, name) removes a register.
// Refer to page.js for the view.
export function createRemoval(tools) {
  const clear = toolButton('eraser', 'remove-log');
  const drop = toolButton('trash', 'remove-tab');
  tools.append(clear.button, drop.button);

  const dialog = document.createElement('wa-dialog');
  const message = element('p', 'remove-message');
  const cancel = dialogButton('Cancel', 'neutral');
  const confirm = dialogButton('Remove', 'danger');
  cancel.dataset.dialog = 'close';
  dialog.append(message, cancel, confirm);
  document.body.append(dialog);

  let tab = null;
  let state = null; // What the user sees.
  let ready = false; // false from invalidate to the next drawing
  let path = null; // What the dialog removes, or null if it only shows a fault.
  let owner = null; // The name of the tab that path is in.

  function ask(label, text, target, tabName = null) {
    path = target;
    owner = tabName;
    dialog.label = label;
    setText(message, text);
    confirm.hidden = path === null;
    confirm.disabled = false;
    setText(cancel, path === null ? 'Close' : 'Cancel');
    dialog.open = true;
  }

  async function remove(target) {
    try {
      const reply = await fetch(target, { method: 'DELETE', signal: AbortSignal.timeout(TIME) });
      if (reply.status === 409) {
        ask('Not removed', 'The tab was removed and made again, or the server started again. Look at the tab before you remove it.', null);
        return false;
      }
      if (!reply.ok) throw new Error(`the server replied with code ${reply.status}`);
      return true;
    } catch (err) {
      ask('Not removed', `It is possibly still there: ${err.message}.`, null);
      return false;
    }
  }

  // The server refuses the removal if the tab is perhaps not the one in this state. The page
  // cannot know that: the event can still be on its way.
  const saw = () => `?run=${encodeURIComponent(state.run)}&seq=${state.seq}`;

  clear.button.addEventListener('click', () => {
    if (!ready) return;
    const lines = tab.log.length;
    ask(`Remove the log of ${tab.name}?`, `This removes ${lines} ${lines === 1 ? 'line' : 'lines'}. You cannot undo it.`, `${address(tab.name)}/log${saw()}`, tab.name);
  });
  drop.button.addEventListener('click', () => {
    if (!ready) return;
    const count = tab.registers.length;
    ask(`Remove tab ${tab.name}?`, `This removes ${count} ${count === 1 ? 'register' : 'registers'} and the log. You cannot undo it. A writer that continues makes the tab again.`, `${address(tab.name)}${saw()}`, tab.name);
  });
  confirm.addEventListener('click', async () => {
    if (path === null) return;
    confirm.disabled = true; // Two clicks are one removal.
    if (await remove(path)) dialog.open = false;
  });

  return {
    register(tabName, name) {
      if (!ready) return;
      const target = `${address(tabName)}/reg/${encodeURIComponent(name)}${saw()}`;
      if (touch.matches) ask(`Remove ${name} from ${tabName}?`, 'You cannot undo it. The next update makes it again.', target, tabName);
      else remove(target);
    },
    // After a tab is removed, or the connection is lost, the same name can be a
    // new thing. Then a question is no longer valid, and the page shows old
    // values. Call this at once: a drawing comes too late. The name is that of the
    // removed tab, or null for all. A removal that is on its way continues, and
    // tells its result.
    invalidate(name) {
      ready = false;
      if (!dialog.open || path === null || confirm.disabled) return;
      if (name !== null && name !== owner) return;
      path = null;
      dialog.open = false;
    },
    update(view) {
      tab = view.tab;
      state = view.state;
      ready = view.live;
      const name = tab?.name ?? '';
      clear.show(tab !== null && view.live && tab.log.length > 0, `Remove the log of ${name}`);
      drop.show(tab !== null && view.live, `Remove tab ${name}`);
    },
  };
}

const address = (tab) => `api/tabs/${encodeURIComponent(tab)}`;

function toolButton(name, className) {
  const button = document.createElement('wa-button');
  button.className = className;
  button.size = 'xs';
  button.appearance = 'plain';
  const icon = document.createElement('wa-icon');
  icon.name = name;
  button.append(icon);
  return {
    button,
    show(enabled, label) {
      button.disabled = !enabled;
      if (icon.label === label) return;
      icon.label = label;
      button.title = label;
    },
  };
}

function dialogButton(text, variant) {
  const button = document.createElement('wa-button');
  button.slot = 'footer';
  button.size = 's';
  button.variant = variant;
  button.textContent = text;
  return button;
}
