/* Any Call Switch panel: Numbers (Overview, Inventory, Providers, Custom pricing, Number KYC). Uses the kit in core.js and app.js. */
"use strict";

const NUM_TYPES = [["local", "Local / DID"], ["tollfree", "Toll-Free"], ["mobile", "Mobile"], ["national", "National"], ["other", "Other"]];
const NUM_STATUS = [["available", "Available"], ["reserved", "Reserved"], ["active", "Active"], ["suspended", "Suspended"], ["blocked", "Blocked"]];
const NUM_TONE = { active: "ok", available: "info", reserved: "warn", suspended: "err", blocked: "err" };
const KYC_TONE = { approved: "ok", submitted: "info", rejected: "err", none: "" };
const KYC_LABEL = { approved: "Approved", submitted: "Submitted", rejected: "Rejected", none: "None" };
const numTypeLabel = (t) => (NUM_TYPES.find((x) => x[0] === t) || [t, t || "—"])[1];
const numStatusLabel = (s) => (NUM_STATUS.find((x) => x[0] === s) || [s, s])[1];
const nmDash = () => h("span", { class: "faint" }, "—");
const nmBadge = (tone, label, title) => h("span", { class: "badge nodot " + (tone || ""), title: title || null }, label);
const nmStatus = (s) => nmBadge(NUM_TONE[s], numStatusLabel(s).toUpperCase());
const nmNum = (n) => Number(n || 0);
const nmInt = (n) => fmtInt(Math.round(nmNum(n)));
const nmPct = (v) => (v === null || v === undefined ? nmDash() : h("span", { class: nmNum(v) >= 0 ? "good" : "bad" }, `${nmNum(v).toFixed(1)}%`));
const nmProfit = (v) => h("span", { class: nmNum(v) > 0 ? "good" : nmNum(v) < 0 ? "bad" : "" }, fmtMoney(v));
const nmKycBadge = (s) => (s && s !== "none" ? nmBadge(KYC_TONE[s], (KYC_LABEL[s] || s).toUpperCase()) : nmDash());
const nmCallerOK = (r) => r.customer_id && r.callerid_allowed && r.outbound_allowed && !r.outbound_blocked;
const nmHead = (title, sub, ...right) => {
  if (!state.head) return;
  if (title) state.head.setTitle?.(title);
  state.head.setSub?.(sub || null);
  state.head.setRight?.(...right.flat().filter(Boolean));
};

function nmCard(title, sub, right, ...body) {
  return h("div", { class: "card" }, cardHead(title, right || null, sub || null), ...body);
}
/* nmPeriod: the period of a dashboard, declared to the kit's Filters panel (our own filter design): one select,
   kept across repaints so the kit knows its starting value and shows a "Period" pill only when it was changed. */
function nmPeriod(options, value, onPick) {
  const sel = h("select", { "aria-label": "Period", "data-flabel": "Period", "data-multi": "0" }, options.map(([v, l]) => h("option", { value: v, selected: v === value || null }, l)));
  const box = h("div", { class: "nm-period" });
  const paint = () => box.replaceChildren(tableToolbar({ filters: [sel], filterLabel: "Period" }));
  sel.onchange = () => { paint(); onPick(sel.value); };
  paint();
  box.select = sel;
  return box;
}
const nmSec = (title, sub) => h("div", { class: "nm-sec" }, h("h2", {}, title), sub ? h("p", { class: "muted small" }, sub) : null);

// ================================================================== Overview

async function pageNumbersOverview(root) {
  await lookups();
  let range = "7d";
  const RANGES = [["today", "Today"], ["7d", "7 days"], ["30d", "Month"]];
  const strip = h("div", { class: "kgrid kstrip" }), box = h("div", { class: "grid" });
  nmHead("Numbers Overview", null, nmPeriod(RANGES, range, (v) => { range = v; load(); }), h("a", { class: "btn primary", href: "#/numbers" }, "Number inventory →"));
  root.replaceChildren(h("div", { class: "grid" }, strip, box));
  const money = !hidePrices();
  const load = async () => {
    const d = await GET(`numbers/overview?range=${range}`);
    const k = d.kpi, series = d.series || [], spark = range === "today" ? null : (f) => series.map(f);
    state.head?.setSub?.(`Inbound DID / toll-free — revenue, profit & margin, ${(RANGES.find((x) => x[0] === range) || [])[1].toLowerCase()}. As of ${fmtTime(d.as_of)}.`);
    strip.replaceChildren(
      ktile("Revenue", fmtMoney(k.revenue), { caption: "usage + recurring", spark: spark && spark((x) => x.revenue) }),
      money ? ktile("Carrier cost", fmtMoney(k.cost), { caption: "estimated buy" }) : null,
      money ? ktile("Profit", fmtMoney(k.profit), { caption: `${k.margin ?? 0}% margin`, tone: nmNum(k.profit) < 0 ? "crit" : "ok", spark: spark && spark((x) => x.profit) }) : null,
      money ? ktile("Margin", `${k.margin ?? 0}%`, { caption: "profit / revenue" }) : null,
      ktile("Recurring billed", fmtMoney(k.recur_rev), { caption: k.recur_count > 0 ? `${k.recur_count} charge(s)` : "runs monthly" }),
      ktile("Inbound calls", fmtInt(k.calls), { caption: `${fmtInt(k.answered)} answered · ${k.asr}% ASR`, spark: spark && spark((x) => x.calls) }),
      ktile("Minutes", nmInt(k.minutes), { caption: k.acd ? `${Math.floor(k.acd / 60)}m ${k.acd % 60}s ACD` : "answered" }),
      ktile("Active numbers", fmtInt(k.active), { caption: `${fmtInt(k.with_activity)} with activity`, tone: "brand" }));
    const chart = series.every((x) => !x.revenue)
      ? stateEmpty("No revenue in this range", "The figure is real, not a loading state.")
      : nmProfitChart(series);
    const provCols = [
      { label: "Provider", key: "provider_name", render: (p) => h("span", {}, p.provider_name, h("span", { class: "faint" }, `  ${p.active} active`)) },
      { label: "Numbers", key: "numbers", num: true, hideBelow: "xxl", render: (p) => fmtInt(p.numbers) },
      { label: "Calls", key: "calls", num: true, render: (p) => fmtInt(p.calls) },
      { label: "Revenue", key: "revenue", num: true, render: (p) => fmtMoney(p.revenue) },
      money ? { label: "Cost", key: "cost", num: true, hideBelow: "xxl", render: (p) => h("span", { class: "muted" }, fmtMoney(p.cost)) } : null,
      money ? { label: "Profit", key: "profit", num: true, render: (p) => nmProfit(p.profit) } : null,
      money ? { label: "Margin", key: "margin", num: true, render: (p) => nmPct(p.margin) } : null,
    ];
    const next = d.recur_next;
    const recurCard = nmCard("Monthly recurring (rental)", `${fmtMoney(k.recur_rev)} billed · ${k.recur_count} charge(s) in range`, null,
      next ? h("div", { class: "nm-strip" }, "Next billing ", h("b", { class: "mono" }, fmtDate(next.date)), ` · ${fmtInt(next.count)} number${next.count === 1 ? "" : "s"} · ~${fmtMoney(next.amount)} est.`) : null,
      table([{ label: "Customer", render: (p) => p.holder_name || `Customer #${p.holder_id}`, plain: true }, { label: "Numbers billed", num: true, render: (p) => fmtInt(p.count) },
        { label: "Recurring paid", num: true, render: (p) => fmtMoney(p.amount) }], d.recur_payers || [], {
        emptyTitle: "No recurring charges in this range",
        emptyText: next ? `Monthly rental bills on each number's anchor date. The next run charges ${fmtInt(next.count)} number(s) on ${fmtDate(next.date)}.` : "Monthly rental bills on each number's anchor date; none fell in this window." }));
    const custCard = nmCard("Top customers", "By inbound revenue in range", null,
      table([{ label: "Customer", render: (c) => c.holder_name || `Customer #${c.holder_id}`, plain: true }, { label: "Numbers", num: true, render: (c) => fmtInt(c.numbers) },
        { label: "Calls", num: true, render: (c) => fmtInt(c.calls) }, { label: "Revenue", num: true, render: (c) => fmtMoney(c.revenue) },
        money ? { label: "Profit", num: true, render: (c) => nmProfit(c.profit) } : null], d.by_customer || [], { emptyTitle: "No customer activity" }));
    const nums = [...(d.numbers || [])].sort((a, b) => (b.calls - a.calls) || (nmNum(b.revenue) - nmNum(a.revenue)));
    const numCols = [
      { label: "Number", key: "number", render: (r) => h("span", { class: "nm-flags" }, h("span", { class: "mono" }, phoneNum(r.number)),
        r.flag_no_forward ? nmBadge("err", "NO FORWARD", "Active but no forward target set") : null,
        r.flag_all_noanswer ? nmBadge("err", "ALL MISSED", "Took calls, none answered") : null) },
      { label: "Type", key: "number_type", hideBelow: "xl", render: (r) => h("span", { class: "mono" }, String(r.number_type || "").toUpperCase()) },
      { label: "Status", key: "status", render: (r) => nmStatus(r.status) },
      { label: "Holder", key: "holder", render: (r) => r.holder || nmDash() },
      { label: "Provider", key: "provider", hideBelow: "lg", render: (r) => r.provider || nmDash() },
      { label: "Calls", key: "calls", num: true, render: (r) => fmtInt(r.calls) },
      { label: "Ans", key: "answered", num: true, render: (r) => h("span", { class: r.answered > 0 ? "good" : "" }, fmtInt(r.answered)) },
      { label: "ASR", key: "asr", num: true, hideBelow: "lg", render: (r) => (r.asr == null ? nmDash() : `${Math.round(r.asr)}%`) },
      { label: "Revenue", key: "revenue", num: true, render: (r) => fmtMoney(r.revenue) },
      money ? { label: "Cost", key: "cost", num: true, hideBelow: "lg", render: (r) => h("span", { class: "muted" }, fmtMoney(r.cost)) } : null,
      money ? { label: "Profit", key: "profit", num: true, render: (r) => nmProfit(r.profit) } : null,
      money ? { label: "Margin", key: "margin", num: true, render: (r) => nmPct(r.margin) } : null,
    ];
    const allSlot = h("div");
    box.replaceChildren(
      h("div", { class: "nm-two" },
        nmCard("Revenue & profit by day", "Each bar is revenue — cost below, profit above",
          h("div", { class: "legend" }, h("span", {}, h("i", { class: "nm-sw-profit" }), "Profit"), h("span", {}, h("i", { class: "nm-sw-cost" }), "Cost")),
          h("div", { class: "card-body" }, chart)),
        nmCard("By provider / carrier", "Where the numbers run and what each earns", null, table(provCols, d.by_provider || [], { emptyTitle: "No providers", plain: true }))),
      h("div", { class: "nm-two" }, recurCard, custCard),
      nmSec("All inbound numbers", "Per-number revenue, cost, profit and margin over the selected range. Red flags mark an active number with no forward target, or one taking calls that none answered. Cost is estimated from each number's current buy rate."),
      allSlot);
    localList(allSlot, { key: "numbers-overview", columns: numCols, fetch: async () => nums, searchHint: "Search numbers…",
      search: (r) => [r.number, r.holder, r.provider, r.status, r.number_type].join(" "),
      chips: [{ label: "With calls", test: (r) => r.calls > 0 }, { label: "Flagged", test: (r) => r.flag_no_forward || r.flag_all_noanswer }],
      actions: can("numbers", "edit") ? () => [{ label: "Forwarding", icon: "l-external", show: (r) => !!r.customer_id, run: (r) => nmForwarding(r, load) }] : null,
      emptyTitle: "No inbound numbers" });
  };
  await load();
}

