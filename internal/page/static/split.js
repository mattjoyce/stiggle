// The division between the panes (SPEC.md 10.2 rule 4, card R3.5).
//
// It owns the attributes of #split (not its two children) and its own button
// in #tools. It does not depend on the state, so it has no update.
//
// This is a placeholder: the direction is lost when the page loads again.

// createSplit is called one time.
export function createSplit(split, tools) {
  const button = document.createElement('wa-button');
  button.size = 'xs';
  button.appearance = 'plain';
  const icon = document.createElement('wa-icon');
  icon.name = 'table-columns';
  icon.label = 'Change the direction of the division';
  button.append(icon);
  button.addEventListener('click', async () => {
    split.orientation = split.orientation === 'vertical' ? 'horizontal' : 'vertical';
    await split.updateComplete;
    // Version 3.16.0 measures itself only when it enters the page. Without
    // this, the divider moves in the wrong direction. The panes lose their
    // scroll position when they leave the page.
    const panes = [...split.children].map((pane) => [pane, pane.scrollTop]);
    split.replaceWith(split);
    for (const [pane, top] of panes) pane.scrollTop = top;
  });
  tools.append(button);
}
