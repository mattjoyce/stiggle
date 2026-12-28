// The connection rules, with a real HTTP server that each test controls.
import assert from 'node:assert/strict';
import { once } from 'node:events';
import { createServer } from 'node:http';
import { test } from 'node:test';
import { follow } from '../static/live.js';

const log = (seq) => ({ seq, kind: 'log', tab: 'a', log: { id: seq, text: `line ${seq}` } });
const message = (event) => `event: ${event.kind}\ndata: ${JSON.stringify(event)}\n\n`;
const lines = (...ids) => ids.map((id) => log(id).log);
const reply = (seq, ids, time = Date.now(), run = 'one') => JSON.stringify({
  run, seq, server_time: new Date(time).toISOString(), stale_seconds: 600, tabs: [{ name: 'a', sources: [], registers: [], log: lines(...ids) }],
});

// start gives the feed of a server. each(stream, state, number) is called for
// each connection with functions that give the two replies.
async function start(t, each, options = {}) {
  const streams = [];
  let count = 0;
  const server = createServer((request, response) => {
    if (request.url === '/api/stream') {
      response.writeHead(200, { 'Content-Type': 'text/event-stream', ...(options.old ? {} : { 'Stiggle-Run': 'one' }) });
      response.write(':\n\n');
      streams.push(response);
    } else {
      each(streams.at(-1), (body) => response.end(body), ++count);
    }
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  const base = `http://127.0.0.1:${server.address().port}/`;
  const seen = [];
  const feed = follow(() => seen.push(feed.live), { base, retry: 5, retryMost: 20, ...options });
  t.after(() => {
    feed.close();
    server.closeAllConnections();
    server.close();
  });
  return { feed, seen, count: () => count };
}

async function until(check) {
  for (let i = 0; i < 400; i++) {
    if (check()) return;
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
  assert.fail(`not true in 2 seconds: ${check}`);
}
const ids = (feed) => feed.state.tabs[0]?.log.map((line) => line.id);

test('events that arrive before the state are not lost and not doubled', async (t) => {
  const { feed } = await start(t, (stream, state) => {
    stream.write([1, 2, 3, 4].map((seq) => message(log(seq))).join(''));
    setTimeout(() => state(reply(2, [1, 2])), 30);
  });
  await until(() => feed.live);
  assert.deepEqual(ids(feed), [1, 2, 3, 4]);
});

test('a change of the clock of this computer gives a new connection', async (t) => {
  const real = Date.now;
  t.after(() => { Date.now = real; });
  let answer;
  const { feed, count } = await start(t, (stream, state, number) => {
    answer = () => state(reply(0, [], real()));
    if (number === 1) answer();
  }, { clock: 10 });
  await until(() => feed.live);
  await new Promise((resolve) => setTimeout(resolve, 60));
  assert.equal(count(), 1, 'a correct clock keeps the connection');
  Date.now = () => real() + 3600_000;
  await until(() => count() === 2);
  assert.ok(Math.abs(feed.since - real()) < 1000, 'the time of the loss does not use the incorrect clock');
  answer();
  await until(() => feed.live);
  assert.ok(Math.abs(feed.now() - real()) < 1000);
});

test('a message can arrive in pieces', async (t) => {
  const { feed } = await start(t, (stream, state) => {
    state(reply(0, []));
    const bytes = Buffer.from(message({ seq: 1, kind: 'log', tab: 'a', log: { id: 1, text: 'é\u2028 data: \\n\n' } }));
    const middle = bytes.indexOf(0xc3) + 1; // In the middle of a character.
    setTimeout(() => stream.write(bytes.subarray(0, middle)), 20);
    setTimeout(() => stream.write(bytes.subarray(middle)), 40);
  });
  await until(() => feed.state.seq === 1);
  assert.equal(feed.state.tabs[0].log[0].text, 'é\u2028 data: \\n\n');
});

test('a missing event gets the full state again', async (t) => {
  const { feed, seen } = await start(t, (stream, state, number) => {
    if (number === 1) {
      state(reply(1, [1]));
      setTimeout(() => stream.write(message(log(3))), 20);
    } else {
      state(reply(3, [1, 2, 3]));
    }
  });
  await until(() => feed.state.seq === 3);
  assert.deepEqual(ids(feed), [1, 2, 3]);
  assert.deepEqual(seen, [true, false, true]);
});

test('a missing event before the state arrives also counts', async (t) => {
  const { feed } = await start(t, (stream, state, number) => {
    if (number === 1) {
      stream.write(message(log(1)) + message(log(3)));
      setTimeout(() => state(reply(0, [])), 20);
    } else {
      state(reply(3, [1, 2, 3]));
    }
  });
  await until(() => feed.live);
  assert.deepEqual(ids(feed), [1, 2, 3]);
});

test('after the server starts again, a lower sequence number is correct', async (t) => {
  const { feed } = await start(t, (stream, state, number) => {
    state(number === 1 ? reply(100, [1, 2]) : reply(0, []));
    if (number === 1) setTimeout(() => stream.end(), 20);
    else setTimeout(() => stream.write(message(log(1))), 20);
  });
  await until(() => feed.state.seq === 1);
  assert.deepEqual(ids(feed), [1]);
  assert.equal(feed.live, true);
});

test('the events of an earlier server do not go into the state of the next one', async (t) => {
  const { feed, seen } = await start(t, (stream, state, number) => {
    if (number === 1) {
      stream.write(message(log(1)) + message(log(2)));
      setTimeout(() => state(reply(0, [], Date.now(), 'two')), 20);
    } else {
      state(reply(0, []));
    }
  });
  await until(() => feed.live);
  assert.deepEqual(ids(feed), []);
  assert.deepEqual(seen, [false, true]);
});

test('the page can follow an older server, which has no run', async (t) => {
  const { feed } = await start(t, (stream, state) => state(reply(1, [1], Date.now(), undefined).replace('"run":"one",', '')), { old: true });
  await until(() => feed.live);
  assert.equal('run' in feed.state, false);
});

test('a silent server is not live, and the old state stays', async (t) => {
  const { feed, count } = await start(t, (stream, state, number) => {
    if (number === 1) state(reply(1, [1])); // Later connections get no state.
  }, { silent: 50 });
  await until(() => feed.live);
  await until(() => !feed.live);
  assert.ok(Math.abs(feed.since - Date.now()) < 1000);
  assert.deepEqual(ids(feed), [1]);
  await until(() => count() > 2);
  assert.equal(feed.live, false);
});

test('a state that does not arrive in time ends the connection', async (t) => {
  const { feed } = await start(t, (stream, state, number) => {
    if (number > 1) state(reply(1, [1]));
  }, { start: 50 });
  await until(() => feed.live);
});

test('the time is the time of the server', async (t) => {
  const hour = 3_600_000;
  const { feed } = await start(t, (stream, state) => state(reply(1, [1], Date.now() + hour)));
  await until(() => feed.live);
  assert.ok(Math.abs(feed.now() - Date.now() - hour) < 1000);
});
