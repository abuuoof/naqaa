import json,sys,datetime as d,random
random.seed(4); now=d.datetime.now(); out={}
B=["pagead2.googlesyndication.com","securepubads.g.doubleclick.net","app-measurement.com","vortex.data.microsoft.com","graph.facebook.net","analytics.tiktok.com","ads.unity3d.com","mc.yandex.ru"]
for i in range(12):
    day=now-d.timedelta(days=i); h=[]
    for x in range(24):
        t=0 if (i==0 and x>now.hour) else int(random.uniform(.6,1.3)*(90 if x<8 else 620)); h.append({"t":t,"b":int(t*random.uniform(.12,.3))})
    s=sum(x["b"] for x in h)
    out[day.strftime("%Y-%m-%d")]={"h":h,"d":{b:int(s*.2/(k+1)) for k,b in enumerate(B)},"s":{"ads":int(s*.6),"adguard":int(s*.2),"windows":int(s*.12),"threats":int(s*.03)}}
json.dump(out,open(sys.argv[1],"w"))
