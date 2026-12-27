import { startFlow } from './flow.js';
import { phonesPage } from './phones.js';

// ---- helpers

const main = document.getElementById('main');
const $ = (s, root = document) => root.querySelector(s);
const $$ = (s, root = document) => [...root.querySelectorAll(s)];
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
const n = (v) => Number(v || 0).toLocaleString('en-US');
const ms = (v) => (v < 0 ? '—' : v < 10 ? v.toFixed(1) : Math.round(v));
const native = (name) => (typeof window[name] === 'function' ? window[name] : null);

function toast(text, bad = false) {
  const t = $('#toast');
  t.textContent = text;
  t.className = bad ? 'on bad' : 'on';
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => (t.className = ''), bad ? 6000 : 3000);
}

async function api(path, data) {
  let r;
  try {
    r = await fetch(`/api/${path}`, data === undefined ? {} : { method: 'POST', headers: { 'X-Naqaa': '1' }, body: JSON.stringify(data) });
  } catch {
    throw new Error('الخدمة ما ترد. انتظر لحظات، وإذا طوّلت أغلق نقاء وافتحه من جديد.');
  }
  if (r.status === 423) {
    if (!(await enterPin())) throw new Error('هذا التغيير يحتاج الرقم السري');
    return api(path, data);
  }
  if (r.status === 403) throw new Error('انتهت الجلسة. أغلق نقاء وافتحه من جديد.');
  const v = await r.json();
  if (!r.ok) throw new Error(v.error);
  return v;
}

// A question in the middle of the window. Resolves to false when cancelled.
function ask({ title, text = '', ok, pin = false, check }) {
  const d = $('#ask');
  const [input, error] = [$('input', d), $('.err', d)];
  $('h2', d).textContent = title;
  $('p.soft', d).textContent = text;
  $('.main', d).textContent = ok;
  input.hidden = !pin;
  input.value = error.textContent = '';
  d.showModal();
  if (pin) input.focus();
  return new Promise((resolve) => {
    $('form', d).onsubmit = async (e) => {
      e.preventDefault();
      if (!e.submitter?.value) return d.close();
      try {
        const v = check ? await check(input.value) : true;
        resolve(v);
        d.close();
      } catch (x) {
        error.textContent = x.message;
        input.select();
      }
    };
    d.onclose = () => resolve(false);
  });
}

const enterPin = () => ask({ title: 'الرقم السري', text: 'الإعدادات مقفلة على هذا الجهاز.', ok: 'افتح', pin: true, check: async (pin) => { setState(await api('unlock', { pin })); return true; } });

// Runs an action from a control: disables it meanwhile, and shows what failed.
async function act(el, f, done) {
  if (el) el.disabled = true;
  try {
    const r = await f();
    if (done) toast(done);
    return r;
  } catch (e) {
    toast(e.message || String(e), true);
    return null;
  } finally {
    if (el) el.disabled = false;
  }
}

const sw = (attrs, on, label) => `<span class="sw"><input type="checkbox" ${attrs} ${on ? 'checked' : ''} aria-label="${esc(label)}"><i></i></span>`;

let state = null;
let live = null;
let seq = 0;
let page = null; // { leave(), live(v), state() }
const listName = (id) => {
  if (id === 'user') return 'قاعدتك';
  if (id?.startsWith('service:')) return state.services.find((s) => `service:${s.id}` === id)?.name ?? id;
  return state.lists.find((l) => l.id === id)?.name ?? id;
};

function setState(s) {
  if (!s?.config) return;
  state = s;
  offer();
  $('#ver').textContent = s.version;
  page?.state?.();
}

// The button in the sidebar looks for a new version, or installs the one found.
function offer() {
  const u = state.update;
  const b = $('#new');
  b.classList.toggle('ready', !!u.latest);
  b.textContent = u.latest ? `حدّث إلى ${u.latest}` : 'تحقق من التحديثات';
}

async function upgrade(el, install) {
  toast(install ? 'جاري تنزيل التحديث وفحصه…' : 'جاري التحقق…');
  const s = await act(el, () => api('upgrade', { install }), install ? 'جاري التحديث. نقاء ينغلق ويفتح من جديد لحاله.' : '');
  if (!s) return;
  setState(s);
  if (!install && !s.update.latest) toast(`عندك آخر نسخة، ${s.version}`);
  if (!install && s.update.latest) toast(`لقينا النسخة ${s.update.latest}. اضغط «حدّث» لتركيبها`);
}
$('#new').onclick = (e) => upgrade(e.target, !!state.update.latest);

async function change(el, data, done) {
  const s = await act(el, () => api('config', data), done);
  if (s) setState(s);
  else page?.state?.();
}

async function rule(domain, action, el) {
  const text = { block: `انحجب ${domain}`, allow: `صار ${domain} مسموحًا`, remove: `انحذفت القاعدة` }[action];
  const s = await act(el, () => api('rule', { domain, action }), text);
  if (s) setState(s);
  return !!s;
}

// Starts a measurement and follows it until it ends or the page is left.
async function follow(kind, params, show) {
  await api('job', { kind, params });
  const here = page;
  for (;;) {
    const j = await api(`job?kind=${kind}`);
    if (page !== here) return;
    show(j.data, j.done);
    if (j.done) {
      if (j.error) throw new Error(j.error);
      return;
    }
    await new Promise((r) => setTimeout(r, 200));
  }
}

const tip = $('#tip');
function tooltip(root) {
  const show = (e) => {
    const g = e.target.closest?.('[data-tip]');
    if (!g) return void (tip.hidden = true);
    tip.innerHTML = g.dataset.tip;
    tip.hidden = false;
    const r = g.getBoundingClientRect();
    const t = tip.getBoundingClientRect();
    tip.style.left = `${Math.max(8, Math.min(innerWidth - t.width - 8, r.left + r.width / 2 - t.width / 2))}px`;
    tip.style.top = `${Math.max(8, r.top - t.height - 6)}px`;
  };
  root.addEventListener('mouseover', show);
  root.addEventListener('focusin', show);
  root.addEventListener('mouseleave', () => (tip.hidden = true));
  root.addEventListener('focusout', () => (tip.hidden = true));
}

// ---- pages

const pages = {};

