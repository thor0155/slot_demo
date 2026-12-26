// Minimal Chrome DevTools driver for the UI smoke tests: starts headless
// Chrome, loads the client and hands a small `page` API to a flow module.
//   node tests/ui/cdp.mjs <flow.mjs> [url]
// CHROME_PATH overrides the Chrome binary, CLIENT_URL the client URL,
// UI_SHOTS a directory for screenshots.
import { spawn } from 'node:child_process';
import { mkdirSync, mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const flow = process.argv[2];
const url = process.argv[3] ?? process.env.CLIENT_URL ?? 'http://localhost:5173/?uitest=1';
const chromePath = process.env.CHROME_PATH ?? (process.platform === 'win32'
  ? 'C:/Program Files/Google/Chrome/Application/chrome.exe'
  : process.platform === 'darwin' ? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' : 'google-chrome');
const shots = process.env.UI_SHOTS ?? join(tmpdir(), 'slotdemo-ui');
mkdirSync(shots, { recursive: true });

const port = 9300 + Math.floor(Math.random() * 600);
const chrome = spawn(chromePath, [
  '--headless=new', `--remote-debugging-port=${port}`, '--use-angle=swiftshader', '--enable-unsafe-swiftshader',
  '--no-first-run', `--user-data-dir=${mkdtempSync(join(tmpdir(), 'cdp-'))}`, 'about:blank',
], { stdio: 'ignore' });

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
let target;
for (let i = 0; i < 50 && !target; i++) {
  await sleep(200);
  try {
    target = (await (await fetch(`http://127.0.0.1:${port}/json`)).json()).find((t) => t.type === 'page');
  } catch { /* not up yet */ }
}
if (!target) throw new Error(`Chrome did not start (${chromePath})`);

const ws = new WebSocket(target.webSocketDebuggerUrl);
await new Promise((r) => ws.addEventListener('open', r));
let seq = 0;
const pending = new Map();
ws.addEventListener('message', (ev) => {
  const m = JSON.parse(ev.data);
  if (m.id && pending.has(m.id)) {
    const { resolve: ok, reject } = pending.get(m.id);
    pending.delete(m.id);
    m.error ? reject(new Error(m.error.message)) : ok(m.result);
  } else if (m.method === 'Runtime.exceptionThrown') {
    console.log('[page exception]', m.params.exceptionDetails.exception?.description ?? m.params.exceptionDetails.text);
  } else if (m.method === 'Runtime.consoleAPICalled' && ['error', 'warn'].includes(m.params.type)) {
    console.log(`[console.${m.params.type}]`, m.params.args.map((a) => a.value ?? a.description).join(' '));
  }
});
const send = (method, params = {}) => new Promise((ok, reject) => {
  const id = ++seq;
  pending.set(id, { resolve: ok, reject });
  ws.send(JSON.stringify({ id, method, params }));
});

await send('Runtime.enable');
// what the Content Security Policy (docker/18-csp.envsh) refuses, from the
// first script on: the flow fails on any. Cocos falls back from some of what
// it refuses (eval), so the game may still start.
await send('Page.addScriptToEvaluateOnNewDocument', {
  source: "window.__cspRefused = []; document.addEventListener('securitypolicyviolation', (e) => window.__cspRefused.push(`${e.violatedDirective} ${e.blockedURI}`));",
});
await send('Page.enable');
await send('Emulation.setDeviceMetricsOverride', { width: 1280, height: 720, deviceScaleFactor: 1, mobile: false });

const page = {
  async goto(u = url) {
    await send('Page.navigate', { url: u });
    for (let i = 0; i < 100; i++) {
      await sleep(200);
      if (await page.eval('!!(window.slotDemo && window.slotDemo.views.view)').catch(() => false)) return;
    }
    const refused = await page.eval('window.__cspRefused').catch(() => []);
    if (refused.length) throw new Error(`client did not start at ${u}: refused by the Content Security Policy: ${refused.join(', ')}`);
    throw new Error(`client did not start at ${u} (is it built with debug or opened with ?uitest=1?)`);
  },
  async eval(expr) {
    const r = await send('Runtime.evaluate', { expression: expr, awaitPromise: true, returnByValue: true });
    if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text);
    return r.result.value;
  },
  async click(x, y) {
    for (const type of ['mousePressed', 'mouseReleased']) {
      await send('Input.dispatchMouseEvent', { type, x, y, button: 'left', clickCount: 1 });
    }
  },
  async type(text) {
    await send('Input.insertText', { text });
  },
  async shot(name) {
    const { data } = await send('Page.captureScreenshot', { format: 'png' });
    const file = join(shots, `${name}.png`);
    writeFileSync(file, Buffer.from(data, 'base64'));
    console.log('screenshot', file);
  },
  wait: sleep,
  url,
};

let code = 0;
try {
  await (await import(pathToFileURL(resolve(flow)).href)).default(page);
  const refused = await page.eval('window.__cspRefused');
  if (refused.length) throw new Error(`refused by the Content Security Policy: ${refused.join(', ')}`);
  console.log('PASS', flow);
} catch (err) {
  console.log('FAIL', flow, '\n', err?.stack ?? err);
  await page.shot('failure').catch(() => undefined);
  code = 1;
} finally {
  ws.close();
  chrome.kill();
}
process.exit(code);
