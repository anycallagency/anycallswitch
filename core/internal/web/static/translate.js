/* translate.js: the Google Website Translate button, shared by the staff panel and the customer portal (both shells
   and both sign-in pages). Loaded after core.js.
   - Nothing loads from Google until someone opens the button and picks a language. Once a language is chosen (Google
     sets the googtrans cookie), later pages load Google by themselves and come up translated.
   - "Show original" clears the cookie and reloads.
   - Admin Settings → General → "Google Translate button" turns it off; /api/brand says translate:false, there is no
     button, and the server's Content-Security-Policy stays 'self'.
   - Our data stays as it is: numbers, money, codes, prefixes, usernames, IPs, the brand and the search box are marked
     notranslate as they are drawn (one MutationObserver, so module code needs no change).
   - Google's banner iframe and the page shove it adds are hidden with inline !important styles on a MutationObserver:
     Google's stylesheet loads after ours, so a CSS rule alone loses.
   Google rewrites text into <font> wrappers. Our pages redraw with replaceChildren / textContent, which never throw on
   that; the removeChild / insertBefore guard below covers any code that removes one node it kept a reference to. */
"use strict";
const acsTranslate = (() => {
  const SRC = "https://translate.google.com/translate_a/element.js?cb=acsGtInit";
  // what Google must leave alone: our data, not our labels
  const KEEP = [".mono", "code", "pre", "kbd", "samp", ".num", "td.num", ".k-val", ".money", ".brand", ".mobile-brand", ".brandname", ".hsearch",
    ".avatar", ".profile b", ".fpill-t .mono", ".secret", ".sv.mono", ".theme-chip", ".gt-pop", ".live-chip", ".schip b", "input", "textarea", "select:not(.goog-te-combo)",
    "[data-notranslate]"].join(",");
  let on = null, loading = false, ready = false, guard = false, watching = false;
  const holder = () => {
    let el = document.getElementById("gt-holder");
    if (!el) {
      el = document.createElement("div"); el.id = "gt-holder"; el.className = "gt-holder notranslate"; el.setAttribute("translate", "no");
      document.body.append(el);
    }
    return el;
  };
  // Google's select lives in one mount node: in the popover while it is open, in the hidden holder otherwise (a popover
  // closed by a click outside takes it out of the page; the next call puts it back)
  let MOUNT = null;
  const mount = () => {
    if (!MOUNT) { MOUNT = document.createElement("div"); MOUNT.id = "google_translate_element"; }
    if (!MOUNT.isConnected) holder().append(MOUNT);
    return MOUNT;
  };
  // the language Google is showing, from its cookie ("/en/ar" → "ar"); "" for the original
  const chosen = () => {
    const m = /(?:^|;\s*)googtrans=([^;]*)/.exec(document.cookie);
    const v = m ? decodeURIComponent(m[1]).split("/").filter(Boolean) : [];
    return v.length === 2 && v[1] !== v[0] ? v[1] : "";
  };
  // a table cell is data (a name, a plan, a number) unless it holds a status badge or a button: those are our labels
  const dataCell = (td) => { if (!td.querySelector(".badge, button, .btn, [role=switch], .rmenu")) td.classList.add("notranslate"); };
  function keepData(root) {
    if (!root || root.nodeType !== 1) return;
    if (root.matches(KEEP)) { root.classList.add("notranslate"); return; }
    root.querySelectorAll(KEEP).forEach((n) => n.classList.add("notranslate"));
    if (root.tagName === "TD") dataCell(root); else root.querySelectorAll("td").forEach(dataCell);
  }
  function hideChrome() {
    document.querySelectorAll("iframe.skiptranslate, .goog-te-banner-frame, #goog-gt-tt, .goog-te-balloon-frame").forEach((f) => f.style.setProperty("display", "none", "important"));
    for (const el of [document.documentElement, document.body]) {
      if (!el) continue;
      if (el.style.top) el.style.setProperty("top", "0px", "important");
      if (el.style.marginTop) el.style.setProperty("margin-top", "0px", "important");
    }
    const combo = document.querySelector("#google_translate_element select");
    if (combo && combo.options.length && combo.options[0].value === "" && combo.options[0].text !== "English") combo.options[0].text = "English";
  }
  function watch() {
    if (watching) return;
    watching = true;
    keepData(document.body);
    let pend = false;
    new MutationObserver((recs) => {
      for (const r of recs) r.addedNodes.forEach(keepData);
      if (pend) return;
      pend = true;
      requestAnimationFrame(() => { pend = false; hideChrome(); });
    }).observe(document.documentElement, { childList: true, subtree: true, attributes: true, attributeFilter: ["style", "class"] });
  }
  function domGuard() {
    if (guard) return;
    guard = true;
    const rm = Node.prototype.removeChild, ins = Node.prototype.insertBefore;
    Node.prototype.removeChild = function (child) { return child && child.parentNode !== this ? child : rm.apply(this, arguments); };
    Node.prototype.insertBefore = function (node, ref) { return ref && ref.parentNode !== this ? node : ins.apply(this, arguments); };
  }
  window.acsGtInit = () => {
    try {
      // the default layout is Google's own language <select> (themed in app.css); SIMPLE draws a link gadget with no select
      new google.translate.TranslateElement({ pageLanguage: "en", autoDisplay: false }, "google_translate_element");
      ready = true;
    } catch { /* Google not reachable: the page stays in English */ }
    hideChrome();
    document.dispatchEvent(new Event("acs-gt-ready"));
  };
  function load() {
    if (!on || loading) return;
    loading = true;
    domGuard(); watch(); mount();
    const sc = document.createElement("script");
    sc.src = SRC; sc.async = true;
    sc.onerror = () => { loading = false; document.dispatchEvent(new Event("acs-gt-failed")); };
    document.head.append(sc);
  }
  function showOriginal() {
    const gone = "googtrans=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/";
    const host = location.hostname, parts = host.split(".");
    document.cookie = gone;
    document.cookie = `${gone}; domain=${host}`;
    for (let i = 0; i < parts.length - 1; i++) document.cookie = `${gone}; domain=.${parts.slice(i).join(".")}`;
    location.reload();
  }
  /* button(): the header button (or null when the owner turned it off). It opens a small popover holding Google's
     language select; the first open loads Google. */
  function button(cls = "hbtn") {
    if (!on) return null;
    const b = h("button", { class: cls + " gt-btn notranslate", type: "button", translate: "no", "aria-haspopup": "dialog", "aria-expanded": "false",
      "aria-label": "Translate this page", title: "Translate this page" }, icon("l-globe"), chosen() ? h("span", { class: "gt-code" }, chosen().toUpperCase()) : null);
    b.onclick = (e) => {
      e.stopPropagation();
      if (b.getAttribute("aria-expanded") === "true") { document.querySelector(".rmenu.gt-pop")?.close?.(); return; }
      const note = h("p", { class: "gt-note" }, ready ? "Pick a language. Google translates the labels; numbers and money stay as they are." : "Loading Google's languages…");
      const box = h("div", { class: "gt-box" });
      const pop = h("div", { class: "rmenu gt-pop notranslate", role: "dialog", "aria-label": "Translate this page", translate: "no" },
        h("div", { class: "rmenu-h" }, "Translate"), box, note,
        chosen() ? h("button", { class: "rmenu-item", type: "button", onclick: showOriginal }, icon("l-refresh"), h("span", {}, "Show original (English)")) : null,
        h("p", { class: "gt-fine" }, "Page text is sent to Google to translate it."));
      box.append(mount());
      const close = openPop(b, pop, 240);
      pop.close = () => { close(); mount(); };
      const onReady = () => { note.textContent = "Pick a language. Google translates the labels; numbers and money stay as they are."; };
      const onFail = () => { note.textContent = "Google Translate could not be reached. The page stays in English."; };
      document.addEventListener("acs-gt-ready", onReady, { once: true });
      document.addEventListener("acs-gt-failed", onFail, { once: true });
      load();
    };
    return b;
  }
  /* setEnabled(brand.translate): called by each shell once /api/brand is read. A language chosen earlier loads Google
     at once, so the page comes up translated. */
  function setEnabled(v) {
    on = v !== false;
    if (on && chosen()) load();
  }
  return { button, setEnabled, chosen, showOriginal, get loaded() { return ready; } };
})();
