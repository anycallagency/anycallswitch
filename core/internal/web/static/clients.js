// clients module: Admin › Resellers and Admin › App Users. Owned by the clients module.
"use strict";

// cliTile draws the Any Call KPI tile (the same markup as ktile in app.js).
function cliTile(label, value, o = {}) {
  if (typeof ktile === "function") return ktile(label, value, o);
  return h("div", { class: "ktile" }, h("div", { class: "k-top" }, h("span", { class: "k-label" }, label)),
    h("div", { class: "k-val" }, h("b", { class: o.tone || "" }, value ?? "—"), o.unit ? h("small", {}, o.unit) : null),
    o.caption ? h("span", { class: "k-cap" }, o.caption) : null);
}
const cliHead = (title, right, sub) => h("div", { class: "card-head" }, h("div", {}, h("h2", {}, title), sub ? h("div", { class: "sub" }, sub) : null), h("div", { class: "spacer" }), right || null);
const cliMono = (v) => h("span", { class: "mono" }, v ?? "");
const cliDash = () => h("span", { class: "muted" }, "—");
const cliAgo = (t) => (t ? fmtAgo((Date.now() - new Date(t).getTime()) / 1000) + " ago" : "—");
const RES_TONE = { active: "ok", suspended: "warn", closed: "err" };
const resBadge = (st) => h("span", { class: "badge " + (RES_TONE[st] || "") }, st ? st[0].toUpperCase() + st.slice(1) : "—");

// ------------------------------------------------------------------ Admin › Resellers
async function pageResellers(root) {
  const id = Number(hashParam("id"));
  if (id) return resellerDetail(root, id);
  const editable = can("resellers", "edit");
  let facet = "", q = hashParam("q") || "";
  const strip = h("div", { class: "kgrid kstrip" });
  const facetBar = h("div", { class: "facets", role: "group", "aria-label": "Quick filters" });
  const pendingBox = h("div");
  const body = h("div");
  const search = h("input", { type: "search", value: q, placeholder: "Search name, slug or admin login", "aria-label": "Search resellers",
    oninput: debounce(() => { q = search.value; load(); }, 250) });
  let data = { rows: [], totals: {}, platform_plans: [] };
  root.replaceChildren(strip,
    h("div", { class: "toolbar" }, search, facetBar, h("div", { class: "spacer" }),
      h("button", { class: "btn", onclick: () => downloadText("resellers.csv", toCSV(["id", "name", "slug", "username", "email", "status", "balance", "buy_plan", "client_count", "created_at"], data.rows)) }, "Export CSV"),
      editable ? h("button", { class: "btn primary", onclick: () => createReseller(data.platform_plans, load) }, icon("plus"), "Create reseller") : null),
    pendingBox,
    h("div", { class: "card" }, body));
  async function load() {
    data = await GET(`resellers?q=${encodeURIComponent(q)}${facet ? "&status=" + facet : ""}`);
    const t = data.totals || {};
    strip.replaceChildren(
      cliTile("Resellers", fmtInt(t.count), { caption: `${fmtInt(t.active)} active · ${fmtInt(t.suspended)} suspended` }),
      cliTile("Clients", fmtInt(t.clients), { caption: "customers that belong to a reseller" }),
      cliTile("Wallets", fmtMoney(t.wallets), { unit: MONEY.code, caption: "prepaid float across all resellers" }),
      cliTile("Recharges waiting", fmtInt(t.pending_topups), { tone: Number(t.pending_topups) ? "warn" : "", caption: "approve once the money arrives" }));
    const FAC = [["", "All", t.count], ["active", "Active", t.active], ["suspended", "Suspended", t.suspended], ["closed", "Closed", t.closed]];
    facetBar.replaceChildren(...FAC.map(([k, l, n]) => h("button", { type: "button", "aria-pressed": String(facet === k), onclick: () => { facet = k; load(); } }, l, h("i", {}, fmtInt(n)))));
    body.replaceChildren(table([
      { label: "Name", render: (r) => h("div", { class: "stack" }, h("b", {}, r.name), h("small", { class: "mono muted" }, r.slug)) },
      { label: "Status", render: (r) => resBadge(r.status) },
      { label: "Admin login", render: (r) => cliMono(r.username) },
      { label: "Wallet", num: true, render: (r) => h("span", { class: "num " + (Number(r.balance) < 0 ? "bad" : "") }, fmtMoney(r.balance, 2)) },
      { label: "Buy-rate plan", render: (r) => r.buy_plan || h("span", { class: "badge warn" }, "Not set") },
      { label: "Clients", num: true, render: (r) => `${fmtInt(r.active_clients)} / ${fmtInt(r.client_count)}` },
      { label: "Recharges", num: true, render: (r) => (r.pending_topups ? h("span", { class: "badge warn" }, `${r.pending_topups} waiting`) : "—") },
      { label: "Last sign-in", render: (r) => (r.last_login_at ? cliAgo(r.last_login_at) : h("span", { class: "muted" }, "never")) },
      { label: "Created", render: (r) => cliMono(fmtDate(r.created_at)) },
      { label: "", render: (r) => h("a", { href: `#/resellers?id=${r.id}` }, "Open →") },
    ], data.rows, { onRow: (r) => { location.hash = `#/resellers?id=${r.id}`; }, emptyTitle: "No resellers yet",
      emptyText: "Create a reseller to let another business sell capacity under their own brand." }));
    paintPending();
  }
  async function paintPending() {
    const res = await GET("reseller-topups?status=pending").catch(() => ({ rows: [] }));
    pendingBox.replaceChildren(res.rows.length ? h("div", { class: "card" }, cliHead("Recharges waiting for approval", null, "Resellers asked to add money to their wallet. Approve once the payment has arrived."),
      topupTable(res.rows, editable, () => { load(); })) : "");
  }
  await load();
}

