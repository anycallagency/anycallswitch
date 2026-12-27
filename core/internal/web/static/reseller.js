/* Any Call Switch reseller portal (/reseller). Plain JavaScript, no build step. Helpers live in core.js. Owned by the clients module. */
"use strict";

const R = { me: null, timers: [], brand: null };
const rapi = makeApi("/api/reseller/", {
  unauthorized: () => { R.me = null; resellerSignIn(); },
  skip401: (p) => p === "login" || p === "me",
});
const RGET = (p) => rapi("GET", p);
const rClear = () => { R.timers.forEach(clearInterval); R.timers = []; };
const rEvery = (ms, fn) => R.timers.push(setInterval(fn, ms));
const rparam = (k) => new URLSearchParams(location.hash.split("?")[1] || "").get(k);
const rpath = () => (location.hash.replace(/^#\/?/, "") || "dashboard").split("?")[0];
const rMono = (v) => h("span", { class: "mono" }, noPlus(v) ?? "");
const rDash = () => h("span", { class: "muted" }, "—");
const rAgo = (t) => (t ? fmtAgo((Date.now() - new Date(t).getTime()) / 1000) + " ago" : "—");
const rSigned = (v, d = 2) => h("span", { class: "num " + (Number(v) < 0 ? "bad" : Number(v) > 0 ? "good" : "") }, fmtMoney(v, d));
function rTile(label, value, o = {}) {
  const missing = value === null || value === undefined || value === "";
  if (o.unit && typeof value === "string" && value.endsWith(" " + o.unit)) value = value.slice(0, -o.unit.length - 1); // the unit stands beside it
  return h(o.href ? "a" : "div", { class: "ktile", href: o.href || null },
    h("div", { class: "k-top" }, h("span", { class: "k-label" }, label)),
    h("div", { class: "k-val" }, missing ? h("span", { class: "k-na" }, "Not available") : [h("b", { class: o.tone || "" }, value), o.unit ? h("small", {}, o.unit) : null]),
    o.spark && o.spark.length > 1 ? sparkline(o.spark) : null,
    o.caption ? h("span", { class: "k-cap" }, o.caption) : null);
}
const rGrid = (...tiles) => h("div", { class: "kgrid kstrip" }, tiles.filter(Boolean));
const rHead = (title, right, sub) => h("div", { class: "card-head" }, h("div", {}, h("h2", {}, title), sub ? h("div", { class: "sub" }, sub) : null), h("div", { class: "spacer" }), right || null);
const rFacets = (list, cur, pick) => h("div", { class: "facets", role: "group", "aria-label": "Quick filters" },
  list.map(([k, l, n]) => h("button", { type: "button", "aria-pressed": String(cur === k), onclick: () => pick(k) }, l, n !== undefined ? h("i", {}, fmtInt(n)) : null)));
const rTabs = (list, cur, pick) => h("div", { class: "tabs", role: "tablist" },
  list.map(([k, l]) => h("button", { role: "tab", type: "button", "aria-selected": String(cur === k), onclick: () => pick(k) }, l)));
const rDates = (days, onchange) => {
  const from = h("input", { type: "date", value: daysAgo(days), "aria-label": "From", onchange });
  const to = h("input", { type: "date", value: today(), "aria-label": "To", onchange });
  return { from, to, q: () => `from=${from.value}&to=${to.value}` };
};

const RPAGES = [
  { group: "Overview", icon: "l-dash" },
  { path: "dashboard", label: "Dashboard", page: rDashboard, desc: "Your wallet, customers and calls at a glance." },
  { path: "dialer", label: "Web Dialer", page: rDialer, desc: "Call from the browser on one of your customers' SIP accounts." },
  { group: "Customers", icon: "l-users" },
  { path: "customers", label: "Customers", page: rCustomers, desc: "Each customer is a billing account under your reseller wallet, with an optional portal login. Balances are real money." },
  { path: "sip", label: "SIP Accounts", page: rSIP, desc: "Each SIP account belongs to one of your customers and bills against that customer's plan." },
  { path: "live", label: "Live Calls", page: rLive, desc: "Calls in progress for your customers, one row per call. Refreshes every few seconds." },
  { group: "Billing", icon: "l-wallet" },
  { path: "recharge", label: "Recharge", page: rRecharge, desc: "Add credit to your reseller wallet. Your wallet is the prepaid float that pays the wholesale on every call." },
  { path: "refill", label: "Refill", page: rRefill, desc: "Give a customer credit, or take unused credit back. Your wallet is not charged: it only pays the cost of each call and sets how much credit you can give." },
  { path: "transactions", label: "Transactions", page: rTransactions, desc: "Every balance movement on your reseller wallet and on your customers' accounts. Nothing here can be edited." },
  { group: "Rates & Plans", icon: "l-receipt" },
  { path: "buy-rates", label: "Buy Rates", page: rBuyRates, desc: "What each destination costs you: your wholesale cost per minute. Price your plans above these." },
  { path: "plans", label: "My Plans", page: rPlans, desc: "Your price lists: a percentage markup over your cost. Apply a plan to a customer to set their prices in one step." },
  { path: "simulator", label: "Rate Simulator", page: rSimulator, desc: "What a destination costs you, what you charge on a plan, and the margin." },
  { group: "Reports", icon: "l-fileclock" },
  { path: "summary", label: "Summary", page: rSummary, desc: "Calls in your scope summed per day, month or customer. Figures are what was recorded when each call was rated." },
  { path: "cdr", label: "CDR", page: (root) => rCalls(root, "all"), desc: "Every call by your customers, one row per call." },
  { path: "failed", label: "Failed Calls", page: (root) => rCalls(root, "failed"), desc: "Calls that were routed but never connected. Failed calls are not billed." },
  { path: "blocked", label: "Blocked Calls", page: (root) => rCalls(root, "blocked"), desc: "Calls refused by a rule before routing. The rule that refused each call is named." },
  { group: "White-label", icon: "l-badge" },
  { path: "branding", label: "Branding", page: rBranding, desc: "Your logo, name, colours and support details, shown on your custom-domain sign-in page." },
  { path: "domain", label: "Custom Domain", page: rDomain, desc: "Serve your sign-in page from your own domain." },
  { group: "Account", icon: "l-user" },
  { path: "tickets", label: "Tickets", page: rTickets, desc: "Ask your provider for help." },
  { path: "security", label: "Security", page: rSecurity, desc: "Your password and the devices signed in to your account." },
];
window.addEventListener("hashchange", () => R.me && rShell());
document.addEventListener("DOMContentLoaded", rBoot);

async function rBoot() {
  try { R.brand = await (await fetch("/api/reseller/brand")).json(); } catch { R.brand = {}; }
  setZone(R.brand.timezone);
  rApplyBrand(R.brand);
  try { R.me = await RGET("me"); rApplyBrand(R.me); rShell(); } catch { if (!R.me) resellerSignIn(); }
}

// rApplyBrand sets the page title and the reseller's own colours through the CSSOM, and the currency of the amounts.
function rApplyBrand(b) {
  if (!b) return;
  if (b.currency) setMoneyStyle(b.currency === "USD" ? "symbol" : "code", b.currency);
  if (b.page_title || b.brand_name) document.title = b.page_title || `${b.brand_name} · Reseller portal`;
  const st = document.documentElement.style;
  if (b.primary_color) st.setProperty("--accent", b.primary_color); else st.removeProperty("--accent");
  if (b.accent_color) st.setProperty("--led", b.accent_color); else st.removeProperty("--led");
}
const rBrandMark = (b, size) => (b && b.logo ? h("img", { class: "rs-logo", src: b.logo, alt: "", width: size, height: size }) : signalMark(size));

function resellerSignIn() {
  rClear();
  document.querySelectorAll(".scrim, .dialog").forEach((el) => el.remove());
  const b = R.brand || {};
  const err = h("div", { class: "err", role: "alert" });
  const user = h("input", { type: "text", name: "username", autocomplete: "username", required: true, autofocus: true });
  const pass = h("input", { type: "password", name: "password", autocomplete: "current-password", required: true });
  const btn = h("button", { class: "btn primary", type: "submit" }, "Sign in");
  document.getElementById("app").replaceChildren(h("div", { class: "signin rs-signin" },
    h("div", { class: "signin-art" },
      h("div", { class: "brand" }, rBrandMark(b, 32), h("b", {}, b.brand_name || "Any Call Switch", h("small", {}, "Reseller portal"))),
      h("div", {}, h("h2", {}, "Your brand, your customers, your margin."),
        h("p", {}, "Create customers and SIP accounts, set your own prices over your cost, refill your customers and see every call with what it earned.")),
      b.support_email || b.support_phone ? h("p", { class: "muted small" }, "Help: ", b.support_email || "", b.support_email && b.support_phone ? " · " : "", b.support_phone || "") : h("div")),
    h("div", { class: "signin-form" },
      h("form", { onsubmit: async (e) => {
        e.preventDefault(); err.textContent = ""; btn.disabled = true;
        try { R.me = await rapi("POST", "login", { username: user.value, password: pass.value }); rApplyBrand(R.me); rShell(); }
        catch (x) { err.textContent = x.message; btn.disabled = false; pass.select(); }
      } },
        h("h1", {}, "Sign in"),
        h("p", { class: "muted" }, "Use the reseller username (or email) and password your provider gave you."),
        h("label", { class: "field" }, h("span", {}, "Username or email"), user),
        h("label", { class: "field" }, h("span", {}, "Password"), pass),
        err, btn,
        h("p", { class: "muted small" }, "Forgot the password? Ask your provider to reset it.")))));
}

async function rSignOut() { await rapi("POST", "logout").catch(() => {}); R.me = null; resellerSignIn(); }

function rShell() {
  rClear();
  document.querySelectorAll(".scrim, .dialog").forEach((el) => el.remove());
  const pages = RPAGES.filter((p) => !p.group);
  const cur = pages.find((p) => p.path === rpath()) || pages[0];
  const me = R.me;
  const sections = [];
  for (const p of RPAGES) {
    if (p.group) sections.push({ group: p.group, icon: p.icon, items: [] });
    else sections[sections.length - 1].items.push(p);
  }
  const scrim = h("div", { class: "scrim-nav", onclick: () => closeNav() });
  const closeNav = () => { rail.classList.remove("open"); scrim.classList.remove("open"); };
  const balance = h("b", {}, fmtMoney(me.balance));
  const rail = h("aside", { class: "rail", "aria-label": "Navigation" },
    h("a", { class: "brand", href: "#/dashboard" }, rBrandMark(me, 30), h("span", {}, h("b", {}, me.brand_name || me.name), h("small", {}, "Reseller"))),
    h("nav", { class: "nav", "aria-label": "Reseller" }, sections.map((sc) => h("section", {},
      h("button", { class: "nav-group", type: "button", "aria-expanded": "true", onclick: (e) => {
        const sec = e.currentTarget.parentElement; const open = !sec.classList.toggle("collapsed"); e.currentTarget.setAttribute("aria-expanded", String(open));
      } }, icon(sc.icon), sc.group, h("span", { class: "n" }, sc.items.length), icon("l-chev")),
      h("div", { class: "nav-items" }, sc.items.map((p) => h("a", { href: "#/" + p.path, "aria-current": p === cur ? "page" : null, onclick: closeNav }, p.label)))))),
    h("div", { class: "rail-foot" }, h("h6", {}, "Wallet"), h("a", { class: "portal-balance", href: "#/recharge" }, balance, h("span", {}, "Recharge"))));
  const themeBtn = h("button", { class: "hbtn", type: "button", "aria-label": "Toggle light or dark", title: "Light or dark", onclick: () => { toggleTheme(); paintTheme(); } });
  const paintTheme = () => themeBtn.replaceChildren(icon(document.documentElement.dataset.theme === "light" ? "l-moon" : "l-sun"));
  paintTheme();
  const initials = (me.username || "?").replace(/[^a-z0-9]/gi, "").slice(0, 2) || "?";
  const head = h("div", { class: "page-head" }, h("div", {}, h("h1", {}, cur.label), cur.desc ? h("p", {}, cur.desc) : null));
  const pageRoot = h("div", { class: "page" });
  const balChip = h("b", {}, fmtMoney(me.balance));
  document.getElementById("app").replaceChildren(h("div", { class: "shell rs-shell" }, scrim, rail,
    h("div", { class: "main" },
      h("header", { class: "topbar" },
        h("button", { class: "burger", type: "button", "aria-label": "Open navigation", onclick: () => { rail.classList.add("open"); scrim.classList.add("open"); } }, icon("l-menu")),
        h("span", { class: "mobile-brand" }, rBrandMark(me, 22), h("b", {}, me.brand_name || me.name)),
        h("div", { class: "crumb" }, h("small", {}, "Reseller portal"), h("b", {}, cur.label)),
        h("div", { class: "flex" }),
        h("div", { class: "hgroup" }, h("a", { class: "schip", href: "#/recharge", title: "Your wallet: pays the wholesale on every call" }, icon("l-wallet"), "Wallet ", balChip)),
        h("span", { class: "hsep", "aria-hidden": "true" }),
        h("div", { class: "hgroup" }, themeBtn),
        h("span", { class: "hsep", "aria-hidden": "true" }),
        h("div", { class: "hgroup" },
          h("a", { class: "profile", href: "#/security" }, h("i", { class: "avatar" }, initials), h("span", {}, h("b", {}, me.username), h("small", {}, me.name))),
          h("button", { class: "hbtn logout", type: "button", "aria-label": "Sign out", title: "Sign out", onclick: rSignOut }, icon("l-logout")))),
      h("main", { class: "content" }, head, pageRoot),
      h("footer", { class: "statusbar" }, h("span", { class: "brandname" }, me.brand_name || me.name), h("span", { class: "flex" }),
        me.support_email ? h("span", {}, me.support_email) : null, h("span", {}, `© ${new Date().getFullYear()}`)))));
  R.head = head;
  Promise.resolve(cur.page(pageRoot)).catch((e) => pageRoot.replaceChildren(h("div", { class: "card empty" }, h("b", {}, "This page could not load."), e.message)));
  rEvery(30000, async () => { try { R.me = await RGET("me"); balance.textContent = fmtMoney(R.me.balance); balChip.textContent = fmtMoney(R.me.balance); } catch { /* signed out */ } });
}

// ------------------------------------------------------------------ Overview
async function rDashboard(root) {
  const d = await RGET("dashboard");
  if (R.head) R.head.querySelector("h1").textContent = "Reseller Operations";
  const w = d.wallet || {}, c = d.clients || {}, sp = d.sip || {}, t = d.today || {}, m = d.month || {};
  const series = d.series || [];
  const asr = (x) => (Number(x.attempts) ? ((100 * Number(x.answered)) / Number(x.attempts)).toFixed(1) + "%" : "—");
  root.replaceChildren(
    rGrid(
      rTile("Wallet balance", fmtMoney(w.balance), { unit: w.currency, tone: Number(w.balance) < 0 ? "bad" : "", caption: "your prepaid float", href: "#/recharge" }),
      rTile("Customers", `${fmtInt(c.active)} / ${fmtInt(c.total)}`, { caption: "active / total", href: "#/customers" }),
      rTile("SIP accounts", fmtInt(sp.total), { caption: `${fmtInt(sp.active)} active`, href: "#/sip" }),
      rTile("Live calls", fmtInt(d.live), { caption: "in progress now", href: "#/live" }),
      rTile("Calls today", fmtInt(t.answered), { caption: `${fmtInt(t.failed)} failed · ${fmtInt(t.blocked)} blocked` })),
    rGrid(
      rTile("Revenue · 30 days", fmtMoney(m.revenue), { unit: MONEY.code, caption: "billed to your customers", spark: series.map((x) => Number(x.revenue)) }),
      rTile("Wholesale · 30 days", fmtMoney(m.cost), { unit: MONEY.code, caption: "paid from your wallet" }),
      rTile("Margin · 30 days", fmtMoney(m.margin), { unit: MONEY.code, tone: Number(m.margin) < 0 ? "bad" : "good", caption: "revenue − wholesale", spark: series.map((x) => Number(x.revenue) - Number(x.cost)) }),
      rTile("Minutes · 30 days", fmtInt(Math.round(Number(m.seconds || 0) / 60)), { caption: `${fmtInt(m.answered)} answered calls` })),
    h("div", { class: "cols-2" },
      h("div", { class: "card" }, rHead("Calls"), table([
        { label: "", render: (x) => h("b", {}, x.label) },
        { label: "Attempts", num: true, render: (x) => fmtInt(x.attempts) },
        { label: "Answered", num: true, render: (x) => fmtInt(x.answered) },
        { label: "ASR", num: true, render: (x) => asr(x) },
        { label: "Minutes", num: true, render: (x) => fmtInt(Math.round(Number(x.seconds || 0) / 60)) },
        { label: "Failed", num: true, render: (x) => fmtInt(x.failed) },
        { label: "Blocked", num: true, render: (x) => fmtInt(x.blocked) },
      ], [{ label: "Today", ...t }, { label: "Last 30 days", ...m }])),
      h("div", { class: "card" }, rHead("Top customers · 30 days", h("a", { href: "#/summary" }, "Summary →")), table([
        { label: "Customer", render: (x) => h("b", {}, x.name) },
        { label: "Calls", num: true, render: (x) => fmtInt(x.calls) },
        { label: "Revenue", num: true, render: (x) => fmtMoney(x.revenue) },
        { label: "Margin", num: true, render: (x) => rSigned(x.margin) },
      ], d.top || [], { emptyTitle: "No billed calls yet.", emptyText: "Customers' calls show here once they are answered." }))),
    series.length > 1 ? h("div", { class: "card" }, rHead("Revenue and wholesale, last 14 days"),
      h("div", { class: "pad" }, lineChart([{ values: series.map((x) => Number(x.revenue)), cls: "a" }, { values: series.map((x) => Number(x.cost)), cls: "b" }], series.map((x) => String(x.day).slice(5, 10)), "Revenue and wholesale per day"))) : null);
}

async function rDialer(root) {
  if (typeof dialerWidget === "function") {
    return dialerWidget(root, { api: (m, p, b) => rapi(m, p, b), searchable: true });
  }
  root.replaceChildren(h("div", { class: "card empty" }, h("b", {}, "The web dialer is coming."),
    "You will be able to call from the browser on one of your customers' SIP accounts. Until then use any SIP phone with the details under SIP Accounts."));
}

// ------------------------------------------------------------------ Customers
async function rCustomers(root) {
  let filter = "", q = "";
  const strip = h("div");
  const facetBox = h("div");
  const body = h("div");
  const search = h("input", { type: "search", placeholder: "Search name, email, company or phone", "aria-label": "Search customers", oninput: debounce(() => { q = search.value; load(); }, 250) });
  let plans = [];
  root.replaceChildren(strip, h("div", { class: "toolbar" }, search, facetBox, h("div", { class: "spacer" }),
    h("button", { class: "btn primary", onclick: () => rEditCustomer(null, plans, load) }, icon("plus"), "New customer")), h("div", { class: "card" }, body));
  async function load() {
    const [res, pl] = await Promise.all([RGET(`customers?q=${encodeURIComponent(q)}&filter=${filter}`), RGET("plans")]);
    plans = pl.rows;
    const t = res.tiles || {};
    strip.replaceChildren(rGrid(
      rTile("Active accounts", fmtInt(t.active)),
      rTile("Prepaid balance", fmtMoney(t.prepaid_balance), { unit: MONEY.code, caption: "the sum across your prepaid customers" }),
      rTile("Postpaid exposure", fmtMoney(t.postpaid_exposure), { unit: MONEY.code, caption: "credit limits you gave" }),
      rTile("Disabled", fmtInt(t.disabled))));
    facetBox.replaceChildren(rFacets([["", "All"], ["active", "Active"], ["disabled", "Disabled"], ["no_portal", "No portal login"]], filter, (k) => { filter = k; load(); }));
    body.replaceChildren(table([
      { label: "Customer", render: (r) => h("div", { class: "stack" }, h("b", {}, r.name), r.company ? h("small", { class: "muted" }, r.company) : null) },
      { label: "Portal login", render: (r) => (r.portal_enabled ? rMono(r.email) : rDash()) },
      { label: "Plan", render: (r) => r.plan || h("span", { class: "badge warn" }, "No plan") },
      { label: "Balance", num: true, render: (r) => rSigned(r.balance) },
      { label: "Credit", num: true, render: (r) => (r.billing === "postpaid" ? fmtMoney(r.credit_limit) : rDash()) },
      { label: "SIP", num: true, render: (r) => fmtInt(r.sip_count) },
      { label: "Concurrent", num: true, render: (r) => (r.max_channels ? fmtInt(r.max_channels) : "∞") },
      { label: "CPS", num: true, render: (r) => (r.cps_limit ? fmtInt(r.cps_limit) : "∞") },
      { label: "Created", render: (r) => rMono(fmtDate(r.created_at)) },
      { label: "Status", render: (r) => statusBadge(r.status) },
    ], res.rows, { onRow: (r) => rEditCustomer(r, plans, load), emptyTitle: "No customers yet", emptyText: "Create a customer, give it a plan and a SIP account, then refill it." }));
  }
  await load();
}

function rEditCustomer(row, plans, done) {
  const active = plans.filter((p) => p.status === "active" || (row && p.id === row.plan_id));
  const f = form([
    { type: "heading", label: "Account" },
    { name: "name", label: "Name", required: true },
    { name: "company", label: "Company" },
    { name: "email", label: "Email", type: "email", help: "Their portal sign-in name. Must be unique." },
    { name: "phone", label: "Phone" },
    { name: "country", label: "Country" },
    { type: "heading", label: "Billing and limits" },
    { name: "plan_id", label: "Plan", type: "select", int: true, options: [["", "No plan (cannot call)"], ...active.map((p) => [p.id, `${p.name} (+${Number(p.markup_percent)}%)`])], help: "The customer pays the prices of this plan." },
    { name: "billing", label: "Billing", type: "select", options: [["prepaid", "Prepaid"], ["postpaid", "Postpaid"]] },
    { name: "credit_limit", label: "Credit limit", type: "money", help: "Postpaid only: how far below zero the customer may go." },
    { name: "max_channels", label: "Calls at once", type: "number", help: "0 = no limit." },
    { name: "cps_limit", label: "New calls per second", type: "number", help: "0 = no limit." },
    { name: "max_sip_accounts", label: "SIP account limit", type: "number", help: "0 = no limit." },
    row ? { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["suspended", "Disabled"]] } : null,
    !row ? { name: "portal_password", label: "Portal password", type: "password", help: "Optional. Turns on the customer portal sign-in with their email." } : null,
  ], row ? { ...row, plan_id: row.plan_id ?? "" } : { billing: "prepaid", max_channels: 0, cps_limit: 0, max_sip_accounts: 0 });
  const save = h("button", { class: "btn primary", onclick: busy(async () => {
    const v = f.read();
    v.plan_id = v.plan_id ?? 0;
    if (row) await run(() => rapi("PATCH", `customers/${row.id}`, v), "Customer saved.");
    else await run(() => rapi("POST", "customers", v), "Customer created.");
    close(); done();
  }) }, row ? "Save" : "Create customer");
  const extra = row ? h("div", { class: "rs-actions" },
    h("a", { class: "btn small", href: `#/refill?customer=${row.id}` }, "Refill"),
    h("a", { class: "btn small", href: `#/sip?customer=${row.id}` }, "SIP accounts"),
    h("a", { class: "btn small", href: `#/cdr?customer=${row.id}` }, "Calls"),
    h("button", { class: "btn small", onclick: busy(async () => {
      const res = await run(() => rapi("POST", `customers/${row.id}/portal`, { enabled: true, generate: true }), "Portal sign-in turned on.");
      showOnce("Customer portal password", `Give this to ${row.name}. They sign in at ${location.origin}/portal with ${row.email}. It is shown only once.`, res.password);
      close(); done();
    }) }, row.portal_enabled ? "New portal password" : "Turn on portal login"),
    row.portal_enabled ? h("button", { class: "btn small", onclick: busy(async () => { await run(() => rapi("POST", `customers/${row.id}/portal`, { enabled: false }), "Portal sign-in turned off."); close(); done(); }) }, "Turn off portal login") : null) : null;
  const close = drawer(row ? row.name : "New customer", h("div", {}, extra, f.el), [save]);
}

async function rSIP(root) {
  let q = "", cust = rparam("customer") || "";
  const body = h("div"), strip = h("div"), info = h("div");
  const search = h("input", { type: "search", placeholder: "Search username, caller ID, IP or customer", "aria-label": "Search SIP accounts", oninput: debounce(() => { q = search.value; load(); }, 250) });
  const custs = (await RGET("customers")).rows;
  const custSel = h("select", { "aria-label": "Customer", onchange: () => { cust = custSel.value; load(); } }, h("option", { value: "" }, "All customers"),
    custs.map((c) => h("option", { value: c.id, selected: String(c.id) === cust }, c.name)));
  root.replaceChildren(strip, h("div", { class: "toolbar" }, search, custSel, h("div", { class: "spacer" }),
    h("button", { class: "btn primary", onclick: () => rEditSIP(null, custs, load) }, icon("plus"), "New SIP account")), info, h("div", { class: "card" }, body));
  async function load() {
    const res = await RGET(`sip-accounts?q=${encodeURIComponent(q)}&customer_id=${cust}`);
    const t = res.tiles || {};
    strip.replaceChildren(rGrid(rTile("SIP accounts", fmtInt(t.total)), rTile("Password accounts", fmtInt(t.total - t.ip_peers), { caption: "register with a username and secret" }),
      rTile("Dedicated IP peers", fmtInt(t.ip_peers), { caption: "authenticate by source address, never register" }),
      rTile("Server", res.server, { caption: `port ${res.port} · UDP/TCP` })));
    body.replaceChildren(table([
      { label: "Username", render: (r) => h("b", { class: "mono" }, r.username) },
      { label: "Customer", render: (r) => r.customer },
      { label: "Sign-in", render: (r) => h("span", { class: "badge" }, r.auth_type === "ip" ? "IP" : "Password") },
      { label: "Secret", render: (r) => (r.secret ? rSecret(r.secret) : rDash()) },
      { label: "IP", render: (r) => (r.ip_allow ? rMono(r.ip_allow) : rDash()) },
      { label: "Caller ID", render: (r) => (r.callerid ? rMono(r.callerid) : rDash()) },
      { label: "Calls at once", num: true, render: (r) => (r.max_channels ? fmtInt(r.max_channels) : "∞") },
      { label: "Status", render: (r) => statusBadge(r.status) },
      { label: "Created", render: (r) => rMono(fmtDate(r.created_at)) },
    ], res.rows, { onRow: (r) => rEditSIP(r, custs, load), emptyTitle: "No SIP accounts yet", emptyText: "Create one for a customer; it bills against that customer's plan." }));
  }
  await load();
}
function rSecret(secret) {
  const v = h("span", { class: "mono" }, "••••••••");
  let shown = false;
  return h("span", { class: "rs-secret" }, v,
    h("button", { class: "btn small", type: "button", onclick: () => { shown = !shown; v.textContent = shown ? secret : "••••••••"; } }, "Show"),
    h("button", { class: "btn small", type: "button", onclick: async () => { try { await navigator.clipboard.writeText(secret); toast("Copied."); } catch { /* */ } } }, "Copy"));
}
function rEditSIP(row, custs, done) {
  const f = form([
    !row ? { name: "customer_id", label: "Customer", type: "select", int: true, required: true, options: custs.map((c) => [c.id, c.name]) } : null,
    !row ? { name: "username", label: "Username", required: true, help: "3 to 40 letters, digits, dots, dashes or underscores. Cannot be changed later." } : null,
    { name: "auth_type", label: "Sign-in", type: "select", options: [["password", "Username and password (registers)"], ["ip", "Dedicated IP (no registration)"]] },
    { name: "secret", label: "Password", type: "password", keepSecret: !!row, help: row ? "Leave empty to keep it." : "Leave empty to generate one." },
    { name: "ip_allow", label: "IP address", help: "For IP sign-in: the address the customer calls from." },
    { name: "callerid", label: "Caller ID", help: "Digits only, e.g. 14155550100." },
    { name: "max_channels", label: "Calls at once", type: "number", help: "0 = no limit." },
    row ? { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["disabled", "Disabled"]] } : null,
  ], row || { auth_type: "password", max_channels: 0 });
  const close = drawer(row ? `SIP account ${row.username}` : "New SIP account", f.el, [
    row ? h("button", { class: "btn danger", onclick: busy(async () => {
      if (await confirmBox(`Delete ${row.username}?`, "The phone using it stops working at once.", "Delete", true)) { await run(() => rapi("DELETE", `sip-accounts/${row.id}`), "SIP account deleted."); close(); done(); }
    }) }, "Delete") : null,
    h("button", { class: "btn primary", onclick: busy(async () => {
      const v = f.read();
      if (row) await run(() => rapi("PATCH", `sip-accounts/${row.id}`, v), "Saved.");
      else {
        const res = await run(() => rapi("POST", "sip-accounts", v), "SIP account created.");
        if (res.secret) showOnce("SIP password", `The generated password for ${v.username}. You can see it again under SIP Accounts.`, res.secret);
      }
      close(); done();
    }) }, row ? "Save" : "Create")].filter(Boolean));
}

