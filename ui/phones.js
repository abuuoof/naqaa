// The page for the phones that go out through this computer.

const OS = { iOS: 'آيفون أو آيباد', android: 'أندرويد', windows: 'ويندوز', macOS: 'ماك', linux: 'لينكس' };
const label = { ok: ['', 'مرّ'], blocked: ['stop', 'محجوب'], refused: ['warn', 'ممنوع'], error: ['warn', 'ما رد'] };

export function phonesPage({ main, $, $$, esc, n, api, act, ask, sw, toast, visit, state }) {
  main.innerHTML = `<div class="top"><div><h1>الهواتف</h1><p>اتصال هاتفك يمر من هذا الجهاز وينحجب فيه الإعلان والتتبع، داخل البيت وخارجه.</p></div></div>
    <section class="card"><div class="rows" id="link"></div></section>
    <section class="card" id="cover" hidden><div class="rows"></div></section>
    <section class="card" id="list" hidden><header><h2 id="count"></h2></header><div class="rows"></div></section>
    <section class="card" id="log" hidden>
      <header><h2 id="who"></h2><div class="seg" role="group" aria-label="التصفية"><button data-f="all">الكل</button><button data-f="blocked">المحجوب</button><button data-f="ok">اللي مرّ</button></div><button class="small" id="wipe">امسح السجل</button></header>
      <div class="scroll"><table><thead><tr><th>الوقت</th><th>العنوان</th><th>النوع</th><th>الحالة</th></tr></thead><tbody></tbody></table></div>
      <p class="empty" hidden></p>
    </section>`;
  const country = new Intl.DisplayNames(['ar'], { type: 'region' });
  const size = (b) => (b >= 1e9 ? `${(b / 1e9).toFixed(1)} GB` : b >= 1e6 ? `${(b / 1e6).toFixed(1)} MB` : `${Math.round(b / 1e3)} KB`);
  let v = null;
  let phone = '';
  let filter = 'all';
  let events = [];

  // Redraws only what changed, so that a control keeps the focus and the pointer.
  const put = (el, html) => { if (el.dataset.was !== html) { el.innerHTML = html; el.dataset.was = html; } };

  const steps = () => {
    const l = v.link;
    if (v.error) return `<div><p class="tag stop">${esc(v.error)}</p></div>`;
    if (!l || l.phase === 'starting') return '<div aria-live="polite"><p class="tag warn">جاري التشغيل…</p></div>';
    if (l.phase === 'error') return `<div><p class="tag stop">انقطع الربط: ${esc(l.error)}</p></div>`;
    if (l.phase === 'login') return `<div><div class="grow"><b>1. سجّل دخولك في Tailscale</b><span>خدمة مجانية تربط هاتفك بجهازك بشكل مشفّر. سجّل بحسابك أنت.</span></div><button class="main" id="login" ${l.login ? '' : 'disabled'}>${l.login ? 'سجّل دخول' : 'لحظة…'}</button></div>`;
    if (l.phase === 'approve') return `<div><div class="grow"><b>2. اسمح لنقاء يمرّر اتصال هاتفك</b><span>في صفحة أجهزتك، افتح قائمة الجهاز <bdi dir="ltr">${esc(l.name)}</bdi> ثم <bdi dir="ltr">Edit exit node</bdi>، وفعّل <bdi dir="ltr">Allow exit node routing</bdi> واحفظ. مرة وحدة بس.</span></div><button class="main" id="approve">افتح صفحة أجهزتي</button></div>`;
    return `<div><div class="grow"><p class="tag good">جاهز</p><span>في الهاتف: ثبّت تطبيق Tailscale وادخل بنفس الحساب، ثم من <bdi dir="ltr">Exit Node</bdi> اختر <bdi dir="ltr">${esc(l.name)}</bdi>. لو طفيت هذا الجهاز، اختر <bdi dir="ltr">None</bdi> عشان يرجع النت للهاتف.</span></div></div>`;
  };

  const drawLink = () => put($('#link'), `<div><div class="grow"><b>ربط الهواتف</b><span>لازم يكون هذا الجهاز شغّال وما يدخل وضع السكون.</span></div>${sw('data-on', v.on, 'ربط الهواتف')}</div>
    ${v.on ? steps() : ''}${v.on && v.link && !['login', 'starting', 'error'].includes(v.link.phase) ? '<div><div class="grow"><b>الخروج من الحساب</b><span>يفصل كل الهواتف من نقاء، وتقدر تدخل بحساب ثاني.</span></div><button class="small keep" id="logout">اخرج</button></div>' : ''}`);

  const drawCover = () => {
    const box = $('#cover');
    box.hidden = !(v.on && v.canHide && v.link);
    if (box.hidden) return;
    const on = v.link.hidden;
    const c = v.cover;
    const line = !c ? ['stop', 'الاتصال الخاص متوقف، والهواتف بدون نت لين يرجع أو تطفئ الإخفاء.']
      : c.phase === 'ready' ? ['good', `مخفي بالعنوان <bdi dir="ltr">${esc(c.ip || 'من شبكة Tor')}</bdi>${c.country ? ` من ${esc(country.of(c.country))}` : ''}`]
      : c.phase === 'changing' ? ['', 'جاري تغيير IP…']
      : c.phase === 'error' ? ['stop', 'انقطع Tor ونقاء يحاول يرجّعه. الهواتف بدون نت لين يرجع.']
      : ['warn', `جاري الاتصال بشبكة Tor… ${n(c.progress)}%`];
    put($('.rows', box), `<div><div class="grow"><b>إخفاء IP للهواتف</b><span>المواقع تشوف عنوان ثاني يتغيّر لحاله. التصفح يصير أبطأ، والمكالمات والألعاب ما تشتغل، وبعض البنوك والمواقع ترفضه. الحجب يبقى شغّال في الحالتين.</span></div>${sw('data-hide', on, 'إخفاء IP للهواتف')}</div>
      ${on ? `<div aria-live="polite"><div class="grow"><p class="tag ${line[0]}">${line[1]}</p></div>${c?.phase === 'ready' ? '<button id="renew">غيّر IP الآن</button>' : ''}</div>` : ''}
      ${on && c ? `<div><div class="grow"><b>التغيير التلقائي</b></div><div class="seg" role="group" aria-label="التغيير التلقائي">${[5, 10, 30, 0].map((m) => `<button data-m="${m}" aria-pressed="${c.minutes === m}">${m ? `كل ${m} دقائق`.replace('30 دقائق', '30 دقيقة') : 'يدوي'}</button>`).join('')}</div></div>` : ''}`);
  };

  const drawList = () => {
    const all = v.on && v.link ? v.link.phones : [];
    $('#list').hidden = !(v.on && v.link?.phase === 'ready');
    if (!all.some((p) => p.id === phone)) { phone = all.find((p) => p.asked)?.id ?? ''; events = []; }
    $('#count').textContent = `الأجهزة في حسابك: ${n(all.length)}`;
    put($('#list .rows'), all.map((p) => `<div><div class="grow"><b><bdi>${esc(p.name)}</bdi></b><span>${esc(OS[p.os] ?? p.os)}${p.asked ? ` · انحجب ${n(p.blocked)} · تنزيل <bdi dir="ltr">${size(p.in)}</bdi> · رفع <bdi dir="ltr">${size(p.out)}</bdi>` : ''}</span></div>
      <p class="tag ${p.active ? 'good' : p.online ? '' : 'warn'}">${p.active ? 'يمر من هنا' : p.online ? 'متصل، وما يمر من هنا' : 'غير متصل'}</p>
      <button class="small keep" data-phone="${esc(p.id)}" aria-pressed="${p.id === phone}">السجل</button></div>`).join('') || '<div><span class="soft">ما فيه أجهزة ثانية في حسابك للحين.</span></div>');
  };

  const drawLog = () => {
    const box = $('#log');
    const p = v.link?.phones.find((x) => x.id === phone);
    box.hidden = !v.on || !p;
    if (box.hidden) return;
    $('#who').textContent = `سجل ${p.name}`;
    $$('[data-f]', box).forEach((b) => b.setAttribute('aria-pressed', b.dataset.f === filter));
    const rows = events.filter((e) => filter === 'all' || (filter === 'blocked') === (e.status === 'blocked')).slice(-150).reverse();
    const none = $('.empty', box);
    none.hidden = rows.length > 0;
    none.textContent = state().config.keepLog ? 'ما فيه شي للحين. افتح أي موقع في الهاتف.' : 'السجل مطفأ. تقدر تشغّله من الإعدادات.';
    $('tbody', box).innerHTML = rows.map((e) => `<tr><td class="num soft">${new Date(e.time).toLocaleTimeString('en-GB')}</td><td class="host" title="${esc(e.host)}">${esc(e.host)}</td>
      <td class="soft">${e.port ? `اتصال <bdi dir="ltr">${e.port}</bdi>${e.hidden ? '، مخفي' : ''}` : 'سؤال عن العنوان'}</td><td><span class="tag ${label[e.status][0]}">${label[e.status][1]}</span></td></tr>`).join('');
  };

  const draw = () => { if (!v || !$('#link')) return; drawLink(); drawCover(); drawList(); drawLog(); };
  const load = async (next) => {
    v = next ?? (await api('phones'));
    draw();
    const id = phone;
    if (!id || !v.link) return;
    const got = (await api(`phones/log?id=${encodeURIComponent(id)}&since=${events.at(-1)?.seq ?? 0}`)).events;
    if (id !== phone || !got.length) return;
    events = [...events, ...got].slice(-2000);
    draw();
  };
  const send = async (el, path, data, done) => { const r = await act(el, () => api(path, data), done);
    for (const box of [$('#link'), $('#cover .rows')]) delete box?.dataset.was; // a refused change must not stay visible
    await load(r ?? undefined); };

  main.onchange = (e) => {
    if ('on' in e.target.dataset) send(e.target, 'phones', { on: e.target.checked });
    if ('hide' in e.target.dataset) send(e.target, 'phones/hide', { on: e.target.checked });
  };
  main.onclick = async (e) => {
    const b = e.target.closest('button');
    if (!b) return;
    if (b.id === 'login') visit(v.link.login);
    if (b.id === 'approve') visit(v.approve);
    if (b.id === 'renew') send(b, 'phones/hide', { change: true }, 'جاري تغيير IP');
    if (b.dataset.m) send(b, 'phones/hide', { minutes: Number(b.dataset.m) });
    if (b.dataset.f) { filter = b.dataset.f; drawLog(); }
    if (b.dataset.phone) { phone = b.dataset.phone; events = []; load(); }
    if (b.id === 'wipe' && (await act(b, () => api('phones/clear', {}), 'انمسح السجل'))) { events = []; drawLog(); }
    if (b.id === 'logout' && (await ask({ title: 'تطلع من الحساب؟', text: 'الهواتف اللي تمر من نقاء ينقطع عنها النت لين تختار None من Exit Node.', ok: 'اخرج' }))) send(b, 'phones/logout', {});
  };
  load().catch((e) => toast(e.message, true));
  const t = setInterval(() => load().catch(() => {}), 2000);
  return { state: draw, leave: () => clearInterval(t) };
}