function topupTable(rows, editable, done) {
  return table([
    { label: "Requested", render: (r) => cliMono(fmtTime(r.created_at)) },
    { label: "Reseller", render: (r) => h("a", { href: `#/resellers?id=${r.reseller_id}` }, h("b", {}, r.reseller)) },
    { label: "Amount", num: true, render: (r) => fmtMoney(r.amount) },
    { label: "Method", render: (r) => r.method || "—" },
    { label: "Reference", render: (r) => cliMono(r.reference || "—") },
    { label: "Note", render: (r) => noPlus(r.note) || "" },
    { label: "Status", render: (r) => statusBadge(r.status === "approved" ? "paid" : r.status, r.status) },
    { label: "", render: (r) => (editable && r.status === "pending" ? h("div", { class: "row-actions" },
      h("button", { class: "btn small primary", onclick: busy(async () => { await run(() => api("POST", `reseller-topups/${r.id}/approve`), `${fmtMoney(r.amount)} added to ${r.reseller}.`); done(); }) }, "Approve"),
      h("button", { class: "btn small", onclick: busy(async () => { if (await confirmBox("Reject this recharge?", "Nothing is added to the wallet.", "Reject", true)) { await run(() => api("POST", `reseller-topups/${r.id}/reject`), "Recharge rejected."); done(); } }) }, "Reject"))
      : r.decided_by ? h("small", { class: "muted" }, `by ${r.decided_by}`) : null) },
  ], rows, { emptyTitle: "No recharges.", emptyText: "Recharges a reseller sends from its portal show here." });
}

const resellerFields = (plans, row) => [
  { type: "heading", label: "Company" },
  { name: "name", label: "Company name", required: true, placeholder: "Acme Telecom", help: "The reseller's business name. Shown in call records and the admin panel." },
  !row ? { name: "username", label: "Admin username", required: true, placeholder: "acme_admin", help: "3–100 letters, digits, dot, underscore or hyphen. Cannot be changed later." } : null,
  { name: "email", label: "Admin email", type: "email", required: true, placeholder: "admin@acme.com", help: "Must be unique across all sign-ins." },
  !row ? { name: "password", label: "Admin password", type: "password", help: "At least 10 characters. Leave empty to generate one." } : null,
  { name: "phone", label: "Phone" },
  { name: "country", label: "Country" },
  { type: "heading", label: "Money" },
  { name: "buy_plan_id", label: "Buy-rate plan", type: "select", int: true, options: [["", "Not set yet"], ...(plans || []).map((p) => [p.id, `${p.name} (${fmtInt(p.rates)} rates)`])],
    help: "What the platform charges this reseller per minute. Its customers' calls are paid from its wallet at these prices." },
  !row ? { name: "opening_balance", label: "Opening balance", type: "money", placeholder: "0.00", help: "Money already received. Counts as funded." } : null,
  { name: "credit_limit", label: "Credit limit", type: "money", placeholder: "0.00", help: "How far below zero the wallet may go. 0 = prepaid only." },
  { name: "refill_factor", label: "Refill limit", placeholder: "default (×5)", help: "Caps customer refills at total funded × this number. Blank = default, “unlimited” = no cap." },
  { name: "max_customers", label: "Customer limit", type: "number", help: "0 = no limit." },
  { name: "notes", label: "Notes", type: "textarea", wide: true },
].filter(Boolean);