async function rLive(root) {
  let paused = false;
  const strip = h("div"), body = h("div");
  const pause = h("button", { class: "btn", onclick: () => { paused = !paused; pause.textContent = paused ? "Resume" : "Pause"; } }, "Pause");
  root.replaceChildren(strip, h("div", { class: "toolbar" }, h("div", { class: "spacer" }), pause, h("button", { class: "btn", onclick: () => load() }, "Refresh now")), h("div", { class: "card" }, body));
  async function load() {
    const res = await RGET("live");
    strip.replaceChildren(rGrid(rTile("Active calls", fmtInt(res.tiles.active)), rTile("Customers on calls", fmtInt(res.tiles.customers))));
    body.replaceChildren(table([
      { label: "Started", render: (r) => rMono(fmtTime(r.started_at)) },
      { label: "Customer", render: (r) => h("b", {}, r.customer) },
      { label: "SIP user", render: (r) => rMono(r.sip_account) },
      { label: "From", render: (r) => rMono(r.src) },
      { label: "To", render: (r) => rMono(r.dst) },
      { label: "Duration", num: true, render: (r) => fmtDur(r.seconds) },
      { label: "Rate /min", num: true, render: (r) => fmtRate(r.sell_rate) },
      { label: "Longest", num: true, render: (r) => fmtDur(r.max_seconds) },
    ], res.rows, { emptyTitle: "No calls right now.", emptyText: "Calls by your customers show here while they are in progress." }));
  }
  rEvery(4000, () => !paused && load().catch(() => {}));
  await load();
}