pages.home = () => {
  main.innerHTML = `
    <div id="notices"></div>
    <section class="hero" id="hero">
      <div class="say">
        <h1 id="title"></h1><p id="sub"></p>
        <div class="big num" id="blocked">0</div><div class="cap" id="cap"></div>
        <div class="acts" id="acts"></div>
      </div>
      <div class="flow"><canvas aria-hidden="true"></canvas><span>الإنترنت</span><span>جهازك</span></div>
    </section>
    <section class="card">
      <header><h2>الطلبات</h2><div class="legend"><span><i style="background:var(--stop)"></i>محجوب</span><span><i style="background:var(--pass)"></i>مرّ</span></div>
        <div class="seg" role="group" aria-label="المدة"><button data-days="1">24 ساعة</button><button data-days="7">7 أيام</button><button data-days="30">30 يومًا</button></div></header>
      <div id="chart"></div>
    </section>
    <div class="two">
      <section class="card"><header><h2>أكثر ما انحجب</h2></header><ul class="bars" id="top"></ul></section>
      <section class="card"><header><h2>مين حجبها</h2></header><ul class="bars" id="src"></ul></section>
    </div>`;
  let winAds = false;
  const notices = () => {
    const list = [];
    if (localStorage.seen !== state.version) list.push(['seen', state.version, `هذي النسخة ${state.version} من نقاء`, 'about', 'شوف الجديد']);
    if (!state.extension && localStorage.noExtension !== '1') list.push(['noExtension', '1', 'إضافة المتصفح غير متصلة، وبدونها إعلانات يوتيوب ما تنحجب', 'browser', 'وصّلها']);
    if (winAds && localStorage.noWinAds !== '1') list.push(['noWinAds', '1', 'ويندوز نفسه للحين يعرض إعلانات', 'windows', 'طفّها']);
    $('#notices').innerHTML = list.map(([k, v, t, to, b]) => `<div class="notice"><p>${esc(t)}</p><button class="small" data-go="${to}">${b}</button><button class="small" data-hide="${k}" data-value="${esc(v)}">إخفاء</button></div>`).join('');
  };
  notices();
  native('nativeWinAds')?.().then((l) => { winAds = l.some((a) => !a.off); if ($('#notices')) notices(); }).catch(() => {});
  const flow = startFlow($('canvas', main));
  let days = 1;
  let mode = '';

  const draw = async () => {
    $$('[data-days]').forEach((b) => b.setAttribute('aria-pressed', Number(b.dataset.days) === days));
    const r = await api(`stats?days=${days}`).catch(() => null);
    if (!r || !$('#chart')) return;
    const W = 1000, H = 190, top = 14, bottom = 26, left = 46;
    const peak = Math.max(10, ...r.points.map((p) => p.total));
    const step = 10 ** Math.floor(Math.log10(peak));
    const max = Math.ceil(peak / step) * step;
    const y = (v) => H - bottom - (v / max) * (H - top - bottom);
    const slot = (W - left) / r.points.length;
    const bw = Math.min(24, slot * 0.62);
    const bar = (x, a, b, color, round) => {
      const [t, d] = [y(b), y(a)];
      if (d - t < 0.5) return '';
      const q = round ? Math.min(4, d - t) : 0;
      return `<path fill="var(${color})" d="M${x} ${d}V${t + q}q0 ${-q} ${q} ${-q}h${bw - 2 * q}q${q} 0 ${q} ${q}V${d}z"/>`;
    };
    const every = Math.ceil(r.points.length / 12);
    $('#chart').innerHTML = `<svg class="chart" viewBox="0 0 ${W} ${H}" preserveAspectRatio="none" role="img" aria-label="${n(r.blocked)} محجوب من ${n(r.total)}">
      ${[0, max / 2, max].map((v) => `<line class="grid" x1="${left}" x2="${W}" y1="${y(v)}" y2="${y(v)}"/><text x="${left - 8}" y="${y(v) + 4}" text-anchor="end">${n(v)}</text>`).join('')}
      ${r.points.map((p, i) => {
        const x = left + slot * i + (slot - bw) / 2;
        const passed = p.total - p.blocked;
        const gap = p.blocked && passed ? (max / (H - top - bottom)) * 2 : 0;
        return `<g tabindex="0" data-tip="<b class=ltr>${p.label}</b><br>محجوب ${n(p.blocked)}<br>مرّ ${n(passed)}">${bar(x, 0, p.blocked, '--stop', !passed)}${bar(x, p.blocked + gap, p.total, '--pass', true)}
          ${i % every ? '' : `<text x="${x + bw / 2}" y="${H - 7}" text-anchor="middle">${p.label}</text>`}<rect class="hit" x="${left + slot * i}" y="0" width="${slot}" height="${H - bottom}"/></g>`;
      }).join('')}</svg>`;
    // The drawing follows the width of the card, but its text must not stretch.
    const svg = $('#chart svg');
    svg.setAttribute('preserveAspectRatio', 'xMidYMid meet');
    svg.style.height = 'auto';
    const bars = (rows, name, act) => rows.length
      ? rows.slice(0, 7).map((x) => `<li><span ${act ? 'class="ltr" style="text-align:right"' : ''} title="${esc(name(x.name))}">${esc(name(x.name))}</span><span class="num">${n(x.count)}</span>${act ? `<button class="small" data-allow="${esc(x.name)}">اسمح</button>` : '<span></span>'}<u style="--w:${(100 * x.count) / rows[0].count}%"></u></li>`).join('')
      : '<li class="empty">أول ما ينحجب شي يطلع هنا</li>';
    $('#top').innerHTML = bars(r.top, (x) => x, true);
    $('#src').innerHTML = bars(r.sources, listName, false);
  };

  const acts = {
    on: `<button data-pause="15">أوقف 15 دقيقة</button><button data-pause="60">أوقف ساعة</button><button data-on="false">أطفئ</button>`,
    paused: `<button class="main" data-on="true">كمّل الحجب الآن</button>`,
    off: `<button class="main" data-on="true">شغّل الحماية</button>`,
    error: `<button class="main" data-repair>أصلح المشكلة</button><button data-on="false">أطفئ</button>`,
  };
  const paint = (v) => {
    const s = v.status;
    const pct = v.today.t ? Math.round((100 * v.today.b) / v.today.t) : 0;
    $('#title').textContent = { on: 'جهازك محمي', paused: 'الحجب متوقف مؤقتًا', off: 'الحماية مطفأة', error: 'الحماية تحتاج انتباهك' }[s.mode];
    $('#sub').textContent = s.mode === 'on' ? `${n(state.rules)} قاعدة حجب شغّالة`
      : s.mode === 'paused' ? `يرجع لحاله الساعة ${new Date(s.until).toLocaleTimeString('ar-AE-u-nu-latn', { hour: 'numeric', minute: '2-digit' })}`
      : s.mode === 'off' ? 'الإعلانات والمتتبعات تمر الآن بدون حجب' : s.problem;
    $('#blocked').textContent = n(v.today.b);
    $('#cap').textContent = `طلب إعلاني وتتبّع انحجب اليوم، ${pct}% من ${n(v.today.t)}`;
    $('#hero').classList.toggle('off', s.mode === 'off' || s.mode === 'paused');
    if (mode !== s.mode) {
      mode = s.mode;
      $('#acts').innerHTML = acts[mode];
      flow.set(mode === 'on');
    }
  };
  main.onclick = async (e) => {
    const b = e.target.closest('button');
    if (!b) return;
    if (b.dataset.go) { location.hash = b.dataset.go; return; }
    if (b.dataset.hide) { localStorage[b.dataset.hide] = b.dataset.value; return notices(); }
    if (b.dataset.days) { days = Number(b.dataset.days); return draw(); }
    if (b.dataset.allow) { if (await rule(b.dataset.allow, 'allow', b)) draw(); return; }
    let s = null;
    if (b.dataset.pause) s = await act(b, () => api('pause', { minutes: Number(b.dataset.pause) }));
    else if (b.dataset.on) s = await act(b, () => api('protection', { on: b.dataset.on === 'true' }));
    else if ('repair' in b.dataset) s = await act(b, () => api('repair', {}));
    if (s) { setState(s); poll(); }
  };
  tooltip($('#chart'));
  draw();
  const timer = setInterval(draw, 20000);
  if (live) paint(live);
  return { live: (v) => { paint(v); flow.add(v.events); }, state: () => { notices(); if (live) paint(live); }, leave: () => { clearInterval(timer); flow.stop(); } };
};

pages.log = () => {
  main.innerHTML = `
    <div class="top"><div><h1>السجل المباشر</h1><p>كل عنوان يطلبه جهازك لحظة بلحظة. يبقى في ذاكرة جهازك فقط وينمسح مع إعادة التشغيل.</p></div><button id="clear">امسح السجل</button></div>
    <section class="card">
      <header><input type="text" id="q" placeholder="ابحث عن نطاق" aria-label="ابحث عن نطاق" style="flex:1;max-width:340px">
        <div class="seg" role="group" aria-label="التصفية"><button data-f="all">الكل</button><button data-f="blocked">المحجوب</button><button data-f="ok">اللي مرّ</button></div></header>
      <div class="scroll"><table><thead><tr><th>الوقت</th><th>العنوان</th><th>الحالة</th><th>السبب أو الخادم</th><th>الزمن</th><th></th></tr></thead><tbody id="rows"></tbody></table></div>
      <p class="empty" id="none" hidden></p>
    </section>`;
  let all = [];
  let f = 'all';
  const label = { blocked: ['stop', 'محجوب'], ok: ['', 'مرّ'], cached: ['', 'مرّ من الذاكرة'], error: ['warn', 'ما رد'], local: ['', 'شبكتك'], safe: ['good', 'بحث آمن'] };
  const draw = () => {
    if (!state.config.keepLog) {
      $('#none').hidden = false;
      $('#none').textContent = 'السجل مطفأ. تقدر تشغّله من الإعدادات.';
      return;
    }
    const q = $('#q').value.trim().toLowerCase();
    const rows = [];
    for (let i = all.length - 1; i >= 0 && rows.length < 150; i--) {
      const e = all[i];
      if ((f === 'blocked') !== (e.status === 'blocked') && f !== 'all') continue;
      if (q && !e.host.includes(q)) continue;
      rows.push(e);
    }
    if ($('#rows').contains(document.activeElement) || $('#rows').matches(':hover')) return; // do not move a button away from the pointer
    $('#none').hidden = rows.length > 0;
    $('#none').textContent = all.length ? 'ما فيه نتائج لهذا البحث' : 'افتح أي موقع وتشوف طلباته هنا';
    $('#rows').innerHTML = rows.map((e) => {
      const [cls, text] = label[e.status];
      const stop = e.status === 'blocked';
      return `<tr><td class="num soft">${new Date(e.time).toLocaleTimeString('en-GB')}</td><td class="host" title="${esc(e.host)}">${esc(e.host)}</td><td><span class="tag ${cls}">${text}</span></td>
        <td class="soft">${esc(stop ? listName(e.source) : e.source || '')}${e.rule.startsWith('CNAME') ? ' (متتبع متخفٍ)' : ''}</td><td class="num soft ltr">${ms(e.ms)} ms</td>
        <td><button class="small" data-host="${esc(e.host)}" data-act="${stop ? 'allow' : 'block'}">${stop ? 'اسمح' : 'احجب'}</button></td></tr>`;
    }).join('');
  };
  main.onclick = async (e) => {
    const b = e.target.closest('button');
    if (!b) return;
    if (b.dataset.f) { f = b.dataset.f; mark(); draw(); }
    if (b.dataset.host) { await rule(b.dataset.host, b.dataset.act, b); b.blur(); }
    if (b.id === 'clear' && (await act(b, () => api('clear', {}), 'انمسح السجل'))) { all = []; draw(); }
  };
  const mark = () => $$('[data-f]').forEach((b) => b.setAttribute('aria-pressed', b.dataset.f === f));
  $('#q').oninput = draw;
  mark();
  api('live?since=0&n=3000').then((v) => { all = v.events; if ($('#rows')) draw(); });
  return { live: (v) => { if (v.events.length) { const from = all.at(-1)?.seq ?? 0; all.push(...v.events.filter((e) => e.seq > from)); all = all.slice(-3000); draw(); } } };
};

