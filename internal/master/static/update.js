// Loads the page again when an update is done. The master may be away meanwhile.
(function () {
  if (!document.querySelector('[data-wait]')) return;
  async function look() {
    try {
      const r = await fetch('/admin/updates/state');
      if (r.redirected || r.ok && !(await r.json()).busy) {
        location.reload();
        return;
      }
    } catch (e) { /* it restarts */ }
    setTimeout(look, 2000);
  }
  setTimeout(look, 2000);
})();
