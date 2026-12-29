// Loads the page again when an update is done, or when a slave comes or goes.
// The master may be away meanwhile.
(function () {
  const wait = document.querySelector('[data-wait]');
  const list = document.querySelector('[data-online]');
  if (!wait && !list) return;
  const pause = wait ? 2000 : 5000;
  async function look() {
    if (wait || !document.hidden) {
      try {
        const r = await fetch('/admin/updates/state', {signal: AbortSignal.timeout(10000)});
        const s = r.ok && !r.redirected ? await r.json() : {busy: true};
        if (r.redirected || wait && !s.busy || list && s.online !== undefined && s.online !== list.dataset.online) {
          location.reload();
          return;
        }
      } catch (e) { /* it restarts */ }
    }
    setTimeout(look, pause);
  }
  setTimeout(look, pause);
})();
