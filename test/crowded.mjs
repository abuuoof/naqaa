// Runs the extension next to another one that has used up Chrome's shared rule
// pool, and compares its decisions with those of the original, unmerged lists.
// usage: node crowded.mjs <extension dir> <hog extension dir or ""> <urls.json> <out.json>
import { createRequire } from 'node:module';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
const { chromium } = createRequire(process.env.PLAYWRIGHT_ROOT || '/opt/node-tools/')('playwright');
const [ext, hog, urls, out] = process.argv.slice(2);
const dirs = [hog, ext].filter(Boolean).join(',');
const ctx = await chromium.launchPersistentContext(fs.mkdtempSync(path.join(os.tmpdir(), 'nq-')), {
  channel: 'chromium', headless: true, args: [`--disable-extensions-except=${dirs}`, `--load-extension=${dirs}`, '--no-proxy-server'],
});
let sw;
const t0 = Date.now();
while (!sw && Date.now() - t0 < 60000) {
  for (const w of ctx.serviceWorkers()) if (w.url().endsWith('/background.js')) sw = w;
  await new Promise((r) => setTimeout(r, 300));
}
sw.on('console', (m) => m.type() === 'error' && console.log('worker:', m.text().slice(0, 200)));
let on = [], same = 0;
while (Date.now() - t0 < 90000 && same < 12) {
  const now = await sw.evaluate(() => chrome.declarativeNetRequest.getEnabledRulesets());
  same = now.length === on.length ? same + 1 : 0; on = now;
  await new Promise((r) => setTimeout(r, 500));
}
console.log('enabled', on.length, on.join(' '), 'free', await sw.evaluate(() => chrome.declarativeNetRequest.getAvailableStaticRuleCount()));
if (urls) {
  const list = JSON.parse(fs.readFileSync(urls));
  const res = await sw.evaluate(async (l) => {
    const r = [];
    for (const q of l) {
      const m = (await chrome.declarativeNetRequest.testMatchOutcome(q)).matchedRules;
      r.push(m.map((x) => [x.rulesetId, x.ruleId]));
    }
    return r;
  }, list);
  fs.writeFileSync(out, JSON.stringify(res));
  console.log('matched', res.filter((x) => x.length).length, 'of', res.length);
}
await ctx.close();