// ------------------------------------------------------------------ Billing
async function rRecharge(root) {
  const res = await RGET("recharge");
  const w = res.wallet || {}, t = res.tiles || {};
  const add = h("button", { class: "btn primary", onclick: () => {
    const f = form([
      { name: "payment_method_id", label: "Method", type: "select", int: true, options: [["", "Other / bank transfer"], ...res.methods.map((m) => [m.id, m.name])] },
      { name: "amount", label: `Amount (${MONEY.code})`, type: "money", required: true, placeholder: "100" },
      { name: "reference", label: "Payment reference", help: "The transfer or transaction id, so your provider can match the payment." },
      { name: "note", label: "Note", wide: true },
    ], {});
    const how = h("div", { class: "note" });
    const paintHow = () => { const m = res.methods.find((x) => String(x.id) === f.inputs.payment_method_id.value); how.replaceChildren(m ? (m.instructions || `${m.name}: from ${fmtMoney(m.min_amount)} to ${fmtMoney(m.max_amount)}.`) : "Send the money to your provider, then record it here with the reference."); };
    f.inputs.payment_method_id.onchange = paintHow; paintHow();
    const close = drawer("Add balance", h("div", {}, how, f.el, h("p", { class: "muted small" }, "Your wallet is credited as soon as your provider confirms the payment.")), [
      h("button", { class: "btn primary", onclick: busy(async () => { await run(() => rapi("POST", "recharge", f.read()), "Recharge recorded. It shows as confirming until your provider approves it."); close(); rRecharge(root); }) }, "Send")]);
  } }, icon("plus"), "Add balance");
  root.replaceChildren(
    rGrid(rTile("Current balance", fmtMoney(w.balance), { unit: w.currency, tone: Number(w.balance) < 0 ? "bad" : "", caption: "confirmed payments only" }),
      rTile("Topped up · 30 days", fmtMoney(t.topped_up_30d), { unit: MONEY.code }),
      rTile("Confirming", fmtMoney(t.pending_amount), { unit: MONEY.code, tone: Number(t.pending_count) ? "warn" : "", caption: `${fmtInt(t.pending_count)} waiting for your provider` }),
      rTile("Total funded", fmtMoney(w.total_funded), { unit: MONEY.code, caption: "sets how much credit you can give" })),
    h("div", { class: "toolbar" }, h("div", { class: "spacer" }), add),
    h("div", { class: "card" }, rHead("Your recharges"), table([
      { label: "Requested", render: (r) => rMono(fmtTime(r.created_at)) },
      { label: "Amount", num: true, render: (r) => fmtMoney(r.amount) },
      { label: "Method", render: (r) => r.method || "Other" },
      { label: "Reference", render: (r) => rMono(r.reference || "—") },
      { label: "Status", render: (r) => statusBadge(r.status === "approved" ? "paid" : r.status === "pending" ? "pending" : "failed", r.status === "pending" ? "confirming" : r.status) },
      { label: "Decided", render: (r) => (r.decided_at ? rMono(fmtTime(r.decided_at)) : rDash()) },
    ], res.rows, { emptyTitle: "No recharges yet.", emptyText: "Press Add balance to top up your wallet." })));
}

