import { TsWebExtension } from '@adguard/tswebextension/mv3';
import { FilterList } from '@adguard/tsurlfilter';
import { localScriptRules } from 'local-script-rules';

const APP = 'http://127.0.0.1:47653/ext/hello';
// base, tracking, mobile ads, popups, app banners, other
// annoyances, widgets, Arabic list, uBlock badware
const ALWAYS = [2, 3, 11, 19, 20, 21, 22, 112, 257];
// These two need room beyond the 30,000 rules Chrome guarantees. When other
// extensions leave none, everything else still works.
const URL_TRACKING = 17;
const COOKIES = 18;
const SOCIAL = 4;
const DEFAULTS = { on: true, cookies: true, social: false, privacy: false, fromApp: null, off: [], rules: [] };

TsWebExtension.setLocalScriptRules(localScriptRules);
const engine = new TsWebExtension('/web-accessible-resources');
const engineMessage = engine.getMessageHandler();
let failure = '';

const load = async () => ({ ...DEFAULTS, ...(await chrome.storage.local.get(DEFAULTS)) });

// eslint-disable-next-line no-undef
const COUNTS = RULE_COUNTS; // filled in by build.mjs
const size = (ids) => ids.reduce((n, id) => n + (COUNTS[id] ?? 0), 0);
let crowded = false;

async function filters(s) {
  crowded = false;
  if (!s.on) return [];
  const ids = [...ALWAYS, ...(s.cookies ? [COOKIES] : [])];
  const dnr = chrome.declarativeNetRequest;
  const enabled = (await dnr.getEnabledRulesets()).map((r) => Number(r.replace('ruleset_', '')));
  const room = (await dnr.getAvailableStaticRuleCount()) + size(enabled) - 1; // 1: the engine's own ruleset_0
  for (const id of [...(s.social ? [SOCIAL] : []), URL_TRACKING]) {
    if (size([...ids, id]) <= room) ids.push(id);
    else if (id === SOCIAL) crowded = true;
  }
  return ids;
}

function configuration(s, ids) {
  const list = new FilterList(s.rules.join('\n'));
  return {
    staticFiltersIds: ids,
    customFilters: [],
    allowlist: s.off,
    trustedDomains: [],
    userrules: { content: list.getContent(), conversionData: list.getConversionData() },
    filtersPath: '/filters',
    rulesetsPath: '/filters/declarative',
    declarativeLogEnabled: false,
    logLevel: 'error',
    settings: {
      filteringEnabled: s.on,
      stealthModeEnabled: s.on && s.privacy,
      collectStats: false,
      debugScriptlets: false,
      allowlistInverted: false,
      allowlistEnabled: true,
      assistantUrl: 'assistant-inject.js',
      gpcScriptUrl: 'gpc.js',
      hideDocumentReferrerScriptUrl: 'hide-document-referrer.js',
      stealth: {
        selfDestructFirstPartyCookies: false,
        selfDestructFirstPartyCookiesTime: 0,
        selfDestructThirdPartyCookies: false,
        selfDestructThirdPartyCookiesTime: 0,
        hideReferrer: true,
        hideSearchQueries: true,
        blockChromeClientData: true,
        sendDoNotTrack: true,
        blockWebRTC: false,
      },
    },
  };
}

// Changes are applied one after another; the last one always wins.
let queue = (async () => {
  await engine.initStorage();
  await run((c) => engine.start(c));
})().catch(note);

function note(e) {
  failure = String((e && e.message) || e);
  console.error('naqaa:', e);
}

// The browser's own switches against tracking. Older or newer versions may
// lack one of them.
function browserPrivacy(on) {
  const w = chrome.privacy?.websites ?? {};
  for (const [name, value] of [['thirdPartyCookiesAllowed', false], ['hyperlinkAuditingEnabled', false], ['topicsEnabled', false], ['fledgeEnabled', false], ['adMeasurementEnabled', false]]) {
    try {
      const done = on ? w[name]?.set({ value }) : w[name]?.clear({});
      done?.catch(() => {});
    } catch { /* not in this version */ }
  }
}

