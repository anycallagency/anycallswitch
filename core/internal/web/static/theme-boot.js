/* theme-boot.js: runs in <head> before the first paint (staff panel, customer portal, both sign-in pages), so the saved
   light/dark choice and colour theme never flash. Only CSSOM and data attributes: the CSP allows no inline style.
   The preset colours match THEMES in core.js. */
(function () {
  try {
    var d = document.documentElement, ls = window.localStorage;
    var light = ls.getItem("acs-theme") === "light";
    if (light) d.dataset.theme = "light";
    var P = { ocean: ["#38bdf8", "#0284c7"], emerald: ["#34d399", "#059669"], rose: ["#fb7185", "#e11d48"] };
    var id = ls.getItem("acs-accent"), c = P[id] && P[id][light ? 1 : 0];
    if (!c) return;
    var r = parseInt(c.slice(1, 3), 16), g = parseInt(c.slice(3, 5), 16), b = parseInt(c.slice(5, 7), 16);
    d.dataset.accent = id;
    d.style.setProperty("--accent", c);
    d.style.setProperty("--accent-soft", "rgba(" + r + ", " + g + ", " + b + ", .12)");
    d.style.setProperty("--accent-line", "rgba(" + r + ", " + g + ", " + b + ", .32)");
    d.style.setProperty("--accent-ink", "#0a0a0a");
  } catch (e) { /* private mode: defaults */ }
})();