async function rRefill(root) {
  const res = await RGET("refill");
  const t = res.tiles || {};
  const open = (action, custID) => {
    const f = form([
      { name: "customer_id", label: "Customer", type: "select", int: true, options: res.customers.map((c) => [c.id, `${c.name} (${fmtMoney(c.balance)})`]) },
      { name: "amount", label: `Amount (${MONEY.code})`, type: "money", required: true, placeholder: "10" },
      { name: "note", label: "Note", wide: true, placeholder: action === "refill" ? "Paid in cash" : "Unused credit returned" },
    ], { customer_id: custID || (res.customers[0] || {}).id });
    const close = drawer(action === "refill" ? "Refill customer" : "Take back credit", h("div", {},
      h("p", { class: "muted" }, action === "refill" ? (t.unlimited ? "You may refill any amount." : `You can give ${fmtMoney(t.room)} more. Recharging your wallet raises the limit.`) : "Removes unused credit from the customer's balance. It cannot take more than they have."),
      f.el), [h("button", { class: "btn primary", onclick: busy(async () => {
        const v = { ...f.read(), action };
        const out = await run(() => rapi("POST", "refill", v), action === "refill" ? "Customer refilled." : "Credit taken back.");
        toast(`Customer balance now ${fmtMoney(out.customer_balance)}.`); close(); rRefill(root);
      }) }, action === "refill" ? "Refill" : "Take back")]);
  };
  root.replaceChildren(
    rGrid(rTile("Refill limit left", t.unlimited ? "Unlimited" : fmtMoney(t.room), { unit: t.unlimited ? "" : MONEY.code, caption: t.unlimited ? "no cap" : `${fmtMoney(t.limit)} = ${fmtMoney(t.total_funded)} funded × ${t.factor}` }),
      rTile("Refilled", fmtMoney(t.refilled), { unit: MONEY.code }),
      rTile("Taken back", fmtMoney(t.taken_back), { unit: MONEY.code }),
      rTile("Customers funded", fmtInt(t.customers_funded))),
    h("div", { class: "toolbar" }, h("div", { class: "spacer" }),
      h("button", { class: "btn", disabled: !res.customers.length, onclick: () => open("takeback") }, "Take back"),
      h("button", { class: "btn primary", disabled: !res.customers.length, onclick: () => open("refill") }, icon("plus"), "Refill customer")),
    h("div", { class: "card" }, rHead("Refills and take-backs"), table([
      { label: "When", render: (r) => rMono(fmtTime(r.created_at)) },
      { label: "Customer", render: (r) => h("b", {}, r.customer || "—") },
      { label: "Type", render: (r) => h("span", { class: "badge " + (r.kind === "refill" ? "ok" : "warn") }, r.kind === "refill" ? "REFILL" : "TAKE BACK") },
      { label: "Amount", num: true, render: (r) => rSigned(r.amount) },
      { label: "Customer balance after", num: true, render: (r) => fmtMoney(r.customer_balance_after) },
      { label: "Note", render: (r) => noPlus(r.note) },
    ], res.rows, { emptyTitle: "No refills yet.", emptyText: "Refill a customer to give them credit to call with." })));
  const pre = rparam("customer");
  if (pre && res.customers.some((c) => String(c.id) === pre)) open("refill", Number(pre));
}

