// Updates the server output without reloading the page.
(function () {
  var box = document.querySelector("pre[data-log]");
  if (!box) return;
  box.scrollTop = box.scrollHeight;
  function poll() {
    fetch(box.dataset.log, { redirect: "error" })
      .then(function (r) { if (!r.ok) throw new Error(r.status); return r.text(); })
      .then(function (t) {
        var atEnd = box.scrollHeight - box.scrollTop - box.clientHeight < 30;
        if (t && t !== box.textContent) {
          box.textContent = t;
          if (atEnd) box.scrollTop = box.scrollHeight;
        }
        setTimeout(poll, 2000);
      })
      .catch(function () { setTimeout(poll, 10000); });
  }
  setTimeout(poll, 2000);
})();
