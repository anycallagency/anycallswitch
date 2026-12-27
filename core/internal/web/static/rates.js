/* Rates module pages: Rates (prefix rates), Origination Surcharges, the Import pages, Providers, Provider Rates,
   Provider Refill. Plain JavaScript on the kit in core.js and app.js (page head, ktile strip, table card with toolbar,
   pager, columns and row actions, drawer sheets, confirmBox). No inline styles: sizes are set through the CSSOM.
   Every top-level name starts with rt / RT so it cannot collide with other modules' scripts. */
"use strict";

// ------------------------------------------------------------------ small helpers
const rtR5 = (v) => (v === null || v === undefined || v === "" ? "—" : Number(v).toFixed(5));
const rtR5z = (v) => (Number(v || 0) === 0 ? "—" : Number(v).toFixed(5));
const rtR4 = (v) => (Number(v || 0) === 0 ? "—" : Number(v).toFixed(4));
const rtSec = (v) => `${Number(v || 0)}s`;
const rtDay = (v) => (v ? String(v).slice(0, 10) : "");
const rtDash = () => h("span", { class: "muted" }, "—");
const rtCur = () => (typeof MONEY !== "undefined" ? MONEY.code : "USD");
const rtBadge = (text, tone) => h("span", { class: "badge nodot " + (tone || "") }, text);
const RT_JOB_BADGE = { done: "ok", running: "info", queued: "info", failed: "err", cancelled: "warn", reverted: "" };
const rtJobBadge = (st) => h("span", { class: "badge " + (RT_JOB_BADGE[st] ?? "") }, st === "done" ? "committed" : st);
const RT_KIND = { rates: "PREFIX", npanxx: "NPANXX", provider_rates: "BUY", surcharges: "SURCHARGE", lerg: "LERG" };
const RT_SUR_KIND = { per_minute: "Per minute", percent: "Percentage", per_call: "Per call" };
const RT_JUR = { any: "Any", inter: "INTER", intra: "INTRA", indeterminate: "Indeterminate" };
const rtQs = (o) => new URLSearchParams(Object.entries(o).filter(([, v]) => v !== "" && v !== null && v !== undefined)).toString();
const rtTook = (s) => (s === null || s === undefined ? "—" : s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${s % 60}s`);
const rtTime = (v) => (v ? fmtTime(v) : rtDash());
const rtIsJur = (r) => Number(r.rate_inter) || Number(r.rate_intra) || Number(r.rate_indet);
/* rtFirst: the first value of a filter that may hold several ("3,7" → "3"), for a sheet that needs one. */
const rtFirst = (v) => String(v ?? "").split(",")[0];
/* rtKeys: the ticked values of a multi facet or filter ("a,b" → ["a","b"], "" → []); rtPick keeps those in allowed, as a comma list. */
const rtKeys = (v) => String(v ?? "").split(",").filter(Boolean);
const rtPick = (v, allowed) => rtKeys(v).filter((k) => allowed.includes(k)).join(",");
const rtMono = (v) => (v ? h("span", { class: "mono" }, v) : rtDash());

/* rtHead sets the page head: title, description, badges beside the title, buttons on the right. */
function rtHead(o) {
  const hd = state.head;
  if (!hd || hd.hidden || !hd.setRight) return;
  if (o.title) hd.setTitle(o.title);
  if (o.sub !== undefined) hd.setSub(o.sub);
  hd.setBadges(...(o.badges || []).filter(Boolean).map(([t, tone]) => rtBadge(t, tone)));
  hd.setRight(...(o.right || []).flat().filter(Boolean));
}
/* rtTiles: the KPI strip. items: [label, value, {sub, tone, unit, hint}] */
const rtTiles = (items) => h("div", { class: "kgrid kstrip" }, items.filter(Boolean).map(([label, value, o]) => ktile(label, value, o || {})));
/* rtExplain: the bold full-width line under the page head. */
const rtExplain = (...kids) => h("p", { class: "rt-explain" }, ...kids);
const rtCard = (title, body, right, sub) => h("div", { class: "card rt-card" }, cardHead(title, right || null, sub), body);
const rtCount = (n, word) => h("span", { class: "muted mono small" }, `${fmtInt(n)} ${word || "total"}`);

/* rtExport: CSV of rows with the columns' text (what the table shows). */
function rtExport(name, columns, rows) {
  const cols = columns.filter((c) => c && c.label);
  const text = (c, r) => { const v = c.render ? c.render(r) : r[c.key]; return v instanceof Node ? v.textContent : (v ?? ""); };
  downloadText(`${name}-${today()}.csv`, [cols.map((c) => csvCell(c.label)).join(","), ...rows.map((r) => cols.map((c) => csvCell(text(c, r))).join(","))].join("\n"));
}

/* rtGrid: a server-paged table card. o: {fetch(st)->{rows,total}, columns(st,res), chips(st,res)->[{key,label,count,group}],
   chipsMulti (facets are checkboxes: st.chip is a comma list of keys, "" = none ticked; give no "All" chip; chipsAll(st,res) is the "none" count),
   search, filters: [{name, label, any, options | options(res), multi}] (declared, not built: the kit draws them; values in st.f), right(st,res,load), columnsKey(st), actions(st,load), rowMenu(st,load), onRow(st,load),
   select + bulk(sel, st, load), exportName, exportAll(st)->rows, empty(st)->[title,text], onData(res, st), footNote,
   pageSize, state, filtered(st), clear(st)}. Returns {el, load, st, repaint}. */
function rtGrid(o) {
  const st = { offset: 0, size: o.pageSize || Number(store.get("acs-rows", 0)) || 50, q: "", chip: "", f: {}, ...(o.state || {}) };
  for (const d of o.filters || []) if (st.f[d.name] === undefined) st.f[d.name] = d.value ?? "";
  // the kit's toolbar takes filter controls; they are made here from the declarations, in one place for every rates list
  // A filter takes several values ("3,7", sent as one comma list) unless it says multi:false. Each paint builds new
  // controls, so the "off" value is declared ("") and the current value restored through the kit.
  const filterControls = () => (o.filters || []).map((d) => {
    const s = h("select", { "aria-label": d.label, "data-multi": d.multi === false ? "0" : null, onchange: (e) => { st.f[d.name] = e.target.value; st.offset = 0; load(); } },
      h("option", { value: "" }, d.any || d.label),
      (typeof d.options === "function" ? d.options(res) : d.options).map(([v, l]) => h("option", { value: v, selected: String(v) === String(st.f[d.name]) }, l)));
    if (typeof filterDefault === "function") { filterDefault(s, ""); filterSet(s, st.f[d.name] || ""); }
    return s;
  });
  const sel = o.select ? new Set() : null;
  const el = h("div");
  let res = null, fromSearch = false;
  const paint = (error) => {
    const filtered = st.q || st.chip || Object.values(st.f).some(Boolean);
    const [et, ex] = o.empty ? o.empty(st) : ["Nothing here yet.", ""];
    const cols = o.columns(st, res || { rows: [] });
    const chipList = o.chips && res ? o.chips(st, res).filter(Boolean) : null;
    el.replaceChildren(table(cols, error ? [] : res ? res.rows : null, {
      card: true, error, onRetry: () => load(),
      toolbar: {
        search: o.search ? { value: st.q, placeholder: o.search, onInput: (v) => { st.q = v; st.offset = 0; fromSearch = true; load(); } } : null,
        chips: chipList ? chipList.map((c) => ({ label: c.label, count: c.count, group: c.group, on: o.chipsMulti ? rtKeys(st.chip).includes(c.key) : st.chip === c.key,
          onClick: () => { st.chip = c.key; st.offset = 0; load(); } })) : null,
        onChips: o.chipsMulti && chipList ? (idx) => { st.chip = idx.map((i) => chipList[i].key).join(","); st.offset = 0; load(); } : null,
        chipsAll: o.chipsMulti && o.chipsAll && res ? o.chipsAll(st, res) : null,
        filters: o.filters ? filterControls() : null, right: o.right ? o.right(st, res, load) : null,
        onRefresh: () => load(),
        onExport: o.exportName ? busy(async () => {
          const rows = o.exportAll ? await run(() => o.exportAll(st)) : (res ? res.rows : []);
          rtExport(o.exportName, cols, rows);
        }) : null },
      columnsKey: o.columnsKey ? o.columnsKey(st) : null, footNote: o.footNote || null,
      actions: o.actions ? o.actions(st, load) : null, inlineMax: o.inlineMax,
      rowMenu: o.rowMenu ? o.rowMenu(st, load) : null,
      onRow: o.onRow ? o.onRow(st, load) : null,
      emptyTitle: filtered ? "Nothing matches those filters" : et,
      emptyText: filtered ? "Clear the search or pick another chip to see more." : ex,
      emptyAction: filtered ? h("button", { class: "btn", type: "button", onclick: () => { st.q = ""; st.chip = (o.state || {}).chip || ""; st.offset = 0; for (const k of Object.keys(st.f)) st.f[k] = ""; load(); } }, "Clear filters") : (o.emptyAction || null),
      select: sel, onSelect: () => res && paint(),
      bulk: sel && o.bulk ? { actions: o.bulk(sel, st, load), onClear: () => { sel.clear(); paint(); } } : null,
      pager: res && !o.noPager ? { offset: st.offset, size: st.size, total: res.total, onPage: (n) => { st.offset = n; load(); },
        onSize: o.pageSize ? null : (n) => { st.size = n; st.offset = 0; store.set("acs-rows", n); load(); } } : null,
    }));
    const inp = el.querySelector(".tsearch input");
    if (inp && fromSearch && document.activeElement === document.body) { inp.focus(); inp.setSelectionRange(inp.value.length, inp.value.length); }
    fromSearch = false;
  };
  async function load() {
    try { res = await o.fetch(st); } catch (e) { res = null; paint(e); return; }
    if (sel) sel.clear();
    o.onData?.(res, st);
    paint();
  }
  paint();
  return { el, load, st, repaint: () => paint() };
}

// "Price a call": runs the same rules the call engine uses.
async function rtQuote(planId) {
  const lk = await lookups();
  const f = form([
    { type: "heading", label: "Test call" },
    { name: "plan_id", label: "Plan", type: "select", search: true, int: true, options: opts(lk.rate_plans), required: true, help: "The plan whose prices are tried." },
    { name: "src", label: "Caller ID", placeholder: "12015550123", help: "Needed for caller-ID rates, jurisdiction and origin surcharges." },
    { name: "dst", label: "Called number", placeholder: "13125550199", required: true, help: "Digits in full international form, as the customer dials them." },
  ], { plan_id: Number(planId) || (lk.rate_plans[0] || {}).id });
  const out = h("div", { class: "rt-quote" });
  const go = busy(async () => {
    const r = await run(() => GET("rates-quote?" + rtQs(f.read())));
    if (!r.found) { out.replaceChildren(h("div", { class: "note" }, r.reason)); return; }
    const t = r.trace, res = t.resolution;
    const place = (p) => (p && p.found ? `${p.npa}-${p.nxx} · ${p.state} ${p.country} ${p.rate_center}` : "not in the jurisdiction data");
    out.replaceChildren(
      rtTiles([["Matched prefix", r.matched_prefix], ["Base rate", rtR5(r.base_rate)], ["Rate charged", rtR5(r.rate)], ["Connect fee", rtR5(r.connect_fee)]]),
      h("dl", { class: "rt-dl" },
        h("dt", {}, "Priced by"), h("dd", {}, { prefix: "Prefix rate", npanxx: "NPA-NXX rate", callerid: `Caller-ID rate (group ${t.cid_group || ""})`, customer: "Customer's own price" }[t.method] || t.method),
        h("dt", {}, "Jurisdiction"), h("dd", {}, t.jurisdiction ? RT_JUR[t.jurisdiction] || t.jurisdiction : "Not looked at (no jurisdiction price or rule needed it, or not a NANP call)"),
        res ? [h("dt", {}, "Why"), h("dd", {}, res.why), h("dt", {}, "Caller"), h("dd", {}, place(res.origin)), h("dt", {}, "Called"), h("dd", {}, place(res.dest))] : null,
        h("dt", {}, "Surcharge annexe"), h("dd", {}, t.annex || "None — base rate only"),
        h("dt", {}, "Surcharges"), h("dd", {}, t.surcharges.length ? t.surcharges.map((s) => `${s.name}: +${s.added}`).join(" · ") : "none matched"),
        h("dt", {}, "Billing"), h("dd", {}, `${r.min_seconds}/${r.increment} seconds · ${r.description || ""}`)),
      t.notes.length ? h("p", { class: "muted small" }, t.notes.join(" ")) : null);
  });
  drawer("Price a call", h("div", {}, f.el, h("div", { class: "toolbar end" }, h("button", { class: "btn primary", type: "button", onclick: go }, "Price it")), out), [],
    { sub: "Runs the rules the switch uses on a live call: longest prefix on the plan, then caller-ID, NPA-NXX and jurisdiction prices, then surcharges. Nothing is charged." });
}

// ------------------------------------------------------------------ Rates (prefix rates)
const RT_RATE_PATH = { prefix: "prefix-rates", npanxx: "npanxx-rates", cid: "cid-rates" };
const RT_NARROW = { prefix: "prefix", npanxx: "npanxx", cid: "callerid" };

async function pagePrefixRates(root) {
  const lk = await lookups();
  const editable = can("plans", "edit");
  const money = !hidePrices();
  const kp = h("div");
  let stats = {};
  const view = (st) => (st.chip === "npanxx" ? "npanxx" : st.chip === "cid" ? "cid" : "prefix");
  const params = (st, all) => {
    const base = { limit: all ? 5000 : st.size, offset: all ? 0 : st.offset, q: st.q, plan_id: st.f.plan_id };
    if (view(st) !== "prefix") return base;
    return { ...base, status: { active: "active", disabled: "disabled" }[st.chip] || "", shape: st.chip === "prefix" ? "prefix" : "", below: st.chip === "below" ? 1 : "" };
  };
  const path = (st) => ({ prefix: "prefix-rates-view", npanxx: "npanxx-rates-view", cid: "cid-rates-view" }[view(st)]);
  const g = rtGrid({
    state: { q: hashParam("q") || "" },
    search: "Search prefix, destination or plan",
    select: editable,
    fetch: async (st) => {
      const r = await GET(`${path(st)}?${rtQs(params(st))}`);
      if (view(st) === "prefix") stats = r.stats || {};
      else if (!stats.total && stats.total !== 0) stats = (await GET("prefix-rates-view?limit=1")).stats || {};
      return r;
    },
    onData: () => {
      const s = stats;
      kp.replaceChildren(rtTiles([
        ["Rate rows", fmtInt(s.total), { sub: `${fmtInt(s.plans)} plans` }],
        money ? ["Negative margin", s.negative < 0 ? null : fmtInt(s.negative), { sub: "sell below buy", tone: s.negative > 0 ? "crit" : "" }] : null,
        ["NPA-NXX rows", fmtInt(s.npanxx), { sub: "jurisdictional" }],
        ["Caller-ID rates", fmtInt(s.cid), { sub: "narrowed by the caller" }],
      ]));
    },
    filters: [{ name: "plan_id", label: "Plan", any: "All plans", value: hashParam("plan") || "", options: lk.rate_plans.map((p) => [p.id, p.name]) }],
    chips: () => {
      const s = stats;
      return [{ key: "", label: "All", count: s.total }, { key: "active", label: "Active", count: s.active }, { key: "disabled", label: "Disabled", count: s.disabled },
        { key: "prefix", label: "Prefix only", count: (s.total || 0) - (s.jurisdiction || 0) }, { key: "npanxx", label: "+ NPA-NXX", count: s.npanxx },
        { key: "cid", label: "+ Caller ID", count: s.cid }, money && s.negative >= 0 ? { key: "below", label: "Sell ≤ buy", count: s.negative } : null];
    },
    columnsKey: (st) => "rt-rates-" + view(st),
    columns: (st) => rtRateColumns(view(st), money),
    exportName: "rates",
    exportAll: async (st) => (await GET(`${path(st)}?${rtQs(params(st, true))}`)).rows,
    actions: (st, load) => (editable ? [{ label: "Edit", icon: "l-edit", run: (r) => rtEditRate(r, lk, load, { narrow: RT_NARROW[view(st)] }) }] : null),
    inlineMax: 1,
    rowMenu: (st, load) => (editable ? (r) => [
      { label: r.status === "disabled" ? "Enable" : "Disable", onSelect: () => rtToggleRate(r, view(st), load) },
      { label: "Price a call on this plan", onSelect: () => rtQuote(r.plan_id) },
      { label: "Delete", destructive: true, onSelect: () => rtDeleteRate(r, view(st), load) },
    ] : null),
    onRow: (st, load) => (editable ? (r) => rtEditRate(r, lk, load, { narrow: RT_NARROW[view(st)] }) : null),
    bulk: (sel, st, load) => [
      { label: "Disable selected", onClick: () => rtBatchRates(sel, view(st), { status: "disabled" }, load) },
      { label: "Enable selected", onClick: () => rtBatchRates(sel, view(st), { status: "active" }, load) },
      view(st) !== "cid" ? { label: "Delete selected", destructive: true, onClick: () => rtBatchRates(sel, view(st), null, load) } : null,
    ],
    empty: () => ["No rates", "A plan with no rate matching a destination produces NO_RATE, and the call is not billed."],
  });
  rtHead({
    title: "Rates",
    sub: "Selling prices per plan. The longest destination prefix wins; a caller-ID group or an NPA-NXX only narrows a rate further.",
    badges: [["Prefix required on every rate", "warn"], ["Edits apply immediately", "err"]],
    right: [
      h("button", { class: "btn", type: "button", onclick: () => rtDeckOverview() }, icon("l-list"), "Deck overview"),
      h("button", { class: "btn", type: "button", onclick: () => rtQuote(rtFirst(g.st.f.plan_id)) }, "Price a call"),
      editable ? h("button", { class: "btn", type: "button", onclick: () => rtCidGroups(() => g.load()) }, "Caller-ID groups") : null,
      editable ? h("a", { class: "btn", href: "#/import-rates" }, icon("l-upload"), "Import provider rates") : null,
      editable ? h("button", { class: "btn primary", type: "button", onclick: () => rtEditRate(null, lk, () => g.load(), { plan: rtFirst(g.st.f.plan_id), narrow: RT_NARROW[view(g.st)] }) }, icon("plus"), "Add rate") : null,
    ],
  });
  root.replaceChildren(
    rtExplain("Every rate here is a prefix rate on a plan. An NPA-NXX rate or a caller-ID rate only narrows a prefix rate the plan already has; a call no rate reaches is NO_RATE and is not billed."),
    kp, g.el,
    h("p", { class: "muted small rt-foot" }, "US jurisdiction prices (inter / intra / indeterminate) apply only to 11-digit NANP numbers and fall back to the sell rate when 0. Dated rates turn Scheduled → Active → Expired by themselves within a minute."));
  await g.load();
}

function rtRateColumns(view, money) {
  const plan = { label: "Plan", key: "plan_name", cls: "nowrap" };
  const matched = { label: "Matched on", render: (r) => rtBadge(view === "npanxx" ? "NPA-NXX" : view === "cid" ? "Caller ID" : rtIsJur(r) ? "Prefix + jurisdiction" : "Prefix", view === "prefix" ? "" : "info") };
  const eff = { label: "Effective", render: (r) => (r.effective_from || r.effective_to ? h("span", { class: "mono small nowrap" }, `${rtDay(r.effective_from) || "now"} → ${rtDay(r.effective_to) || "no end"}`) : rtDash()) };
  const status = { label: "Status", render: (r) => statusBadge(r.status, { active: "Active", disabled: "Disabled", scheduled: "Scheduled", expired: "Expired" }[r.status] || r.status) };
  const cur = { label: "Cur", render: () => h("span", { class: "mono muted" }, rtCur()) };
  const buy = money ? { label: "Buy", num: true, render: (r) => (r.buy ? h("span", { title: r.buy_carrier || null }, rtR5(r.buy)) : rtDash()) } : null;
  const margin = money ? { label: "Margin", num: true, render: (r) => (r.margin ? h("span", { class: r.below_buy ? "bad" : "" }, rtR5(r.margin)) : rtDash()) } : null;
  const blocks = [
    { label: "Connect fee", num: true, render: (r) => rtR4(r.connect_fee) },
    { label: "Initial block", num: true, render: (r) => rtSec(r.min_seconds) },
    { label: "Increment", num: true, render: (r) => rtSec(r.increment) }];
  if (view === "npanxx") return [plan, matched,
    { label: "Prefix", render: () => rtDash() },
    { label: "Destination", render: (r) => r.description || (r.state ? `${r.country || ""} ${r.state} ${r.rate_center || ""}` : rtDash()) },
    { label: "NPA-NXX", render: (r) => h("b", { class: "mono" }, `${r.npa}-${r.nxx}`) },
    { label: "Jurisdiction data", render: (r) => (r.state ? rtBadge(`${r.state} · ${r.country || "no country"}`, "ok") : rtBadge("Not in LERG", "warn")) },
    { label: "Inter", num: true, render: (r) => rtR5(r.rate_inter) },
    { label: "Intra", num: true, render: (r) => rtR5z(r.rate_intra) },
    { label: "Indet.", num: true, render: (r) => rtR5z(r.rate_indet) }, ...blocks, cur, eff, status];
  if (view === "cid") return [plan, matched,
    { label: "Prefix", render: (r) => h("b", { class: "mono" }, r.prefix) },
    { label: "Destination", render: (r) => r.description || rtDash() },
    { label: "NPA-NXX", render: () => rtDash() },
    { label: "Caller-ID group", render: (r) => h("span", {}, r.group_name, h("small", { class: "muted" }, ` · ${fmtInt(r.members)} prefixes${r.group_status !== "active" ? " · off" : ""}`)) },
    { label: "Sell", num: true, render: (r) => rtR5(r.rate) }, buy, margin, ...blocks, cur, status];
  return [plan, matched,
    { label: "Prefix", render: (r) => h("b", { class: "mono" }, r.prefix) },
    { label: "Destination", render: (r) => r.description || rtDash() },
    { label: "NPA-NXX", render: () => rtDash() },
    { label: "Caller-ID group", render: () => rtDash() },
    { label: "Sell", num: true, render: (r) => rtR5(r.rate) }, buy, margin, ...blocks, cur, eff,
    { label: "Inter", num: true, render: (r) => rtR5z(r.rate_inter) },
    { label: "Intra", num: true, render: (r) => rtR5z(r.rate_intra) },
    { label: "Indet.", num: true, render: (r) => rtR5z(r.rate_indet) }, status];
}

async function rtToggleRate(r, view, load) {
  if (r.status !== "disabled") {
    const what = view === "npanxx" ? `NPA-NXX ${r.npa}-${r.nxx}` : r.prefix;
    if (!await confirmBox("Disable this rate?", "This sets the rate to Disabled rather than removing the row. Call records keep pointing at it, so the billing history stays explainable.", "Disable", true, {
      impact: ["The rate stays on the list as Disabled and can be enabled again.",
        `Calls to ${what} on ${r.plan_name} fall to the next-longest rate, or NO_RATE.`, "A NO_RATE call is refused and not billed."] })) return;
  }
  await run(() => api("PATCH", `${RT_RATE_PATH[view]}/${r.id}`, { status: r.status === "disabled" ? "active" : "disabled" }), r.status === "disabled" ? "Enabled." : "Disabled.");
  load();
}
async function rtDeleteRate(r, view, load) {
  const what = view === "npanxx" ? `${r.npa}${r.nxx}` : r.prefix;
  if (!await confirmBox("Delete this rate?", "The row is removed for good. Disabling keeps it and is the reversible choice.", "Delete rate", true, {
    impact: [`${r.plan_name} stops pricing ${what} at once.`, "Old call records keep their amounts but lose the link to this rate.", "This cannot be undone."], phrase: what })) return;
  await run(() => api("DELETE", `${RT_RATE_PATH[view]}/${r.id}`), "Deleted.");
  load();
}
async function rtBatchRates(sel, view, set, load) {
  const n = sel.size;
  if (!set) {
    if (!await confirmBox(`Delete ${fmtInt(n)} rates?`, "The rows are removed for good. Disabling them is the reversible choice.", "Delete rates", true,
      { impact: [`${fmtInt(n)} rates stop pricing calls at once.`, "This cannot be undone."], phrase: "DELETE" })) return;
  } else if (set.status === "disabled" && !await confirmBox(`Disable ${fmtInt(n)} rates?`, "Calls to these destinations fall to the next-longest rate, or NO_RATE.", "Disable", true)) return;
  if (view === "cid") {
    for (const id of [...sel]) await run(() => api("PATCH", `cid-rates/${id}`, set));
    toast(`${fmtInt(n)} rates changed.`);
  } else {
    const r = await run(() => api("POST", `${RT_RATE_PATH[view]}/batch`, set ? { ids: [...sel], set } : { ids: [...sel], delete: true }));
    toast(`${fmtInt(r.changed ?? r.deleted ?? n)} rates changed.`);
  }
  load();
}

/* One sheet for the three kinds of rate: "Narrow this rate" picks PREFIX / NPANXX / CALLERID. */
async function rtEditRate(row, lk, reload, o = {}) {
  let narrow = o.narrow || "prefix";
  const groups = (await GET("rate-cid-groups-view").catch(() => ({ rows: [] }))).rows;
  const slot = h("div");
  let f;
  const narrowSel = h("select", { "aria-label": "Narrow this rate", disabled: !!row },
    [["prefix", "PREFIX — the destination prefix alone"], ["npanxx", "NPANXX — one NPA-NXX, priced by jurisdiction"], ["callerid", "CALLERID — only for callers in a caller-ID group"]]
      .map(([v, l]) => h("option", { value: v, selected: v === narrow }, l)));
  const dates = [
    { type: "heading", label: "When" },
    { name: "effective_from", label: "Effective from", type: "date", help: "Blank = from now. A future date keeps the rate Scheduled until that day." },
    { name: "effective_to", label: "Effective to", type: "date", help: "Blank = no end date. From this day the rate is Expired." },
  ];
  const billing = [
    { name: "connect_fee", label: "Connection fee", type: "money", placeholder: "0.000000", help: "Charged once when the call is answered." },
    { name: "min_seconds", label: "Initial block (seconds)", type: "number", default: 0, help: "The first charge covers this many seconds. 0 bills per increment from the first second." },
    { name: "increment", label: "Billing increment (seconds)", type: "number", default: 60, help: "After the initial block, time is charged in steps of this many seconds." },
  ];
  const status = { name: "status", label: "Rate active", type: "select", options: [["active", "Active"], ["disabled", "Disabled — calls fall to the next-longest rate"]], help: "A dated rate shows Scheduled or Expired by itself; Disabled always wins." };
  const planF = { name: "plan_id", label: "Plan", type: "select", search: true, search: true, int: true, options: opts(lk.rate_plans), required: true, help: "Plans are shared: every customer on the plan gets this price." };
  const fieldsFor = (n) => {
    if (n === "npanxx") return [{ type: "heading", label: "What it matches" }, planF,
      { name: "npa", label: "NPA", required: true, placeholder: "212", help: "3 digits, the area code." },
      { name: "nxx", label: "NXX", required: true, placeholder: "555", help: "3 digits, the exchange. The plan also needs a prefix rate (for example 1) that reaches the number." },
      { name: "description", label: "Destination", placeholder: "New York NY" },
      { type: "heading", label: "Price by jurisdiction" },
      { name: "rate_inter", label: "Interstate rate", type: "money", required: true, help: "Charged to the customer, per minute, when caller and called are in different states." },
      { name: "rate_intra", label: "Intrastate rate", type: "money", placeholder: "0 = interstate" },
      { name: "rate_indet", label: "Indeterminate rate", type: "money", placeholder: "0 = higher of the two", help: "Used when the caller cannot be placed." },
      ...billing, ...dates, { type: "heading", label: "Status" }, status];
    if (n === "callerid") return [{ type: "heading", label: "What it matches" }, planF,
      { name: "group_id", label: "Caller ID group", type: "select", search: true, int: true, options: opts(groups, groups.length ? null : "No groups yet"), required: true, help: "The rate applies only when the caller's number starts with one of the group's prefixes." },
      { name: "prefix", label: "Destination prefix", required: true, placeholder: "44", help: "Digits only. It must be at least as long as the plan's prefix rate it narrows." },
      { name: "description", label: "Destination", placeholder: "United Kingdom" },
      { type: "heading", label: "Price" },
      { name: "rate", label: "Sell rate", type: "money", required: true, placeholder: "0.020000", help: "Charged to the customer, per minute." },
      ...billing, { type: "heading", label: "Status" }, { ...status, help: null }];
    return [{ type: "heading", label: "What it matches" }, planF,
      { name: "prefix", label: "Destination prefix", required: true, placeholder: "44", help: "Digits only. The longest matching prefix wins." },
      { name: "description", label: "Destination", placeholder: "United Kingdom" },
      { type: "heading", label: "Price" },
      { name: "rate", label: "Sell rate", type: "money", required: true, placeholder: "0.020000", help: "Charged to the customer, per minute." },
      ...billing,
      { name: "free_seconds", label: "Free seconds", type: "number", default: 0, help: "Calls this short are not charged." },
      { name: "route_group_id", label: "Trunk group for this prefix", type: "select", search: true, int: true, options: opts(lk.route_groups, "Same as the plan"), help: "Sends calls to this prefix to another trunk group than the plan's." },
      ...dates,
      { type: "heading", label: "US jurisdiction prices (NANP numbers only)" },
      { name: "rate_inter", label: "Interstate", type: "money", placeholder: "0 = use the sell rate" },
      { name: "rate_intra", label: "Intrastate", type: "money", placeholder: "0 = interstate, then sell" },
      { name: "rate_indet", label: "Indeterminate", type: "money", placeholder: "0 = higher of inter / intra" },
      { type: "heading", label: "Status" }, status];
  };
  const defaults = { plan_id: Number(o.plan) || (lk.rate_plans[0] || {}).id, increment: 60, min_seconds: 0, status: "active" };
  const paint = () => { f = form(fieldsFor(narrow), row ? { ...row, status: row.status === "disabled" ? "disabled" : "active" } : defaults); slot.replaceChildren(f.el); };
  narrowSel.onchange = () => { narrow = narrowSel.value; paint(); };
  paint();
  const path = () => (narrow === "npanxx" ? "npanxx-rates" : narrow === "callerid" ? "cid-rates" : "prefix-rates");
  let close;
  const save = busy(async () => {
    const v = f.read();
    if (row) await run(() => api("PATCH", `${path()}/${row.id}`, v), "Saved.");
    else await run(() => api("POST", path(), v), "Rate added.");
    close(); reload();
  });
  const title = row ? (narrow === "npanxx" ? `NPA-NXX ${row.npa}-${row.nxx}` : `Rate ${row.prefix}`) : "Add rate";
  close = drawer(title, h("div", {},
    h("div", { class: "form" }, h("div", { class: "fsec" }, h("span", {}, "Rate type"), h("i")), h("label", { class: "field" }, h("span", {}, "Narrow this rate"), narrowSel,
      h("small", {}, row ? "Fixed once the rate exists." : "A prefix rate is the base; NPA-NXX and caller-ID rates narrow it."))),
    slot),
  [h("button", { class: "btn primary", type: "button", onclick: save }, row ? "Save" : "Add rate")],
  { sub: row ? `${row.plan_name} · edits apply to the next call` : "Edits apply to the next call.", status: row ? statusBadge(row.status) : null });
}

async function rtCidGroups(after) {
  const editable = can("plans", "edit");
  const body = h("div");
  const load = async () => {
    const r = await GET("rate-cid-groups-view");
    body.replaceChildren(table([
      { label: "Group", render: (g) => h("b", {}, g.name) },
      { label: "Caller prefixes", render: (g) => (g.prefixes ? h("span", { class: "mono small" }, g.prefixes) : rtBadge("empty", "warn")) },
      { label: "Rates", num: true, render: (g) => fmtInt(g.rates) },
      { label: "Status", render: (g) => statusBadge(g.status) },
    ], r.rows, { emptyTitle: "No caller-ID groups", emptyText: "A group lists caller prefixes (for example 1201, 1973). A caller-ID rate then prices calls from those callers differently.",
      actions: editable ? [{ label: "Edit", icon: "l-edit", run: (g) => edit(g) }] : null,
      rowMenu: editable ? (g) => [{ label: "Delete", destructive: true, onSelect: async () => {
        if (!await confirmBox("Delete this caller-ID group?", "Its caller-ID rates are deleted with it.", "Delete group", true, { impact: [`${fmtInt(g.rates)} caller-ID rates removed.`, "This cannot be undone."], phrase: g.name })) return;
        await run(() => api("DELETE", `rate-cid-groups/${g.id}`), "Deleted."); load(); after?.();
      } }] : null }));
  };
  const edit = (g) => {
    const f = form([
      { type: "heading", label: "Group" },
      { name: "name", label: "Group name", required: true, placeholder: "New Jersey callers" },
      { name: "description", label: "Description", help: "For your team: who these callers are." },
      { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["disabled", "Disabled — its rates stop applying"]] },
      { type: "heading", label: "Caller prefixes" },
      { name: "prefixes", label: "Prefixes, one per line or comma-separated", type: "textarea", help: "A caller matches when their number starts with one of these. A 10-digit NANP caller ID is also tried with a leading 1." },
    ], g ? { ...g, prefixes: (g.prefixes || "").replace(/, /g, "\n") } : { status: "active" });
    let close;
    close = drawer(g ? g.name : "New caller-ID group", f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      const v = f.read();
      const want = [...new Set(String(v.prefixes || "").split(/[\s,;]+/).map((x) => x.replace(/^\+/, "")).filter(Boolean))];
      delete v.prefixes;
      const id = g ? g.id : (await run(() => api("POST", "rate-cid-groups", v))).id;
      if (g) await run(() => api("PATCH", `rate-cid-groups/${g.id}`, v));
      const have = (await GET(`rate-cid-members?group_id=${id}&limit=1000`)).rows;
      for (const m of have) if (!want.includes(m.prefix)) await run(() => api("DELETE", `rate-cid-members/${m.id}`));
      for (const p of want) if (!have.some((m) => m.prefix === p)) await run(() => api("POST", "rate-cid-members", { group_id: id, prefix: p }));
      toast("Group saved."); close(); load(); after?.();
    }) }, g ? "Save" : "Add group")]);
  };
  drawer("Caller-ID groups", h("div", {}, editable ? h("div", { class: "toolbar end" }, h("button", { class: "btn primary", type: "button", onclick: () => edit(null) }, icon("plus"), "New group")) : null, body), [],
    { wide: true, sub: "Lists of caller prefixes. A caller-ID rate narrows a prefix rate for callers in its group." });
  await load();
}

/* Rate sheet: a plan's selling prices as CSV (never a buy price). Exposed for the Plans page as rtRateSheet(planId). */
function rtRateSheet(planId) { location.href = "/api/rate-sheet" + (planId ? `?plan_id=${planId}` : ""); }

async function rtDeckOverview() {
  const r = await GET("rates-overview");
  drawer("Deck overview", h("div", {},
    h("div", { class: "toolbar end" }, h("button", { class: "btn", type: "button", onclick: () => rtRateSheet(0) }, icon("l-download"), "All plans rate sheet")),
    table([
      { label: "Plan", render: (p) => h("a", { href: `#/prefix-rates?plan=${p.id}` }, p.name) },
      { label: "Rates", num: true, render: (p) => fmtInt(p.rates) },
      { label: "Active", num: true, render: (p) => fmtInt(p.active) },
      { label: "Scheduled", num: true, render: (p) => fmtInt(p.scheduled) },
      { label: "Jurisdiction", num: true, render: (p) => fmtInt(p.jurisdiction) },
      { label: "NPA-NXX", num: true, render: (p) => fmtInt(p.npanxx) },
      { label: "Caller ID", num: true, render: (p) => fmtInt(p.cid) },
      { label: "Lowest", num: true, render: (p) => rtR5(p.min_rate) },
      { label: "Highest", num: true, render: (p) => rtR5(p.max_rate) },
      { label: "Surcharges", render: (p) => p.annex || rtDash() },
      { label: "Customers", num: true, render: (p) => fmtInt(p.customers) },
      { label: "Last import", render: (p) => rtTime(p.last_import) },
    ], r.rows, { emptyTitle: "No plans yet.", actions: [{ label: "Rate sheet", icon: "l-download", run: (p) => rtRateSheet(p.id), title: "Download this plan's prices as CSV: Prefix, Destination, Sell price, Initial block, Billing block, Plan" }] })),
  [], { wide: true, sub: "What prices each plan, and how. A rate sheet is the plan's selling prices as CSV; it never holds a buy price." });
}

