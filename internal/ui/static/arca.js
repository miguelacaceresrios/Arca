// Arca: latido de la ventana, espera de la actualización y confirmación antes de desinstalar.
// Sin JS en línea (la política de seguridad lo prohíbe) y sin dependencias.
(function () {
  "use strict";
  var body = document.body;
  var t = body.getAttribute("data-t");

  // Página de espera de la actualización: consulta hasta que responda la versión nueva.
  var wait = document.querySelector("[data-wait]");
  if (wait) {
    var from = wait.getAttribute("data-wait"), tries = 0;
    var timer = setInterval(function () {
      tries++;
      fetch("/healthz", { cache: "no-store" }).then(function (r) { return r.text(); }).then(function (txt) {
        // Versión nueva arriba, o (pasados unos segundos) la anterior de vuelta si la nueva falló.
        if (txt.indexOf("arca ok ") === 0 && (txt.slice(8) !== from || tries >= 5)) { clearInterval(timer); location.href = "/"; }
      }).catch(function () {});
      if (tries === 40) {
        var st = document.getElementById("estado");
        if (st) st.textContent = "Está tardando más de lo normal. Si no vuelve, cierra esta ventana y abre Arca de nuevo.";
      }
    }, 1000);
  }

  function beat() {
    var data = new URLSearchParams();
    data.set("t", t);
    fetch("/latido", { method: "POST", body: data, credentials: "same-origin" }).catch(function () {});
  }
  beat();
  setInterval(beat, 20000);

  document.addEventListener("submit", function (e) {
    var msg = e.target.getAttribute("data-confirm");
    if (msg && !window.confirm(msg)) { e.preventDefault(); return; }
    var b = e.target.querySelector("button");
    if (b) setTimeout(function () { b.disabled = true; }, 0);
  });

  // Copiar el código del equipo (para pegarlo en WhatsApp o en un correo).
  document.addEventListener("click", function (e) {
    var b = e.target.closest("[data-copy]");
    if (!b) return;
    var el = document.getElementById(b.getAttribute("data-copy"));
    if (!el || !navigator.clipboard) return;
    navigator.clipboard.writeText(el.textContent.trim()).then(function () {
      var old = b.textContent;
      b.textContent = "Copiado";
      setTimeout(function () { b.textContent = old; }, 1600);
    }).catch(function () {});
  });

  // Cerrar los menús desplegables al hacer clic afuera.
  document.addEventListener("click", function (e) {
    document.querySelectorAll("details.more[open]").forEach(function (d) {
      if (!d.contains(e.target)) d.removeAttribute("open");
    });
  });

  // Programas: uno abierto a la vez.
  document.querySelectorAll("details.ed").forEach(function (d) {
    d.addEventListener("toggle", function () {
      if (!d.open) return;
      document.querySelectorAll("details.ed[open]").forEach(function (o) { if (o !== d) o.open = false; });
    });
  });

  // ¿Cuál me conviene?: paso 1 elige qué necesitas, paso 2 muestra sus opciones.
  function showRec(id) {
    document.querySelectorAll(".rec").forEach(function (r) { r.hidden = r.id !== id; });
    var empty = document.getElementById("rec-empty");
    if (empty) empty.hidden = !!id;
  }
  var needs = document.querySelectorAll(".opt[data-need]");
  needs.forEach(function (b) {
    b.addEventListener("click", function () {
      var need = b.getAttribute("data-need");
      needs.forEach(function (o) { o.classList.toggle("on", o === b); });
      var step2 = document.getElementById("step2");
      if (step2) step2.classList.remove("locked");
      document.querySelectorAll(".opts[data-group]").forEach(function (g) {
        var on = g.getAttribute("data-group") === need;
        g.hidden = !on;
        if (on) document.getElementById("q2").textContent = g.getAttribute("data-q");
      });
      document.querySelectorAll(".opt[data-rec]").forEach(function (o) { o.classList.remove("on"); });
      document.querySelectorAll(".col[data-col]").forEach(function (c) { c.classList.toggle("on", c.getAttribute("data-col") === need); });
      showRec("");
    });
  });
  document.querySelectorAll(".opt[data-rec]").forEach(function (b) {
    b.addEventListener("click", function () {
      b.parentNode.querySelectorAll(".opt").forEach(function (o) { o.classList.toggle("on", o === b); });
      showRec(b.getAttribute("data-rec"));
    });
  });
  // "Ver detalles": cambia a la pestaña y abre la fila.
  document.querySelectorAll("[data-tabgo]").forEach(function (a) {
    a.addEventListener("click", function () {
      var t = document.querySelector('.tabs [data-tab="' + a.getAttribute("data-tabgo") + '"]');
      if (t && !t.classList.contains("on")) t.click();
      var d = a.getAttribute("data-open") && document.getElementById(a.getAttribute("data-open"));
      if (d) d.open = true;
    });
  });
  // Pestañas del inicio: Programas / Páginas web / A medida.
  var tabs = document.querySelectorAll(".tabs [data-tab]");
  tabs.forEach(function (b) {
    b.addEventListener("click", function () {
      tabs.forEach(function (x) {
        var on = x === b;
        x.classList.toggle("on", on);
        x.setAttribute("aria-selected", on ? "true" : "false");
        var p = document.getElementById(x.getAttribute("data-tab"));
        if (p) p.hidden = !on;
      });
    });
  });
})();
