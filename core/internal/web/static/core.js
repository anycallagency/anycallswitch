/* Any Call Switch: helpers shared by the staff panel (app.js) and the customer portal (portal.js).
   Plain JavaScript, no build step. Every value from the server is placed with textContent (through h()), never as HTML. */
"use strict";

// ------------------------------------------------------------------ tiny DOM helpers
function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v == null || v === false) continue;
    if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2), v);
    else if (k === "class") el.className = v;
    else if (k === "style" && typeof v === "object") Object.assign(el.style, v); // CSSOM: allowed under the strict CSP
    else if (k === "value") el.value = v;
    else if (k === "checked") el.checked = !!v;
    else if (v === true) el.setAttribute(k, "");
    else el.setAttribute(k, v);
  }
  for (const kid of kids.flat(Infinity)) {
    if (kid == null || kid === false) continue;
    el.append(kid instanceof Node ? kid : String(kid));
  }
  return el;
}
// replaceChildren() turns a null argument into the text "null". Pages build their children with
// "condition ? element : null", so skip empty values here exactly as h() does.
const nativeReplaceChildren = Element.prototype.replaceChildren;
Element.prototype.replaceChildren = function (...kids) {
  return nativeReplaceChildren.apply(this, kids.flat(Infinity).filter((k) => k != null && k !== false));
};
const SVGNS = "http://www.w3.org/2000/svg";
function s(tag, attrs, ...kids) {
  const el = document.createElementNS(SVGNS, tag);
  for (const [k, v] of Object.entries(attrs || {})) if (v != null) el.setAttribute(k, v);
  for (const kid of kids.flat()) if (kid != null) el.append(kid instanceof Node ? kid : document.createTextNode(String(kid)));
  return el;
}
const icons = {
  dash: "M3 13h8V3H3zm0 8h8v-6H3zm10 0h8V11h-8zm0-18v6h8V3z",
  live: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zm0 4a5 5 0 1 1 0 10 5 5 0 0 1 0-10zm0 3a2 2 0 1 0 0 4 2 2 0 0 0 0-4z",
  users: "M16 11a4 4 0 1 0-4-4 4 4 0 0 0 4 4zm-8 0a3 3 0 1 0-3-3 3 3 0 0 0 3 3zm0 2c-2.7 0-8 1.3-8 4v3h8v-3c0-1.2.5-2.3 1.4-3.2A11 11 0 0 0 8 13zm8 0c-2.7 0-8 1.3-8 4v3h16v-3c0-2.7-5.3-4-8-4z",
  phone: "M6.6 10.8a15 15 0 0 0 6.6 6.6l2.2-2.2a1 1 0 0 1 1-.25 11.4 11.4 0 0 0 3.6.57 1 1 0 0 1 1 1V20a1 1 0 0 1-1 1A17 17 0 0 1 3 4a1 1 0 0 1 1-1h3.5a1 1 0 0 1 1 1c0 1.25.2 2.45.57 3.57a1 1 0 0 1-.25 1z",
  trunk: "M4 5h16v4H4zm0 5h16v4H4zm0 5h16v4H4zM6 7h2M6 12h2M6 17h2",
  route: "M6 3a3 3 0 1 0 0 6 3 3 0 0 0 0-6zm12 12a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM6 9v3a4 4 0 0 0 4 4h5",
  rates: "M4 4h16v16H4zM8 8h8M8 12h8M8 16h5",
  cdr: "M5 3h11l3 3v15H5zM8 9h8M8 13h8M8 17h5",
  chart: "M4 20V10m6 10V4m6 16v-7m4 7H2",
  cog: "M19.4 13a7.5 7.5 0 0 0 0-2l2-1.6-2-3.4-2.4 1a7.6 7.6 0 0 0-1.7-1L15 3h-4l-.4 2.6a7.6 7.6 0 0 0-1.7 1l-2.4-1-2 3.4L6.6 11a7.5 7.5 0 0 0 0 2l-2 1.6 2 3.4 2.4-1a7.6 7.6 0 0 0 1.7 1L11 21h4l.4-2.6a7.6 7.6 0 0 0 1.7-1l2.4 1 2-3.4zM13 15a3 3 0 1 1 0-6 3 3 0 0 1 0 6z",
  plus: "M12 5v14M5 12h14",
  menu: "M3 6h18M3 12h18M3 18h18",
  pulse: "M3 12h4l3-7 4 14 3-7h4",
  card: "M3 6h18v12H3zM3 10h18M7 15h4",
  ticket: "M4 7h16v3a2 2 0 0 0 0 4v3H4v-3a2 2 0 0 0 0-4zM14 7v10",
  invoice: "M6 3h12v18l-3-2-3 2-3-2-3 2zM9 8h6M9 12h6M9 16h3",
  wallet: "M3 7h15a3 3 0 0 1 3 3v7a3 3 0 0 1-3 3H3zM3 7l12-4v4M16 14h2",
  globe: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM3 12h18M12 3c3 3.5 3 14.5 0 18M12 3c-3 3.5-3 14.5 0 18",
  health: "M3 12h4l2-4 3 8 2-4h7",
  bell: "M6 16V11a6 6 0 1 1 12 0v5l2 2H4zM10 20a2 2 0 0 0 4 0",
  archive: "M3 4h18v4H3zM5 8v12h14V8M10 12h4",
  shield: "M12 3l8 3v6c0 4.5-3.4 8-8 9-4.6-1-8-4.5-8-9V6z",
  key: "M15 3a6 6 0 1 0 0 12 6 6 0 0 0 0-12zM10 13l-7 7M6 17l2 2",
  list: "M8 6h13M8 12h13M8 18h13M3 6h1M3 12h1M3 18h1",
  logout: "M10 4H4v16h6M14 8l4 4-4 4M18 12H9",
  search: "M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM21 21l-5-5",
  theme: "M12 3a9 9 0 1 0 9 9 7 7 0 0 1-9-9z",
  // Any Call shell icons (stroke, lucide-like)
  "l-dash": "M3 3h7v9H3zM14 3h7v5h-7zM14 12h7v9h-7zM3 16h7v5H3z",
  "l-users": "M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2M9 3a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75",
  "l-phone": "M22 16.9v3a2 2 0 0 1-2.2 2 19.8 19.8 0 0 1-8.6-3.1 19.5 19.5 0 0 1-6-6A19.8 19.8 0 0 1 2.1 4.2 2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.7c.1.9.4 1.8.7 2.7a2 2 0 0 1-.5 2.1L8 9.8a16 16 0 0 0 6 6l1.3-1.3a2 2 0 0 1 2.1-.4c.9.3 1.8.6 2.7.7a2 2 0 0 1 1.7 2z",
  "l-call": "M22 16.9v3a2 2 0 0 1-2.2 2 19.8 19.8 0 0 1-8.6-3.1 19.5 19.5 0 0 1-6-6A19.8 19.8 0 0 1 2.1 4.2 2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.7c.1.9.4 1.8.7 2.7a2 2 0 0 1-.5 2.1L8 9.8a16 16 0 0 0 6 6l1.3-1.3a2 2 0 0 1 2.1-.4c.9.3 1.8.6 2.7.7a2 2 0 0 1 1.7 2zM14.05 2a9 9 0 0 1 8 7.94M14.05 6A5 5 0 0 1 18 10",
  "l-bot": "M12 8V4H8M4 8h16v12H4zM2 14h2M20 14h2M15 13v2M9 13v2",
  "l-msg": "M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z",
  "l-sim": "M6 2h9l5 5v13a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2zM8 12h8v6H8zM12 12v6",
  "l-wallet": "M19 7V4a1 1 0 0 0-1-1H5a2 2 0 0 0 0 4h15a1 1 0 0 1 1 1v4h-3a2 2 0 0 0 0 4h3a1 1 0 0 0 1-1v-2a1 1 0 0 0-1-1M3 5v14a2 2 0 0 0 2 2h15a1 1 0 0 0 1-1v-4",
  "l-receipt": "M4 2v20l2-1 2 1 2-1 2 1 2-1 2 1 2-1 2 1V2l-2 1-2-1-2 1-2-1-2 1-2-1-2 1zM16 8h-6a2 2 0 1 0 0 4h4a2 2 0 1 1 0 4H8M12 17.5v-11",
  "l-upload": "M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4M17 8l-5-5-5 5M12 3v12",
  "l-download": "M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4M7 10l5 5 5-5M12 15V3",
  "l-route": "M6 16a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM18 2a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM9 19h8.5a3.5 3.5 0 0 0 0-7h-11a3.5 3.5 0 0 1 0-7H15",
  "l-fileclock": "M16 22h2a2 2 0 0 0 2-2V7l-5-5H6a2 2 0 0 0-2 2v3M14 2v5h6M2 16a6 6 0 1 0 12 0 6 6 0 0 0-12 0M8 13v3l2 1",
  "l-shield": "M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z",
  "l-shieldalert": "M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10zM12 8v4M12 16h.01",
  "l-listchecks": "M3 17l2 2 4-4M3 7l2 2 4-4M13 6h8M13 12h8M13 18h8",
  "l-badge": "M3.85 8.62a4 4 0 0 1 4.78-4.77 4 4 0 0 1 6.74 0 4 4 0 0 1 4.78 4.78 4 4 0 0 1 0 6.74 4 4 0 0 1-4.77 4.78 4 4 0 0 1-6.75 0 4 4 0 0 1-4.78-4.77 4 4 0 0 1 0-6.76zM9 12l2 2 4-4",
  "l-buoy": "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zM12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM4.93 4.93l4.24 4.24M14.83 14.83l4.24 4.24M14.83 9.17l4.24-4.24M4.93 19.07l4.24-4.24",
  "l-settings": "M12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06A1.65 1.65 0 0 0 4.68 15a1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06A1.65 1.65 0 0 0 9 4.68a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06A1.65 1.65 0 0 0 19.4 9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z",
  "l-globe": "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zM2 12h20M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z",
  "l-sun": "M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41",
  "l-moon": "M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9z",
  "l-x": "M18 6 6 18M6 6l12 12",
  "l-chev": "M6 9l6 6 6-6",
  "l-alert": "M12 9v4M12 17h.01M10.3 3.9 2.4 18a2 2 0 0 0 1.7 3h15.8a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z",
  "l-back": "M14 6l-6 6 6 6",
  "l-home": "M3 10l9-7 9 7v10a2 2 0 0 1-2 2h-4v-7H9v7H5a2 2 0 0 1-2-2z",
  "l-monitor": "M2 3h20v14H2zM8 21h8M12 17v4",
  "l-bell": "M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9M10.3 21a1.94 1.94 0 0 0 3.4 0",
  "l-user": "M19 21v-2a4 4 0 0 0-4-4H9a4 4 0 0 0-4 4v2M12 3a4 4 0 1 0 0 8 4 4 0 0 0 0-8z",
  "l-lock": "M5 11h14v10H5zM7 11V7a5 5 0 0 1 10 0v4",
  "l-logout": "M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9",
  "l-search": "M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM21 21l-4.3-4.3",
  "l-filter": "M3 4h18l-7 8.5V19l-4 2v-8.5z",
  "l-menu": "M4 6h16M4 12h16M4 18h16",
  "l-plus": "M12 5v14M5 12h14",
  "l-refresh": "M3 12a9 9 0 0 1 15.5-6.3L21 8M21 3v5h-5M21 12a9 9 0 0 1-15.5 6.3L3 16M3 21v-5h5",
  "l-columns": "M3 3h18v18H3zM9 3v18M15 3v18",
  "l-edit": "M12 20h9M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4z",
  "l-trash": "M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6M10 11v6M14 11v6",
  "l-external": "M15 3h6v6M10 14 21 3M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6",
  "l-list": "M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01",
  "l-power": "M12 2v10M18.4 6.6a9 9 0 1 1-12.8 0",
  "l-copy": "M9 9h11v11H9zM5 15H4V4h11v1",
};
function icon(name) {
  const fill = ["dash", "live", "users", "phone", "cog"].includes(name);
  return s("svg", { viewBox: "0 0 24 24", "aria-hidden": "true", fill: fill ? "currentColor" : "none", stroke: fill ? "none" : "currentColor", "stroke-width": name.startsWith("l-") ? "1.8" : "2", "stroke-linecap": "round", "stroke-linejoin": "round" }, s("path", { d: icons[name] }));
}
function signalMark(size = 26) {
  // The Any Call ring: amber gradient ring, white centre, three signal bars.
  const id = "acg" + Math.random().toString(36).slice(2, 7);
  return s("svg", { width: size, height: size, viewBox: "0 0 32 32", "aria-hidden": "true" },
    s("defs", {}, s("linearGradient", { id, x1: 0, y1: 0, x2: 1, y2: 1 },
      s("stop", { offset: "0", "stop-color": "#FFD43B" }), s("stop", { offset: ".55", "stop-color": "#F7931E" }), s("stop", { offset: "1", "stop-color": "#EF4136" }))),
    s("circle", { cx: 16, cy: 16, r: 13.2, fill: "#fff", stroke: `url(#${id})`, "stroke-width": 4.6 }),
    s("rect", { x: 10.2, y: 16.5, width: 3, height: 5.5, rx: 1.2, fill: "#F7931E" }),
    s("rect", { x: 14.5, y: 13, width: 3, height: 9, rx: 1.2, fill: "#F7931E" }),
    s("rect", { x: 18.8, y: 9.5, width: 3, height: 12.5, rx: 1.2, fill: "#EF4136" }));
}
function applyBrand(b) {
  if (!b) return;
  applyThemePreset.brand = b;
  if (b.name) document.title = document.title.replace("Any Call Switch", b.title || b.name);
  if (b.favicon_url && /^\/[^/]/.test(b.favicon_url)) {
    let link = document.querySelector('link[rel="icon"]');
    if (!link) { link = document.createElement("link"); link.rel = "icon"; document.head.appendChild(link); }
    link.removeAttribute("type"); link.href = b.favicon_url;
  }
  // accent from the Branding page: only a plain #rrggbb is used, through CSSOM (CSP forbids inline styles, not this)
  if (b.accent && /^#[0-9a-fA-F]{6}$/.test(b.accent)) {
    const r = parseInt(b.accent.slice(1, 3), 16), g = parseInt(b.accent.slice(3, 5), 16), bl = parseInt(b.accent.slice(5, 7), 16);
    const st = document.documentElement.style;
    st.setProperty("--accent", b.accent);
    st.setProperty("--accent-soft", `rgba(${r}, ${g}, ${bl}, .12)`);
    st.setProperty("--accent-line", `rgba(${r}, ${g}, ${bl}, .32)`);
    st.setProperty("--accent-ink", (r * 299 + g * 587 + bl * 114) / 1000 > 140 ? "#0a0a0a" : "#ffffff");
  }
}
/* Colour presets for the top-bar theme picker. Amber is the default (Any Call's look); a preset only swaps the accent. */
const THEMES = [
  { id: "amber", name: "Amber Minimal", dark: "#fbbf24", light: "#d97706" },
  { id: "ocean", name: "Ocean Blue", dark: "#38bdf8", light: "#0284c7" },
  { id: "emerald", name: "Emerald", dark: "#34d399", light: "#059669" },
  { id: "rose", name: "Rose", dark: "#fb7185", light: "#e11d48" },
];
function themePreset() { try { return THEMES.find((t) => t.id === localStorage.getItem("acs-accent")) || THEMES[0]; } catch { return THEMES[0]; } }
function applyThemePreset(id) {
  if (id) try { localStorage.setItem("acs-accent", id); } catch { /* private mode */ }
  const t = themePreset(), st = document.documentElement.style;
  document.documentElement.dataset.accent = t.id;
  if (t.id === "amber") { ["--accent", "--accent-soft", "--accent-line", "--accent-ink"].forEach((k) => st.removeProperty(k)); if (applyThemePreset.brand) applyBrand(applyThemePreset.brand); return; }
  const c = document.documentElement.dataset.theme === "light" ? t.light : t.dark;
  const r = parseInt(c.slice(1, 3), 16), g = parseInt(c.slice(3, 5), 16), b = parseInt(c.slice(5, 7), 16);
  st.setProperty("--accent", c); st.setProperty("--accent-soft", `rgba(${r}, ${g}, ${b}, .12)`); st.setProperty("--accent-line", `rgba(${r}, ${g}, ${b}, .32)`);
  st.setProperty("--accent-ink", "#0a0a0a");
}
/* themePicker(): the "Amber Minimal" chip with swatches; opens a menu of the presets. */
function themePicker() {
  const sw = (t) => h("i", { class: "tp-sw", "data-t": t.id });
  const label = h("span", {}, themePreset().name);
  const btn = h("button", { class: "theme-chip", type: "button", "aria-haspopup": "menu", "aria-expanded": "false", title: "Colour theme" },
    h("span", { class: "tp-sws" }, sw(themePreset())), label, icon("l-chev"));
  btn.onclick = (e) => {
    e.stopPropagation();
    if (btn.getAttribute("aria-expanded") === "true") { document.querySelector(".rmenu")?.close?.(); return; }
    let close = () => {};
    const menu = h("div", { class: "rmenu", role: "menu", "aria-label": "Colour theme" }, h("div", { class: "rmenu-h" }, "Theme"),
      THEMES.map((t) => h("button", { class: "rmenu-item tp-item", type: "button", role: "menuitemradio", "aria-checked": String(t.id === themePreset().id),
        onclick: () => { applyThemePreset(t.id); label.textContent = t.name; btn.querySelector(".tp-sws").replaceChildren(sw(t)); close(); } }, sw(t), h("span", {}, t.name))));
    close = openPop(btn, menu, 190);
  };
  return btn;
}
// theme: dark unless the person chose light
try { const t = localStorage.getItem("acs-theme"); if (t === "light") document.documentElement.dataset.theme = "light"; } catch { /* private mode */ }
function toggleTheme() {
  const root = document.documentElement;
  const light = root.dataset.theme !== "light";
  if (light) root.dataset.theme = "light"; else delete root.dataset.theme;
  try { localStorage.setItem("acs-theme", light ? "light" : "dark"); } catch { /* private mode */ }
  if (themePreset().id !== "amber") applyThemePreset();
}
function sparkline(values, cls = "") {
  const v = values.length ? values : [0];
  const max = Math.max(1, ...v), W = 200, H = 30;
  const pts = v.map((y, i) => [v.length === 1 ? W : (i / (v.length - 1)) * W, H - 2 - (y / max) * (H - 6)]);
  const d = pts.map(([x, y], i) => (i ? "L" : "M") + x.toFixed(1) + " " + y.toFixed(1)).join(" ");
  return s("svg", { class: "spark " + cls, viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: "none", "aria-hidden": "true" },
    s("path", { class: "f", d: d + ` L${W} ${H} L0 ${H} Z` }), s("path", { class: "l", d }));
}