// ------------------------------------------------------------------ Origination Surcharges
const RT_SUR_EXAMPLE = "name,type,amount,mode,priority,origin_code,destination_code,destination_prefix,npa,nxx,jurisdiction,billing_type,effective_from,effective_to\n" +
  "Regulatory,per minute,0.002,additive,0,,1,,,,,,,\nHigh-cost origin,per minute,0.015,additive,10,44,1,,,,INTER,,2027-01-01,\nAlaska override,per minute,0.05,override,100,,1,1907,,,,,,\n";
const RT_VER_BADGE = { draft: "info", published: "ok", retired: "" };

async function rtProviderList() {
  if (hidePrices() || !can("carriers")) return [];
  try { return (await GET("providers?limit=500")).rows; } catch { return []; }
}

async function pageSurcharges(root) {
  const editable = can("plans", "edit");
  const providers = await rtProviderList();
  const kp = h("div"), annexBox = h("div"), verBox = h("div"), plansBox = h("div");
  let v = null, picked = null;
  rtHead({
    title: "Origination Surcharges",
    sub: "Amounts added to the termination rate, chosen by where the call came from.",
    badges: [["Immutable when published", "ok"], ["Added to a rate, never replaces one", "warn"]],
    right: [
      h("button", { class: "btn", type: "button", onclick: () => downloadText("surcharges-example.csv", RT_SUR_EXAMPLE) }, icon("l-download"), "Example CSV"),
      h("button", { class: "btn", type: "button", onclick: () => rtQuote() }, "Price a call"),
      editable ? h("a", { class: "btn", href: "#/import-surcharges" }, icon("l-upload"), "Import an annexe") : null,
      editable ? h("button", { class: "btn primary", type: "button", onclick: () => rtEditAnnex(null, providers, load) }, icon("plus"), "New annexe") : null,
    ],
  });
  root.replaceChildren(
    rtExplain("A surcharge is never a price on its own. A plan bound to an annexe prices a call at its rate first, then adds the rules of the annexe's published version that match the call; a plan with no annexe prices at the base rate alone."),
    kp, annexBox, h("div", { class: "gap" }), verBox, h("div", { class: "gap" }), plansBox);
  async function load() {
    v = await GET("surcharges-view");
    const s = v.stats;
    const drafts = v.annexes.reduce((a, x) => a + x.drafts, 0);
    kp.replaceChildren(rtTiles([
      ["Annexes", fmtInt(s.annexes), { sub: `${fmtInt(v.annexes.filter((x) => x.status !== "active").length)} retired` }],
      ["Versions", fmtInt(s.versions), { sub: `${fmtInt(drafts)} drafts` }],
      ["Live now", fmtInt(s.live), { sub: "published, enabled, effective now", tone: s.live ? "ok" : "" }],
      ["Plans surcharged", fmtInt(s.plans_surcharged), { sub: "unbound plans price at the base rate alone" }],
    ]));
    if (picked) picked = v.annexes.find((x) => x.id === picked.id) || null;
    annexBox.replaceChildren(rtCard("Annexes", table([
      { label: "Annexe", key: "name" },
      { label: "Provider", render: (x) => x.provider_name || rtDash() },
      { label: "Currency", render: (x) => rtMono(x.currency) },
      { label: "Versions", num: true, render: (x) => fmtInt(x.versions) },
      { label: "Live version", render: (x) => (x.live_version ? rtBadge(`v${x.live_version} LIVE`, "ok") : rtBadge("none published", "warn")) },
      { label: "Rules", num: true, render: (x) => `${fmtInt(x.active_rules)} / ${fmtInt(x.rules)}` },
      { label: "Plans bound", num: true, render: (x) => h("span", { title: x.plan_names || null }, fmtInt(x.plans_bound)) },
      { label: "Status", render: (x) => statusBadge(x.status === "active" ? "active" : "disabled", x.status === "active" ? "Active" : "Retired") },
    ], v.annexes, {
      onRow: (x) => { picked = x; paintVersions(); },
      actions: [{ label: "Versions", icon: "l-list", run: (x) => { picked = x; paintVersions(); verBox.scrollIntoView({ block: "nearest" }); } },
        editable ? { label: "Edit", icon: "l-edit", run: (x) => rtEditAnnex(x, providers, load) } : null].filter(Boolean),
      rowMenu: editable ? (x) => [
        { label: x.status === "active" ? "Retire (disable)" : "Enable", onSelect: busy(async () => {
          if (x.status === "active" && !await confirmBox("Retire this annexe?", "Its rules stop applying to calls. Every version is kept.", "Retire", true,
            { impact: [`${fmtInt(x.plans_bound)} plans bound to it price at the base rate alone until it is enabled.`] })) return;
          await run(() => api("PATCH", `surcharge-annexes/${x.id}`, { status: x.status === "active" ? "disabled" : "active" }), x.status === "active" ? "Retired." : "Enabled."); load();
        }) },
        { label: "Delete", destructive: true, onSelect: busy(async () => {
          if (!await confirmBox("Delete this annexe?", "Every version and rule of it is removed.", "Delete annexe", true,
            { impact: [`${fmtInt(x.versions)} versions and their rules are removed.`, `${fmtInt(x.plans_bound)} plans go back to the base rate only.`, "This cannot be undone."], phrase: x.name })) return;
          await run(() => api("DELETE", `surcharge-annexes/${x.id}`), "Deleted."); if (picked && picked.id === x.id) picked = null; load();
        }) }] : null,
      emptyTitle: "No surcharge annexes", emptyText: "Create one, or import a file under Import an annexe.",
    }), rtCount(v.annexes.length)));
    paintVersions();
    plansBox.replaceChildren(rtCard("Plan bindings", table([
      { label: "Plan", key: "name" },
      { label: "Termination method", render: (p) => rtBadge(p.method, "info") },
      { label: "Engine", render: () => rtBadge("Live call path", "") },
      { label: "Surcharge annexe", render: (p) => (editable ? h("select", { "aria-label": `Surcharge annexe for ${p.name}`, onchange: busy(async (e) => {
        await run(() => api("POST", "surcharge-bindings", { plan_id: p.id, annex_id: e.target.value ? Number(e.target.value) : null }), "Binding saved."); load();
      }) }, h("option", { value: "" }, "None — base rate only"), v.annexes.map((x) => h("option", { value: x.id, selected: x.id === p.surcharge_annex_id }, x.name)))
        : (p.annex_name || "None — base rate only")) },
    ], v.plans, { emptyTitle: "No plans yet." }), rtCount(v.plans.length), "A plan prices from one annexe at most; the binding applies to the next call."));
  }
  async function paintVersions() {
    const r = await GET("surcharge-versions" + (picked ? `?annex_id=${picked.id}` : ""));
    verBox.replaceChildren(rtCard(picked ? `Versions of ${picked.name}` : "All versions", table([
      picked ? null : { label: "Annexe", key: "annex_name" },
      { label: "Version", render: (x) => h("b", { class: "mono" }, `v${x.version}`) },
      { label: "Lifecycle", render: (x) => h("span", { class: "rt-badges" }, rtBadge(x.state, RT_VER_BADGE[x.state]), x.state === "published" ? rtBadge("LIVE", "ok") : null) },
      { label: "Rules", num: true, render: (x) => `${fmtInt(x.active_rules)} / ${fmtInt(x.rules)}` },
      { label: "Note", render: (x) => x.note || rtDash() },
      { label: "Created", render: (x) => rtTime(x.created_at) },
      { label: "Published", render: (x) => (x.published_at ? h("span", {}, fmtTime(x.published_at), x.published_by ? h("small", { class: "muted" }, ` by ${x.published_by}`) : null) : rtDash()) },
    ].filter(Boolean), r.rows, {
      onRow: (x) => rtVersionRules(x, load),
      actions: (x) => [
        { label: x.state === "draft" && editable ? "Edit rules" : "View", icon: "l-list", run: () => rtVersionRules(x, load) },
        editable && x.state === "draft" ? { label: "Validate", run: () => rtValidate(x) } : null,
        editable && x.state === "draft" ? { label: "Publish", tone: "brand", run: () => rtPublish(x, load) } : null,
        editable ? { label: "Duplicate", icon: "l-copy", run: busy(async () => { await run(() => api("POST", "surcharge-versions", { from_id: x.id }), `Draft made from v${x.version}.`); load(); }) } : null,
        editable && x.state === "draft" ? { label: "Delete draft", tone: "crit", run: busy(async () => {
          if (!await confirmBox(`Delete draft v${x.version}?`, "A draft never priced a call; nothing else changes.", "Delete draft", true, { impact: [`${fmtInt(x.rules)} draft rules are removed.`] })) return;
          await run(() => api("DELETE", `surcharge-versions/${x.id}`), "Draft deleted."); load();
        }) } : null,
      ].filter(Boolean),
      inlineMax: 3,
      emptyTitle: picked ? "This annexe has no versions" : "No versions yet", emptyText: "A new annexe starts with a draft. Add rules to it, then publish it.",
    }), h("span", { class: "rt-badges" }, picked ? h("button", { class: "btn xs", type: "button", onclick: () => { picked = null; paintVersions(); } }, "All versions") : null,
      editable && picked ? h("button", { class: "btn xs", type: "button", onclick: busy(async () => { await run(() => api("POST", "surcharge-versions", { annex_id: picked.id }), "Draft added."); load(); }) }, icon("plus"), "New draft") : null,
      rtCount(r.total)), "A published version is never edited: duplicate it, change the draft, then publish. Publishing retires the version that was live."));
  }
  await load();
}