pages.lists = () => {
  const row = (l) => `<div><div class="grow"><b>${esc(l.name)}</b><span>${esc(l.custom ? l.url : l.note)}</span>
      ${l.error ? `<span class="err">${esc(l.error)}</span>` : ''}<span class="num">${l.on && l.rules ? `${n(l.rules)} قاعدة${l.updated.startsWith('0001') ? '، النسخة المرفقة مع البرنامج' : `، آخر تحديث ${new Date(l.updated).toLocaleString('ar-AE-u-nu-latn', { dateStyle: 'medium', timeStyle: 'short' })}`}` : l.on && !l.error ? 'جاري التنزيل…' : ''}</span></div>
      ${l.custom ? `<button class="small" data-del="${l.id}">احذف</button>` : ''}${sw(`data-list="${l.id}"`, l.on, l.name)}</div>`;
  main.innerHTML = `
    <div class="top"><div><h1>القوائم والقواعد</h1><p>القوائم تتحدث لحالها كل يوم. إذا تعطّل موقع بسبب الحجب، اسمح له من هنا.</p></div><button id="update">حدّث القوائم</button></div>
    <div class="two" style="align-items:start">
      <section class="card"><header><h2>قوائم الحجب</h2></header><div class="rows" id="builtin"></div></section>
      <div>
        <section class="card"><header><h2>هل هذا العنوان محجوب؟</h2></header>
          <form class="line" id="check"><input type="text" class="ltr" placeholder="example.com" aria-label="عنوان للفحص" required><button>افحص</button></form><div class="rows" id="verdict" style="margin-top:14px" hidden></div></section>
        <section class="card"><header><h2>قواعدك</h2></header>
          <form class="line" id="add"><input type="text" class="ltr" placeholder="example.com" aria-label="النطاق" required><button value="block">احجب</button><button value="allow">اسمح</button></form>
          <div class="rows" id="mine" style="margin-top:14px"></div></section>
        <section class="card"><header><h2>أضف قائمة من الإنترنت</h2></header>
          <form class="line" id="custom"><input type="text" class="ltr" placeholder="https://…" aria-label="رابط القائمة" required><button>أضف</button></form>
          <div class="rows" id="extra" style="margin-top:14px"></div></section>
      </div>
    </div>`;
  const draw = () => {
    $('#builtin').innerHTML = state.lists.filter((l) => l.group === 'protect').map(row).join('');
    $('#extra').innerHTML = state.lists.filter((l) => l.custom).map(row).join('') || '<div class="soft">تقبل قوائم AdGuard وuBlock وملفات hosts.</div>';
    const rules = Object.entries(state.config.rules).sort();
    $('#mine').innerHTML = rules.map(([d, block]) => `<div><span class="tag ${block ? 'stop' : 'good'}">${block ? 'محجوب' : 'مسموح'}</span><span class="grow ltr" style="text-align:right">${esc(d)}</span><button class="small" data-rule="${esc(d)}">احذف</button></div>`).join('') || '<div class="soft">ما أضفت شي للحين. القاعدة تشمل النطاق وكل ما تحته.</div>';
    $('#update').disabled = state.updating;
  };
  main.onchange = (e) => e.target.dataset.list && change(e.target, { lists: { [e.target.dataset.list]: e.target.checked } });
  main.onsubmit = async (e) => {
    e.preventDefault();
    const input = $('input', e.target);
    if (e.target.id === 'check') {
      const v = await act(e.submitter, () => api(`check?host=${encodeURIComponent(input.value.trim())}`));
      if (!v) return;
      const why = v.source ? `${v.blocked ? 'حجبته' : 'سمحت به'} ${v.source === 'user' ? 'قاعدتك' : `قائمة «${listName(v.source)}»`}${v.rule && v.rule !== v.host ? `، بسبب ${v.rule}` : ''}` : 'ما هو في أي قائمة';
      $('#verdict').hidden = false;
      $('#verdict').innerHTML = `<div><div class="grow"><b class="ltr" style="display:block;text-align:right">${esc(v.host)}</b><span>${esc(why)}</span></div><span class="tag ${v.blocked ? 'stop' : 'good'}">${v.blocked ? 'محجوب' : 'مفتوح'}</span><button type="button" class="small" data-flip="${esc(v.host)}" data-to="${v.blocked ? 'allow' : 'block'}">${v.blocked ? 'اسمح' : 'احجب'}</button></div>`;
      return;
    }
    if (e.target.id === 'add') { if (await rule(input.value, e.submitter?.value || 'block', e.submitter)) input.value = ''; return; }
    const s = await act(e.submitter, () => api('custom', { url: input.value }), 'انضافت القائمة');
    if (s) { input.value = ''; setState(s); }
  };
  main.onclick = async (e) => {
    const b = e.target.closest('button');
    if (b?.dataset.flip && (await rule(b.dataset.flip, b.dataset.to, b))) $('#check').requestSubmit();
    if (b?.dataset.rule) rule(b.dataset.rule, 'remove', b);
    if (b?.dataset.del) { const s = await act(b, () => api('custom', { remove: b.dataset.del }), 'انحذفت القائمة'); if (s) setState(s); }
    if (b?.id === 'update') { await act(b, () => api('update', {}), 'كل القوائم محدّثة'); refresh(); }
  };
  draw();
  const t = setInterval(refresh, 4000);
  return { state: draw, leave: () => clearInterval(t) };
};

pages.browser = () => {
  const names = { chrome: 'كروم', edge: 'إيدج', brave: 'بريف' };
  let browser = 'chrome';
  let folder = '';
  let step = 0; // 0: not started, 1 to 3, 4: connected
  let since = 0;
  main.innerHTML = `
    <div class="top"><div><h1>كروم والمتصفحات</h1><p>الحجب شغّال في كل المتصفحات من الآن. الإضافة تكمّله: تحجب إعلانات يوتيوب والإعلانات اللي تجي من نفس الموقع، وتشيل الفراغات مكانها.</p></div></div>
    <section class="card rest" id="ext"></section>
    <section class="card" id="wizard"></section>`;
  const copy = (t) => navigator.clipboard.writeText(t);
  const steps = [
    () => ({ title: 'الصق العنوان في المتصفح', text: `انفتح ${names[browser]} وانتسخ العنوان. اضغط على شريط العنوان، ثم <kbd>Ctrl+V</kbd> ثم <kbd>Enter</kbd>.`, next: 'انفتحت صفحة الإضافات', again: 'انسخ العنوان من جديد', copy: `${browser}://extensions` }),
    () => ({ title: 'شغّل «وضع مطوّر البرامج»', text: 'المفتاح فوق في زاوية صفحة الإضافات. خلّه شغّالًا دائمًا، لأن المتصفح يوقف الإضافة بدونه.', next: 'شغّلته' }),
    () => ({ title: 'اضغط «تحميل إضافة غير مضغوطة»', text: 'مكان الإضافة انتسخ. الصقه بـ <kbd>Ctrl+V</kbd> في خانة المجلد تحت، ثم اضغط «اختيار مجلد».', again: 'انسخ المكان من جديد', copy: folder }),
  ];
  const guide = (on) => { document.body.classList.toggle('guide', on); native('nativeGuide')?.(on); };
  const go = async (to) => {
    step = to;
    const c = steps[to - 1]?.().copy;
    if (c) await copy(c);
    draw();
  };
  const draw = () => {
    const x = state.extension;
    if (step && step < 4 && x && new Date(x.seen).getTime() > since) {
      step = 4;
      guide(false);
      localStorage.removeItem('noExtension');
    }
    $('#ext').innerHTML = x ? `<span class="tag good">الإضافة شغّالة في ${names[x.browser] || 'المتصفح'}، النسخة ${esc(x.version)}</span>` : '<span class="tag warn">الإضافة غير متصلة، فإعلانات يوتيوب بتطلع</span>';
    const pick = `<div class="seg" role="group" aria-label="المتصفح">${Object.entries(names).map(([k, v]) => `<button data-b="${k}" aria-pressed="${k === browser}">${v}</button>`).join('')}</div>`;
    if (step === 0) {
      $('#wizard').innerHTML = `<header><h2>${x ? 'ركّبها في متصفح ثاني' : 'ركّب الإضافة'}</h2>${pick}</header><div class="now-step"><p>ثلاث خطوات قصيرة. نقاء ينسخ لك كل شي، ويبقى فوق المتصفح يوريك وش تسوي، ويعرف لحاله إذا خلصت.</p><button class="main" id="start" ${folder ? '' : 'disabled'}>ابدأ</button></div>`;
    } else if (step === 4) {
      $('#wizard').innerHTML = '<div class="now-step"><b>الإضافة اشتغلت</b><p>إذا كان يوتيوب مفتوحًا، حدّث صفحته. وتقدر تثبّت أيقونة نقاء من علامة القطعة بجانب شريط العنوان.</p><button id="again">تمام</button></div>';
    } else if ($('#wizard').dataset.step !== String(step)) {
      const s = steps[step - 1]();
      $('#wizard').innerHTML = `<div class="now-step" aria-live="polite"><div class="dots" role="img" aria-label="الخطوة ${step} من 3">${[1, 2, 3].map((i) => `<i class="${i <= step ? 'on' : ''}"></i>`).join('')}</div><b>${s.title}</b><p>${s.text}</p>${s.copy ? `<code>${esc(s.copy)}</code>` : ''}
        <div class="links">${s.next ? `<button class="main" id="next">${s.next}</button>` : '<span class="tag">ننتظر الإضافة…</span>'}${s.again ? `<button id="copy">${s.again}</button>` : ''}<button id="stop">إلغاء</button></div></div>`;
    }
    $('#wizard').dataset.step = step;
  };
  const prepare = native('nativeExtension');
  if (prepare) prepare().then((p) => { folder = p; if ($('#wizard')) draw(); }).catch((e) => toast(String(e.message || e), true));
  main.onclick = async (e) => {
    const b = e.target.closest('button');
    if (!b) return;
    if (b.dataset.b) { browser = b.dataset.b; draw(); }
    if (b.id === 'start') {
      const ok = await act(b, async () => { await native('nativeBrowser')(browser); return true; });
      if (!ok) return;
      since = Date.now();
      guide(true);
      await go(1);
    }
    if (b.id === 'next') await go(step + 1);
    if (b.id === 'copy') { await copy(steps[step - 1]().copy); toast('انتسخ'); }
    if (b.id === 'stop' || b.id === 'again') { step = 0; guide(false); draw(); }
  };
  draw();
  const t = setInterval(refresh, 2000);
  return { state: draw, leave: () => { clearInterval(t); if (step && step < 4) guide(false); } };
};