// ------------------------------------------------------------------ formatting
/* Money and time styles. The staff panel calls setMoneyStyle("code") and money reads "1020.43 USD" (code after the
   number, no "$"); times read "2026-12-26 03:20:28" and dates "2026-12-26". The default ("symbol") keeps "$1,020.43". */
const MONEY = { style: "symbol", code: "USD" };
function setMoneyStyle(style, code) { MONEY.style = style === "code" ? "code" : "symbol"; if (code) MONEY.code = String(code).toUpperCase(); }
const fmtMoney = (v, d = 2) => {
  const n = Number(v || 0);
  if (MONEY.style === "code") return (n < 0 && Math.abs(n).toFixed(d) !== (0).toFixed(d) ? "-" : "") + Math.abs(n).toFixed(d) + " " + MONEY.code;
  return (n < 0 ? "-" : "") + "$" + Math.abs(n).toLocaleString(undefined, { minimumFractionDigits: d, maximumFractionDigits: d });
};
const fmtRate = (v) => (MONEY.style === "code" ? Number(v || 0).toFixed(4) + " " + MONEY.code : "$" + Number(v || 0).toFixed(4));
const fmtInt = (v) => Number(v || 0).toLocaleString();
// Phone numbers are shown without a leading "+". noPlus also cleans numbers inside a sentence (older
// money notes hold them); amounts and signs such as "+$5.00" or "+0.002" stay as they are.
const noPlus = (v) => (typeof v === "string" ? v.replace(/(^|[^\w+.:])\+(?=\d{6,15}(?![\d.]))/g, "$1") : v);
const phoneNum = (n) => String(n ?? "").trim().replace(/^\+(?=[\d(])/, "");
const pad2 = (n) => String(n).padStart(2, "0");
/* The switch's time zone (Settings → General → Time zone). Empty until the admin chooses one: times then read in the
   browser's own zone and the server's days are UTC days. setZone(name) is called with /api/brand's "timezone". */
// Browsers still list some places under old names. People search for the names of today, so lists show those.
const ZONE_NOW = { "Africa/Asmera": "Africa/Asmara", "America/Buenos_Aires": "America/Argentina/Buenos_Aires", "America/Catamarca": "America/Argentina/Catamarca",
  "America/Coral_Harbour": "America/Atikokan", "America/Cordoba": "America/Argentina/Cordoba", "America/Godthab": "America/Nuuk", "America/Indianapolis": "America/Indiana/Indianapolis",
  "America/Jujuy": "America/Argentina/Jujuy", "America/Louisville": "America/Kentucky/Louisville", "America/Mendoza": "America/Argentina/Mendoza", "Asia/Calcutta": "Asia/Kolkata",
  "Asia/Katmandu": "Asia/Kathmandu", "Asia/Rangoon": "Asia/Yangon", "Asia/Saigon": "Asia/Ho_Chi_Minh", "Atlantic/Faeroe": "Atlantic/Faroe", "Europe/Kiev": "Europe/Kyiv",
  "Pacific/Enderbury": "Pacific/Kanton", "Pacific/Ponape": "Pacific/Pohnpei", "Pacific/Truk": "Pacific/Chuuk" };
const zoneNow = (z) => { // an old browser may know only the old name
  if (ZONE_NOW[z]) try { new Intl.DateTimeFormat("en-US", { timeZone: ZONE_NOW[z] }); return ZONE_NOW[z]; } catch { /* keep it */ }
  return z;
};
const browserZone = () => { try { return zoneNow(Intl.DateTimeFormat().resolvedOptions().timeZone || ""); } catch { return ""; } };
const zoneList = () => { try { return Intl.supportedValuesOf("timeZone").map(zoneNow).sort(); } catch { return []; } };
let ZONE = "", zoneFormat = null;
function setZone(name) {
  try {
    zoneFormat = name ? new Intl.DateTimeFormat("en-US", { timeZone: name, hourCycle: "h23", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit" }) : null;
    ZONE = name || "";
  } catch { zoneFormat = null; ZONE = ""; } // a browser that does not know the zone keeps its own
}
// the wall clock of a moment: ["2026", "12", "28", "09", "05", "07"]
const zoneParts = (d) => {
  if (!zoneFormat) return [d.getFullYear(), d.getMonth() + 1, d.getDate(), d.getHours(), d.getMinutes(), d.getSeconds()].map(pad2);
  const p = Object.fromEntries(zoneFormat.formatToParts(d).map((x) => [x.type, x.value]));
  return [p.year, p.month, p.day, p.hour, p.minute, p.second];
};
const isoDay = (d) => zoneParts(d).slice(0, 3).join("-");
const hms = (v) => zoneParts(new Date(v)).slice(3).join(":"); // "09:05:07"
const hhmm = (v) => hms(v).slice(0, 5);
// the server's calendar day a time falls on, to match the days it counts by
const dayKey = (v) => { const d = new Date(v); return ZONE && v && !isNaN(d) && !/^\d{4}-\d{2}-\d{2}$/.test(String(v)) ? isoDay(d) : String(v || "").slice(0, 10); };
// a datetime-local value for a moment, and the moment such a value stands for, in the same zone as every other time
const toLocalInput = (v) => { const d = new Date(v); if (!v || isNaN(d)) return ""; const p = zoneParts(d); return `${p.slice(0, 3).join("-")}T${p[3]}:${p[4]}`; };
const fromLocalInput = (v) => {
  if (!v) return "";
  if (!ZONE) return new Date(v).toISOString();
  const want = Date.parse(v + "Z"); // the wall clock as if it were UTC
  const off = (t) => { const p = zoneParts(new Date(t)); return Date.UTC(p[0], p[1] - 1, p[2], p[3], p[4], p[5]) - Math.floor(t / 1000) * 1000; };
  let t = want - off(want - off(want)); // twice: the first guess may be on the other side of a clock change
  if (toLocalInput(t) !== v.slice(0, 16)) t = want - off(want - 864e5); // an hour the clocks skip: the same time after the change
  return new Date(t).toISOString();
};
const fmtTime = (v) => {
  if (!v) return "";
  const d = new Date(v);
  if (isNaN(d)) return String(v);
  if (MONEY.style === "code") return `${isoDay(d)} ${hms(d)}`;
  return d.toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit", timeZone: ZONE || undefined });
};
const fmtDate = (v) => {
  if (!v) return "";
  if (MONEY.style === "code" && /^\d{4}-\d{2}-\d{2}$/.test(String(v))) return String(v);
  const d = new Date(v);
  if (isNaN(d)) return String(v);
  const plain = ZONE && /^\d{4}-\d{2}-\d{2}(T00:00:00Z)?$/.test(String(v)); // a date without a time is that day in every zone
  if (MONEY.style === "code") return plain ? String(v).slice(0, 10) : isoDay(d);
  return d.toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric", timeZone: plain ? "UTC" : ZONE || undefined });
};
const fmtDur = (sec) => {
  sec = Math.max(0, Math.round(sec || 0));
  const m = Math.floor(sec / 60), ss = String(sec % 60).padStart(2, "0");
  return m >= 60 ? `${Math.floor(m / 60)}:${String(m % 60).padStart(2, "0")}:${ss}` : `${m}:${ss}`;
};
const fmtAgo = (sec) => {
  if (sec < 90) return `${Math.round(sec)} s`;
  if (sec < 5400) return `${Math.round(sec / 60)} min`;
  if (sec < 172800) return `${Math.round(sec / 3600)} h`;
  return `${Math.round(sec / 86400)} days`;
};
const today = () => (ZONE ? isoDay(new Date()) : new Date().toISOString().slice(0, 10));
const daysAgo = (n) => new Date(Date.parse(today()) - n * 864e5).toISOString().slice(0, 10);
const BADGE = { active: "ok", ANSWERED: "ok", paid: "ok", sent: "ok", ok: "ok", good: "ok", "ON-NET": "ok",
  suspended: "err", FAILED: "err", "NO CREDIT": "err", "NO ROUTE": "err", CONGESTION: "err", BLOCKED: "err", failed: "err", bad: "err", cancelled: "",
  BUSY: "warn", "NO ANSWER": "warn", pending: "warn", watch: "warn", warn: "warn", unpaid: "warn" };
function statusBadge(st, label) { return h("span", { class: "badge " + (BADGE[st] ?? "") }, label || st); }
function genSecret(len = 16) {
  const abc = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789";
  const buf = new Uint32Array(len);
  crypto.getRandomValues(buf);
  return Array.from(buf, (x) => abc[x % abc.length]).join("");
}
function debounce(fn, ms) { let t; return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); }; }

// ------------------------------------------------------------------ API
// data: the whole answer of a refusal, for the few that say more than one sentence
class ApiError extends Error { constructor(msg, status, data) { super(msg); this.status = status || 0; this.data = data || null; } }
/* makeApi returns api(method, path, body, raw). raw = true sends body as text/csv; a File or Blob goes as itself. */
function makeApi(base, hooks = {}) {
  return async function api(method, path, body, raw) {
    const opt = { method, credentials: "same-origin", headers: {} };
    if (body !== undefined) {
      if (body instanceof Blob) { opt.body = body; opt.headers["Content-Type"] = body.type || "application/octet-stream"; }
      else if (raw) { opt.body = body; opt.headers["Content-Type"] = "text/csv"; }
      else { opt.body = JSON.stringify(body); opt.headers["Content-Type"] = "application/json"; }
    }
    const res = await fetch(base + path, opt);
    let data = null;
    try { data = await res.json(); } catch { /* empty */ }
    if (res.status === 401 && hooks.unauthorized && !hooks.skip401?.(path)) { hooks.unauthorized(); throw new ApiError("Please sign in."); }
    if (res.status === 403 && data && data.error === "password_change_required" && hooks.passwordChange) { hooks.passwordChange(); throw new ApiError("Change your password first."); }
    if (!res.ok) throw new ApiError((data && data.error) || `Request failed (${res.status}).`, res.status, data);
    return data;
  };
}

function toast(msg, err) {
  const t = h("div", { class: "toast" + (err ? " err" : "") }, msg);
  document.getElementById("toasts").append(t);
  setTimeout(() => t.remove(), err ? 6000 : 3500);
}
/* run(fn, okMsg): a refusal is shown in the open sheet's red banner (the sheet stays open with the input intact),
   or as a toast when no sheet is open. */
async function run(fn, okMsg) {
  try { const r = await fn(); if (okMsg) toast(okMsg); return r; }
  catch (e) {
    if (!e.quiet && !(e instanceof ApiError && /sign in|password first/.test(e.message))) {
      const sheets = document.querySelectorAll(".scrim");
      const top = sheets[sheets.length - 1];
      if (top && top.sheetError && !document.querySelector(".dialog")) top.sheetError(e.message); else toast(e.message, true);
    }
    throw e;
  }
}
/* busy wraps a button handler: disables the button while the work runs and swallows the (already shown) error. */
function busy(fn) {
  return async (e) => {
    const b = e && e.currentTarget;
    if (b) b.disabled = true;
    try { await fn(e); } catch { /* toast already shown */ } finally { if (b && b.isConnected) b.disabled = false; }
  };
}

// ------------------------------------------------------------------ UI kit (Any Call design: table, sheet, dialogs, forms, record page)
// One visual language for every screen. Signatures of table/drawer/form/confirmBox/tabs are unchanged; new options are additive.

/* State blocks, like Any Call's states.tsx. */
function stateEmpty(title, text, action) {
  return h("div", { class: "empty" }, h("b", {}, title || "Nothing here yet."), text ? h("div", { class: "empty-text" }, text) : null, action ? h("div", { class: "empty-act" }, action) : null);
}
function stateLoading(rows = 6, cols = 5) {
  return h("div", { class: "skel", "aria-busy": "true", "aria-live": "polite" },
    Array.from({ length: rows }, () => h("div", { class: "skel-row" }, Array.from({ length: cols }, (_, i) => h("i", { class: "w" + ((i * 7 + rows) % 4) })))));
}
function stateFailed(error, onRetry) {
  return h("div", { class: "empty failed", role: "alert" }, h("b", {}, "Could not load this"), h("div", { class: "empty-text" }, String(error && error.message || error || "")),
    onRetry ? h("div", { class: "empty-act" }, h("button", { class: "btn", type: "button", onclick: onRetry }, "Try again")) : null);
}

/* pageTitle: title (h1) with badges beside it, a short muted description under it, and the buttons on the right.
   No visible breadcrumbs (o.crumbs is accepted and ignored).
   el.setRight(...nodes), el.setBadges(...nodes), el.setTitle(text), el.setSub(text|node|null) (null hides the line). */
function pageTitle(o = {}) {
  const right = h("div", { class: "pt-right" }, o.right || null);
  const badges = h("span", { class: "pt-badges" }, o.badges || null);
  const sub = h("p", { hidden: !o.sub }, o.sub || "");
  const el = h("div", { class: "page-head" },
    h("div", { class: "pt-row" },
      h("div", { class: "pt-main" }, h("div", { class: "pt-title" }, h("h1", {}, o.title || ""), badges), sub),
      right));
  el.setRight = (...nodes) => right.replaceChildren(...nodes);
  el.setTitle = (t) => { el.querySelector("h1").textContent = t || ""; };
  el.setSub = (t) => { sub.hidden = !t; sub.replaceChildren(t || ""); };
  el.setBadges = (...nodes) => badges.replaceChildren(...nodes);
  return el;
}

/* openPop(anchor, menu): shows a fixed popup under the anchor (clamped to the window). Closes on Escape, a click
   outside or a resize. Returns close(). Used by the row "⋯" menu and the Columns menu. */
function openPop(anchor, menu, width = 180) {
  document.querySelectorAll(".rmenu").forEach((m) => m.close ? m.close() : m.remove());
  const r = anchor.getBoundingClientRect();
  const close = () => { menu.remove(); anchor.setAttribute("aria-expanded", "false"); document.removeEventListener("pointerdown", out, true); document.removeEventListener("keydown", esc, true); window.removeEventListener("resize", close); };
  const out = (ev) => { if (!menu.contains(ev.target) && !anchor.contains(ev.target)) close(); };
  const esc = (ev) => { if (ev.key === "Escape") { ev.stopPropagation(); close(); anchor.focus(); } };
  menu.close = close;
  document.body.append(menu);
  const mh = menu.offsetHeight || 200;
  menu.style.setProperty("left", Math.max(8, Math.min(r.right - width, window.innerWidth - width - 10)) + "px");
  menu.style.setProperty("top", Math.max(8, r.bottom + 4 + mh > window.innerHeight ? r.top - mh - 4 : r.bottom + 4) + "px");
  anchor.setAttribute("aria-expanded", "true");
  document.addEventListener("pointerdown", out, true); document.addEventListener("keydown", esc, true); window.addEventListener("resize", close);
  return close;
}

/* rowMenu: the "⋯" button with a popup menu. items: [{label, onSelect, destructive, disabled}] (null entries skipped). */
function rowMenu(items, label = "Row actions") {
  const list = (items || []).filter(Boolean);
  if (!list.length) return null;
  const btn = h("button", { class: "kebab", type: "button", "aria-label": label, "aria-haspopup": "menu", "aria-expanded": "false" }, "⋯");
  btn.onclick = (e) => {
    e.stopPropagation();
    if (btn.getAttribute("aria-expanded") === "true") { document.querySelector(".rmenu")?.close?.(); return; }
    let close = () => {};
    const menu = h("div", { class: "rmenu", role: "menu" }, list.map((m) => h("button", {
      type: "button", role: "menuitem", class: "rmenu-item" + (m.destructive ? " danger" : ""), disabled: m.disabled || null,
      onclick: (ev) => { ev.stopPropagation(); close(); m.onSelect && m.onSelect(); } }, m.icon ? icon(m.icon) : null, m.label)));
    close = openPop(btn, menu, 180);
    menu.querySelector("button:not([disabled])")?.focus();
  };
  return btn;
}

/* Column show/hide, saved per table in localStorage ("acs-cols:<key>"). A column's id is c.id || c.key || c.label. */
const colId = (c) => String(c.id || c.key || c.label || "");
const colStore = {
  get(key) { try { return new Set(JSON.parse(localStorage.getItem("acs-cols:" + key) || "[]")); } catch { return new Set(); } },
  set(key, set) { try { localStorage.setItem("acs-cols:" + key, JSON.stringify([...set])); } catch { /* private mode */ } },
};

/* Tables with a pager fill the window down to the page footer and scroll inside (sticky header). */
function fitTables() {
  const sb = document.querySelector(".statusbar");
  const reserve = (sb ? sb.offsetHeight : 0) + 22;
  document.querySelectorAll(".tcard[data-fit] > .tslot > .table-wrap").forEach((w) => {
    if (window.innerWidth <= 640 || !w.offsetParent || w.closest(".drawer, .dialog")) { w.style.removeProperty("max-height"); return; }
    const foot = w.closest(".tcard").querySelector(":scope > .tpager");
    const top = w.getBoundingClientRect().top + window.scrollY;
    const avail = Math.floor(window.innerHeight - top - (foot ? foot.offsetHeight : 0) - reserve);
    w.style.setProperty("max-height", Math.max(avail, 300) + "px");
  });
}
let fitRaf = 0;
const fitSoon = () => { cancelAnimationFrame(fitRaf); fitRaf = requestAnimationFrame(fitTables); };
window.addEventListener("resize", fitSoon);

/* table(columns, rows, opts)
   columns: {label, key, id, render(r), num, cls, plain, hideBelow:"md"|"lg"|"xl"|"xxl"}
   opts: onRow, select(Set)+onSelect, emptyTitle/emptyText/emptyAction, foot(c), grid, loading, error+onRetry,
         actions: [{label, icon, tone:"crit"|"brand"|"ok", run(r), show(r), disabled(r)|bool, title}] or (r) => [...]
           (up to opts.inlineMax = 5 small outline buttons in the row; the rest go in the "⋯" menu),
         rowMenu(r) -> [{label, onSelect, destructive}] (the "⋯" menu),
         card (return a full table card), columnsKey (adds "Columns ▾", hidden columns saved under that key), fit,
         toolbar {search:{value,placeholder,onInput}, chips:[{label,count,on,onClick}], filters, right, onRefresh, onExport},
         bulk {actions:[{label,onClick,destructive}], onClear},
         pager {offset, size, total, onPage(offset), onSize(n), sizes:[25,50,100,200]}, footNote.
   Money ("1020.43 USD") and times ("2026-12-26 03:20:28") in cells are set mono; an all-money column is right-aligned. */
function table(columns, rows, opts = {}) {
  columns = columns.filter(Boolean);
  const ckey = opts.columnsKey || null;
  const wantCard = opts.card || opts.toolbar || opts.pager || opts.bulk || ckey;
  const hidden = ckey ? colStore.get(ckey) : new Set();
  const inner = () => {
    const cols = columns.filter((c) => !(c.label && hidden.has(colId(c))));
    if (opts.error) return stateFailed(opts.error, opts.onRetry);
    if (opts.loading || !rows) return stateLoading(6, Math.min(cols.length || 1, 6));
    if (!rows.length) return stateEmpty(opts.emptyTitle, opts.emptyText, opts.emptyAction);
    return tableBody(cols, rows, opts);
  };
  if (!wantCard) return inner();
  const slot = h("div", { class: "tslot" }, inner());
  const cols = ckey ? { columns, hidden, onChange: () => { colStore.set(ckey, hidden); slot.replaceChildren(inner()); fitSoon(); } } : null;
  const bar = opts.toolbar || cols ? tableToolbar(opts.toolbar || {}, cols) : null;
  const sel = opts.select;
  const bulk = opts.bulk && sel && sel.size ? h("div", { class: "bulkbar" }, h("b", {}, `${fmtInt(sel.size)} selected`),
    (opts.bulk.actions || []).filter(Boolean).map((a) => h("button", { class: "btn xs" + (a.destructive ? " danger" : ""), type: "button", onclick: a.onClick }, a.label)),
    h("button", { class: "btn xs ghost", type: "button", onclick: opts.bulk.onClear }, "Clear")) : null;
  const card = h("div", { class: "card tcard", "data-fit": opts.fit === false ? null : (opts.fit || opts.pager ? "1" : null) }, bar, bulk, slot, tableFooter(opts, rows));
  fitSoon();
  return card;
}
function tableFooter(opts, rows) {
  const pg = opts.pager, sel = opts.select;
  if (!(pg && pg.total) && !opts.footNote) return null;
  const count = pg && pg.total ? `${fmtInt(pg.offset + 1)}–${fmtInt(Math.min(pg.offset + pg.size, pg.total))} of ${fmtInt(pg.total)}`
    : rows && rows.length ? `${fmtInt(rows.length)} ${rows.length === 1 ? "row" : "rows"}` : "";
  let nav = null;
  if (pg && pg.total) {
    const pages = Math.max(1, Math.ceil(pg.total / pg.size)), at = Math.floor(pg.offset / pg.size) + 1;
    const go = (p) => pg.onPage((Math.min(Math.max(p, 1), pages) - 1) * pg.size);
    const b = (label, aria, p, off) => h("button", { class: "btn xs ghost pg-b", type: "button", "aria-label": aria, disabled: off, onclick: () => go(p) }, label);
    nav = [
      pg.onSize ? h("label", { class: "pg-rows" }, h("span", {}, "Rows"), h("select", { "aria-label": "Rows per page", onchange: (e) => pg.onSize(Number(e.target.value)) },
        [...new Set([...(pg.sizes || [25, 50, 100, 200]), pg.size])].sort((x, y) => x - y).map((n) => h("option", { value: n, selected: n === pg.size }, String(n))))) : null,
      b("First", "First page", 1, at <= 1), b("‹", "Previous page", at - 1, at <= 1),
      h("span", { class: "mono pg-n" }, `Page ${fmtInt(at)} / ${fmtInt(pages)}`),
      b("›", "Next page", at + 1, at >= pages), b("Last", "Last page", pages, at >= pages)];
  }
  return h("div", { class: "tpager" },
    h("span", { class: "mono pg-count" }, count, sel && sel.size ? ` · ${fmtInt(sel.size)} selected` : ""),
    opts.footNote ? h("span", { class: "pg-note" }, opts.footNote) : null, h("span", { class: "flex" }), nav);
}
function tableToolbar(t, cols) {
  let search = null;
  if (t.search) {
    const inp = h("input", { type: "search", value: t.search.value || "", placeholder: t.search.placeholder || "Search…", "aria-label": t.search.placeholder || "Search",
      oninput: t.search.onInput ? debounce(() => t.search.onInput(inp.value), 250) : null });
    search = h("label", { class: "tsearch" }, icon("l-search"), inp);
    search.input = inp;
  }
  // every filter (facet chips, selects, dates, text filters) lives in one "Filters" panel; active ones show as pills
  const fm = filterModel(t);
  let colBtn = null;
  if (cols && cols.columns.some((c) => c.label)) {
    colBtn = h("button", { class: "btn xs", type: "button", "aria-haspopup": "true", "aria-expanded": "false" }, icon("l-columns"), "Columns", icon("l-chev"));
    colBtn.onclick = (e) => {
      e.stopPropagation();
      if (colBtn.getAttribute("aria-expanded") === "true") { document.querySelector(".rmenu")?.close?.(); return; }
      const named = cols.columns.filter((c) => c.label);
      const menu = h("div", { class: "rmenu colmenu", role: "menu", "aria-label": "Show columns" },
        h("div", { class: "rmenu-h" }, "Show columns"),
        named.map((c) => h("label", { class: "rmenu-item chk" }, h("input", { type: "checkbox", checked: !cols.hidden.has(colId(c)), onchange: (ev) => {
          if (!ev.target.checked && named.filter((x) => !cols.hidden.has(colId(x))).length <= 1) { ev.target.checked = true; return; }
          ev.target.checked ? cols.hidden.delete(colId(c)) : cols.hidden.add(colId(c)); cols.onChange();
        } }), h("span", {}, c.label))),
        h("button", { class: "rmenu-item", type: "button", onclick: () => { cols.hidden.clear(); cols.onChange(); menu.querySelectorAll("input").forEach((i) => { i.checked = true; }); } }, "Show all"));
      openPop(colBtn, menu, 200);
    };
  }
  const right = [t.right || null,
    t.onRefresh ? h("button", { class: "btn xs", type: "button", title: "Load the rows again", onclick: t.onRefresh }, icon("l-refresh"), "Refresh") : null,
    colBtn,
    t.onExport ? h("button", { class: "btn xs", type: "button", title: "Download these rows as CSV", onclick: t.onExport }, icon("l-download"), "Export") : null];
  return h("div", { class: "tbar" }, h("div", { class: "tbar-row" }, search, fm.inline, fm.btn, h("div", { class: "tbar-right" }, right)), fm.pills);
}

/* ---------------------------------------------------------------- Filters: our own design (round 3: choose several)
   Toolbar: search, one "Filters (n)" button. The button opens a panel (320px; a bottom sheet on phones) with every
   filter of the list, grouped: Date range (From/To + Today / 7 days / 30 days), the facet list with counts, one
   checkbox list per select filter (a search box above it past 6 options), then the text filters. Changes wait for
   Apply; Esc or a click outside puts them back. Active filters show as removable pills under the toolbar
   ("Plan: Normal Usa, Promo 77 ✕", "Plan: 3 selected ✕" past two … Clear all); the row hides when nothing is active.
   Several values travel as one comma list (plan=3,7): the select keeps them in one hidden option, so page code that
   reads select.value and sends it to the server needs no change. A select whose data-multi is "0", or that has no
   empty "Any" option, stays single-choice (a radio list).
   toolbar.chips [{label,count,on,onClick}] become the facet list. With toolbar.onChips(indexes) the facets are
   checkboxes and Apply calls onChips once with every ticked index (toolbar.chipsAll: the count shown for "none
   ticked"); without it a first chip named "All…" makes the list single-choice. toolbar.filters (selects, inputs,
   labels holding them, a .kchips quick-date group) move into the panel; a .tsearch node stays in the toolbar.
   toolbar.filterLabel names the facet group ("Show" by default); toolbar.inline:true keeps the old inline controls.
   A control's data-flabel sets its pill name; an option's data-count (or select.fcounts() -> Map value→count)
   shows a count beside it. The "off" value of a control is its value when the list first drew it; call
   filterDefault(el, v) before restoring a saved value, and filterSet(el, "3,7") to restore one (old single values
   load as they are). */
const FDEF = new WeakMap();
let FP = null; // the open filter panel
let FREFOCUS = null; // after Apply the list repaints: put focus back on its new Filters button
function filterDefault(el, v) { FDEF.set(el, v ?? fVal(el)); }
const fVal = (el) => (el.type === "checkbox" ? (el.checked ? "1" : "") : el.value);
const fDef = (el) => { if (!FDEF.has(el)) FDEF.set(el, fVal(el)); return FDEF.get(el); };
/* selSet(select, "v1,v2"): several values live in one hidden option (value "v1,v2") whose text is the pill text. */
function selSet(el, v) {
  v = String(v ?? "");
  el.querySelectorAll("option[data-multi]").forEach((o) => o.remove());
  const vals = [...new Set(v.split(",").map((x) => x.trim()).filter(Boolean))];
  if (vals.length > 1 && ![...el.options].some((o) => o.value === v)) {
    const labs = vals.map((x) => [...el.options].find((o) => o.value === x)?.textContent || x);
    el.append(h("option", { value: vals.join(","), hidden: true, "data-multi": "1" }, fSumm(labs)));
    el.value = vals.join(",");
  } else el.value = vals.length === 1 ? vals[0] : v;
}
const fSumm = (labels) => (labels.length > 2 ? `${labels.length} selected` : labels.join(", "));
const fSet = (el, v) => { if (el.type === "checkbox") el.checked = v === "1"; else if (el.tagName === "SELECT" && !el.multiple) selSet(el, v); else el.value = v; };
/* filterSet(el, v): restore a saved filter value ("3,7" for several). filterValues(el): the chosen values as an array. */
const filterSet = (el, v) => fSet(el, v ?? "");
const filterValues = (el) => String(fVal(el) || "").split(",").filter(Boolean);
const fCtls = (n) => (n.matches?.("input,select,textarea") ? [n] : [...(n.querySelectorAll?.("input,select,textarea") || [])]).filter((c) => c.type !== "radio" && c.type !== "button");
function fLabel(el) {
  if (el.dataset.flabel) return el.dataset.flabel;
  const lab = el.closest("label"), sp = lab && lab !== el ? lab.querySelector("span") : null;
  let t = (sp && sp.textContent.trim()) || el.getAttribute("aria-label") || el.placeholder || el.name || "Filter";
  const m = t.match(/^(?:any|all)\s+(.+)$/i);
  if (m) t = m[1];
  return t.charAt(0).toUpperCase() + t.slice(1);
}
const fShown = (el) => (el.tagName === "SELECT" ? (el.selectedOptions[0]?.textContent || el.value) : el.type === "checkbox" ? "Yes" : el.value);
function fFire(el) {
  const text = el.tagName !== "SELECT" && !["checkbox", "date", "datetime-local", "month"].includes(el.type);
  if (text) el.dispatchEvent(new Event("input", { bubbles: true }));
  if (!text || el.onchange) el.dispatchEvent(new Event("change", { bubbles: true }));
}
function fReset(ctls) {
  const changed = ctls.filter((c) => fVal(c) !== fDef(c));
  changed.forEach((c) => fSet(c, fDef(c)));
  changed.forEach(fFire);
}
// a select filter takes several values unless it says data-multi="0" or has no empty "Any" option
const fMulti = (el) => el.dataset.multi !== "0" && [...el.options].some((o) => o.value === "" && !o.dataset.multi);
const fItems = (el) => {
  const counts = typeof el.fcounts === "function" ? el.fcounts() : null;
  const multi = fMulti(el);
  return [...el.options].filter((o) => !o.dataset.multi && !(multi && o.value === ""))
    // a single-choice list keeps its empty "Any" option: it shows the total when the counts carry one, else no count
    .map((o) => ({ value: o.value, label: o.textContent,
      count: counts ? (o.value === "" ? (counts.has("") ? counts.get("") : null) : (counts.get(o.value) ?? 0)) : (o.dataset.count != null ? Number(o.dataset.count) : null) }));
};
const fIsoDay = (n) => { if (ZONE) return daysAgo(n); const d = new Date(); d.setDate(d.getDate() - n); return isoDay(d); };
function filterModel(t) {
  const nodes = [].concat(t.filters || []).flat(Infinity).filter((n) => n instanceof Node);
  if (t.inline) return { inline: nodes, btn: null, pills: null };
  const inline = [], dates = [], quick = [], lists = [], other = [];
  for (const n of nodes) {
    if (n.classList?.contains("tsearch")) inline.push(n);
    else if (n.matches?.('input[type="date"]') || n.querySelector?.('input[type="date"]')) dates.push(n);
    else if (n.classList?.contains("kchips")) quick.push(n);
    else { const c = fCtls(n); if (c.length === 1 && c[0].tagName === "SELECT" && !c[0].multiple) lists.push(c[0]); else other.push(n); }
  }
  const dateCtl = dates.flatMap(fCtls), otherCtl = other.flatMap(fCtls);
  [...dateCtl, ...lists, ...otherCtl].forEach(fDef);
  const chips = (t.chips || []).filter(Boolean);
  const chipMulti = typeof t.onChips === "function";
  const radio = !chipMulti && chips.length > 0 && /^all\b/i.test(chips[0].label);
  const onIdx = chips.findIndex((c) => c.on);
  const gl = t.filterLabel || "Show";
  const pills = [];
  if (dateCtl.some((c) => fVal(c) !== fDef(c))) pills.push({ text: `Dates: ${dateCtl.map(fVal).filter(Boolean).join(" → ")}`, clear: () => fReset(dateCtl) });
  // chips may carry a group ("Status", "Billing"): one section and one pill per group; either value matches inside a
  // group, groups narrow together (the page decides that; listPage and localList do it)
  const groups = [...new Set(chips.map((c) => c.group || gl))];
  const onIdxs = () => chips.map((c, i) => (c.on ? i : -1)).filter((i) => i >= 0);
  if (chipMulti) for (const g of groups) {
    const on = chips.filter((c) => c.on && (c.group || gl) === g);
    if (on.length) pills.push({ text: `${g}: ${fSumm(on.map((c) => c.label))}`, clear: () => t.onChips(onIdxs().filter((i) => (chips[i].group || gl) !== g)) });
  }
  else if (radio) { if (onIdx > 0) pills.push({ text: `${gl}: ${chips[onIdx].label}`, clear: () => chips[0].onClick() }); }
  else chips.forEach((c) => c.on && pills.push({ text: `${gl}: ${c.label}`, clear: () => c.onClick() }));
  for (const c of [...lists, ...otherCtl]) if (fVal(c) !== fDef(c)) pills.push({ text: `${fLabel(c)}: ${fShown(c)}`, clear: () => fReset([c]) });
  if (!dates.length && !quick.length && !lists.length && !other.length && !chips.length) return { inline, btn: null, pills: null };
  const clearAll = () => {
    fReset([...dateCtl, ...lists, ...otherCtl]);
    if (chipMulti) { if (chips.some((c) => c.on)) t.onChips([]); }
    else if (radio) { if (onIdx > 0) chips[0].onClick(); } else chips.forEach((c) => c.on && c.onClick());
  };
  const m = { dates, quick, other, lists, dateCtl, otherCtl, chips, groups, radio, chipMulti, onChips: t.onChips, chipsAll: t.chipsAll, onIdx, gl, sig: nodes[0] || chips.map((c) => c.label).join("|") };
  const n = pills.length;
  const btn = h("button", { class: "btn xs fbtn" + (n ? " on" : ""), type: "button", "aria-haspopup": "dialog", "aria-expanded": "false", title: "Filter the list" },
    icon("l-filter"), "Filters", n ? h("span", { class: "fcount" }, `(${n})`) : null);
  btn.onclick = (e) => { e.stopPropagation(); if (FP && FP.btn === btn) { FP.cancel(); return; } openFilters(btn, m); };
  if (FP && FP.sig === m.sig) { FP.btn = btn; btn.setAttribute("aria-expanded", "true"); }
  if (FREFOCUS === m.sig) { FREFOCUS = null; requestAnimationFrame(() => btn.isConnected && btn.focus()); }
  const row = n ? h("div", { class: "fpills", role: "group", "aria-label": "Active filters" },
    pills.map((p) => h("span", { class: "fpill", title: p.text }, h("span", { class: "fpill-t" }, p.text), h("button", { type: "button", class: "fpill-x", "aria-label": `Remove ${p.text}`, onclick: p.clear }, icon("l-x")))),
    h("button", { type: "button", class: "lnk fpill-clear", onclick: clearAll }, "Clear all")) : null;
  return { inline, btn, pills: row };
}
let FPN = 0; // radio group names
/* fpList: one checkbox (or radio) list of the panel, with a search box past 6 options. */
function fpList(label, items, multi, isOn, onToggle) {
  const name = "fp-r" + (++FPN);
  const rows = items.map((it) => {
    const inp = h("input", { type: multi ? "checkbox" : "radio", name, value: it.value, checked: isOn(it.value), onchange: () => onToggle(it.value, inp.checked) });
    const row = h("label", { class: "fp-opt" }, inp, h("span", {}, it.label), it.count != null ? h("i", {}, fmtInt(it.count)) : null);
    row.dataset.q = String(it.label).toLowerCase();
    row.inp = inp; row.value = it.value;
    return row;
  });
  const box = h("div", { class: "fp-opts", role: multi ? "group" : "radiogroup", "aria-label": label }, rows);
  let find = null;
  if (items.length > 6) {
    const none = h("div", { class: "fp-none", hidden: true }, "No matches");
    find = h("input", { type: "search", class: "fp-find", placeholder: `Search ${label.toLowerCase()}…`, "aria-label": `Search ${label}`, autocomplete: "off",
      oninput: () => {
        const q = find.value.trim().toLowerCase();
        let shown = 0;
        rows.forEach((r) => { r.hidden = !!q && !r.dataset.q.includes(q); if (!r.hidden) shown++; });
        none.hidden = shown > 0;
      },
      onkeydown: (e) => { if (e.key === "Enter") { e.preventDefault(); rows.find((r) => !r.hidden)?.inp.click(); } } });
    box.append(none);
  }
  const el = h("div", { class: "fp-list" + (find ? " long" : "") }, find, box);
  el.sync = () => rows.forEach((r) => { r.inp.checked = isOn(r.value); });
  return el;
}
function openFilters(btn, m) {
  if (FP) FP.cancel();
  const snap = new Map([...m.dateCtl, ...m.otherCtl].map((c) => [c, fVal(c)]));
  const dirty = new Set();
  // list filters and facets wait in pend* until Apply
  const lp = new Map(m.lists.map((el) => [el, { multi: fMulti(el), val: fMulti(el) ? new Set(filterValues(el)) : fVal(el) }]));
  let pend = m.radio ? Math.max(0, m.onIdx) : new Set(m.chips.map((c, i) => (c.on ? i : -1)).filter((i) => i >= 0));
  const syncs = [];
  const field = (node) => {
    if (node.tagName === "LABEL" && node.querySelector("span")) return h("div", { class: "fp-field" }, node);
    const c = fCtls(node)[0];
    return h("label", { class: "fp-field" }, h("span", {}, c ? fLabel(c) : ""), node);
  };
  // our own quick range when the page brought none
  let quickBtns = [];
  const paintQuick = () => quickBtns.forEach((b) => b.setAttribute("aria-pressed", String(m.dateCtl.length === 2 && fVal(m.dateCtl[1]) === fIsoDay(0) && fVal(m.dateCtl[0]) === fIsoDay(Number(b.dataset.n)))));
  if (m.dateCtl.length === 2 && !m.quick.length) {
    quickBtns = [[0, "Today"], [6, "7 days"], [29, "30 days"]].map(([n, l]) => {
      const b = h("button", { type: "button", class: "fp-q", "aria-pressed": "false", onclick: () => { fSet(m.dateCtl[0], fIsoDay(n)); fSet(m.dateCtl[1], fIsoDay(0)); dirty.add(m.dateCtl[0]); dirty.add(m.dateCtl[1]); paintQuick(); } }, l);
      b.dataset.n = String(n);
      return b;
    });
    paintQuick();
  }
  const sec = (title, note, ...kids) => h("section", { class: "fp-sec" }, h("h4", {}, h("span", {}, title), note || null), ...kids);
  const chosen = () => h("em", { class: "fp-n" });
  let chipSec = null;
  if (m.chips.length) {
    const multiGroups = m.chipMulti && m.groups.length > 1;
    chipSec = (multiGroups ? m.groups : [m.gl]).map((g) => {
      const idx = m.chips.map((c, i) => i).filter((i) => !multiGroups || (m.chips[i].group || m.gl) === g);
      const n = chosen();
      const count = () => { if (!m.radio) { const k = idx.filter((i) => pend.has(i)).length; n.textContent = k ? `${k} selected` : ""; } };
      const list = fpList(g, idx.map((i) => ({ value: String(i), label: m.chips[i].label, count: m.chips[i].count })), !m.radio,
        (v) => (m.radio ? pend === Number(v) : pend.has(Number(v))),
        (v, on) => { if (m.radio) pend = Number(v); else on ? pend.add(Number(v)) : pend.delete(Number(v)); count(); });
      syncs.push(list.sync); count();
      return sec(g, n, list, m.chipMulti ? h("p", { class: "fp-hint" }, multiGroups ? "Tick none for any." : ["Tick none to show all", m.chipsAll != null ? ` (${fmtInt(m.chipsAll)})` : "", "."]) : null);
    });
  }
  const listSecs = m.lists.map((el) => {
    const p = lp.get(el), n = chosen();
    const count = () => { if (p.multi) n.textContent = p.val.size ? `${p.val.size} selected` : ""; };
    const list = fpList(fLabel(el), fItems(el), p.multi, (v) => (p.multi ? p.val.has(v) : p.val === v),
      (v, on) => { if (p.multi) on ? p.val.add(v) : p.val.delete(v); else p.val = v; count(); });
    syncs.push(list.sync); count();
    return sec(fLabel(el), n, list, p.multi ? h("p", { class: "fp-hint" }, "Tick none for any.") : null);
  });
  const body = h("div", { class: "fp-body" },
    m.dates.length || m.quick.length ? sec("Date range", null, h("div", { class: "fp-dates" }, m.dates.map(field)), quickBtns.length ? h("div", { class: "fp-quick" }, quickBtns) : null, m.quick.map((q) => h("div", { class: "fp-quick" }, q))) : null,
    chipSec, listSecs,
    m.other.length ? sec(m.chips.length || m.dates.length || m.lists.length ? "More filters" : "Filters", null, m.other.map(field)) : null);
  const listValue = (el, p) => (p.multi ? fItems(el).map((it) => it.value).filter((v) => p.val.has(v)).join(",") : p.val);
  const apply = () => {
    const fire = [...dirty].filter((c) => fVal(c) !== snap.get(c));
    const lfire = [...lp].map(([el, p]) => [el, listValue(el, p)]).filter(([el, v]) => v !== fVal(el));
    done(false);
    FREFOCUS = m.sig;
    setTimeout(() => { if (FREFOCUS === m.sig) FREFOCUS = null; }, 4000);
    lfire.forEach(([el, v]) => fSet(el, v));
    fire.forEach(fFire);
    lfire.forEach(([el]) => fFire(el));
    if (m.chipMulti) {
      const want = [...pend].sort((a, b) => a - b), cur = m.chips.map((c, i) => (c.on ? i : -1)).filter((i) => i >= 0);
      if (want.join() !== cur.join()) m.onChips(want);
    } else if (m.radio) { if (pend !== Math.max(0, m.onIdx)) m.chips[pend]?.onClick(); }
    else m.chips.forEach((c, i) => { if (!!c.on !== pend.has(i)) c.onClick(); });
  };
  const clear = () => {
    for (const c of [...m.dateCtl, ...m.otherCtl]) if (fVal(c) !== fDef(c)) { fSet(c, fDef(c)); dirty.add(c); }
    for (const [el, p] of lp) p.val = p.multi ? new Set(String(fDef(el)).split(",").filter(Boolean)) : fDef(el);
    pend = m.radio ? 0 : new Set();
    syncs.forEach((s) => s());
    body.querySelectorAll(".fp-n").forEach((n) => { n.textContent = ""; });
    paintQuick();
  };
  const panel = h("div", { class: "fpanel", role: "dialog", "aria-label": "Filters" },
    h("div", { class: "fp-head" }, h("b", {}, "Filters"), h("button", { type: "button", class: "fp-x", "aria-label": "Close filters", onclick: () => FP?.cancel() }, icon("l-x"))),
    body,
    h("div", { class: "fp-foot" }, h("button", { type: "button", class: "btn", onclick: clear }, "Clear"), h("button", { type: "button", class: "btn primary", onclick: apply }, "Apply")));
  // hold every change until Apply: stop the page's own handlers from seeing it
  const guard = (e) => { if (snap.has(e.target)) { e.stopPropagation(); dirty.add(e.target); paintQuick(); } };
  panel.addEventListener("change", guard, true);
  panel.addEventListener("input", guard, true);
  panel.addEventListener("keydown", (e) => { if (e.key === "Enter" && snap.has(e.target)) { e.preventDefault(); apply(); } });
  // a picker opened from the panel lives in <body>: clicks and Esc there belong to the picker
  const out = (e) => { if (!panel.contains(e.target) && !(FP && FP.btn.contains(e.target)) && !e.target.closest?.(".pk-pop, .pk-scrim")) FP?.cancel(); };
  const esc = (e) => { if (e.key === "Escape" && !PK) { e.stopPropagation(); FP?.cancel(); } };
  const done = (revert) => {
    if (revert) for (const c of dirty) fSet(c, snap.get(c));
    PK?.close(false);
    panel.removeEventListener("change", guard, true); panel.removeEventListener("input", guard, true);
    document.removeEventListener("pointerdown", out, true); document.removeEventListener("keydown", esc, true); window.removeEventListener("resize", place);
    panel.remove();
    const b = FP && FP.btn;
    FP = null;
    if (b) { b.setAttribute("aria-expanded", "false"); (b.isConnected ? b : document.querySelector(".fbtn"))?.focus(); }
  };
  // below the button when it fits, above when there is more room there; always inside the window (the body
  // scrolls, the Clear / Apply footer stays in view)
  const place = () => {
    if (window.innerWidth <= 640) return;
    const r = (FP?.btn.isConnected ? FP.btn : btn).getBoundingClientRect(), vh = window.innerHeight, gap = 6, edge = 8;
    panel.style.removeProperty("max-height");
    const natural = panel.offsetHeight;
    const below = vh - r.bottom - gap - edge, above = r.top - gap - edge;
    const up = natural > below && above > below;
    const room = Math.max(160, up ? above : below);
    const hgt = Math.min(natural, room, vh - 2 * edge);
    let top = up ? r.top - gap - hgt : r.bottom + gap;
    top = Math.max(edge, Math.min(top, vh - edge - hgt));
    panel.style.setProperty("left", Math.max(edge, Math.min(r.left, window.innerWidth - 330)) + "px");
    panel.style.setProperty("top", top + "px");
    panel.style.setProperty("max-height", hgt + "px");
    panel.classList.toggle("up", up);
  };
  FP = { btn, sig: m.sig, cancel: () => done(true) };
  document.body.append(panel);
  place();
  btn.setAttribute("aria-expanded", "true");
  document.addEventListener("pointerdown", out, true); document.addEventListener("keydown", esc, true); window.addEventListener("resize", place);
  (body.querySelector("input:not([type=radio]):not([type=checkbox]),select") || body.querySelector("input,button") || panel.querySelector(".fp-foot .primary"))?.focus();
}
window.addEventListener("hashchange", () => FP?.cancel());
/* qsText(params): a query string with commas left readable (plan=3,7 rather than plan=3%2C7). */
const qsText = (p) => String(p).replace(/%2C/gi, ",");

/* ---------------------------------------------------------------- Pickers: searchable select and multi-select
   picker(select, {multi, label, placeholder}) turns a <select> into a button that opens a popover: a search box and
   the option list (type to filter, ↑ ↓ to move, Enter to choose, Esc to close; focus returns to the button). The
   <select> stays in the page, hidden, and remains the value: select.value, change events, replacing its options
   and select.disabled all keep working. multi (or <select multiple>) shows the choices as tags in the field
   ("Normal Usa ×  Promo 77 ×", "3 selected ×" past two) with a checkbox list in the popover.
   The popover flips above the field or is capped by the window, and is a bottom sheet on phones. form() uses it for
   {type:"select", search:true} (automatic past 7 options) and {type:"multiselect"}. */
let PK = null; // the open picker
let PKN = 0;
const SEL_VALUE = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, "value");
const SEL_INDEX = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, "selectedIndex");
function picker(sel, o = {}) {
  if (sel.picker) return sel.picker;
  const multi = !!(o.multi ?? sel.multiple);
  if (multi) sel.multiple = true;
  const id = "pk" + (++PKN);
  sel.classList.add("pk-native"); sel.tabIndex = -1; sel.setAttribute("aria-hidden", "true");
  const label = () => o.label || sel.closest("label")?.querySelector("span")?.textContent.replace(/\s*\*$/, "").trim() || sel.getAttribute("aria-label") || "Choose";
  const text = h("span", { class: "pk-val" });
  const btn = h("button", { type: "button", class: "pk-btn", id: id + "-b", "aria-haspopup": "listbox", "aria-expanded": "false" }, text, icon("l-chev"));
  const tags = multi ? h("span", { class: "pk-tags" }) : null;
  const wrap = h("div", { class: "pk" + (multi ? " multi" : "") }, sel, multi ? h("div", { class: "pk-box" }, tags, btn) : btn);
  const real = () => [...sel.options].filter((op) => !op.dataset.multi && !op.hidden);
  const chosenOpts = () => real().filter((op) => op.selected);
  const fire = () => { sel.dispatchEvent(new Event("input", { bubbles: true })); sel.dispatchEvent(new Event("change", { bubbles: true })); };
  const paint = () => {
    btn.disabled = sel.disabled;
    wrap.classList.toggle("invalid", sel.getAttribute("aria-invalid") === "true");
    if (!multi) {
      const op = sel.selectedOptions[0];
      text.textContent = op ? op.textContent : (o.placeholder || "Choose…");
      text.classList.toggle("ph", !op || op.value === "");
      btn.setAttribute("aria-label", `${label()}: ${op ? op.textContent : "nothing chosen"}`);
      return;
    }
    const on = chosenOpts();
    const x = (title, fn) => {
      const b = h("span", { class: "pk-tag-x", role: "button", "aria-label": title, title }, "×");
      b.addEventListener("click", (e) => { e.preventDefault(); e.stopPropagation(); if (!sel.disabled) { fn(); fire(); paint(); } });
      return b;
    };
    tags.replaceChildren(...(on.length > 2
      ? [h("span", { class: "pk-tag sum" }, `${on.length} selected`, x("Clear all", () => on.forEach((op) => { op.selected = false; })))]
      : on.map((op) => h("span", { class: "pk-tag" }, h("span", {}, op.textContent), x(`Remove ${op.textContent}`, () => { op.selected = false; })))));
    text.textContent = on.length ? "" : (o.placeholder || "Choose…");
    text.classList.toggle("ph", !on.length);
    btn.setAttribute("aria-label", `${label()}: ${on.length ? on.map((op) => op.textContent).join(", ") : "nothing chosen"}`);
  };
  // the select stays the value: setting it from code repaints the button
  Object.defineProperty(sel, "value", { configurable: true, get() { return SEL_VALUE.get.call(this); }, set(v) { SEL_VALUE.set.call(this, v); paint(); } });
  Object.defineProperty(sel, "selectedIndex", { configurable: true, get() { return SEL_INDEX.get.call(this); }, set(v) { SEL_INDEX.set.call(this, v); paint(); } });
  sel.focus = (fo) => btn.focus(fo);
  sel.addEventListener("change", paint);
  let queued = false;
  new MutationObserver(() => { if (queued) return; queued = true; queueMicrotask(() => { queued = false; paint(); if (PK && PK.sel === sel) PK.refresh(); }); })
    .observe(sel, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ["disabled", "aria-invalid", "selected", "label"] });
  wrap.querySelector(".pk-box")?.addEventListener("click", (e) => { if (e.target.closest(".pk-tag-x") || e.target.closest(".pk-btn")) return; btn.click(); });
  btn.addEventListener("click", (e) => { e.preventDefault(); if (PK && PK.sel === sel) PK.close(true); else openPicker(sel, btn, multi, label(), paint, fire); });
  btn.addEventListener("keydown", (e) => {
    if (["ArrowDown", "ArrowUp"].includes(e.key)) { e.preventDefault(); openPicker(sel, btn, multi, label(), paint, fire); }
    else if (multi && e.key === "Backspace") { const on = chosenOpts(); if (on.length) { e.preventDefault(); on[on.length - 1].selected = false; fire(); paint(); } }
    else if (e.key.length === 1 && e.key !== " " && !e.ctrlKey && !e.metaKey && !e.altKey) { e.preventDefault(); openPicker(sel, btn, multi, label(), paint, fire, e.key); }
  });
  paint();
  sel.picker = wrap;
  wrap.repaint = paint;
  return wrap;
}
function openPicker(sel, btn, multi, label, paint, fire, seed = "") {
  PK?.close(false);
  const lid = (btn.id || "pk") + "-l";
  const find = h("input", { type: "search", class: "pk-find", placeholder: "Search…", autocomplete: "off", spellcheck: "false", role: "combobox",
    "aria-label": `Search ${label}`, "aria-controls": lid, "aria-expanded": "true", "aria-autocomplete": "list" });
  const list = h("ul", { class: "pk-list", id: lid, role: "listbox", "aria-label": label, "aria-multiselectable": multi ? "true" : null });
  const none = h("li", { class: "pk-none", role: "presentation", hidden: true }, "No matches");
  const count = multi ? h("span", { class: "pk-count" }) : null;
  const foot = multi ? h("div", { class: "pk-foot" }, count,
    h("button", { type: "button", class: "btn xs ghost", onclick: () => { [...sel.options].forEach((op) => { op.selected = false; }); fire(); paint(); refresh(); find.focus(); } }, "Clear"),
    h("button", { type: "button", class: "btn xs primary", onclick: () => close(true) }, "Done")) : null;
  const pop = h("div", { class: "pk-pop" + (multi ? " multi" : ""), role: "dialog", "aria-label": label },
    h("div", { class: "pk-head" }, h("b", {}, label), h("button", { type: "button", class: "pk-x", "aria-label": "Close", onclick: () => close(true) }, icon("l-x"))),
    h("div", { class: "pk-search" }, icon("l-search"), find), list, foot);
  const scrim = h("div", { class: "pk-scrim", onclick: () => close(true) });
  let items = [], active = -1;
  const visible = () => items.filter((it) => !it.li.hidden && !it.op.disabled);
  const setActive = (it) => {
    items.forEach((x) => x.li.classList.remove("on"));
    active = it ? items.indexOf(it) : -1;
    if (it) { it.li.classList.add("on"); find.setAttribute("aria-activedescendant", it.li.id); it.li.scrollIntoView({ block: "nearest" }); }
    else find.removeAttribute("aria-activedescendant");
  };
  const filter = () => {
    const q = find.value.trim().toLowerCase();
    let shown = 0;
    for (const it of items) { it.li.hidden = !!q && !it.q.includes(q); if (!it.li.hidden) shown++; }
    none.hidden = shown > 0;
    const v = visible();
    setActive(v.find((it) => it.op.selected && !multi) || v[0] || null);
  };
  const choose = (it) => {
    if (!it || it.op.disabled) return;
    if (multi) { it.op.selected = !it.op.selected; fire(); paint(); mark(); return; }
    SEL_VALUE.set.call(sel, it.op.value);
    fire(); paint(); close(true);
  };
  const mark = () => {
    for (const it of items) it.li.setAttribute("aria-selected", String(it.op.selected));
    if (count) { const n = items.filter((it) => it.op.selected).length; count.textContent = n ? `${n} selected` : "None chosen"; }
  };
  function refresh() {
    items = [...sel.options].filter((op) => !op.dataset.multi && !op.hidden).map((op, i) => {
      const li = h("li", { class: "pk-opt" + (op.disabled ? " off" : ""), role: "option", id: `${lid}-${i}`, "aria-disabled": op.disabled ? "true" : null },
        multi ? h("i", { class: "pk-chk", "aria-hidden": "true" }) : null, h("span", {}, op.textContent || "—"));
      const it = { op, li, q: (op.textContent || "").toLowerCase() };
      li.addEventListener("mousedown", (e) => e.preventDefault()); // keep the typing focus in the search box
      li.addEventListener("click", () => { choose(it); setActive(it); });
      return it;
    });
    list.replaceChildren(...items.map((it) => it.li), none);
    mark(); filter();
  }
  const place = () => {
    const phone = window.innerWidth <= 640;
    pop.classList.toggle("sheet", phone);
    scrim.hidden = !phone;
    if (phone) { ["left", "top", "width", "max-height"].forEach((k) => pop.style.removeProperty(k)); return; }
    const anchor = btn.closest(".pk-box") || btn;
    const r = anchor.getBoundingClientRect(), vh = window.innerHeight, vw = window.innerWidth, gap = 4, edge = 8;
    const w = Math.min(Math.max(r.width, 240), 400, vw - 2 * edge);
    pop.style.setProperty("width", w + "px");
    pop.style.removeProperty("max-height");
    const natural = Math.min(pop.offsetHeight, 380);
    const below = vh - r.bottom - gap - edge, above = r.top - gap - edge;
    const up = natural > below && above > below;
    const hgt = Math.min(natural, Math.max(150, up ? above : below), vh - 2 * edge);
    let top = up ? r.top - gap - hgt : r.bottom + gap;
    top = Math.max(edge, Math.min(top, vh - edge - hgt));
    pop.style.setProperty("left", Math.max(edge, Math.min(r.left, vw - w - edge)) + "px");
    pop.style.setProperty("top", top + "px");
    pop.style.setProperty("max-height", hgt + "px");
    pop.classList.toggle("up", up);
  };
  const out = (e) => { if (!pop.contains(e.target) && !btn.contains(e.target) && !(btn.closest(".pk-box")?.contains(e.target))) close(false); };
  const onScroll = (e) => { if (!pop.contains(e.target)) place(); };
  function close(refocus) {
    if (!PK || PK.pop !== pop) return;
    pop.remove(); scrim.remove();
    document.removeEventListener("pointerdown", out, true); window.removeEventListener("resize", place); document.removeEventListener("scroll", onScroll, true);
    btn.setAttribute("aria-expanded", "false");
    PK = null;
    if (refocus && btn.isConnected) btn.focus();
  }
  find.addEventListener("input", filter);
  find.addEventListener("keydown", (e) => {
    const v = visible(), at = v.indexOf(items[active]);
    if (e.key === "ArrowDown") { e.preventDefault(); setActive(v[Math.min(v.length - 1, at + 1)] || null); }
    else if (e.key === "ArrowUp") { e.preventDefault(); setActive(v[Math.max(0, at - 1)] || null); }
    else if (e.key === "PageDown" || e.key === "PageUp") { e.preventDefault(); setActive(v[Math.max(0, Math.min(v.length - 1, at + (e.key === "PageDown" ? 8 : -8)))] || null); }
    else if (e.key === "Enter") { e.preventDefault(); e.stopPropagation(); choose(items[active]); }
    else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(true); }
    else if (e.key === "Tab") { e.preventDefault(); close(true); }
  });
  pop.addEventListener("keydown", (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(true); } });
  PK = { sel, pop, close, refresh };
  document.body.append(scrim, pop);
  refresh();
  if (seed) { find.value = seed; filter(); }
  btn.setAttribute("aria-expanded", "true");
  place();
  find.focus();
  document.addEventListener("pointerdown", out, true); window.addEventListener("resize", place); document.addEventListener("scroll", onScroll, true);
}
window.addEventListener("hashchange", () => PK?.close(false));
const CELL_MONEY = /^-?\d[\d,]*(\.\d+)? [A-Z]{3}$/;
const CELL_TIME = /^\d{4}-\d{2}-\d{2}( \d{2}:\d{2}(:\d{2})?)?$/;
function rowActs(opts, r) {
  if (!opts.actions) return [];
  const list = (typeof opts.actions === "function" ? opts.actions(r) : opts.actions) || [];
  return list.filter((a) => a && !(a.show && !a.show(r)));
}
function tableBody(columns, rows, opts) {
  const sel = opts.select;
  let all;
  if (sel) {
    all = h("input", { type: "checkbox", "aria-label": "Select all on this page", checked: rows.every((r) => sel.has(r.id)),
      onchange: () => { rows.forEach((r) => (all.checked ? sel.add(r.id) : sel.delete(r.id))); body.querySelectorAll("input.pick").forEach((c) => { c.checked = all.checked; c.closest("tr").dataset.selected = all.checked ? "1" : ""; }); opts.onSelect?.(); } });
  }
  const hide = (c) => (c.hideBelow ? " col-" + c.hideBelow : "");
  // render every cell once, then decide which columns are money (right-aligned) and which cells are mono
  const cells = rows.map((r) => columns.map((c) => (c.render ? c.render(r) : (r[c.key] ?? ""))));
  const isText = (v) => typeof v === "string";
  const moneyCol = columns.map((c, i) => !c.num && rows.length > 0 && cells.some((row) => isText(row[i]) && row[i] !== "") &&
    cells.every((row) => !isText(row[i]) ? row[i] === "" || row[i] == null : row[i] === "" || row[i] === "—" || CELL_MONEY.test(row[i])));
  const max = opts.inlineMax ?? 5;
  const acts = rows.map((r) => rowActs(opts, r));
  const hasActs = acts.some((a) => a.length);
  const hasMenuCol = !!opts.rowMenu || hasActs;
  const body = h("tbody", {}, rows.map((r, ri) => {
    const tr = h("tr", {
      class: opts.onRow ? "click" : "", tabindex: opts.onRow ? "0" : null, "data-selected": sel && sel.has(r.id) ? "1" : null,
      onclick: opts.onRow ? (e) => { if (!e.target.closest("button,a,input,select,label,.kebab")) opts.onRow(r); } : null,
      onkeydown: opts.onRow ? (e) => e.key === "Enter" && e.target === e.currentTarget && opts.onRow(r) : null,
    },
    sel ? h("td", { class: "pick-cell" }, h("input", { type: "checkbox", class: "pick", "aria-label": "Select row", checked: sel.has(r.id),
      onchange: (e) => { e.target.checked ? sel.add(r.id) : sel.delete(r.id); tr.dataset.selected = e.target.checked ? "1" : ""; all.checked = rows.every((x) => sel.has(x.id)); opts.onSelect?.(); } })) : null,
    columns.map((c, i) => {
      let v = cells[ri][i];
      const mono = isText(v) && (CELL_MONEY.test(v) || CELL_TIME.test(v)) ? "mono " : "";
      // a date and time reads as Any Call's tables show it: the date, the time muted under it
      if (isText(v) && CELL_TIME.test(v) && v.includes(" ")) { const [d, t] = v.split(" "); v = h("span", { class: "dt2" }, d, h("br"), h("span", { class: "dt2-t" }, t)); }
      return h("td", { class: (c.num || moneyCol[i] ? "num " : "") + mono + (i === 0 ? "first " : "") + (c.plain ? "plain " : "") + (c.cls || "") + hide(c), "data-label": c.label || null }, v);
    }),
    hasMenuCol ? (() => {
      const list = acts[ri];
      const inline = list.slice(0, max), extra = list.slice(max).map((a) => ({ label: a.label, icon: a.icon, destructive: a.tone === "crit", disabled: typeof a.disabled === "function" ? a.disabled(r) : a.disabled, onSelect: () => a.run(r) }));
      const menu = rowMenu([...extra, ...((opts.rowMenu && opts.rowMenu(r)) || [])]);
      return h("td", { class: hasActs ? "act-cell" : "menu-cell" }, h("div", { class: "ract" }, inline.map((a) => h("button", {
        class: "btn xs rbtn" + (a.tone ? " t-" + a.tone : ""), type: "button", title: a.title || null,
        disabled: (typeof a.disabled === "function" ? a.disabled(r) : a.disabled) || null,
        onclick: (e) => { e.stopPropagation(); a.run(r, e); } }, a.icon ? icon(a.icon) : null, a.label)), menu));
    })() : null);
    return tr;
  }));
  const foot = opts.foot ? h("tfoot", {}, h("tr", {}, sel ? h("td") : null, columns.map((c, i) => h("td", { class: (c.num || moneyCol[i] ? "num" : "") + hide(c) }, opts.foot(c) ?? "")), hasMenuCol ? h("td") : null)) : null;
  return h("div", { class: "table-wrap" }, h("table", { class: "dtbl" + (opts.grid ? " grid" : "") },
    h("thead", {}, h("tr", {}, sel ? h("th", { class: "pick-cell" }, all) : null, columns.map((c, i) => h("th", { class: (c.num || moneyCol[i] ? "num" : "") + hide(c) }, c.label)),
      hasMenuCol ? h("th", { class: hasActs ? "act-cell" : "menu-cell", "aria-label": "Actions" }, hasActs ? "Actions" : null) : null)),
    body, foot));
}