async function rtValidate(x) {
  const r = await run(() => GET(`surcharge-versions/${x.id}/validate`));
  drawer(`Validate v${x.version}`, h("div", {},
    r.ok ? h("div", { class: "note ok" }, "Nothing stops this version from being published.") : h("div", { class: "note err" }, "Fix these before publishing:"),
    r.problems.length ? h("ul", { class: "problems" }, r.problems.map((p) => h("li", {}, p))) : null,
    r.warnings.length ? [h("p", { class: "muted" }, "Worth a look:"), h("ul", { class: "problems" }, r.warnings.map((p) => h("li", {}, p)))] : null), [], { sub: x.annex_name });
}
async function rtPublish(x, load) {
  if (!await confirmBox(`Publish v${x.version}?`, "From the next call this version's rules are added to every plan bound to the annexe. It can never be edited after this.", "Publish", false,
    { impact: [`v${x.version} becomes LIVE with ${fmtInt(x.active_rules)} active rules.`, "The version that is live now is retired (kept for the record).", `${fmtInt(x.plans_bound)} plans are bound to this annexe.`] })) return;
  await run(() => api("POST", `surcharge-versions/${x.id}/publish`), `v${x.version} published.`);
  load();
}

function rtEditAnnex(x, providers, reload) {
  const f = form([
    { type: "heading", label: "Annexe" },
    { name: "name", label: "Annexe name", required: true, placeholder: "Origin surcharges — USA", help: "Shown on Plan bindings and in the price trace." },
    { name: "provider_id", label: "Provider (optional)", type: "select", search: true, int: true, options: opts(providers, "None"), help: "The carrier whose surcharges these are, for the record. It does not change pricing." },
    { name: "currency", label: "Currency", placeholder: rtCur(), help: "Three-letter code of the amounts. It must be the switch currency to price calls." },
    { name: "notes", label: "Notes", type: "textarea", help: "For your team. Never shown to customers." },
    { type: "heading", label: "Status" },
    { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["disabled", "Retired — its rules stop applying"]], help: "A retired annexe adds nothing to any plan bound to it." },
  ], x || { currency: rtCur(), status: "active" });
  let close;
  close = drawer(x ? x.name : "New annexe", f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
    if (x) await run(() => api("PATCH", `surcharge-annexes/${x.id}`, f.read()), "Saved.");
    else await run(() => api("POST", "surcharge-annexes", f.read()), "Annexe created with an empty draft v1.");
    close(); reload();
  }) }, x ? "Save" : "Create annexe")], { sub: x ? null : "A new annexe starts with an empty draft. Add rules to it, then publish it." });
}

async function rtVersionRules(ver, reloadParent) {
  const editable = can("plans", "edit") && ver.state === "draft";
  const noCond = (r) => !r.origin_cc && !r.dest_cc && !r.dest_prefix && !r.npa && !r.nxx && (!r.jurisdiction || r.jurisdiction === "any") && (!r.billing_type || r.billing_type === "any");
  // filters are declared on the list (search, type chips, a max-amount select); the kit's toolbar draws them
  const g = rtGrid({
    search: "Search country or code…", noPager: true,
    fetch: async (st) => {
      // the version's rules are few: fetched whole, the ticked chips match here (a rule shows when it matches ANY)
      const keys = rtKeys(st.chip);
      let rows = (await GET("surcharges?" + rtQs({ version_id: ver.id, limit: 1000, q: st.q }))).rows;
      if (keys.length) rows = rows.filter((r) => keys.some((k) => (k === "override" ? r.mode === "override" : k === "none" ? noCond(r) : r.kind === k)));
      if (st.f.max) rows = rows.filter((r) => Number(r.amount) <= Number(st.f.max));
      return { rows, total: rows.length };
    },
    chipsMulti: true,
    chips: () => [["per_minute", "Per minute"], ["percent", "Percentage"], ["per_call", "Per call"], ["override", "Override"], ["none", "No conditions"]].map(([key, label]) => ({ key, label })),
    filters: [{ name: "max", label: "Max surcharge", any: "Any amount", multi: false, options: ["0.001", "0.005", "0.01", "0.05", "0.1", "1", "10"].map((v) => [v, `≤ ${v}`]) }],
    right: () => (editable ? h("button", { class: "btn xs primary", type: "button", onclick: () => editRule(null) }, icon("plus"), "Add rule") : null),
    columns: () => [
      { label: "Priority", num: true, key: "priority" },
      { label: "Rule", key: "name" },
      { label: "Type", render: (r) => rtBadge(RT_SUR_KIND[r.kind], r.kind === "per_call" ? "warn" : "info") },
      { label: "Amount", num: true, render: (r) => (r.kind === "percent" ? `${Number(r.amount)}%` : rtR5(r.amount)) },
      { label: "Mode", render: (r) => rtBadge(r.mode === "override" ? "Override" : "Additive", r.mode === "override" ? "err" : "") },
      { label: "Applies when", render: (r) => rtRuleWhen(r) },
      { label: "Status", render: (r) => statusBadge(r.status, r.status === "active" ? "Active" : "Off") },
    ],
    onRow: () => (editable ? editRule : null),
    actions: () => (editable ? [{ label: "Edit", icon: "l-edit", run: (r) => editRule(r) }, { label: "Delete", icon: "l-trash", tone: "crit", run: (r) => delRule(r) }] : null),
    empty: () => ["No rules yet", editable ? "Add a rule, or import a file." : "This version has no rules."],
  });
  const load = () => g.load();
  drawer(`Rules in version ${ver.version}`, h("div", {},
    ver.state === "draft" ? null : h("div", { class: "note" }, `Version ${ver.version} is ${ver.state} and cannot change. Duplicate it to a new draft to edit.`),
    h("p", { class: "muted" }, "Additive rules sum together on top of the rate. An override rule applies alone: the highest-priority override that matches wins. Per-minute and percentage rules add to the rate per minute; per-call rules add to the connection fee."),
    g.el), [], { wide: true, sub: `${ver.annex_name} · ${ver.state}`, status: rtBadge(ver.state, RT_VER_BADGE[ver.state]), onClose: reloadParent });
  async function delRule(r) {
    if (!await confirmBox("Delete this surcharge rule?", `It is removed from draft v${ver.version}. Calls are not affected until the draft is published.`, "Delete rule", true)) return;
    await run(() => api("DELETE", `surcharges/${r.id}`), "Rule deleted."); load();
  }
  function editRule(r) {
    const f = form([
      { type: "heading", label: "Rule" },
      { name: "name", label: "Rule name", required: true, placeholder: "Regulatory", help: "Shown in the price trace and the rules table." },
      { name: "kind", label: "Type", type: "select", options: [["per_minute", "Fixed per minute"], ["percent", "Percentage of the rate"], ["per_call", "Per call"]] },
      { name: "amount", label: "Amount per minute", type: "money", required: true, placeholder: "0.001000" },
      { name: "mode", label: "Mode", type: "select", options: [["additive", "Additive — sums with others"], ["override", "Override — this one alone"]] },
      { name: "priority", label: "Priority", type: "number", default: 0, help: "Higher first. Decides which override wins; ties go to the older rule." },
      { type: "heading", label: "Applies when (empty = every call)" },
      { name: "origin_cc", label: "Origin country code", placeholder: "any", help: "The caller's country code, matched as a prefix of the caller ID." },
      { name: "dest_cc", label: "Destination country code", placeholder: "any", help: "Matched as a prefix of the dialled number — 1 is NANP." },
      { name: "dest_prefix", label: "Destination prefix", placeholder: "any", help: "Also a prefix match: 1800 matches 18005551234." },
      { name: "npa", label: "NPA", placeholder: "any", help: "3 digits." },
      { name: "nxx", label: "NXX", placeholder: "any", help: "3 digits." },
      { name: "jurisdiction", label: "Jurisdiction", type: "select", options: [["any", "Any"], ["inter", "INTER"], ["intra", "INTRA"], ["indeterminate", "Indeterminate"]] },
      { name: "billing_type", label: "Billing type", type: "select", options: [["any", "Any"], ["prefix", "PREFIX"], ["npanxx", "NPA-NXX"]] },
      { name: "effective_from", label: "Effective from", type: "date" },
      { name: "effective_to", label: "Effective to", type: "date", help: "Blank = no end date." },
      { type: "heading", label: "Status" },
      { name: "status", label: "Active", type: "select", options: [["active", "Active"], ["disabled", "Off"]], help: "An Off rule stays in the version but never adds anything." },
    ], r || { kind: "per_minute", mode: "additive", priority: 0, jurisdiction: "any", billing_type: "any", status: "active" });
    const amountLabel = f.inputs.amount.closest("label").querySelector("span");
    const relabel = () => {
      const k = f.inputs.kind.value;
      amountLabel.firstChild.textContent = k === "percent" ? "Amount (% of the rate)" : k === "per_call" ? "Amount per call" : "Amount per minute";
      f.inputs.amount.placeholder = k === "percent" ? "10" : "0.001000";
    };
    f.inputs.kind.addEventListener("change", relabel); relabel();
    let close;
    close = drawer(r ? r.name : "Add rule", f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      const v = { ...f.read(), version_id: ver.id };
      if (r) await run(() => api("PATCH", `surcharges/${r.id}`, v), "Saved.");
      else await run(() => api("POST", "surcharges", v), "Rule added.");
      close(); load();
    }) }, r ? "Save" : "Add rule")], { sub: `Draft v${ver.version} · published versions never change` });
  }
  await load();
}

function rtRuleWhen(r) {
  const parts = [];
  if (r.origin_cc) parts.push(`from ${r.origin_cc}`);
  if (r.dest_cc) parts.push(`to ${r.dest_cc}`);
  if (r.dest_prefix) parts.push(`prefix ${r.dest_prefix}`);
  if (r.npa || r.nxx) parts.push(`NPA-NXX ${r.npa || "***"}-${r.nxx || "***"}`);
  if (r.jurisdiction && r.jurisdiction !== "any") parts.push(RT_JUR[r.jurisdiction]);
  if (r.billing_type && r.billing_type !== "any") parts.push(r.billing_type === "npanxx" ? "NPA-NXX billed" : "PREFIX billed");
  if (r.effective_from || r.effective_to) parts.push(`${rtDay(r.effective_from) || "…"} → ${rtDay(r.effective_to) || "no end"}`);
  return parts.length ? parts.join(" AND ") : rtBadge("every call on this annexe", "warn");
}

// ------------------------------------------------------------------ import wizard (shared): 1 Upload · 2 Map · 3 Preview · 4 Import
/* cfg: {kinds: [[kind,label]], kind, target(kind) -> {el, read() -> params, ready() -> true|message}, options(kind) -> fields,
         defaults, dated(kind) -> bool, goodCols(kind), after(job), commitLabel, confirmCommit(params, preview) -> Promise<bool>,
         head(startOverButton|null), uploadTitle} */
const RT_STEPS = [["Upload", "carrier file"], ["Map", "type · columns · targets"], ["Preview", "validation · rejected rows"], ["Import", "background job"]];

