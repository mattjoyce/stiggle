// The text for numbers and times on a widget. No DOM and no clock.

const DIGITS = 10;
const format = (options) => {
  const { format: write } = new Intl.NumberFormat('en-US', options); // en-GB writes a million as "m".
  return (value) => write(value).replace('-', '\u2212'); // A minus is wider than a hyphen.
};
const whole = format({ maximumFractionDigits: 0 });
const decimal = format({ maximumSignificantDigits: DIGITS });
const scientific = format({ notation: 'scientific', maximumFractionDigits: 5 });
const twoDigits = format({ maximumSignificantDigits: 2 });
const oneDecimal = format({ minimumFractionDigits: 1, maximumFractionDigits: 1 });
const compact = format({ notation: 'compact', maximumSignificantDigits: 2 });
const compactLong = format({ notation: 'compact', maximumSignificantDigits: 4 });

// numberText shows a whole number exactly while a number can hold it exactly.
// It shows 10 digits of others: the sum 0.1 + 0.2 is 0.3, and the digits after
// that come from the computer, not from the writer.
export function numberText(value) {
  const size = Math.abs(value);
  if (size < 1e-12) return '0'; // What stays of 0.1 + 0.2 - 0.3.
  if (Number.isSafeInteger(value)) return whole(value);
  if (size < 1e-6 || size >= 1e15) return scientific(value);
  return size >= 10 ** DIGITS ? whole(value) : decimal(value);
}

// countText gives "40 / 200". If the numbers are too long for a cell, it makes
// them shorter: a number without its last digits looks like a different one.
export function countText(value, total) {
  const text = `${numberText(value)} / ${numberText(total)}`;
  return text.length <= 20 ? text : `${shortText(value)} / ${shortText(total)}`;
}

function shortText(value) {
  if (value >= 1e15) return scientific(value);
  return value >= 1e4 ? compactLong(value) : numberText(Number(value.toPrecision(4)));
}

// percentText rounds down: 100% means completed, and 0% not started.
// It gives null if there is nothing to do.
export function percentText(value, total) {
  if (!(total > 0)) return null;
  if (value >= total) return '100%';
  // 0.29 / 1 * 100 is 28.999999999999996.
  const percent = Math.floor(Number(((value / total) * 100).toPrecision(12)));
  if (percent < 1) return value > 0 ? '<1%' : '0%';
  return `${Math.min(percent, 99)}%`;
}

// rateText gives a rate in the first unit in which it is 1 or more. It is
// empty for a rate that is too low to be of use.
export function rateText(perSecond) {
  for (const [unit, seconds] of [['s', 1], ['min', 60], ['h', 3600], ['day', 86_400]]) {
    const rate = perSecond * seconds;
    if (rate >= 10_000) return `${compact(rate)}/${unit}`;
    if (rate >= 9.95) return `${twoDigits(rate)}/${unit}`;
    if (rate >= 1) return `${oneDecimal(rate)}/${unit}`;
  }
  return '';
}

// durationText rounds more for a longer time. An estimate is not exact, and
// text that changes at each update is difficult to read.
export function durationText(seconds) {
  if (seconds < 57.5) return `${Math.max(5, round(seconds, 5))} s`;
  if (seconds < 595) return pair(round(seconds, 10), 60, 'min', 's');
  const minutes = seconds / 60;
  if (minutes < 57.5) return `${Math.round(minutes)} min`;
  if (minutes < 597.5) return pair(round(minutes, 5), 60, 'h', 'min');
  const hours = minutes / 60;
  if (hours < 47.5) return `${Math.round(hours)} h`;
  return `${whole(hours / 24)} days`;
}

const round = (value, step) => Math.round(value / step) * step;

function pair(value, size, large, small) {
  const rest = value % size;
  return `${Math.floor(value / size)} ${large}${rest > 0 ? ` ${rest} ${small}` : ''}`;
}