/* drawer(title, body, actions, opts) is the Any Call right-side sheet: title + sub + status, scrolling body,
   a red banner for the server's refusal (run() puts errors there while a sheet is open), and a sticky footer
   with Cancel and the actions (a sheet with no actions gets one Close button). opts: {wide, sub, status, onClose, noCancel, noFoot}.
   The Any Call sheet is 440px with ONE column of fields. wide (720px) is only for a sheet whose main content is a table
   or a large editor (a rate grid, an import preview, a log); a form inside a wide sheet is still one column, 440px,
   left-aligned. Returns close(); close.error(msg), close.el. */
function drawer(title, body, actions = [], opts = {}) {
  const close = () => { scrim.remove(); document.removeEventListener("keydown", esc); opts.onClose?.(); };
  const esc = (e) => { if (e.key !== "Escape" || document.querySelector(".dialog, .rmenu, .pk-pop")) return; if (document.querySelector(".scrim:last-of-type") === scrim) close(); };
  const banner = h("div", { class: "sheet-err", role: "alert", hidden: true });
  const acts = [actions || []].flat(Infinity).filter(Boolean);
  const hasCancel = acts.some((a) => a instanceof Node && /^(Cancel|Close)$/.test(a.textContent.trim()));
  const scrim = h("div", { class: "scrim", onclick: (e) => e.target === scrim && close() },
    h("div", { class: "drawer sheet" + (opts.wide ? " wide" : ""), role: "dialog", "aria-modal": "true", "aria-label": title },
      h("div", { class: "drawer-head" },
        h("div", { class: "sh-titles" }, h("div", { class: "sh-title" }, h("h2", {}, title), opts.status || null), opts.sub ? h("p", {}, opts.sub) : null),
        h("button", { class: "sh-x", type: "button", onclick: close, "aria-label": "Close" }, "×")),
      h("div", { class: "drawer-body" }, banner, body),
      // every sheet ends in the split footer: Cancel | the actions, or one Close when there is nothing to save
      opts.noFoot ? null : h("div", { class: "drawer-foot" + (acts.length ? "" : " solo") }, opts.noCancel || hasCancel ? null
        : h("button", { class: "btn ghost sh-cancel", type: "button", onclick: close }, acts.length ? "Cancel" : "Close"), acts)));
  document.addEventListener("keydown", esc);
  document.body.append(scrim);
  const first = scrim.querySelector(".drawer-body input:not([type=checkbox]):not([type=radio]):not([readonly]),.drawer-body select:not(.pk-native),.drawer-body .pk-btn,.drawer-body textarea");
  if (first) first.focus();
  close.error = (msg) => { banner.hidden = !msg; banner.textContent = msg || ""; if (msg) banner.scrollIntoView({ block: "nearest" }); };
  close.el = scrim;
  scrim.sheetError = close.error;
  return close;
}
const sheet = (o) => drawer(o.title, o.body, o.actions || [], o);