function rtImportWizard(root, cfg) {
  let kind = cfg.kind || cfg.kinds[0][0];
  let step = 1, file = null, body = "", preview = null, checks = null, map = null, autoMap = null, job = null, policy = "abort";
  let target = cfg.target(kind);
  let optForm = form(cfg.options(kind), cfg.defaults || {});
  let extra = rtExtraForm(kind, cfg);
  const steps = h("ol", { class: "rt-steps", "aria-label": "Import steps" });
  const pane = h("div");
  const fileName = h("span", { class: "muted" }, "No file chosen");
  const fileIn = h("input", { type: "file", accept: ".csv,.txt,text/csv", hidden: true, onchange: async () => {
    file = fileIn.files[0]; fileIn.value = "";
    if (!file) return;
    body = await file.text(); map = null; autoMap = null;
    fileName.textContent = `${file.name} · ${fmtInt(Math.max(1, Math.round(file.size / 1024)))} KB`;
    analyse(2);
  } });
  const startOver = h("button", { class: "btn", type: "button", onclick: () => reset() }, "Start over");
  const reset = () => { clearTimers(); file = null; body = ""; preview = null; checks = null; map = null; autoMap = null; job = null; fileName.textContent = "No file chosen"; go(1); };
  const params = () => ({ ...target.read(), ...optForm.read(), ...extra.read(), kind, on_reject: policy, ...(map ? { map: JSON.stringify(map) } : {}) });
  function go(n) {
    step = n;
    steps.replaceChildren(...RT_STEPS.map(([t, s], i) => h("li", { class: i + 1 < step ? "done" : i + 1 === step ? "on" : "", "aria-current": i + 1 === step ? "step" : null },
      h("i", {}, i + 1 < step ? "✓" : String(i + 1)), h("span", {}, h("b", {}, t), h("small", {}, s)))));
    cfg.head?.(step > 1 && step < 4 ? startOver : null);
    if (step === 1) paintUpload(); else if (step === 2) paintMap(); else if (step === 3) paintPreview();
  }
  function paintUpload() {
    const method = cfg.kinds.length > 1 ? h("div", { class: "kchips", role: "group", "aria-label": "Billing method" }, cfg.kinds.map(([k, l]) =>
      h("button", { type: "button", class: "kchip", "aria-pressed": String(k === kind), onclick: () => { setKind(k); paintUpload(); } }, l))) : null;
    pane.replaceChildren(rtCard(cfg.uploadTitle || "1 · Upload the carrier file", h("div", { class: "card-body" },
      method ? h("div", { class: "rt-field" }, h("span", { class: "muted" }, "Billing method"), method, rtBadge("one only, no fallback", "")) : null,
      h("div", { class: "toolbar" }, h("button", { class: "btn primary", type: "button", onclick: () => fileIn.click() }, icon("l-upload"), "Choose CSV"), fileIn, fileName),
      h("p", { class: "muted small" }, "CSV up to 40 MB. A header row is found by itself; blank lines are skipped. Nothing is written until you commit in step 3."))));
  }
  function setKind(k) {
    kind = k; map = null; autoMap = null;
    target = cfg.target(kind); optForm = form(cfg.options(kind), cfg.defaults || {}); extra = rtExtraForm(kind, cfg);
  }
  async function analyse(next) {
    if (!body) { toast("Choose a CSV file first.", true); return; }
    try {
      const r = await run(() => api("POST", "imports/preview?" + rtQs(params()), body, true));
      preview = r.preview; checks = r.checks || {};
      for (const k of ["missing", "samples", "columns", "good", "bad"]) preview[k] = preview[k] || [];
      preview.reasons = preview.reasons || {};
      map = { ...preview.map };
      if (!autoMap) autoMap = { ...preview.map };
      go(next);
    } catch (e) { if (!(e instanceof ApiError)) throw e; }
  }
  const width = () => Math.max(preview.header ? preview.header.length : 0, ...preview.samples.map((x) => x.length), 0);
  const labelOf = (name) => (preview.columns.find((c) => c.name === name) || {}).label || name;
  const fieldAt = (m, i) => Object.keys(m || {}).find((k) => m[k] === i) || "";
  function blocked() {
    const ready = target.ready();
    if (preview.missing.length) return `Map these columns first: ${preview.missing.map(labelOf).join(", ")}.`;
    if (ready !== true) return ready;
    if (preview.valid === 0) return "No row passed validation.";
    return "";
  }
  function paintMap() {
    const p = preview;
    const rows = [];
    for (let i = 0; i < width(); i++) {
      const sel = h("select", { "aria-label": `Use column ${i + 1} as`, onchange: () => {
        for (const k of Object.keys(map)) if (map[k] === i || k === sel.value) delete map[k];
        if (sel.value) map[sel.value] = i;
        analyse(2);
      } }, h("option", { value: "" }, "Ignore"), p.columns.map((c) => h("option", { value: c.name, selected: fieldAt(map, i) === c.name }, c.label + (c.required ? " *" : ""))));
      rows.push({ n: i + 1, header: p.header ? p.header[i] : `Column ${i + 1}`, sample: p.samples.map((s) => s[i] ?? "").filter(Boolean).slice(0, 2).join(" · "),
        detected: fieldAt(autoMap, i) ? labelOf(fieldAt(autoMap, i)) : "", sel });
    }
    const kindLabel = (cfg.kinds.find(([k]) => k === kind) || [, kind])[1];
    // the note follows the form: picking the plan or trunk clears it without a repaint
    const note = h("span", { class: "muted" });
    const showWhy = () => { const w = blocked(); note.replaceChildren(w ? "Not ready to validate: " + w : ""); note.hidden = !w; };
    const targetsBody = h("div", { class: "card-body", onchange: showWhy, oninput: showWhy }, target.el, optForm.el, extra.el);
    showWhy();
    pane.replaceChildren(
      h("div", { class: "rt-split" },
        rtCard("Detected Type", h("dl", { class: "rt-dl rt-pad" },
          h("dt", {}, "File"), h("dd", {}, file ? file.name : "—"),
          h("dt", {}, "Rows"), h("dd", {}, `${fmtInt(p.rows)} data lines`),
          h("dt", {}, "Header"), h("dd", {}, p.has_header ? "Found — columns matched by name" : "None — columns matched by position"),
          h("dt", {}, "Read as"), h("dd", {}, rtBadge(kindLabel, "info"), p.suggest ? h("small", { class: "warn-text" }, " This file has NPA and NXX columns but no prefix: it looks like an NPA-NXX + Jurisdiction file.") : null))),
        rtCard("If a row fails validation", rtPolicy(() => policy, (v) => { policy = v; }), rtBadge("policy", ""))),
      h("div", { class: "gap" }),
      rtCard("2 · Column mapping", table([
        { label: "#", num: true, key: "n" },
        { label: "Header", key: "header" },
        { label: "Sample", render: (r) => h("span", { class: "mono small" }, r.sample) },
        { label: "Detected", render: (r) => (r.detected ? rtBadge(r.detected, "ok") : rtDash()) },
        { label: "Use as", render: (r) => r.sel },
      ], rows, { emptyTitle: "No columns found" }), rtBadge(`${width()} columns`, "")),
      h("div", { class: "gap" }),
      rtCard("Targets and billing terms", targetsBody),
      h("div", { class: "toolbar end rt-gap" },
        note,
        h("button", { class: "btn ghost", type: "button", onclick: () => go(1) }, "Back"),
        h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
          const ready = target.ready();
          if (ready !== true) { toast(ready, true); return; }
          await analyse(3);
        }) }, "Validate and preview")));
  }
  function paintPreview() {
    const p = preview, c = checks || {};
    const why = blocked();
    const writesNothing = policy === "abort" && p.rejected > 0;
    const jur = (kind === "npanxx" || kind === "lerg") && c.known_exchanges !== null && c.known_exchanges !== undefined;
    pane.replaceChildren(
      h("div", { class: "note" }, "Nothing has been written yet. Commit starts a background job; the import can be reversed from Import History."),
      rtTiles([
        ["File rows", fmtInt(p.rows), { sub: "data lines read" }],
        [kind === "lerg" ? "Exchanges to write" : kind === "surcharges" ? "Rules to write" : "Rates to write", fmtInt(p.valid), { sub: p.checked < p.rows ? `of the first ${fmtInt(p.checked)} checked` : "valid rows" }],
        ["Rejected", fmtInt(p.rejected), { sub: policy === "abort" ? "abort: any reject stops it" : "skipped and kept", tone: p.rejected ? "crit" : "" }],
        c.conflicts !== null && c.conflicts !== undefined ? ["Conflicts", fmtInt(c.conflicts), { sub: "change an existing price", tone: c.conflicts ? "warn" : "" }] : null,
        c.new !== null && c.new !== undefined ? ["New", fmtInt(c.new), { sub: "not on the target yet" }] : null,
      ]),
      jur ? rtCard("Jurisdiction coverage", h("div", { class: "card-body" },
        h("p", {}, h("b", {}, `${fmtInt(c.known_exchanges)} of ${fmtInt(c.checked)}`), kind === "lerg" ? " exchanges in this file are already in the jurisdiction data (they will be updated)." :
          " NPA-NXX codes in this file are in the jurisdiction data."),
        kind === "npanxx" && c.known_exchanges < c.checked ? h("p", { class: "muted small" }, "The rest cannot be placed in a state: calls to them price at the indeterminate rate until the jurisdiction data covers them.") : null)) : null,
      jur ? h("div", { class: "gap" }) : null,
      rtCard("What will be written", table(cfg.goodCols(kind), p.good.map((g) => ({ line: g.line, ...g.row })), { emptyTitle: "No row passed validation", emptyText: "Go back and check the column mapping." }),
        h("span", { class: "muted small" }, p.valid > p.good.length ? `first ${p.good.length} of ${fmtInt(p.valid)}` : `${fmtInt(p.good.length)} rows`)),
      p.rejected ? [h("div", { class: "gap" }), rtCard(`Rejected rows — ${fmtInt(p.rejected)}`, h("div", {},
        h("div", { class: "rt-badges rt-pad" }, Object.entries(p.reasons).map(([code, n]) => rtBadge(`${code} · ${fmtInt(n)}`, "err"))),
        table([{ label: "Line", num: true, key: "line" }, { label: "Reason", render: (b) => h("b", { class: "mono" }, b.code) }, { label: "Field", key: "field" },
          { label: "Detail", key: "reason" }, { label: "Original values", render: (b) => h("span", { class: "mono small" }, b.raw) }], p.bad)),
      h("button", { class: "btn xs", type: "button", onclick: busy(downloadRejects) }, icon("l-download"), "Download rejected rows"))] : null,
      h("div", { class: "gap" }),
      h("div", { class: "rt-policy-line" }, h("span", { class: "muted" }, "Rejection policy: "), h("b", {}, policy === "abort" ? "Abort the import" : "Import the valid rows and report the rest")),
      writesNothing ? h("div", { class: "note err" }, h("b", {}, "This import will write nothing. "), `${fmtInt(p.rejected)} rows are rejected and the policy is Abort. Fix the file, or go back and choose to import the valid rows.`) : null,
      h("div", { class: "toolbar end rt-gap" },
        why ? h("span", { class: "muted" }, why) : null,
        h("button", { class: "btn ghost", type: "button", onclick: () => go(2) }, "Back to mapping"),
        h("button", { class: "btn", type: "button", onclick: () => reset() }, "Discard"),
        h("button", { class: "btn primary", type: "button", disabled: !!why || null, onclick: busy(commit) }, writesNothing ? "Record the refusal" : (cfg.commitLabel || "Commit"))));
  }
  async function downloadRejects() {
    const r = await run(() => api("POST", "imports/preview?" + rtQs({ ...params(), rejects: "all" }), body, true));
    downloadText(`rejected-rows-${(file ? file.name : "import").replace(/\.\w+$/, "")}.csv`, toCSV(["line", "code", "field", "reason", "raw"], r.rejects));
  }
  async function commit() {
    const ready = target.ready();
    if (ready !== true) { toast(ready, true); return; }
    const pr = { ...params(), file: file ? file.name : "" };
    if (pr.mode === "replace" && !await confirmBox("Replace everything?", "Rows of this target that are not in the file are removed.", "Replace", true,
      { impact: ["Rows missing from the file are removed from the target.", "The import can be reversed from Import History."] })) return;
    if (cfg.confirmCommit && !await cfg.confirmCommit(pr, preview)) return;
    job = await run(() => api("POST", "imports?" + rtQs(pr), body, true));
    go(4);
    track();
  }
  function track() {
    const paint = (j) => {
      const done = ["done", "failed", "cancelled", "reverted"].includes(j.status);
      pane.replaceChildren(rtCard(done ? (j.status === "done" ? "Imported" : j.status === "failed" ? "The import failed" : "The import stopped") : "Importing", h("div", { class: "card-body" },
        done ? null : h("p", { class: "muted" }, "The file is being read in the background. You can leave this page — Import Jobs shows its progress."),
        rtTiles([["Status", null], ["Rows", fmtInt(j.total_rows)], ["Written", fmtInt(j.written)], ["Unchanged", fmtInt(j.unchanged)],
          j.removed ? ["Removed", fmtInt(j.removed)] : null, ["Rejected", fmtInt(j.rejected), { tone: j.rejected ? "crit" : "" }], ["Took", rtTook(j.seconds)]].filter((x) => x && x[0] !== "Status")),
        h("div", { class: "rt-progress" }, rtJobBadge(j.status), rtBar(j.percent), h("small", { class: "muted mono" }, `${j.percent}% · ${fmtInt(j.processed_rows)} of ${fmtInt(j.total_rows)} rows`)),
        j.error ? h("div", { class: "note err" }, j.error) : null,
        h("div", { class: "toolbar end" },
          !done ? h("button", { class: "btn danger", type: "button", onclick: busy(async () => { await run(() => api("POST", `imports/${j.id}/cancel`), "Cancelled."); }) }, "Cancel") : null,
          j.rejected ? h("a", { class: "btn", href: `#/import-rejected?job=${j.id}` }, "Rejected rows") : null,
          h("a", { class: "btn", href: "#/import-history" }, "Import history"),
          done ? h("button", { class: "btn primary", type: "button", onclick: () => reset() }, "Import another file") : null))));
      if (done) { clearTimers(); cfg.after?.(j); }
    };
    paint(job);
    every(1000, async () => { try { job = await GET(`imports/${job.id}`); paint(job); } catch { clearTimers(); } });
  }
  root.replaceChildren(steps, pane);
  go(1);
}

function rtBar(pct) {
  const w = Math.round(Math.max(0, Math.min(100, Number(pct) || 0)) / 5) * 5;
  return h("div", { class: "meter-bar rt-bar" }, h("i", { class: "w" + w }));
}

/* The two rejection policies, as radio cards. */
function rtPolicy(get, set) {
  const name = "rt-policy-" + Math.random().toString(36).slice(2, 7);
  const opt = (v, title, text) => h("label", { class: "rt-radio" }, h("input", { type: "radio", name, value: v, checked: get() === v, onchange: () => set(v) }),
    h("span", {}, h("b", {}, title), h("small", {}, text)));
  return h("div", { class: "card-body rt-radios" },
    opt("abort", "Abort the import", "Nothing is written while any row is rejected. The strictest reading, and the default."),
    opt("skip", "Import the valid rows and report the rest", "Rejected rows are recorded and downloadable; the rest are written."));
}

/* Currency and effective dates, for the kinds that carry them. */
function rtExtraForm(kind, cfg) {
  const fields = [];
  if (kind !== "lerg" && kind !== "surcharges") fields.push({ name: "currency", label: "Currency", default: rtCur(), help: `The file's prices must be in ${rtCur()}, the currency this switch bills in. Nothing converts them.` });
  if (cfg.dated !== false && (kind === "rates" || kind === "npanxx")) fields.push(
    { name: "effective_from", label: "Effective from", type: "date", help: "When the imported rates start pricing. Blank = as soon as the import finishes." },
    { name: "effective_to", label: "Effective to", type: "date", help: "Blank = no end date." });
  return fields.length ? form(fields) : { el: null, read: () => ({}) };
}

function rtPlanTarget(lk) {
  const f = form([
    { type: "heading", label: "Target" },
    { name: "plan_id", label: "Plan — gets these rates *", type: "select", search: true, int: true, options: opts(lk.rate_plans, "Select the plan this sheet prices…"), help: "A plan reads only its own rates. Every customer on the plan gets these prices." },
    { name: "mode", label: "If the plan already has rates", type: "select", options: [["merge", "Add new and update changed rates"], ["replace", "Replace: remove rates not in the file"]] },
  ], { plan_id: Number(hashParam("plan")) || "" });
  return { el: f.el, read: () => f.read(), ready: () => (f.inputs.plan_id.value ? true : "Choose the plan this file prices.") };
}
function rtTrunkTarget(trunks) {
  const f = form([
    { type: "heading", label: "Target" },
    { name: "carrier_id", label: "Trunk — owns these buy prices *", type: "select", search: true, int: true, options: opts(trunks, "Select the trunk…"), help: "The trunk's buy prices are its cost deck: cheapest-first routing and margins read them." },
    { name: "mode", label: "If the trunk already has prices", type: "select", options: [["merge", "Add new and update changed prices"], ["replace", "Replace: remove prices not in the file"]] },
  ], { carrier_id: Number(hashParam("trunk")) || "" });
  return { el: f.el, read: () => f.read(), ready: () => (f.inputs.carrier_id.value ? true : "Choose the trunk whose buy prices this file holds.") };
}

const rtRateCols = (kind) => (kind === "npanxx" ? [
  { label: "Line", num: true, key: "line" },
  { label: "NPA", render: (r) => h("b", { class: "mono" }, r.npa) },
  { label: "NXX", render: (r) => h("b", { class: "mono" }, r.nxx) },
  { label: "Destination", key: "description" },
  { label: "Inter", num: true, render: (r) => rtR5(r.rate_inter) },
  { label: "Intra", num: true, render: (r) => rtR5z(r.rate_intra) },
  { label: "Indet.", num: true, render: (r) => rtR5z(r.rate_indet) },
  { label: "Block", num: true, render: (r) => rtSec(r.min_seconds) }, { label: "Increment", num: true, render: (r) => rtSec(r.increment) },
  { label: "Conn fee", num: true, render: (r) => rtR4(r.connect_fee) },
] : [
  { label: "Line", num: true, key: "line" },
  { label: "Prefix", render: (r) => h("b", { class: "mono" }, r.prefix) },
  { label: "Destination", key: "description" },
  { label: kind === "provider_rates" ? "Provider BUY" : "Customer SELL", num: true, render: (r) => rtR5(r.rate) },
  kind === "rates" ? { label: "Inter", num: true, render: (r) => rtR5z(r.rate_inter) } : null,
  kind === "rates" ? { label: "Intra", num: true, render: (r) => rtR5z(r.rate_intra) } : null,
  { label: "Block", num: true, render: (r) => rtSec(r.min_seconds) }, { label: "Increment", num: true, render: (r) => rtSec(r.increment) },
  kind === "rates" ? { label: "Conn fee", num: true, render: (r) => rtR4(r.connect_fee) } : null,
].filter(Boolean));

const rtBillingOpts = (kind) => [
  { type: "heading", label: kind === "provider_rates" ? "Carrier billing terms (BUY)" : "Customer billing terms (SELL)" },
  kind === "npanxx" ? { name: "strip_cc", label: "Country code to strip", default: "1", help: "Removed from a combined code before splitting NPA and NXX. 1201200 → NPA 201, NXX 200." } : null,
  { name: "min_seconds", label: "Initial block (seconds)", type: "number", default: 0, help: "Used when the file has no column for it. 0 bills per increment from the first second." },
  { name: "increment", label: "Increment (seconds)", type: "number", default: 60, help: "Used when the file has no column for it. At least 1." },
  kind !== "provider_rates" ? { name: "connect_fee", label: "Connection fee", type: "money", placeholder: "0.000000", help: "Used when the file has no column for it." } : null,
].filter(Boolean);

async function pageImportRates(root) {
  const lk = await lookups();
  const buy = !hidePrices() && can("carriers", "edit");
  const trunks = buy ? (await GET("providers-view").catch(() => ({ trunks: [] }))).trunks : [];
  const head = (so) => rtHead({
    title: "Import Provider Rates",
    sub: "Upload a carrier rate file, confirm how it should be read, then publish it to a plan's selling prices or a trunk's buy prices. The whole file is validated before anything is written.",
    badges: [["Separate from Rates CRUD", ""], ["Background job", "info"], ["Reversible", "ok"], ["Applies to the next call", "warn"]],
    right: [so, h("a", { class: "btn", href: "#/import-history" }, "Import history")],
  });
  head(null);
  const method = hashParam("method");
  rtImportWizard(root, {
    kinds: [["rates", "Prefix"], ["npanxx", "NPA-NXX + Jurisdiction"], buy ? ["provider_rates", "Provider buy prices"] : null].filter(Boolean),
    kind: ["npanxx", "provider_rates"].includes(method) && (method !== "provider_rates" || buy) ? method : "rates",
    target: (k) => (k === "provider_rates" ? rtTrunkTarget(trunks) : rtPlanTarget(lk)),
    options: rtBillingOpts, defaults: { increment: 60, min_seconds: 0, strip_cc: "1" }, goodCols: rtRateCols,
    commitLabel: "Commit import", head,
  });
}

