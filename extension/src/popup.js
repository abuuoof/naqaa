const $ = (id) => document.getElementById(id);
const send = (naqaa, data = {}) => chrome.runtime.sendMessage({ naqaa, ...data });
let tab;
let state;

async function draw() {
  state = await send('state', { tab: tab.id });
  if (state.error) state = { on: true, off: [], host: '', blocked: 0, failure: state.error };
  for (const k of ['on', 'cookies', 'social', 'privacy']) $(k).checked = state[k];
  const active = state.on && !state.siteOff && state.host;
  document.body.classList.toggle('off', !active);
  $('host').textContent = state.host || '';
  $('count').textContent = state.blocked;
  $('what').textContent = !state.host ? 'هذي صفحة داخلية للمتصفح، ما فيها إعلانات' : state.siteOff ? 'الحجب متوقف في هذا الموقع' : 'طلب إعلاني انحجب في هذه الصفحة';
  $('site').textContent = state.siteOff ? 'شغّل الحجب هنا' : 'أوقف الحجب في هذا الموقع';
  $('site').hidden = !state.host || !state.on;
  $('pick').hidden = !active;
  $('unhide').hidden = !state.hidden;
  $('unhide').querySelector('span').textContent = `أخفيت ${state.hidden} في هذا الموقع`;
  $('fail').hidden = !state.failure && !state.crowded;
  $('fail').textContent = state.failure ? 'قوائم الحجب ما اشتغلت. أعد تحميل الإضافة من صفحة الإضافات.'
    : state.crowded ? 'قائمة أزرار المشاركة ما اشتغلت، لأن حاجب إعلانات ثاني في كروم ماخذ المساحة. باقي الحجب شغّال.' : '';
}

const reload = () => chrome.tabs.reload(tab.id);

for (const k of ['on', 'cookies', 'social', 'privacy']) {
  $(k).addEventListener('change', async () => {
    await send('set', { key: k, value: $(k).checked });
    await draw();
    reload();
  });
}
$('site').addEventListener('click', async () => {
  await send('site', { host: state.host, off: !state.siteOff });
  await draw();
  reload();
});
$('pick').addEventListener('click', async () => {
  await send('pick', { tab: tab.id });
  window.close();
});
$('unhide').addEventListener('click', async () => {
  await send('unhide', { host: state.host });
  await draw();
  reload();
});

(async () => {
  const q = new URLSearchParams(location.search).get('tab'); // used by the tests
  tab = q ? await chrome.tabs.get(Number(q)) : (await chrome.tabs.query({ active: true, currentWindow: true }))[0];
  await draw();
})();