function createReseller(plans, done) {
  const f = form(resellerFields(plans, null), { max_customers: 0 });
  const close = drawer("Create reseller", h("div", {}, h("p", { class: "muted" }, "Creates the reseller with its wallet and its admin sign-in to the reseller portal at /reseller."), f.el), [
    h("button", { class: "btn primary", onclick: busy(async () => {
      const v = f.read();
      if (v.buy_plan_id === null) delete v.buy_plan_id;
      v.generate = !v.password;
      const res = await run(() => api("POST", "resellers", v), "Reseller created.");
      close(); done();
      if (res.password) showOnce("Reseller password", `Give this password to ${v.name}. It signs in at ${location.origin}/reseller with the username ${v.username}. It is shown only once.`, res.password);
    }) }, "Create reseller")]);
}

async function resellerDetail(root, id) {
  const editable = can("resellers", "edit");
  let r;
  const load = async () => { r = await GET(`resellers/${id}`); paint(); };
  const reload = () => load().catch((e) => toast(e.message, true));
  function paint() {
    if (state.head) state.head.querySelector("h1").replaceChildren(r.name, " ", resBadge(r.status), " ", h("span", { class: "badge" }, r.slug));
    const act = (label, fn, cls = "") => h("button", { class: "btn small " + cls, onclick: busy(fn) }, label);
    const actions = h("div", { class: "toolbar" },
      h("a", { class: "btn small", href: "#/resellers" }, icon("l-back"), "All resellers"),
      h("div", { class: "spacer" }),
      editable ? [
        act("Reset password", async () => {
          const res = await run(() => api("POST", `resellers/${id}/password`, { generate: true }), "Password reset. The reseller was signed out.");
          showOnce("New reseller password", `Give this to ${r.name}. Sign-in name: ${r.username}. It is shown only once.`, res.password);
        }),
        act(r.numbers_enabled ? "Disable Numbers" : "Enable Numbers", async () => { await run(() => api("PATCH", `resellers/${id}`, { numbers_enabled: !r.numbers_enabled }), "Saved."); reload(); }),
        r.status !== "active" ? act("Activate", async () => { await run(() => api("POST", `resellers/${id}/status`, { action: "activate" }), "Reseller activated."); reload(); }, "primary") : null,
        r.status === "active" ? act("Suspend", async () => {
          if (await confirmBox(`Suspend ${r.name}?`, "Its sign-in and every call by its customers stop until you activate it again.", "Suspend", true)) { await run(() => api("POST", `resellers/${id}/status`, { action: "suspend" }), "Reseller suspended."); reload(); }
        }) : null,
        r.status !== "closed" ? act("Close account", async () => {
          if (await confirmBox(`Close ${r.name}?`, "The reseller and its admin sign-in are marked closed and its customers cannot call. Client history is kept. It can be activated again.", "Close account", true)) { await run(() => api("POST", `resellers/${id}/status`, { action: "close" }), "Reseller closed."); reload(); }
        }, "danger") : null,
        act("Delete permanently", async () => {
          if (await confirmBox(`Delete ${r.name}?`, "Deletes the reseller and ALL of its customers, their SIP accounts and plans. Refused, with nothing changed, if there is any call history or paid top-up: close it instead.", "Delete permanently", true)) {
            await run(() => api("DELETE", `resellers/${id}`), "Reseller deleted."); location.hash = "#/resellers";
          }
        }, "danger")] : null);
    const m = r.month || {};
    const rf = r.refill || {};
    const strip = h("div", { class: "kgrid kstrip" },
      cliTile("Wallet balance", fmtMoney(r.balance), { unit: r.currency, tone: Number(r.balance) < 0 ? "bad" : "", caption: Number(r.credit_limit) ? `credit limit ${fmtMoney(r.credit_limit)}` : "prepaid float" }),
      cliTile("Clients", `${fmtInt(r.active_clients)} / ${fmtInt(r.client_count)}`, { caption: "active / total" }),
      cliTile("SIP accounts", fmtInt(r.sip_count)),
      cliTile("Client revenue · 30d", fmtMoney(m.revenue), { unit: MONEY.code, caption: `${fmtInt(m.calls)} calls billed to its clients` }),
      cliTile("Wholesale · 30d", fmtMoney(m.cost), { unit: MONEY.code, caption: "what its wallet paid at buy prices" }),
      cliTile("Reseller margin · 30d", fmtMoney(m.margin), { unit: MONEY.code, caption: "revenue − wholesale" }),
      cliTile("Refill limit", rf.unlimited ? "Unlimited" : fmtMoney(rf.room), { caption: rf.unlimited ? "no cap" : `left of ${fmtMoney(rf.limit)} · ×${rf.factor}${rf.default ? " (default)" : ""}` }));
    const t = tabs([
      { key: "details", label: "Details", load: (p) => detailsTab(p) },
      { key: "clients", label: `Clients (${fmtInt(r.client_count)})`, load: (p) => clientsTab(p) },
      { key: "wallet", label: "Wallet", load: (p) => walletTab(p) },
      { key: "recharges", label: `Recharges${r.pending_topups ? ` (${r.pending_topups})` : ""}`, load: (p) => rechargesTab(p) },
      { key: "refill", label: "Refill limit", load: (p) => refillTab(p) },
      { key: "plans", label: `Plans (${(r.plans || []).length})`, load: (p) => plansTab(p) },
      { key: "sessions", label: "Sign-ins", load: (p) => sessionsTab(p) },
    ], hashParam("tab") || "details");
    t.el.classList.add("cli-tabs");
    root.replaceChildren(actions, strip, h("div", { class: "card" }, t.el));
  }
  function detailsTab(p) {
    const f = form(resellerFields(r.platform_plans, r), { ...r, refill_factor: r.refill_factor === null ? "" : Number(r.refill_factor) < 0 ? "unlimited" : r.refill_factor, buy_plan_id: r.buy_plan_id ?? "" });
    p.replaceChildren(h("div", { class: "pad" },
      h("div", { class: "cli-facts" },
        h("div", {}, h("small", {}, "Admin login"), cliMono(r.username)),
        h("div", {}, h("small", {}, "Portal"), h("a", { href: "/reseller", target: "_blank", rel: "noopener" }, location.origin + "/reseller")),
        h("div", {}, h("small", {}, "Custom domain"), r.custom_domain ? [cliMono(r.custom_domain), " ", statusBadge(r.domain_status === "active" ? "ok" : "pending", r.domain_status)] : "—"),
        h("div", {}, h("small", {}, "Total funded"), fmtMoney(r.total_funded)),
        h("div", {}, h("small", {}, "Created"), fmtDate(r.created_at))),
      f.el,
      editable ? h("div", { class: "cli-row" }, h("button", { class: "btn primary", onclick: busy(async () => {
        const v = f.read();
        v.buy_plan_id = v.buy_plan_id ?? 0;
        await run(() => api("PATCH", `resellers/${id}`, v), "Saved."); reload();
      }) }, "Save changes")) : null));
  }
  async function clientsTab(p) {
    const res = await GET(`resellers/${id}/customers`);
    const pick = h("input", { type: "search", placeholder: "Find a customer with no reseller", "aria-label": "Find a customer to link" });
    const hits = h("div", { class: "stack" });
    pick.oninput = debounce(async () => {
      if (!pick.value.trim()) { hits.replaceChildren(); return; }
      const c = await GET(`resellers/${id}/candidates?q=${encodeURIComponent(pick.value.trim())}`);
      hits.replaceChildren(...(c.rows.length ? c.rows.map((x) => h("div", { class: "cli-row" }, h("b", {}, x.name), h("small", { class: "muted" }, x.email || ""), h("div", { class: "spacer" }),
        h("button", { class: "btn small", onclick: busy(async () => { await run(() => api("POST", `resellers/${id}/customers`, { customer_id: x.id }), `${x.name} now belongs to ${r.name}.`); reload(); }) }, "Link"))) : [h("small", { class: "muted" }, "No customer without a reseller matches.")]));
    }, 250);
    p.replaceChildren(
      editable ? h("div", { class: "pad" }, h("p", { class: "muted" }, "Link an existing customer: its calls are then paid from this reseller's wallet at its buy prices."), pick, hits) : null,
      table([
        { label: "Customer", render: (c) => h("a", { href: `#/customers?id=${c.id}` }, h("b", {}, c.name)) },
        { label: "Login", render: (c) => (c.portal_enabled ? cliMono(c.email) : cliDash()) },
        { label: "Plan", render: (c) => c.plan || cliDash() },
        { label: "Balance", num: true, render: (c) => fmtMoney(c.balance) },
        { label: "Status", render: (c) => statusBadge(c.status) },
        { label: "SIP", num: true, render: (c) => fmtInt(c.sip_count) },
        { label: "Calls · 30d", num: true, render: (c) => fmtInt(c.calls) },
        { label: "Revenue · 30d", num: true, render: (c) => fmtMoney(c.revenue) },
        { label: "Wholesale · 30d", num: true, render: (c) => fmtMoney(c.cost) },
        { label: "Linked", render: (c) => cliMono(fmtDate(c.created_at)) },
        editable ? { label: "", render: (c) => h("button", { class: "btn small", onclick: busy(async () => {
          if (await confirmBox(`Unlink ${c.name}?`, "The customer stays, with its balance, but is no longer billed through this reseller.", "Unlink", true)) { await run(() => api("DELETE", `resellers/${id}/customers/${c.id}`), "Unlinked."); reload(); }
        }) }, "Unlink") } : null,
      ].filter(Boolean), res.rows, { emptyTitle: "No clients yet", emptyText: "This reseller has no customers linked to it." }));
  }
  async function walletTab(p) {
    const res = await GET(`resellers/${id}/ledger`);
    const f = form([
      { name: "kind", label: "Type", type: "select", options: [["topup", "Top-up (money received)"], ["adjust", "Correction"], ["refund", "Refund (money paid back)"]] },
      { name: "amount", label: "Amount", type: "money", required: true, placeholder: "100.00", help: "A correction may be negative, like -5." },
      { name: "note", label: "Note", wide: true, placeholder: "Bank transfer reference" },
    ], { kind: "topup" });
    p.replaceChildren(
      editable ? h("div", { class: "pad" }, h("h3", {}, "Add balance"), h("p", { class: "muted" }, "A top-up also raises how much credit the reseller may give its customers."), f.el,
        h("div", { class: "cli-row" }, h("button", { class: "btn primary", onclick: busy(async () => {
          const out = await run(() => api("POST", `resellers/${id}/balance`, f.read()), "Wallet updated.");
          toast(`New balance ${fmtMoney(out.balance)}.`); reload();
        }) }, "Save"))) : null,
      table([
        { label: "When", render: (l) => cliMono(fmtTime(l.created_at)) },
        { label: "Type", render: (l) => h("span", { class: "badge" }, l.kind.toUpperCase()) },
        { label: "Customer", render: (l) => l.customer || "" },
        { label: "Amount", num: true, render: (l) => h("span", { class: "num " + (Number(l.amount) < 0 ? "bad" : "good") }, fmtMoney(l.amount)) },
        { label: "Before", num: true, render: (l) => (["refill", "takeback"].includes(l.kind) ? "" : fmtMoney(l.balance_before)) },
        { label: "After", num: true, render: (l) => (["refill", "takeback"].includes(l.kind) ? h("small", { class: "muted" }, `customer ${fmtMoney(l.customer_balance_after)}`) : fmtMoney(l.balance_after)) },
        { label: "Note", render: (l) => noPlus(l.note) },
        { label: "By", render: (l) => l.created_by },
      ], res.rows, { emptyTitle: "No wallet movements yet." }));
  }
  async function rechargesTab(p) {
    const res = await GET(`reseller-topups?reseller_id=${id}`);
    p.replaceChildren(topupTable(res.rows, editable, reload));
  }
  function refillTab(p) {
    const rf = r.refill || {};
    const input = h("input", { value: r.refill_factor === null || Number(r.refill_factor) < 0 ? "" : r.refill_factor, placeholder: rf.unlimited ? "unlimited" : "default (×5)", inputmode: "decimal", "aria-label": "Refill limit multiplier", class: "cli-narrow" });
    const save = (v) => busy(async () => { await run(() => api("PATCH", `resellers/${id}`, { refill_factor: v }), "Refill limit saved."); reload(); });
    p.replaceChildren(h("div", { class: "pad" },
      h("p", { class: "muted" }, "Caps this reseller's total customer refills at (total ever funded into its wallet × this number). Calls never lower it — only new top-ups raise it. Blank = the default (Settings: reseller_refill_factor)."),
      rf.unlimited ? h("p", {}, h("span", { class: "badge ok" }, "Unlimited — no cap"), " This reseller may refill its customers any amount.")
        : h("p", {}, `${fmtMoney(rf.room)} left of ${fmtMoney(rf.limit)} (×${rf.factor}${rf.default ? ", the default" : ""}).`),
      h("div", { class: "cli-row" }, input, h("span", { class: "muted" }, "× total funded"),
        editable ? [h("button", { class: "btn primary small", onclick: (e) => save(input.value.trim())(e) }, "Save limit"),
          h("button", { class: "btn small", disabled: rf.unlimited, onclick: save("unlimited") }, rf.unlimited ? "Unlimited set" : "Set unlimited"),
          h("button", { class: "btn small", onclick: save("") }, "Use default")] : null)));
  }
  function plansTab(p) {
    p.replaceChildren(table([
      { label: "Plan", render: (x) => h("b", {}, x.name) },
      { label: "Markup", num: true, render: (x) => `${Number(x.markup_percent)}%` },
      { label: "Rates", num: true, render: (x) => fmtInt(x.rates) },
      { label: "Customers", num: true, render: (x) => fmtInt(x.customers) },
      { label: "Status", render: (x) => statusBadge(x.status) },
    ], r.plans || [], { emptyTitle: "No plans yet", emptyText: "The reseller builds its own plans (its prices) as a markup over its buy-rate plan in the reseller portal." }));
  }
  function sessionsTab(p) {
    p.replaceChildren(table([
      { label: "Signed in", render: (s) => cliMono(fmtTime(s.created_at)) },
      { label: "Last seen", render: (s) => cliAgo(s.last_seen_at) },
      { label: "Address", render: (s) => cliMono(s.ip) },
      { label: "Browser", render: (s) => h("small", {}, s.user_agent) },
    ], r.sessions || [], { emptyTitle: "Not signed in right now." }));
  }
  await load();
}