async function pageImportSurcharges(root) {
  let annexes = [];
  try { annexes = (await GET("surcharges-view")).annexes; } catch { annexes = []; }
  const providers = await rtProviderList();
  const hist = h("div"), wiz = h("div");
  const head = (so) => rtHead({
    title: "Import Origination Surcharges",
    sub: "A surcharge annexe adds to a termination rate — it never replaces one. Each import becomes a new published version of the annexe.",
    badges: [["Immutable when published", "ok"], ["Adds to the termination rate", "warn"]],
    right: [so, h("button", { class: "btn", type: "button", onclick: () => downloadText("surcharges-example.csv", RT_SUR_EXAMPLE) }, icon("l-download"), "Example CSV")],
  });
  head(null);
  root.replaceChildren(
    rtExplain("This is not the rate importer. Columns: name, type, amount, mode, priority, origin code, destination code, prefix, NPA, NXX, jurisdiction, billing type, effective from / to. A file without an amount column is not a surcharge annexe."),
    wiz, h("div", { class: "gap" }), hist);
  rtImportWizard(wiz, {
    kinds: [["surcharges", "Surcharges"]], uploadTitle: "1 · Choose the surcharge file",
    target: () => {
      const f = form([
        { type: "heading", label: "Target" },
        { name: "annex_id", label: "Target annexe", type: "select", search: true, int: true, options: opts(annexes, "New annexe…") },
        { name: "annex_name", label: "New annexe name", placeholder: "New annexe name, e.g. Origin surcharges — USA" },
        { name: "provider_id", label: "Provider (optional)", type: "select", search: true, int: true, options: opts(providers, "None") },
        { name: "currency", label: "Currency", placeholder: "Currency (ISO 4217)", default: rtCur() },
        { name: "mode", label: "The new version starts from", type: "select", options: [["merge", "The live version's rules, updated by the file"], ["replace", "The file's rules only"]],
          help: "Either way a new version is made and published; the version that was live is retired and kept." },
      ], { currency: rtCur() });
      return { el: f.el, read: () => f.read(), ready: () => (f.inputs.annex_id.value || f.inputs.annex_name.value.trim() ? true : "Choose an annexe or type a new annexe name.") };
    },
    options: () => [], goodCols: () => [
      { label: "Line", num: true, key: "line" }, { label: "Rule", key: "name" }, { label: "Type", render: (r) => rtBadge(RT_SUR_KIND[r.kind], r.kind === "per_call" ? "warn" : "info") },
      { label: "+ Surcharge", num: true, render: (r) => (r.kind === "percent" ? `${Number(r.amount)}%` : rtR5(r.amount)) }, { label: "Mode", key: "mode" },
      { label: "Priority", num: true, key: "priority" }, { label: "Origin code", render: (r) => rtMono(r.origin_cc) }, { label: "Applies when", render: (r) => rtRuleWhen(r) },
      { label: "Effective from", render: (r) => rtMono(rtDay(r.effective_from)) },
    ],
    commitLabel: "Import and publish",
    confirmCommit: (pr, p) => confirmBox("Import and publish?", "The file becomes a new version of the annexe and is published at once.", "Import and publish", false, {
      impact: [`${fmtInt(p.valid)} rules in the new version.`, "The version that is live now is retired and kept for the record.", "Reverse it from the history below if it is wrong."] }),
    after: () => loadHist(), head,
  });
  async function loadHist() {
    const res = await GET("imports?kind=surcharges&limit=20");
    hist.replaceChildren(rtCard("Import history", table([
      { label: "#", num: true, render: (j) => h("span", { class: "mono" }, `#${j.id}`) },
      { label: "File", key: "file_name" },
      { label: "Annexe", render: (j) => j.target || rtDash() },
      { label: "Valid", num: true, render: (j) => fmtInt(j.written + j.unchanged) },
      { label: "Rejected", num: true, render: (j) => (j.rejected ? h("a", { href: `#/import-rejected?job=${j.id}` }, fmtInt(j.rejected)) : "0") },
      { label: "Currency", render: () => rtMono(rtCur()) },
      { label: "Status", render: (j) => rtJobBadge(j.status) },
      { label: "When", render: (j) => rtTime(j.created_at) },
    ], res.rows, { emptyTitle: "No surcharge imports yet", emptyText: "Every import is listed here and can be reverted.",
      actions: can("plans", "edit") ? [{ label: "Revert import", tone: "crit", show: (j) => j.reversible, run: (j) => rtRevert(j, loadHist) }] : null }),
    h("button", { class: "btn xs", type: "button", onclick: loadHist }, icon("l-refresh"), "Refresh")));
  }
  await loadHist();
}

async function rtRevert(j, reload) {
  const sur = j.kind === "surcharges", lerg = j.kind === "lerg";
  if (!await confirmBox(lerg ? "Remove this jurisdiction import?" : sur ? "Revert this surcharge import?" : "Reverse this import?",
    lerg ? "The exchanges this load added are removed and the ones it changed are put back." : sur ? "The version this import made is deleted; the version that was live before goes live again." :
      "Every change it made is undone: written rows go back to what they were and added rows are removed.",
    lerg ? "Remove import" : sur ? "Revert import" : "Reverse import", true, {
      impact: [`${fmtInt(j.written)} written rows are undone${j.removed ? `, ${fmtInt(j.removed)} removed rows come back` : ""}.`,
        lerg ? "NPA-NXX calls priced from these exchanges fall back to indeterminate." : "Calls price from the restored data at once.",
        "The reversal is written to the audit log against your account."] })) return;
  const r = await run(() => api("POST", `imports/${j.id}/revert`));
  toast(`${fmtInt(r.undone)} changes undone.`); reload();
}

async function pageImportLerg(root) {
  const kp = h("div"), cov = h("div"), loads = h("div"), look = h("div"), wiz = h("div"), setBox = h("div");
  const editable = can("plans", "edit");
  let st0 = null;
  const head = (so) => rtHead({
    title: "Jurisdiction Data",
    sub: "The NPA-NXX to state reference that INTRA and INTER are decided from. A number it cannot place is priced at the indeterminate rate, never guessed.",
    badges: [st0 ? (st0.exchanges ? ["Jurisdiction resolvable", "ok"] : ["No data — NPA-NXX billing blocked", "err"]) : null,
      st0 && st0.no_country ? [`${fmtInt(st0.no_country)} exchanges without a country`, "warn"] : null],
    right: [so, h("button", { class: "btn", type: "button", onclick: () => rtQuote() }, "Price a call")],
  });
  let so0 = null;
  root.replaceChildren(
    rtExplain("For a call to a NANP number the caller's and the called number's NPA-NXX are looked up here. Same state → INTRA. Different state → INTER. Not here, no country, or two countries → unresolved, priced at the indeterminate rate."),
    kp, setBox, editable ? wiz : null, h("div", { class: "gap" }), h("div", { class: "cols-2 rt-cols" }, cov, look), h("div", { class: "gap" }), loads);
  if (editable) {
    rtImportWizard(wiz, {
      kinds: [["lerg", "Jurisdiction"]], uploadTitle: "1 · Upload the jurisdiction file",
      target: () => {
        const f = form([{ type: "heading", label: "Dataset" },
          { name: "dataset", label: "Dataset name", placeholder: "LERG 6 · 2026-08", help: "A label for Load history." },
          { name: "country", label: "Country when the file has none", type: "select", options: [["US", "US"], ["CA", "CA"], ["", "None — reject rows without a country"]] }], { country: "US" });
        return { el: f.el, read: () => f.read(), ready: () => true };
      },
      options: () => [], goodCols: () => [{ label: "Line", num: true, key: "line" }, { label: "NPA", render: (r) => h("b", { class: "mono" }, r.npa) }, { label: "NXX", render: (r) => h("b", { class: "mono" }, r.nxx) },
        { label: "State", key: "state" }, { label: "Country", key: "country" }, { label: "OCN", render: (r) => rtMono(r.ocn) }, { label: "Type", render: (r) => r.kind || rtDash() },
        { label: "From", render: (r) => rtMono(r.eff_from) }, { label: "To", render: (r) => rtMono(r.eff_to) }, { label: "Company", key: "company" }, { label: "Rate centre", key: "rate_center" }, { label: "LATA", key: "lata" }],
      commitLabel: "Load dataset",
      after: () => load(), head: (so) => { so0 = so; head(so); },
    });
  } else head(null);
  async function load() {
    const v = await GET("lerg-view");
    const s = v.stats;
    st0 = s; head(so0);
    kp.replaceChildren(rtTiles([["Exchanges known", fmtInt(s.exchanges), { sub: `${fmtInt(s.states)} states / provinces` }], ["NPA-NXX rules", fmtInt(s.rules), { sub: "priced in plans" }],
      ["Rules billable", fmtInt(s.billable), { sub: "their exchange is known", tone: s.billable ? "ok" : "" }], ["Rules unreachable", fmtInt(s.unreachable), { sub: "exchange not in the data", tone: s.unreachable ? "crit" : "" }]]));
    cov.replaceChildren(rtCard("Coverage by state", table([{ label: "State", key: "state" }, { label: "Country", key: "country" },
      { label: "NPAs", num: true, render: (r) => fmtInt(r.npas) }, { label: "Exchanges", num: true, render: (r) => fmtInt(r.exchanges) }], v.coverage,
    { emptyTitle: "No jurisdiction data loaded", emptyText: "Load a dataset to see coverage." }), rtCount(v.coverage.length, "states")));
    loads.replaceChildren(rtCard("Load history", table([
      { label: "#", num: true, render: (j) => h("span", { class: "mono" }, `#${j.id}`) },
      { label: "Status", render: (j) => rtJobBadge(j.status) }, { label: "Dataset", render: (j) => j.dataset || j.file_name }, { label: "File", key: "file_name" },
      { label: "Written", num: true, render: (j) => fmtInt(j.written) }, { label: "Rejected", num: true, render: (j) => (j.rejected ? h("a", { href: `#/import-rejected?job=${j.id}` }, fmtInt(j.rejected)) : "0") },
      { label: "By", key: "created_by" }, { label: "When", render: (j) => rtTime(j.created_at) },
    ], v.loads, { emptyTitle: "No dataset has been loaded", emptyText: "Every load is recorded here and can be reversed.",
      actions: editable ? [{ label: "Remove", tone: "crit", icon: "l-trash", show: (j) => j.reversible, run: (j) => rtRevert({ ...j, kind: "lerg" }, load) }] : null }), rtCount(v.loads.length, "loads")));
  }
  async function loadSettings() {
    const s = await GET("rates-settings");
    const sel = (k, label, help, choices) => h("label", { class: "field" }, h("span", {}, label), h("select", { disabled: !editable, onchange: busy(async (e) => {
      await run(() => api("PUT", "rates-settings", { [k]: e.target.value }), "Saved.");
    }) }, choices.map(([v, l]) => h("option", { value: v, selected: s[k] === v }, l))), h("small", {}, help));
    setBox.replaceChildren(rtCard("When a jurisdiction cannot be decided", h("div", { class: "form rt-pad" },
      sel("jurisdiction_unresolved_inter", "When the origin cannot be placed", "The caller's NPA-NXX is not in the data, or has no country.", [["0", "Price it indeterminate (default)"], ["1", "Price it interstate"]]),
      sel("jurisdiction_cross_country_inter", "Calls between two NANP countries", "For example a Canadian caller to a US number.", [["0", "Unresolved — indeterminate (default)"], ["1", "Treat as interstate"]]))), h("div", { class: "gap" }));
  }
  const lq = h("input", { type: "search", placeholder: "NPA-NXX, state (NJ) or rate centre", "aria-label": "Look up an exchange", oninput: debounce(() => lookUp(), 300) });
  const lbody = h("div");
  look.replaceChildren(rtCard("Look up an exchange", h("div", { class: "card-body" }, h("label", { class: "tsearch" }, icon("l-search"), lq), h("div", { class: "gap" }), lbody)));
  async function lookUp() {
    if (!lq.value.trim()) { lbody.replaceChildren(); return; }
    const r = await GET("lerg?" + rtQs({ q: lq.value, limit: 20 }));
    lbody.replaceChildren(table([{ label: "NPA-NXX", render: (x) => h("b", { class: "mono" }, `${x.npa}-${x.nxx}`) }, { label: "State", key: "state" },
      { label: "Country", render: (x) => x.country || rtBadge("none", "warn") }, { label: "Rate centre", key: "rate_center" }, { label: "OCN", render: (x) => rtMono(x.ocn) },
      { label: "Type", render: (x) => x.kind || rtDash() }, { label: "From → To", render: (x) => (x.eff_from || x.eff_to ? h("span", { class: "mono small" }, `${rtDay(x.eff_from) || "…"} → ${rtDay(x.eff_to) || "…"}`) : rtDash()) }],
    r.rows, { emptyTitle: "Not in the jurisdiction data." }));
  }
  await Promise.all([load(), loadSettings()]);
}

// ------------------------------------------------------------------ Import Jobs, Import History, Rejected Rows
async function pageImportJobs(root) {
  const kp = h("div"), body = h("div");
  let polling = false, worker = null;
  const head = () => rtHead({
    sub: "A rate file is imported by a background worker, not by the upload. This is what each import is doing.",
    badges: [worker && !worker.running ? ["worker not running", "err"] : worker ? ["worker running", "ok"] : null, polling ? ["refreshing every 3s", "info"] : null],
    right: [h("button", { class: "btn", type: "button", onclick: () => load() }, icon("l-refresh"), "Refresh"),
      can("plans", "edit") ? h("a", { class: "btn primary", href: "#/import-rates" }, icon("l-upload"), "Import rates") : null],
  });
  root.replaceChildren(kp, body);
  async function load() {
    const [res, w] = await Promise.all([GET("imports?limit=50"), GET("rates-worker").catch(() => null)]);
    worker = w;
    const s = res.stats;
    kp.replaceChildren(rtTiles([["Running", fmtInt(s.running), { sub: "queued or importing", tone: s.running ? "brand" : "" }], ["Imports", fmtInt(s.imports), { sub: "all outcomes" }],
      ["Committed", fmtInt(s.committed)], ["Rows written", fmtInt(s.written)], ["Rows rejected", fmtInt(s.rejected), { tone: s.rejected ? "crit" : "" }]]),
    worker && !worker.running ? h("div", { class: "note err" }, h("b", {}, "Nothing is running imports. "), worker.seconds_ago < 0 ? "The worker has never run on this switch." : `The worker last ran ${fmtAgo(worker.seconds_ago)} ago. Queued imports wait until the switch service runs again.`) : null);
    body.replaceChildren(rtCard("Recent jobs", table([
      { label: "File", key: "file_name" },
      { label: "Type", render: (j) => h("span", { class: "mono muted" }, RT_KIND[j.kind] || j.kind) },
      { label: "Target", render: (j) => j.target || rtDash() },
      { label: "Status", render: (j) => rtJobBadge(j.status) },
      { label: "Progress", render: (j) => h("div", { class: "rt-progress" }, rtBar(j.percent), h("small", { class: "muted mono" }, `${j.percent}%`)) },
      { label: "Staged", num: true, render: (j) => fmtInt(j.total_rows) },
      { label: "Written", num: true, render: (j) => fmtInt(j.written) },
      { label: "Rejected", num: true, render: (j) => (j.rejected ? h("a", { href: `#/import-rejected?job=${j.id}` }, fmtInt(j.rejected)) : "0") },
      { label: "Took", num: true, render: (j) => rtTook(j.seconds) },
      { label: "Started", render: (j) => rtTime(j.started_at) },
      { label: "Finished", render: (j) => rtTime(j.finished_at) },
    ], res.rows, { emptyTitle: "No imports yet", emptyText: "Start one under Import → Import Rates.",
      actions: can("plans", "edit") ? [{ label: "Cancel", tone: "crit", show: (j) => ["queued", "running"].includes(j.status), run: busy(async (j) => { await run(() => api("POST", `imports/${j.id}/cancel`), "Cancelled."); load(); }) }] : null }),
    rtCount(res.total, "jobs"), "Newest first. A job keeps its record after it finishes, including why it failed."));
    const want = s.running > 0;
    if (want && !polling) { polling = true; every(3000, () => load().catch(() => {})); }
    if (!want && polling) { polling = false; clearTimers(); }
    head();
  }
  head();
  await load();
}

function rtHistoryColumns() {
  return [
    { label: "#", num: true, render: (j) => h("span", { class: "mono" }, `#${j.id}`) },
    { label: "Status", render: (j) => rtJobBadge(j.status) },
    { label: "File", key: "file_name" },
    { label: "Method", render: (j) => h("span", { class: "mono muted" }, RT_KIND[j.kind] || j.kind) },
    { label: "Target", render: (j) => j.target || rtDash() },
    { label: "Parsed", num: true, render: (j) => fmtInt(j.processed_rows) },
    { label: "Written", num: true, render: (j) => fmtInt(j.written) },
    { label: "Unchanged", num: true, render: (j) => fmtInt(j.unchanged) },
    { label: "Rejected", num: true, render: (j) => (j.rejected ? h("a", { href: `#/import-rejected?job=${j.id}` }, fmtInt(j.rejected)) : "0") },
    { label: "By", render: (j) => j.created_by || rtDash() },
    { label: "When", render: (j) => rtTime(j.created_at) },
  ];
}

async function pageImportHistory(root) {
  const kp = h("div");
  rtHead({ sub: "Every rate import attempted on this switch, with what it produced and whether it can still be reversed.",
    badges: [["Audited", "ok"], ["Reversible", "info"]],
    right: [can("plans", "edit") ? h("a", { class: "btn primary", href: "#/import-rates" }, icon("l-upload"), "Import rates") : null] });
  const g = rtGrid({
    fetch: (st) => GET("imports?" + rtQs({ limit: st.size, offset: st.offset, kind: st.chip })),
    onData: (res) => {
      const s = res.stats;
      kp.replaceChildren(rtTiles([["Imports", fmtInt(s.imports), { sub: "all outcomes" }], ["Committed", fmtInt(s.committed), { sub: "finished and written" }],
        ["Rates published", fmtInt(s.written), { sub: "rows written" }], ["Rows rejected", fmtInt(s.rejected), { sub: "kept under Rejected Rows", tone: s.rejected ? "crit" : "" }]]));
    },
    chipsMulti: true,
    chips: () => [{ key: "rates", label: "Prefix" }, { key: "npanxx", label: "NPA-NXX" }, { key: "provider_rates", label: "Provider buy" }, { key: "surcharges", label: "Surcharges" }, { key: "lerg", label: "Jurisdiction" }],
    columns: () => rtHistoryColumns(),
    columnsKey: () => "rt-import-history",
    exportName: "import-history",
    actions: (st, load) => (can("plans", "edit") ? [{ label: "Reverse", tone: "crit", show: (j) => j.reversible, run: (j) => rtRevert(j, load) }] : null),
    rowMenu: () => (j) => [j.rejected ? { label: "Rejected rows", onSelect: () => { location.hash = `#/import-rejected?job=${j.id}`; } } : null,
      j.status === "reverted" ? { label: `Reversed by ${j.reverted_by || "—"}`, disabled: true, onSelect: () => {} } : null],
    footNote: "Only the newest import of a target can be reversed.",
    empty: () => ["No imports yet", "Imports start from Import → Import Rates."],
  });
  root.replaceChildren(kp, g.el);
  await g.load();
}

async function pageRejectedRows(root) {
  const kp = h("div");
  const job = hashParam("job") || "";
  const seen = new Map(); // error codes met so far, so picking one keeps the others in the list
  rtHead({ sub: "Every row an import refused, with the exact reason and the original line kept as it was, so the source file can be fixed.",
    badges: [["Nothing here was written", "info"]],
    right: [job ? h("a", { class: "btn", href: "#/import-rejected" }, `Import #${job} ×`) : null, h("a", { class: "btn", href: "#/import-history" }, "Import history")] });
  const g = rtGrid({
    pageSize: 100, search: "Search reason or values",
    fetch: (st) => GET("import-rejects?" + rtQs({ limit: st.size, offset: st.offset, job_id: job, code: st.f.code, q: st.q, kind: st.chip })),
    onData: (res) => {
      const s = res.stats;
      kp.replaceChildren(rtTiles([["Rejected rows", fmtInt(s.rejected), { sub: "all imports", tone: s.rejected ? "crit" : "" }], ["Distinct reasons", fmtInt(s.distinct), { sub: "error codes seen" }],
        ["Most common", s.most_common || null, { sub: s.most_common ? `${fmtInt(s.most_common_n)} rows` : "" }], ["Imports affected", fmtInt(s.imports), { sub: "with at least one reject" }]]));
      for (const c of res.codes || []) seen.set(c.code, c.n);
    },
    filters: [{ name: "code", label: "Error code", any: "Any reason", options: () => [...seen].map(([c, n]) => [c, `${c} · ${fmtInt(n)}`]) }],
    chipsMulti: true,
    chips: () => [{ key: "rates", label: "Prefix" }, { key: "npanxx", label: "NPA-NXX" }, { key: "provider_rates", label: "Provider buy" }, { key: "surcharges", label: "Surcharges" }, { key: "lerg", label: "Jurisdiction" }],
    columns: () => [
      { label: "Import", render: (r) => h("a", { class: "mono", href: `#/import-rejected?job=${r.job_id}` }, `#${r.job_id}`) },
      { label: "File", key: "file_name" },
      { label: "Method", render: (r) => h("span", { class: "mono muted" }, RT_KIND[r.kind] || r.kind) },
      { label: "Target", render: (r) => r.target || rtDash() },
      { label: "Row", num: true, key: "line" },
      { label: "Error code", render: (r) => h("b", { class: "mono" }, r.code) },
      { label: "Field", key: "field" },
      { label: "Reason", key: "reason" },
      { label: "Original values", render: (r) => h("span", { class: "mono small" }, r.raw) },
      { label: "Import status", render: (r) => rtJobBadge(r.job_status) },
    ],
    columnsKey: () => "rt-rejected",
    exportName: "rejected-rows",
    exportAll: async (st) => (await GET("import-rejects?" + rtQs({ limit: 5000, offset: 0, job_id: job, code: st.f.code, q: st.q, kind: st.chip }))).rows,
    empty: () => ["No rejected rows", "Every row of every import was written."],
  });
  root.replaceChildren(kp, g.el);
  await g.load();
}

