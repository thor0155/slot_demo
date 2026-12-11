// Helpers for UI flows: find widgets by their text through the debug handle
// (window.slotDemo, see App.ts) and click them on the canvas.
export const env = {
  authUrl: process.env.AUTH_URL ?? 'http://localhost:8081',
  gameUrl: process.env.GAME_URL ?? 'http://localhost:8082',
  platformUrl: process.env.PLATFORM_URL ?? 'http://localhost:8087',
  wsUrl: process.env.GAME_WS_URL ?? 'ws://localhost:8083/ws',
  mailpitUrl: process.env.MAILPIT_URL ?? 'http://127.0.0.1:8025',
};

const FIND = `(text) => {
  const views = window.slotDemo.views;
  let hit = null;
  const walk = (n) => {
    if (hit || !n.activeInHierarchy) return;
    const l = n.getComponent('cc.Label');
    const eb = n.getComponent('cc.EditBox');
    if (l && l.string === text && n.parent && n.parent.getComponent('cc.Button')) { hit = n.parent; return; }
    if (eb && eb.placeholder === text) { hit = n; return; }
    n.children.forEach(walk);
  };
  [views.content, views.overlay].forEach(walk);
  if (!hit) return null;
  const r = hit.getComponent('cc.UITransform').getBoundingBoxToWorld();
  const c = document.getElementById('GameCanvas').getBoundingClientRect();
  const sx = c.width / 1280, sy = c.height / 720;
  return { x: c.left + (r.x + r.width / 2) * sx, y: c.top + c.height - (r.y + r.height / 2) * sy };
}`;

export function ui(page) {
  const texts = () => page.eval('window.slotDemo.views.texts()');
  const api = {
    texts,
    /** Clicks the button labelled `text`, or the input with that placeholder. */
    async click(text) {
      const p = await page.eval(`(${FIND})(${JSON.stringify(text)})`);
      if (!p) throw new Error(`no button or input "${text}"; on screen: ${JSON.stringify(await texts())}`);
      await page.click(p.x, p.y);
      await page.wait(250);
    },
    async fill(placeholder, value) {
      await api.click(placeholder);
      await page.wait(150);
      await page.type(value);
      await page.wait(100);
    },
    /** Waits until some label satisfies pred (a string means equality). */
    async see(pred, what = String(pred)) {
      const test = typeof pred === 'string' ? (s) => s === pred : pred;
      for (let i = 0; i < 40; i++) {
        if ((await texts()).some(test)) return;
        await page.wait(200);
      }
      throw new Error(`never saw ${what}; on screen: ${JSON.stringify(await texts())}`);
    },
  };
  return api;
}

export async function mailCode(to) {
  for (let i = 0; i < 40; i++) {
    const list = await (await fetch(`${env.mailpitUrl}/api/v1/search?query=${encodeURIComponent(`to:"${to}"`)}`)).json();
    if (list.messages?.length) {
      const msg = await (await fetch(`${env.mailpitUrl}/api/v1/message/${list.messages[0].ID}`)).json();
      const m = /\b\d{6}\b/.exec(msg.Text ?? '');
      if (m) return m[0];
    }
    await new Promise((r) => setTimeout(r, 300));
  }
  throw new Error(`no verification mail for ${to}`);
}

/** Registers and verifies a fresh player through the API; returns its token pair. */
export async function signUp(email, password, nickname = 'UI Tester') {
  const post = (path, body) => fetch(`${env.authUrl}/api/auth/v1${path}`, {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
  });
  const reg = await post('/register', { email, password, nickname });
  if (!reg.ok) throw new Error(`register: ${reg.status} ${await reg.text()}`);
  const res = await post('/register/verify', { email, password, code: await mailCode(email) });
  if (!res.ok) throw new Error(`verify: ${res.status} ${await res.text()}`);
  return (await res.json()).data;
}

export async function walletBalance(accessToken) {
  const res = await fetch(`${env.platformUrl}/api/platform/v1/wallet`, { headers: { Authorization: `Bearer ${accessToken}` } });
  return (await res.json()).data.balance;
}

/** RFC 6238 code (SHA-1, 6 digits, 30 s) for a base32 secret, at unix seconds `at`. */
export async function totp(secret, at = Date.now() / 1000) {
  const { createHmac } = await import('node:crypto');
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  let bits = '';
  for (const ch of secret.replace(/[\s=]/g, '').toUpperCase()) bits += alphabet.indexOf(ch).toString(2).padStart(5, '0');
  const key = Buffer.from(bits.match(/.{8}/g).map((b) => parseInt(b, 2)));
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(at / 30)));
  const h = createHmac('sha1', key).update(counter).digest();
  const o = h[h.length - 1] & 0xf;
  return String((h.readUInt32BE(o) & 0x7fffffff) % 1_000_000).padStart(6, '0');
}
