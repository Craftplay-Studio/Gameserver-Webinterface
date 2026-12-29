// Keeps the public page up to date and copies addresses.
(function () {
  const box = document.getElementById('public'), live = document.querySelector('.live');
  live.hidden = false;
  if (navigator.clipboard) box.querySelectorAll('.copy').forEach(b => {
    b.hidden = false;
    b.addEventListener('click', async () => {
      try {
        await navigator.clipboard.writeText(b.previousElementSibling.textContent);
        b.textContent = 'Kopiert';
      } catch (e) { b.textContent = 'Geht nicht'; }
      setTimeout(() => { b.textContent = 'Kopieren'; }, 2000);
    });
  });
  async function poll() {
    if (!document.hidden) {
      try {
        const r = await fetch('/status/live', { signal: AbortSignal.timeout(15000) });
        if (r.status === 404) return location.reload();
        if (!r.ok) throw new Error(r.status);
        const d = await r.json(), cards = box.querySelectorAll('.card');
        if (cards.length !== d.servers.length) return location.reload();
        document.getElementById('line').textContent = d.line;
        for (const s of d.servers) {
          const c = box.querySelector('.card[data-id="' + s.id + '"]');
          if (!c) return location.reload();
          const st = c.querySelector('.st');
          c.classList.toggle('dim', !s.online);
          st.className = s.online ? 'st ok' : 'st';
          st.textContent = s.online ? 'Online' : 'Offline';
          c.querySelector('.left').textContent = s.players;
          c.querySelector('.bar i').style.width = s.full + '%';
        }
        live.className = 'live';
        live.textContent = 'Live';
      } catch (e) {
        live.className = 'live off';
        live.textContent = 'Keine Verbindung';
      }
    }
    setTimeout(poll, 15000);
  }
  setTimeout(poll, 15000);
})();
