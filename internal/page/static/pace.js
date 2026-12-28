// How fast a progress register moves, and how long the rest takes, from its
// samples (SPEC.md 5.3). No DOM and no clock.
//
// An estimate that is false is worse than none. The rules:
//
//   - Only the samples after the last decrease count. A decrease is a new start.
//   - The rate is the weighted median of the rates between all pairs of
//     samples. The weight of a pair is its time. One jump, for example a job
//     that continues at 5000, or a burst does not change the median much, and
//     one new sample moves it only a little.
//   - There is no rate with less than 3 samples or 5 seconds, or if the pairs
//     do not agree: the quarter point and the three-quarter point must be
//     within a factor of 3. Thus a job that does not move also has no rate.
//   - The rate ends when the writer is silent for longer than 2 times its usual
//     interval, but not before 10 seconds.
//   - There is no estimate for more than 100 times the time of the samples.
//
// The result depends only on the register and the time, so that all open pages
// show the same.
const LEAST_SAMPLES = 3;
const LEAST_TIME = 5; // seconds
const MOST_SPREAD = 3;
const SILENT_LEAST = 10; // seconds
const SILENT_INTERVALS = 2;
const HORIZON = 100;

// pace gives { rate, last, until, span }, or null if the rate is not known:
//
//   rate   units each second, always more than 0
//   last   the time of the newest sample, in ms
//   until  the time when the rate is too old, in ms
//   span   the time of the samples, in seconds
export function pace(samples) {
  const run = lastRun(samples);
  if (run.length < LEAST_SAMPLES) return null;
  const last = run.at(-1).time;
  const span = (last - run[0].time) / 1000;
  if (!(span >= LEAST_TIME)) return null;

  const rates = [];
  for (let i = 0; i < run.length; i++) {
    for (let j = i + 1; j < run.length; j++) {
      const weight = (run[j].time - run[i].time) / 1000;
      if (weight > 0) rates.push({ value: (run[j].value - run[i].value) / weight, weight });
    }
  }
  const [low, rate, high] = points(rates, [0.25, 0.5, 0.75]);
  if (!(low > 0 && high <= low * MOST_SPREAD && Number.isFinite(rate))) return null;

  const gaps = run.slice(1).map(({ time }, i) => (time - run[i].time) / 1000).map((gap) => ({ value: gap, weight: gap }));
  const [usual] = points(gaps, [0.5]);
  return { rate, last, until: last + Math.max(SILENT_LEAST, SILENT_INTERVALS * usual) * 1000, span };
}

// secondsLeft gives the time until value is total, or null if it is not known.
// Between two samples it counts down.
export function secondsLeft({ rate, last, span }, value, total, now) {
  const all = (total - value) / rate;
  const left = all - Math.max(0, now - last) / 1000;
  return left > 0 && all <= HORIZON * span ? left : null;
}

function lastRun(samples) {
  const run = [];
  for (const sample of readSamples(samples)) {
    if (run.length > 0 && sample.value < run.at(-1).value) run.length = 0;
    run.push(sample);
  }
  return run;
}

// readSamples gives { time, value }, with the time in ms, for each sample that
// has a time and a finite value. It leaves out all others.
export function readSamples(samples) {
  if (!Array.isArray(samples)) return [];
  return samples.filter(Array.isArray)
    .map(([text, value]) => ({ time: Date.parse(text), value }))
    .filter(({ time, value }) => Number.isFinite(time) && Number.isFinite(value));
}

// points gives the values at the given parts (0 to 1) of the total weight.
function points(items, parts) {
  items.sort((a, b) => a.value - b.value);
  const all = items.reduce((sum, { weight }) => sum + weight, 0);
  return parts.map((part) => {
    let sum = 0;
    return items.find(({ weight }) => (sum += weight) >= all * part)?.value;
  });
}