pages.privacy = () => {
  main.innerHTML = `<div class="top"><div><h1>الخصوصية وإخفاء IP</h1></div></div>
    <section class="card"><div class="rows" id="hide"></div></section>
    <section class="card"><div class="rows" id="mask"></div></section>
    <section class="card"><div class="rows" id="vpn"></div><input type="file" accept=".conf" multiple hidden></section>
    <section class="card"><div class="rows" id="track"></div></section>
    <section class="card"><header><h2>وش يخفي ووش ما يخفي</h2></header><div class="rows">
      <div><div class="grow"><b>يخفي عن المواقع</b><span>عنوان IP حقك ومدينتك. يطلع لها عنوان ثاني من دولة ثانية.</span></div></div>
      <div><div class="grow"><b>ما يخفي هويتك إذا سجّلت دخولك</b><span>أي موقع تدخل فيه بحسابك يعرفك، حتى لو تغيّر IP.</span></div></div>
      <div><div class="grow"><b>شركة الاتصالات تعرف أنك تستخدم Tor أو VPN</b><span>لكنها ما تشوف المواقع اللي تفتحها منه. القوانين تختلف من بلد لبلد، واستخدامه مسؤوليتك.</span></div></div>
      <div><div class="grow"><b>الألعاب وأغلب البرامج يخفيها VPN فقط</b><span>طرق Tor للمتصفحات، وللبرامج اللي تتبع إعدادات البروكسي في ويندوز.</span></div></div>
      <div><div class="grow"><b>صاحب خادم VPN يشوف عنوانك الحقيقي</b><span>فاختر خدمة تثق فيها. وأول ثواني بعد تشغيل الجهاز تطلع بعنوانك العادي لين يتصل VPN.</span></div></div>
    </div></section>`;
  let mask = null;
  let vpn = null;
  // Drawn every two seconds: untouched when nothing changed, so that a click always lands.
  const put = (id, html) => { const x = $(id); if (x && x.last !== html) { x.innerHTML = html; x.last = html; } };
  const every = (id, now) => `<div><div class="grow"><b>غيّر IP بنفسه</b></div><div class="seg" role="group" aria-label="مدة تغيير IP">${[[5, 'كل 5 دقائق'], [10, 'كل 10'], [30, 'كل 30'], [0, 'لا تغيّره']].map(([m, t]) => `<button data-${id}="${m}" aria-pressed="${m === now}">${t}</button>`).join('')}</div></div>`;
  const place = (x) => `<span class="ltr" style="display:inline;color:inherit">${esc(x.ip)}</span>${x.country ? ` من ${esc(country.of(x.country))}` : ''}`;
  const drawVpn = () => {
    if (!vpn) return;
    const v = vpn;
    const line = v.phase === 'ready' ? ['good', v.ip ? `متصل. جهازك كله يطلع بالعنوان ${place(v)}` : 'متصل. جهازك كله يطلع بعنوان الخادم']
      : v.phase === 'changing' ? ['', 'جاري تغيير IP…']
      : v.phase === 'error' ? ['stop', esc(v.error)]
      : ['warn', 'ما انخفى للحين، جاري الاتصال…'];
    put('#vpn', `<div><div class="grow"><b>VPN للجهاز كامل</b><span>كل البرامج والألعاب والمتصفحات تطلع بعنوان IP ثاني، وحجب الإعلانات يبقى شغّال. أسرع من Tor، ويحتاج ملف WireGuard من خدمة VPN. كل تغيير للعنوان يقطع التنزيلات والمكالمات لحظة.</span></div>${sw(`data-vpn ${v.servers.length ? '' : 'disabled'}`, v.on, 'VPN للجهاز كامل')}</div>
      ${v.on ? `<div aria-live="polite"><div class="grow"><p class="tag ${line[0]}">${line[1]}</p></div>${v.phase === 'ready' && v.servers.length > 1 ? '<button id="vnext">غيّر IP الآن</button>' : ''}</div>` : ''}
      ${v.servers.length > 1 ? every('vm', v.minutes) : ''}
      ${v.servers.map((n, i) => `<div><div class="grow"><b class="ltr" style="display:inline-block">${esc(n)}</b>${v.on && n === v.server && v.phase === 'ready' ? ' <span class="tag good">الحالي</span>' : ''}</div><button class="small" data-drop="${i}">احذفه</button></div>`).join('')}
      <div><div class="grow"><b>${v.servers.length ? 'أضف خوادم ثانية' : 'أضف أول خادم'}</b><span>${v.servers.length === 1 ? 'IP يتغيّر بالتنقل بين الخوادم، فأضف خادمين أو أكثر.' : 'مجانًا من Proton VPN: سوّ حساب مجاني، ومن صفحة التنزيلات نزّل ملف WireGuard لكم خادم مجاني، ثم اخترها هنا. أي خدمة WireGuard ثانية تصلح.'}</span></div><button id="proton">افتح Proton</button><button class="main" id="vadd">اختر الملفات</button></div>`);
  };
  const askVpn = async () => { vpn = await api('vpn'); drawVpn(); };
  const setVpn = (el, data, path = 'vpn') => act(el, async () => { try { vpn = await api(path, data); } finally { if ($('#vpn')) { $('#vpn').last = ''; drawVpn(); } } });
  const country = new Intl.DisplayNames(['ar'], { type: 'region' });
  const drawMask = () => {
    if (!mask || !$('#mask')) return;
    const m = mask;
    const off = state.config.noPrivate;
    const line = !m.on ? ['', '']
      : m.phase === 'ready' ? ['good', m.ip ? `مخفي. تطلع للمواقع بالعنوان ${place(m)}` : 'مخفي. تطلع للمواقع بعنوان من شبكة Tor']
      : m.phase === 'changing' ? ['', 'جاري تغيير IP…']
      : m.phase === 'error' ? ['stop', 'انقطع Tor، ونقاء يحاول يرجّعه. المتصفحات متوقفة لين يرجع، أو أطفئ الإخفاء.']
      : ['warn', m.slow ? 'ما انخفى للحين. الاتصال طوّل، وممكن شبكتك تمنع Tor.' : `ما انخفى للحين، جاري الاتصال… ${m.progress}%`];
    put('#mask', `<div><div class="grow"><b>إخفاء IP لكل المتصفحات</b><span>كروم وإيدج وغيرها تطلع بعنوان IP ثاني عبر Tor، مجانًا وبدون حساب. التصفح والفيديو يصيرون أبطأ، وبعض المواقع والبنوك وتطبيقات متجر ويندوز ما تشتغل معه. أطفئه وقت ما تحتاج السرعة.</span></div>${sw(`data-mask ${off ? 'disabled' : ''}`, m.on, 'إخفاء IP لكل المتصفحات')}</div>
      ${m.on ? `<div aria-live="polite"><div class="grow"><p class="tag ${line[0]}">${line[1]}</p>${state.extension ? '' : '<span>بدون إضافة نقاء، مكالمات الفيديو داخل المتصفح ممكن تكشف عنوانك.</span>'}</div>${m.phase === 'ready' ? '<button id="renew">غيّر IP الآن</button>' : ''}</div>${m.phase === 'starting' ? '' : every('mm', m.minutes)}` : ''}`);
  };
  const askMask = async (action = '') => {
    const f = native('nativeHide');
    if (!f) return;
    mask = await f(action);
    drawMask();
  };
  const draw = () => {
    drawMask();
    const c = state.config;
    const x = state.extension;
    $('#hide').innerHTML = `<div><div class="grow"><b>المتصفح الخاص</b><span>نافذة منفصلة عن حساباتك، تتصل عبر شبكة Tor بعنوان IP ثاني يتغيّر كل 10 دقائق أو بضغطة زر. مجاني وبدون حساب، وأبطأ من التصفح العادي.</span></div>${sw('data-hide', !c.noPrivate, 'المتصفح الخاص')}</div>
      ${c.noPrivate ? '' : '<div><button class="main" id="open">افتح المتصفح الخاص</button></div>'}`;
    const how = !x ? 'يحتاج إضافة المتصفح، وهي غير متصلة الآن.' : c.privacy && !x.privacy ? 'يشتغل في المتصفح خلال دقيقة.' : '';
    $('#track').innerHTML = `<div><div class="grow"><b>منع التتبع في متصفحك العادي</b><span>يمنع كوكيز المواقع الخارجية، ويخفي من أي صفحة جيت وعن وش بحثت، ويوقف إعلانات كروم المبنية على اهتماماتك. ما يغيّر IP، وممكن بعض أزرار تسجيل الدخول ما تشتغل معه.</span>${how ? `<span class="${x ? '' : 'err'}">${how}</span>` : ''}</div>${x ? '' : '<button class="small" id="ext">وصّل الإضافة</button>'}${sw('data-privacy', c.privacy, 'منع التتبع')}</div>`;
  };
  const addFiles = (input) => act(null, async () => {
    const files = [...input.files];
    input.value = '';
    for (const f of files) {
      if (f.size > 65536) throw new Error(`${f.name}: الملف ما هو ملف WireGuard صحيح`);
      try {
        vpn = await api('vpn', { name: f.name, text: await f.text() });
      } catch (x) {
        throw new Error(`${f.name}: ${x.message}`);
      } finally {
        drawVpn();
      }
    }
    toast(files.length > 1 ? 'انضافت الخوادم' : 'انضاف الخادم');
  });
  main.onchange = (e) => {
    const d = e.target.dataset;
    if ('vpn' in d) setVpn(e.target, { on: e.target.checked });
    if (e.target.type === 'file') addFiles(e.target);
    if ('mask' in d) act(e.target, () => askMask(e.target.checked ? 'on' : 'off'));
    if ('hide' in d) change(e.target, { noPrivate: !e.target.checked });
    if ('privacy' in d) change(e.target, { privacy: e.target.checked });
  };
  main.onclick = (e) => {
    if (e.target.id === 'ext') location.hash = 'browser';
    const d = e.target.dataset;
    if (d.vm) setVpn(e.target, { minutes: Number(d.vm) });
    if (d.mm) act(e.target, () => askMask(`minutes:${d.mm}`));
    if (d.drop) setVpn(e.target, { remove: vpn.servers[d.drop] });
    if (e.target.id === 'vnext') setVpn(e.target, {}, 'vpn-next');
    if (e.target.id === 'vadd') $('input[type=file]', main).click();
    if (e.target.id === 'proton') visit('https://account.protonvpn.com/downloads');
    if (e.target.id === 'renew') act(e.target, () => askMask('new'));
    if (e.target.id === 'open') act(e.target, () => native('nativePrivate')(), 'جاري فتح المتصفح الخاص');
  };
  draw();
  askMask().catch((e) => toast(String(e.message || e), true));
  askVpn().catch((e) => toast(String(e.message || e), true));
  const t = setInterval(refresh, 4000);
  const u = setInterval(() => { askMask().catch(() => {}); askVpn().catch(() => {}); }, 2000);
  return { state: draw, leave: () => { clearInterval(t); clearInterval(u); } };
};

