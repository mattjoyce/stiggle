// The connection to the server. It keeps one state object up to date.
//
//   const feed = follow(changed);
//
// changed() is called after each change of the feed, thus many times each
// second. The caller decides when to draw. Read these, do not write them:
//
//   feed.state  the newest state. Refer to store.js.
//   feed.live   true while the state follows the server. If it is false, the
//               state is old.
//   feed.since  the time (server clock, ms) when the connection was lost, or
//               null while it is live or before the first failure.
//   feed.now()  the time now on the server clock, in ms (SPEC.md 8.4 rule 6).
//   feed.close()
//
// There is one answer to each problem: a missing event, a stream that ends, a
// server that is silent or starts again. The connection is closed, and a new
// one gets the full state (SPEC.md 8.4 rule 4).
import { EMPTY, apply, load } from './store.js';

const defaults = {
  base: '',
  start: 10_000, // Maximum time to get the state.
  silent: 40_000, // The server sends a comment each 15 seconds.
  retry: 500, // The first wait before a new connection. Then two times longer each time.
  retryMost: 3_000,
  clock: 1_000, // How often we compare our two clocks.
  steady: 10_000, // After a connection of this length, the first wait is 0.
};

export function follow(changed, options = {}) {
  const settings = { ...defaults, ...options };
  const closed = new AbortController();
  // Server clock minus the clock of the page. A person cannot change the clock of
  // the page, but it can stop while the computer sleeps.
  let offset = Date.now() - performance.now();
  const feed = {
    state: EMPTY,
    live: false,
    since: null,
    now: () => performance.now() + offset,
    close: () => closed.abort(),
  };

  async function run() {
    let wait = 0;
    while (!closed.signal.aborted) {
      const began = performance.now();
      const reason = await connect();
      if (closed.signal.aborted) return;
      if (feed.live) console.info(`stiggle: connecting again: ${reason.message}`);
      feed.live = false;
      feed.since ??= feed.now();
      changed();
      const steady = performance.now() - began > settings.steady;
      wait = steady ? 0 : Math.min(wait * 2 || settings.retry, settings.retryMost);
      await new Promise((resolve) => setTimeout(resolve, wait));
    }
  }

  // connect follows the server until something goes wrong, and gives the reason.
  async function connect() {
    const stop = new AbortController();
    const close = () => stop.abort(new Error('the page closed the connection'));
    closed.signal.addEventListener('abort', close);
    const limit = (time, text) => setTimeout(() => stop.abort(new Error(text)), time);
    const start = limit(settings.start, 'the server did not send the state in time');
    let silent;
    const heard = () => {
      clearTimeout(silent);
      silent = limit(settings.silent, 'the server is silent');
    };

    // After a sleep, feed.now() can be too early and the connection can be dead.
    // The clock of the computer then moves apart from the clock of the page. We
    // cannot tell that from a person who changes the clock, and a new connection
    // does no harm then.
    const apart = () => Date.now() - performance.now();
    const first = apart();
    const compare = setInterval(() => {
      if (Math.abs(apart() - first) > 1000) stop.abort(new Error('the computer slept, or its clock was changed'));
    }, settings.clock);

    let state = null;
    const early = []; // Events that arrive before the state.
    const take = (event) => {
      state = apply(state, event);
      if (!state) throw new Error(`an event before ${event.seq} is missing`);
    };
    const publish = () => {
      feed.state = state;
      feed.live = true;
      feed.since = null;
      changed();
    };
    const begin = async (run) => {
      const asked = performance.now();
      const reply = await (await get('api/state', stop.signal)).json();
      stop.signal.throwIfAborted();
      // The server started again between the two requests. The numbers of the
      // events then say nothing about this state.
      // An older server gives neither.
      if ((reply.run ?? null) !== run) throw new Error('the server started again');
      // The server read its clock between the request and the reply.
      offset = Date.parse(reply.server_time) - (asked + performance.now()) / 2;
      state = load(feed.state, reply);
      early.forEach(take);
      clearTimeout(start);
      publish();
    };

    try {
      // The server subscribes us before it sends the headers. A state that we
      // ask for after that, plus the events, has no gap.
      const stream = await get('api/stream', stop.signal);
      heard();
      begin(stream.headers.get('Stiggle-Run')).catch((err) => stop.abort(err));
      for await (const event of events(stream.body, heard)) {
        if (state) {
          take(event);
          publish();
        } else {
          early.push(event);
        }
      }
      return new Error('the server closed the stream');
    } catch (err) {
      return err;
    } finally {
      stop.abort(new Error('the connection ended'));
      clearTimeout(start);
      clearTimeout(silent);
      clearInterval(compare);
      closed.signal.removeEventListener('abort', close);
    }
  }

  async function get(path, signal) {
    const reply = await fetch(settings.base + path, { signal, cache: 'no-store' });
    if (!reply.ok) throw new Error(`${path} gave code ${reply.status}`);
    return reply;
  }

  run();
  return feed;
}

// events gives the events of a stream. EventSource is not suitable: it does
// not show the comments of the server, thus a dead connection looks live.
async function* events(body, heard) {
  const reader = body.pipeThrough(new TextDecoderStream()).getReader();
  let rest = '';
  for (;;) {
    const { done, value } = await reader.read();
    if (done) return;
    heard();
    const messages = (rest + value).split('\n\n');
    rest = messages.pop();
    for (const message of messages) {
      const data = message.split('\n').find((line) => line.startsWith('data: '));
      if (data) yield JSON.parse(data.slice('data: '.length));
    }
  }
}
