// Builds the browser extension into dist/ and packs it for the program.
import { build } from 'esbuild';
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';

const here = import.meta.dirname;
const out = path.join(here, 'dist');
const pkg = (name) => {
  for (const p of createRequire(import.meta.url).resolve.paths(name)) {
    const dir = path.join(p, name);
    if (fs.existsSync(dir)) return fs.realpathSync(dir);
  }
  throw new Error(`${name} is not installed`);
};
const web = path.join(pkg('@adguard/tswebextension'), 'dist');
const rules = path.join(pkg('@adguard/dnr-rulesets'), 'dist/filters/chromium-mv3');
const redirects = path.join(pkg('@adguard/scriptlets'), 'dist');
const FILTERS = [2, 3, 4, 11, 17, 18, 19, 20, 21, 22, 112, 257];

// Chrome guarantees an extension only 30,000 static rules. Everything above
// comes from a pool shared with the other installed extensions, and when that
// is used up it enables none of our lists. So rules that differ only in one
// list of domains become one rule. Nothing is dropped.
const GUARANTEED = 30000;
const DOMAIN = /^\|\|([a-z0-9-]+(?:\.[a-z0-9-]+)+)\^$/;
const read = (id) => JSON.parse(fs.readFileSync(path.join(rules, `declarative/ruleset_${id}/ruleset_${id}.json`), 'utf8'));

// The engine switches off rules named by $badfilter by their ID: these stay as they are.
function cancelledPatterns(sets) {
  const all = new Set();
  for (const set of sets) {
    const text = set.filter((r) => r.metadata).map((r) => r.metadata.chunk ?? '').join('');
    if (!text.startsWith('{')) continue;
    for (const raw of JSON.parse(text).metadata?.badFilterRulesRaw ?? []) all.add(raw.replace(/^@@/, '').replace(/\$[^$]*$/, '').toLowerCase());
  }
  return all;
}

function mergeBy(set, field, take, keep) {
  const groups = new Map();
  const result = [];
  for (const rule of set) {
    const values = rule.metadata || keep.has((rule.condition.urlFilter ?? rule.condition.regexFilter ?? '').toLowerCase()) ? null : take(rule.condition);
    if (!values) { result.push(rule); continue; }
    const { id, condition, ...rest } = rule;
    const { [field]: _, ...others } = condition;
    if (field === 'requestDomains') delete others.urlFilter;
    const key = JSON.stringify([rest, Object.entries(others).sort(([a], [b]) => (a < b ? -1 : 1))]);
    const known = groups.get(key);
    if (known) { values.forEach((v) => known.add(v)); continue; }
    const domains = new Set(values);
    groups.set(key, domains);
    result.push({ id, ...rest, condition: { ...others, get [field]() { return [...domains].sort(); } } });
  }
  return JSON.parse(JSON.stringify(result));
}

function compact(set, keep) {
  const hosts = mergeBy(set, 'requestDomains', (c) => (c.requestDomains || c.excludedRequestDomains ? null : c.urlFilter?.match(DOMAIN)?.slice(1)), keep);
  return mergeBy(hosts, 'initiatorDomains', (c) => (c.initiatorDomains?.length ? c.initiatorDomains : null), keep);
}

fs.rmSync(out, { recursive: true, force: true });
fs.mkdirSync(path.join(out, 'filters/declarative'), { recursive: true });

const manifest = JSON.parse(fs.readFileSync(path.join(here, 'manifest.json'), 'utf8'));
manifest.version = process.env.VERSION || fs.readFileSync(path.join(here, '../version.go'), 'utf8').match(/version = "(.+)"/)[1];
const sets = new Map([0, ...FILTERS].map((id) => [id, read(id)]));
const cancelled = cancelledPatterns(sets.values());
const counts = {};
for (const [id, set] of sets) {
  const file = `filters/declarative/ruleset_${id}/ruleset_${id}.json`;
  fs.mkdirSync(path.dirname(path.join(out, file)));
  const small = compact(set, cancelled);
  counts[id] = small.length;
  console.log(`ruleset_${id}: ${set.length} -> ${small.length}`);
  fs.writeFileSync(path.join(out, file), JSON.stringify(small));
  manifest.declarative_net_request.rule_resources.push({ id: `ruleset_${id}`, enabled: false, path: file });
}
// Lists 4 and 17 are added by background.js only when there is room for them.
const total = Object.entries(counts).reduce((n, [id, k]) => n + (id === '4' || id === '17' ? 0 : k), 0);
console.log(`always on: ${total}`);
if (total > GUARANTEED) throw new Error(`${total} static rules, but Chrome guarantees only ${GUARANTEED}`);
fs.writeFileSync(path.join(out, 'manifest.json'), JSON.stringify(manifest, null, 1));

fs.cpSync(path.join(redirects, 'redirect-files'), path.join(out, 'web-accessible-resources/redirects'), { recursive: true });
fs.copyFileSync(path.join(redirects, 'redirects.yml'), path.join(out, 'web-accessible-resources/redirects.yml'));
for (const f of ['popup.html', 'popup.css', 'popup.js', 'youtube.js']) fs.copyFileSync(path.join(here, 'src', f), path.join(out, f));
fs.cpSync(path.join(here, 'icons'), path.join(out, 'icons'), { recursive: true });
fs.mkdirSync(path.join(out, 'fonts'));
for (const [to, from] of [['ar-400', 'ar-400'], ['ar-600', 'ar-600'], ['la-400', 'la-400'], ['la-600', 'la-600']]) {
  fs.copyFileSync(path.join(here, `../ui/fonts/${from}.woff2`), path.join(out, `fonts/${to}.woff2`));
}

const shared = {
  bundle: true, target: 'chrome121', logLevel: 'error', nodePaths: [path.join(here, 'node_modules')],
  define: { 'process.env.NODE_ENV': '"production"', RULE_COUNTS: JSON.stringify(counts) },
  alias: { 'local-script-rules': path.join(rules, 'local_script_rules.js') },
};
const entry = (file, to, format = 'iife') => build({ ...shared, entryPoints: [file], outfile: path.join(out, to), format });
await Promise.all([
  entry(path.join(here, 'src/background.js'), 'background.js', 'esm'),
  entry(path.join(web, 'content-script.mv3.js'), 'content-script.js'),
  entry(path.join(web, 'assistant-inject.js'), 'assistant-inject.js'),
  entry(path.join(web, 'gpc.mv3.js'), 'gpc.js'),
  entry(path.join(web, 'hide-document-referrer.mv3.js'), 'hide-document-referrer.js'),
]);
console.log('extension built');
