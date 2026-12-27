// The start page of the private browser. The local proxy answers it.
const $ = (s) => document.querySelector(s);
const names = new Intl.DisplayNames(['ar'], { type: 'region' });
let state = null;

async function api(path, data) {
  const r = await fetch(`/api/${path}`, { method: data ? 'POST' : 'GET', headers: { 'X-Naqaa': '1' }, body: data && JSON.stringify(data) });
  if (!r.ok) throw new Error(r.status);
  state = await r.json();
  draw();
}

function draw() {
  const s = state;
  const ready = s.phase === 'ready';
  const wait = s.phase === 'starting' || s.phase === 'changing';
  $('#now').className = wait ? 'wait' : s.phase === 'error' ? 'bad' : '';
  $('#phase').textContent = { starting: `جاري الاتصال… ${s.progress}%`, changing: 'جاري تغيير IP…', error: 'الاتصال الخاص متوقف', ready: 'عنوان بيتك مخفي' }[s.phase];
  $('#ip').textContent = ready ? s.ip || 'متصل' : '';
  $('#ip').classList.toggle('long', s.ip.length > 15);
  $('#bar').hidden = s.phase !== 'starting';
  $('#bar').value = s.progress;
  let note = '';
  if (s.phase === 'starting') note = s.slow ? 'الاتصال طوّل. ممكن شبكتك تمنع Tor، أو الإنترنت بطيء. نقاء للحين يحاول.' : 'أول مرة تاخذ لين دقيقة.';
  if (s.phase === 'error') note = s.error;
  if (ready) {
    const left = Math.max(0, Math.round((s.until - Date.now()) / 1000));
    const parts = [s.ip ? (s.country ? `تطلع للمواقع من ${names.of(s.country)}` : '') : 'ما قدرنا نعرف العنوان الجديد، لكن الاتصال يمر عبر Tor'];
    if (s.until) parts.push(`يتغيّر بعد ${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`);
    if (s.blocked) parts.push(`انحجب ${s.blocked} طلب إعلاني وتتبّع`);
    note = parts.filter(Boolean).join('، ');
  }
  $('#note').textContent = note;
  $('#new').hidden = !ready;
  $('#retry').hidden = s.phase !== 'error';
  $('#go button').disabled = !(ready || s.phase === 'changing');
  document.querySelectorAll('[data-m]').forEach((b) => b.setAttribute('aria-pressed', Number(b.dataset.m) === s.minutes));
}

async function poll() {
  try { await api('state'); } catch { /* the browser closes together with the proxy */ }
  setTimeout(poll, document.hidden ? 5000 : 1000);
}

$('#new').onclick = () => api('new', {});
$('#retry').onclick = () => api('retry', {});
$('#auto').onclick = (e) => { if (e.target.dataset.m) api('minutes', { minutes: Number(e.target.dataset.m) }); };
$('#go').onsubmit = (e) => {
  e.preventDefault();
  const q = $('#q').value.trim();
  if (!q) return;
  const address = /^https?:\/\/\S+$/i.test(q) ? q : /^[^\s/]+\.[^\s./]{2,}(\/\S*)?$/.test(q) ? `https://${q}` : '';
  location.href = address || `https://duckduckgo.com/?q=${encodeURIComponent(q)}`;
};
$('#q').focus();
poll();