async function rTransactions(root) {
  let tab = "all";
  const strip = h("div"), bar = h("div"), body = h("div");
  const dr = rDates(30, () => load());
  root.replaceChildren(strip, bar, h("div", { class: "toolbar" }, dr.from, dr.to, h("div", { class: "spacer" }),
    h("button", { class: "btn", onclick: () => downloadText("transactions.csv", toCSV(["ref", "at", "type", "customer", "amount", "before_balance", "after_balance", "note", "by_whom"], last)) }, "Export CSV")),
    h("div", { class: "card" }, body));
  let last = [];
  async function load() {
    const res = await RGET(`transactions?tab=${tab}&${dr.q()}`);
    last = res.rows;
    const t = res.tiles || {};
    strip.replaceChildren(rGrid(rTile("Wallet balance", fmtMoney(t.balance), { unit: MONEY.code }), rTile("Wallet in · today", fmtMoney(t.wallet_in_today), { unit: MONEY.code, tone: "good" }),
      rTile("Wallet out · today", fmtMoney(t.wallet_out_today), { unit: MONEY.code, caption: "calls and corrections" }), rTile("Rows today", fmtInt(t.rows_today))));
    bar.replaceChildren(rTabs([["all", "All"], ["wallet", "Your wallet"], ["customers", "Customers"], ["refills", "Refills"], ["usage", "Usage"], ["adjust", "Adjustments"]], tab, (k) => { tab = k; load(); }));
    body.replaceChildren(table([
      { label: "When", render: (r) => rMono(tab === "usage" || r.type === "USAGE" ? fmtDate(r.at) : fmtTime(r.at)) },
      { label: "Ref", render: (r) => rMono(r.ref) },
      { label: "Type", render: (r) => h("span", { class: "badge " + ({ TOPUP: "ok", REFILL: "ok", USAGE: "", TAKEBACK: "warn", ADJUST: "warn", REFUND: "warn" }[r.type] || "") }, r.type === "TAKEBACK" ? "TAKE BACK" : r.type === "TOPUP" ? "TOP-UP" : r.type) },
      { label: "Account", render: (r) => (r.side === "wallet" && r.type !== "USAGE" ? h("span", { class: "muted" }, "Your wallet") : r.customer || "") },
      { label: "Amount", num: true, render: (r) => rSigned(r.amount) },
      { label: "Before", num: true, render: (r) => (r.before_balance === null ? "" : fmtMoney(r.before_balance)) },
      { label: "After", num: true, render: (r) => (r.after_balance === null ? "" : fmtMoney(r.after_balance)) },
      { label: "Note", render: (r) => h("small", {}, noPlus(r.note)) },
    ], res.rows, { emptyTitle: "Nothing in this range.", emptyText: "Pick a wider date range or another tab." }));
  }
  await load();
}