// ------------------------------------------------------------------ Providers
const RT_PROV_EMPTY = ["No carriers yet", "Add the carrier you buy minutes from, then assign its trunks (Trunks tab here, or Routes → Trunks) and import its rate sheet under Import Provider Rates."];

async function pageProviders(root) {
  const editable = can("carriers", "edit");
  const kp = h("div");
  let view = null;
  rtHead({
    sub: "The carriers you buy minutes from. A trunk is assigned to a provider, and the trunk's buy prices record what that carrier charges you.",
    badges: [["Carrier cost — admin only", "warn"], ["Balance is informational", ""]],
    right: [editable ? h("button", { class: "btn primary", type: "button", onclick: () => rtEditProvider(null, view, () => g.load()) }, icon("plus"), "Add provider") : null],
  });
  const g = rtGrid({
    search: "Search provider, account or NOC email", select: editable, noPager: true,
    fetch: async (st) => {
      view = await GET("providers-view?" + rtQs({ q: st.q, status: rtPick(st.chip, ["active", "disabled"]), filter: rtPick(st.chip, ["negative", "no_trunks"]) }));
      return view;
    },
    onData: () => {
      const s = view.stats;
      kp.replaceChildren(rtTiles([
        ["Providers", fmtInt(s.providers), { sub: `${fmtInt(s.active)} active` }],
        ["Total balance", fmtMoney(view.total_balance), { sub: "sum across carriers", tone: Number(view.total_balance) < 0 ? "crit" : "" }],
        ["Trunks assigned", fmtInt(s.trunks_assigned || 0), { sub: `across all providers · ${fmtInt(s.unassigned || 0)} trunks without one` }],
        ["Services", fmtInt(s.services || 0), { sub: "trunks with buy prices (cost decks)" }],
        ["Unassigned", fmtInt(s.no_trunks || 0), { sub: "providers with no trunk", tone: s.no_trunks ? "warn" : "" }],
      ]));
    },
    chips: () => {
      const s = view ? view.stats : {};
      return [{ key: "active", label: "Active", count: s.active, group: "Status" }, { key: "disabled", label: "Disabled", count: s.disabled || 0, group: "Status" },
        { key: "negative", label: "Balance negative", count: s.negative || 0, group: "Show" }, { key: "no_trunks", label: "No trunks", count: s.no_trunks || 0, group: "Show" }];
    },
    chipsMulti: true, chipsAll: () => (view ? view.stats.providers : null),
    columns: () => [
      { label: "Provider", key: "name" },
      { label: "Balance", num: true, render: (p) => h("span", { class: Number(p.balance) < 0 ? "bad" : "" }, fmtMoney(p.balance, 4)) },
      { label: "Trunks", num: true, render: (p) => (p.trunks ? h("span", { title: p.trunk_names }, fmtInt(p.trunks)) : rtBadge("none", "warn")) },
      { label: "Services / products", render: (p) => h("span", { class: "rt-two" }, h("b", {}, `${fmtInt(p.rated_trunks)} of ${fmtInt(p.trunks)}`), h("small", { class: "muted" }, "trunks with a cost deck")) },
      { label: "Account ref", render: (p) => rtMono(p.account_ref) },
      { label: "NOC email", render: (p) => p.noc_email || rtDash() },
      { label: "Balance updated", render: (p) => rtTime(p.balance_updated_at) },
      { label: "Status", render: (p) => statusBadge(p.status, p.status === "active" ? "Active" : "Disabled") },
    ],
    columnsKey: () => "rt-providers",
    exportName: "providers",
    actions: (st, load) => [
      editable ? { label: "Balance", icon: "l-edit", run: (p) => rtRefill(p, null, load) } : null,
      { label: "Services", icon: "l-list", run: (p) => { location.hash = `#/provider-rates?provider=${p.id}`; } }].filter(Boolean),
    inlineMax: 2,
    rowMenu: (st, load) => (p) => [
      { label: editable ? "Edit" : "Open", onSelect: () => rtEditProvider(p, view, load) },
      { label: "Trunks", onSelect: () => rtEditProvider(p, view, load, "trunks") },
      { label: "Statement", onSelect: () => rtEditProvider(p, view, load, "balance") },
      editable ? { label: p.status === "active" ? "Disable" : "Enable", onSelect: busy(async () => {
        if (p.status === "active" && !await confirmBox("Disable this provider?", "Every trunk and buy-price link stays intact. It is the reversible alternative to deleting.", "Disable", true,
          { impact: [`${fmtInt(p.trunks)} trunks keep their provider and keep carrying calls.`, "The provider is marked Disabled on lists and reports."] })) return;
        await run(() => api("PATCH", `providers/${p.id}`, { status: p.status === "active" ? "disabled" : "active" }), p.status === "active" ? "Disabled." : "Enabled."); load();
      }) } : null,
      editable ? { label: "Delete", destructive: true, onSelect: () => rtDeleteProvider(p, load) } : null],
    onRow: (st, load) => (p) => rtEditProvider(p, view, load),
    bulk: (sel, st, load) => [
      { label: "Disable selected", onClick: busy(async () => {
        if (!await confirmBox(`Disable ${fmtInt(sel.size)} providers?`, "Trunk and buy-price links stay intact.", "Disable", true)) return;
        await run(() => api("POST", "providers/batch", { ids: [...sel], set: { status: "disabled" } }), "Disabled."); load();
      }) },
      { label: "Enable selected", onClick: busy(async () => { await run(() => api("POST", "providers/batch", { ids: [...sel], set: { status: "active" } }), "Enabled."); load(); }) }],
    empty: () => RT_PROV_EMPTY,
  });
  root.replaceChildren(rtExplain("Balance is what is left of your deposit with a carrier. It is accounting only: nothing on the call path reads it, so it never stops traffic, and negative means you owe them."), kp, g.el);
  await g.load();
}

async function rtDeleteProvider(p, load) {
  if (!await confirmBox("Delete this provider?", "The provider and its balance log are removed. Disabling keeps every link and is reversible.", "Delete provider", true, {
    impact: [`${fmtInt(p.trunks)} trunks stay and become unassigned.`, `${fmtInt(p.entries)} balance entries are removed.`, "This cannot be undone."], phrase: p.name })) return;
  await run(() => api("DELETE", `providers/${p.id}`), "Deleted.");
  load();
}

function rtEditProvider(p, view, reload, tab) {
  const editable = can("carriers", "edit");
  const f = form([
    { type: "heading", label: "Carrier" },
    { name: "name", label: "Provider name", required: true, placeholder: "Carrier Ltd", help: "The carrier you buy minutes from. Trunks and their buy prices are attached to this name." },
    p ? { name: "balance", label: "Prepaid balance (read-only)", readonly: true, help: "Changed from the Balance button on the provider's row — every change is a ledger entry with a reference. It cannot be edited here." }
      : { name: "opening", label: "Prepaid balance", type: "money", placeholder: "0.00", help: "What is left of your deposit with this carrier, recorded as an opening credit. Informational only: it never stops traffic, and negative means you owe them." },
    { name: "currency", label: "Currency", placeholder: rtCur(), default: rtCur(), help: "Three-letter code: the carrier's billing currency, not the customer's." },
    { name: "account_ref", label: "Account reference", help: "Your account number with the carrier, as it appears on their invoices." },
    { type: "heading", label: "Contact" },
    { name: "noc_email", label: "NOC email", type: "email", help: "Where you report call problems to this carrier." },
    { name: "noc_phone", label: "NOC phone" },
    { name: "notes", label: "Notes", type: "textarea", help: "For your team: contract terms, contacts, anything worth keeping." },
    { type: "heading", label: "Status" },
    { name: "status", label: "Active", type: "select", options: [["active", "Active"], ["disabled", "Disabled"]], help: "Disabling keeps every trunk and buy-price link intact. It is the reversible alternative to deleting." },
  ], p || { currency: rtCur(), status: "active" });
  let close;
  const save = busy(async () => {
    const v = f.read();
    const opening = v.opening; delete v.opening;
    if (p) await run(() => api("PATCH", `providers/${p.id}`, v), "Saved.");
    else {
      const made = await run(() => api("POST", "providers", v), "Provider added.");
      if (opening && Number(opening)) await run(() => api("POST", `providers/${made.id}/refill`, { kind: "credit", amount: opening, reference: "OPENING", reason: "Opening balance" }));
      close();
    }
    reload();
  });
  if (!p) { close = drawer("Add provider", f.el, [h("button", { class: "btn primary", type: "button", onclick: save }, "Add provider")], { sub: "Assign its trunks after it exists." }); return; }
  const t = tabs([
    { key: "details", label: "Details", el: f.el },
    { key: "trunks", label: "Trunks", count: p.trunks, load: (el) => rtProviderTrunks(el, p, view, reload) },
    { key: "balance", label: "Statement", count: p.entries, load: (el) => rtProviderBalance(el, p, reload) },
  ], tab);
  close = drawer(p.name, t.el, editable ? [
    h("button", { class: "btn danger", type: "button", onclick: () => { close(); rtDeleteProvider(p, reload); } }, "Delete"),
    h("button", { class: "btn primary", type: "button", onclick: save }, "Save details")] : [],
  { sub: `Balance ${fmtMoney(p.balance, 4)} · ${fmtInt(p.trunks)} trunks`, status: statusBadge(p.status) });
}

function rtProviderTrunks(el, p, view, reload) {
  const editable = can("carriers", "edit");
  const mine = new Set(view.trunks.filter((t) => t.provider_id === p.id).map((t) => t.id));
  // one multi-select picker: a trunk owned by another provider says so, and picking it moves it here
  const sel = h("select", { multiple: true, "aria-label": "Trunks", disabled: !editable }, view.trunks.map((t) => h("option", { value: String(t.id), selected: mine.has(t.id) },
    t.name + (t.provider_id && t.provider_id !== p.id ? ` (now ${nameIn(view.rows, t.provider_id)})` : "") + (t.status !== "active" ? ` · ${t.status}` : ""))));
  const picks = () => new Set([...sel.selectedOptions].map((o) => Number(o.value)));
  el.replaceChildren(view.trunks.length ? h("div", { class: "form" },
    h("div", { class: "fsec" }, h("span", {}, "Trunks"), h("i")),
    h("label", { class: "field" }, h("span", {}, "Trunks this provider owns"), picker(sel, { multi: true, label: "Trunks", placeholder: "No trunks" }),
      h("small", {}, "A trunk belongs to one provider. Picking a trunk that shows another provider moves it here."))) : stateEmpty("No trunks yet.", "Add them under Routes → Trunks."),
    editable && view.trunks.length ? h("div", { class: "toolbar end" }, h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      const on = picks(), drop = [...mine].filter((id) => !on.has(id));
      if (on.size) await run(() => api("POST", "provider-trunks", { provider_id: p.id, carrier_ids: [...on] }));
      if (drop.length) await run(() => api("POST", "provider-trunks", { provider_id: null, carrier_ids: drop }));
      toast("Trunks saved."); reload();
    }) }, "Save trunks")) : null);
}

async function rtProviderBalance(el, p, reload) {
  const list = h("div");
  const load = async () => { list.replaceChildren(rtEntriesTable((await GET(`providers/${p.id}/entries`)).rows, true)); };
  el.replaceChildren(h("div", { class: "note" }, `Balance with this provider: ${fmtMoney(p.balance, 4)}. Accounting only — it never stops calls.`),
    can("carriers", "edit") ? h("div", { class: "toolbar end" }, h("button", { class: "btn primary", type: "button", onclick: () => rtRefill(p, null, () => { load(); reload(); }) }, "Record a payment or correction")) : null,
    list);
  await load();
}

/* compact: the narrow provider sheet shows Date, Type, Amount and Balance after (with the reference under the type). */
function rtEntriesTable(rows, compact) {
  if (compact) return table([
    { label: "Date", render: (e) => rtTime(e.at) },
    { label: "Entry", cls: "wrap", render: (e) => h("span", { class: "rt-entry" }, rtBadge(e.type === "call" ? "Call" : e.type === "credit" ? "Credit" : "Adjust", e.type === "credit" ? "ok" : e.type === "adjust" ? "warn" : ""),
      h("small", { class: "mono" }, e.type === "call" ? `${e.dst} · ${e.prefix}` : e.reference)) },
    { label: "Amount", num: true, render: (e) => (e.type === "call" ? h("span", { class: "bad" }, `-${rtR5(e.cost)}`) : rtR5(e.amount)) },
    { label: "Balance after", num: true, render: (e) => (e.balance_after ? fmtMoney(e.balance_after, 4) : rtDash()) },
  ], rows, { emptyTitle: "No entries yet", emptyText: "Payments, corrections and this month's call costs appear here." });
  return table([
    { label: "Date", render: (e) => rtTime(e.at) },
    { label: "Type", render: (e) => rtBadge(e.type === "call" ? "Call" : e.type === "credit" ? "Credit" : "Adjust", e.type === "credit" ? "ok" : e.type === "adjust" ? "warn" : "") },
    { label: "CDR", render: (e) => (e.type === "call" && e.uniqueid ? h("a", { class: "mono small", href: `#/cdrs?q=${encodeURIComponent(e.uniqueid)}` }, "open") : rtDash()) },
    { label: "Reference / UniqueID", render: (e) => (e.type === "call" ? h("span", { class: "mono small" }, e.uniqueid) : h("b", {}, e.reference)) },
    { label: "Trunk", render: (e) => e.trunk || rtDash() },
    { label: "Rate", num: true, render: (e) => (e.type === "call" ? rtR5(e.buy_rate) : rtDash()) },
    { label: "Secs", num: true, render: (e) => (e.type === "call" ? e.billsec : rtDash()) },
    { label: "Amount", num: true, render: (e) => (e.type === "call" ? h("span", { class: "bad" }, `-${rtR5(e.cost)}`) : rtR5(e.amount)) },
    { label: "Balance after", num: true, render: (e) => (e.balance_after ? fmtMoney(e.balance_after, 4) : rtDash()) },
    { label: "Reason / description", render: (e) => (e.type === "call" ? `${e.dst} · prefix ${e.prefix}` : [e.reason, e.note, e.created_by ? `by ${e.created_by}` : ""].filter(Boolean).join(" · ") || rtDash()) },
  ], rows, { emptyTitle: "No entries yet", emptyText: "Payments, corrections and this month's call costs appear here." });
}

/* Balance: a credit (money paid to the provider) or an adjustment (a correction with a reason). kind null = choose. */
function rtRefill(p, kind, after) {
  const fields = (k) => [
    { type: "heading", label: k === "adjust" ? "Correction" : "Payment" },
    { name: "amount", label: k === "credit" ? "Amount paid to the provider" : "Adjustment (negative to reduce)", type: "money", required: true, placeholder: "0.000000" },
    { name: "reference", label: "Reference", required: true, placeholder: "WIRE-7781", help: "The wire or invoice this corresponds to." },
    { name: "reason", label: "Reason", required: k === "adjust", placeholder: k === "adjust" ? "Carrier credit note CN-1201" : "Prepayment", help: k === "adjust" ? "The only record of why the figure moved." : null },
    { name: "note", label: "Note (optional)", placeholder: "Prepayment", help: "Shown on the provider's statement." },
  ];
  let k = kind || "credit";
  const slot = h("div");
  let f;
  const paint = () => { f = form(fields(k)); slot.replaceChildren(f.el); };
  const pick = kind ? null : h("div", { class: "kchips", role: "group", "aria-label": "Entry type" }, [["credit", "Credit — money paid"], ["adjust", "Adjust — a correction"]].map(([v, l]) =>
    h("button", { type: "button", class: "kchip", "aria-pressed": String(v === k), onclick: (e) => { k = v; e.currentTarget.parentNode.querySelectorAll(".kchip").forEach((b) => b.setAttribute("aria-pressed", String(b === e.currentTarget))); paint(); } }, l)));
  paint();
  const close = drawer(`Balance — ${p.name}`, h("div", {}, pick, slot), [
    h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      const r = await run(() => api("POST", `providers/${p.id}/refill`, { kind: k, ...f.read() }), k === "credit" ? "Credit recorded." : "Adjustment recorded.");
      p.balance = r.balance; close(); after?.();
    }) }, "Record")], { sub: `Current balance ${fmtMoney(p.balance, 4)}. Accounting only: the switch keeps routing whatever this shows.` });
}

