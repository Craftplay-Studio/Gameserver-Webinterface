// Shows the screen of a server and sends clicks and keys to it.
(function () {
  var box = document.getElementById("screen");
  if (!box) return;
  var img = box.querySelector("img"), state = document.getElementById("screenstate"), timer, queue = Promise.resolve();
  var keys = { Enter: "Enter", Tab: "Tab", Escape: "Escape", Backspace: "Backspace", Delete: "Delete",
    ArrowUp: "Up", ArrowDown: "Down", ArrowLeft: "Left", ArrowRight: "Right" };

  function load() {
    clearTimeout(timer);
    fetch(box.dataset.src, { redirect: "error" })
      .then(function (r) { if (!r.ok) return r.text().then(function (t) { throw new Error(t); }); return r.blob(); })
      .then(function (b) {
        var reader = new FileReader();
        reader.onload = function () { img.src = reader.result; state.textContent = ""; };
        reader.readAsDataURL(b);
        timer = setTimeout(load, 1000);
      })
      .catch(function (e) { state.textContent = e.message; timer = setTimeout(load, 4000); });
  }

  // One after the other, so that the letters keep their order.
  function send(what) {
    queue = queue.then(function () {
      return fetch(box.dataset.src, { method: "POST", redirect: "error", headers: { "Content-Type": "application/json" }, body: JSON.stringify(what) });
    }).then(function (r) {
      if (!r.ok) return r.text().then(function (t) { throw new Error(t); });
      clearTimeout(timer);
      timer = setTimeout(load, 150);
    }).catch(function (e) { state.textContent = e.message; });
  }

  function click(e, more) {
    var r = img.getBoundingClientRect();
    send(Object.assign({ x: Math.round((e.clientX - r.left) * 1024 / r.width), y: Math.round((e.clientY - r.top) * 768 / r.height), button: 1 }, more));
  }
  img.addEventListener("click", function (e) { box.focus(); if (e.detail < 2) click(e); });
  img.addEventListener("dblclick", function (e) { click(e); });
  img.addEventListener("contextmenu", function (e) { e.preventDefault(); click(e, { button: 3 }); });
  box.addEventListener("keydown", function (e) {
    if (e.ctrlKey || e.metaKey || e.altKey && !e.getModifierState("AltGraph")) return;
    if (e.key === "Tab" && e.shiftKey) return; // the way out for the keyboard
    if (keys[e.key]) send({ key: keys[e.key] });
    else if (Array.from(e.key).length === 1) send({ text: e.key });
    else return;
    e.preventDefault();
  });
  box.addEventListener("paste", function (e) {
    var t = (e.clipboardData || { getData: function () { return ""; } }).getData("text").trim();
    if (t) send({ text: t.slice(0, 500) });
    e.preventDefault();
  });
  document.getElementById("screentext").addEventListener("submit", function (e) {
    e.preventDefault();
    if (this.text.value) send({ text: this.text.value });
    this.text.value = "";
  });
  document.getElementById("screenkeys").addEventListener("click", function (e) {
    if (e.target.dataset.key) send({ key: e.target.dataset.key });
  });
  load();
})();