/* confirmBox(title, text, okLabel, danger, opts) -> Promise<bool>. Any Call confirm: icon, title, body,
   optional impact list (opts.impact: [text]) and typed phrase (opts.phrase). */
function confirmBox(title, text, okLabel, danger, opts = {}) {
  return new Promise((resolve) => {
    const done = (v) => { d.remove(); document.removeEventListener("keydown", key, true); resolve(v); };
    const key = (e) => { if (e.key === "Escape") { e.stopPropagation(); done(false); } };
    const phrase = opts.phrase ? h("input", { type: "text", class: "mono", "aria-label": "Confirmation phrase", autocomplete: "off",
      oninput: () => { ok.disabled = phrase.value.trim() !== opts.phrase; } }) : null;
    const ok = h("button", { class: "btn " + (danger ? "danger solid" : "primary"), type: "button", disabled: !!opts.phrase, onclick: () => done(true) }, okLabel || "Confirm");
    const d = h("div", { class: "dialog", onclick: (e) => e.target === d && done(false) },
      h("div", { class: "cbox", role: "alertdialog", "aria-modal": "true", "aria-label": title },
        h("div", { class: "cb-top" }, h("span", { class: "cb-ico " + (danger ? "crit" : "brand"), "aria-hidden": "true" }, icon("l-alert")),
          h("div", {}, h("h3", {}, title), text ? h("p", {}, text) : null)),
        opts.impact && opts.impact.length ? h("div", { class: "cb-impact" }, h("div", { class: "cb-imp-h" }, "This action will affect"), opts.impact.map((l) => h("div", { class: "cb-imp-l" }, h("i"), l))) : null,
        phrase ? h("label", { class: "cb-phrase" }, h("span", {}, "Type ", h("b", { class: "mono" }, opts.phrase), " to confirm"), phrase) : null,
        h("div", { class: "cb-btns" }, h("button", { class: "btn ghost", type: "button", onclick: () => done(false) }, "Cancel"), ok)));
    document.addEventListener("keydown", key, true);
    document.body.append(d);
    (phrase || ok).focus();
  });
}

