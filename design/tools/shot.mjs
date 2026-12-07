// Usage: node shot.mjs <url> <out.png> [width] [height] [waitMs]
// Opens the URL in a new tab of the debug browser (CDP on 127.0.0.1:9222), screenshots it, closes the tab.
import fs from 'node:fs';
const [url, out, w = '1600', h = '1000', wait = '9000'] = process.argv.slice(2);
const base = 'http://127.0.0.1:9222';
const tab = await (await fetch(`${base}/json/new?${encodeURIComponent(url)}`, { method: 'PUT' })).json();
const ws = new WebSocket(tab.webSocketDebuggerUrl);
await new Promise((r) => ws.addEventListener('open', r, { once: true }));
let id = 0;
const pending = new Map();
ws.addEventListener('message', (e) => {
  const m = JSON.parse(e.data);
  if (m.id && pending.has(m.id)) { pending.get(m.id)(m); pending.delete(m.id); }
});
const send = (method, params = {}) => new Promise((res) => { const i = ++id; pending.set(i, res); ws.send(JSON.stringify({ id: i, method, params })); });
await send('Emulation.setDeviceMetricsOverride', { width: Number(w), height: Number(h), deviceScaleFactor: 1, mobile: false });
await send('Page.enable');
await new Promise((r) => setTimeout(r, Number(wait)));
const info = await send('Runtime.evaluate', { expression: 'document.title + " | " + location.href', returnByValue: true });
console.log(info.result?.result?.value);
const shot = await send('Page.captureScreenshot', { format: 'png' });
fs.writeFileSync(out, Buffer.from(shot.result.data, 'base64'));
ws.close();
await fetch(`${base}/json/close/${tab.id}`);
console.log('saved', out);
