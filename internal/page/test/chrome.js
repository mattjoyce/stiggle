// A small driver for Chrome through its DevTools protocol, with no packages.
// The browser has no window, a new profile, and no other host than this computer.
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';

export const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

export async function until(what, check, limit = 5000) {
  for (const end = Date.now() + limit; Date.now() < end; await sleep(20)) if (await check()) return;
  throw new Error(`not true in ${limit} ms: ${what}`);
}

const program = process.env.CHROME ??
  (process.platform === 'darwin' ? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' : 'google-chrome');

export async function launch() {
  const profile = mkdtempSync(path.join(tmpdir(), 'stiggle-chrome-'));
  const chrome = spawn(program, [
    '--headless=new', '--remote-debugging-port=0', `--user-data-dir=${profile}`, '--no-first-run',
    '--no-default-browser-check', '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1', '--no-proxy-server',
    // Chrome can decide that a window is covered. Its page is then hidden, and
    // a hidden page does not draw.
    '--disable-backgrounding-occluded-windows', '--disable-renderer-backgrounding',
    '--disable-background-networking', '--disable-component-update', '--disable-sync', 'about:blank',
  ], { stdio: 'ignore' });
  // A test that crashes or is stopped must not leave a browser that operates.
  process.on('exit', () => chrome.kill());
  for (const signal of ['SIGINT', 'SIGTERM', 'SIGHUP']) process.once(signal, () => process.exit(1));
  let failed;
  chrome.on('error', (err) => { failed = err; });
  let address;
  await until('Chrome starts (set CHROME to its path)', () => {
    if (failed) throw failed;
    try {
      const [port, target] = readFileSync(path.join(profile, 'DevToolsActivePort'), 'utf8').split('\n');
      address = target && `ws://127.0.0.1:${port}${target}`;
    } catch { /* It does not exist yet. */ }
    return address;
  }, 20_000);

  const socket = new WebSocket(address);
  await once(socket, 'open');
  const replies = new Map();
  const listeners = new Set();
  let targets = [];
  let pages = [];
  let last = 0;
  socket.onmessage = ({ data }) => {
    const message = JSON.parse(data);
    if (!message.id) return listeners.forEach((listener) => listener(message));
    const { resolve, reject } = replies.get(message.id);
    replies.delete(message.id);
    if (message.error) reject(new Error(message.error.message));
    else resolve(message.result);
  };
  const send = (method, params = {}, sessionId) => new Promise((resolve, reject) => {
    replies.set(++last, { resolve, reject });
    socket.send(JSON.stringify({ id: last, method, params, sessionId }));
  });

  // open gives a new page. rewrite can change replies: it gets { url, method,
  // body, headers } and gives the parts that are different, or nothing.
  async function open(url, { rewrite, theme = 'dark' } = {}) {
    const { targetId } = await send('Target.createTarget', { url: 'about:blank', newWindow: true });
    const { sessionId } = await send('Target.attachToTarget', { targetId, flatten: true });
    const call = (method, params) => send(method, params, sessionId);
    const page = { requests: [], problems: [], said: [], loads: 0, call };
    listeners.add(async ({ sessionId: from, method, params }) => {
      if (from !== sessionId) return;
      if (method === 'Network.requestWillBeSent') page.requests.push(params.request.url);
      if (method === 'Page.loadEventFired') page.loads++;
      if (method === 'Runtime.exceptionThrown') page.problems.push(`exception: ${params.exceptionDetails.exception?.description}`);
      if (method === 'Runtime.consoleAPICalled') page.said.push(params.args.map((arg) => arg.value ?? arg.description).join(' '));
      if (method === 'Runtime.consoleAPICalled' && ['error', 'warning', 'assert'].includes(params.type)) {
        page.problems.push(`console: ${params.args.map((arg) => arg.value ?? arg.description).join(' ')}`);
      }
      // Policy violations are here too.
      if (method === 'Log.entryAdded') page.problems.push(`${params.entry.level}: ${params.entry.text} ${params.entry.url ?? ''}`);
      if (method === 'Fetch.requestPaused') await intercept(params);
    });
    async function intercept({ requestId, request, responseStatusCode, responseHeaders }) {
      const { body, base64Encoded } = await call('Fetch.getResponseBody', { requestId });
      const text = Buffer.from(body, base64Encoded ? 'base64' : 'utf8').toString();
      const change = rewrite({ url: request.url, method: request.method, body: text, headers: responseHeaders });
      if (!change) return call('Fetch.continueRequest', { requestId });
      return call('Fetch.fulfillRequest', {
        requestId, responseCode: responseStatusCode, responseHeaders: change.headers ?? responseHeaders,
        body: Buffer.from(change.body ?? text).toString('base64'),
      });
    }
    page.evaluate = async (expression) => {
      const { result, exceptionDetails } = await call('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
      if (exceptionDetails) throw new Error(exceptionDetails.exception?.description ?? exceptionDetails.text);
      return result.value;
    };
    page.theme = (value) => call('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-color-scheme', value }] });
    page.screenshot = async () => Buffer.from((await call('Page.captureScreenshot', { format: 'png' })).data, 'base64');
    targets.push(targetId);
    pages.push(page);
    for (const domain of ['Page', 'Network', 'Runtime', 'Log']) await call(`${domain}.enable`);
    if (rewrite) {
      await call('Fetch.enable', { patterns: ['*/api/state', '*/'].map((urlPattern) => ({ urlPattern, requestStage: 'Response' })) });
    }
    await call('Emulation.setDeviceMetricsOverride', { width: 1100, height: 760, deviceScaleFactor: 1, mobile: false });
    await call('Emulation.setFocusEmulationEnabled', { enabled: true });
    await page.theme(theme);
    await call('Page.navigate', { url });
    await until('the page loads', () => page.loads > 0);
    return page;
  }

  // report tells what each open page knows. Use it after a test that failed.
  async function report() {
    for (const page of pages) {
      const shows = await page.evaluate(`[location.href, document.title, document.visibilityState,
        document.getElementById('Connection')?.innerText].join(' | ')`).catch((err) => err.message);
      console.log([`     page: ${shows}`, ...page.said.slice(-5), ...page.requests.slice(-4)].join('\n       '));
    }
  }

  async function closePages() {
    for (const targetId of targets) await send('Target.closeTarget', { targetId });
    targets = [];
    pages = [];
    listeners.clear();
  }

  async function close() {
    const ended = once(chrome, 'exit');
    await send('Browser.close').catch(() => chrome.kill());
    await ended;
    rmSync(profile, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
  }
  return { open, report, closePages, close };
}