/* nmProfitChart: stacked bars per day, cost below and profit above. */
function nmProfitChart(series) {
  const W = 1000, H = 230, TOP = 14, BOT = 34, L = 8, R = 8;
  const n = series.length, max = Math.max(0.01, ...series.map((d) => Math.max(d.revenue, d.cost)));
  const plotH = H - TOP - BOT, slot = (W - L - R) / n, bw = Math.min(44, slot * 0.6), base = TOP + plotH;
  const step = Math.max(1, Math.ceil(n / 8));
  const svg = s("svg", { class: "nm-chart", viewBox: `0 0 ${W} ${H + 18}`, role: "img", "aria-label": "Revenue, cost and profit by day" });
  for (const f of [0.25, 0.5, 0.75, 1]) svg.append(s("line", { class: "nm-grid", x1: L, x2: W - R, y1: base - f * plotH, y2: base - f * plotH }));
  series.forEach((d, i) => {
    const x = L + (i + 0.5) * slot - bw / 2;
    const hc = (Math.min(d.cost, d.revenue) / max) * plotH, hp = (Math.max(0, d.revenue - d.cost) / max) * plotH;
    if (d.cost > 0) svg.append(s("rect", { class: "nm-cost", x, y: base - hc, width: bw, height: hc, rx: 1 }, s("title", {}, `${d.date}: cost ${d.cost.toFixed(2)}`)));
    if (hp > 0) svg.append(s("rect", { class: "nm-profit", x, y: base - hc - hp, width: bw, height: hp, rx: 1 }, s("title", {}, `${d.date}: profit ${(d.revenue - d.cost).toFixed(2)} of ${d.revenue.toFixed(2)} revenue`)));
    if (i % step === 0 || i === n - 1) svg.append(s("text", { class: "nm-axis", x: L + (i + 0.5) * slot, y: H + 2, "text-anchor": "middle" }, d.date.slice(5)));
  });
  return svg;
}

/* nmForwarding: where a held number's calls go: SIP user, an IP address or a phone number, plus a failover number. */
async function nmForwarding(r, reload) {
  const cur = r.dest_type !== undefined && r.forward_ip !== undefined ? r : await GET(`numbers/${r.id}`).catch(() => r);
  const sips = cur.customer_id ? (await GET(`sip-accounts?customer_id=${cur.customer_id}&limit=500`).catch(() => ({ rows: [] }))).rows : [];
  const ivrs = cur.customer_id ? (await GET(`ivrs?customer_id=${cur.customer_id}&limit=200`).catch(() => ({ rows: [] }))).rows.map((x) => ({ ...x, ready: x.enabled && !x.problems })) : [];
  const f = form([
    { type: "heading", label: "Destination" },
    { name: "dest_type", label: "Calls go to", type: "select", options: [["none", "Not set yet"], ["sip", "SIP user"], ["ivr", "IVR"], ["ip", "IP address"], ["forward", "Phone number"]],
      help: "SIP user rings one of the holder's SIP accounts; IVR answers with a voice menu; IP address sends the call to a server; phone number forwards it at the holder's outgoing price." },
    { name: "sip_account_id", label: "SIP user", type: "select", int: true, search: true, options: [["", sips.length ? "Choose a SIP account" : "This customer has no SIP accounts"], ...sips.map((x) => [x.id, x.username])] },
    acsIvr.destField(ivrs),
    { name: "forward_ip", label: "IP address", placeholder: "203.0.113.10:5060", help: "The server that takes the call. Add :port when it is not 5060." },
    { name: "forward_to", label: "Phone number", placeholder: "447700900123", help: "With country code. Billed as a normal outgoing call at the customer's price." },
    { type: "heading", label: "Failover" },
    { name: "failover_to", label: "Failover number", placeholder: "447700900123", help: "Rings when the SIP user or IP address does not answer, is busy or is offline, or when the IVR is switched off. Billed as an outgoing call." },
  ], { dest_type: cur.dest_type || "none", sip_account_id: cur.sip_account_id || "", ivr_id: cur.ivr_id || "", forward_ip: cur.forward_ip || "", forward_to: cur.forward_to || "", failover_to: cur.failover_to || "" });
  acsIvr.destReady(f.inputs.ivr_id, ivrs, cur.ivr_id);
  const sync = () => {
    const t = f.inputs.dest_type.value;
    f.inputs.sip_account_id.closest("label").hidden = t !== "sip";
    f.inputs.ivr_id.closest("label").hidden = t !== "ivr";
    f.inputs.forward_ip.closest("label").hidden = t !== "ip";
    f.inputs.forward_to.closest("label").hidden = t !== "forward";
    f.inputs.failover_to.closest("label").hidden = !["sip", "ivr", "ip"].includes(t);
  };
  f.inputs.dest_type.addEventListener("change", sync); sync();
  const close = drawer(`Forwarding ${phoneNum(cur.number)}`, f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
    const v = f.read();
    if (v.dest_type !== "sip") v.sip_account_id = null;
    if (v.dest_type !== "ivr") v.ivr_id = null;
    if (v.dest_type !== "forward") v.forward_to = "";
    if (v.dest_type !== "ip") v.forward_ip = "";
    if (!["sip", "ivr", "ip"].includes(v.dest_type)) v.failover_to = "";
    await run(() => api("PATCH", `numbers/${cur.id}`, v), "Forwarding saved.");
    close(); reload();
  }) }, "Save")], { sub: cur.customer_name || null });
}

/* nmSecurity: SIP delivery, outbound presentation, caller ID, texting and a dedicated IP for one number. */
function nmSecurity(r, reload) {
  const f = form([
    { type: "heading", label: "Calls" },
    { name: "sip_allowed", label: "SIP delivery allowed", type: "bool", help: "Off: calls are never sent to a SIP user or IP address; only the failover number rings." },
    { type: "heading", label: "Caller ID" },
    { name: "outbound_allowed", label: "May be presented outbound", type: "bool", help: "The holder may show this number on outgoing calls." },
    { name: "callerid_allowed", label: "May be used as caller ID", type: "bool", help: "Counted in the Caller ID allowed list." },
    { name: "outbound_blocked", label: "Outbound blocked", type: "bool", help: "On: outgoing calls showing this number are refused." },
    { type: "heading", label: "Texting" },
    { name: "sms_enabled", label: "Texting on", type: "bool", help: "The holder can send and receive texts on this number." },
    { type: "heading", label: "Dedicated address" },
    { name: "dedicated_ip", label: "Dedicated IP", placeholder: "203.0.113.20", help: "Calls for this number go only to this address. Leave blank for none." },
    { name: "dedicated_port", label: "Dedicated port", type: "number", nullable: true, placeholder: "5060", help: "Blank means 5060." },
  ], r);
  const close = drawer(`Security / caller ID ${phoneNum(r.number)}`, f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
    const v = f.read();
    if (v.dedicated_port === 0) v.dedicated_port = null;
    await run(() => api("PATCH", `numbers/${r.id}`, v), "Security saved.");
    close(); reload();
  }) }, "Save")], { sub: r.customer_name || "In stock" });
}

// ================================================================== Inventory

