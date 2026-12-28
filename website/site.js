'use strict';
const $ = s => document.querySelector(s);
const $$ = s => [...document.querySelectorAll(s)];
const svg = name => '<svg aria-hidden="true"><use href="#'+name+'"/></svg>';
const githubLink = (url,label) => '<a class="txt" href="'+url+'" target="_blank" rel="noopener noreferrer">'+label+'</a>';
const root = document.documentElement;
function read(key){try{return localStorage.getItem('naqaa.'+key)}catch{return null}}
function save(key,value){try{localStorage.setItem('naqaa.'+key,value)}catch{ /* Also runs offline without storage. */ }}
const arabic = Object.fromEntries($$('[data-t]').map(e=>[e.dataset.t,e.textContent]));
const strings = [arabic,english];
let lang=Number(read('lang')==='en');
const tr = (ar,en) => lang ? en : ar;
const currentText = key=>strings[lang][key];
const label = (sel,ar,en)=>$(sel).setAttribute('aria-label',tr(ar,en));
let group=0, page=0, request=0;
let paused = read('motion')==='off' || (read('motion')!=='on' && matchMedia('(prefers-reduced-motion: reduce)').matches);
const header=$('#topbar'), menu=$('.menu'), nav=$('#nav');
function setMenu(open){
  nav.classList.toggle('open',open);
  menu.setAttribute('aria-expanded',String(open));
  menu.innerHTML=svg(open?'close':'menu');
}
menu.addEventListener('click',()=>setMenu(!nav.classList.contains('open')));
document.addEventListener('click',e=>{
  if(nav.classList.contains('open') && !e.composedPath().includes(menu))setMenu(false);
});
document.addEventListener('keydown',e=>{
  if(e.key==='Escape' && nav.classList.contains('open')){ setMenu(false); menu.focus() }
});
const navLinks = $$('#nav a');
function scrollState(){
  const top=header.offsetHeight + window.innerHeight*.29;
  const items=navLinks.filter(a=>document.querySelector(a.hash).getBoundingClientRect().top<=top);
  const selected=items.at(-1)||navLinks[0];
  navLinks.forEach(a=>a===selected?a.setAttribute('aria-current','location'):a.removeAttribute('aria-current'));
}
let pending=false;
window.addEventListener('scroll',()=>{
  if(!pending){pending=true; requestAnimationFrame(()=>{scrollState();pending=false})}
},{passive:true});
window.addEventListener('resize',()=>{if(innerWidth>1000 && nav.classList.contains('open'))setMenu(false);scrollState()});

function renderPage(){
  const item=tours[group].pages[page];
  const img=$('#capture');
  img.src='assets/views/'+item[0]+'.webp';
  img.alt=item[lang+1];
  $('#shot').setAttribute('aria-label',tr('تكبير ','Enlarge ')+img.alt);
  $$('#screens button').forEach((btn,i)=>btn.setAttribute('aria-pressed',String(i===page)));
}
function renderScreens(){
  $$('#categories button').forEach((b,i)=>b.setAttribute('aria-pressed',String(i===group)));
  $('#screens').innerHTML=tours[group].pages.map((item,i)=>'<button data-page="'+i+'"><strong>'+item[1+lang]+'</strong><span>'+item[3+lang]+'</span></button>').join('');
  renderPage();
}
function renderTour(){
  $('#categories').innerHTML=tours.map((item,i)=>'<button data-group="'+i+'">'+svg(item.icon)+item.title[lang]+'</button>').join('');
  renderScreens();
}
$('#categories').onclick=e=>{
  const btn=e.target.closest('button');if(!btn)return;
  group=Number(btn.dataset.group); page=0; renderScreens();
};
$('#screens').onclick=e=>{
  const btn=e.target.closest('button');if(!btn)return;
  page=Number(btn.dataset.page);renderPage();
  if(innerWidth<=760 && $('#shot').getBoundingClientRect().top<header.offsetHeight)$('#shot').scrollIntoView({block:'start'});
};
$$('[data-view]').forEach(a=>a.onclick=()=>{
  group=tours.findIndex(g=>g.pages.some(v=>v[0]===a.dataset.view));
  page=tours[group].pages.findIndex(v=>v[0]===a.dataset.view);
  renderScreens();
});
function renderRequest(run=true){
  const sample=examples[request];
  $('#lab').classList.toggle('allowed',request>=2);
  $('#domain').textContent=sample.domain;
  $('#verdict').textContent=sample.result[lang];
  $('#reason').textContent=sample.desc[lang];
  $$('#requests button').forEach((b,i)=>b.setAttribute('aria-pressed',String(i===request)));
  window.scene.request(request,lang,run);
}
$('#requests').onclick=e=>{
  const btn=e.target.closest('button');if(!btn)return;
  request=Number(btn.dataset.request);renderRequest();
};
$('#replay').onclick=()=>renderRequest();
$('#watch').onclick=()=>{request=0;renderRequest()};

