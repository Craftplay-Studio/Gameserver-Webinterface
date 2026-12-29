// Keeps the state of the servers up to date without loading the page again.
(function () {
  const list = document.getElementById('servers'), hero = document.querySelector('.hero[data-live]');
  if (!list && !hero && !document.querySelector('.loads')) return;
  let timer;

  // --- the overview ---
  let update = () => {};
  if (list && list.querySelector('.card')) {
    const base = list.dataset.base, tools = document.querySelector('.tools'), bar = document.querySelector('.bulk');
    const cards = [...list.querySelectorAll('.card')], search = tools.querySelector('[type=search]'), game = tools.querySelector('select');
    const chips = [...tools.querySelectorAll('.chips button')], none = document.getElementById('none');
    const picks = () => cards.filter(c => c.querySelector('.pick:checked'));
    let kind = '';
    const words = c => (c.querySelector('h3').textContent + ' ' + c.dataset.game + ' ' + c.dataset.id).toLowerCase();
    function filter() {
      const q = search.value.trim().toLowerCase().split(/\s+/);
      let shown = 0;
      for (const c of cards) {
        const ok = (!kind || c.dataset.kind === kind) && (!game.value || c.dataset.game === game.value) && q.every(w => words(c).includes(w));
        c.hidden = !ok;
        if (ok) shown++;
        else c.querySelector('.pick').checked = false; // nobody should stop what they do not see
      }
      none.hidden = shown > 0;
      for (const b of chips) b.querySelector('b').textContent = cards.filter(c => !b.value || c.dataset.kind === b.value).length;
      select();
    }
    function select() {
      const n = picks().length;
      cards.forEach(c => c.classList.toggle('sel', c.querySelector('.pick').checked));
      bar.hidden = !n;
      bar.querySelector('b').textContent = n + ' Server ausgewählt';
    }
    function button(kind) {
      if (kind === 'running') return [['restart', 'Neu starten', ''], ['stop', 'Stoppen', 'r']];
      if (kind === 'stopped' || kind === 'error') return [['start', 'Starten', 'p']];
      return [];
    }
    function buttons(c) {
      const form = c.querySelector('.do');
      if (!form) return;
      form.querySelectorAll('button').forEach(b => b.remove());
      const all = button(c.dataset.kind);
      for (const [value, text, cls] of all) {
        const b = document.createElement('button');
        b.name = 'do'; b.value = value; b.textContent = text; b.className = cls;
        form.append(b);
      }
      if (!all.length) {
        const b = document.createElement('button');
        b.type = 'button'; b.disabled = true; b.textContent = c.dataset.kind === 'away' ? 'Nicht erreichbar' : c.dataset.kind === 'missing' ? 'Nicht installiert' : 'Bitte warten';
        form.append(b);
      }
    }
    async function send(action, chosen) {
      const err = document.getElementById('bulkerr');
      err.hidden = true;
      const body = new URLSearchParams({ do: action });
      for (const c of chosen) {
        body.append('id', c.dataset.id);
        c.dataset.wait = '1';
        c.querySelectorAll('.do button').forEach(b => { b.disabled = true; });
        const st = c.querySelector('.st');
        st.className = 'st w';
        st.textContent = action === 'stop' ? 'Stoppt …' : 'Startet …';
      }
      let text = '', note = '';
      try {
        const r = await fetch(base + '/bulk', { method: 'POST', body, headers: { Accept: 'application/json' }, redirect: 'error' });
        const a = r.ok ? await r.json() : { error: 'Das hat nicht geklappt. Bitte die Seite neu laden.' };
        text = a.error; note = a.note || '';
      } catch (e) { text = 'Keine Verbindung zum Webinterface.'; }
      if (text || note) {
        err.textContent = [text, note].filter(Boolean).join('\n');
        err.className = 'msg pre ' + (text ? 'err' : 'warn');
        err.hidden = false;
      }
      for (const c of chosen) { delete c.dataset.wait; c.dataset.kind = ''; }
      poll();
    }
    update = d => {
      if (d.servers.length !== cards.length) return location.reload();
      document.querySelector('[data-headline]').textContent = d.headline;
      for (const s of d.servers) {
        const c = cards.find(c => c.dataset.id === String(s.id));
        if (!c) return location.reload();
        if (c.dataset.wait) continue;
        const st = c.querySelector('.st'), changed = c.dataset.kind !== s.kind;
        c.dataset.kind = s.kind;
        c.classList.toggle('dim', s.kind !== 'running');
        st.className = 'st ' + s.class;
        st.textContent = s.text;
        const left = c.querySelector('.left');
        left.textContent = s.left;
        left.classList.toggle('mono', s.kind !== 'running');
        c.querySelector('.rest').textContent = s.right;
        c.querySelector('.bar i').style.width = s.percent + '%';
        if (changed) buttons(c);
      }
      filter();
    };
    tools.hidden = false;
    search.addEventListener('input', filter);
    game.addEventListener('change', filter);
    chips.forEach(b => b.addEventListener('click', () => {
      kind = b.value;
      chips.forEach(x => x.setAttribute('aria-pressed', x === b));
      filter();
    }));
    list.addEventListener('change', select);
    list.addEventListener('submit', e => {
      if (!e.target.matches('.do') || !e.submitter) return;
      e.preventDefault();
      send(e.submitter.value, [e.target.closest('.card')]);
    });
    bar.addEventListener('click', e => {
      const b = e.target.closest('button');
      if (!b) return;
      const chosen = picks();
      chosen.forEach(c => { c.querySelector('.pick').checked = false; });
      select();
      if (b.value) send(b.value, chosen.filter(c => c.querySelector('.do') && c.dataset.kind && button(c.dataset.kind).some(x => x[0] === b.value)));
    });
    filter();
  }

  // --- the page of one server ---
  const typing = () => [...document.querySelectorAll('main input, main textarea, main select')].some(e =>
    e.type === 'checkbox' ? e.checked !== e.defaultChecked : e.tagName === 'SELECT' ? [...e.options].some(o => o.selected !== o.defaultSelected && [...e.options].some(x => x.defaultSelected)) : e.type !== 'hidden' && e.value !== e.defaultValue);
  if (hero) update = d => {
    const s = d.servers[0];
    if (!s) return;
    const calm = !typing() && !document.activeElement.matches('main input, main textarea');
    if (s.kind !== hero.dataset.kind && calm || hero.dataset.count !== undefined && s.players !== Number(hero.dataset.count) && calm) return location.reload();
    const st = hero.querySelector('.st');
    st.className = 'st ' + s.class;
    st.textContent = s.text;
    const now = document.getElementById('now');
    if (now && (s.cpu !== '–' || s.kind !== 'running')) { // older slaves only know the last minute
      now.dataset.fresh = '1';
      now.querySelector('[data-v=cpu]').textContent = s.cpu;
      now.querySelector('[data-v=mem]').textContent = s.mem;
    }
    const count = document.querySelector('[data-players]');
    if (count) {
      count.textContent = s.count;
      count.closest('.box').querySelector('.bar i').style.width = s.full + '%';
    }
  };

  // --- how busy the slaves are ---
  function show(slaves) {
    const loads = document.querySelector('.loads');
    if (!loads) return;
    for (const s of slaves) {
      const box = loads.querySelector('[data-slave="' + s.id + '"]');
      if (!box) continue;
      const st = box.querySelector('.st');
      st.className = 'st ' + (s.up ? 'ok' : 'bad');
      st.textContent = s.up ? 'Verbunden' : 'Nicht erreichbar';
      for (const b of s.bars) {
        const row = box.querySelector('[data-k=' + b.key + ']');
        row.classList.toggle('hot', b.hot);
        row.querySelector('.hint').textContent = b.text;
        row.querySelector('.bar i').style.width = b.percent + '%';
      }
    }
  }

  const mark = document.querySelector('.live'), src = list ? list.dataset.base + '/live' : hero ? hero.dataset.live : '/admin/live';
  if (mark) mark.hidden = false;
  async function poll() {
    clearTimeout(timer);
    if (!document.hidden) {
      try {
        const r = await fetch(src, { redirect: 'error', signal: AbortSignal.timeout(20000) });
        if (!r.ok) throw new Error(r.status);
        const d = await r.json();
        update(d);
        if (d.slaves) show(d.slaves);
        if (mark) { mark.className = 'live'; mark.textContent = 'Live'; }
      } catch (e) {
        if (mark) { mark.className = 'live off'; mark.textContent = 'Keine Verbindung'; }
      }
    }
    clearTimeout(timer);
    timer = setTimeout(poll, 5000);
  }
  timer = setTimeout(poll, 3000);
  document.addEventListener('visibilitychange', () => { if (!document.hidden) poll(); });
})();