async function pageNumbers(root) {
  await lookups();
  const provs = (await GET("number-providers/summary").catch(() => ({ rows: [] }))).rows;
  state.numProviders = provs;
  const editable = can("numbers", "edit"), money = !hidePrices();
  state.head?.setTitle?.("Numbers");
  const act = async (r, action, load, extra = {}) => {
    const res = await run(() => api("POST", `numbers/${r.id}/action`, { action, ...extra }));
    toast(res.message || "Done."); load();
  };
  const list = async (r, load, listed) => { await run(() => api("PATCH", `numbers/${r.id}`, { listed }), listed ? "Number listed for sale." : "Number unlisted."); load(); };
  const actions = (r, load) => !editable ? [] : [
    { label: "Edit…", icon: "l-edit", run: () => nmEditNumber(r, load) },
    { label: "Forwarding…", icon: "l-external", show: () => !!r.customer_id, run: () => nmForwarding(r, load) },
    { label: "Security / caller-ID…", icon: "l-power", run: () => nmSecurity(r, load) },
    { label: "Assign to customer…", show: () => !r.customer_id && r.status === "available", run: () => nmAssign(r, load) },
    { label: "Activate", tone: "ok", show: () => r.status === "reserved" && r.owner_kyc_status === "approved", run: () => act(r, "activate", load) },
    { label: "Waive & activate…", show: () => r.status === "reserved" && r.owner_kyc_status !== "approved", run: () => nmWaive(r, load) },
    { label: "Suspend", show: () => r.status === "active", run: () => act(r, "suspend", load) },
    { label: "Reactivate", show: () => r.status === "suspended", run: () => act(r, "activate", load) },
    r.listed ? { label: "Unlist (hide from buy)", run: () => list(r, load, false) } : { label: "List for sale", run: () => list(r, load, true) },
    r.status === "blocked" ? { label: "Unblock", run: () => act(r, "unblock", load) } : { label: "Block", tone: "crit", run: async () => {
      if (await confirmBox(`Block ${phoneNum(r.number)}?`, "Calls to it are refused until you unblock it.", "Block", true)) act(r, "block", load);
    } },
    { label: "Release to inventory", tone: "crit", show: () => !!r.customer_id, run: async () => {
      const ok = await confirmBox(`Release ${phoneNum(r.number)} to inventory?`,
        r.status === "reserved" ? "It goes back in stock. If the customer paid for it and it was never activated, the money goes back to their balance." : "It goes back in stock and the customer stops getting its calls. No money is returned.",
        "Release", true, { impact: [`Holder: ${r.customer_name}`, "Forwarding and failover are cleared"] });
      if (ok) act(r, "release", load);
    } },
    { label: "Delete number", tone: "crit", run: async () => {
      if (!await confirmBox(`Delete ${phoneNum(r.number)}?`, "Permanently remove it from inventory. This cannot be undone.", "Delete", true,
        { impact: ["Its forwarding and custom prices are removed", "Past charges and call records are kept"], phrase: r.number })) return;
      await run(() => api("DELETE", `numbers/${r.id}`), "Number deleted."); load();
    } },
  ];
  const cols = [
    { label: "Number", key: "number", render: (r) => h("span", { class: "mono" }, phoneNum(r.number)) },
    { label: "Provider", key: "provider_name", render: (r) => r.provider_name || h("span", { class: "muted" }, "manual") },
    { label: "Type", key: "number_type", render: (r) => h("span", { class: "mono" }, String(r.number_type || "").toUpperCase()) },
    { label: "Cat", key: "kyc_required", render: (r) => (r.kyc_required ? nmBadge("warn", "KYC") : h("span", { class: "mono muted" }, "NON_KYC")) },
    { label: "Status", key: "status", render: (r) => h("span", { class: "nm-flags" }, nmStatus(r.status), r.listed ? null : nmBadge("", "UNLISTED", "Hidden from the customer catalogue")) },
    { label: "Texting", key: "sms_enabled", render: (r) => (r.sms_enabled ? nmBadge("ok", "TEXTING") : h("span", { class: "muted" }, "Calls only")) },
    { label: "Holder", key: "customer_name", render: (r) => r.customer_name || nmDash() },
    { label: "Calls go to", key: "dest_type", hideBelow: "xxl", render: (r) => (r.dest_type === "ivr" ? `IVR: ${r.ivr || "deleted"}` : r.dest_type === "sip" ? "SIP user" : r.dest_type === "ip" ? `IP ${r.forward_ip}`
      : r.dest_type === "forward" ? `Phone ${phoneNum(r.forward_to)}` : nmDash()) },
    { label: "Caller ID", key: "callerid", render: (r) => (r.outbound_blocked ? nmBadge("err", "BLOCKED") : nmCallerOK(r) ? nmBadge("ok", "ALLOWED") : nmDash()) },
    { label: "Setup", key: "setup_price", num: true, render: (r) => fmtMoney(r.setup_price) },
    { label: "Monthly", key: "monthly_price", num: true, render: (r) => fmtMoney(r.monthly_price) },
    // below 1560px these give way so the KYC column is not under the ⋯ column (Columns ▾ still lists them)
    money ? { label: "Buy/min", key: "minute_cost", num: true, hideBelow: "xxl", render: (r) => fmtRate(r.minute_cost) } : null,
    { label: "Next bill", key: "next_bill_on", hideBelow: "xxl", render: (r) => (r.next_bill_on ? fmtDate(r.next_bill_on) : nmDash()) },
    { label: "KYC", key: "owner_kyc_status", render: (r) => nmKycBadge(r.owner_kyc_status) },
  ];
  await listPage(root, {
    path: "numbers/inventory", screen: "numbers", columnsKey: "numbers-inventory",
    intro: "Every number with its provider, holder, prices, lifecycle and security. Click a number to edit it; ⋯ has forwarding, security and lifecycle.",
    searchHint: "Search numbers…",
    facets: [{ label: "Caller ID allowed", params: { chip: "callerid" } }, { label: "Texting on", params: { chip: "texting" } }, { label: "Can text", params: { chip: "cantext" } }],
    filters: [{ name: "status", label: "Any status", options: NUM_STATUS }, { name: "number_type", label: "Any type", options: NUM_TYPES },
      { name: "provider_id", label: "Any provider", options: [["0", "Manual (no provider)"], ...provs.map((p) => [p.id, p.name])] },
      { name: "kyc", label: "KYC and non-KYC", options: [["1", "KYC only"], ["0", "Non-KYC only"]], multi: false }],
    kpis: (res) => { const c = res.counts || {}; return [
      { label: "Total", value: fmtInt(c.total || 0), caption: `${fmtInt(c.texting || 0)} with texting` },
      { label: "Active", value: fmtInt(c.active || 0), tone: "ok", caption: "live with a holder" },
      { label: "Available", value: fmtInt(c.available || 0), caption: "in stock" },
      { label: "Reserved (KYC)", value: fmtInt(c.reserved || 0), tone: c.reserved ? "warn" : "", caption: c.reserved ? "waiting for you" : "none waiting", href: c.reserved ? "#/kyc" : null }]; },
    columns: cols, actions, inlineMax: 0,
    onRow: editable ? (r, load) => nmEditNumber(r, load) : null,
    batch: editable ? { fields: [
      { name: "listed", label: "For sale in the portal", type: "bool" },
      { name: "sms_enabled", label: "Texting on", type: "bool" },
      { name: "callerid_allowed", label: "May be used as caller ID", type: "bool" },
      { name: "monthly_price", label: "Monthly price", type: "money" },
      { name: "setup_price", label: "Setup price", type: "money" },
      { name: "minute_price", label: "Sell price per min", type: "money" },
      { name: "connect_price", label: "Connection fee", type: "money" },
      { name: "number_type", label: "Type", type: "select", options: NUM_TYPES },
    ], delete: true, deleteText: "The numbers are removed from inventory with their forwarding and custom prices. Past charges are kept." } : null,
    importHelp: "CSV with a header row: number, country, number_type, provider_id, setup_price, monthly_price, minute_price, minute_cost, kyc_required",
    extraButtons: (load) => editable ? [h("button", { class: "btn", type: "button", onclick: () => nmBulk([], load) }, "Bulk update…"),
      h("a", { class: "btn primary", href: "#/number-providers" }, "Stock via Provider →")] : null,
    onNew: (load) => nmEditNumber(null, load), newLabel: "Add number",
    emptyTitle: "No numbers in inventory", emptyText: "Go to Providers to stock numbers.",
  });
}

function nmAssign(r, reload) {
  const f = form([{ type: "heading", label: "Holder" }, { name: "customer_id", label: "Customer", type: "select", int: true, required: true, search: true, options: opts(state.lk.customers, "Select a customer…"),
    help: r.kyc_required ? "This is a KYC number: it lands reserved until you activate it." : "Its monthly fee is taken from the customer's balance from today." }]);
  const close = drawer("Assign number", f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
    const v = f.read();
    const res = await run(() => api("POST", `numbers/${r.id}/action`, { action: "assign", customer_id: v.customer_id }));
    toast(res.message); close(); reload();
  }) }, "Assign")], { sub: phoneNum(r.number) });
}

function nmWaive(r, reload) {
  const f = form([{ type: "heading", label: "Waiver" }, { name: "note", label: "Reason (optional)", type: "textarea", placeholder: "Why this number is being activated without KYC",
    help: "Recorded as a KYC waiver, not an approval." }]);
  const close = drawer("Activate without KYC", h("div", {},
    h("p", { class: "muted" }, "Bring ", h("b", { class: "mono" }, phoneNum(r.number)), " live for ", h("b", {}, r.customer_name || "its holder"),
      " by waiving the identity check. Its billing starts now."), f.el),
  [h("button", { class: "btn primary", onclick: busy(async () => {
    const res = await run(() => api("POST", `numbers/${r.id}/action`, { action: "activate", note: f.read().note }));
    toast(res.message); close(); reload();
  }) }, "Waive & activate")]);
}

