// The picture on the home page: every dot is a real request this computer just
// made. Blocked ones stop at the membrane, the rest go through.
export function startFlow(canvas) {
  const c = canvas.getContext('2d');
  const still = matchMedia('(prefers-reduced-motion: reduce)').matches;
  let dots = [];
  let w = 0;
  let h = 0;
  let last = 0;
  let glow = 0;
  let on = true;
  const fit = new ResizeObserver(() => {
    const r = canvas.getBoundingClientRect();
    const d = devicePixelRatio || 1;
    [w, h] = [r.width, r.height];
    canvas.width = w * d;
    canvas.height = h * d;
    c.setTransform(d, 0, 0, d, 0, 0);
    if (still) draw(0);
  });
  fit.observe(canvas);

  // The membrane is the bowl of the letter noon, turned towards the traffic.
  const wall = (y) => w * 0.44 - Math.cos(((y / h) * 2 - 1) * 1.15) * w * 0.07;

  function draw(dt) {
    c.clearRect(0, 0, w, h);
    glow = Math.max(0, glow - dt * 1.6);
    c.beginPath();
    for (let y = 24; y <= h - 44; y += 6) c.lineTo(wall(y), y);
    c.strokeStyle = on ? '#eef4f7' : '#eef4f755';
    c.lineWidth = 5 + glow * 3;
    c.lineCap = 'round';
    c.setLineDash(on ? [] : [2, 14]);
    c.stroke();
    c.setLineDash([]);
    c.font = '13px Plex, sans-serif';
    c.direction = 'ltr';
    for (const p of dots) {
      p.t += dt;
      const stop = wall(p.y) + 12;
      if (p.blocked && p.x <= stop) {
        if (!p.hit) {
          p.hit = p.t;
          glow = 1;
        }
        p.x = stop;
        const age = p.t - p.hit;
        c.globalAlpha = Math.max(0, 1 - age / 1.9);
        c.fillStyle = '#ff7a57';
        c.fillRect(p.x - 5, p.y - 5, 10, 10);
        if (p.label) {
          c.fillStyle = '#ffd9cd';
          c.textAlign = 'left';
          c.fillText(p.host, p.x + 14, p.y + 4, w - p.x - 24);
        }
        p.dead = age > 1.9;
      } else {
        p.x -= p.v * dt;
        c.globalAlpha = Math.min(1, p.t * 3, Math.max(0, p.x / 60));
        c.fillStyle = p.blocked ? '#ff7a57' : '#7fd0e6';
        c.beginPath();
        c.arc(p.x, p.y, p.blocked ? 5 : 4, 0, 7);
        c.fill();
        p.dead = p.x < 0;
      }
      c.globalAlpha = 1;
    }
    dots = dots.filter((p) => !p.dead);
  }

  let raf = 0;
  const tick = (now) => {
    draw(Math.min(0.05, (now - last) / 1000));
    last = now;
    raf = requestAnimationFrame(tick);
  };
  if (!still) raf = requestAnimationFrame(tick);

  let lane = 0;
  return {
    add(events) {
      if (still || !w) return;
      for (const e of events.slice(-14)) {
        if (dots.length > 60) return;
        let lanes = Math.max(4, Math.floor((h - 90) / 24));
        if (lanes % 5 === 0) lanes--; // so that steps of five visit every lane
        const blocked = e.status === 'blocked';
        // Next lane, skipping those where a name is being shown.
        let y = 0;
        for (let i = 0; i < lanes; i++) {
          lane = (lane + 1) % lanes;
          y = 36 + ((lane * 5) % lanes) * 24;
          if (!dots.some((p) => p.label && p.y === y)) break;
        }
        const label = blocked && !dots.some((p) => p.y === y && (p.label || p.x > w * 0.6)) && dots.filter((p) => p.label).length < 4;
        dots.push({ x: w + Math.random() * 160, y, v: 130 + Math.random() * 70, t: 0, blocked, host: e.host, label });
      }
    },
    set(active) {
      on = active;
      if (still) draw(0);
    },
    stop() {
      cancelAnimationFrame(raf);
      fit.disconnect();
    },
  };
}
