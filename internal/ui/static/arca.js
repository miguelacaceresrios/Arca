// Arca: entrada del arca, latido de la ventana y confirmación antes de desinstalar.
// Sin JS en línea (la política de seguridad lo prohíbe) y sin dependencias.
(function () {
  "use strict";
  var body = document.body;
  var t = body.getAttribute("data-t");

  // La entrada del arca: una vez por sesión (la página se recarga sola mientras busca o instala)
  // y otra vez cada que hacen clic en el arca.
  function intro() {
    body.classList.remove("intro");
    void body.offsetWidth; // reinicia las animaciones
    body.classList.add("intro");
  }
  if (document.querySelector(".hero")) {
    var seen = false;
    try { seen = sessionStorage.getItem("arca-intro") === "1"; sessionStorage.setItem("arca-intro", "1"); } catch (e) {}
    if (!seen) intro();
    var ark = document.getElementById("arca");
    if (ark) ark.addEventListener("click", intro);
  }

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

  // Cerrar los menús desplegables al hacer clic afuera.
  document.addEventListener("click", function (e) {
    document.querySelectorAll("details[open]").forEach(function (d) {
      if (!d.contains(e.target)) d.removeAttribute("open");
    });
  });
})();