/* nmEditNumber: the number sheet, General and Billing tabs (new number when row is null). */
async function nmEditNumber(row, reload) {
  const editable = can("numbers", "edit"), money = !hidePrices();
  const provs = state.numProviders || (await GET("number-providers/summary").catch(() => ({ rows: [] }))).rows;
  const v = row ? { ...row } : { number_type: "local", kyc_required: 0, listed: 1 };
  for (const k of ["setup_price", "monthly_price", "minute_price", "connect_price", "setup_cost", "monthly_cost", "minute_cost"]) v[k] = v[k] == null ? "0" : String(Number(v[k]));
  v.kyc_required = v.kyc_required ? "1" : "0"; v.listed = v.listed ? "1" : "0";
  const gen = form([
    { type: "heading", label: "Number" },
    row ? null : { name: "number", label: "Number", required: true, placeholder: "14155550100", help: "With country code, digits only." },
    { name: "number_type", label: "Type", type: "select", options: NUM_TYPES },
    { name: "kyc_required", label: "Category", type: "select", options: [["0", "Non-KYC"], ["1", "KYC (staff approve each customer)"]],
      help: "KYC numbers land reserved until staff approve the buyer's identity." },
    { name: "country", label: "Country", placeholder: "United States", help: "As customers search for it, e.g. United States." },
    { name: "area_code", label: "Area code", placeholder: "415", help: "Shown to customers when they search for a number." },
    { type: "heading", label: "Source" },
    { name: "provider_id", label: "Provider", type: "select", int: true, search: true, options: [["", "Manual (no provider)"], ...provs.map((p) => [p.id, p.name])],
      help: "Who we rent the number from. Its IPs are whitelisted for incoming calls." },
    { name: "carrier_id", label: "Arrives from carrier", type: "select", int: true, search: true, options: opts(state.lk.carriers, "Any carrier"),
      help: "Only calls from this carrier reach the number. Any carrier is the usual choice." },
    { type: "heading", label: "Sale" },
    { name: "listed", label: "For sale in the portal", type: "select", options: [["1", "Listed"], ["0", "Unlisted"]],
      help: "Unlisted numbers are hidden from Buy a number; staff can still assign them." },
    row && row.customer_id ? { name: "next_bill_on", label: "Monthly starts / next bill", type: "date", help: "The day the next monthly fee is taken." } : null,
  ], v);
  const bill = form([
    { type: "heading", label: "Per call" },
    money ? { name: "minute_cost", label: "Buy price per min", type: "money", help: "What the provider charges us per minute. Never shown to customers." } : null,
    { name: "minute_price", label: "Sell price per min", type: "money", help: "0 means incoming calls are free." },
    { name: "connect_price", label: "Connection fee", type: "money", help: "Charged once per answered incoming call. 0 means none." },
    { type: "heading", label: "One-time & recurring" },
    { name: "setup_price", label: "Setup price", type: "money", help: "Taken once, when the customer gets the number." },
    { name: "monthly_price", label: "Monthly price", type: "money", help: "Taken every month from the customer's balance." },
    money ? { name: "setup_cost", label: "Buy setup (our cost)", type: "money" } : null,
    money ? { name: "monthly_cost", label: "Buy monthly (our cost)", type: "money", help: "Our costs feed the Overview profit and the provider statement." } : null,
  ], v);
  const t = tabs([{ key: "general", label: "General", el: gen.el }, { key: "billing", label: "Billing", el: bill.el },
    row ? { key: "history", label: "History", load: (el) => el.replaceChildren(numberOrdersTable(row.id)) } : null]);
  let close;
  const save = busy(async () => {
    const out = { ...gen.read(), ...bill.read() };
    out.kyc_required = out.kyc_required === "1"; out.listed = out.listed === "1";
    if (out.next_bill_on === "") delete out.next_bill_on;
    if (row) await run(() => api("PATCH", `numbers/${row.id}`, out), "Number updated.");
    else await run(() => api("POST", "numbers", out), "Number added.");
    close(); reload();
  });
  close = drawer(row ? "Edit number" : "Add number", t.el, editable ? [h("button", { class: "btn primary", onclick: save }, row ? "Save" : "Add number")] : [],
    { sub: row ? phoneNum(row.number) : "Numbers are usually stocked from a provider.", status: row ? nmStatus(row.status) : null });
}

/* nmBulk: change many numbers at once. Numbers come from the ticked rows or a pasted list. */
async function nmBulk(ids, reload) {
  const provs = state.numProviders || [];
  const paste = h("textarea", { class: "plain nm-paste", placeholder: "One number per line, or ranges like 14155550100-14155550199", "aria-label": "Numbers" });
  const matched = h("p", { class: "muted small" }, ids.length ? `${ids.length} ticked number(s).` : "Paste the numbers to change.");
  const f = form([
    { type: "heading", label: "Billing (blank = unchanged)" },
    { name: "setup_price", label: "Setup price", type: "money", placeholder: "unchanged" },
    { name: "monthly_price", label: "Monthly price", type: "money", placeholder: "unchanged" },
    { name: "minute_price", label: "Sell price per min", type: "money", placeholder: "unchanged" },
    { name: "connect_price", label: "Connection fee", type: "money", placeholder: "unchanged" },
    hidePrices() ? null : { name: "minute_cost", label: "Buy price per min", type: "money", placeholder: "unchanged" },
    hidePrices() ? null : { name: "monthly_cost", label: "Buy monthly (our cost)", type: "money", placeholder: "unchanged" },
    { type: "heading", label: "General" },
    { name: "number_type", label: "Type", type: "select", options: [["", "Unchanged"], ...NUM_TYPES] },
    { name: "kyc_required", label: "Category", type: "select", options: [["", "Unchanged"], ["0", "Non-KYC"], ["1", "KYC"]] },
    { name: "listed", label: "For sale", type: "select", options: [["", "Unchanged"], ["1", "Listed"], ["0", "Unlisted"]] },
    { name: "sms_enabled", label: "Texting", type: "select", options: [["", "Unchanged"], ["1", "On"], ["0", "Off"]] },
    { name: "provider_id", label: "Provider", type: "select", search: true, options: [["", "Unchanged"], ...provs.map((p) => [String(p.id), p.name])] },
    { name: "country", label: "Country", placeholder: "unchanged", help: "Only the fields you fill or pick are changed." },
  ]);
  const expand = (text) => {
    const out = [];
    for (const tok of text.split(/[\s,;]+/).filter(Boolean)) {
      const m = tok.match(/^(\d{3,})-(\d{3,})$/);
      if (m && m[1].length === m[2].length) { for (let x = BigInt(m[1]), y = BigInt(m[2]), i = 0; x <= y && i < 5000; x++, i++) out.push(x.toString().padStart(m[1].length, "0")); }
      else { const d = tok.replace(/\D/g, ""); if (d) out.push(d); }
    }
    return [...new Set(out)];
  };
  const close = drawer("Bulk update", h("div", {}, ids.length ? null : paste, matched, f.el), [h("button", { class: "btn primary", onclick: busy(async () => {
    let list = ids;
    if (!list.length) {
      const nums = expand(paste.value);
      if (!nums.length) { close.error?.("Paste at least one number."); return; }
      const found = [], missing = [];
      for (const n of nums.slice(0, 1000)) {
        const res = await GET(`numbers/inventory?q=${encodeURIComponent(n)}&limit=5`);
        const hit = res.rows.find((r) => r.number === n);
        if (hit) found.push(hit.id); else missing.push(n);
      }
      matched.textContent = `${found.length} matched, ${missing.length} not in inventory${missing.length ? ": " + missing.slice(0, 10).join(", ") : ""}.`;
      list = found;
      if (!list.length) return;
    }
    const v = f.read(), set = {};
    for (const [k, x] of Object.entries(v)) {
      if (x === "" || x == null) continue;
      if (k === "kyc_required" || k === "listed" || k === "sms_enabled") set[k] = x === "1";
      else if (k === "provider_id") set[k] = Number(x);
      else set[k] = x;
    }
    if (!Object.keys(set).length) { close.error?.("Enter at least one field to change."); return; }
    await run(() => api("POST", "numbers/batch", { ids: list, set }));
    toast(`${fmtInt(list.length)} number(s) updated.`);
    close(); reload();
  }) }, "Apply")], { sub: "Blank fields stay as they are." });
}

const ORDER_LABEL = { buy: "Bought", renew: "Monthly fee", release: "Given back", suspend: "Paused", resume: "Working again", assign: "Given by staff",
  reserve: "Reserved", activate: "Activated", block: "Blocked", unblock: "Unblocked", refund: "Money back" };
function orderColumns(withCustomer) {
  return [
    { label: "When", render: (r) => fmtTime(r.created_at) },
    { label: "Number", render: (r) => h("span", { class: "mono" }, phoneNum(r.number)) },
    withCustomer ? { label: "Customer", key: "customer" } : null,
    { label: "What", render: (r) => statusBadge(r.action === "suspend" || r.action === "block" ? "suspended" : r.action === "renew" || r.action === "buy" || r.action === "activate" ? "paid" : "", ORDER_LABEL[r.action] || r.action) },
    { label: "Amount", num: true, render: (r) => (Number(r.amount) ? fmtMoney(r.amount) : "") },
    { label: "Note", cls: "wrap", render: (r) => h("span", { class: "muted" }, noPlus(r.note)) },
  ].filter(Boolean);
}
function numberOrdersTable(didID) {
  const el = h("div", { class: "muted" }, "Loading…");
  GET(`number-orders?did_id=${didID}`).then((res) => el.replaceChildren(table(orderColumns(true), res.rows, { emptyTitle: "Nothing yet.", plain: true })))
    .catch((e) => el.replaceChildren(e.message));
  return el;
}

