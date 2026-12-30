(function () {
  var STORAGE_KEY = "equilens-theme";
  var root = document.documentElement;

  function preferred() {
    var saved = localStorage.getItem(STORAGE_KEY);
    if (saved === "light" || saved === "dark") return saved;
    return window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches
      ? "dark"
      : "light";
  }

  function apply(theme) {
    root.setAttribute("data-theme", theme);
    var btn = document.getElementById("theme-toggle");
    if (btn) {
      btn.textContent = theme === "dark" ? "Light" : "Dark";
      btn.setAttribute("aria-label", "Switch to " + (theme === "dark" ? "light" : "dark") + " theme");
    }
  }

  apply(preferred());

  document.addEventListener("DOMContentLoaded", function () {
    apply(root.getAttribute("data-theme") || preferred());
    var btn = document.getElementById("theme-toggle");
    if (btn) {
      btn.addEventListener("click", function () {
        var next = root.getAttribute("data-theme") === "dark" ? "light" : "dark";
        localStorage.setItem(STORAGE_KEY, next);
        apply(next);
      });
    }

    var links = Array.prototype.slice.call(document.querySelectorAll(".toc a[href^='#']"));
    if (!links.length || !("IntersectionObserver" in window)) return;
    var map = {};
    links.forEach(function (a) {
      map[a.getAttribute("href").slice(1)] = a;
    });
    var io = new IntersectionObserver(
      function (entries) {
        entries.forEach(function (entry) {
          if (entry.isIntersecting && map[entry.target.id]) {
            links.forEach(function (a) { a.classList.remove("active"); });
            map[entry.target.id].classList.add("active");
          }
        });
      },
      { rootMargin: "-20% 0px -70% 0px" }
    );
    Object.keys(map).forEach(function (id) {
      var el = document.getElementById(id);
      if (el) io.observe(el);
    });
  });

  document.addEventListener("DOMContentLoaded", function () {
    var linuxBtn = document.getElementById("dl-linux");
    var winBtn = document.getElementById("dl-windows");
    if (!linuxBtn && !winBtn) return;
    fetch("https://api.github.com/repos/doguhanniltextra/Equilens/releases/latest")
      .then(function (r) { return r.ok ? r.json() : null; })
      .then(function (rel) {
        if (!rel || !Array.isArray(rel.assets)) return;
        rel.assets.forEach(function (asset) {
          if (linuxBtn && /linux_amd64\.tar\.gz$/i.test(asset.name)) {
            linuxBtn.href = asset.browser_download_url;
          }
          if (winBtn && /windows_amd64\.zip$/i.test(asset.name)) {
            winBtn.href = asset.browser_download_url;
          }
        });
      })
      .catch(function () {});
  });
})();
