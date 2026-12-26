// Draws the CPU and memory history of a server.
(function () {
  var box = document.getElementById("usage");
  if (!box) return;
  var ramGB = Number(box.dataset.ram) / 1024;
  var hours = 1, data = null, timer = 0;
  var note = box.querySelector(".msg"), rows = box.querySelector("tbody");
  var buttons = document.querySelectorAll("[data-hours]");
  var NS = "http://www.w3.org/2000/svg";

  function num(v, digits) { return v.toLocaleString("de-DE", { minimumFractionDigits: digits, maximumFractionDigits: digits }); }
  var kinds = {
    cpu: { get: function (s) { return s.cpu; }, text: function (v) { return num(v, 0) + " %"; }, peak: function (d) { return d.maxCPU; } },
    mem: { get: function (s) { return s.mem / 1024; }, text: function (v) { return num(v, 1) + " GB"; }, peak: function (d) { return d.maxMem / 1024; } }
  };

  function el(parent, name, attrs, text) {
    var e = document.createElementNS(NS, name);
    for (var k in attrs) e.setAttribute(k, attrs[k]);
    if (text !== undefined) e.textContent = text;
    parent.appendChild(e);
    return e;
  }
  function html(parent, name, text, cls) {
    var e = document.createElement(name);
    if (text !== undefined) e.textContent = text;
    if (cls) e.className = cls;
    parent.appendChild(e);
    return e;
  }
  function clock(t, withDay) {
    var d = new Date(t * 1000);
    var time = d.toLocaleTimeString("de-DE", { hour: "2-digit", minute: "2-digit" });
    return withDay ? d.toLocaleDateString("de-DE", { day: "2-digit", month: "2-digit" }) + " " + time : time;
  }
  // A round step, so that about four lines fit below max.
  function step(max) {
    var p = Math.pow(10, Math.floor(Math.log10(max / 4)));
    return [1, 2, 2.5, 5, 10].map(function (x) { return x * p; }).find(function (x) { return x >= max / 4; });
  }

  function draw(chart) {
    var kind = kinds[chart.dataset.kind], plot = chart.querySelector(".plot"), facts = chart.querySelector("dl");
    var list = data.samples, W = plot.clientWidth, H = 210, left = 52, right = 14, top = 14, bottom = 26;
    plot.textContent = "";
    facts.textContent = "";
    if (!list.length) {
      html(plot, "p", "In diesem Zeitraum lief der Server nicht oder es wurde noch nichts gemessen.", "sub");
      return;
    }
    var last = list[list.length - 1], now = Date.now() / 1000, sum = 0;
    list.forEach(function (s) { sum += kind.get(s); });
    [["Zuletzt", kind.get(last)], ["Mittel", sum / list.length], ["Spitze", kind.peak(data)]].forEach(function (f) {
      var d = html(facts, "div");
      html(d, "dt", f[0]);
      html(d, "dd", kind.text(f[1]));
    });

    var limit = chart.dataset.kind === "mem" ? ramGB : 0;
    var high = Math.max(limit, chart.dataset.kind === "cpu" ? 100 : 0.4);
    list.forEach(function (s) { high = Math.max(high, kind.get(s)); });
    var st = step(high), max = Math.ceil(high / st - 1e-9) * st;
    if (limit && max < limit * 1.08) max += st; // room for the name of the limit
    var from = now - hours * 3600;
    function x(t) { return left + (Math.max(t, from) - from) / (now - from) * (W - left - right); }
    function y(v) { return H - bottom - v / max * (H - top - bottom); }

    var svg = el(plot, "svg", { width: W, height: H, role: "img", tabindex: 0,
      "aria-label": chart.querySelector("h3").textContent + ", zuletzt " + kind.text(kind.get(last)) + ", Spitze " + kind.text(kind.peak(data)) });
    for (var v = 0; v <= max + 1e-9; v += st) {
      el(svg, "line", { "class": "grid", x1: left, x2: W - right, y1: y(v), y2: y(v) });
      el(svg, "text", { x: left - 8, y: y(v) + 4, "text-anchor": "end" }, num(v, st % 1 ? 1 : 0));
    }
    // Times on round hours or minutes, in the time zone of the reader.
    var gap = [600, 1800, 3600, 7200, 14400, 21600, 86400, 172800].find(function (g) { return hours * 3600 / g * 70 <= W - left - right; }) || 172800;
    var zone = new Date().getTimezoneOffset() * 60;
    for (var t = Math.ceil((from - zone) / gap) * gap + zone; t < now; t += gap) {
      if (x(t) < left + 16 || x(t) > W - right - 16) continue;
      var day = gap >= 86400;
      el(svg, "text", { x: x(t), y: H - 7, "text-anchor": "middle" }, day ? clock(t, true).slice(0, 6) : clock(t));
    }
    // A pause in the samples is a pause in the line.
    var parts = [], part = null, prev = 0;
    list.forEach(function (s) {
      if (!part || s.t - prev > data.step * 2.5) parts.push(part = []);
      part.push(s);
      prev = s.t;
    });
    parts.forEach(function (p) {
      var line = p.map(function (s) { return x(s.t).toFixed(1) + "," + y(kind.get(s)).toFixed(1); });
      if (p.length > 1) {
        el(svg, "path", { "class": "area", d: "M" + x(p[0].t) + "," + y(0) + "L" + line.join("L") + "L" + x(p[p.length - 1].t) + "," + y(0) + "Z" });
        el(svg, "path", { "class": "line", d: "M" + line.join("L") });
      } else {
        el(svg, "circle", { "class": "dot", cx: x(p[0].t), cy: y(kind.get(p[0])), r: 4 });
      }
    });
    if (limit) {
      el(svg, "line", { "class": "limit", x1: left, x2: W - right, y1: y(limit), y2: y(limit) });
      el(svg, "text", { "class": "name", x: W - right, y: y(limit) - 6, "text-anchor": "end" }, "Grenze " + num(limit, limit % 1 ? 1 : 0) + " GB");
    }

    var hair = el(svg, "line", { "class": "hair", y1: top, y2: H - bottom, visibility: "hidden" });
    var dot = el(svg, "circle", { "class": "dot", r: 5, visibility: "hidden" });
    var tip = html(plot, "div", undefined, "tip"), at = list.length - 1;
    tip.hidden = true;
    function show(i) {
      at = Math.min(Math.max(i, 0), list.length - 1);
      var s = list[at], px = x(s.t);
      hair.setAttribute("x1", px);
      hair.setAttribute("x2", px);
      dot.setAttribute("cx", px);
      dot.setAttribute("cy", y(kind.get(s)));
      hair.setAttribute("visibility", "visible");
      dot.setAttribute("visibility", "visible");
      tip.textContent = "";
      html(tip, "strong", kind.text(kind.get(s)));
      html(tip, "span", clock(s.t, hours > 12) + (limit ? " · Grenze " + num(limit, limit % 1 ? 1 : 0) + " GB" : ""));
      tip.hidden = false;
      tip.style.left = Math.min(Math.max(px - tip.offsetWidth / 2, 0), W - tip.offsetWidth) + "px";
    }
    function hide() {
      hair.setAttribute("visibility", "hidden");
      dot.setAttribute("visibility", "hidden");
      tip.hidden = true;
    }
    svg.addEventListener("pointermove", function (e) {
      var px = e.clientX - svg.getBoundingClientRect().left, best = 0;
      list.forEach(function (s, i) { if (Math.abs(x(s.t) - px) < Math.abs(x(list[best].t) - px)) best = i; });
      show(best);
    });
    svg.addEventListener("pointerleave", hide);
    svg.addEventListener("focus", function () { show(at); });
    svg.addEventListener("blur", hide);
    svg.addEventListener("keydown", function (e) {
      if (e.key === "ArrowLeft") show(at - 1);
      else if (e.key === "ArrowRight") show(at + 1);
      else return;
      e.preventDefault();
    });
  }

  function render() {
    if (!data) return;
    box.querySelectorAll(".chart").forEach(draw);
    rows.textContent = "";
    data.samples.slice().reverse().forEach(function (s) {
      var tr = html(rows, "tr");
      html(tr, "td", clock(s.t, true));
      html(tr, "td", kinds.cpu.text(s.cpu));
      html(tr, "td", kinds.mem.text(s.mem / 1024));
    });
  }
  function load() {
    clearTimeout(timer);
    var asked = hours;
    fetch(box.dataset.src + "?hours=" + hours, { redirect: "error" })
      .then(function (r) { return r.ok ? r.json() : r.text().then(function (t) { throw new Error(t); }); })
      .then(function (d) {
        if (asked !== hours) return;
        data = d;
        note.hidden = true;
        // Do not pull the chart away under the pointer.
        if (!box.querySelector(".tip:not([hidden])")) render();
      })
      .catch(function (e) {
        if (asked !== hours) return;
        note.textContent = "Die Werte ließen sich nicht laden: " + e.message;
        note.hidden = false;
      })
      .finally(function () { if (asked === hours) timer = setTimeout(load, 60000); });
  }
  buttons.forEach(function (b) {
    b.addEventListener("click", function () {
      hours = Number(b.dataset.hours);
      buttons.forEach(function (o) { o.setAttribute("aria-pressed", String(o === b)); });
      load();
    });
  });
  var width = 0;
  new ResizeObserver(function () {
    if (box.clientWidth !== width) { width = box.clientWidth; render(); }
  }).observe(box);
  load();
})();
