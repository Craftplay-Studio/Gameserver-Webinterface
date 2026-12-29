// Draws the last hour of a server beside the console.
(function () {
  const box = document.getElementById('now');
  if (!box) return;
  const num = (v, d) => v.toLocaleString('de-DE', { minimumFractionDigits: d, maximumFractionDigits: d });
  const NS = 'http://www.w3.org/2000/svg';
  function draw(kind, samples, step, max) {
    const svg = box.querySelector('svg[data-k=' + kind + ']');
    svg.replaceChildren();
    const end = Date.now() / 1000, x = t => (300 - (end - t) / 12).toFixed(1), y = v => (54 - v / max * 50).toFixed(1);
    let run = [];
    const flush = () => {
      if (run.length > 1) {
        const line = run.map(s => x(s.t) + ' ' + y(s[kind])).join('L');
        for (const [cls, d] of [['area', 'M' + x(run[0].t) + ' 56L' + line + 'L' + x(run[run.length - 1].t) + ' 56Z'], ['line', 'M' + line]]) {
          const p = document.createElementNS(NS, 'path');
          p.setAttribute('class', cls);
          p.setAttribute('d', d);
          svg.append(p);
        }
      }
      run = [];
    };
    for (const s of samples) {
      if (run.length && s.t - run[run.length - 1].t > step * 2.5) flush();
      run.push(s);
    }
    flush();
  }
  async function load() {
    try {
      const r = await fetch(box.dataset.src + '?hours=1');
      if (!r.ok) return;
      const u = await r.json(), all = u.samples || [], ram = Number(box.dataset.ram);
      draw('cpu', all, u.step, Math.max(100, u.maxCPU));
      draw('mem', all, u.step, Math.max(ram, u.maxMem));
      const last = all[all.length - 1];
      if (last && !box.dataset.fresh && Date.now() / 1000 - last.t < 180) {
        box.querySelector('[data-v=cpu]').textContent = num(last.cpu, 0) + ' %';
        box.querySelector('[data-v=mem]').textContent = num(last.mem / 1024, 1) + ' von ' + num(ram / 1024, ram % 1024 ? 1 : 0) + ' GB';
      }
    } catch (e) { /* the next round tries again */ }
  }
  load();
  setInterval(load, 60000);
})();
