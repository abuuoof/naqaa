'use strict';
// [العربية, English]. All UI samples come from the Arabic 1.6.0 user guide.
const release = {
  version: '1.7.0',
  url: 'https://github.com/abuuoof/naqaa/releases/tag/v1.7.0',
  installer: 'https://github.com/abuuoof/naqaa/releases/download/v1.7.0/Naqaa-Setup.exe',
  checksum: 'e97936eed829ad5d9a0faba7caf6d238ecd756bdd5745ad53e6a0d9d6a89466a'
};
const dialogs = {
  install: {
    title:['تحميل نقاء لويندوز','Download Naqaa for Windows'],
    intro:['الإصدار 1.7.0  ·  33.1 ميغابايت  ·  ويندوز 10 أو 11 بنواة 64 بت. يُنصح بويندوز 11.','Version 1.7.0 · 33.1 MB · 64-bit Windows 10 or 11. Windows 11 is recommended.'],
    items:[
      ['نزّل ملف Naqaa-Setup.exe من مستودع نقاء الرسمي على GitHub.','Get Naqaa-Setup.exe from the official Naqaa GitHub release.'],
      ['شغّل المثبّت بصلاحية المسؤول. يبدأ حجب النطاقات بعد التثبيت.','Run the installer with administrator privileges. Domain filtering starts after installation.'],
      ['من قسم المتصفحات اتبع خطوات إعداد الإضافة، ثم شغّل اختبار الحجب داخل التطبيق.','Follow the browser extension setup in the app, then run its blocking test.']
    ],
    notice:['المثبّت غير موقّع بشهادة ويندوز، وقد يظهر تنبيه «ناشر غير معروف». لا تعطّل حماية جهازك لتثبيته.','The installer is not signed with a Windows certificate. Windows may show an unknown publisher warning. Keep your device protection enabled.']
  },
  updates:{
    title:['الجديد في نقاء 1.7.0','What’s new in Naqaa 1.7.0'],
    intro:['صدر في 28 ديسمبر 2026','Released December 28, 2026'],
    items:[
      ['«ليش ما يفتح؟» يحدّد ما حُجب أثناء المحاولة ويتيح السماح لنطاق واحد لدقيقتين.','“Why won’t it open?” shows what was blocked and can allow one domain for two minutes.'],
      ['«افحص رابط» يحلّل رابط الرسالة محليًا قبل فتحه.','Check a link on your computer before opening it.'],
      ['«جلسة لعب» تربط لحظة التقطّع بقياسات الاتصال أثناء المباراة.','Game sessions match moments of lag to connection measurements.'],
      ['يمكن لولي الأمر منح 20 دقيقة إضافية بالرقم السرّي.','Parents can approve 20 extra minutes with their PIN.'],
      ['صفحة «بياناتك» توضّح من يستقبل البيانات ومدة حفظها، وتتيح مسحها.','The data page explains retention and recipients and lets you erase saved data.'],
      ['الوضع الصارم يمنع إرسال استعلامات DNS دون تشفير إذا تعذّر الوصول إلى الخوادم المشفّرة.','Strict mode stops unencrypted DNS fallback if encrypted providers are unreachable.'],
      ['يفحص نقاء قوائم الحجب الجديدة على 110 مواقع سليمة، ويعود للإصدار السابق إذا تعذّر تشغيل التحديث.','New lists are checked against 110 legitimate sites. A failed update can roll back automatically.']
    ]
  },
  privacyInfo:{
    title:['الخصوصية وبياناتك','Privacy and your data'],
    intro:['لا يضيف هذا الموقع أدوات تحليلات أو إعلانات. تحفظ الواجهة تفضيلات اللغة والحركة في متصفحك فقط. المحاكاة تستخدم أمثلة ثابتة.','This site adds no analytics or ads. Your browser can remember your language and motion settings. The demo uses built-in examples.'],
    items:[
      ['تعالج جهة الاستضافة طلبات فتح الموقع. عند الانتقال إلى GitHub تسري سياسة الخدمة هناك.','The host handles page requests. Opening GitHub links is subject to GitHub’s policies.'],
      ['في التثبيت الجديد للإصدار 1.7.0، لا يحفظ التطبيق أسماء المواقع افتراضيًا. قد يستمر الإعداد السابق لمدة سبعة أيام عند الترقية إلى أن تغيّره.','Fresh 1.7.0 installs default to no domain history. Upgrades keep the earlier seven-day retention setting until you change it.'],
      ['يتعامل مزوّد DNS الذي تختاره مع الاستعلامات المسموح بها. تتصل ميزات التحديث والقياس وربط الهاتف بخدماتها عند استخدامها.','Your chosen DNS provider handles allowed queries. Updates, measurements and phone linking contact their respective services when used.'],
      ['افتح «بياناتك» في نقاء لمراجعة مدة الحفظ أو حذف البيانات. يمكنك تقييد عرض السجل بالرقم السرّي.','Use the data page to review retention or erase data. You can also protect the log with a PIN.']
    ]
  }
};
const english = {
  skip:'Skip to content', brand:'Naqaa',home:'Home',features:'Features',how:'How it works',gaming:'For gamers',faq:'FAQ',download:'Download',
  new:'What’s new',hero1:'Cleaner internet.',hero2:'Stronger privacy.',
  lead:'Block ads and trackers across Windows apps, games and browsers. Manage your connections from one place.',
  downloadWin:'Get for Windows',seeHow:'How it works',free:'Free',
  ad:'Ad blocking',adSub:'Across your PC',private:'Privacy controls',privateSub:'Block trackers and mask your IP',
  match:'Game sessions',matchSub:'See ping and packet loss',family:'Family controls',familySub:'Safe search and time limits',
  tour:'App tour',tourTitle:'What’s happening on your PC?',tourLead:'Explore the Arabic interface, from a single request to your weekly report.',
  illustration:'Screens from version 1.6.0 with sample data. The latest menus may differ.',
  howTitle:'Before you connect',howCopy:'When an app looks up a domain, Naqaa compares the name to your rules and blocklists. Choose a request and follow its path.',
  noScan:'A local demonstration using sample data. It does not scan your device or contact the network.',
  gameTitle:'What caused that lag?',gameCopy:'Start a session in Naqaa before the match. Mark the moment you notice lag using this shortcut.',
  gameEnd:'After the match, review ping, jitter and packet loss around your marker. See the likely cause and one step to try.',
  gameDemo:'Sample game session',sample:'Illustrative data',jump:'Show the lag spike',
  support:'Support',needHelp:'Having trouble with Naqaa?',report:'Report a problem on GitHub',
  ready:'Get started with Naqaa',readySub:'Install the Windows app, then set up the browser extension.',
  changes:'Release notes',data:'Privacy',recovery:'Recovery guide',license:'Licenses'
};
const tours=[
 {icon:'screen',title:['نظرة عامة','Overview'],pages:[
   ['dashboard','لوحة الحماية','Dashboard','راقب حالة الحماية وعدد الطلبات المحجوبة خلال اليوم. يمكنك إيقاف الحجب مؤقتًا لمدة 15 دقيقة أو ساعة.','Check today’s blocked requests and protection status. Pause filtering for 15 minutes or an hour.'],
   ['log','السجل المباشر','Live log','اعرف النطاق الذي طلبه أحد البرامج وسبب حجبه، ثم عدّل قاعدته من السجل.','See which domain an app requested, why it was blocked and change its rule in the log.'],
   ['report','تقرير الأسبوع','Weekly report','قارن هذا الأسبوع بالسابق وراجع أكثر النطاقات التي تكرّر حجبها.','Compare recent weeks and review your most frequently blocked domains.'],
   ['light','المظهر الفاتح','Light theme','اختر المظهر الفاتح أو الداكن، أو دع واجهة نقاء تتبع مظهر ويندوز.','Choose light or dark, or follow your Windows theme.']
 ]},
 {icon:'shield',title:['الحجب','Blocking'],pages:[
   ['lists','القوائم والقواعد','Lists and rules','اختر قوائم الإعلانات والتتبّع والاحتيال، وأضف استثناءً لموقع تحتاج إليه. تأخذ قواعدك الأولوية.','Choose ad, tracker and fraud lists. Your rules can override a list for a site you need.'],
   ['test','اختبار الحجب','Blocking test','يختبر التطبيق 51 عنوانًا معروفًا للإعلانات والتتبّع. تعتمد نتيجتك على إعداداتك والقوائم المفعّلة.','The app checks 51 ad and tracker domains. Results depend on your settings and enabled lists.'],
   ['windows','إعلانات ويندوز','Windows suggestions','تحكّم في اقتراحات قائمة ابدأ وشاشة القفل ومستكشف الملفات من إعدادات مخصّصة.','Adjust suggestions in the Start menu, lock screen and File Explorer.']
 ]},
 {icon:'browser',title:['المتصفحات','Browsers'],pages:[
   ['addon','إضافة المتصفح','Browser extension','تخفي الإضافة الفراغات ونوافذ ملفات الارتباط، وتتيح حجب عنصر محدد داخل الصفحة. تدعم Chrome وEdge وBrave.','Hide empty ad slots and cookie prompts or pick a page element to block in Chrome, Edge or Brave.'],
   ['private','اتصال عبر تور','Connect through Tor','مرّر تصفّحك عبر شبكة Tor في نافذة منفصلة. قد يصبح الاتصال أبطأ، وتسجيل الدخول يظلّ قادرًا على تعريفك للموقع.','Route a separate browsing window through Tor. It can be slower and signing in can still identify you to a site.']
 ]},
 {icon:'privacy',title:['الخصوصية','Privacy'],pages:[
   ['vpn','اتصال VPN للجهاز','Device VPN','أضف ملفات WireGuard من مزوّدك للاتصال عبر خوادمك. لا يتضمن نقاء اشتراك VPN. لم يُختبر هذا الإصدار مع خادم حقيقي بعد وفق سجل المشروع.','Import WireGuard profiles from your provider. VPN service is not included. The project reports this release has yet to be tested against a live VPN server.'],
   ['phones','ربط الهواتف','Phone linking','اربط هاتفك بالكمبيوتر عبر Tailscale لتطبيق القواعد خارجه. يجب إبقاء الكمبيوتر متصلًا، وما زال الاختبار على آيفون حقيقي مطلوبًا.','Use Tailscale to apply your PC rules on a phone away from home. The PC must stay online. Testing on a real iPhone is still pending.'],
   ['settings','إعدادات البيانات','Data settings','اختر مزوّد DNS وطريقة التشفير وراجع خيارات السجل. في الإصدار الجديد انتقلت خيارات الاحتفاظ إلى «بياناتك».','Choose your DNS provider, encryption and log settings. Retention controls are in the data page in the new version.']
 ]},
 {icon:'pulse',title:['الشبكة','Network'],pages:[
   ['ping','البنق وفقد الحزم','Ping and packet loss','قارن أزمنة الاستجابة بين مناطق خوادم الألعاب وراقب التذبذب ونسبة فقد الحزم.','Compare game server regions and monitor latency, jitter and packet loss.'],
   ['speed','سرعة الاتصال','Speed test','قارن البنق أثناء التنزيل وفي وضع الخمول لفهم التقطّع عند انشغال الخط.','Compare idle and loaded latency to understand lag during downloads.'],
   ['dns','مقارنة خوادم DNS','DNS comparison','قس زمن ردّ كل مزوّد من شبكتك قبل أن تختار الخادم الذي يناسبك.','Measure each provider’s response time from your network before deciding which one to use.'],
   ['programs','البرامج المتصلة','Connected programs','راجع البرامج التي تستخدم الإنترنت والوجهات التي تتصل بها، وتحكّم باتصال برنامج محدد.','Review which apps are online and where they connect, and control individual app access.'],
   ['repair','فحص وإصلاح','Diagnostics','تتبّع الاتصال من بطاقة الشبكة إلى الإنترنت لتحديد موضع الخلل.','Trace the connection from your network adapter to the internet to help locate faults.']
 ]},
 {icon:'family',title:['العائلة','Family'],pages:[
   ['family','جدول يناسب العائلة','Family schedules','فعّل البحث الآمن وحدّد فترات إيقاف خدمات مثل روبلوكس ويوتيوب. يمكن لصاحب الرقم السرّي منح 20 دقيقة إضافية في الإصدار 1.7.0.','Enable safe search and schedule breaks for services such as Roblox and YouTube. In 1.7.0 a parent can use their PIN for an extra 20 minutes.']
 ]}
];
const examples=[
 {id:'ads',title:['إعلان','Ad'],domain:'ads.example',result:['محجوب','Blocked'],desc:['طابق الاسم قاعدة الإعلانات. يُرجع نقاء عنوانًا فارغًا ولا يتصل البرنامج بخادم الإعلان.','The name matches the ad list. Naqaa returns an empty address so the app never connects to the ad server.']},
 {id:'tracking',title:['متتبّع','Tracker'],domain:'stats.example',result:['محجوب','Blocked'],desc:['يشير الاسم البديل في ردّ DNS إلى متتبّع محظور. يوقف نقاء الطلب قبل اتصال التطبيق به.','A CNAME in the DNS response points to a blocked tracker. Naqaa stops the request before the app connects.']},
 {id:'site',title:['موقع عادي','Website'],domain:'news.example',result:['مسموح','Allowed'],desc:['لم يطابق الاسم أي قاعدة حجب. يحصل البرنامج على العنوان من الذاكرة المؤقتة أو مزوّد DNS ويتابع الاتصال.','No block rule matched. The app gets an address from cache or the DNS provider and can connect.']},
 {id:'rule',title:['استثناء','Exception'],domain:'ads.example',result:['مسموح بقاعدتك','Allowed by your rule'],desc:['نفس نطاق الإعلان، لكنك سمحت به هذه المرّة. يفحص نقاء قواعدك الخاصة قبل قوائم الحجب.','Same ad domain, this time with an explicit exception. Your personal rule takes priority over blocklists.']}
];
const questions=[
 ['هل نقاء مجاني؟ وهل يتطلب حسابًا؟','Is Naqaa free? Do I need an account?','الإصدار 1.7.0 مجاني للاستخدام على أجهزتك الشخصية. لا تحتاج إلى حساب للحجب الأساسي. ربط الهاتف يحتاج حساب Tailscale، واتصال VPN يحتاج ملفات إعداد من مزوّدك.','Version 1.7.0 is free to use on your own computers. Basic blocking needs no account. Phone linking requires Tailscale and VPN mode requires your own provider profiles.'],
 ['كيف أحجب الإعلانات داخل المتصفح؟','How do I block ads in a browser?','ثبّت نقاء، ثم افتح قسم المتصفحات واتبع خطوات تحميل الإضافة محليًا مرة واحدة في Chrome أو Edge أو Brave. تكمل الإضافة عمل DNS بإخفاء عناصر من داخل الصفحة.','Install Naqaa and follow its one-time extension setup for Chrome, Edge or Brave. The extension complements DNS filtering by hiding elements on the page.'],
 ['هل يختفي كل إعلان في الألعاب ويوتيوب؟','Does it stop every ad in games and YouTube?','يمكن حجب النطاقات المنفصلة التي تمر عبر نقاء. إذا جاء الإعلان من عنوان المحتوى نفسه، فقد يظهر داخل التطبيق. تساعد إضافة المتصفح في صفحات الويب، وتختلف النتيجة عند تغيّر المواقع أو استخدام DNS مستقل.','Naqaa can block separate ad domains that pass through it. Ads served from the content domain may remain in apps. The extension helps on web pages. Results vary when sites change or an app uses its own DNS.'],
 ['هل يحفظ نقاء سجل التصفح؟','Does Naqaa keep my browsing history?','عند تثبيت 1.7.0 لأول مرة لا تُحفظ أسماء النطاقات افتراضيًا. عند الترقية قد يبقى خيار حفظها سبعة أيام. افتح «بياناتك» لمراجعة المدة ومسح البيانات. يتعامل مرشّح DNS مع أسماء النطاقات ولا يفك تشفير صفحات HTTPS.','New 1.7.0 installs do not save domain names by default. Upgrades may retain the seven-day setting. Review or erase saved data on the data page. The DNS filter handles domain names without decrypting HTTPS pages.'],
 ['ما الحل إذا توقّف موقع عن العمل؟','What if a site stops working?','افتح «ليش ما يفتح؟» في نقاء، ثم أعد فتح الموقع. راجع ما حُجب أثناء المحاولة، وجرّب السماح للنطاق المطلوب لدقيقتين قبل إضافة استثناء دائم.','Open “Why won’t it open?” in Naqaa and try the site again. Review what was blocked and allow the relevant domain for two minutes before making an exception permanent.'],
 ['هل جلسة اللعب تخفّض البنق؟','Will Game Sessions lower my ping?','الجلسة أداة تشخيص. سجّل لحظة المشكلة أثناء اللعب بالاختصار Ctrl + Alt + M، ثم راجع التقرير لفهم السبب المحتمل. يعتمد زمن الاستجابة على شبكتك ومسار الاتصال وخادم اللعبة.','Game Sessions is a diagnostic tool. Mark lag with Ctrl + Alt + M and review the report. Latency depends on your connection, routing and the game server.'],
 ['كيف أزيل نقاء وأستعيد إعداداتي؟','How do I uninstall Naqaa?','من إعدادات ويندوز افتح التطبيقات، ثم اختر نقاء وإزالة التثبيت. تُستعاد إعدادات الشبكة. احذف الإضافة من المتصفح بشكل منفصل، وأعد تفعيل اقتراحات ويندوز قبل الإزالة إذا أردتها.','Open Windows Settings, then Apps, select Naqaa and uninstall it. Network settings are restored. Remove the browser extension separately. Re-enable Windows suggestions before uninstalling if you want them back.']
];
