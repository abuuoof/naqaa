// Loads the built extension in a real Chromium against a local stand-in for the web.
import { createRequire } from 'node:module';
import http from 'node:http';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
const { chromium } = createRequire(process.env.PLAYWRIGHT_ROOT || '/opt/node-tools/')('playwright');

const ext = path.join(import.meta.dirname, '../extension/dist');
const hits = [];
const server = http.createServer((q, r) => {
  hits.push(q.headers.host + q.url);
  if (q.headers.host.startsWith('news.test')) {
    r.setHeader('content-type', 'text/html; charset=utf-8');
    return r.end(`<!doctype html><title>t</title><h1 id="story">خبر</h1>
      <img src="http://pagead2.googlesyndication.com/pagead/x.png"><script src="http://securepubads.g.doubleclick.net/tag/js/gpt.js"></script>
      <script src="http://www.google-analytics.com/analytics.js"></script><img id="photo" src="http://cdn.news.test/photo.png">
      <ins id="ad1" class="adsbygoogle" data-ad-client="ca-pub-1" style="display:block;height:90px">ad</ins><div id="div-gpt-ad-123" style="height:90px">ad</div><div id="taboola-below" class="trc_rbox_container" style="height:90px">ad</div>
      <p class="promo">إعلان</p>`);
  }
  r.end('x');
}).listen(0);
await new Promise((r) => server.on('listening', r));
const profile = fs.mkdtempSync(path.join(os.tmpdir(), 'naqaa-ext-'));
const ctx = await chromium.launchPersistentContext(profile, {
  channel: 'chromium', headless: true, viewport: { width: 900, height: 600 },
  args: [`--disable-extensions-except=${ext}`, `--load-extension=${ext}`, `--host-resolver-rules=MAP * 127.0.0.1:${server.address().port}`, '--disable-features=HttpsUpgrades,HttpsFirstBalancedModeAutoEnable', '--no-proxy-server'],
});
let failed = 0;
const check = (name, ok, extra = '') => { console.log(`${ok ? 'ok  ' : 'FAIL'} ${name} ${extra}`); failed += !ok; };
const sw = ctx.serviceWorkers()[0] || (await ctx.waitForEvent('serviceworker'));
sw.on('console', (m) => m.type() === 'error' && console.log('  worker:', m.text().slice(0, 300)));
const id = sw.url().split('/')[2];
const start = Date.now();
let on = [];
while (Date.now() - start < 60000 && on.length < 11) {
  on = await sw.evaluate(() => chrome.declarativeNetRequest.getEnabledRulesets());
  await new Promise((r) => setTimeout(r, 500));
}
check('rulesets enabled', on.length >= 11, `${on.length} after ${Date.now() - start} ms`);

const page = await ctx.newPage();
const visible = (s) => page.evaluate((q) => { const e = document.querySelector(q); return !!e && getComputedStyle(e).display !== 'none' && e.offsetHeight > 0; }, s);
const visit = async () => { hits.length = 0; await page.goto('http://news.test/'); await page.waitForTimeout(1200); };
await visit();
const got = (h) => hits.some((x) => x.startsWith(h));
check('story is shown', await visible('#story'));
check('normal image loads', got('cdn.news.test'));
for (const h of ['pagead2.googlesyndication.com', 'securepubads.g.doubleclick.net', 'www.google-analytics.com']) check(`request blocked: ${h}`, !got(h));
for (const s of ['#ad1', '#div-gpt-ad-123', '#taboola-below']) check(`ad box hidden: ${s}`, !(await visible(s)));

const tabId = await sw.evaluate(async () => (await chrome.tabs.query({ url: 'http://news.test/*' }))[0].id);
const pop = await ctx.newPage();
await pop.setViewportSize({ width: 320, height: 560 });
await pop.goto(`chrome-extension://${id}/popup.html?tab=${tabId}`);
await pop.waitForFunction(() => document.getElementById('host').textContent === 'news.test', null, { timeout: 20000 });
await pop.waitForTimeout(300);
check('popup counts blocked requests', Number(await pop.textContent('#count')) >= 3, await pop.textContent('#count'));
check('popup shows no failure', await pop.isHidden('#fail'));
if (process.env.SHOTS) await pop.screenshot({ path: path.join(process.env.SHOTS, 'popup.png') });

await pop.click('#site');
await pop.waitForFunction(() => document.getElementById('site').textContent.includes('شغّل'));
await page.waitForTimeout(1500); // the popup reloads the page
await visit();
check('paused on this site', got('pagead2.googlesyndication.com') && (await visible('#ad1')));
await pop.click('#site');
await pop.waitForFunction(() => document.getElementById('site').textContent.includes('أوقف'));
await page.waitForTimeout(1500);
await visit();
check('active again', !got('pagead2.googlesyndication.com'));

await sw.evaluate(async () => chrome.storage.local.set({ rules: ['news.test##.promo'] }));
await pop.click('label:has(#privacy)'); // any change applies the stored rules
await pop.waitForTimeout(3000);
await visit();
check('own rule hides an element', !(await visible('.promo')) && (await visible('#story')));

const yt = await ctx.newPage();
// youtube.com is HTTPS-only in every browser, so its page is served by interception
await yt.route('https://www.youtube.com/**', (r) => r.fulfill({ contentType: 'text/html', body: `<!doctype html><div class="html5-video-player ad-showing"><video></video><button class="ytp-skip-ad-button" onclick="this.parentNode.classList.remove('ad-showing');document.title='skipped'">skip</button></div>` }));
await yt.goto('https://www.youtube.com/watch');
await yt.waitForFunction(() => document.title === 'skipped', null, { timeout: 5000 }).then(() => check('YouTube skip pressed', true), () => check('YouTube skip pressed', false));
await ctx.close();
server.close();
fs.rmSync(profile, { recursive: true, force: true });
process.exit(failed ? 1 : 0);