/* Shows a value once (a generated password or key) with a copy button. */
function showOnce(title, text, value, extra) {
  const v = h("input", { type: "text", value, readonly: true, class: "secret" });
  const copy = h("button", { class: "btn small", type: "button", onclick: async () => {
    try { await navigator.clipboard.writeText(value); toast("Copied."); } catch { v.select(); }
  } }, "Copy");
  return drawer(title, h("div", {}, h("div", { class: "note" }, text), h("div", { class: "with-btn" }, v, copy), extra || null));
}

/* A secret the server kept back because this role may only view the screen: the row says secret_hidden and has_<field>. */
const HIDDEN = "Hidden for your role";
const isHidden = (f, row) => !!(row && row.secret_hidden && `has_${f.name}` in row);
const secretText = (row, name) => (row.secret_hidden && row[`has_${name}`] ? h("span", { class: "muted" }, HIDDEN) : row[name] || "");

/* fields: {name,label,type:text|email|number|money|select|multiselect|bool|password|textarea|date|heading,options:[[v,label]],help,required,int,nullable,keepSecret,readonly,placeholder}
   select: search:true makes it a searchable picker; past 7 options it is one by itself (search:false keeps the plain select).
   multiselect: a value is an array (or "a,b"); read() returns an array (numbers with int:true, a "a,b" string with join:",").
   In a sheet every field is one column; wide is accepted and ignored there.
   A "heading" field starts a section (Any Call: uppercase label + rule). read() checks required fields and marks them
   beside the field; it throws when one is empty, so the save never leaves. validate() does the check alone. */