// ------------------------------------------------------------------ Provider Rates (buy prices per trunk = the trunk's cost deck)
async function pageProviderRates(root) {
  const editable = can("carriers", "edit");
  const pv = await GET("providers-view");
  const kp = h("div");
  rtHead({
    sub: "What each provider charges you, by prefix. A trunk names its provider; the buy prices the trunk owns are its cost deck, read by cheapest-first routing and the margin columns.",
    badges: [["Carrier cost — admin only", "warn"], ["Cost deck is per trunk", "info"]],
    right: [editable ? h("a", { class: "btn", href: "#/import-rates?method=provider_rates" }, icon("l-upload"), "Import provider rates") : null,
      editable ? h("button", { class: "btn primary", type: "button", onclick: () => editBuy(null) }, icon("plus"), "Add price") : null],
  });
  let decks = null;
  const buyGrid = rtGrid({
    search: "Search prefix or destination", select: editable,
    fetch: (st) => GET("provider-rates-view?" + rtQs({ limit: st.size, offset: st.offset, q: st.q, provider_id: st.f.provider_id, carrier_id: st.f.carrier_id })),
    onData: (res) => paintKpis(res.stats),
    filters: [
      { name: "provider_id", label: "Provider", any: "All providers", value: hashParam("provider") || "", options: [["none", "No provider"], ...pv.rows.map((p) => [p.id, p.name])] },
      { name: "carrier_id", label: "Trunk", any: "All trunks", value: hashParam("trunk") || "", options: pv.trunks.map((t) => [t.id, t.name]) }],
    columns: () => [
      { label: "Provider", render: (r) => r.provider || rtBadge("Unassigned", "warn") },
      { label: "Trunk", render: (r) => h("span", {}, r.trunk, r.trunk_status !== "active" ? h("small", { class: "muted" }, " (disabled)") : null) },
      { label: "Prefix", render: (r) => h("b", { class: "mono" }, r.prefix) },
      { label: "Destination", render: (r) => r.description || rtDash() },
      { label: "Buy rate", num: true, render: (r) => rtR5(r.rate) },
      { label: "Cur", render: () => h("span", { class: "mono muted" }, rtCur()) },
      { label: "Initial block", num: true, render: (r) => rtSec(r.min_seconds) },
      { label: "Increment", num: true, render: (r) => rtSec(r.increment) },
    ],
    columnsKey: () => "rt-provider-rates",
    exportName: "provider-rates",
    exportAll: async (st) => (await GET("provider-rates-view?" + rtQs({ limit: 5000, offset: 0, q: st.q, provider_id: st.f.provider_id, carrier_id: st.f.carrier_id }))).rows,
    actions: (st, load) => (editable ? [{ label: "Edit", icon: "l-edit", run: (r) => editBuy(r, load) }] : null), inlineMax: 1,
    rowMenu: (st, load) => (editable ? (r) => [{ label: "Delete", destructive: true, onSelect: () => delBuy(r, load) }] : null),
    onRow: (st, load) => (editable ? (r) => editBuy(r, load) : null),
    bulk: (sel, st, load) => [{ label: "Delete selected", destructive: true, onClick: busy(async () => {
      if (!await confirmBox(`Delete ${fmtInt(sel.size)} buy prices?`, "Cheapest-first routing and margins stop using them at once.", "Delete prices", true, { impact: ["This cannot be undone. Re-import the provider's sheet to restore them."], phrase: "DELETE" })) return;
      for (const id of [...sel]) await run(() => api("DELETE", `carrier-rates/${id}`));
      toast("Deleted."); load();
    }) }],
    empty: () => ["No provider rates", "Add a price, or import the provider's rate sheet under Import Provider Rates."],
  });
  const deckGrid = rtGrid({
    noPager: true,
    fetch: async (st) => {
      decks = decks || await GET("provider-decks");
      const keys = rtKeys(st.chip), is = { with: (d) => d.rates > 0, none: (d) => d.rates === 0, unassigned: (d) => !d.provider_id };
      const rows = decks.rows.filter((d) => !keys.length || keys.some((k) => is[k](d)));
      return { rows, total: rows.length, stats: decks.stats };
    },
    chipsMulti: true, chipsAll: () => (decks ? decks.stats.trunks : null),
    chips: () => { const s = decks ? decks.stats : {}; return [{ key: "with", label: "Cost deck live", count: s.with_deck || 0 }, { key: "none", label: "No cost deck", count: s.no_deck || 0 }, { key: "unassigned", label: "No provider", count: s.unassigned || 0 }]; },
    columns: () => [
      { label: "Provider", render: (d) => (d.provider_name ? h("span", {}, d.provider_name, d.provider_status !== "active" ? rtBadge("provider disabled", "warn") : null) : rtBadge("Unassigned", "warn")) },
      { label: "Trunk", key: "name" },
      { label: "Status", render: (d) => statusBadge(d.status) },
      { label: "Cost deck", render: (d) => (d.rates ? rtBadge(`${fmtInt(d.rates)} buy prices`, "ok") : rtBadge("no cost deck", "warn")) },
      { label: "Lowest", num: true, render: (d) => (d.rates ? rtR5(d.min_rate) : rtDash()) },
      { label: "Highest", num: true, render: (d) => (d.rates ? rtR5(d.max_rate) : rtDash()) },
      { label: "Last import", render: (d) => (d.last_import ? h("span", { title: d.last_file || null }, fmtTime(d.last_import)) : rtDash()) },
    ],
    actions: () => [{ label: "Prices", icon: "l-list", run: (d) => { buyGrid.st.f.carrier_id = String(d.id); buyGrid.st.f.provider_id = ""; t.show("buy"); buyGrid.st.offset = 0; buyGrid.load(); } },
      editable ? { label: "Import", icon: "l-upload", run: (d) => { location.hash = `#/import-rates?method=provider_rates&trunk=${d.id}`; } } : null].filter(Boolean),
    empty: () => ["No trunks yet", "Add trunks under Routes → Trunks, assign them to a provider, then import each one's rate sheet."],
  });
  function paintKpis(s) {
    const d = decks ? decks.stats : null;
    kp.replaceChildren(rtTiles([
      ["Buy rates", fmtInt(s.rates), { sub: "prices in the current filter" }],
      ["Trunks priced", fmtInt(s.trunks), { sub: "own a cost deck" }],
      d ? ["No cost deck", fmtInt(d.no_deck), { sub: "trunks with no buy price", tone: d.no_deck ? "warn" : "" }] : null,
      ["Lowest", rtR5(s.min), { unit: rtCur() }], ["Highest", rtR5(s.max), { unit: rtCur() }]]));
  }
  const t = tabs([{ key: "buy", label: "Buy prices", el: buyGrid.el }, { key: "decks", label: "Cost decks by trunk", load: async (el) => { el.replaceChildren(deckGrid.el); await deckGrid.load(); } }], hashParam("tab"));
  root.replaceChildren(kp, t.el);
  decks = await GET("provider-decks").catch(() => null);
  await buyGrid.load();
  function editBuy(r, load = () => buyGrid.load()) {
    const f = form([
      { type: "heading", label: "Cost deck" },
      { name: "carrier_id", label: "Trunk", type: "select", search: true, int: true, options: opts(pv.trunks), required: true, readonly: !!r, help: "The price belongs to this trunk's cost deck." },
      { name: "prefix", label: "Prefix", required: true, placeholder: "44", help: "Digits only. The longest matching prefix wins." },
      { name: "description", label: "Destination", placeholder: "United Kingdom" },
      { type: "heading", label: "Carrier billing terms (BUY)" },
      { name: "rate", label: "Buy rate per minute", type: "money", required: true, placeholder: "0.012000", help: "What the carrier charges you. Never shown to customers." },
      { name: "min_seconds", label: "Initial block (seconds)", type: "number", default: 0, help: "The carrier's first charge covers this many seconds." },
      { name: "increment", label: "Billing increment (seconds)", type: "number", default: 60, help: "After the initial block the carrier bills in steps of this many seconds." },
    ], r || { carrier_id: Number(rtFirst(buyGrid.st.f.carrier_id)) || (pv.trunks[0] || {}).id, increment: 60, min_seconds: 0 });
    let close;
    close = drawer(r ? `${r.trunk} · ${r.prefix}` : "Add buy price", f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      if (r) await run(() => api("PATCH", `carrier-rates/${r.id}`, f.read()), "Saved.");
      else await run(() => api("POST", "carrier-rates", f.read()), "Price added.");
      close(); decks = null; load();
    }) }, r ? "Save" : "Add price")], { sub: "Applies to the next call's routing and margin." });
  }
  async function delBuy(r, load) {
    if (!await confirmBox("Delete this buy price?", "Cheapest-first routing and margins stop using it at once.", "Delete price", true, { impact: [`${r.trunk} no longer has a price for ${r.prefix}.`] })) return;
    await run(() => api("DELETE", `carrier-rates/${r.id}`), "Deleted."); decks = null; load();
  }
}

// ------------------------------------------------------------------ Provider Refill
async function pageProviderRefill(root) {
  const kp = h("div"), body = h("div");
  const editable = can("carriers", "edit");
  rtHead({ sub: "What each carrier has been used for, what has been paid them, and where you record a payment or a correction. Accounting only — a provider figure never blocks a call or changes routing.",
    badges: [["Accounting only", "info"], ["Negative is normal", ""]] });
  root.replaceChildren(kp, body);
  async function load() {
    const v = await GET("providers-view");
    const usage = v.rows.reduce((a, p) => a + Number(p.usage), 0);
    const remaining = v.rows.reduce((a, p) => a + Number(p.remaining), 0);
    kp.replaceChildren(rtTiles([["Providers", fmtInt(v.rows.length), { sub: `${fmtInt(v.stats.active)} active` }], ["Total balance", fmtMoney(v.total_balance), { sub: "paid minus corrections" }],
      ["Usage this month", fmtMoney(usage, 4), { sub: "carrier cost from CDRs" }], ["Remaining", fmtMoney(remaining), { sub: "balance minus this month's usage", tone: remaining < 0 ? "crit" : "" }]]));
    body.replaceChildren(rtCard("Carriers", table([
      { label: "Provider", key: "name" },
      { label: "Balance", num: true, render: (p) => h("span", { class: Number(p.balance) < 0 ? "bad" : "" }, fmtMoney(p.balance, 4)) },
      { label: "Current usage", num: true, render: (p) => fmtMoney(p.usage, 4) },
      { label: "Calls", num: true, render: (p) => fmtInt(p.calls) },
      { label: "Remaining", num: true, render: (p) => h("span", { class: Number(p.remaining) < 0 ? "bad" : "" }, fmtMoney(p.remaining, 4)) },
      { label: "Entries", num: true, render: (p) => fmtInt(p.entries) },
      { label: "Services", num: true, render: (p) => fmtInt(p.trunks) },
      { label: "Cost resolvable", render: (p) => (!p.trunks ? rtBadge("No trunks", "warn") : p.rated_trunks ? rtBadge(p.rated_trunks < p.trunks ? `${p.rated_trunks} of ${p.trunks} trunks priced` : "Buy prices live", p.rated_trunks < p.trunks ? "warn" : "ok")
        : h("span", { title: "None of its trunks has a buy price, so call cost cannot be worked out." }, rtBadge("No buy prices", "warn"))) },
    ], v.rows, { onRow: (p) => statement(p),
      actions: [{ label: "Statement", icon: "l-list", run: (p) => statement(p) }, editable ? { label: "Record", icon: "plus", tone: "brand", run: (p) => rtRefill(p, null, load) } : null].filter(Boolean),
      emptyTitle: "No providers", emptyText: "Nothing to show. Add providers under Routes → Providers." }), rtCount(v.rows.length, "carriers")));
  }
  async function statement(p) {
    const list = h("div"), kpis = h("div");
    const f = editable ? form([
      { name: "kind", label: "Type", type: "select", options: [["credit", "Credit — money paid"], ["adjust", "Adjust — a correction"]] },
      { name: "amount", label: "Amount", type: "money", required: true, placeholder: "0.000000" },
      { name: "reference", label: "Reference", required: true, placeholder: "WIRE-7781" },
      { name: "reason", label: "Reason (required for a correction)", placeholder: "Prepayment" },
    ]) : null;
    const loadOne = async () => {
      const r = await GET(`providers/${p.id}/entries`);
      const recorded = Number(r.usage_shown || 0), cdr = Number(p.usage || 0), diff = cdr - recorded;
      kpis.replaceChildren(rtTiles([["Current usage", fmtMoney(p.usage, 4), { sub: `${fmtInt(p.calls)} calls this month` }], ["Call cost recorded", fmtMoney(r.usage_shown, 4), { sub: `${fmtInt(r.calls_shown)} calls listed` }],
        ["CDR carrier cost", fmtMoney(cdr, 4), { sub: "this month, from CDRs" }],
        ["Reconciliation", Math.abs(diff) < 0.000001 ? "Matches" : fmtMoney(diff, 4), { sub: Math.abs(diff) < 0.000001 ? "statement equals CDR cost" : "CDR cost not on the statement", tone: Math.abs(diff) < 0.000001 ? "ok" : "warn" }]]));
      list.replaceChildren(rtEntriesTable(r.rows));
    };
    drawer(`Statement — ${p.name}`, h("div", {}, kpis,
      f ? rtCard("Record a payment or correction", h("div", { class: "card-body rt-inline-form" }, f.el, h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
        const v = f.read();
        if (v.kind === "adjust" && !v.reason) { f.fieldError("reason", "A correction needs a reason."); return; }
        const r = await run(() => api("POST", `providers/${p.id}/refill`, v), v.kind === "credit" ? "Credit recorded." : "Adjustment recorded.");
        p.balance = r.balance; f.inputs.amount.value = ""; f.inputs.reference.value = ""; f.inputs.reason.value = ""; loadOne(); load();
      }) }, "Record"))) : null,
      h("div", { class: "gap" }), list), [], { wide: true, sub: `Balance ${fmtMoney(p.balance, 4)} · accounting only`, onClose: () => load() });
    await loadOne();
  }
  await load();
}

/* ------------------------------------------------------------------ plan page tabs (migration 150)
   The plan drawer: Overview (with "Test a call"), Security, Billing, Jurisdiction, Prefix routing,
   Caller ID routing, STIR/SHAKEN and Customers. Every tab saves on its own; nothing waits for "Save details". */
const PLAN_STATES = ("AL Alabama|AK Alaska|AZ Arizona|AR Arkansas|CA California|CO Colorado|CT Connecticut|DE Delaware|DC District of Columbia|FL Florida|GA Georgia|HI Hawaii|ID Idaho|IL Illinois|IN Indiana|IA Iowa|KS Kansas|KY Kentucky|LA Louisiana|ME Maine|MD Maryland|MA Massachusetts|MI Michigan|MN Minnesota|MS Mississippi|MO Missouri|MT Montana|NE Nebraska|NV Nevada|NH New Hampshire|NJ New Jersey|NM New Mexico|NY New York|NC North Carolina|ND North Dakota|OH Ohio|OK Oklahoma|OR Oregon|PA Pennsylvania|RI Rhode Island|SC South Carolina|SD South Dakota|TN Tennessee|TX Texas|UT Utah|VT Vermont|VA Virginia|WA Washington|WV West Virginia|WI Wisconsin|WY Wyoming|PR Puerto Rico|VI US Virgin Islands|GU Guam|"
  + "AB Alberta|BC British Columbia|MB Manitoba|NB New Brunswick|NL Newfoundland and Labrador|NS Nova Scotia|NT Northwest Territories|NU Nunavut|ON Ontario|PE Prince Edward Island|QC Quebec|SK Saskatchewan|YT Yukon")
  .split("|").map((s) => [s.slice(0, 2), s.slice(3)]);
const planStateName = (c) => (PLAN_STATES.find(([k]) => k === c) || [c, c])[1];

const planRow = (label, help, ...right) => h("div", { class: "srow" }, h("div", { class: "srow-l" }, h("b", {}, label), help ? h("p", {}, help) : null),
  h("div", { class: "srow-r" }, ...right.flat().filter(Boolean)));
const planSelect = (label, choices, value, onChange, disabled) => {
  const s = h("select", { "aria-label": label, disabled: !!disabled, onchange: (e) => onChange(e.target.value, e.target) },
    choices.map(([v, t]) => h("option", { value: v }, t)));
  s.value = value ?? "";
  return s;
};
const planSaveRow = async (planId, vals, msg) => run(() => api("PATCH", `rate-plans/${planId}`, vals), msg || "Saved.");

async function planOverviewTab(el, plan) {
  const o = await GET(`rate-plans/${plan.id}/overview`);
  const p = await GET(`rate-plans/${plan.id}`);
  const lk = state.lk || {};
  const rules = Number(o.cid_routes) + Number(o.prefix_routes);
  const dst = h("input", { type: "text", class: "mono", placeholder: "Number to call, e.g. 14155550100", "aria-label": "Number to call", style: "flex:2 1 220px;min-width:0;width:auto" });
  const cli = h("input", { type: "text", class: "mono", placeholder: "Caller ID (optional)", "aria-label": "Caller ID", style: "flex:1 1 160px;min-width:0;width:auto" });
  const out = h("div");
  const check = busy(async () => {
    const r = await run(() => GET(`rate-plans/${plan.id}/route-check?${new URLSearchParams({ dst: dst.value, cli: cli.value })}`));
    const tone = { routes: ["ok", "Routes"], blocked: ["err", "Refused: jurisdiction"], no_price: ["err", "Refused: no price"], no_route: ["err", "Cannot route"] }[r.result] || ["", r.result];
    out.replaceChildren(h("div", { class: "card", style: "padding:12px 14px;margin-top:10px" },
      h("div", { style: "display:flex;gap:10px;align-items:center;flex-wrap:wrap" }, h("span", { class: "badge " + tone[0] }, tone[1]),
        r.route_group ? h("b", {}, "Route group: " + r.route_group.name) : null,
        r.price ? h("span", { class: "muted" }, `${fmtRate(r.price.rate)} per minute`) : null),
      h("ol", { class: "small", style: "margin:8px 0 0 18px;padding:0" }, (r.steps || []).map((s) => h("li", {}, s))),
      r.carriers ? h("p", { class: "small muted", style: "margin:6px 0 0" }, r.carriers.length
        ? "Carriers, in order: " + r.carriers.map((c) => c.name + (c.status === "active" ? "" : ` (${c.status})`)).join(", ")
        : "This route group has no carriers.") : null));
  });
  dst.addEventListener("keydown", (e) => { if (e.key === "Enter") check(); });
  el.replaceChildren(
    h("div", { class: "kgrid kstrip" },
      ktile("Customers", fmtInt(o.customers)),
      ktile("Selling prices", fmtInt(o.prices)),
      ktile("Routing rules", fmtInt(rules), { sub: `${fmtInt(o.cid_routes)} caller ID, ${fmtInt(o.prefix_routes)} prefix` }),
      ktile("Security rules", fmtInt(Number(o.security_rules) + Number(o.security_groups)))),
    h("div", { class: "card srows", style: "margin-top:12px" },
      planRow("Route group", "Where calls go when no routing rule or price sends them elsewhere.",
        p.route_group_id ? h("b", {}, nameIn(lk.route_groups, p.route_group_id)) : h("span", { class: "badge err" }, "None: calls cannot route")),
      planRow("Tech prefix", "Customers dialling this prefix first are priced on this plan.", p.tech_prefix ? mono(p.tech_prefix) : h("span", { class: "muted" }, "None")),
      planRow("Starting credit", "Given once to each new customer created on this plan.", h("span", { class: "mono" }, fmtMoney(p.starting_credit))),
      planRow("Surcharges", "Extra charges added to calls (Billing tab).", o.surcharge ? h("b", {}, o.surcharge) : h("span", { class: "muted" }, "None")),
      planRow("Jurisdiction", "State and province rules for North American numbers.",
        Number(p.geo_enabled) ? h("span", { class: "badge ok" }, `On, ${fmtInt(o.geo_rules)} ${Number(o.geo_rules) === 1 ? "rule" : "rules"}`) : h("span", { class: "badge" }, "Off")),
      planRow("STIR/SHAKEN", "Call signing and signature checks for this plan.",
        h("div", { class: "st-badges" }, p.stir_mode === "off" ? h("span", { class: "badge warn" }, "Not signed")
          : h("span", { class: "badge ok" }, ["Switch setting", p.stir_max && p.stir_max !== "none" ? `at most ${p.stir_max}` : "", { A: "only A signed", B: "only A and B signed" }[p.stir_min] || ""].filter(Boolean).join(", ")),
        Number(p.stir_require_ab) ? h("span", { class: "badge warn" }, "A/B required") : null,
        Number(p.stir_verify) ? h("span", { class: "badge ok" }, "Incoming checked") : null))),
    h("h3", { class: "fsec", style: "margin-top:18px" }, h("span", {}, "Test a call"), h("i")),
    h("p", { class: "muted small" }, "See what a call on this plan would do: jurisdiction, price, routing rule and carriers. Nothing is dialled."),
    h("div", { style: "display:grid;grid-template-columns:minmax(0,2fr) minmax(0,1.4fr) auto;gap:8px;align-items:center" }, dst, cli, h("button", { class: "btn primary small", type: "button", onclick: check }, "Check")),
    out);
}

