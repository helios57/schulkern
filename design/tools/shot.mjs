// Look at a design board in the debug Chrome (started with --remote-debugging-port=9222, signed in to claude.ai).
// Usage: node design/tools/shot.mjs <Name | play:Name | canvas> <outBase> [width] [height] [scrolls: "0" | "auto" | "0,700"] [evalJs]
//   <Name>       opens the canvas focused on that board, prints DOM diagnostics as JSON (frame size, horizontal overflow,
//                clipped boxes, targets under 44 px, raw {{…}}, sharp s) and saves <outBase>-<n>.png clipped to the board,
//                one per scroll offset of .sk-main ("auto" pages through a phone board).
//   play:<Name>  the same in play view, where clicks work; evalJs runs in the board first with `doc` (its document) and
//                `click(text, index)` (clicks the button, link or label with that text), e.g. "click('Alle Module')".
//   canvas       saves <outBase>-0.png of the whole canvas (overview, to see overlapping frames).
// The canvas address comes from SK_CANVAS_URL or the default below. The tab is closed afterwards.
import fs from 'node:fs';
const [rawName, outBase, w = '1450', h = '1300', scrolls = '0', evalJs = ''] = process.argv.slice(2);
const play = rawName.startsWith('play:'); const name = rawName.replace('play:', '');
const canvasUrl = process.env.SK_CANVAS_URL || 'https://claude.ai/artifact/GSm4XCAcXxqHWVFanRvW2L';
const url = name === 'canvas' ? canvasUrl : `${canvasUrl}#${play ? 'play' : 'artboard'}-${name}`;
const base = 'http://127.0.0.1:9222';
const tab = await (await fetch(`${base}/json/new?${encodeURIComponent(url)}`, { method: 'PUT' })).json();
const ws = new WebSocket(tab.webSocketDebuggerUrl);
await new Promise((r) => ws.addEventListener('open', r, { once: true }));
let id = 0;
const pending = new Map();
const contexts = [];
ws.addEventListener('message', (e) => {
  const m = JSON.parse(e.data);
  if (m.id && pending.has(m.id)) { pending.get(m.id)(m); pending.delete(m.id); }
  if (m.method === 'Runtime.executionContextCreated') contexts.push({ sessionId: m.sessionId, ...m.params.context });
  if (m.method === 'Target.attachedToTarget') send('Runtime.enable', {}, m.params.sessionId);
});
function send(method, params = {}, sessionId) { return new Promise((res) => { const i = ++id; pending.set(i, res); ws.send(JSON.stringify({ id: i, method, params, sessionId })); }); }
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const ev = async (c, expression) => {
  const r = await send('Runtime.evaluate', { expression, contextId: c.id, returnByValue: true, awaitPromise: true }, c.sessionId);
  if (r.result?.exceptionDetails) return { error: r.result.exceptionDetails.exception?.description || r.result.exceptionDetails.text };
  return r.result?.result?.value;
};
try {
  await send('Emulation.setDeviceMetricsOverride', { width: Number(w), height: Number(h), deviceScaleFactor: 1, mobile: false });
  await send('Target.setAutoAttach', { autoAttach: true, waitForDebuggerOnStart: false, flatten: true });
  await send('Runtime.enable');
  await send('Page.bringToFront');
  await sleep(13000);
  if (name === 'canvas') {
    const shot = await send('Page.captureScreenshot', { format: 'png' });
    fs.writeFileSync(`${outBase}-0.png`, Buffer.from(shot.result.data, 'base64'));
    console.log('saved', `${outBase}-0.png`);
    throw new Error('done');
  }
  // main page: where is the canvas frame
  let outer = null; let canvas = null;
  for (const c of contexts) {
    if (c.name !== '' || !c.auxData?.isDefault) continue;
    const v = await ev(c, `(() => { const f = document.querySelector('iframe'); const r = f ? f.getBoundingClientRect() : null; return { href: location.href, n: document.querySelectorAll('iframe').length, r: r ? { x: r.x, y: r.y, w: r.width, h: r.height } : null }; })()`);
    if (!v || v.error) continue;
    if (v.href.startsWith('https://claude.ai/') && v.r && !c.sessionId) outer = v.r;
    if (v.href.includes('claudeusercontent.com') && v.n > 0) canvas = c;
  }
  if (!canvas) throw new Error('canvas frame not found');
  const pick = `{ const cx = innerWidth / 2, cy = innerHeight / 2; let best = null, bd = 1e9; document.querySelectorAll('iframe').forEach((f) => { const r = f.getBoundingClientRect(); const d = Math.hypot(r.x + r.width / 2 - cx, r.y + r.height / 2 - cy); if (d < bd) { bd = d; best = f; } }); window.__qa = best; }`;
  const diag = `(() => { ${pick} const f = window.__qa; const r = f.getBoundingClientRect(); const doc = f.contentDocument;
    const out = { rect: { x: r.x, y: r.y, w: r.width, h: r.height }, scale: +(r.width / f.offsetWidth).toFixed(3), title: doc.title };
    const fr = doc.querySelector('.sk-frame'); const main = doc.querySelector('.sk-main');
    if (!fr || !main) { out.problem = 'no .sk-frame/.sk-main'; out.text = doc.body.innerText.slice(0, 300); return out; }
    const frr = fr.getBoundingClientRect(); const mr = main.getBoundingClientRect(); const cs = doc.defaultView.getComputedStyle(main);
    out.frame = [Math.round(frr.width), Math.round(frr.height)];
    out.docScroll = [doc.documentElement.scrollWidth, doc.documentElement.clientWidth, doc.documentElement.scrollHeight, doc.documentElement.clientHeight];
    out.main = { sw: main.scrollWidth, cw: main.clientWidth, sh: main.scrollHeight, ch: main.clientHeight };
    let bottom = 0; Array.from(main.children).forEach((ch) => { const b = ch.getBoundingClientRect().bottom; if (b > bottom) bottom = b; });
    out.contentBottom = Math.round(bottom - frr.top + main.scrollTop);
    const lim = mr.left + main.clientWidth - parseFloat(cs.paddingRight) + 1; const liml = mr.left + parseFloat(cs.paddingLeft) - 1;
    const desc = (el) => (el.tagName.toLowerCase() + '.' + String(el.className && el.className.baseVal !== undefined ? el.className.baseVal : el.className).replace(/\\s+/g, '.') + ' "' + (el.innerText || '').replace(/\\s+/g, ' ').slice(0, 40) + '"');
    const over = [], clipped = [], small = [];
    main.querySelectorAll('*').forEach((el) => {
      const b = el.getBoundingClientRect(); if (!b.width && !b.height) return;
      const st = doc.defaultView.getComputedStyle(el);
      if (st.position === 'absolute' && (b.width <= 2 || st.opacity === '0')) return;
      if (b.right > lim || b.left < liml) { if (!over.some((o) => o.el.contains(el))) over.push({ el, d: desc(el) + ' +' + Math.round(Math.max(b.right - lim, liml - b.left)) }); }
      if (el.scrollWidth > el.clientWidth + 1 && st.overflowX !== 'visible' && el.clientWidth > 0) clipped.push(desc(el) + ' sw' + el.scrollWidth + '/cw' + el.clientWidth + ' ' + st.overflowX);
      if ((el.matches('button, a.sk-btn, input:not([type=checkbox]):not([type=radio]):not([type=range]):not([type=color]), select, textarea')) && b.height < 43.5 && st.position !== 'absolute') small.push(desc(el) + ' h' + Math.round(b.height));
    });
    out.overflowX = over.slice(0, 8).map((o) => o.d); out.clipped = clipped.slice(0, 8); out.small = small.slice(0, 8); out.smallCount = small.length;
    const t = doc.body.innerText; out.raw = t.includes('{{'); out.sharp = t.includes('\\u00df');
    return out; })()`;
  if (evalJs) { const pre = await ev(canvas, `(() => { ${pick} const doc = window.__qa.contentDocument; const click = (t, i) => { const b = Array.from(doc.querySelectorAll('button, a, label')).filter((b) => b.innerText.trim() === t)[i || 0]; if (b) b.click(); return !!b; }; ${evalJs} })()`); console.log('pre', JSON.stringify(pre)); await sleep(1200); }
  const d = await ev(canvas, diag);
  console.log(JSON.stringify(d));
  if (!d || d.error || !d.rect) throw new Error('diagnostics failed');
  let offs = [0];
  if (scrolls === 'auto' && d.main) { offs = []; const step = d.main.ch - 60; for (let y = 0; y < d.main.sh - d.main.ch + step - 1; y += step) offs.push(Math.min(y, d.main.sh - d.main.ch)); if (!offs.length) offs = [0]; offs = [...new Set(offs)]; }
  else if (scrolls !== 'auto') offs = scrolls.split(',').map(Number);
  const ox = outer ? outer.x : 0, oy = outer ? outer.y : 0;
  const clip = { x: Math.max(0, ox + d.rect.x - 4), y: Math.max(0, oy + d.rect.y - 4), width: Math.min(Number(w), d.rect.w + 8), height: Math.min(Number(h) - Math.max(0, oy + d.rect.y - 4), d.rect.h + 8), scale: 1 };
  let n = 0;
  for (const y of offs) {
    await send('Page.bringToFront');
    await ev(canvas, `new Promise((res) => { const m = window.__qa.contentDocument.querySelector('.sk-main'); if (m) m.scrollTop = ${y}; const w = window.__qa.contentWindow; let n = 0; const tick = () => { if (++n >= 3) res(1); else w.requestAnimationFrame(tick); }; w.requestAnimationFrame(tick); setTimeout(() => res(0), 1500); })`);
    await sleep(600);
    const shot = await send('Page.captureScreenshot', { format: 'png', clip });
    const file = `${outBase}-${n++}.png`;
    fs.writeFileSync(file, Buffer.from(shot.result.data, 'base64'));
    console.log('saved', file, 'scrollTop', y);
  }
} catch (e) { if (e.message !== 'done') console.log('ERROR', e.message); }
ws.close();
await fetch(`${base}/json/close/${tab.id}`);
