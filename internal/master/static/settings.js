// Search in long lists, and sending only the changed settings.
(function () {
  var search = document.querySelector("input[data-filter]");
  if (search) {
    var items = document.querySelectorAll(search.dataset.filter);
    var groups = document.querySelectorAll("details.group");
    var before = null;
    search.addEventListener("input", function () {
      var q = search.value.trim().toLowerCase();
      if (q && !before) before = Array.prototype.map.call(groups, function (g) { return g.open; });
      items.forEach(function (i) {
        var group = i.closest("details");
        var text = i.textContent + " " + (i.dataset.key || "") + " " + (group ? group.querySelector("summary").textContent : "");
        i.hidden = q !== "" && text.toLowerCase().indexOf(q) < 0;
      });
      groups.forEach(function (g, n) {
        g.hidden = q !== "" && !g.querySelector(".f:not([hidden])");
        if (q) g.open = true; else if (before) g.open = before[n];
      });
      if (!q) before = null;
    });
    search.addEventListener("keydown", function (e) { if (e.key === "Enter") e.preventDefault(); });
  }
  var form = document.querySelector("form[data-changed]");
  if (!form) return;
  form.addEventListener("submit", function () {
    form.querySelectorAll("input[name],select[name]").forEach(function (e) {
      var old = e.defaultValue;
      if (e.tagName === "SELECT") old = (e.querySelector("option[selected]") || e.options[0]).value;
      if (e.value === old) e.disabled = true;
    });
  });
  // The browser may show the page again after "back".
  window.addEventListener("pageshow", function () {
    form.querySelectorAll("input[name],select[name]").forEach(function (e) { e.disabled = false; });
  });
})();
