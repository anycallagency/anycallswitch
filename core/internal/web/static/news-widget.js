/* Any Call updates: a floating window in the admin panel with the news Any Call pushes to every switch.
   The items arrive with the licence check-in (every 5 minutes) and are read here from /api/anycall-news.
   It lives on document.body, so it stays put while pages change. A new item opens the window once by
   itself. Opening the window marks what is shown as read, and Any Call learns that at the next check-in.
   The header drags the window (desktop); its place is remembered in this browser. */
(function () {
  const LEVEL = { info: ["Info", ""], update: ["Update", "ok"], warning: ["Warning", "warn"], critical: ["Important", "err"] };
  const POPPED = "acs-news-popped", POS = "acs-news-pos";
  let root = null, win = null, winPanel = null, fab = null, countEl = null, timer = null, items = [], open = false, readTimer = null;

  const store = {
    get(k, d) { try { const v = localStorage.getItem(k); return v == null ? d : JSON.parse(v); } catch { return d; } },
    set(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch { /* private window */ } },
  };
  const ago = (iso) => {
    const t = Date.parse(iso);
    if (!t) return "";
    const s = Math.max(0, (Date.now() - t) / 1000);
    return s < 60 ? "just now" : s < 3600 ? `${Math.round(s / 60)} min ago` : s < 86400 ? `${Math.round(s / 3600)} h ago` : s < 7 * 86400 ? `${Math.floor(s / 86400)}d ago`
      : new Date(t).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric", timeZone: ZONE || undefined });
  };
  const safeLink = (u) => /^https:\/\/[^\s<>"]+$/i.test(u || "");
  const unread = () => items.filter((n) => !n.read).length;
  if (typeof icons === "object" && !icons["l-megaphone"]) icons["l-megaphone"] = "m3 11 18-5v12L3 14v-3zM11.6 16.8a3 3 0 1 1-5.8-1.6";

  /* Any Call Agency news, in Any Call's own look: two tabs. "Platform" is what
     Any Call posts to every Switch (System -> Announcements -> Switch admins, or News to switches);
     "Telegram" is Any Call's public channel, read through /api/anycall-news/telegram. The floating
     window and the "Any Call news" page both use panel(). */
  let tg = null, tgErr = "", tgLoading = null;
  const panels = new Set();
  const loadTelegram = () => tgLoading || (tgLoading = GET("anycall-news/telegram")
    .then((r) => { tg = r; tgErr = ""; }).catch((e) => { tgErr = e.message || "Could not load the channel."; })
    .finally(() => { tgLoading = null; panels.forEach((p) => p.paint()); }));
  const initials = (t) => (t || "AC").split(/\s+/).map((w) => w[0]).join("").slice(0, 2).toUpperCase();
  const avatar = (cls) => tg && tg.channel && tg.channel.avatar ? h("img", { class: cls, src: tg.channel.avatar, alt: "" })
    : h("span", { class: cls + " acn-ini", "aria-hidden": "true" }, initials((tg && tg.channel && tg.channel.title) || "Any Call"));
  function platformList() {
    if (!items.length) return [h("p", { class: "muted acn-empty" }, "No updates from Any Call right now.")];
    return items.map((n) => {
      const [label, tone] = LEVEL[n.level] || LEVEL.info;
      return h("article", { class: "acn-card" + (n.read ? "" : " unread") + " lv-" + n.level },
        h("div", { class: "acn-meta" }, h("span", { class: "badge " + tone }, label), h("time", { datetime: n.published_at, title: n.published_at }, ago(n.published_at)),
          n.read ? null : h("span", { class: "acn-dot", title: "New" })),
        h("h4", {}, n.title),
        h("p", { class: "acn-body" }, n.body),
        safeLink(n.link_url) ? h("a", { class: "btn xs", href: n.link_url, target: "_blank", rel: "noopener noreferrer" }, n.link_label || "Read more", icon("l-external")) : null);
    });
  }
  function telegramList() {
    if (!tg) {
      if (!tgLoading && !tgErr) loadTelegram();
      return [tgErr ? h("p", { class: "muted acn-empty" }, tgErr, " ", h("button", { class: "btn xs", type: "button", onclick: () => { tgErr = ""; loadTelegram(); } }, "Try again"))
        : h("p", { class: "muted acn-empty" }, "Loading the channel…")];
    }
    const c = tg.channel || {};
    const head = h("div", { class: "acn-chan" }, avatar("acn-av"),
      h("div", { class: "acn-chan-t" }, h("b", {}, c.title || "Any Call"), h("span", {}, c.handle || ""), c.subscribers ? h("small", {}, c.subscribers) : null),
      safeLink(c.url) ? h("a", { class: "acn-join", href: c.url, target: "_blank", rel: "noopener noreferrer" }, "Join") : null);
    const posts = (tg.items || []).map((p) => h("article", { class: "acn-card tg" },
      h("div", { class: "acn-post-h" }, avatar("acn-av acn-av-sm"), h("b", {}, c.title || "Any Call"), h("time", { datetime: p.date, title: p.date }, ago(p.date))),
      p.title ? h("p", { class: "acn-tg-title" }, p.title) : null,
      h("p", { class: "acn-body" }, p.body),
      safeLink(p.url) ? h("a", { class: "acn-tg-open", href: p.url, target: "_blank", rel: "noopener noreferrer" }, "Open in Telegram", p.views ? h("span", {}, ` · ${p.views} views`) : null) : null));
    return [head, ...(posts.length ? posts : [h("p", { class: "muted acn-empty" }, "No posts on the channel yet.")])];
  }
  function panel() {
    let tab = "platform";
    const body = h("div", { class: "acn-list" });
    const tabsEl = h("div", { class: "acn-tabs", role: "tablist", "aria-label": "News source" });
    const me = {
      el: h("div", { class: "acn-panel" }, tabsEl, body),
      get tab() { return tab; },
      paint() {
        if (!me.el.isConnected && me.drawn) { panels.delete(me); return; }
        me.drawn = true;
        tabsEl.replaceChildren(...[["platform", "Platform"], ["telegram", "Telegram"]].map(([k, label]) =>
          h("button", { type: "button", role: "tab", "aria-selected": String(tab === k), class: tab === k ? "on" : "", onclick: () => { tab = k; me.paint(); if (me.onTab) me.onTab(k); } },
            label, k === "platform" && unread() ? h("span", { class: "acn-tdot", title: "New" }) : null)));
        body.replaceChildren(...(tab === "platform" ? platformList() : telegramList()));
      },
    };
    panels.add(me);
    return me;
  }

  /* Announcement bar: the same news also runs as a bar across the top of every admin
     page, newest first, until it is dismissed. Dismissing is per browser, so each admin sees it once.
     The window above is unchanged. */
  const HIDDEN = "acs-news-hidden";
  const bars = new Set();
  let barAt = 0;
  const barItems = () => { const hid = new Set(store.get(HIDDEN, [])); return items.filter((n) => !hid.has(n.id)); };
  function paintBars() {
    const list = barItems();
    if (barAt >= list.length) barAt = 0;
    for (const el of [...bars]) {
      if (!el.isConnected && el.dataset.drawn) { bars.delete(el); continue; }
      el.dataset.drawn = "1";
      const n = list[barAt];
      el.hidden = !n;
      if (!n) { el.replaceChildren(); continue; }
      const [label, tone] = LEVEL[n.level] || LEVEL.info;
      el.className = "acn-bar lv-" + n.level;
      el.replaceChildren(
        h("span", { class: "badge " + tone }, label),
        h("div", { class: "acn-bar-text" }, h("b", {}, n.title), h("span", {}, n.body)),
        h("div", { class: "acn-bar-act" },
          list.length > 1 ? h("button", { class: "btn xs", type: "button", title: "Next announcement", onclick: () => { barAt = (barAt + 1) % list.length; paintBars(); } },
            `${barAt + 1} of ${list.length}`) : null,
          safeLink(n.link_url) ? h("a", { class: "btn xs", href: n.link_url, target: "_blank", rel: "noopener noreferrer" }, n.link_label || "Read more", icon("l-external")) : null,
          h("button", { class: "btn xs", type: "button", onclick: () => { if (root) show(true); } }, "Open"),
          h("button", { class: "acn-x", type: "button", title: "Dismiss", "aria-label": "Dismiss this announcement", onclick: () => {
            store.set(HIDDEN, [...store.get(HIDDEN, []), n.id].slice(-200)); paintBars(); } }, icon("l-x"))));
    }
  }
  function banner() {
    const el = h("div", { class: "acn-bar", role: "status", "aria-label": "Announcement from Any Call", hidden: true });
    bars.add(el);
    requestAnimationFrame(paintBars);
    return el;
  }

  function paintFab() {
    const n = unread();
    fab.hidden = open; // always there: the Telegram tab has news even when Any Call sent none
    fab.classList.toggle("has-new", n > 0);
    countEl.textContent = n ? String(n) : "";
    countEl.hidden = !n;
    fab.title = n ? `${n} new update${n === 1 ? "" : "s"} from Any Call` : "Updates from Any Call";
  }

  function paintList() {
    panels.forEach((p) => p.paint());
    if (!win) return;
    const n = unread();
    win.querySelector(".acn-readall").hidden = !n || winPanel.tab !== "platform";
  }

  async function markAllRead() {
    if (!unread()) return;
    try { await api("POST", "anycall-news/all/read"); } catch { return; }
    items.forEach((n) => { n.read = true; });
    paintList(); paintFab();
  }

  function show(on) {
    open = on;
    win.hidden = !on;
    clearTimeout(readTimer);
    if (on) {
      paintList();
      // what stays on screen for a moment counts as read
      if (winPanel.tab === "platform") readTimer = setTimeout(markAllRead, 2500);
    }
    paintFab();
  }

  async function load() {
    if (!document.body.contains(root)) return stop();
    let res;
    try { res = await GET("anycall-news"); } catch { return; }
    items = res.items || [];
    const popped = new Set(store.get(POPPED, []));
    const fresh = items.filter((n) => !n.read && !popped.has(n.id));
    if (fresh.length) {
      store.set(POPPED, [...popped, ...fresh.map((n) => n.id)].slice(-200));
      if (!open) show(true);
    }
    paintList();
    paintFab();
    paintBars();
  }

  function place(x, y) {
    const r = win.getBoundingClientRect();
    const nx = Math.min(Math.max(8, x), window.innerWidth - r.width - 8), ny = Math.min(Math.max(8, y), window.innerHeight - 60);
    win.style.left = nx + "px"; win.style.top = ny + "px"; win.style.right = "auto"; win.style.bottom = "auto";
    return [nx, ny];
  }

  function drag(e) {
    if (e.button !== 0 || e.target.closest("button") || window.innerWidth < 720) return;
    const r = win.getBoundingClientRect(), dx = e.clientX - r.left, dy = e.clientY - r.top;
    let last = null;
    const move = (ev) => { last = place(ev.clientX - dx, ev.clientY - dy); };
    const up = () => { document.removeEventListener("pointermove", move); document.removeEventListener("pointerup", up); if (last) store.set(POS, last); };
    document.addEventListener("pointermove", move); document.addEventListener("pointerup", up);
    e.preventDefault();
  }

  function stop() { clearInterval(timer); timer = null; }

  function mount() {
    if (root && document.body.contains(root)) return;
    countEl = h("span", { class: "acn-n", hidden: true });
    fab = h("button", { class: "acn-fab", type: "button", hidden: true, "aria-label": "Updates from Any Call", onclick: () => show(true) }, icon("l-bell"), countEl);
    winPanel = panel();
    winPanel.onTab = (k) => { paintList(); if (k === "platform") { clearTimeout(readTimer); readTimer = setTimeout(markAllRead, 2500); } };
    const head = h("div", { class: "acn-head", onpointerdown: drag },
      h("div", { class: "acn-title" }, icon("l-megaphone"), h("b", {}, "Any Call news")),
      h("button", { class: "btn xs acn-readall", type: "button", hidden: true, onclick: markAllRead }, "Mark all read"),
      h("button", { class: "acn-x", type: "button", title: "Minimise", "aria-label": "Minimise", onclick: () => show(false) }, icon("l-x")));
    win = h("section", { class: "acn-win", hidden: true, role: "dialog", "aria-label": "Any Call news" }, head, winPanel.el,
      h("div", { class: "acn-foot muted" }, "From Any Call to every Any Call Switch. Checked every 5 minutes."));
    root = h("div", { class: "acn-root" }, win, fab);
    document.body.append(root);
    const pos = store.get(POS, null);
    if (Array.isArray(pos) && window.innerWidth >= 720) requestAnimationFrame(() => place(pos[0], pos[1]));
    document.addEventListener("keydown", (e) => { if (e.key === "Escape" && open && document.activeElement && win.contains(document.activeElement)) show(false); });
    load();
    stop();
    timer = setInterval(() => { if (!document.hidden) load(); }, 60000);
  }

  function unmount() { stop(); if (root) root.remove(); root = null; win = null; winPanel = null; open = false; items = []; bars.clear(); panels.clear(); }

    /* "Any Call news" page (Overview menu): the same two tabs, full width. */
  function page(rootEl) {
    const p = panel();
    p.el.classList.add("acn-page");
    p.onTab = () => {};
    rootEl.append(h("div", { class: "card acn-page-card" }, p.el));
    if (!items.length) load(); else p.paint();
    setTimeout(markAllRead, 2500);
  }

  window.acsNews = { mount, unmount, reload: load, banner, page };
})();