// ================================================================== Providers

async function pageNumberProviders(root) {
  await lookups();
  const id = Number(hashParam("id") || 0);
  const res = await GET("number-providers/summary");
  state.numProviders = res.rows;
  if (id) {
    const p = res.rows.find((x) => x.id === id);
    if (p) return nmProviderDetail(root, p);
  }
  const editable = can("numbers", "edit"), money = !hidePrices();
  const reload = () => pageNumberProviders(root);
  nmHead("Providers", "Pick a provider to stock and manage its numbers.",
    editable ? h("button", { class: "btn", type: "button", title: "Write every enabled provider's IPs to the SIP edge so their calls reach your numbers", onclick: busy(async () => {
      const r = await run(() => api("POST", "number-providers/whitelist", {}));
      toast(r.message);
    }) }, icon("l-refresh"), "Whitelist all IPs") : null,
    editable ? h("button", { class: "btn primary", type: "button", onclick: () => nmManageProviders(reload) }, "Manage providers") : null);
  const usage = h("div"), pays = h("div");
  const provCols = [
    { label: "Name", key: "name", render: (p) => h("span", { class: "nm-flags" }, h("b", {}, p.name), p.sms_only ? nmBadge("info", "SMS ONLY") : null) },
    { label: "IPs (whitelisted)", key: "ips", render: (p) => (p.ips ? h("span", { class: "mono" }, p.ips) : nmDash()) },
    { label: "Numbers", key: "number_count", num: true, render: (p) => fmtInt(p.number_count) },
    { label: "Active", key: "active_count", num: true, render: (p) => fmtInt(p.active_count) },
    { label: "Available", key: "available_count", num: true, render: (p) => fmtInt(p.available_count) },
    { label: "Status", key: "enabled", render: (p) => (p.enabled ? nmBadge("ok", "ON") : nmBadge("", "OFF")) },
  ];
  const provSlot = h("div");
  root.replaceChildren(h("div", { class: "grid" }, nmSec("Your providers", `${res.rows.length} configured. Open one to stock numbers and see what is under it.`), provSlot, usage, money ? pays : null));
  localList(provSlot, { key: "number-providers", columns: provCols, fetch: async () => (await GET("number-providers/summary")).rows, searchHint: "Search providers…",
    search: (p) => [p.name, p.ips, p.note].join(" "), chips: [{ label: "On", test: (p) => p.enabled }, { label: "SMS only", test: (p) => p.sms_only }],
    onRow: (p) => { location.hash = `#/number-providers?id=${p.id}`; },
    actions: () => [
      { label: "Open", icon: "l-external", run: (p) => { location.hash = `#/number-providers?id=${p.id}`; } },
      editable ? { label: "Turn off", show: (p) => p.enabled, run: busy(async (p) => { await run(() => api("PATCH", `number-providers/${p.id}`, { enabled: false }), "Provider turned off."); reload(); }) } : null,
      editable ? { label: "Turn on", tone: "ok", show: (p) => !p.enabled, run: busy(async (p) => { await run(() => api("PATCH", `number-providers/${p.id}`, { enabled: true }), "Provider turned on."); reload(); }) } : null,
      editable ? { label: "Edit…", icon: "l-edit", run: (p) => nmProviderEdit(p, reload) } : null,
      editable ? { label: "Rates by type…", icon: "l-list", run: (p) => nmProviderRates(p) } : null,
    ].filter(Boolean),
    emptyTitle: "No providers yet", emptyText: "Use Manage providers to add your first provider." });
  let range = "30d";
  const period = h("select", { "aria-label": "Period", "data-flabel": "Period", onchange: () => { range = period.value; loadUsage(); } },
    [["today", "Today"], ["7d", "7 days"], ["30d", "30 days"], ["90d", "90 days"]].map(([v, l]) => h("option", { value: v, selected: v === range || null }, l)));
  const loadUsage = async () => {
    const u = await GET(`number-providers/usage?range=${range}`);
    const t = u.totals;
    const foot = { Provider: "Total", Calls: fmtInt(t.calls), Minutes: nmInt(t.minutes), "Buy (cost)": t.cost != null ? fmtMoney(t.cost) : "", "Sell (revenue)": fmtMoney(t.revenue),
      Margin: t.margin_amount != null ? fmtMoney(t.margin_amount) : "", "Margin %": t.margin != null ? `${t.margin}%` : "" };
    usage.replaceChildren(nmCard("Provider usage", "Inbound (DID) traffic and cost per provider — what you charge holders vs what the provider costs you (per-minute usage + monthly rental).",
      null,
      table([
        { label: "Provider", key: "provider_name", plain: true }, { label: "Numbers", num: true, render: (r) => fmtInt(r.numbers) },
        { label: "Calls", num: true, render: (r) => fmtInt(r.calls) }, { label: "Minutes", num: true, render: (r) => nmInt(r.minutes) },
        money ? { label: "Buy (cost)", num: true, render: (r) => fmtMoney(r.cost) } : null,
        { label: "Sell (revenue)", num: true, render: (r) => fmtMoney(r.revenue) },
        money ? { label: "Margin", num: true, render: (r) => nmProfit(r.margin_amount) } : null,
        money ? { label: "Margin %", num: true, render: (r) => nmPct(r.margin) } : null,
      ], u.rows, { emptyTitle: "No inbound usage in this period", foot: u.rows.length ? (c) => foot[c.label] : null, toolbar: { filters: [period], onRefresh: () => loadUsage() } })));
  };
  const loadPays = async () => {
    const p = await GET("number-providers/payments");
    pays.replaceChildren(nmCard("Provider payments", "The provider account: what you owe (recorded cost) vs what you have paid. A negative balance is unpaid. Record a payment to keep it straight — accounting only, it never blocks a call.", null,
      table([
        { label: "Provider", key: "provider_name", plain: true }, { label: "Owed (cost)", num: true, render: (r) => fmtMoney(r.owed) },
        { label: "Paid", num: true, render: (r) => fmtMoney(r.paid) }, { label: "Balance", num: true, render: (r) => nmProfit(r.balance) },
        { label: "Last payment", render: (r) => (r.last_payment ? fmtTime(r.last_payment) : nmDash()) },
      ], p.rows, { emptyTitle: "No providers yet", actions: [
        { label: "Statement", icon: "l-list", run: (r) => nmStatement(r) },
        editable ? { label: "Record payment", tone: "brand", run: (r) => nmPay(r, loadPays) } : null].filter(Boolean) })));
  };
  await Promise.all([loadUsage(), money ? loadPays() : null]);
}

/* nmManageProviders: every provider with Edit / Remove / Rates, and Add provider. */
async function nmManageProviders(reload) {
  const body = h("div");
  let close;
  const paint = async () => {
    const rows = (await GET("number-providers/summary")).rows;
    state.numProviders = rows;
    body.replaceChildren(table([
      { label: "Provider", key: "name", plain: true, render: (p) => h("span", { class: "nm-flags" }, h("b", {}, p.name), p.sms_only ? nmBadge("info", "SMS ONLY") : null, p.enabled ? null : nmBadge("", "OFF")) },
      { label: "Numbers", num: true, render: (p) => fmtInt(p.number_count) },
    ], rows, { emptyTitle: "No providers yet", actions: [
      { label: "Edit", icon: "l-edit", run: (p) => edit(p) },
      { label: "Rates", icon: "l-list", run: (p) => nmProviderRates(p) },
      { label: "Remove", icon: "l-trash", tone: "crit", run: async (p) => {
        if (!await confirmBox(`Remove ${p.name}?`, "This cannot be undone.", "Remove", true,
          { impact: [`${fmtInt(p.number_count)} number(s) stay in inventory, marked as manual`, "Its payment records and rates by type are deleted"], phrase: p.name })) return;
        await run(() => api("DELETE", `number-providers/${p.id}`), "Provider removed."); paint(); reload();
      } }] }));
  };
  // Add / Edit takes the place of this list (one sheet at a time) and brings it back when it closes.
  let saved = false;
  const edit = (p) => { close(); nmProviderEdit(p, () => { saved = true; }, () => { if (saved) reload(); nmManageProviders(reload); }); };
  await paint();
  close = drawer("Manage providers", body, [h("button", { class: "btn primary", type: "button", onclick: () => edit(null) }, icon("plus"), "Add provider")],
    { wide: true, sub: "Add, edit or remove number providers, and set their default rates per number type." });
  return close;
}

/* nmProviderEdit: one provider in the Any Call sheet (440px, one column): Provider, Calls, Default rates, with help under
   each field, × in the head and Cancel / Save in the foot. onClose runs however the sheet closes (Manage providers reopens). */