function form(fields, values = {}) {
  const inputs = {}, errs = {};
  const list = fields.filter(Boolean);
  const el = h("div", { class: "form" }, list.map((f) => {
    if (f.type === "heading") return h("div", { class: "fsec" }, h("span", {}, f.label), h("i"));
    let input;
    let v = values[f.name] ?? f.default ?? "";
    if (isHidden(f, values)) {
      inputs[f.name] = h("input", { name: f.name, id: "f-" + f.name, type: "text", value: v, readonly: true, placeholder: HIDDEN });
      errs[f.name] = h("small", { class: "ferr", hidden: true });
      return h("label", { class: "field" + (f.wide ? " wide" : "") }, h("span", {}, f.label), inputs[f.name], v ? h("small", {}, HIDDEN) : null, errs[f.name]);
    }
    if (f.type === "bool") v = v === true || v === 1 || v === "1" ? "1" : "0";
    if (f.type === "date" && v) v = String(v).slice(0, 10);
    let control = null;
    if (f.type === "multiselect") {
      const want = new Set((Array.isArray(v) ? v : String(v ?? "").split(",")).map((x) => String(x).trim()).filter(Boolean));
      input = h("select", { name: f.name, id: "f-" + f.name, multiple: true, disabled: f.readonly }, (f.options || []).map(([ov, ol]) => h("option", { value: String(ov ?? ""), selected: want.has(String(ov ?? "")) }, ol)));
      control = picker(input, { multi: true, label: f.label, placeholder: f.placeholder });
    } else if (f.type === "select" || f.type === "bool") {
      const opts = f.type === "bool" ? (f.options || [["1", "Yes"], ["0", "No"]]) : (f.options || []);
      input = h("select", { name: f.name, id: "f-" + f.name, disabled: f.readonly }, opts.map(([ov, ol]) => h("option", { value: String(ov ?? ""), selected: String(v ?? "") === String(ov ?? "") }, ol)));
      if (f.type === "select" && (f.search === true || (f.search !== false && opts.length > 7))) control = picker(input, { label: f.label, placeholder: f.placeholder });
    } else if (f.type === "textarea") {
      input = h("textarea", { name: f.name, id: "f-" + f.name, placeholder: f.placeholder || null, readonly: f.readonly, class: f.plain ? "plain" : null }); input.value = v ?? "";
    } else {
      input = h("input", { name: f.name, id: "f-" + f.name, type: f.type === "number" ? "number" : f.type === "date" ? "date" : f.type === "email" ? "email" : "text",
        value: v ?? "", inputmode: f.type === "money" || f.type === "number" ? "decimal" : null, placeholder: f.placeholder || (f.keepSecret ? "Leave empty to keep the saved value" : null),
        autocomplete: "off", spellcheck: f.type === "password" ? "false" : null, readonly: f.readonly, class: f.type === "password" ? "secret" : null });
    }
    inputs[f.name] = input;
    errs[f.name] = h("small", { class: "ferr", hidden: true });
    input.addEventListener("input", () => { errs[f.name].hidden = true; input.removeAttribute("aria-invalid"); });
    if (!control) control = f.type === "password" && !f.keepSecret
      ? h("div", { class: "with-btn" }, input, h("button", { class: "btn small", type: "button", onclick: () => { input.value = genSecret(); } }, "New"))
      : input;
    return h("label", { class: "field" + (f.wide ? " wide" : "") }, h("span", {}, f.label, f.required ? h("em", { class: "req" }, " *") : null), control, f.help ? h("small", {}, f.help) : null, errs[f.name]);
  }));
  const validate = () => {
    let okAll = true;
    for (const f of list) {
      if (!f.required || f.readonly || f.keepSecret || isHidden(f, values) || f.type === "heading" || f.type === "bool") continue;
      const empty = f.type === "multiselect" ? !inputs[f.name].selectedOptions.length : String(inputs[f.name].value ?? "").trim() === "";
      errs[f.name].hidden = !empty; errs[f.name].textContent = empty ? `${f.label} is required.` : "";
      if (empty) { inputs[f.name].setAttribute("aria-invalid", "true"); if (okAll) inputs[f.name].focus(); okAll = false; }
    }
    return okAll;
  };
  const read = () => {
    if (!validate()) {
      const sh = el.closest(".scrim"); sh?.sheetError?.("Fill in the fields marked below.");
      const e = new Error("Required fields are empty."); e.quiet = true; throw e; // the field messages say it; run() shows no toast
    }
    const out = {};
    for (const f of list) {
      if (f.type === "heading" || f.readonly || isHidden(f, values)) continue;
      if (f.type === "multiselect") {
        const vals = [...inputs[f.name].selectedOptions].map((o) => o.value);
        out[f.name] = f.join != null ? vals.join(f.join) : f.int ? vals.map(Number) : vals;
        continue;
      }
      let v = inputs[f.name].value.trim();
      if (f.keepSecret && v === "") continue;
      if (f.type === "number") v = v === "" ? (f.nullable ? null : 0) : Number(v);
      else if (f.type === "bool") v = v === "1";
      else if (f.type === "select" && f.int) v = v === "" ? null : Number(v);
      out[f.name] = v;
    }
    return out;
  };
  const fieldError = (name, msg) => { if (!errs[name]) return; errs[name].hidden = !msg; errs[name].textContent = msg || ""; };
  return { el, read, inputs, validate, fieldError };
}