let netTab = 'ping';
pages.phones = () => phonesPage({ main, $, $$, esc, n, api, act, ask, sw, toast, visit, state: () => state });

pages.net = () => {
  main.innerHTML = `<div class="top"><div><h1>الاتصال والبنق</h1></div>
    <div class="seg" role="group" aria-label="الأداة">${[['ping', 'البنق'], ['speed', 'السرعة'], ['dns', 'مقارنة DNS'], ['apps', 'البرامج المتصلة'], ['diag', 'فحص وإصلاح']].map(([k, v]) => `<button data-tab="${k}" aria-pressed="${k === netTab}">${v}</button>`).join('')}</div></div><div id="tool"></div>`;
  const tool = $('#tool');
  const tab = netTab; // it has already changed when this page is left
  let leave = null;
  main.onclick = (e) => {
    const t = e.target.closest('[data-tab]')?.dataset.tab;
    if (t && t !== netTab) { netTab = t; route(true); }
  };
  leave = tools[netTab](tool);
  return { leave: () => { leave?.(); if (['ping', 'speed'].includes(tab)) api('job', { kind: tab, stop: true }).catch(() => {}); }, state: () => {} };
};

const tools = {
  ping(root) {
    root.innerHTML = `<section class="card"><header><form class="line" style="flex:1"><input type="text" class="ltr" placeholder="google.com" aria-label="عنوان مخصص"><button>قِس هذا العنوان</button></form><button class="main" id="go">قِس الكل</button></header>
      <div class="scroll"><table><thead><tr><th>الخادم</th><th>البنق</th><th>التذبذب</th><th>الفقد</th><th>آخر القياسات</th><th>التقييم</th></tr></thead><tbody id="rows"></tbody></table></div>
      <p class="soft" style="margin-top:12px">البنق بالمللي ثانية، والأقل أحسن. أقل من 60 ممتاز للألعاب. خوادم المناطق هي مراكز أمازون اللي تستضيف ألعابًا كثيرة، وتعطيك تقديرًا قريبًا مو رقم اللعبة نفسه.</p></section>`;
    const grade = (r) => {
      if (r.error) return ['warn', r.error];
      if (!r.samples.length) return ['', '…'];
      if (r.median < 0) return ['stop', 'ما يرد'];
      if (r.loss >= 5) return ['stop', 'فيه فقد'];
      if (r.median < 60 && r.jitter < 12) return ['good', 'ممتاز'];
      if (r.median < 110) return ['', 'جيد'];
      return ['warn', 'بعيد'];
    };
    const spark = (s) => {
      if (s.length < 2) return '';
      const max = Math.max(...s) * 1.1 || 1;
      const p = s.slice(-40).map((v, i, a) => [4 + (i * 102) / (a.length - 1), v < 0 ? 22 : 23 - (v / max) * 19, v]);
      return `<svg class="spark" viewBox="0 0 110 26" aria-hidden="true"><polyline points="${p.filter((x) => x[2] >= 0).map((x) => `${x[0]},${x[1]}`).join(' ')}"/>${p.filter((x) => x[2] < 0).map((x) => `<circle cx="${x[0]}" cy="${x[1]}" r="2.5"/>`).join('')}</svg>`;
    };
    const show = (d) => {
      let g = '';
      $('#rows').innerHTML = (d || []).map((r) => {
        const [c, t] = grade(r);
        const head = r.group !== g ? `<tr><th colspan="6" style="position:static;padding-top:14px">${esc((g = r.group))}</th></tr>` : '';
        return `${head}<tr><td title="${esc(r.host)}، ${r.method}"><b>${esc(r.name)}</b></td><td class="num"><b>${ms(r.median)}</b></td><td class="num soft">${r.median < 0 ? '—' : ms(r.jitter)}</td><td class="num soft">${Math.round(r.loss)}%</td><td>${spark(r.samples)}</td><td><span class="tag ${c}">${t}</span></td></tr>`;
      }).join('');
    };
    const run = (el, params) => act(el, () => follow('ping', params, show));
    $('#go').onclick = (e) => run(e.currentTarget, {});
    $('form', root).onsubmit = (e) => { e.preventDefault(); const h = $('input', root).value.trim(); if (h) run(e.submitter, { host: h, count: 30 }); };
    run($('#go'), {});
  },

  speed(root) {
    root.innerHTML = `<section class="card"><header><h2>سرعة الإنترنت</h2><button class="main" id="go">ابدأ القياس</button></header>
      <dl class="speed"><div data-p="down"><dt>التنزيل</dt><dd><span id="down">—</span> <small>Mbps</small></dd></div><div data-p="up"><dt>الرفع</dt><dd><span id="up">—</span> <small>Mbps</small></dd></div>
      <div data-p="ping"><dt>البنق والخط فاضي</dt><dd><span id="idle">—</span> <small>ms</small></dd></div><div><dt>البنق والخط مشغول</dt><dd><span id="loaded">—</span> <small>ms</small></dd></div></dl>
      <svg class="area" viewBox="0 0 600 110" preserveAspectRatio="none" aria-hidden="true"><path vector-effect="non-scaling-stroke"/></svg>
      <p class="soft" id="note">القياس عبر خوادم Cloudflare أو Apple، ويستهلك من باقتك بحسب سرعتك: خط 100 ميجابت يستهلك حوالي 200 ميجابايت.</p></section>`;
    const f = (v) => (v <= 0 ? '—' : v < 10 ? v.toFixed(1) : Math.round(v));
    $('#go').onclick = (e) => act(e.currentTarget, () => follow('speed', {}, (d, done) => {
      if (!d) return;
      const s = d.series || [];
      const now = s.at(-1) || 0;
      $('#down').textContent = f(d.phase === 'down' ? now : d.down);
      $('#up').textContent = f(d.phase === 'up' ? now : d.up);
      $('#idle').textContent = f(d.idle);
      $('#loaded').textContent = f(d.loaded);
      $$('[data-p]').forEach((x) => x.classList.toggle('now', x.dataset.p === d.phase && !done));
      const max = Math.max(1, ...s) * 1.1;
      $('.area path').setAttribute('d', s.length > 1 && !done ? s.map((v, i) => `${i ? 'L' : 'M'}${(i * 600) / Math.max(35, s.length - 1)} ${108 - (v / max) * 104}`).join('') : '');
      if (done && d.phase === 'done' && d.loaded > 0) {
        const extra = d.loaded - d.idle;
        $('#note').textContent = extra > 60 ? `البنق يرتفع ${Math.round(extra)} مللي ثانية لما الخط ينشغل. هذا سبب التقطيع في الألعاب والمكالمات وقت التنزيل. فعّل خاصية QoS أو SQM في الراوتر إذا تدعمها.` : 'البنق ثابت حتى والخط مشغول، فالألعاب والمكالمات ما تتأثر بالتنزيل.';
        $('#note').textContent += ` القياس تم عبر خوادم ${d.server}.`;
      }
    }));
  },

  dns(root) {
    root.innerHTML = `<section class="card"><header><div><h2>أسرع خادم DNS لشبكتك</h2><p class="soft">كل ما كان أسرع، بدأت المواقع تفتح أسرع. ما يغيّر سرعة التنزيل نفسها.</p></div><button class="main" id="go">قارن</button></header>
      <div class="scroll"><table><thead><tr><th>الخادم</th><th>العنوان</th><th>مشفّر</th><th>عادي</th><th></th></tr></thead><tbody id="rows"></tbody></table></div></section>`;
    const show = (d, done) => {
      const key = (r) => (r.doh >= 0 ? r.doh : 1e9);
      const rows = [...(d || [])];
      if (done) rows.sort((a, b) => key(a) - key(b));
      const best = done && rows[0] && rows[0].doh >= 0 ? rows[0].id : '';
      $('#rows').innerHTML = rows.map((r) => {
        const used = state.config.upstreams.includes(r.id);
        return `<tr><td><b>${esc(r.name)}</b> ${r.id === best ? '<span class="tag good">الأسرع</span>' : ''}</td><td class="soft"><span class="ltr">${esc(r.server)}</span></td>
          <td class="num">${r.id === 'auto' ? '—' : r.doh >= 0 ? `${ms(r.doh)} ms` : r.done ? 'ما يرد' : '…'}</td><td class="num soft">${r.plain >= 0 ? `${ms(r.plain)} ms` : r.done ? '—' : '…'}</td>
          <td>${r.id === 'auto' ? '' : used ? '<span class="tag">مستخدم الآن</span>' : `<button class="small keep" data-use="${r.id}" ${done && r.doh >= 0 ? '' : 'disabled'}>استخدمه</button>`}</td></tr>`;
      }).join('');
    };
    let last = null;
    const run = () => act($('#go'), () => follow('dns', {}, (d, done) => show((last = d), done)));
    $('#go').onclick = run;
    root.onclick = async (e) => {
      const id = e.target.dataset.use;
      if (!id) return;
      await change(e.target, { upstreams: [id, ...state.config.upstreams.filter((x) => x !== id)].slice(0, 2) }, 'تغيّر الخادم');
      show(last, true);
    };
    run();
  },

  apps(root) {
    root.innerHTML = `<section class="card"><header><div><h2>البرامج المتصلة الآن</h2><p class="soft">مين يستخدم الإنترنت على جهازك وبمين يتصل. تقدر تقطع النت عن أي برنامج.</p></div></header><div class="rows" id="apps"></div></section>`;
    const draw = async () => {
      const d = await api('connections').catch(() => null);
      if (!d || !$('#apps') || $('#apps').matches(':hover')) return;
      $('#apps').innerHTML = d.map((a) => `<div><div class="grow"><b class="ltr">${esc(a.process)}</b><span class="ltr" style="text-align:right">${esc(a.hosts.slice(0, 5).join('، '))}${a.hosts.length > 5 ? ' …' : ''}</span></div>
        <span class="soft num">${a.blocked ? '<span class="tag stop">مقطوع عنه النت</span>' : a.count === 1 ? 'اتصال واحد' : a.count === 2 ? 'اتصالان' : `${a.count} ${a.count <= 10 ? 'اتصالات' : 'اتصالًا'}`}</span>
        ${a.path.includes('\\') && !/\\windows\\/i.test(a.path) ? `<button class="small" data-path="${esc(a.path)}" data-block="${!a.blocked}">${a.blocked ? 'رجّع النت' : 'اقطع النت'}</button>` : ''}</div>`).join('') || '<div class="soft">ما فيه برامج متصلة الآن</div>';
    };
    root.onclick = async (e) => {
      const b = e.target.closest('[data-path]');
      if (!b) return;
      if (await act(b, () => api('app', { path: b.dataset.path, block: b.dataset.block === 'true' }), b.dataset.block === 'true' ? 'انقطع النت عن البرنامج' : 'رجع النت للبرنامج')) b.remove();
    };
    draw();
    const t = setInterval(draw, 3000);
    return () => clearInterval(t);
  },

  diag(root) {
    root.innerHTML = `<section class="card"><header><div><h2>فحص وإصلاح</h2><p class="soft">يفحص كل محطة من جهازك إلى الإنترنت ويقول لك وين المشكلة.</p></div><span style="display:flex;gap:8px"><button id="fix">أصلح الاتصال</button><button class="main" id="go">افحص</button></span></header><div class="rows" id="steps"></div></section>`;
    const word = { ok: ['good', 'سليم'], warn: ['warn', 'انتبه'], fail: ['stop', 'مشكلة'] };
    const run = () => act($('#go'), () => follow('diag', {}, (d) => {
      $('#steps').innerHTML = (d || []).map((s) => `<div><div class="grow"><b>${esc(s.title)}</b><span>${esc(s.detail)}</span></div><span class="tag ${word[s.status][0]}">${word[s.status][1]}</span></div>`).join('');
    }));
    $('#go').onclick = run;
    $('#fix').onclick = async (e) => { const s = await act(e.currentTarget, () => api('repair', {}), 'انمسحت ذاكرة DNS وانضبطت إعدادات الشبكة من جديد'); if (s) { setState(s); run(); } };
    run();
  },
};