function nmProviderEdit(p, reload, onClose) {
  const money = !hidePrices();
  const v = p ? { ...p } : { enabled: true };
  for (const k of ["setup_cost", "monthly_cost", "minute_cost", "setup_price", "monthly_price", "minute_price"]) v[k] = v[k] == null ? "" : String(Number(v[k]));
  const f = form([
    { type: "heading", label: "Provider" },
    { name: "name", label: "Name", required: true, placeholder: "e.g. Number supplier A", help: "Staff see this name; customers never do." },
    { name: "note", label: "Note", placeholder: "Account manager, contract, support address", help: "For staff only." },
    { type: "heading", label: "Calls" },
    { name: "ips", label: "IPs", placeholder: "203.0.113.10, 203.0.113.11", help: "Where this provider sends calls from, comma-separated. Saved IPs are whitelisted at the SIP edge at once." },
    { name: "enabled", label: "Status", type: "bool", options: [["1", "On"], ["0", "Off"]], help: "Off: its IPs are taken off the whitelist and its calls are refused." },
    { name: "sms_only", label: "SMS only", type: "bool", help: "Numbers from this provider are for texting; no calls arrive from it." },
    { type: "heading", label: "Default sell prices" },
    { name: "setup_price", label: "Sell setup", type: "money", placeholder: "0", help: "Taken once when a customer gets a number stocked here." },
    { name: "monthly_price", label: "Sell monthly", type: "money", placeholder: "0", help: "Taken every month." },
    { name: "minute_price", label: "Sell /min", type: "money", placeholder: "0", help: "Per minute of incoming calls. 0 means free." },
    money ? { type: "heading", label: "Default buy prices (our cost)" } : null,
    money ? { name: "setup_cost", label: "Buy setup", type: "money", placeholder: "0" } : null,
    money ? { name: "monthly_cost", label: "Buy monthly", type: "money", placeholder: "0" } : null,
    money ? { name: "minute_cost", label: "Buy /min", type: "money", placeholder: "0", help: "Never shown to customers. Rates by type override these defaults." } : null,
  ], v);
  let close;
  const actions = [h("button", { class: "btn primary", onclick: busy(async () => {
    const out = f.read();
    for (const k of Object.keys(out)) if (/_(cost|price)$/.test(k) && out[k] === "") out[k] = "0";
    if (p) await run(() => api("PATCH", `number-providers/${p.id}`, out), "Provider saved.");
    else await run(() => api("POST", "number-providers", out), "Provider added.");
    close(); reload();
  }) }, "Save")];
  close = drawer(p ? `Edit provider` : "Add provider", f.el, actions,
    { sub: p ? p.name : "A carrier that rents us numbers and sends their calls to us.", onClose });
}

/* nmProviderRates: a provider's default prices per number type. Stocking a number of that type starts from these. */
async function nmProviderRates(p) {
  const money = !hidePrices();
  const body = h("div");
  const paint = async () => {
    const rows = (await GET(`number-provider-rates?provider_id=${p.id}&limit=50`)).rows;
    const by = Object.fromEntries(rows.map((r) => [r.number_type, r]));
    const show = (r, k) => (r && r[k] != null ? fmtMoney(r[k], k.startsWith("minute") ? 4 : 2) : h("span", { class: "faint" }, "default"));
    body.replaceChildren(table([
      { label: "Type", plain: true, render: (t) => numTypeLabel(t[0]) },
      { label: "Setup", num: true, render: (t) => show(by[t[0]], "setup_price") },
      { label: "Monthly", num: true, render: (t) => show(by[t[0]], "monthly_price") },
      { label: "Sell/min", num: true, render: (t) => show(by[t[0]], "minute_price") },
      money ? { label: "Buy monthly", num: true, render: (t) => show(by[t[0]], "monthly_cost") } : null,
      money ? { label: "Buy/min", num: true, render: (t) => show(by[t[0]], "minute_cost") } : null,
    ], NUM_TYPES, { actions: [
      { label: "Set rate", icon: "l-edit", run: (t) => edit(t[0], by[t[0]]) },
      { label: "Clear this rate", tone: "crit", show: (t) => !!by[t[0]], run: async (t) => {
        if (!await confirmBox(`Clear the ${numTypeLabel(t[0])} rate?`, "Numbers of this type stocked later take the provider's defaults.", "Clear", true)) return;
        await run(() => api("DELETE", `number-provider-rates/${by[t[0]].id}`), "Rate cleared."); paint();
      } }] }));
  };
  const edit = (type, cur) => {
    const v = { ...(cur || {}) };
    for (const k of ["setup_price", "monthly_price", "minute_price", "setup_cost", "monthly_cost", "minute_cost"]) v[k] = v[k] == null ? "" : String(Number(v[k]));
    const f = form([
      { type: "heading", label: "Sell prices" },
      { name: "setup_price", label: "Sell setup", type: "money", placeholder: "provider default", help: "Blank takes the provider's default." },
      { name: "monthly_price", label: "Sell monthly", type: "money", placeholder: "provider default" },
      { name: "minute_price", label: "Sell /min", type: "money", placeholder: "provider default" },
      money ? { type: "heading", label: "Buy prices (our cost)" } : null,
      money ? { name: "setup_cost", label: "Buy setup (our cost)", type: "money", placeholder: "provider default" } : null,
      money ? { name: "monthly_cost", label: "Buy monthly (our cost)", type: "money", placeholder: "provider default" } : null,
      money ? { name: "minute_cost", label: "Buy /min (our cost)", type: "money", placeholder: "provider default" } : null,
    ], v);
    const close = drawer(`${numTypeLabel(type)} rate — ${p.name}`, f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
      const out = f.read();
      for (const k of Object.keys(out)) if (out[k] === "") out[k] = null;
      if (cur) await run(() => api("PATCH", `number-provider-rates/${cur.id}`, out), "Rate saved.");
      else await run(() => api("POST", "number-provider-rates", { ...out, provider_id: p.id, number_type: type }), "Rate saved.");
      close(); paint();
    }) }, `Apply to ${numTypeLabel(type)}`)], { sub: "Blank = the provider's default rate." });
  };
  await paint();
  drawer(`Rates by type — ${p.name}`, body, [], { wide: true, sub: "Stocking a number of a type starts from its rate here, then from the provider's defaults." });
}

function nmPay(r, reload) {
  const f = form([
    { type: "heading", label: "Payment" },
    { name: "kind", label: "Type", type: "select", options: [["payment", "Payment (money you sent)"], ["adjust", "Correction (+ or -)"]],
      help: "A correction may be negative, to take back a payment recorded by mistake." },
    { name: "amount", label: "Amount", type: "money", required: true, placeholder: "100.00" },
    { type: "heading", label: "Details" },
    { name: "reference", label: "Reference", placeholder: "WIRE-2026-00123", help: "The bank or wallet reference, shown on the statement." },
    { name: "note", label: "Note", placeholder: "Why this correction" },
  ], { kind: "payment" });
  const close = drawer(`Record payment — ${r.provider_name}`, f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
    await run(() => api("POST", "number-providers/payments", { provider_id: r.provider_id, ...f.read() }), "Payment recorded.");
    close(); reload();
  }) }, "Record")], { sub: "Accounting only: it never blocks a call." });
}

async function nmStatement(r) {
  const res = await GET(`number-providers/payments?provider_id=${r.provider_id}`);
  drawer(`Statement — ${r.provider_name}`, table([
    { label: "When", render: (e) => fmtTime(e.at), plain: true },
    { label: "What", render: (e) => (e.type === "payment" ? (e.kind === "adjust" ? "Correction" : "Payment") : `Cost: ${ORDER_LABEL[e.kind] || e.kind} ${phoneNum(e.reference)}`) },
    { label: "Amount", num: true, render: (e) => nmProfit(e.amount) },
    { label: "Note", cls: "wrap", render: (e) => h("span", { class: "muted" }, [e.type === "payment" ? e.reference : "", e.note].filter(Boolean).join(" · ")) },
  ], res.entries, { emptyTitle: "No entries yet." }), [], { wide: true });
}

/* nmProviderDetail: one provider's record page: its numbers, stock and IPs. */
async function nmProviderDetail(root, p) {
  const editable = can("numbers", "edit"), money = !hidePrices();
  if (state.head) state.head.hidden = true;
  const reload = () => nmProviderDetail(root, p);
  const shell = detailShell({
    back: { href: "#/number-providers", label: "All providers" }, title: p.name,
    status: p.enabled ? nmBadge("ok", "ON") : nmBadge("", "OFF"),
    sub: p.note || "Numbers stocked under this provider. Select rows to list, unlist or change prices.",
    metas: [{ label: "IPs", value: p.ips || "none" }, { label: "Numbers", value: fmtInt(p.number_count) }, { label: "Active", value: fmtInt(p.active_count), tone: "ok" },
      { label: "Available", value: fmtInt(p.available_count) }, p.sms_only ? { label: "Use", value: "SMS only" } : null],
    actions: editable ? [h("button", { class: "btn", type: "button", onclick: () => nmProviderRates(p) }, "Rates by type"),
      h("button", { class: "btn", type: "button", onclick: () => nmProviderEdit(p, () => pageNumberProviders(root)) }, icon("l-edit"), "Edit"),
      h("button", { class: "btn primary", type: "button", onclick: () => nmStock(p, reload) }, icon("plus"), "Add numbers")] : null,
    body: h("div"),
  });
  const slot = h("div");
  root.replaceChildren(shell.el, slot);
  await listPage(slot, {
    path: "numbers/inventory", params: { provider_id: p.id }, screen: "numbers", columnsKey: "number-provider-stock", headActions: false,
    searchHint: "Search numbers…",
    facets: [{ label: "Available", params: { status: "available" } }, { label: "Active", params: { status: "active" } }, { label: "Reserved", params: { status: "reserved" } }],
    columns: [
      { label: "Number", key: "number", render: (n) => h("span", { class: "mono" }, phoneNum(n.number)) },
      { label: "Type", key: "number_type", render: (n) => h("span", { class: "mono" }, String(n.number_type || "").toUpperCase()) },
      { label: "Status", key: "status", render: (n) => nmStatus(n.status) },
      { label: "Holder", key: "customer_name", render: (n) => n.customer_name || nmDash() },
      { label: "Sell setup", key: "setup_price", num: true, render: (n) => fmtMoney(n.setup_price) },
      { label: "Sell monthly", key: "monthly_price", num: true, render: (n) => fmtMoney(n.monthly_price) },
      { label: "Sell /min", key: "minute_price", num: true, render: (n) => fmtRate(n.minute_price) },
      money ? { label: "Buy /min", key: "minute_cost", num: true, render: (n) => fmtRate(n.minute_cost) } : null,
      { label: "Country", key: "country", render: (n) => n.country || nmDash() },
      { label: "Starts", key: "next_bill_on", render: (n) => (n.next_bill_on ? fmtDate(n.next_bill_on) : nmDash()) },
      { label: "Listed", key: "listed", render: (n) => (n.listed ? nmBadge("ok", "LISTED") : nmBadge("", "UNLISTED")) },
    ],
    onRow: editable ? (r, load) => nmEditNumber(r, load) : null,
    batch: editable ? { fields: [
      { name: "listed", label: "For sale in the portal", type: "bool" },
      { name: "setup_price", label: "Sell setup", type: "money" },
      { name: "monthly_price", label: "Sell monthly", type: "money" },
      { name: "minute_price", label: "Sell /min", type: "money" },
      { name: "country", label: "Country" },
    ] } : null,
    emptyTitle: "No numbers under this provider yet", emptyText: "Use Add numbers to stock them.",
  });
}