const cliBtn = (label, onclick, cls = "", ic = null) => h("button", { class: "btn " + cls, type: "button", onclick }, ic ? icon(ic) : null, label);
const cliPlural = (n, one, many) => `${fmtInt(n)} ${Number(n) === 1 ? one : many}`;

// ------------------------------------------------------------------ Admin › App Users
const PLATFORM_LABEL = { windows: "Windows app", ios: "iOS app", android: "Android app", unknown: "Unknown client" };
const platformBadge = (p) => h("span", { class: "badge nodot plat plat-" + p }, PLATFORM_LABEL[p] || p);

async function pageAppUsers(root) {
  const editable = can("customers", "edit");
  if (state.head) { state.head.setTitle && state.head.setTitle("App users"); state.head.setSub && state.head.setSub("People who signed in to the Any Call desktop or mobile app with their portal email and password, by platform."); }
  const tiles = h("div", { class: "kgrid kstrip" });
  const stats = h("p", { class: "cli-stats" });
  root.replaceChildren(tiles, stats);
  let data = { rows: [], cards: [], totals: {} };
  // filters are declared to the kit (chips / filters); the page builds no filter controls of its own
  const load = await localList(root, {
    key: "app-users", searchHint: "Name, login or email", search: (r) => `${r.customer} ${r.email} ${r.client}`,
    fetch: async () => { data = await GET("app-users"); return data.rows; },
    onData: () => {
      tiles.replaceChildren(...data.cards.map((c) => ktile(c.label, fmtInt(c.users), { caption: `${fmtInt(c.live)} signed in · ${fmtInt(c.active_7d)} active in 7 days` })));
      const t = data.totals || {};
      stats.replaceChildren(h("span", {}, h("b", {}, fmtInt(t.people)), " people"), h("span", {}, h("b", {}, fmtInt(t.users)), " rows"),
        h("span", {}, h("b", {}, fmtInt(t.devices)), " sign-ins on record"), h("span", {}, "Holding a subscription: ", h("span", { class: "muted" }, "Not available")));
    },
    chipsLabel: "Platform", chips: Object.keys(PLATFORM_LABEL).map((k) => ({ label: PLATFORM_LABEL[k], test: (r) => r.platform === k, key: k })),
    // Signed in is a yes/no toggle: one choice (both = everyone)
    filters: [{ name: "signed_in", label: "Signed in", multi: false, options: [["1", "Signed in now"], ["0", "Signed out"]], test: (r, v) => (v === "1" ? r.live_devices > 0 : r.live_devices === 0) }],
    columns: [
      { label: "Customer", key: "customer", render: (r) => h("span", { class: "cell-2" }, h("b", {}, r.customer, r.status !== "active" ? [" ", statusBadge("suspended", "Disabled")] : null), h("small", {}, r.email || "")) },
      { label: "Platform", key: "platform", render: (r) => platformBadge(r.platform) },
      { label: "Client", key: "client", hideBelow: "xxl", render: (r) => (r.client ? cliMono(r.client) : h("span", { class: "muted" }, "not named")) },
      { label: "App version", key: "version", hideBelow: "xxl", render: (r) => (r.app_version ? cliMono(r.app_version) : h("span", { class: "muted" }, "not reported")) },
      { label: "Devices", key: "devices", num: true, render: (r) => h("span", {}, h("b", {}, fmtInt(r.live_devices)), h("small", { class: "muted" }, ` / ${fmtInt(r.devices)}`)) },
      { label: "Last seen", key: "last", render: (r) => cliAgo(r.last_seen) },
      { label: "First seen", key: "first", hideBelow: "lg", render: (r) => cliAgo(r.first_seen) },
      { label: "Calling plan", key: "plan", render: (r) => r.plan || cliDash() },
      { label: "Subscription", key: "sub", hideBelow: "xl", render: () => h("span", { class: "muted" }, "Not available") },
      { label: "Balance", key: "balance", render: (r) => fmtMoney(r.balance) },
    ],
    actions: (r) => [{ label: "View", icon: "l-external", tone: "brand", run: () => devices(r) }],
    rowMenu: (r) => [{ label: "View devices", onSelect: () => devices(r) }, { label: "Open customer", onSelect: () => { location.hash = `#/customers?id=${r.customer_id}`; } }],
    onRow: (r) => devices(r),
    emptyTitle: "No app users yet", emptyText: "People appear here after they sign in to the desktop or mobile app with their portal email and password.",
  });
  async function devices(r) {
    const res = await GET(`app-users/${r.customer_id}/devices`);
    const close = drawer(`${r.customer} — app sign-ins`, table([
      { label: "Device", render: (d) => h("span", { class: "cell-2" }, cliMono(d.device || "not named"), h("small", {}, PLATFORM_LABEL[d.platform] || d.platform)) },
      { label: "Version", render: (d) => d.app_version || "—" },
      { label: "Signed in", render: (d) => fmtTime(d.created_at) },
      { label: "Last seen", render: (d) => cliAgo(d.last_seen_at) },
      { label: "Address", render: (d) => cliMono(d.ip) },
      { label: "State", render: (d) => (d.live ? statusBadge("active", "Signed in") : statusBadge("", d.revoked_at ? "Signed out" : "Expired")) },
    ], res.rows, {
      actions: (d) => (editable && d.live ? [{ label: "Sign out", icon: "l-logout", run: busy(async () => { await run(() => api("POST", `app-users/${r.customer_id}/sign-out`, { session_id: d.id }), "Device signed out."); close(); load(); }) }] : []),
      emptyTitle: "No sign-ins." }), editable ? [h("button", { class: "btn danger", type: "button", onclick: busy(async () => {
      if (await confirmBox(`Sign ${r.customer} out of every app?`, "Each device must sign in again with the portal password.", "Sign out all", true,
        { impact: [`${cliPlural(r.live_devices, "device is", "devices are")} signed out at once`, "The portal password is not changed"] })) {
        await run(() => api("POST", `app-users/${r.customer_id}/sign-out`, {}), "Signed out of every app."); close(); load();
      }
    }) }, "Sign out all devices")] : [], { wide: true, sub: `${PLATFORM_LABEL[r.platform] || r.platform} · ${r.email || ""}` });
  }
}
