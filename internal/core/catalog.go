package core

// Source is a blocklist the user can switch on.
type Source struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Note  string   `json:"note"`
	Group string   `json:"group"` // protect or family
	URLs  []string `json:"-"`
	Site  string   `json:"site"`
	On    bool     `json:"-"` // enabled on a fresh install
}

const hagezi = "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/"
const hageziSite = "https://github.com/hagezi/dns-blocklists"

// Catalog is the built-in list of sources.
var Catalog = []Source{
	{"ads", "الإعلانات والتتبع", "القائمة الأساسية: شبكات الإعلانات ومتتبعات المواقع والتطبيقات", "protect", []string{hagezi + "pro.txt"}, hageziSite, true},
	{"adguard", "إعلانات التطبيقات والبرامج", "قائمة AdGuard للإعلانات داخل البرامج والألعاب", "protect", []string{"https://raw.githubusercontent.com/AdguardTeam/FiltersRegistry/master/filters/filter_15_DnsFilter/filter.txt"}, "https://github.com/AdguardTeam/AdGuardSDNSFilter", true},
	{"popups", "النوافذ المنبثقة", "الصفحات اللي تفتح لحالها في مواقع المشاهدة والتحميل", "protect", []string{hagezi + "popupads.txt"}, hageziSite, true},
	{"threats", "الاحتيال والبرمجيات الخبيثة", "مواقع التصيّد والفيروسات وسرقة الحسابات", "protect", []string{hagezi + "tif.medium.txt"}, hageziSite, true},
	{"windows", "تتبّع ويندوز وأوفيس", "بيانات الاستخدام اللي يرسلها النظام لمايكروسوفت", "protect", []string{hagezi + "native.winoffice.txt"}, hageziSite, true},
	{"devices", "تتبّع الأجهزة الذكية", "سامسونج وشاومي وLG وأمازون وتيك توك", "protect", []string{hagezi + "native.samsung.txt", hagezi + "native.xiaomi.txt", hagezi + "native.lgwebos.txt", hagezi + "native.amazon.txt", hagezi + "native.tiktok.txt"}, hageziSite, false},
	{"bypass", "منع تجاوز الحماية", "يحجب خدمات DNS الخارجية اللي تلتف على الحجب. إذا كان متصفحك مضبوطًا على DNS خاص فقد يتوقف", "protect", []string{hagezi + "doh.txt"}, hageziSite, false},
	{"adult", "مواقع الكبار", "أكثر من 300 ألف موقع غير لائق", "family", []string{hagezi + "nsfw.txt"}, hageziSite, false},
	{"gambling", "القمار والمراهنات", "مواقع الكازينو والمراهنات", "family", []string{hagezi + "gambling.mini.txt"}, hageziSite, false},
}

// Service is an app or site that can be blocked as a whole.
type Service struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Domains []string `json:"-"`
}

// Services can be blocked with one switch each.
var Services = []Service{
	{"tiktok", "تيك توك", []string{"tiktok.com", "tiktokv.com", "tiktokcdn.com", "tiktokcdn-us.com", "ttwstatic.com", "musical.ly", "tiktokw.us", "ttlivecdn.com"}},
	{"instagram", "إنستغرام", []string{"instagram.com", "cdninstagram.com", "ig.me"}},
	{"snapchat", "سناب شات", []string{"snapchat.com", "snap.com", "sc-cdn.net", "snapkit.com", "sc-gw.com", "sc-static.net", "snapads.com"}},
	{"facebook", "فيسبوك", []string{"facebook.com", "fb.com", "fbcdn.net", "messenger.com", "facebook.net", "fb.watch"}},
	{"x", "إكس (تويتر)", []string{"x.com", "twitter.com", "twimg.com", "t.co"}},
	{"youtube", "يوتيوب", []string{"youtube.com", "youtu.be", "ytimg.com", "googlevideo.com", "youtubei.googleapis.com", "youtube-nocookie.com"}},
	{"netflix", "نتفلكس", []string{"netflix.com", "nflxvideo.net", "nflximg.net", "nflxext.com", "nflxso.net"}},
	{"twitch", "تويتش", []string{"twitch.tv", "ttvnw.net", "jtvnw.net", "twitchcdn.net"}},
	{"discord", "ديسكورد", []string{"discord.com", "discord.gg", "discordapp.com", "discordapp.net", "discord.media"}},
	{"roblox", "روبلوكس", []string{"roblox.com", "rbxcdn.com", "rbx.com"}},
	{"steam", "ستيم", []string{"steampowered.com", "steamcommunity.com", "steamstatic.com", "steamcontent.com", "steamserver.net"}},
	{"epic", "إيبك وفورتنايت", []string{"epicgames.com", "epicgames.dev", "fortnite.com", "unrealengine.com"}},
	{"reddit", "ريديت", []string{"reddit.com", "redd.it", "redditstatic.com", "redditmedia.com"}},
	{"telegram", "تيليجرام", []string{"telegram.org", "t.me", "telegram.me", "web.telegram.org"}},
}