/* tabs(defs, start): Any Call page tabs. defs: {key, label, count, el | load(el)}. */
function tabs(defs, start) {
  const panes = {}, btns = {};
  const bar = h("div", { class: "tabs", role: "tablist" });
  const box = h("div", { class: "tab-panes" });
  const loaded = new Set();
  const show = (k) => {
    for (const [n, p] of Object.entries(panes)) { p.hidden = n !== k; btns[n].setAttribute("aria-selected", n === k); }
    fitSoon();
    const d = defs.find((x) => x.key === k);
    if (d.load && !loaded.has(k)) {
      loaded.add(k); panes[k].replaceChildren(stateLoading(4, 4));
      Promise.resolve(d.load(panes[k])).catch((e) => panes[k].replaceChildren(stateFailed(e, () => { loaded.delete(k); show(k); })));
    }
  };
  for (const d of defs.filter(Boolean)) {
    panes[d.key] = h("div", { role: "tabpanel" }, d.el || null);
    btns[d.key] = h("button", { role: "tab", type: "button", onclick: () => show(d.key) }, d.label, d.count != null ? h("i", { class: "tab-n" }, fmtInt(d.count)) : null);
    bar.append(btns[d.key]); box.append(panes[d.key]);
  }
  defs = defs.filter(Boolean);
  show(start && defs.some((d) => d.key === start) ? start : defs[0].key);
  return { el: h("div", { class: "tabset" }, bar, box), show, panes };
}

/* detailShell: Any Call record page. o: {back:{href,label}, title, sub, metas:[{label,value,tone}], status, actions:[nodes], tabs:[defs], tab}.
   Returns {el, tabs}. */
function detailShell(o) {
  const t = o.tabs && o.tabs.length ? tabs(o.tabs, o.tab) : null;
  const el = h("div", { class: "detail" },
    o.back ? h("a", { class: "back", href: o.back.href }, icon("l-back"), o.back.label || "Back") : null,
    h("div", { class: "d-head" },
      h("div", { class: "d-main" }, h("div", { class: "pt-title" }, h("h1", {}, o.title), o.status || null), o.sub ? h("p", {}, o.sub) : null,
        o.metas && o.metas.length ? h("div", { class: "metas" }, o.metas.filter(Boolean).map((m) => h("span", { class: "meta " + (m.tone || "") }, h("span", {}, m.label), h("b", {}, m.value)))) : null),
      o.actions ? h("div", { class: "d-actions" }, o.actions) : null),
    t ? t.el : o.body || null);
  return { el, tabs: t };
}

/* ktile(label, value, {unit, sub, caption, tone, delta, deltaTone, spark, sparkCls, href, hint, wide, foot}): the Any Call
   KPI tile, shared by the staff panel and the portal. Put tiles in h("div",{class:"kgrid kstrip"}) for one row. */