pages.test = () => {
  main.innerHTML = `
    <div class="top"><div><h1>اختبار الحجب</h1><p>نطلب عناوين إعلانات وتتبّع معروفة بنفس الطريقة اللي تطلبها برامج جهازك، ونشوف مين قدر يمر.</p></div><button class="main" id="go">اختبر الآن</button></div>
    <section class="card score"><strong class="num" id="pct">—</strong><p id="say" class="soft">الاختبار يقيس الحجب على مستوى الجهاز. إعلانات يوتيوب تختبرها بفتح فيديو بعد تركيب إضافة المتصفح.</p></section>
    <div id="groups"></div>`;
  const run = () => act($('#go'), () => follow('ads', {}, (d, done) => {
    if (!d) return;
    const seen = d.filter((x) => x.done);
    const stopped = seen.filter((x) => x.blocked).length;
    if (seen.length) $('#pct').textContent = `${Math.round((100 * stopped) / seen.length)}%`;
    $('#say').textContent = done ? `انحجب ${stopped} من ${d.length} عنوانًا.${stopped < d.length ? ' العناوين اللي مرّت تقدر تحجبها من هنا بضغطة.' : ''}` : `جاري الاختبار: ${seen.length} من ${d.length}`;
    const groups = Map.groupBy ? Map.groupBy(d, (x) => x.group) : d.reduce((m, x) => m.set(x.group, [...(m.get(x.group) || []), x]), new Map());
    $('#groups').innerHTML = [...groups].map(([g, xs]) => `<section class="card"><header><h2>${esc(g)}</h2><span class="soft num">${xs.filter((x) => x.blocked).length} من ${xs.length}</span></header><ul class="hosts">${xs.map((x) => `<li><span class="ltr">${esc(x.host)}</span>${!x.done ? '<span class="soft">…</span>' : x.blocked ? '<span class="tag good">محجوب</span>' : `<span class="tag warn">مرّ</span><button class="small" data-host="${esc(x.host)}">احجب</button>`}</li>`).join('')}</ul></section>`).join('');
  }));
  main.onclick = async (e) => {
    if (e.target.id === 'go') run();
    if (e.target.dataset.host && (await rule(e.target.dataset.host, 'block', e.target))) e.target.remove();
  };
  run();
  return {};
};

pages.windows = () => {
  main.innerHTML = `<div class="top"><div><h1>إعلانات ويندوز</h1><p>ويندوز نفسه يعرض إعلانات ما يشوفها أي حاجب، لأنها جزء من النظام. طفّها من هنا، وتقدر ترجّعها مثل ما كانت.</p></div><button class="main" id="all" hidden>طفّ الكل</button></div><section class="card"><div class="rows" id="ads"></div></section>`;
  const get = native('nativeWinAds');
  const set = native('nativeWinAdsSet');
  let list = [];
  const draw = () => {
    $('#all').hidden = list.every((a) => a.off);
    $('#ads').innerHTML = list.map((a) => `<div><div class="grow"><b>${esc(a.name)}</b><span>${esc(a.note)}</span></div><span class="tag ${a.off ? 'good' : 'warn'}">${a.off ? 'مطفأة' : 'شغّالة'}</span>${sw(`data-id="${a.id}"`, a.off, `إطفاء ${a.name}`)}</div>`).join('');
  };
  if (!get) $('#ads').innerHTML = '<p class="empty">هذي الصفحة تشتغل من نافذة برنامج نقاء.</p>';
  else get().then((l) => { list = l; if ($('#ads')) draw(); }).catch((e) => toast(String(e), true));
  main.onchange = async (e) => { const l = await act(e.target, () => set(e.target.dataset.id, e.target.checked)); if (l) list = l; draw(); };
  $('#all').onclick = async (e) => {
    for (const a of list.filter((x) => !x.off)) { const l = await act(e.currentTarget, () => set(a.id, true)); if (l) list = l; }
    draw();
    toast('انطفت إعلانات ويندوز. بعضها يختفي بعد إعادة تسجيل الدخول.');
  };
  return {};
};

