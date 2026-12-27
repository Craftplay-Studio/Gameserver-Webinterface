// Shows texts with the colors of Trackmania while somebody types.
(function () {
  var code = /\$(?:([0-9a-f]{3})|[lhp]\[[^\]]*\]|([a-z<>])|\$)/gi;
  function draw(field, view) {
    var text = field.value, at = 0, style = {}, m;
    view.hidden = text.indexOf("$") < 0;
    view.textContent = "";
    function add(t) {
      if (!t) return;
      var s = document.createElement("span");
      s.textContent = style.upper ? t.toUpperCase() : t;
      if (style.color) s.style.color = "#" + style.color;
      if (style.o) s.style.fontWeight = "700";
      if (style.i) s.style.fontStyle = "italic";
      if (style.s) s.style.textShadow = "1px 1px 2px #000";
      view.appendChild(s);
    }
    code.lastIndex = 0;
    while ((m = code.exec(text))) {
      add(text.slice(at, m.index));
      at = code.lastIndex;
      var c = (m[2] || "").toLowerCase();
      if (m[0] === "$$") add("$");
      else if (m[1]) style.color = m[1];
      else if (c === "z") style = {};
      else if (c === "g") style.color = "";
      else if (c === "t") style.upper = !style.upper;
      else if (c === "o" || c === "i" || c === "s") style[c] = !style[c];
    }
    add(text.slice(at));
  }
  document.querySelectorAll("[data-tm]").forEach(function (field) {
    var view = document.createElement("div");
    view.className = "tmtext";
    field.after(view);
    field.addEventListener("input", function () { draw(field, view); });
    draw(field, view);
  });
})();