// ktile is the Any Call Kpi: small uppercase label, big mono figure, optional unit, caption and sparkline.
// A null value reads "Not available" — a missing figure is never drawn as zero.
function ktile(label, value, o = {}) {
  const missing = value === null || value === undefined || value === "";
  // "9924.93 USD" from fmtMoney: group the figure and move the code next to it (never "USD USD")
  let val = value, unit = o.unit || null;
  const m = typeof val === "string" ? val.match(/^(-?)(\d+)(\.\d+)? ([A-Z]{3})$/) : null;
  if (m) { val = m[1] + Number(m[2]).toLocaleString("en-US") + (m[3] || ""); unit = !unit ? m[4] : unit.includes(m[4]) ? unit : `${m[4]} ${unit}`; }
  const el = h(o.href ? "a" : "div", { class: "ktile" + (o.wide ? " kwide" : ""), href: o.href || null, title: o.hint || null },
    h("div", { class: "k-top" }, h("span", { class: "k-label" }, label), o.delta ? h("span", { class: "k-delta " + (o.deltaTone || "") }, o.delta) : null),
    h("div", { class: "k-val" }, missing ? h("span", { class: "k-na" }, "Not available") : [h("b", { class: o.tone || "" }, val), unit ? h("small", {}, unit) : null,
      o.sub ? h("small", { class: "k-sub" }, o.sub) : null]),
    o.spark && o.spark.length > 1 ? sparkline(o.spark, o.sparkCls || "") : null,
    o.caption ? h("span", { class: "k-cap" }, o.caption) : null,
    o.foot || null);
  return el;
}

/* settingList(fields, values, {onSave(name, value), editable}): Any Call settings rows. Each row: title, one-line
   description (f.help), "How it works ▾" (f.more), and on the right a switch (bool) or the value with "Change"
   (opens a small sheet with that one field). onSave must resolve once the server took the value. */
function settingList(fields, values, o = {}) {
  const vals = { ...values };
  const show = (f) => {
    const v = vals[f.name];
    if (f.show) return h("span", { class: "sv" }, f.show(vals));
    if (f.keepSecret || f.type === "password") return h("span", { class: "sv" + (v || vals["has_" + f.name] ? "" : " none") }, v || vals["has_" + f.name] ? "Saved" : "Not set");
    if (f.type === "select") { const m = (f.options || []).find(([x]) => String(x) === String(v ?? "")); return h("span", { class: "sv" }, m ? m[1] : (v || "—")); }
    if (v === undefined || v === null || v === "") return h("span", { class: "sv none" }, "—");
    return h("span", { class: "sv mono" }, String(v).split("\n")[0].slice(0, 60));
  };
  const row = (f) => {
    const right = h("div", { class: "srow-r" });
    const paint = () => {
      if (f.type === "bool") {
        const on = vals[f.name] === true || vals[f.name] === 1 || vals[f.name] === "1";
        const sw = h("button", { class: "switch", type: "button", role: "switch", "aria-checked": String(on), "aria-label": f.label, disabled: o.editable === false || f.readonly || null,
          onclick: busy(async () => { await o.onSave(f.name, !on); vals[f.name] = !on ? "1" : "0"; paint(); }) }, h("i"));
        right.replaceChildren(h("span", { class: "sv-on" }, on ? "On" : "Off"), sw);
      } else {
        right.replaceChildren(show(f), o.editable === false || f.readonly ? null : h("button", { class: "lnk", type: "button", onclick: () => {
          if (f.open) return f.open(vals, paint);
          const one = form([{ ...f, help: f.help }], vals);
          const close = drawer(f.label, one.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
            const v = one.read();
            if (!(f.name in v)) { close(); return; }
            await run(() => o.onSave(f.name, v[f.name]), "Saved.");
            vals[f.name] = v[f.name]; if (f.keepSecret || f.type === "password") vals["has_" + f.name] = true;
            close(); paint();
          }) }, "Save")], { sub: f.more || null });
        } }, "Change"));
      }
    };
    paint();
    const more = f.more ? h("div", { class: "srow-more", hidden: true }, f.more) : null;
    return h("div", { class: "srow", "data-q": `${f.label} ${f.help || ""} ${f.more || ""}`.toLowerCase() },
      h("div", { class: "srow-l" }, h("b", {}, f.label), f.help ? h("p", {}, f.help, more ? [" ", h("button", { class: "lnk how", type: "button",
        onclick: (e) => { more.hidden = !more.hidden; e.currentTarget.classList.toggle("open", !more.hidden); } }, "How it works", icon("l-chev"))] : null) : null, more),
      right);
  };
  return h("div", { class: "card srows" }, fields.filter((f) => f && f.type !== "heading").map(row));
}

function downloadText(name, text, type = "text/csv") {
  const a = h("a", { href: URL.createObjectURL(new Blob([text], { type })), download: name });
  document.body.append(a); a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 5000);
}
const csvCell = (v) => {
  let t = String(v ?? "");
  if (/^[=+\-@\t\r]/.test(t)) t = "'" + t; // never let a spreadsheet run a cell as a formula
  return /[",\n]/.test(t) || t.startsWith("'") ? `"${t.replace(/"/g, '""')}"` : t;
};
const toCSV = (cols, rows) => [cols.join(","), ...rows.map((r) => cols.map((c) => csvCell(r[c])).join(","))].join("\n");

/* invoice(data): a printable invoice or receipt from /api/ledger/{id} or /api/portal/invoice/{id}. */
function invoiceView(d) {
  const kindLabel = { topup: "Payment received", payment: "Payment received", voucher: "Voucher", starting: "Starting credit", adjust: "Adjustment", refund: "Refund" }[d.kind] || d.kind;
  const lines = (t) => String(t || "").split("\n").filter(Boolean).map((l) => h("div", {}, l));
  return h("article", { class: "invoice" },
    h("header", {},
      h("div", {}, h("b", { class: "inv-seller" }, d.seller?.name || ""), lines(d.seller?.address)),
      h("div", { class: "inv-no" }, h("span", {}, Number(d.amount) >= 0 ? "Receipt" : "Credit note"), h("b", {}, d.invoice_no || `#${d.id}`), h("span", {}, fmtDate(d.created_at)))),
    h("section", { class: "inv-to" }, h("span", { class: "muted" }, "Billed to"),
      h("b", {}, d.customer?.company || d.customer?.name || ""),
      d.customer?.company ? h("div", {}, d.customer.name) : null,
      d.customer_deleted ? h("div", { class: "muted" }, "Customer account deleted") : null,
      lines(d.customer?.address), lines([d.customer?.city, d.customer?.country].filter(Boolean).join(", ")),
      d.customer?.vat_number ? h("div", {}, "VAT ", d.customer.vat_number) : null,
      d.customer?.email ? h("div", {}, d.customer.email) : null),
    h("table", {}, h("thead", {}, h("tr", {}, h("th", {}, "Description"), h("th", { class: "num" }, "Amount"))),
      h("tbody", {}, h("tr", {}, h("td", {}, kindLabel, d.note ? h("div", { class: "muted" }, d.note) : null), h("td", { class: "num" }, fmtMoney(d.amount)))),
      h("tfoot", {}, h("tr", {}, h("td", {}, "Total"), h("td", { class: "num" }, fmtMoney(d.amount))))),
    h("p", { class: "inv-status" }, d.paid ? statusBadge("paid", "Paid") : statusBadge("unpaid", "Not paid yet")));
}
function printInvoice(d) {
  const box = h("div", { class: "print-only" }, invoiceView(d));
  document.body.append(box);
  document.body.classList.add("printing");
  const done = () => { box.remove(); document.body.classList.remove("printing"); window.removeEventListener("afterprint", done); };
  window.addEventListener("afterprint", done);
  window.print();
  setTimeout(done, 1000);
}

/* small line chart: series [{label, cls, values:[n]}], labels: x labels */
function lineChart(series, labels, aria) {
  const W = 700, H = 200, pad = { l: 40, r: 8, t: 10, b: 24 };
  const raw = Math.max(4, ...series.flatMap((x) => x.values));
  const mag = 10 ** Math.floor(Math.log10(raw / 4));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * mag).find((st) => st * 4 >= raw);
  const max = step * 4, n = Math.max(2, labels.length);
  const x = (i) => pad.l + (W - pad.l - pad.r) * (i / (n - 1));
  const y = (v) => pad.t + (H - pad.t - pad.b) * (1 - v / max);
  const svg = s("svg", { viewBox: `0 0 ${W} ${H}`, role: "img", "aria-label": aria });
  for (let i = 0; i <= 4; i++) {
    const v = (max / 4) * i;
    svg.append(s("line", { class: "grid-line", x1: pad.l, x2: W - pad.r, y1: y(v), y2: y(v) }));
    svg.append(s("text", { class: "axis", x: pad.l - 6, y: y(v) + 4, "text-anchor": "end" }, fmtInt(Math.round(v * 10) / 10)));
  }
  const every = Math.max(1, Math.ceil(n / 8));
  labels.forEach((l, i) => { if (i % every === 0) svg.append(s("text", { class: "axis", x: x(i), y: H - 6, "text-anchor": "middle" }, l)); });
  for (const sr of series) svg.append(s("polyline", { class: "line " + (sr.cls || ""), points: sr.values.map((v, i) => `${x(i)},${y(v)}`).join(" ") }));
  return svg;
}

// ------------------------------------------------------------------ sign-in pages (26 Dec 2026)
// Both sign-in screens (staff panel and customer portal) share one layout: the brand and a live call
// meter on the left, the form on the right. The meter plays sample calls to fictional numbers and shows
// what the switch does on every real call: price it each second and know how long the balance lasts.
const SIGNIN_CALLS = [
  { to: "44 20 7946 0958", where: "United Kingdom, London", rate: 0.0140, secs: 34 },
  { to: "1 212 555 0147", where: "United States, New York", rate: 0.0065, secs: 27 },
  { to: "61 491 570 156", where: "Australia, mobile", rate: 0.0390, secs: 22 },
];
function signinMeter() {
  const still = window.matchMedia && matchMedia("(prefers-reduced-motion: reduce)").matches;
  const to = h("b", { class: "sm-to" }), where = h("span", { class: "sm-where" }), status = h("span", { class: "sm-status" });
  const clock = h("div", { class: "sm-clock", "aria-hidden": "true" });
  const rate = h("b"), cost = h("b"), left = h("b");
  const ticks = Array.from({ length: 60 }, () => h("i"));
  const el = h("div", { class: "sm", role: "img", "aria-label": "Sample call meter: a call priced each second against the balance." },
    h("div", { class: "sm-head" }, h("div", {}, to, where), status),
    clock,
    h("div", { class: "sm-ticks", "aria-hidden": "true" }, ...ticks),
    h("dl", { class: "sm-figs" },
      h("div", {}, h("dt", {}, "Rate"), h("dd", {}, rate)),
      h("div", {}, h("dt", {}, "Cost so far"), h("dd", {}, cost)),
      h("div", {}, h("dt", {}, "Balance lasts"), h("dd", {}, left))));
  let balance = 5, n = 0, t = 0, pause = 0;
  const money4 = (v) => (MONEY.code === "USD" ? "$" + v.toFixed(4) : `${v.toFixed(4)} ${MONEY.code}`);
  const span = (mins) => (mins >= 60 ? `${Math.floor(mins / 60)} h ${String(Math.floor(mins % 60)).padStart(2, "0")} min` : `${Math.floor(mins)} min`);
  function paint() {
    const c = SIGNIN_CALLS[n % SIGNIN_CALLS.length], spent = (c.rate / 60) * t;
    to.textContent = c.to; where.textContent = c.where;
    clock.textContent = `${String(Math.floor(t / 60)).padStart(2, "0")}:${String(t % 60).padStart(2, "0")}`;
    rate.textContent = money4(c.rate) + " / min";
    cost.textContent = money4(spent);
    left.textContent = span((balance - spent) / c.rate);
    const ended = t >= c.secs;
    status.textContent = ended ? "Ended, billed " + money4(spent) : "Talking";
    el.classList.toggle("ended", ended);
    ticks.forEach((x, i) => x.classList.toggle("on", i < (t % 60 || (t ? 60 : 0))));
  }
  paint();
  if (still) return el;
  const timer = setInterval(() => {
    if (!el.isConnected) { clearInterval(timer); return; }
    const c = SIGNIN_CALLS[n % SIGNIN_CALLS.length];
    if (t >= c.secs) {
      if (++pause < 3) return;
      balance -= (c.rate / 60) * t; if (balance < 1) balance = 5;
      n++; t = 0; pause = 0;
    } else t++;
    paint();
  }, 1000);
  return el;
}
// a password input with a Show button and a Caps Lock note
function passwordField(label, input, help) {
  const caps = h("small", { class: "pw-caps", hidden: true }, "Caps Lock is on.");
  const show = h("button", { class: "pw-show", type: "button", "aria-pressed": "false", onclick: () => {
    const on = input.type === "password"; input.type = on ? "text" : "password";
    show.textContent = on ? "Hide" : "Show"; show.setAttribute("aria-pressed", String(on)); input.focus();
  } }, "Show");
  const capsCheck = (e) => { if (e.getModifierState) caps.hidden = !e.getModifierState("CapsLock"); };
  input.addEventListener("keydown", capsCheck); input.addEventListener("keyup", capsCheck);
  input.addEventListener("blur", () => { caps.hidden = true; });
  return h("label", { class: "field" }, h("span", {}, label), h("span", { class: "pw" }, input, show), help ? h("small", {}, help) : null, caps);
}
// the page: tools in the corner, the brand and meter on the left, the form on the right
function signinPage({ brand, title, text, tools, form, foot }) {
  return h("div", { class: "signin" }, tools,
    h("section", { class: "signin-art" },
      h("div", { class: "brand" }, brand),
      h("div", { class: "signin-pitch" }, h("h2", {}, title), h("p", {}, text)),
      signinMeter(),
      foot ? h("p", { class: "signin-foot" }, foot) : h("span")),
    h("main", { class: "signin-form" }, h("div", { class: "signin-mobile-brand" }, brand.cloneNode ? brand.cloneNode(true) : null), form));
}