// The chart is a fixed, one-minute example and never queries the visitor's device.
const ping=[21,19,23,20,25,21,24,24,19,25,23,31,20,20,22,18,23,29,21,23,19,22,27,19,22,20,24,22,28,25,32,34,29,40,69,94,148,103,76,80,51,32,22,35,20,24,21,25,29,21,19,23,29,22,19,24,21,25,22,19,21];
const xy=ping.map((v,i)=>[i/60*500,128-v*.75]);
const graph='M'+xy.map(pair=>pair.join(',')).join('L');
$('#line').setAttribute('d',graph);
$('#under').setAttribute('d',graph+'L500,132H0Z');
function inspect(){
  const t=Number($('#timeline').value);
  const bad=ping[t]>50;
  const jitter=Math.abs(ping[t]-ping[Math.max(0,t-1)]);
  const loss= t===36 ? 4 : (bad ? 1 : 0);
  const stamp=t===60?'01:00':'00:'+String(t).padStart(2,'0');
  const stats=[[tr('البنق','Ping'),ping[t]+' ms'],[tr('التذبذب','Jitter'),jitter+' ms'],[tr('الفقد','Loss'),loss+'%']];
  $('#metrics').innerHTML=stats.map(([name,value])=>'<div><span>'+name+'</span><bdi dir="ltr">'+value+'</bdi></div>').join('');
  $('#marker').style.left=(t/60*100)+'%';
  $('#marker').style.setProperty('--y',(xy[t][1]/132*100)+'%');
  $('#stamp').textContent=stamp;
  $('#timeline').setAttribute('aria-valuetext',stamp+' • '+stats.map(s=>s.join(' ')).join(' • '));
  $('#insight').textContent=bad
   ?tr('ارتفع البنق مع فقد حزم. جرّب إيقاف التنزيلات ثم قارن القياس. حرّك المؤشر لمراجعة باقي الجلسة.','Ping rose with packet loss. Try pausing downloads and compare. Drag the marker to review the rest of the session.')
   :tr('لا يظهر فقد حزم هنا. حرّك المؤشر إلى الثانية 36 لمقارنة الأرقام وقت التقطّع.','No packet loss here. Drag the marker to 36 seconds to compare readings during the spike.');
  $('#jump').textContent=bad?tr('قارن بما قبل التقطّع', 'Compare with an earlier reading'):currentText('jump');
}
$('#timeline').addEventListener('input',inspect);
$('#jump').onclick=()=>{$('#timeline').value=ping[Number($('#timeline').value)]>50?23:36; inspect()};