pages.family = () => {
  main.innerHTML = `<div class="top"><div><h1>العائلة</h1><p>تحكّم في اللي ينفتح على هذا الجهاز، لكل المتصفحات والبرامج.</p></div></div>
    <section class="card"><div class="rows" id="kids"></div></section>
    <section class="card"><header><h2>اقفل خدمة كاملة</h2></header><div class="chips" id="services"></div><div class="rows" id="hours" style="margin-top:18px"></div></section>`;
  const draw = () => {
    $('#kids').innerHTML = `<div><div class="grow"><b>البحث الآمن</b><span>يفرض النتائج الآمنة في جوجل وبينج ويوتيوب، وما ينطفي من المتصفح</span></div>${sw('data-safe', state.config.safeSearch, 'البحث الآمن')}</div>` +
      state.lists.filter((l) => l.group === 'family').map((l) => `<div><div class="grow"><b>${esc(l.name)}</b><span>${esc(l.note)}</span>${l.error ? `<span class="err">${esc(l.error)}</span>` : l.on && !l.rules ? '<span>جاري التنزيل…</span>' : ''}</div>${sw(`data-list="${l.id}"`, l.on, l.name)}</div>`).join('');
    $('#services').innerHTML = state.services.map((s) => `<label>${esc(s.name)}${sw(`data-service="${s.id}"`, state.config.services[s.id], `قفل ${s.name}`)}</label>`).join('');
  };
  const clock = (m) => `${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;
  const drawHours = () => {
    if ($('#hours').contains(document.activeElement)) return; // do not disturb typing
    const h = state.config.hours;
    const [from, to] = h.from === h.to ? [21 * 60, 7 * 60] : [h.from, h.to];
    $('#hours').innerHTML = `<div><div class="grow"><b>اقفلها في وقت محدد فقط</b><span>${h.on ? 'خارج هذا الوقت تفتح الخدمات عادي' : 'الآن الخدمات المختارة مقفلة طول اليوم'}</span></div>
      <label>من <input type="time" id="from" value="${clock(from)}"></label><label>إلى <input type="time" id="to" value="${clock(to)}"></label>${sw('data-hours', h.on, 'قفل في وقت محدد')}</div>`;
  };
  const saveHours = (el) => {
    const [from, to] = ['#from', '#to'].map((s) => { const [a, b] = $(s).value.split(':').map(Number); return a * 60 + b; });
    if (Number.isNaN(from) || Number.isNaN(to) || from === to) return toast('اختر وقتين مختلفين', true);
    return change(el, { hours: { on: $('[data-hours]').checked, from, to } });
  };
  main.onchange = (e) => {
    const d = e.target.dataset;
    const on = e.target.checked;
    if ('hours' in d || e.target.type === 'time') Promise.resolve(saveHours(e.target)).then(() => { e.target.blur(); drawHours(); });
    if ('safe' in d) change(e.target, { safeSearch: on });
    if (d.list) change(e.target, { lists: { [d.list]: on } });
    if (d.service) change(e.target, { services: { [d.service]: on } });
  };
  draw();
  drawHours();
  const t = setInterval(refresh, 4000);
  return { state: () => { draw(); drawHours(); }, leave: () => clearInterval(t) };
};

const when = (t) => new Date(t).toLocaleString('ar-AE-u-nu-latn', { dateStyle: 'medium', timeStyle: 'short' });
const REPO = 'https://github.com/abuuoof/naqaa';
const visit = (u) => (native('nativeOpen') ? native('nativeOpen')(u) : void window.open(u, '_blank', 'noopener'));

// One place that says how the program stands with its version.
const updateState = () => {
  const u = state.update;
  if (u.busy) return ['', 'جاري البحث أو التنزيل…'];
  if (u.latest) return ['warn', `النسخة ${u.latest} ${u.ready ? 'جاهزة للتركيب' : 'متوفرة'}`];
  if (u.error) return ['warn', u.error];
  if (u.checked.startsWith('0001')) return ['', 'ما بحث عن تحديث للحين'];
  return ['good', `عندك آخر نسخة، تأكدنا ${when(u.checked)}`];
};

pages.about = () => {
  main.innerHTML = `<div class="top"><div><h1>حول نقاء</h1></div></div>
    <section class="card about"><img src="logo.svg" alt="" width="72" height="72"><div class="grow"><h2>نقاء <span class="ltr" id="v"></span></h2><p class="soft">حاجب إعلانات وتتبّع لكل برامج جهازك</p><span id="up-state"></span></div><button class="main" id="up"></button></section>
    <section class="card"><header><h2>سجل التحديثات</h2></header><ul class="notes" id="notes"></ul></section>
    <div class="two" style="align-items:start">
      <section class="card"><header><h2>معلومات الدعم</h2><button class="small" id="copy">انسخ</button></header><div class="rows" id="info"></div></section>
      <section class="card"><header><h2>خصوصيتك</h2></header><div class="rows">
        <div><div class="grow"><b>يبقى على جهازك</b><span>السجل والأرقام والقواعد والإعدادات. نقاء ما عنده حسابات ولا خادم يجمع بياناتك.</span></div></div>
        <div><div class="grow"><b>يطلع من جهازك</b><span>أسماء المواقع لخادم DNS اللي اخترته، وتنزيل القوائم والتحديثات من الإنترنت، واختبارات الاتصال لما تفتحها.</span></div></div>
      </div></section>
    </div>
    <section class="card"><header><div><h2>المصدر والمساعدة</h2><p class="soft">نقاء مفتوح المصدر برخصة GPL-3.0. قوائم الحجب من HaGeZi وAdGuard، ومحرك إضافة المتصفح من AdGuard.</p></div></header>
      <div class="links"><button data-link="${REPO}">المشروع على GitHub</button><button data-link="${REPO}/releases">كل النسخ</button><button data-link="${REPO}/issues/new">بلّغ عن مشكلة</button><button data-link="${REPO}/blob/main/LICENSE">الرخصة</button></div>
      <p class="soft" style="margin-top:14px">لحذف البرنامج: إعدادات ويندوز، ثم التطبيقات، ثم نقاء. إعدادات الشبكة الأصلية ترجع لحالها.</p></section>`;
  const info = () => [
    ['نسخة البرنامج', state.version],
    ['إضافة المتصفح', state.extension ? `${state.extension.version} (${state.extension.browser})` : 'غير متصلة'],
    ['حالة الحماية', { on: 'شغّالة', paused: 'متوقفة مؤقتًا', off: 'مطفأة', error: state.status.problem }[state.status.mode]],
    ['قواعد الحجب', n(state.rules)],
    ['خوادم DNS', state.config.upstreams.map((id) => state.providers.find((p) => p.id === id)?.name ?? 'خادم مخصص').join('، ') + (state.config.encrypted ? '، مشفّر' : '')],
  ];
  const draw = () => {
    const [c, t] = updateState();
    $('#v').textContent = state.version;
    $('#up-state').innerHTML = `<span class="tag ${c}">${esc(t)}</span>`;
    $('#up').textContent = state.update.latest ? 'حدّث الآن' : 'ابحث عن تحديث';
    $('#up').disabled = state.update.busy;
    $('#info').innerHTML = info().map(([k, v]) => `<div><span class="grow soft">${k}</span><b>${esc(v)}</b></div>`).join('');
  };
  main.onclick = (e) => {
    const b = e.target.closest('button');
    if (b?.dataset.link) act(b, async () => visit(b.dataset.link));
    if (b?.id === 'up') upgrade(b, !!state.update.latest);
    if (b?.id === 'copy') act(b, () => navigator.clipboard.writeText(info().map((x) => x.join(': ')).join('\n')), 'انتسخت معلومات الدعم');
  };
  localStorage.seen = state.version;
  api('notes').then((l) => {
    if ($('#notes')) $('#notes').innerHTML = l.map((x) => `<li><b>النسخة <span class="ltr">${esc(x.version)}</span></b> <span class="soft num">${esc(x.date)}</span>${x.version === state.version ? ' <span class="tag good">نسختك</span>' : ''}<ul>${x.items.map((i) => `<li>${esc(i)}</li>`).join('')}</ul></li>`).join('');
  }).catch((e) => toast(e.message, true));
  draw();
  return { state: draw };
};

pages.week = () => {
  main.innerHTML = `<div class="top"><div><h1>تقرير الأسبوع</h1><p>آخر 7 أيام على هذا الجهاز.</p></div><button id="copy" disabled>انسخ الملخص</button></div>
    <section class="card"><dl class="facts" id="facts"></dl></section>
    <div class="two"><section class="card"><header><h2>أكثر العناوين المحجوبة</h2></header><ul class="bars" id="top"></ul></section>
    <section class="card"><header><h2>المحجوب كل يوم</h2></header><ul class="bars" id="days"></ul></section></div>`;
  let text = '';
  const bars = (rows, cls) => {
    const max = Math.max(1, ...rows.map((r) => r[1]));
    return rows.map(([k, v]) => `<li><span ${cls}>${esc(k)}</span><span class="num">${n(v)}</span><span></span><u style="--w:${(100 * v) / max}%"></u></li>`).join('') || '<li class="empty">أول ما ينحجب شي يطلع هنا</li>';
  };
  Promise.all([api('stats?days=7'), api('stats?days=7&ago=7')]).then(([now, old]) => {
    if (!$('#facts')) return;
    const pct = now.total ? Math.round((100 * now.blocked) / now.total) : 0;
    const diff = old.blocked ? Math.round((100 * (now.blocked - old.blocked)) / old.blocked) : null;
    const change = diff === null ? 'ما فيه أسبوع سابق للمقارنة' : diff === 0 ? 'مثل الأسبوع اللي قبله' : `${diff > 0 ? 'أكثر' : 'أقل'} من الأسبوع اللي قبله بنسبة ${Math.abs(diff)}%`;
        const peak = now.points.reduce((a, b) => (b.blocked > a.blocked ? b : a), now.points[0]);
    $('#facts').innerHTML = `<div><dt>انحجب</dt><dd>${n(now.blocked)}</dd><small>${change}</small></div>
      <div><dt>من كل الطلبات</dt><dd>${pct}%</dd><small>${n(now.total)} طلب</small></div>
      <div><dt>أكثر يوم</dt><dd>${peak.blocked ? `<span class="ltr">${esc(peak.label)}</span>` : '—'}</dd><small>${peak.blocked ? `${n(peak.blocked)} محجوب` : ''}</small></div>`;
    $('#top').innerHTML = bars(now.top.slice(0, 8).map((x) => [x.name, x.count]), 'class="ltr" style="text-align:right"');
    $('#days').innerHTML = bars(now.points.map((p) => [p.label, p.blocked]), 'class="num"');
    text = `تقرير نقاء لآخر 7 أيام: انحجب ${n(now.blocked)} طلب من ${n(now.total)} (${pct}%). ${change}.`;
    $('#copy').disabled = false;
  }).catch((e) => toast(e.message, true));
  $('#copy').onclick = (e) => act(e.currentTarget, () => navigator.clipboard.writeText(text), 'انتسخ الملخص');
  return {};
};

const updateText = () => {
  const u = state.update;
  if (u.latest) return u.ready ? `النسخة ${u.latest} جاهزة، وتتركّب لحالها بعد ما تغلق هذي النافذة` : `النسخة ${u.latest} متوفرة`;
  return `نسختك ${state.version}. النسخ الجديدة تجي من GitHub، ونقاء يتأكد من سلامة الملف قبل ما يركّبه`;
};

pages.settings = () => {
  main.innerHTML = `<div class="top"><div><h1>الإعدادات</h1></div></div>
    <section class="card"><header><div><h2>خوادم DNS</h2><p class="soft">اختر واحدًا إلى ثلاثة. نقاء يستخدم الأسرع، وينتقل للثاني إذا تعطّل.</p></div></header>
      <div class="pick" id="ups"></div>
      <form class="line" id="own" style="margin-top:14px"><input type="text" class="ltr" placeholder="https://dns.example/dns-query" aria-label="خادم مخصص"><button>استخدم خادمي</button></form></section>
    <section class="card"><div class="rows" id="opts"></div></section>
    <section class="card"><div class="rows">
      <div id="pin"></div>
      <div><div class="grow"><b>رجّع الإعدادات الأصلية</b><span>قوائمك وقواعدك وخوادم DNS ترجع مثل أول تثبيت. الأرقام والرقم السري يبقون</span></div><button id="reset">رجّعها</button></div>
      <div><div class="grow"><b>انقل إعداداتك</b><span>احفظ قواعدك واختياراتك في ملف، أو رجّعها على جهاز ثاني</span></div><button id="save">احفظ</button><button id="load">استرجع</button><input type="file" accept=".json" hidden></div>
    </div></section>`;
  const draw = () => {
    const c = state.config;
    $('#ups').innerHTML = [...state.providers, ...(c.customDns ? [{ id: 'custom', name: 'خادمك', note: c.customDns }] : [])].map((p) => {
      const lat = state.latency[p.id === 'custom' ? 'DNS مخصص' : p.name];
      return `<label><input type="checkbox" data-up="${p.id}" ${c.upstreams.includes(p.id) ? 'checked' : ''}><b>${esc(p.name)}</b><small class="soft num ltr">${lat > 0 ? `${ms(lat)} ms` : lat < 0 ? 'ما يرد' : ''}</small><span>${esc(p.note)}</span></label>`;
    }).join('');
    $('#pin').innerHTML = `<div class="grow"><b>الرقم السري</b><span>${state.pin ? 'أي تغيير أو إيقاف للحماية يطلب الرقم' : 'امنع غيرك من إيقاف الحماية أو تغيير الإعدادات'}</span></div>${state.pin ? `${state.locked ? '' : '<button id="lock">اقفل الآن</button>'}<button id="setpin">غيّره</button><button id="nopin">ألغه</button>` : '<button id="setpin">أضف رقمًا</button>'}`;
    $('#opts').innerHTML = `
      <div><div class="grow"><b>تشفير طلبات DNS</b><span>شركة الاتصالات ما تشوف قائمة المواقع اللي تطلبها من DNS</span></div>${sw('data-k="encrypted"', c.encrypted, 'تشفير طلبات DNS')}</div>
      <div><div class="grow"><b>السجل وأسماء المواقع</b><span>إذا طفّيته تبقى الأرقام فقط</span></div>${sw('data-k="keepLog"', c.keepLog, 'السجل')}</div>
      <div><div class="grow"><b>التحديث التلقائي</b><span>${esc(updateText())}</span>${state.update.error ? `<span class="err">${esc(state.update.error)}</span>` : ''}</div><button id="up" ${state.update.busy ? 'disabled' : ''}>${state.update.latest ? 'حدّث الآن' : 'ابحث عن تحديث'}</button>${sw('data-auto', !c.manualUpdate, 'التحديث التلقائي')}</div>
      <div><div class="grow"><b>المظهر</b></div><div class="seg" role="group" aria-label="المظهر">${[['auto', 'مثل ويندوز'], ['light', 'فاتح'], ['dark', 'داكن']].map(([k, v]) => `<button data-theme-set="${k}" aria-pressed="${(localStorage.theme || 'auto') === k}">${v}</button>`).join('')}</div></div>`;
  };
  main.onchange = async (e) => {
    const d = e.target.dataset;
    if ('auto' in d) change(e.target, { manualUpdate: !e.target.checked });
    if (d.k) change(e.target, { [d.k]: e.target.checked });
    if (d.up) {
      const picked = e.target.checked ? [...state.config.upstreams, d.up] : state.config.upstreams.filter((x) => x !== d.up);
      if (picked.length > 3) { toast('الحد الأعلى ثلاثة خوادم', true); return draw(); }
      if (!picked.length) { toast('لازم يبقى خادم واحد على الأقل', true); return draw(); }
      change(e.target, { upstreams: picked });
    }
    if (e.target.type === 'file' && e.target.files[0]) {
      const text = await e.target.files[0].text();
      const s = await act(null, () => { let v; try { v = JSON.parse(text); } catch { throw new Error('الملف ما هو ملف إعدادات نقاء'); } return api('import', v); }, 'رجعت إعداداتك');
      if (s) setState(s);
      e.target.value = '';
    }
  };
  main.onsubmit = (e) => { e.preventDefault(); const v = $('#own input').value.trim(); if (v) change(e.submitter, { customDns: v, upstreams: ['custom', ...state.config.upstreams.filter((x) => x !== 'custom')].slice(0, 2) }, 'صار خادمك هو الأول'); };
  main.onclick = async (e) => {
    const b = e.target.closest('button');
    if (b?.dataset.themeSet) { localStorage.theme = b.dataset.themeSet; theme(); draw(); }
    if (b?.id === 'up') upgrade(b, !!state.update.latest);
    if (b?.id === 'lock') setState((await act(b, () => api('lock', {}), 'انقفلت الإعدادات')) || state);
    if (b?.id === 'setpin' || b?.id === 'nopin') {
      if (state.locked && !(await enterPin())) return;
      if (b.id === 'nopin') return setState((await act(b, () => api('pin', { pin: '' }), 'انلغى الرقم السري')) || state);
      if (await ask({ title: 'رقم سري جديد', text: 'من 4 إلى 8 أرقام. إذا نسيته، لازم تحذف نقاء وتثبّته من جديد.', ok: 'احفظ', pin: true, check: async (pin) => { if (!pin) throw new Error('اكتب الرقم'); setState(await api('pin', { pin })); return true; } })) toast('انحفظ الرقم السري');
    }
    if (b?.id === 'reset' && (await ask({ title: 'ترجّع الإعدادات الأصلية؟', text: 'قواعدك وقوائمك المضافة تنحذف.', ok: 'رجّعها' }))) setState((await act(b, () => api('reset', {}), 'رجعت الإعدادات الأصلية')) || state);
    if (b?.id === 'load') $('input[type=file]', main).click();
    if (b?.id === 'save') act(b, async () => {
      const text = JSON.stringify(await api('export'), null, 1);
      const save = native('nativeSave');
      if (!save) throw new Error('الحفظ يشتغل من نافذة برنامج نقاء');
      toast(`انحفظ على سطح المكتب: ${(await save(text)).split('\\').pop()}`);
    });
  };
  draw();
  return { state: draw };
};

// ---- frame

function theme() {
  const t = localStorage.theme;
  if (t === 'dark' || t === 'light') document.documentElement.dataset.theme = t;
  else delete document.documentElement.dataset.theme;
  const dark = t === 'dark' || (t !== 'light' && matchMedia('(prefers-color-scheme: dark)').matches);
  native('nativeTheme')?.(dark);
}
matchMedia('(prefers-color-scheme: dark)').addEventListener('change', theme);

async function refresh() {
  try { setState(await api('state')); } catch { /* the live poll reports it */ }
}

const rate = (b) => (b < 125000 ? `${Math.round(b / 125)} Kbps` : `${((b * 8) / 1e6).toFixed(1)} Mbps`);
let lost = 0;
async function poll() {
  clearTimeout(poll.timer);
  try {
    const v = await api(`live?since=${seq}&n=60`);
    if (lost >= 3) { toast('رجعت الخدمة'); refresh(); }
    lost = 0;
    if (seq === 0 && page) v.events = v.events.slice(-12);
    seq = v.seq;
    live = v;
    $('#rx').textContent = rate(v.rx);
    $('#tx').textContent = rate(v.tx);
    page?.live?.(v);
  } catch (e) {
    if (++lost === 3) toast(e.message, true);
  }
  poll.timer = setTimeout(poll, document.hidden ? 5000 : 1000);
}

function route(again) {
  const id = pages[location.hash.slice(1)] ? location.hash.slice(1) : 'home';
  if (!again && page?.id === id) return;
  page?.leave?.();
  page = null;
  tip.hidden = true;
  main.onclick = main.onchange = main.onsubmit = null;
  $$('nav a:not(.brand)').forEach((a) => (a.hash === `#${id}` ? a.setAttribute('aria-current', 'page') : a.removeAttribute('aria-current')));
  const p = {};
  page = p; // lets a page start a measurement while it is being built
  Object.assign(p, pages[id](), { id });
  main.scrollTop = 0;
}
addEventListener('hashchange', () => route());

theme();
(async () => {
  for (;;) {
    try {
      state = await api('state');
      break;
    } catch (e) {
      main.innerHTML = `<p class="empty">${esc(e.message)}</p>`;
      await new Promise((r) => setTimeout(r, 1500));
    }
  }
  offer();
  $('#ver').textContent = state.version;
  setInterval(refresh, 60000);
  route();
  poll();
})();
