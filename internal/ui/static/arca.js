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

  // Foto de perfil: se sube apenas la eligen.
  document.querySelectorAll("input[data-autosubmit]").forEach(function (i) {
    i.addEventListener("change", function () { if (i.files && i.files.length) i.form.submit(); });
  });

  // ¿Cuál me conviene?: tres pasos en un solo panel. Si ya sabemos el negocio del cliente (un
  // programa instalado o el nombre en Mi cuenta), abre directo en su recomendación.
  var advisor = document.querySelector(".advisor");
  function go(n) {
    if (!advisor) return;
    advisor.querySelectorAll(".apanel").forEach(function (p) { p.hidden = p.getAttribute("data-panel") !== String(n); });
    advisor.querySelectorAll(".stepper li").forEach(function (li) {
      var k = parseInt(li.getAttribute("data-step"), 10);
      li.classList.toggle("on", k === n);
      li.classList.toggle("done", k < n);
    });
    if (n === 1) advisor.classList.remove("suggested");
  }
  function showRec(id) {
    document.querySelectorAll(".rec").forEach(function (r) { r.hidden = r.id !== id; });
  }
  function pickNeed(need) {
    document.querySelectorAll(".need").forEach(function (o) { o.classList.toggle("on", o.getAttribute("data-need") === need); });
    document.querySelectorAll(".opts[data-group]").forEach(function (g) {
      var on = g.getAttribute("data-group") === need;
      g.hidden = !on;
      if (on) {
        document.getElementById("q2").textContent = g.getAttribute("data-q");
        document.getElementById("q2-short").textContent = g.getAttribute("data-short");
      }
    });
    document.querySelectorAll(".col[data-col]").forEach(function (c) { c.classList.toggle("on", c.getAttribute("data-col") === need); });
  }
  document.querySelectorAll(".need[data-need]").forEach(function (b) {
    b.addEventListener("click", function () {
      pickNeed(b.getAttribute("data-need"));
      document.querySelectorAll(".opt[data-rec]").forEach(function (o) { o.classList.remove("on"); });
      go(2);
    });
  });
  document.querySelectorAll(".opt[data-rec]").forEach(function (b) {
    b.addEventListener("click", function () {
      b.parentNode.querySelectorAll(".opt").forEach(function (o) { o.classList.toggle("on", o === b); });
      advisor.classList.remove("suggested");
      showRec(b.getAttribute("data-rec"));
      go(3);
    });
  });
  document.querySelectorAll(".advisor [data-go]").forEach(function (b) {
    b.addEventListener("click", function () { go(parseInt(b.getAttribute("data-go"), 10)); });
  });
  if (advisor) {
    var sug = advisor.getAttribute("data-suggest");
    var opt = sug && advisor.querySelector('.opt[data-rec="' + sug + '"]');
    if (opt) {
      pickNeed("sw");
      opt.classList.add("on");
      advisor.classList.add("suggested");
      showRec(sug);
      go(3);
    }
  }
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
