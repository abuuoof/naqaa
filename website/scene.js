'use strict';
// Both scenes use a perspective projection. Only an on-screen canvas requests animation frames.
window.scene=(()=>{
  const field=document.getElementById('field');
  const lab=document.getElementById('filter');
  const ink=field.getContext('2d'), ctx=lab.getContext('2d');
  const tau=Math.PI*2;
  const clamp=(v,a,b)=>Math.max(a,Math.min(v,b));

  let seed=250;
  const random=()=>{seed=(1664525*seed+1013904223)>>>0;return seed/4294967296};
  const pointer={x:0,y:0,u:0,v:0},camera={x:0,y:0,u:0,v:0};
  let active=false,showHero=false,showLab=false,frame=0,mode=0,lang=0,stamp=0,clock=0,progress=0;
  const particles=Array.from({length:230},()=>({
    phi:random()*tau,y:random()-.5,r:.35+random()*.37,omega:.016+.048*random(),
    size:.5+1.38*random(),light:.1+.65*random(),hot:random()<.14
  }));
  function coords(canvas,ctx,logicalWidth){
    const width=canvas.clientWidth,height=canvas.clientHeight;
    if(!width||!height)return 0;
    const pixelRatio=Math.min(devicePixelRatio||1,2);
    const w=Math.round(width*pixelRatio),h=Math.round(height*pixelRatio);
    if(canvas.width!==w||canvas.height!==h){canvas.width=w;canvas.height=h}
    ctx.setTransform(w/logicalWidth,0,0,w/logicalWidth,0,0);
    const dimension=logicalWidth*h/w;
    ctx.clearRect(0,0,logicalWidth,dimension);
    return dimension;
  }
  function glow(c,x,y,r,rgb,alpha){
    const g=c.createRadialGradient(x,y,0,x,y,r);
    g.addColorStop(0,'rgba('+rgb+','+alpha+')');
    g.addColorStop(1,'rgba('+rgb+',0)');
    c.fillStyle=g;c.fillRect(x-r,y-r,2*r,2*r);
  }
  function dot(c,x,y,r,col){
    c.beginPath();c.arc(x,y,r,0,tau);c.fillStyle=col;c.fill()
  }
  const ice='67,211,255',fire='255,122,55';
  function hero(time){
    const h=coords(field,ink,1800); if(!h)return;
    const w=1000,mid=h*.5;
    const x0=900+pointer.x*20,y0=mid+pointer.y*15;
    ink.globalCompositeOperation='lighter';
    for(const p of particles){
      const phi=p.phi+time*p.omega;
      const x=p.r*Math.cos(phi),z=p.r*Math.sin(phi);
      const k=1.78/(1.78+z);
      const y=p.y+.025*Math.sin(phi*3+time*.2);
      const sx=(x+pointer.x*z*.048)*k,sy=(y+pointer.y*z*.035)*k;
      const dist=Math.hypot(sx,sy*.83);
      const alpha=clamp((dist-.34)*13,0,1)*clamp((.51-Math.abs(sy))*10,0,1)*clamp((.85-Math.abs(sx))*6,0,1)*p.light;
      if(alpha<.01)continue;
      const X=x0+w*sx,Y=y0+w*sy;
      const rgb=p.hot?fire:ice;
      const r=p.size*k;
      if(r>1.5)glow(ink,X,Y,5*r,rgb,alpha*.22);
      dot(ink,X,Y,r,'rgba('+rgb+','+alpha+')');
    }
    // Ribbons travel behind the crest and disperse toward the edge of the page.
    for(let side=-1;side<2;side+=2){
      const power=side===-1?1:.38;
      const fade=ink.createLinearGradient(900+side*325,0,900+side*850,0);
      fade.addColorStop(0,'#00ceff00');fade.addColorStop(.45,'rgba(0,168,255,'+.24*power+')');fade.addColorStop(1,'#007cff00');
      for(let i=0;i<13;i++){
        const point=f=>{
          const z=Math.sin(f*4+i*.14+time*.22)*65;
          const k=1200/(1200+z);
          const x=(353+f*491)*k;
          const y=side===-1?
            18+(i-6)*10-144*Math.sin(f*4.3+i*.1+time*.22)*f-155*f:
            105+Math.sin(6*f+time*.18+i*.083)*54+(i-6)*7-50*f;
          return [900+side*x+pointer.x*z*.13,mid+y*k+pointer.y*z*.16];
        };
        ink.beginPath();
        for(let j=0;j<=45;j++){const q=point(j/45);if(j===0)ink.moveTo(...q);else ink.lineTo(...q)}
        ink.lineWidth=i%3===1?1.75:.83;ink.strokeStyle=fade;ink.stroke();
        if(i%2===0){
          const f=1-(time*(.067+i*.002)+i*.271)%1;
          const q=point(f);const a=Math.sin(f*Math.PI)*power, rgb=i===4?fire:ice;
          glow(ink,q[0],q[1],14,rgb,.55*a);dot(ink,q[0],q[1],2.7,'rgba('+rgb+','+a+')')
        }
      }
    }
    glow(ink,930,mid-150,190,ice,.024+.022*Math.sin(time*1.2));
    glow(ink,940,mid-150,98,fire,.085+.06*Math.sin(time*1.2));
    ink.globalCompositeOperation='source-over';
  }
  function path(points,fill,stroke,width=1){
    ctx.beginPath();points.forEach(([x,y],i)=>i?ctx.lineTo(x,y):ctx.moveTo(x,y));ctx.closePath();
    if(fill){ctx.fillStyle=fill;ctx.fill()}
    if(stroke){ctx.lineWidth=width;ctx.strokeStyle=stroke;ctx.stroke()}
  }
  function drawLab(time){
    const height=coords(lab,ctx,640);if(!height)return;
    const delta=height/2-172;
    const phi=.59+Math.sin(time*.35)*.135+camera.x*.32;
    const pitch=.38+camera.y*.06;
    const turn=Math.cos(phi),rot=Math.sin(phi),cs=Math.cos(pitch),sn=Math.sin(pitch);
    const passed=mode>=2,stage=progress/4.35;
    const accent=passed?ice:fire;
    function project(x,y,z){
      const rx=x*turn-z*rot,rz=z*turn+x*rot;
      const depth=rz*cs-y*sn;
      const k=850/(850-depth);
      return [320+rx*k,167+delta+(y*cs+rz*sn)*k,k];
    }
    function vertices(y,s=1){return [[-97,-76],[97,-76],[97,76],[-97,76]].map(([x,z])=>project(x*s,y,z*s))}
    function plane(y,highlight,middle){
      const col=middle&&!passed&&highlight?fire:ice;
      const top=vertices(y),bottom=vertices(y+11);
      for(const i of [1,2]){
        const j=(i+1)%4;
        path([top[i],top[j],bottom[j],bottom[i]],'rgba('+col+','+(i===1?.22:.10)+')','rgba('+col+',.65)',1.25);
      }
      const g=ctx.createLinearGradient(215,140,460,195);
      g.addColorStop(0,'rgba('+col+',.39)');g.addColorStop(.42,'#0a2441e6');g.addColorStop(1,'rgba('+col+',.28)');
      path(top,g,'rgba('+col+','+(highlight?1:.7)+')',1.8);
      path(vertices(y-1,.92),null,'rgba('+col+',.31)');
      for(let i=0;i<7;i++){
        const v=project(-82+i*7,y-2,59);
        dot(ctx,v[0],v[1],1.25,'rgba('+col+',.78)');
      }
      for(let j=1;j<=2;j++){
        const points=Array.from({length:49},(_,i)=>project(Math.cos(i*tau/48)*18*j,y-1,Math.sin(i*tau/48)*18*j));
        path(points,null,'rgba('+col+','+(highlight?.84:.33)+')',1.35);
      }
      if(highlight){
        const [x,z]=project(0,y,0);
        glow(ctx,x,z,77,col,.3);
      }
    }
    glow(ctx,320,height/2,215,'10,121,209',.15);
    const start=-109;
    const packetY=passed?start+218*clamp(stage/.83,0,1):Math.min(0,start+218*stage/.83);
    const hit=stage>.395;
    const stopped=hit&&!passed;
    const levels=[-105,0,105];
    const layers=lang?['Application','Naqaa DNS','Internet']:['التطبيق','مرشّح نقاء','الإنترنت'];
    function packet(){
      const [x,y]=project(0,packetY-5,0);
      const color=hit?accent:ice;
      glow(ctx,x,y,32,color,.82);
      const g=ctx.createRadialGradient(x-3,y-4,.5,x,y,9);
      g.addColorStop(0,'white');g.addColorStop(.5,'rgb('+color+')');g.addColorStop(1,stopped?'#e44805':'#0081c0');dot(ctx,x,y,8.6,g)
    }
    for(let i=2;i>=0;i--){
      const y=levels[i];
      plane(y,i===0?stage<.2:i===1?hit&&(!passed||stage<.65):passed&&stage>.77,i===1);
      if(i>0){
        for(let j=1;j<12;j++){
          const [x0,y0]=project(0,y-j*8.6,0);
          dot(ctx,x0,y0,1.45,(i===2&&stopped)?'#174064':'#47d8ff80');
        }
      }
      if((packetY>=0 && i===1)||(packetY<0 && i===0))packet();
      const side=i===1?-1:1;
      const xx=320+side*145,yy=project(0,y,0)[1];
      ctx.strokeStyle='#33556d';ctx.lineWidth=1;ctx.beginPath();ctx.moveTo(xx,yy);ctx.lineTo(xx+side*37,yy);ctx.stroke();
      dot(ctx,xx,yy,2.5,i===1&&stopped?'#ff9452':'#44d8ff');
      ctx.font='600 22px Plex, sans-serif';ctx.textAlign='center';ctx.textBaseline='middle';ctx.fillStyle='#cee3f5';
      ctx.direction=lang?'ltr':'rtl';ctx.fillText(layers[i],320+side*240,yy,112);
    }
    if(stopped){
      const [x,y]=project(0,-4,0);
      glow(ctx,x,y,35,fire,.31);
      dot(ctx,x,y,11,'#ff773d');
      ctx.fillStyle='#331808';ctx.fillRect(x-5.5,y-1.4,11,2.8);
    }
  }
  const canRun=()=>active&&(showLab||showHero)&&!document.hidden;
  function queue(){if(canRun()&&!frame) frame=requestAnimationFrame(render)}
  function render(now){
    frame=0;
    if(!canRun())return;
    if(stamp && now-stamp<30){queue();return}
    const dt=Math.min((now-stamp)/1000,.05);stamp=now;clock+=dt;
    for(const p of [pointer,camera]){
      p.x+=(p.u-p.x)*Math.min(1,dt*6);p.y+=(p.v-p.y)*Math.min(1,dt*6)
    }
    if(showHero)hero(clock);
    if(showLab){progress=(progress+dt)%4.35;drawLab(clock)}
    queue();
  }
  const watch=new IntersectionObserver(entries=>{
    for(const entry of entries){
      if(entry.target===field)showHero=entry.isIntersecting;else showLab=entry.isIntersecting
    }
    queue()
  });
  watch.observe(field);watch.observe(lab);
  const refresh=()=>{hero(clock);drawLab(clock);queue()};
  new ResizeObserver(refresh).observe(document.getElementById('hero-art'));
  new ResizeObserver(()=>drawLab(clock)).observe(lab);
  document.fonts.ready.then(refresh);
  document.addEventListener('visibilitychange',queue);
  function move(el,obj){
    el.addEventListener('pointermove',e=>{
      if(!active||e.pointerType==='touch')return;
      const b=el.getBoundingClientRect();
      obj.u=2*(e.clientX-b.left)/b.width-1;obj.v=2*(e.clientY-b.top)/b.height-1;
    },{passive:true});
    el.addEventListener('pointerleave',()=>{obj.u=0;obj.v=0});
  }
  move(document.getElementById('home'),pointer);move(lab,camera);
  return {
    motion(on){active=on;if(!on)progress=4; refresh()},
    request(index,language,restart){mode=index;lang=language;if(restart||!active)progress=active?0:4;drawLab(clock);queue()}
  }
})();
