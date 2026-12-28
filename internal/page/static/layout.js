// Each pane is four units wide and four units high. Make the places for each
// size in order: left before right, then top before bottom, and repeat.
function halve(cells, across) {
  return cells.flatMap(({ x, y, width, height }) => across
    ? [{ x, y, width: width / 2, height }, { x: x + width / 2, y, width: width / 2, height }]
    : [{ x, y, width, height: height / 2 }, { x, y: y + height / 2, width, height: height / 2 }]);
}

const wide = halve([{ x: 0, y: 0, width: 4, height: 4 }], true);
const large = halve(wide, false);
const medium = halve(large, true);
const small = halve(medium, false);
const places = new Map(Object.entries({ wide, large, medium, small }));

// layout takes registers in sequence order. It gives an array of panes, each
// with an array of cells. A cell's index refers to the input, and its position
// is relative to its pane. A later register can fill a hole in an earlier pane.
export function layout(registers) {
  return pack(registers, medium, 1) ?? pack(registers, small);
}

function pack(registers, fallback, limit = Infinity) {
  const panes = [];
  for (const [index, { size }] of registers.entries()) {
    const candidates = places.get(size) ?? fallback;
    if (panes.some((pane) => place(pane, candidates, index))) continue;
    if (panes.length === limit) return null;
    const pane = [];
    place(pane, candidates, index);
    panes.push(pane);
  }
  return panes;
}

function place(pane, candidates, index) {
  const free = candidates.find((cell) => !pane.some((other) => overlaps(cell, other)));
  if (!free) return false;
  pane.push({ index, ...free });
  return true;
}

function overlaps(a, b) {
  return a.x < b.x + b.width && b.x < a.x + a.width &&
    a.y < b.y + b.height && b.y < a.y + a.height;
}