// ------------------------------------------------------------------ Rates & Plans
async function rBuyRates(root) {
  let q = "", offset = 0;
  const body = h("div"), pager = h("div", { class: "pager" }), title = h("div");
  const search = h("input", { type: "search", placeholder: "Search prefix or destination", "aria-label": "Search buy rates", oninput: debounce(() => { q = search.value; offset = 0; load(); }, 250) });
  root.replaceChildren(title, h("div", { class: "toolbar" }, search), h("div", { class: "card" }, body, pager));
  async function load() {
    const res = await RGET(`buy-rates?q=${encodeURIComponent(q)}&offset=${offset}&limit=100`);
    if (!res.plan) { title.replaceChildren(); body.replaceChildren(h("div", { class: "empty" }, h("b", {}, "No buy-rate plan yet."), "Your provider has not set the plan you buy at. Ask them to set it.")); return; }
    title.replaceChildren(rGrid(rTile("Your plan", res.plan, { caption: "what the platform charges you" }), rTile("Destinations", fmtInt(res.total))));
    body.replaceChildren(table([
      { label: "Prefix", render: (r) => h("b", { class: "mono" }, r.prefix) },
      { label: "Destination", render: (r) => r.description },
      { label: "Buy rate /min", num: true, render: (r) => fmtRate(r.rate) },
      { label: "Conn fee", num: true, render: (r) => fmtRate(r.connect_fee) },
      { label: "Increment", num: true, render: (r) => `${r.min_seconds || r.increment}/${r.increment}` },
    ], res.rows, { emptyTitle: "No rates match." }));
    pager.replaceChildren(h("span", { class: "muted" }, `${fmtInt(res.total ? offset + 1 : 0)}–${fmtInt(Math.min(offset + 100, res.total))} of ${fmtInt(res.total)}`),
      h("button", { class: "btn small", disabled: offset === 0, onclick: () => { offset -= 100; load(); } }, "Previous"),
      h("button", { class: "btn small", disabled: offset + 100 >= res.total, onclick: () => { offset += 100; load(); } }, "Next"));
  }
  await load();
}

async function rPlans(root) {
  const [res, custs] = await Promise.all([RGET("plans"), RGET("customers")]);
  const edit = (row) => {
    const f = form([
      { name: "name", label: "Plan name", required: true, placeholder: "Retail USA" },
      { name: "markup_percent", label: "Markup over your cost (%)", required: true, placeholder: "20", help: "Every price = your buy rate + this percentage. A price below your cost is not allowed." },
      { name: "description", label: "Description", wide: true },
    ], row ? { ...row, markup_percent: Number(row.markup_percent) } : { markup_percent: 20 });
    const close = drawer(row ? `Edit ${row.name}` : "New plan", f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
      if (row) await run(() => rapi("PATCH", `plans/${row.id}`, f.read()), "Plan saved.");
      else await run(() => rapi("POST", "plans", f.read()), "Plan created from your buy rates.");
      close(); rPlans(root);
    }) }, row ? "Save" : "Create plan")]);
  };
  const planSel = h("select", { "aria-label": "Plan" }, res.rows.filter((p) => p.status === "active").map((p) => h("option", { value: p.id }, p.name)));
  const custSel = h("select", { "aria-label": "Customer" }, custs.rows.map((c) => h("option", { value: c.id }, `${c.name}${c.plan ? ` (now ${c.plan})` : ""}`)));
  root.replaceChildren(
    h("div", { class: "toolbar" }, h("div", { class: "spacer" }), h("button", { class: "btn primary", onclick: () => edit(null) }, icon("plus"), "New plan")),
    h("div", { class: "card" }, rHead("Your plans"), table([
      { label: "Plan", render: (r) => h("div", { class: "stack" }, h("b", {}, r.name), r.description ? h("small", { class: "muted" }, r.description) : null) },
      { label: "Platform plan", render: (r) => r.platform_plan || "—" },
      { label: "Pricing", render: (r) => `Cost + ${Number(r.markup_percent)}%` },
      { label: "Rates", num: true, render: (r) => fmtInt(r.rates) },
      { label: "Customers", num: true, render: (r) => fmtInt(r.customers) },
      { label: "Status", render: (r) => statusBadge(r.status) },
      { label: "", render: (r) => h("div", { class: "row-actions" },
        h("button", { class: "btn small", onclick: () => rPlanRates(r) }, "Rates"),
        h("button", { class: "btn small", onclick: () => edit(r) }, "Edit"),
        h("button", { class: "btn small", title: "Re-price every rate from your current buy rates", onclick: busy(async () => { const o = await run(() => rapi("POST", `plans/${r.id}/sync`), "Plan re-priced from your buy rates."); toast(`${fmtInt(o.rates)} rates.`); rPlans(root); }) }, "Re-price"),
        h("button", { class: "btn small", onclick: busy(async () => { await run(() => rapi("PATCH", `plans/${r.id}`, { status: r.status === "active" ? "disabled" : "active" }), "Saved."); rPlans(root); }) }, r.status === "active" ? "Disable" : "Enable"),
        h("button", { class: "btn small danger", onclick: busy(async () => { if (await confirmBox(`Delete ${r.name}?`, "Refused while customers use it.", "Delete", true)) { await run(() => rapi("DELETE", `plans/${r.id}`), "Plan deleted."); rPlans(root); } }) }, "Delete")) },
    ], res.rows, { emptyTitle: "No plans yet", emptyText: "Create a plan: your buy rates plus a markup. Then apply it to a customer." })),
    h("div", { class: "card" }, rHead("Apply a plan to a customer", null, "Sets the customer's prices in one step. Their next call uses the new plan."),
      res.rows.length && custs.rows.length ? h("div", { class: "toolbar pad" }, planSel, custSel, h("button", { class: "btn primary", onclick: busy(async () => {
        await run(() => rapi("POST", `plans/${planSel.value}/apply`, { customer_id: Number(custSel.value) }), "Plan applied."); rPlans(root);
      }) }, "Apply")) : h("p", { class: "pad muted" }, "Create a plan and a customer first.")));
}

async function rPlanRates(plan) {
  let q = "";
  const body = h("div");
  const search = h("input", { type: "search", placeholder: "Search prefix or destination", "aria-label": "Search rates", oninput: debounce(() => { q = search.value; load(); }, 250) });
  drawer(`${plan.name} — rates`, h("div", {}, h("p", { class: "muted" }, "Set a price by hand. A price below your cost is refused. Re-price replaces hand-set prices."), search, body), [], { wide: true });
  async function load() {
    const res = await RGET(`plans/${plan.id}/rates?q=${encodeURIComponent(q)}&limit=200`);
    body.replaceChildren(table([
      { label: "Prefix", render: (r) => h("b", { class: "mono" }, r.prefix) },
      { label: "Destination", render: (r) => r.description },
      { label: "Your price /min", render: (r) => {
        const inp = h("input", { value: Number(r.rate).toFixed(6), inputmode: "decimal", class: "rs-rate", "aria-label": `Price for ${r.prefix}` });
        return h("span", { class: "rs-secret" }, inp, h("button", { class: "btn small", onclick: busy(async () => { await run(() => rapi("PATCH", `plans/${plan.id}/rates/${r.id}`, { rate: inp.value }), "Price saved."); load(); }) }, "Save"));
      } },
      { label: "Your cost", num: true, render: (r) => (r.buy_rate === null ? rDash() : fmtRate(r.buy_rate)) },
      { label: "Margin", num: true, render: (r) => (r.margin === null ? rDash() : rSigned(r.margin, 4)) },
    ], res.rows, { emptyTitle: "No rates match." }), res.total > res.rows.length ? h("p", { class: "muted small" }, `Showing ${res.rows.length} of ${fmtInt(res.total)}. Search to narrow.`) : null);
  }
  await load();
}

async function rSimulator(root) {
  const plans = (await RGET("plans")).rows;
  const f = form([
    { name: "plan_id", label: "Your plan", type: "select", options: [["", "Buy side only"], ...plans.map((p) => [p.id, p.name])] },
    { name: "number", label: "Destination", required: true, placeholder: "442012345678", help: "International format, digits only." },
    { name: "minutes", label: "Minutes", type: "number", default: 1 },
  ], { minutes: 1 });
  const out = h("div");
  root.replaceChildren(h("div", { class: "card" }, rHead("Price a destination"), h("div", { class: "pad" }, f.el,
    h("button", { class: "btn primary", onclick: busy(async () => {
      const v = f.read();
      const r = await run(() => RGET(`simulate?number=${encodeURIComponent(v.number)}&minutes=${v.minutes || 1}&plan_id=${v.plan_id}`));
      const rate = (x) => (x ? `${fmtRate(x.rate)}/min · ${x.prefix} ${x.description || ""}` : "no price");
      out.replaceChildren(rGrid(
        rTile("Your cost", r.buy_cost !== undefined ? fmtMoney(r.buy_cost, 4) : null, { caption: rate(r.buy) }),
        r.plan ? rTile(`Your price · ${r.plan}`, r.sell_charge !== undefined ? fmtMoney(r.sell_charge, 4) : null, { caption: rate(r.sell) }) : null,
        r.margin !== undefined ? rTile("Margin", fmtMoney(r.margin, 4), { tone: Number(r.margin) < 0 ? "bad" : "good", caption: `for ${r.minutes} min to ${r.number}` }) : null),
        r.buy ? h("p", { class: "muted small" }, `Billing: first ${r.buy.min_seconds || r.buy.increment} s, then every ${r.buy.increment} s; connect fee ${fmtRate(r.buy.connect_fee)}.`) : h("p", { class: "muted" }, "There is no buy price for this number: calls to it are not routed."));
    }) }, "Price it"))), out);
}