function nmStock(p, reload) {
  const money = !hidePrices();
  const ph = (k) => String(Number(p[k] || 0));
  const f = form([
    { type: "heading", label: "Numbers" },
    { name: "numbers", label: "Numbers", type: "textarea", required: true, placeholder: "18005550001\n18005550002", help: "One per line, with country code." },
    { name: "number_type", label: "Type", type: "select", options: NUM_TYPES, help: "The provider's rate for this type, where set, is the default." },
    { name: "country", label: "Country", placeholder: "United States" },
    { name: "area_code", label: "Area code", help: "Optional. Customers can search by it." },
    { name: "kyc_required", label: "Category", type: "select", options: [["0", "Non-KYC"], ["1", "KYC"]], help: "KYC numbers wait for staff to approve the buyer." },
    { name: "listed", label: "Availability", type: "select", options: [["1", "Listed for sale"], ["0", "Unlisted"]], help: "Unlisted numbers can only be assigned by staff." },
    { type: "heading", label: "Initial billing — one-time at purchase" },
    { name: "setup_price", label: "Sell setup (customer)", type: "money", placeholder: ph("setup_price") },
    money ? { name: "setup_cost", label: "Buy setup (our cost)", type: "money", placeholder: ph("setup_cost") } : null,
    { type: "heading", label: "Recurring billing — monthly rental" },
    { name: "monthly_price", label: "Sell monthly (customer)", type: "money", placeholder: ph("monthly_price") },
    money ? { name: "monthly_cost", label: "Buy monthly (our cost)", type: "money", placeholder: ph("monthly_cost") } : null,
    { type: "heading", label: "Usage billing — per-minute (inbound)" },
    { name: "minute_price", label: "Sell /min (customer)", type: "money", placeholder: ph("minute_price") },
    money ? { name: "minute_cost", label: "Buy /min (our cost)", type: "money", placeholder: ph("minute_cost") } : null,
  ], { number_type: "local", kyc_required: "0", listed: "1" });
  const close = drawer(`Add numbers — ${p.name}`, f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
    const v = f.read();
    v.kyc_required = v.kyc_required === "1"; v.listed = v.listed === "1";
    const res = await run(() => api("POST", `number-providers/${p.id}/stock`, v));
    toast(res.message); close(); reload();
  }) }, "Stock numbers")], { sub: "Blank prices take the provider's rate for the type, then its default." });
}

// ================================================================== Custom pricing

async function pageNumberPricing(root) {
  await lookups();
  const editable = can("numbers", "edit");
  const provs = (await GET("number-providers/summary").catch(() => ({ rows: [] }))).rows;
  let cust = hashParam("customer") || "";
  nmHead("Custom pricing", "Per-customer prices — highest priority, above the number's own price and the provider default.");
  const ovr = h("div"), list = h("div"), allSlot = h("div");
  const pick = h("select", { "aria-label": "Customer", onchange: () => { cust = pick.value; loadCust(); } },
    h("option", { value: "" }, "Select a customer…"), (state.lk.customers || []).map((c) => h("option", { value: c.id, selected: String(c.id) === cust || null }, `${c.name} (#${c.id})`)));
  const pickEl = typeof picker === "function" ? picker(pick, { label: "Customer", placeholder: "Search customers…" }) : pick;
  root.replaceChildren(h("div", { class: "grid" },
    nmCard("Customer", "Pick a customer to view and set their number prices.", null, h("div", { class: "card-body nm-pick" }, pickEl)),
    ovr, list, nmSec("All custom prices", "Every per-customer override across all customers."), allSlot));
  const scopeLabel = (o) => (o.scope === "all" ? "All this customer's numbers" : o.scope === "provider" ? `Provider: ${o.provider_name}`
    : o.scope === "type" ? `${numTypeLabel(o.number_type)}${o.provider_name ? " · " + o.provider_name : ""}` : `Number ${phoneNum(o.number)}`);
  const pr = (v, d = 2) => (v == null ? h("span", { class: "faint" }, "list") : fmtMoney(v, d));
  let refresh, reloadAll;
  const cols = (withCust) => [
    withCust ? { label: "Customer", key: "customer_name" } : null,
    { label: "Scope", key: "scope", render: scopeLabel, plain: !withCust },
    { label: "Setup", key: "setup_price", num: true, render: (o) => pr(o.setup_price) },
    { label: "Monthly", key: "monthly_price", num: true, render: (o) => pr(o.monthly_price) },
    { label: "Conn.", key: "connect_price", num: true, render: (o) => pr(o.connect_price, 4) },
    { label: "Sell/min", key: "minute_price", num: true, render: (o) => pr(o.minute_price, 4) },
    { label: "Cur", key: "cur", render: () => h("span", { class: "mono muted" }, MONEY.code) },
    { label: "Note", key: "note", cls: "wrap", render: (o) => h("span", { class: "muted" }, o.note) },
  ];
  const acts = editable ? () => [
    { label: "Edit", icon: "l-edit", run: (o) => nmPriceEdit(o.customer_id, o, provs, refresh) },
    { label: "Remove", icon: "l-trash", tone: "crit", run: async (o) => {
      if (!await confirmBox("Remove this price?", "The customer pays the list price again for these numbers.", "Remove", true)) return;
      await run(() => api("DELETE", `number-prices/${o.id}`), "Price override removed."); refresh();
    } }] : null;
  const loadCust = async () => {
    if (!cust) { ovr.replaceChildren(); return; }
    const res = await GET(`number-prices/all?customer_id=${cust}`);
    const name = nameIn(state.lk.customers, Number(cust));
    ovr.replaceChildren(nmCard(`Overrides — ${name}`, "Blank part = list price for that part.",
      editable ? h("button", { class: "btn primary", type: "button", onclick: () => nmPriceEdit(Number(cust), null, provs, refresh) }, icon("plus"), "Add override") : null,
      table(cols(false), res.rows, { actions: acts && acts(), emptyTitle: "No overrides", emptyText: "This customer pays list price. Add one to negotiate a rate." })));
  };
  const loadList = async () => {
    const lp = await GET("number-prices/list");
    list.replaceChildren(nmCard("List prices (for reference)", "The cheapest available number of each type.", null,
      table([{ label: "Type", render: (x) => numTypeLabel(x.number_type), plain: true }, { label: "Setup from", num: true, render: (x) => fmtMoney(x.setup_from) },
        { label: "Monthly from", num: true, render: (x) => fmtMoney(x.monthly_from) }, { label: "Per min from", num: true, render: (x) => fmtRate(x.minute_from) },
        { label: "Available", num: true, render: (x) => fmtInt(x.available) }], lp.rows, { emptyTitle: "No numbers for sale right now" })));
  };
  refresh = () => Promise.all([loadCust(), loadList(), reloadAll && reloadAll()]);
  await Promise.all([loadCust(), loadList()]);
  reloadAll = await localList(allSlot, { key: "number-prices-all", columns: cols(true), fetch: async () => (await GET("number-prices/all")).rows, searchHint: "Search customers…",
    search: (o) => [o.customer_name, scopeLabel(o), o.note].join(" "),
    chips: [{ label: "All numbers", test: (o) => o.scope === "all" }, { label: "Provider", test: (o) => o.scope === "provider" }, { label: "Type", test: (o) => o.scope === "type" }, { label: "One number", test: (o) => o.scope === "number" }],
    actions: acts, emptyTitle: "No custom prices yet", emptyText: "Pick a customer above and add an override to negotiate a rate." });
}