const PLAN_SEC = [
  ["callerid_block", "Caller ID blocklist", "Refuses calls whose caller ID is on the list.", "cid-blocklist"],
  ["callerid_allow", "Caller ID allowlist", "Only caller IDs on the list may call.", "cid-allowlist"],
  ["calling_block", "Calling number blocklist", "Refuses calls to numbers on the list.", "calling-blocklist"],
  ["npanxx_allow", "NPA-NXX allowlist", "Only North American exchanges on the list may be called.", "npanxx-allowlist"],
  ["npanxx_block", "NPA-NXX blocklist", "Refuses calls to exchanges on the list.", "npanxx-blocklist"],
];
async function planSecurityTab(el, plan) {
  const ed = can("security", "edit");
  const actions = [["reject", "Refuse"], ["random_tollfree", "Random toll-free ID"], ["random_local", "Random local ID"], ["random_mixed", "Random caller ID"]];
  const label = (a) => (actions.find(([k]) => k === a) || [a, a])[1];
  const rows = await Promise.all(PLAN_SEC.map(async ([kind, name, help, page]) => {
    const [pol, groups] = await Promise.all([GET(`security/policy/${kind}`), GET(`security/groups/${kind}?limit=200`).catch(() => ({ rows: [] }))]);
    const ov = (pol.overrides || []).find((x) => x.scope === "plan" && Number(x.scope_id) === Number(plan.id)) || {};
    const glob = pol.global || {};
    const linked = [];
    for (const g of (groups.rows || []).filter((g) => Number(g.plans) > 0)) {
      const d = await GET(`security/groups/${kind}/${g.id}`).catch(() => null);
      if (d && (d.plan_ids || []).map(Number).includes(Number(plan.id))) linked.push(d);
    }
    let on = ov.on === true ? "1" : ov.on === false ? "0" : "", act = ov.action || "";
    const save = busy(async () => {
      if (on === "" && act === "") await run(() => api("DELETE", `security/policy/${kind}/plan/${plan.id}`), "Saved.");
      else await run(() => api("PUT", `security/policy/${kind}`, { scope: "plan", scope_id: plan.id, on: on === "" ? null : on === "1", action: act || null }), "Saved.");
    });
    const onSel = planSelect(name + " switch", [["", `Default: ${glob.on ? "on" : "off"}`], ["1", "On"], ["0", "Off"]], on, (v) => { on = v; save(); }, !ed);
    const actSel = planSelect(name + " action", [["", `Default: ${label(glob.action || "reject").toLowerCase()}`], ...actions], act, (v) => { act = v; save(); }, !ed);
    onSel.style.width = "112px"; actSel.style.width = "158px";
    const groupsBtn = ed && (groups.rows || []).length ? h("button", { class: "btn xs", type: "button", onclick: () => planGroupPicker(kind, name, plan, groups.rows, linked, () => planSecurityTab(el, plan)) }, "Groups") : null;
    const r = planRow(name, [help, " ", linked.length ? `Groups for this plan: ${linked.map((g) => g.group_name).join(", ")}.` : "Uses the entries in no group."],
      onSel, actSel, groupsBtn, h("a", { class: "btn xs", href: "#/" + page }, "List"));
    r.lastChild.style.cssText = "flex-wrap:wrap;justify-content:flex-end;gap:6px;max-width:62%";
    return r;
  }));
  // random caller-ID pool for this plan
  const pools = await GET("security/pools?limit=200").catch(() => ({ rows: [] }));
  let cur = "";
  for (const p of pools.rows || []) {
    const d = await GET(`security/pools/${p.id}`).catch(() => null);
    if (d && (d.plan_ids || []).map(Number).includes(Number(plan.id))) { cur = String(p.id); break; }
  }
  const poolSel = planSelect("Caller ID pool", [["", "None"], ...(pools.rows || []).map((p) => [String(p.id), p.pool_name])], cur, busy(async (v) => {
    const set = async (id, add) => {
      const d = await GET(`security/pools/${id}`);
      const ids = new Set((d.plan_ids || []).map(Number));
      if (add) ids.add(Number(plan.id)); else ids.delete(Number(plan.id));
      await api("PATCH", `security/pools/${id}`, { plan_ids: [...ids] });
    };
    await run(async () => { if (cur) await set(cur, false); if (v) await set(v, true); }, "Saved.");
    cur = v;
  }), !ed);
  el.replaceChildren(
    h("p", { class: "muted intro" }, "Security lists for this plan's calls. A customer's own setting wins over the plan; the plan wins over the switch setting. Refused calls are never charged."),
    h("div", { class: "card srows" }, rows,
      planRow("Random caller ID", "Calls on this plan go out with a number from this pool.", poolSel, h("a", { class: "btn xs", href: "#/cid-pools" }, "Pools"))));
}
function planGroupPicker(kind, name, plan, groups, linked, done) {
  const want = new Set(linked.map((g) => Number(g.id)));
  const list = h("div", { class: "srows card" }, groups.map((g) => {
    const box = h("input", { type: "checkbox", checked: want.has(Number(g.id)), onchange: (e) => { if (e.target.checked) want.add(Number(g.id)); else want.delete(Number(g.id)); } });
    return h("label", { class: "srow", style: "cursor:pointer" }, box, h("div", { class: "srow-l" }, h("b", {}, g.group_name), h("p", {}, `${fmtInt(g.members)} entries${Number(g.status) === 1 ? "" : ", inactive"}`)));
  }));
  const close = drawer(`${name}: groups for ${plan.name}`, h("div", {}, h("p", { class: "muted" }, "Ticked groups' entries apply to this plan's calls instead of the entries in no group. A customer's own groups win."), list),
    [h("button", { class: "btn primary", onclick: busy(async () => {
      const had = new Set(linked.map((g) => Number(g.id)));
      for (const g of groups) {
        const id = Number(g.id);
        if (had.has(id) === want.has(id)) continue;
        const d = await GET(`security/groups/${kind}/${id}`);
        const ids = new Set((d.plan_ids || []).map(Number));
        if (want.has(id)) ids.add(Number(plan.id)); else ids.delete(Number(plan.id));
        await run(() => api("PATCH", `security/groups/${kind}/${id}`, { plan_ids: [...ids] }));
      }
      toast("Saved."); close(); done();
    }) }, "Save")]);
}

async function planBillingTab(el, plan, go) {
  const ed = can("plans", "edit");
  const [p, annexes, cidGroups] = await Promise.all([GET(`rate-plans/${plan.id}`), GET("surcharges-view").catch(() => null), GET("rate-cid-groups?limit=500").catch(() => ({ rows: [] }))]);
  const annexList = (annexes && (annexes.annexes || annexes.rows)) || [];
  const annexSel = planSelect("Surcharge profile", [["", "None"], ...annexList.map((a) => [String(a.id), a.name])], p.surcharge_annex_id ? String(p.surcharge_annex_id) : "",
    busy(async (v) => { await run(() => api("POST", "surcharge-bindings", { plan_id: plan.id, annex_id: v ? Number(v) : null }), "Saved."); }), !ed);
  const cid = h("div");
  el.replaceChildren(
    h("div", { class: "card srows" },
      planRow("Surcharge profile", "Extra per-call charges on top of the price, such as payphone or toll-free origination fees.", annexSel, h("a", { class: "btn xs", href: "#/surcharges" }, "Surcharges")),
      planRow("Selling prices", "Per-prefix prices, billing increments and per-price route groups.", go ? h("button", { class: "btn xs", type: "button", onclick: () => go("rates") }, "Open") : null),
      planRow("NPA-NXX and jurisdiction prices", "US prices by exchange and interstate / intrastate rates.", h("a", { class: "btn xs", href: "#/prefix-rates" }, "Prefix Rates"))),
    h("h3", { class: "fsec", style: "margin-top:18px" }, h("span", {}, "Prices by caller ID"), h("i")),
    cid);
  await subList(cid, {
    path: "cid-rates", screen: "plans", filter: { plan_id: plan.id }, noun: "prices", newLabel: "Add caller-ID price", search: "Search prefix",
    intro: "A different price when the caller ID belongs to a caller-ID group (for example toll-free callers). It wins over the prefix price when its prefix is at least as long.",
    columns: [{ label: "Caller-ID group", render: (r) => nameIn((cidGroups.rows || []).map((g) => ({ id: g.id, name: g.name })), r.group_id) },
      { label: "Prefix", render: (r) => h("b", { class: "mono" }, r.prefix) }, { label: "Destination", key: "description" },
      { label: "Per minute", num: true, render: (r) => fmtRate(r.rate) }, { label: "Billing", num: true, render: (r) => `${r.min_seconds}/${r.increment}` },
      { label: "Status", render: (r) => (r.status === "active" ? "" : statusBadge(r.status)) }],
    fields: [{ name: "group_id", label: "Caller-ID group", type: "select", int: true, required: true, options: (cidGroups.rows || []).map((g) => [g.id, g.name]) },
      { name: "prefix", label: "Destination prefix", required: true }, { name: "description", label: "Destination" },
      { name: "rate", label: "Per minute", type: "money", required: true }, { name: "connect_fee", label: "Connect fee", type: "money" },
      { name: "increment", label: "Billing increment (seconds)", type: "number" }, { name: "min_seconds", label: "Minimum seconds", type: "number" },
      { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["disabled", "Disabled"]] }],
    defaults: { increment: 60, min_seconds: 0, status: "active" },
    emptyTitle: "No caller-ID prices.", emptyText: (cidGroups.rows || []).length ? "Calls are priced by the dialled prefix only." : "Make a caller-ID group under Prefix Rates first.",
  });
}

async function planJurisdictionTab(el, plan) {
  const ed = can("plans", "edit");
  const [p, o] = await Promise.all([GET(`rate-plans/${plan.id}`), GET(`rate-plans/${plan.id}/overview`)]);
  const known = new Map(PLAN_STATES);
  for (const s of o.lerg_states || []) if (!known.has(s.state)) known.set(s.state, s.state);
  const stateOpts = [...known.entries()].map(([k, n]) => [k, `${k} ${n}`]);
  const rules = h("div");
  el.replaceChildren(
    h("p", { class: "muted intro" }, "Allow or block North American numbers by the state or province of the called exchange, as the LERG gives it. To block other countries, use Security → Calling number blocklist."),
    Number(o.lerg_exchanges) ? null : h("div", { class: "banner warn" }, "No LERG is loaded, so every US and Canada number counts as unknown. ", h("a", { href: "#/import-lerg" }, "Import the LERG")),
    h("div", { class: "card srows" },
      planRow("Jurisdiction rules", "When off, calls are not checked by state.", planSelect("Jurisdiction rules", [["0", "Off"], ["1", "On"]], String(Number(p.geo_enabled) ? 1 : 0),
        busy(async (v) => { await planSaveRow(plan.id, { geo_enabled: v === "1" }); }), !ed)),
      planRow("States with no rule", null, planSelect("Default action", [["allow", "Allow"], ["block", "Block"]], p.geo_default,
        busy(async (v) => { await planSaveRow(plan.id, { geo_default: v }); }), !ed)),
      planRow("Exchange not in the LERG", "A US or Canada number whose state cannot be found.", planSelect("Unknown action", [["allow", "Allow"], ["block", "Block"]], p.geo_unknown,
        busy(async (v) => { await planSaveRow(plan.id, { geo_unknown: v }); }), !ed))),
    h("h3", { class: "fsec", style: "margin-top:18px" }, h("span", {}, "State rules"), h("i")),
    rules);
  await subList(rules, {
    path: "plan-geo-rules", screen: "plans", filter: { plan_id: plan.id }, noun: "rules", newLabel: "Add state rule", search: "Search state",
    columns: [{ label: "State", render: (r) => [h("b", { class: "mono" }, r.state), " ", h("span", { class: "muted" }, planStateName(r.state))] },
      { label: "Action", render: (r) => h("span", { class: "badge " + (r.action === "block" ? "err" : "ok") }, r.action === "block" ? "Block" : "Allow") },
      { label: "Note", key: "note" }],
    fields: [{ name: "state", label: "State or province", type: "select", required: true, options: stateOpts },
      { name: "action", label: "Action", type: "select", required: true, options: [["block", "Block"], ["allow", "Allow"]] },
      { name: "note", label: "Note" }],
    defaults: { action: "block" },
    emptyTitle: "No state rules.", emptyText: "Every state follows the action for states with no rule.",
  });
}

function planRoutesTab(el, plan, matchOn) {
  const cid = matchOn === "callerid";
  return subList(el, {
    path: "plan-routes", screen: "plans", filter: { plan_id: plan.id, match_on: matchOn }, noun: "rules",
    newLabel: cid ? "Add caller ID route" : "Add prefix route", search: "Search prefix or note",
    intro: cid
      ? "Send calls to a route group by the caller ID they go out with (after any random caller-ID pool). Checked first on every call; the longest prefix wins. A 10-digit North American caller ID is matched with its leading 1."
      : "Send calls to a route group by the dialled number, whatever the price says. Checked after caller ID routes; the longest prefix wins. With no rule, the price's own route group is used, then the plan's.",
    columns: [{ label: cid ? "Caller ID prefix" : "Dialled prefix", render: (r) => h("b", { class: "mono" }, r.prefix) },
      { label: "Route group", render: (r) => nameIn(state.lk.route_groups, r.route_group_id) },
      { label: "Note", key: "description" },
      { label: "Status", render: (r) => (r.status === "active" ? statusBadge("active", "Active") : statusBadge(r.status)) }],
    fields: [{ name: "prefix", label: cid ? "Caller ID starts with" : "Dialled number starts with", required: true, placeholder: cid ? "1800" : "1876" },
      { name: "route_group_id", label: "Route group", type: "select", int: true, required: true, options: opts(state.lk.route_groups) },
      { name: "description", label: "Note" },
      { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["disabled", "Disabled"]] }],
    defaults: { status: "active" },
    emptyTitle: cid ? "No caller ID routes." : "No prefix routes.",
    emptyText: "Calls use the price's route group, else the plan's.",
  });
}

const PLAN_STIR_MIN = { A: ["A — Full", "Only calls at level A are signed."], B: ["B — Partial", "Calls at level A or B are signed. C calls are not signed."],
  C: ["C — Gateway", "All calls are signed: A, B or C."] };
async function planStirTab(el, plan, focus) {
  const ed = can("plans", "edit");
  const [p, d] = await Promise.all([GET(`rate-plans/${plan.id}`), GET(`rate-plans/${plan.id}/stir`)]);
  const sg = d.signing || {}, vf = d.verification || {};
  const signs = p.stir_mode !== "off", needAB = !!Number(p.stir_require_ab), checks = !!Number(p.stir_verify), min = p.stir_min || "C";
  // save, then draw the tab again, also after a refusal. When it cannot be read again it is emptied: a control never shows what was not saved.
  const redraw = (key) => planStirTab(el, plan, key).catch((e) => el.replaceChildren(stateFailed(e, busy(() => redraw(key)))));
  const save = (key, vals, msg) => busy(async () => {
    try { await planSaveRow(plan.id, vals, msg); el.closest(".scrim")?.sheetError?.(""); } finally { if (el.isConnected) await redraw(key); }
  });
  const pick = (key, field, val) => (v) => save(key, { [field]: val ? val(v) : v })();
  const btn = (key, on, onText, offText, act) => ed ? h("button", { class: "btn small" + (on ? "" : " primary"), type: "button", "data-k": key, onclick: act }, on ? offText : onText) : null;
  const sel = (key, ...a) => { const s = planSelect(...a, !ed); s.dataset.k = key; return s; };
  const link = (path, t) => can("stir") ? h("a", { href: "#/" + path }, t) : h("b", {}, t);
  const bdg = (tone, t) => h("span", { class: "badge " + tone }, t);

  const signing = stirCard("Outbound signing", [
    h("div", { class: "st-badges" }, bdg(signs ? "ok" : "", signs ? "Enabled" : "Disabled"), bdg(sg.available ? "ok" : "warn", sg.available ? "SIGNING AVAILABLE" : "SIGNING NOT AVAILABLE")),
    sg.available ? null : h("div", { class: "note warn" }, "No call can be signed at the moment:", h("ul", { class: "st-why" }, (sg.blockers || []).map((b) => h("li", {}, b))), link("stir", "STIR/SHAKEN overview")),
    h("p", {}, signs ? "Calls on this plan are signed by the switch. Select the attestation level:" : "Calls on this plan go out without a signature. When signing is enabled, this level applies:"),
    h("div", { class: "kchips", role: "group", "aria-label": "Attestation level" }, Object.entries(PLAN_STIR_MIN).map(([k, [t]]) =>
      h("button", { type: "button", class: "kchip", "data-k": "min-" + k, "aria-pressed": String(k === min), disabled: !ed, onclick: save("min-" + k, { stir_min: k }) }, t))),
    h("p", { class: "st-foot" }, PLAN_STIR_MIN[min][1]),
    planRow("Highest attestation", "A call never carries more than this. A: the customer owns the number. B: the customer is known, the number is not proven. C: gateway.",
      sel("max", "Highest attestation", [["none", "As worked out (A, B or C)"], ["B", "At most B"], ["C", "Always C"]], p.stir_max === "A" ? "none" : p.stir_max, pick("max", "stir_max"))),
  ], { cls: "st-rule", sub: sg.available ? `${fmtInt(sg.trunks_signing)} ${Number(sg.trunks_signing) === 1 ? "trunk signs" : "trunks sign"}` : null,
    right: btn("mode", signs, "Enable signing", "Disable signing", save("mode", { stir_mode: signs ? "off" : "switch" }, signs ? "Signing disabled for this plan." : "Signing enabled for this plan.")) });

  const setAB = save("ab", { stir_require_ab: !needAB }, needAB ? "Requirement disabled." : "Requirement enabled.");
  const requireAB = stirCard("Require A/B attestation", [
    h("div", { class: "st-badges" }, bdg(needAB ? "ok" : "", needAB ? "Enforced" : "Off")),
    h("p", {}, "Calls whose caller ID is not on ", link("stir-tn", "TN / Attestation"), " at level A or B are refused with SIP 403. The number must belong to the customer who calls, or to this switch."),
    h("p", { class: "muted" }, "A caller ID that is not on the list counts as C here. This works also when signing is disabled. Calls between a customer's own lines and forwards of incoming calls are not refused."),
    h("p", { class: "st-foot" }, Number(d.tn_count) ? `${fmtInt(d.tn_count)} ${Number(d.tn_count) === 1 ? "caller ID" : "caller IDs"} at A or B for customers who can use this plan.` : "No caller ID at A or B for customers who can use this plan yet."),
  ], { cls: "st-rule", right: btn("ab", needAB, "Enable requirement", "Disable requirement", async (e) => {
    if (!needAB && !Number(d.tn_count) && !await confirmBox("Refuse every call on this plan?", "TN / Attestation has no caller ID at level A or B for customers who can use this plan, so every call on this plan would be refused. Add the caller IDs first.", "Enable anyway", true)) return;
    await setAB(e);
  }) });

  const inbound = stirCard("Inbound verification", [
    h("div", { class: "st-badges" }, bdg(checks ? "ok" : "", checks ? "On" : "Off")),
    h("p", {}, "Checks the signature of calls that come in to numbers of customers on this plan, before the phone rings. Every result is kept on ", link("stir-verify", "Identity Verification"), "."),
    h("p", { class: "muted" }, "Calls without a signature are always let through, and so are calls whose signature cannot be judged."),
    Number(vf.trusted_cas) ? null : h("div", { class: "note" + (checks ? " warn" : "") }, "No trusted authorities are set, so the switch cannot know who signed a call and no call can pass the check. Add them on ", link("stir-verify", "Identity Verification"), "."),
    planRow("If the check fails", "Record only: the call goes on, and the result is kept.",
      sel("act", "If the check fails", [["none", "Record only"], ["sip403", "Refuse with SIP 403"], ["sip503", "Refuse with SIP 503"]], p.stir_verify_action || "none", pick("act", "stir_verify_action"))),
    h("p", { class: "st-foot" }, vf.checked_24h == null ? "Last 24 hours: — (too many calls to count now)" : `Last 24 hours: ${fmtInt(vf.checked_24h)} checked, ${fmtInt(vf.failed_24h)} failed, ${fmtInt(vf.refused_24h)} refused.`),
  ], { cls: "st-rule", right: btn("verify", checks, "Enable verification", "Disable verification", save("verify", { stir_verify: !checks }, checks ? "Verification disabled." : "Verification enabled.")) });

  el.replaceChildren(
    h("p", { class: "muted intro" }, "How calls on this plan use STIR/SHAKEN. Customers do not see these settings. ", can("stir") ? h("a", { href: "#/stir" }, "Certificate, keys and trunks") : null),
    h("div", { class: "st-two even" }, signing, requireAB), inbound);
  if (focus) el.querySelector(`[data-k="${focus}"]`)?.focus();
}

async function planCustomersTab(el, plan) {
  const res = await GET(`customers?rate_plan_id=${plan.id}&limit=200`);
  el.replaceChildren(table([
    { label: "Customer", render: (r) => h("b", {}, r.name) },
    { label: "Balance", num: true, render: (r) => fmtMoney(r.balance) },
    { label: "Status", render: (r) => statusBadge(r.status) },
  ], res.rows, { card: true, onRow: (r) => { location.hash = `#/customers?id=${r.id}`; },
    emptyTitle: "No customers on this plan.", emptyText: "Pick this plan on a customer's Details tab." }));
}