// ------------------------------------------------------------------ Reports
async function rSummary(root) {
  let group = "day";
  const bar = h("div"), strip = h("div"), body = h("div");
  const dr = rDates(29, () => load());
  let last = [];
  root.replaceChildren(bar, h("div", { class: "toolbar" }, dr.from, dr.to, h("div", { class: "spacer" }),
    h("button", { class: "btn", onclick: () => downloadText(`summary-${group}.csv`, toCSV(Object.keys(last[0] || {}), last)) }, "Export CSV")), strip, h("div", { class: "card" }, body));
  async function load() {
    const res = await RGET(`summary?group=${group}&${dr.q()}`);
    last = res.rows;
    const t = res.totals || {};
    bar.replaceChildren(rTabs([["day", "Summary per Day"], ["day_customer", "Day · Customer"], ["month", "Summary per Month"], ["month_customer", "Month · Customer"], ["customer", "Per Customer"]], group, (k) => { group = k; load(); }));
    strip.replaceChildren(rGrid(rTile("Attempts", fmtInt(t.attempts)), rTile("Answered", fmtInt(t.answered), { caption: `ASR ${t.asr ?? "—"}%` }), rTile("Minutes", fmtInt(t.minutes), { caption: `ACD ${t.acd ?? "—"} min` }),
      rTile("Sell", fmtMoney(t.sell), { unit: MONEY.code, caption: "revenue" }), rTile("Buy", fmtMoney(t.buy), { unit: MONEY.code, caption: "your wholesale" }), rTile("Profit", fmtMoney(t.profit), { unit: MONEY.code, tone: Number(t.profit) < 0 ? "bad" : "good" })));
    body.replaceChildren(table([
      group.startsWith("day") ? { label: "Day", render: (r) => rMono(String(r.day).slice(0, 10)) } : null,
      group.startsWith("month") ? { label: "Month", render: (r) => rMono(r.month) } : null,
      group.includes("customer") ? { label: "Customer", render: (r) => h("b", {}, r.customer) } : null,
      { label: "Attempts", num: true, render: (r) => fmtInt(r.attempts) },
      { label: "Answered", num: true, render: (r) => fmtInt(r.answered) },
      { label: "ASR", num: true, render: (r) => (r.asr === null ? "—" : `${r.asr}%`) },
      { label: "ACD", num: true, render: (r) => (r.acd === null ? "—" : `${r.acd} min`) },
      { label: "Minutes", num: true, render: (r) => r.minutes },
      { label: "Sell", num: true, render: (r) => fmtMoney(r.sell, 4) },
      { label: "Buy", num: true, render: (r) => fmtMoney(r.buy, 4) },
      { label: "Profit", num: true, render: (r) => rSigned(r.profit, 4) },
    ].filter(Boolean), res.rows, { emptyTitle: "No calls in this range." }));
  }
  await load();
}

async function rCalls(root, kind) {
  let q = "", limit = 100;
  const cust = rparam("customer") || "";
  const strip = h("div"), body = h("div"), more = h("div", { class: "pager" });
  const dr = rDates(6, () => { limit = 100; load(); });
  const search = h("input", { type: "search", placeholder: "Search number, caller ID, customer or SIP user", "aria-label": "Search calls", oninput: debounce(() => { q = search.value; limit = 100; load(); }, 300) });
  let last = [];
  root.replaceChildren(strip, h("div", { class: "toolbar" }, search, dr.from, dr.to, h("div", { class: "spacer" }),
    h("button", { class: "btn", onclick: () => downloadText(`${kind === "all" ? "cdr" : kind}-calls.csv`, toCSV(["started_at", "customer", "sip_account", "src", "dst", "destination", "duration", "billsec", "disposition", "sip_code", "reason", "plan", "sell_rate", "charge", "buy_rate", "cost", "profit"], last)) }, "Export CSV")),
    h("div", { class: "card" }, body, more));
  async function load() {
    const res = await RGET(`cdrs?kind=${kind}&q=${encodeURIComponent(q)}&customer_id=${cust}&limit=${limit}&${dr.q()}`);
    last = res.rows;
    const t = res.tiles || {};
    if (kind === "blocked") {
      const top = t.most_frequent || {};
      strip.replaceChildren(rGrid(rTile("Blocked calls", fmtInt(t.total), { caption: "in this range" }), rTile("Rules triggered", fmtInt(t.rules), { caption: "distinct" }),
        rTile("Most frequent", top.reason ? fmtInt(top.n) : "—", { caption: top.reason || "" })));
    } else if (kind === "failed") {
      strip.replaceChildren(rGrid(rTile("Failed calls", fmtInt(t.total), { caption: "routed, never connected, not billed" })));
    } else {
      strip.replaceChildren(rGrid(rTile("Calls", fmtInt(t.total)), rTile("Minutes", fmtInt(Math.round(Number(t.seconds || 0) / 60))),
        rTile("Sell", fmtMoney(t.sell), { unit: MONEY.code }), rTile("Buy", fmtMoney(t.buy), { unit: MONEY.code }), rTile("Profit", fmtMoney(Number(t.sell) - Number(t.buy)), { unit: MONEY.code, tone: "good" })));
    }
    const cols = {
      all: [
        { label: "When", render: (r) => rMono(fmtTime(r.started_at)) },
        { label: "Customer", render: (r) => h("b", {}, r.customer) },
        { label: "SIP user", render: (r) => rMono(r.sip_account || "—") },
        { label: "Caller ID", render: (r) => rMono(r.src) },
        { label: "Destination", render: (r) => h("div", { class: "stack" }, rMono(r.dst), h("small", { class: "muted" }, r.destination)) },
        { label: "Duration", num: true, render: (r) => fmtDur(r.billsec) },
        { label: "Plan", render: (r) => r.plan || "—" },
        { label: "Result", render: (r) => statusBadge(r.disposition) },
        { label: "SIP", num: true, render: (r) => r.sip_code ?? "" },
        { label: "Sell", num: true, render: (r) => fmtMoney(r.charge, 4) },
        { label: "Buy", num: true, render: (r) => (r.cost === null ? rDash() : fmtMoney(r.cost, 4)) },
        { label: "Profit", num: true, render: (r) => rSigned(r.profit, 4) },
      ],
      failed: [
        { label: "When", render: (r) => rMono(fmtTime(r.started_at)) },
        { label: "Customer", render: (r) => h("b", {}, r.customer) },
        { label: "SIP user", render: (r) => rMono(r.sip_account || "—") },
        { label: "Caller ID", render: (r) => rMono(r.src) },
        { label: "Destination", render: (r) => h("div", { class: "stack" }, rMono(r.dst), h("small", { class: "muted" }, r.destination)) },
        { label: "Plan", render: (r) => r.plan || "—" },
        { label: "SIP code", num: true, render: (r) => r.sip_code ?? "—" },
        { label: "Result", render: (r) => statusBadge(r.disposition) },
        { label: "Reason", render: (r) => h("small", {}, r.reason || "") },
        { label: "Ring time", num: true, render: (r) => fmtDur(r.duration) },
      ],
      blocked: [
        { label: "When", render: (r) => rMono(fmtTime(r.started_at)) },
        { label: "Customer", render: (r) => h("b", {}, r.customer) },
        { label: "Caller ID", render: (r) => rMono(r.src) },
        { label: "Destination", render: (r) => rMono(r.dst) },
        { label: "Rule", render: (r) => r.reason || "—" },
      ],
    }[kind];
    body.replaceChildren(table(cols, res.rows, { emptyTitle: "No calls in this range.", emptyText: "Pick a wider date range." }));
    more.replaceChildren(res.rows.length >= limit ? h("button", { class: "btn small", onclick: () => { limit = Math.min(limit + 200, 5000); load(); } }, "Load more") : h("span", { class: "muted small" }, `${fmtInt(res.rows.length)} calls`));
  }
  await load();
}