async function nmPriceEdit(custID, o, provs, reload) {
  const nums = (await GET(`numbers/inventory?customer_id=${custID}&limit=1000`).catch(() => ({ rows: [] }))).rows;
  const v = o ? { ...o } : { scope: "all" };
  for (const k of ["setup_price", "monthly_price", "minute_price", "connect_price"]) v[k] = v[k] == null ? "" : String(Number(v[k]));
  const f = form([
    { type: "heading", label: "Applies to" },
    { name: "scope", label: "Applies to", type: "select", options: [["all", "All this customer's numbers"], ["provider", "All numbers from a provider"], ["type", "A number type"], ["number", "One specific number"]],
      help: "The narrowest match wins: one number, then a type, then a provider, then all numbers." },
    { name: "provider_id", label: "Provider", type: "select", int: true, search: true, options: [["", "Select a provider…"], ...provs.map((p) => [p.id, p.name])] },
    { name: "number_type", label: "Number type", type: "select", options: NUM_TYPES },
    { name: "did_id", label: "Number", type: "select", int: true, search: true, options: [["", nums.length ? "Select a number…" : "This customer holds no numbers"], ...nums.map((n) => [n.id, `${phoneNum(n.number)} (${numTypeLabel(n.number_type)})`])] },
    { type: "heading", label: "Prices (blank = inherit)" },
    { name: "setup_price", label: "Setup", type: "money", placeholder: "blank = inherit" },
    { name: "monthly_price", label: "Monthly", type: "money", placeholder: "blank = inherit" },
    { name: "minute_price", label: "Sell per minute", type: "money", placeholder: "blank = inherit" },
    { name: "connect_price", label: "Connection fee", type: "money", placeholder: "blank = inherit", help: "Charged once per answered incoming call." },
    { type: "heading", label: "Note" },
    { name: "note", label: "Note", placeholder: "e.g. agreed 2026-10 contract", help: "For staff only." },
  ], v);
  const sync = () => {
    const sc = f.inputs.scope.value;
    f.inputs.provider_id.closest("label").hidden = sc !== "provider" && sc !== "type";
    f.inputs.provider_id.options[0].textContent = sc === "type" ? "Any provider" : "Select a provider…";
    f.inputs.number_type.closest("label").hidden = sc !== "type";
    f.inputs.did_id.closest("label").hidden = sc !== "number";
  };
  f.inputs.scope.addEventListener("change", sync); sync();
  const close = drawer(o ? "Edit price override" : "Add price override", f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
    const out = { ...f.read(), customer_id: custID };
    for (const k of ["setup_price", "monthly_price", "minute_price", "connect_price"]) if (out[k] === "") out[k] = null;
    if (o) await run(() => api("PATCH", `number-prices/${o.id}`, out), "Price override saved.");
    else await run(() => api("POST", "number-prices", out), "Price override saved.");
    close(); reload();
  }) }, "Save")], { sub: nameIn(state.lk.customers, custID) });
}

// ================================================================== Number KYC

const KYC_WAIT = { none: "Customer has not submitted", rejected: "Rejected — customer can resubmit", submitted: "Awaiting your decision below", approved: "KYC approved — activate the number" };

async function pageKyc(root) {
  const editable = can("numbers", "edit");
  const d = await GET("kyc");
  const reload = () => pageKyc(root);
  const pending = d.submissions.filter((x) => x.status === "submitted");
  nmHead("Number KYC", `${pending.length} awaiting a decision · ${d.reserved_pending.length} number(s) reserved`);
  const activate = (r) => {
    const approved = r.kyc_status === "approved";
    const f = form([{ type: "heading", label: approved ? "Activation" : "Waiver" }, { name: "note", label: "Reason (optional)", type: "textarea", placeholder: approved ? "Anything to note" : "Why this number is being activated without KYC",
      help: approved ? "Their identity is approved; the number goes live and its monthly billing starts." : "This waives the identity check and is recorded as a KYC waiver, not an approval." }]);
    const close = drawer(approved ? "Activate number" : "Activate without KYC", f.el,
      [h("button", { class: "btn primary", onclick: busy(async () => {
        const res = await run(() => api("POST", `numbers/${r.id}/action`, { action: "activate", note: f.read().note }));
        toast(res.message); close(); reload();
      }) }, approved ? "Activate" : "Waive & activate")], { sub: `${phoneNum(r.number)} · ${r.customer_name}` });
  };
  const reject = (sub) => {
    const f = form([{ type: "heading", label: "Decision" }, { name: "note", label: "Reason", type: "textarea", required: true, placeholder: "Why the submission was not approved", help: "Shown to the customer, who can fix it and submit again." }]);
    const close = drawer("Reject KYC", f.el, [h("button", { class: "btn danger", onclick: busy(async () => {
      const note = f.read().note;
      await run(() => api("POST", `kyc/${sub.customer_id}/decide`, { decision: "reject", note }), "KYC rejected.");
      close(); reload();
    }) }, "Reject KYC")], { sub: sub.customer_name });
  };
  const parts = [];
  if (d.reserved_pending.length) {
    parts.push(nmCard("Reserved — awaiting KYC", `${d.reserved_pending.length} number(s) held, not yet live`, null, table([
      { label: "Number", render: (r) => h("span", { class: "mono" }, phoneNum(r.number)) },
      { label: "Type", render: (r) => h("span", { class: "mono" }, String(r.number_type || "").toUpperCase()) },
      { label: "Customer", render: (r) => h("span", {}, h("b", {}, r.customer_name), h("span", { class: "muted" }, `  ${r.email}`)) },
      { label: "KYC status", render: (r) => nmKycBadge(r.kyc_status) },
      { label: "Why it is held", render: (r) => h("span", { class: "muted" }, KYC_WAIT[r.kyc_status] || "—") },
      { label: "Paid", render: (r) => (r.paid ? nmBadge("ok", "PAID") : nmBadge("", "GIVEN BY STAFF")) },
      { label: "Reserved", render: (r) => (r.reserved_at ? fmtTime(r.reserved_at) : nmDash()) },
    ], d.reserved_pending, { actions: editable ? [
      { label: "Nudge", show: (r) => r.kyc_status === "none" || r.kyc_status === "rejected", run: busy(async (r) => { const x = await run(() => api("POST", `kyc/${r.customer_id}/nudge`, {})); toast(x.message); }) },
      { label: "Activate", tone: "brand", run: (r) => activate(r) }] : null })));
  }
  const subSlot = h("div");
  parts.push(nmSec("Submissions", `${d.submissions.length} total. Approving a submission activates the numbers that customer holds reserved now; numbers bought later wait for you again.`), subSlot);
  root.replaceChildren(h("div", { class: "grid" }, ...parts));
  localList(subSlot, { key: "kyc-submissions", fetch: async () => d.submissions, searchHint: "Search customers…",
    search: (x) => [x.customer_name, x.email, x.business_name, x.use_case].join(" "),
    chips: [{ label: "Submitted", test: (x) => x.status === "submitted" }, { label: "Approved", test: (x) => x.status === "approved" }, { label: "Rejected", test: (x) => x.status === "rejected" }],
    columns: [
      { label: "Customer", key: "customer_name", render: (x) => h("div", {}, h("b", {}, x.customer_name), h("div", { class: "muted small" }, x.email)) },
      { label: "Status", key: "status", render: (x) => nmKycBadge(x.status) },
      { label: "Use case", key: "use_case", cls: "wrap", render: (x) => x.use_case || nmDash() },
      { label: "Business", key: "business_name", cls: "wrap", render: (x) => h("div", { class: "nm-biz" }, h("b", {}, x.business_name || "—"),
        x.business_details ? h("div", { class: "muted small" }, x.business_details) : null,
        x.contact ? h("div", { class: "muted small" }, x.contact) : null,
        (x.documents || []).map((doc) => h("a", { class: "nm-doc", href: `/api/kyc/documents/${doc.id}`, target: "_blank", rel: "noreferrer" },
          icon("l-list"), doc.original_name, h("span", { class: "faint" }, ` ${Math.max(1, Math.round(doc.size_bytes / 1024))} KB`)))) },
      { label: "Reserved", key: "reserved_numbers", num: true, render: (x) => h("b", {}, fmtInt(x.reserved_numbers)) },
      { label: "Submitted", key: "submitted_at", render: (x) => (x.submitted_at ? fmtTime(x.submitted_at) : nmDash()) },
      { label: "Note", key: "decision_note", cls: "wrap", render: (x) => (x.decision_note ? h("span", { class: "muted" }, x.decision_note) : x.reviewed_by && x.status !== "submitted" ? h("span", { class: "muted" }, `by ${x.reviewed_by}`) : nmDash()) },
    ],
    actions: editable ? () => [
      { label: "Approve", tone: "ok", show: (x) => x.status === "submitted", run: busy(async (x) => {
        const res = await run(() => api("POST", `kyc/${x.customer_id}/decide`, { decision: "approve" }));
        toast(res.message); reload();
      }) },
      { label: "Reject", tone: "crit", show: (x) => x.status === "submitted", run: (x) => reject(x) }] : null,
    emptyTitle: "No KYC submissions", emptyText: "Customers submit KYC from My numbers when they hold a KYC number." });
}

// IVR and voicemail: the pages themselves are shared with the customer portal (ivr.js)
const nmIvrCtx = () => ({ api: (m, p, b) => api(m, p, b), base: "/api/", portal: false, edit: can("numbers", "edit"), customers: (state.lk && state.lk.customers) || [], shell: state.head,
  tabLabel: (id, name) => setTabLabel(`ivr?id=${id}`, name),
  head: { title: (t) => state.head?.setTitle?.(t), sub: (t) => state.head?.setSub?.(t), badges: (...b) => state.head?.setBadges?.(...b), right: (...r) => state.head?.setRight?.(...r) } });
async function pageIvr(root) { await acsIvr.page(root, nmIvrCtx()); }
async function pageVoicemail(root) { await acsIvr.voicemail(root, nmIvrCtx()); }
