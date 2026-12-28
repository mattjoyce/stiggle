// The points of a trend line, from the samples of a register (SPEC.md 5.3 and
// 10.3). No DOM and no clock.
//
// The oldest time is at the left edge and the newest at the right edge, so that
// an interval is as long as its time. The lowest value is at the bottom and the
// highest at the top: the line shows the shape of the changes, not their size.
import { readSamples } from './pace.js';

// trendPoints gives [x, y] pairs in a box of width by height, with y downwards
// as in SVG. It gives none if there are no samples at 2 different times.
export function trendPoints(samples, width, height) {
  const read = readSamples(samples);
  const [first, last] = range(read.map(({ time }) => time));
  if (!(last > first)) return [];
  const [low, high] = range(read.map(({ value }) => value));
  // The difference of two very large numbers can be too large for a number.
  // Half of it is not.
  const half = high / 2 - low / 2;
  return read.map(({ time, value }) => [
    ((time - first) / (last - first)) * width,
    height - (half > 0 ? (value / 2 - low / 2) / half : 0.5) * height,
  ]);
}

const range = (numbers) => [Math.min(...numbers), Math.max(...numbers)];