async function run(apply) {
  const s = await load();
  browserPrivacy(s.on && s.privacy);
  const r = await apply(configuration(s, await filters(s)));
  const errors = r?.staticFiltersStatus?.errors ?? [];
  failure = errors.length ? String(errors[0].message || errors[0]) : '';
  if (failure) console.error('naqaa: rulesets', errors);
}

const reconfigure = () => (queue = queue.then(() => run((c) => engine.configure(c))).catch(note));

chrome.declarativeNetRequest.setExtensionActionOptions({ displayActionCountAsBadgeText: true });
chrome.action.setBadgeBackgroundColor({ color: '#d9482b' });

engine.onAssistantCreateRule.subscribe(async (rule) => {
  const s = await load();
  if (!s.rules.includes(rule)) await chrome.storage.local.set({ rules: [...s.rules, rule] });
  await reconfigure();
});

const site = (url) => {
  try {
    const u = new URL(url);
    return /^https?:$/.test(u.protocol) ? u.hostname.replace(/^www\./, '') : '';
  } catch {
    return '';
  }
};

const popup = {
  async state({ tab }) {
    const t = await chrome.tabs.get(tab);
    const s = await load();
    const host = site(t.url);
    let blocked = 0;
    try {
      const m = await chrome.declarativeNetRequest.getMatchedRules({ tabId: tab });
      blocked = m.rulesMatchedInfo.length;
    } catch { /* the browser limits how often this may be asked */ }
    return { ...s, host, blocked, siteOff: s.off.includes(host), hidden: s.rules.filter((r) => r.startsWith(host)).length, failure, crowded };
  },
  async set({ key, value }) {
    if (!['on', 'cookies', 'social', 'privacy'].includes(key)) return;
    await chrome.storage.local.set({ [key]: Boolean(value) });
    await reconfigure();
  },
  async site({ host, off }) {
    const s = await load();
    const rest = s.off.filter((h) => h !== host);
    await chrome.storage.local.set({ off: off ? [...rest, host] : rest });
    await reconfigure();
  },
  async pick({ tab }) {
    await engine.openAssistant(tab);
  },
  async unhide({ host }) {
    const s = await load();
    await chrome.storage.local.set({ rules: s.rules.filter((r) => !r.startsWith(host)) });
    await reconfigure();
  },
};

chrome.runtime.onMessage.addListener((msg, sender, reply) => {
  if (msg?.naqaa) {
    if (!sender.url?.startsWith(chrome.runtime.getURL('')) || !popup[msg.naqaa]) return false; // only our own popup
    queue.then(() => popup[msg.naqaa](msg)).then((r) => reply(r ?? {}), (e) => reply({ error: String(e.message || e) }));
    return true;
  }
  queue.then(() => engineMessage(msg, sender)).then(reply, () => reply());
  return true;
});

// Lets the desktop program show that the extension is active.
async function hello() {
  const b = navigator.userAgent.includes('Edg/') ? 'edge' : 'chrome';
  const { privacy } = await load();
  const app = await fetch(`${APP}?v=${chrome.runtime.getManifest().version}&b=${b}&p=${privacy ? 1 : 0}`).then((r) => r.json()).catch(() => null);
  if (typeof app?.privacy !== 'boolean') return;
  // While the address is hidden, calls inside pages must not go around the proxy.
  const calls = chrome.privacy?.network?.webRTCIPHandlingPolicy;
  if (app.hide) calls?.set({ value: 'disable_non_proxied_udp' });
  else calls?.clear({});
  // The switch in the program counts when it is moved; the popup may differ later.
  const { fromApp } = await load();
  if (app.privacy === fromApp) return;
  await chrome.storage.local.set({ fromApp: app.privacy, ...(fromApp === null && !app.privacy ? {} : { privacy: app.privacy }) });
  await reconfigure();
  hello();
}
// Naqaa writes a new version into this folder; the browser only reads it again
// when told to.
async function renew() {
  const now = chrome.runtime.getManifest().version;
  const disk = await fetch(chrome.runtime.getURL('manifest.json'), { cache: 'no-store' }).then((r) => r.json()).catch(() => null);
  if (disk?.version && disk.version !== now) chrome.runtime.reload();
}
chrome.alarms.create('hello', { periodInMinutes: 1 });
chrome.alarms.onAlarm.addListener(() => { hello(); renew(); });
hello();