// ------------------------------------------------------------------ White-label
async function rBranding(root) {
  const b = await RGET("branding");
  let logo = b.logo || "";
  const preview = h("div", { class: "rs-preview" });
  const f = form([
    { name: "brand_name", label: "Company name", placeholder: b.name, help: "Shown in the portal and on your sign-in page." },
    { name: "page_title", label: "Page title", placeholder: `${b.name} · Reseller portal` },
    { name: "support_email", label: "Support email", type: "email" },
    { name: "support_phone", label: "Support phone" },
  ], b);
  const color = (name, label, val) => {
    const pick = h("input", { type: "color", value: val || "#fbbf24", "aria-label": label });
    const txt = h("input", { value: val || "", placeholder: "default", class: "rs-hex", "aria-label": label + " code" });
    pick.oninput = () => { txt.value = pick.value; paint(); };
    txt.oninput = () => { if (/^#[0-9a-f]{6}$/i.test(txt.value)) pick.value = txt.value; paint(); };
    return { el: h("label", { class: "field" }, h("span", {}, label), h("span", { class: "rs-secret" }, pick, txt, h("button", { class: "btn small", type: "button", onclick: () => { txt.value = ""; paint(); } }, "Default"))), get: () => txt.value.trim() };
  };
  const primary = color("primary_color", "Primary colour", b.primary_color);
  const accent = color("accent_color", "Accent colour", b.accent_color);
  const file = h("input", { type: "file", accept: "image/png,image/jpeg,image/svg+xml,image/webp", onchange: () => {
    const fl = file.files[0];
    if (!fl) return;
    if (fl.size > 1024 * 1024) { toast("The logo must be 1 MB or smaller.", true); return; }
    const rd = new FileReader();
    rd.onload = () => { logo = rd.result; paint(); };
    rd.readAsDataURL(fl);
  } });
  function paint() {
    const v = f.read();
    const mark = logo ? h("img", { src: logo, alt: "", class: "rs-logo", width: 40, height: 40 }) : signalMark(40);
    const btn = h("span", { class: "btn primary" }, "Sign in");
    if (primary.get()) { btn.style.background = primary.get(); btn.style.borderColor = primary.get(); }
    preview.replaceChildren(h("div", { class: "rs-preview-card" }, mark, h("b", {}, v.brand_name || b.name), h("small", { class: "muted" }, "Reseller portal"), btn,
      v.support_email || v.support_phone ? h("small", { class: "muted" }, `Help: ${[v.support_email, v.support_phone].filter(Boolean).join(" · ")}`) : null));
  }
  Object.values(f.inputs).forEach((i) => { i.oninput = paint; });
  paint();
  root.replaceChildren(h("div", { class: "cols-2" },
    h("div", { class: "card" }, rHead("Identity"), h("div", { class: "pad" },
      h("label", { class: "field" }, h("span", {}, "Logo"), file, h("small", {}, "PNG, JPG, SVG or WEBP, up to 1 MB."),
        h("button", { class: "btn small", type: "button", onclick: () => { logo = ""; file.value = ""; paint(); } }, "Remove logo")),
      f.el, primary.el, accent.el,
      h("button", { class: "btn primary", onclick: busy(async () => {
        await run(() => rapi("PUT", "branding", { ...f.read(), primary_color: primary.get(), accent_color: accent.get(), logo }), "Branding saved.");
        R.me = await RGET("me"); rApplyBrand(R.me); rShell();
      }) }, "Save branding"))),
    h("div", { class: "card" }, rHead("Preview", null, "Your sign-in page on your custom domain"), h("div", { class: "pad" }, preview))));
}

async function rDomain(root) {
  const d = await RGET("domain");
  const input = h("input", { value: d.domain || "", placeholder: "portal.yourcompany.com", "aria-label": "Domain", class: "rs-domain" });
  const tone = { active: "ok", pending: "pending", failed: "failed" }[d.status] || "";
  root.replaceChildren(
    h("div", { class: "card" }, rHead("Connect a domain", d.domain ? statusBadge(tone, d.status === "active" ? "Connected" : d.status === "pending" ? "Waiting for DNS" : "Not pointing here") : null),
      h("div", { class: "pad" },
        h("ol", { class: "rs-steps" },
          h("li", {}, "Use a subdomain you control, for example ", h("b", {}, "portal.yourcompany.com"), "."),
          h("li", {}, "At your DNS provider, add an ", h("b", {}, "A record"), " pointing to ", d.target ? h("b", { class: "mono" }, d.target) : h("span", { class: "muted" }, "the address your provider gives you"), "."),
          h("li", {}, "Press ", h("b", {}, "Connect domain"), ". Once the DNS points here, your sign-in page on that domain shows your branding.")),
        h("div", { class: "rs-secret" }, h("span", { class: "mono muted" }, "https://"), input,
          h("button", { class: "btn primary", onclick: busy(async () => { await run(() => rapi("PUT", "domain", { domain: input.value }), "Domain saved."); rDomain(root); }) }, "Connect domain")),
        d.note ? h("p", { class: "note" }, d.note) : null,
        d.domain ? h("div", { class: "rs-actions" },
          h("button", { class: "btn small", onclick: busy(async () => { await run(() => rapi("POST", "domain/check")); rDomain(root); }) }, "Check again"),
          h("button", { class: "btn small danger", onclick: busy(async () => { if (await confirmBox("Remove the domain?", "Your sign-in page on it stops showing your branding.", "Remove", true)) { await run(() => rapi("DELETE", "domain"), "Domain removed."); rDomain(root); } }) }, "Remove"),
          d.checked_at ? h("small", { class: "muted" }, `Last checked ${rAgo(d.checked_at)}`) : null) : null)));
}

// ------------------------------------------------------------------ Account
async function rTickets(root) {
  const me = R.me || {};
  root.replaceChildren(h("div", { class: "card empty" }, h("b", {}, "Support tickets are coming."),
    "Until then, contact your provider by email or phone. Include the customer, the number called and the time of the call."));
  if (typeof rTicketsPage === "function") return rTicketsPage(root, me);
}

async function rSecurity(root) {
  const f = form([
    { name: "current", label: "Current password", type: "password", keepSecret: true, placeholder: "" },
    { name: "new", label: "New password", type: "password", help: "At least 10 characters, different from the current one." },
  ], {});
  const sess = h("div");
  root.replaceChildren(h("div", { class: "cols-2" },
    h("div", { class: "card" }, rHead("Change password"), h("div", { class: "pad" }, f.el,
      h("button", { class: "btn primary", onclick: busy(async () => {
        const v = f.read();
        await run(() => rapi("POST", "password", { current: f.inputs.current.value, new: v.new }), "Password updated. Your other sessions were signed out.");
        f.inputs.current.value = ""; f.inputs.new.value = ""; loadSess();
      }) }, "Update password"))),
    h("div", { class: "card" }, rHead("Active sessions", h("button", { class: "btn small", onclick: busy(async () => { const o = await run(() => rapi("DELETE", "sessions")); toast(o.ended === 1 ? "1 other session signed out." : `${fmtInt(o.ended)} other sessions signed out.`); loadSess(); }) }, "Sign out other sessions")), sess)));
  async function loadSess() {
    const res = await RGET("sessions");
    sess.replaceChildren(table([
      { label: "Device", render: (s) => h("div", { class: "stack" }, h("small", {}, s.user_agent || "Unknown browser"), s.current ? h("span", { class: "badge ok" }, "This device") : null) },
      { label: "Address", render: (s) => rMono(s.ip) },
      { label: "Signed in", render: (s) => rMono(fmtTime(s.created_at)) },
      { label: "Last seen", render: (s) => rAgo(s.last_seen_at) },
      { label: "", render: (s) => (s.current ? null : h("button", { class: "btn small", onclick: busy(async () => { await run(() => rapi("DELETE", `sessions?id=${s.id}`), "Signed out."); loadSess(); }) }, "Sign out")) },
    ], res.rows));
  }
  await loadSess();
}