const dialog=$('#dialog'),body=$('#modalBody');
const setTitle=title=>$('#dialogTitle').textContent=title;
function openDialog(id){
  const zoom=id==='zoom';
  dialog.classList.toggle('zoom',zoom);
  if(zoom){
    const photo=$('#capture');
    setTitle(photo.alt);
    const image=new Image();image.src=photo.src;image.alt=photo.alt;body.replaceChildren(image);
  }else{
    const entry=dialogs[id];
    setTitle(entry.title[lang]);
    const list=id==='install'?'ol':'ul';
    body.innerHTML='<p>'+entry.intro[lang]+'</p><'+list+'>'+entry.items.map(row=>'<li>'+row[lang]+'</li>').join('')+'</'+list+'>';
    if(id==='install'){
      body.insertAdjacentHTML('beforeend',
        '<p class="notice">'+entry.notice[lang]+'</p>'+
        '<a id="installer" class="btn primary" href="'+release.installer+'" rel="noopener noreferrer" target="_blank">'+svg('download')+'<bdi dir="ltr">Naqaa-Setup.exe</bdi></a>'+
        '<details><summary>'+tr('بصمة الملف SHA-256','File checksum · SHA-256')+'</summary><div class="digest"><code>'+release.checksum+'</code><button id="copyDigest" class="icon" aria-label="'+tr('نسخ البصمة','Copy checksum')+'">'+svg('copy')+'</button></div><span role="status" id="copyStatus"></span></details>'+
        githubLink(release.url,tr('عرض الإصدار على GitHub','View the release on GitHub')));
      $('#copyDigest').onclick=async()=>{
        try{await navigator.clipboard.writeText(release.checksum);$('#copyStatus').textContent=tr('نُسخت البصمة','Checksum copied')}
        catch{
          const range=document.createRange();range.selectNodeContents($('.digest code'));const selection=getSelection();
          selection.removeAllRanges();selection.addRange(range);$('#copyStatus').textContent=tr('حُدّدت البصمة. اختر نسخ.','Checksum selected. Use Copy.');
        }
      };
    }
    if(id==='updates')body.insertAdjacentHTML('beforeend',githubLink(release.url,tr('تفاصيل الإصدار على GitHub','Full release notes on GitHub')));
  }
  dialog.showModal();dialog.scrollTop=0;
}
$$('[data-open]').forEach(btn=>btn.onclick=()=>openDialog(btn.dataset.open));
$('#shot').onclick=()=>openDialog('zoom');
$('#closeDialog').onclick=()=>dialog.close();
dialog.addEventListener('click',e=>{
  if(e.target!==dialog)return;
  const r=dialog.getBoundingClientRect();
  if(e.clientX<r.left||e.clientX>r.right||e.clientY<r.top||e.clientY>r.bottom)dialog.close();
});
dialog.addEventListener('close',()=>body.replaceChildren());
function setMotion(){
  root.classList.toggle('still',paused);
  $('#motion').innerHTML=svg(paused?'play':'pause');
  const text=paused?tr('تشغيل الحركة','Resume animation'):tr('إيقاف الحركة','Pause animation');
  $('#motion').title=text;
  $('#motion').setAttribute('aria-label',text);
  window.scene.motion(!paused);
}
$('#motion').onclick=()=>{paused=!paused;save('motion',paused?'off':'on');setMotion()};
function localize(){
  root.lang=lang?'en':'ar';root.dir=lang?'ltr':'rtl';
  document.title=tr('نقاء | حجب الإعلانات والتتبّع لويندوز','Naqaa | Ad and tracker blocking for Windows');
  $$('#screens,.showcase figure,.verdict,.gaming .explain,.chart-panel').forEach(el=>el.dir=root.dir);
  $$('[data-t]').forEach(e=>e.textContent=currentText(e.dataset.t));
  $('#lang span').textContent=tr('EN','عربي');
  $('#lang').lang=tr('en','ar');
  label('#lang','English','العربية');label('.menu','القائمة','Menu');label('#nav','التنقل الرئيسي','Main navigation');
  label('#replay','إعادة المحاكاة','Replay demonstration');label('#closeDialog','إغلاق','Close');
  label('#timeline','وقت العينة في جلسة اللعب','Sample time in game session');
  $('#requests').innerHTML=examples.map((o,i)=>'<button data-request="'+i+'">'+o.title[lang]+'</button>').join('');
  const expanded=$$('#questions details').map(q=>q.open);
  $('#questions').innerHTML=questions.map((q,i)=>'<details'+(expanded[i]?' open':'')+'><summary>'+q[lang]+'</summary><p>'+q[lang+2]+'</p></details>').join('');
  renderTour();setMotion();renderRequest(false);inspect();scrollState();
}
$('#lang').onclick=()=>{
  const anchor=navLinks.find(item=>item.hasAttribute('aria-current'));
  const current=anchor?document.querySelector(anchor.hash):null;
  const before=current?.getBoundingClientRect().top;
  lang=1-lang;save('lang',lang?'en':'ar');localize();
  if(current && scrollY>20)window.scrollBy({top:current.getBoundingClientRect().top-before,behavior:'instant'});
};
localize();
