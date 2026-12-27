/* Customer portal: My Numbers (with KYC) and Buy Number. Uses the kit in core.js; papi/PGET, kpi, kstrip and listView come from core.js; the portal tiles and list view are defined below. */
"use strict";

const PN_TYPES = { local: "Local / DID", tollfree: "Toll-Free", mobile: "Mobile", national: "National", other: "Other" };
const PN_STATUS = { active: ["ok", "ACTIVE"], reserved: ["warn", "RESERVED"], suspended: ["err", "PAUSED"], blocked: ["err", "BLOCKED"], available: ["info", "AVAILABLE"] };
const PN_KYC = { approved: ["ok", "APPROVED"], submitted: ["info", "UNDER REVIEW"], rejected: ["err", "REJECTED"], none: ["", "NOT SENT"] };
const pnBadge = ([tone, label], title) => h("span", { class: "badge nodot " + (tone || ""), title: title || null }, label);
const pnDash = () => h("span", { class: "faint" }, "—");
const pnCtx = (ctx) => ctx || { title() {}, sub() {}, actions() {}, badge() {} };
function pnCard(title, sub, right, ...body) {
  return h("div", { class: "card" },
    h("div", { class: "card-head" }, h("div", {}, h("h2", {}, title), sub ? h("div", { class: "sub" }, sub) : null), h("div", { class: "spacer" }), right || null), ...body);
}
/* Portal kit pieces. portal.js keeps its own kpi/kstrip/listView private, so these are the same look for the number, SMS and eSIM pages. */
function pnKpi(label, value, sub, tone, o = {}) {
  const missing = value === null || value === undefined || value === "";
  let val = value, unit = null;
  const m = typeof val === "string" ? val.match(/^(-?)(\d+)(\.\d+)? ([A-Z]{3})$/) : null;
  if (m) { val = m[1] + Number(m[2]).toLocaleString("en-US") + (m[3] || ""); unit = m[4]; }
  return h(o.href ? "a" : "div", { class: "ktile", href: o.href || null, title: o.hint || null },
    h("div", { class: "k-top" }, h("span", { class: "k-label" }, label)),
    h("div", { class: "k-val" }, missing ? h("span", { class: "k-na" }, "Not available") : [h("b", { class: tone || "" }, val), unit ? h("small", {}, unit) : null,
      sub ? h("small", { class: "k-sub" }, sub) : null]),
    o.caption ? h("span", { class: "k-cap" }, o.caption) : null);
}
const pnStrip = (...tiles) => h("div", { class: "kgrid kstrip" }, tiles.flat().filter(Boolean));
const pnCardHead = (title, right) => h("div", { class: "card-head" }, h("h2", {}, title), h("div", { class: "spacer" }), right || null);
/* pnListView: a paged portal table card (search, chips, Refresh, Rows pager); rows come from a portal endpoint page by page. */
function pnListView(root, o) {
  const sizeKey = "acs-portal-rows-" + o.endpoint.replace(/[^a-z]/gi, "") + (o.colKey || "");
  let size = Number(localStorage.getItem(sizeKey)) || o.pageSize || 50;
  let offset = 0, chip = (o.chips || [])[0]?.key || "", q = "";
  const host = h("div");
  const tiles = o.tiles ? h("div") : null;
  const draw = (res, err) => {
    host.replaceChildren(table(o.columns, err ? [] : (res ? res.rows : null), {
      card: true, columnsKey: "portal-" + o.endpoint.replace(/\W/g, "") + (o.colKey || ""), onRow: o.onRow, actions: o.actions,
      error: err || null, onRetry: load, emptyTitle: o.empty || "No records", emptyText: o.emptyHint || "",
      toolbar: {
        search: o.search ? { value: q, placeholder: o.search, onInput: (v) => { q = v.trim(); offset = 0; load().then(() => {
          const i = host.querySelector(".tsearch input"); if (i) { i.focus(); i.setSelectionRange(i.value.length, i.value.length); } }); } } : null,
        chips: (o.chips || []).map((c) => ({ label: c.label, on: c.key === chip, onClick: () => { chip = c.key; offset = 0; load(); } })),
        right: o.right || null,
        onRefresh: () => load(),
      },
      pager: { offset, size, total: res ? (res.total ?? res.rows.length) : 0, onPage: (n) => { offset = n; load(); },
        onSize: (n) => { size = n; localStorage.setItem(sizeKey, String(n)); offset = 0; load(); }, sizes: [25, 50, 100, 200] },
    }));
  };
  async function load() {
    const p = new URLSearchParams(o.params ? o.params(chip) : {});
    if (q) p.set("q", q);
    p.set("limit", size); p.set("offset", offset);
    let res;
    try { res = await PGET(`${o.endpoint}?${p}`); } catch (e) { draw(null, e); return; }
    if (tiles) tiles.replaceChildren(pnStrip(o.tiles(res)));
    draw(res);
  }
  draw(null);
  root.replaceChildren(...[tiles, host].filter(Boolean));
  return { load };
}
const pnDest = (r) => (r.dest_type === "sip" ? `SIP user ${r.sip_account}` : r.dest_type === "ivr" ? `IVR: ${r.ivr || "deleted"}` : r.dest_type === "ip" ? `IP ${r.forward_ip}` : r.dest_type === "forward" ? `Phone ${phoneNum(r.forward_to)}` : null);

// ------------------------------------------------------------------ My Numbers

async function portalNumbersPage(root, ctx) {
  ctx = pnCtx(ctx);
  const [mine, kyc] = await Promise.all([PGET("numbers"), PGET("kyc")]);
  const reload = () => portalNumbersPage(root, ctx);
  const sum = mine.summary || {};
  const anyReserved = mine.rows.some((r) => r.status === "reserved") || kyc.reserved > 0;
  const noDest = mine.rows.filter((r) => r.status === "active" && !pnDest(r)).length;
  ctx.sub("The numbers you hold, where their calls go and what they cost each month.");
  ctx.actions(h("a", { class: "btn primary", href: "#/buy-number" }, icon("plus"), "Buy a number"));
  const cols = [
    { label: "Number", key: "number", render: (r) => h("span", { class: "mono" }, phoneNum(r.number)) },
    { label: "Type", key: "number_type", hideBelow: "xxl", render: (r) => h("span", { class: "mono" }, String(r.number_type || "").toUpperCase()) },
    { label: "Status", key: "status", render: (r) => pnBadge(PN_STATUS[r.status] || ["", r.status]) },
    { label: "Calls go to", key: "dest", render: (r) => pnDest(r) || h("span", { class: "bad" }, "Not set: calls are refused") },
    { label: "Failover", key: "failover_to", hideBelow: "xxl", render: (r) => (r.failover_to ? h("span", { class: "mono" }, phoneNum(r.failover_to)) : pnDash()) },
    { label: "Texting", key: "sms_enabled", render: (r) => (r.sms_enabled ? pnBadge(["ok", "TEXTING"]) : h("span", { class: "muted" }, "Calls only")) },
    { label: "Monthly", key: "monthly_price", num: true, render: (r) => h("span", {}, fmtMoney(r.monthly_price), r.price_overridden ? [" ", pnBadge(["ok", "YOUR PRICE"], "A price agreed for your account")] : null) },
    { label: "Incoming / min", key: "minute_price", num: true, render: (r) => (Number(r.minute_price) ? fmtRate(r.minute_price) : "Free") },
    { label: "Per call", key: "connect_price", num: true, hideBelow: "xl", render: (r) => (Number(r.connect_price) ? fmtMoney(r.connect_price, 4) : pnDash()) },
    { label: "Next bill", key: "next_bill_on", render: (r) => (r.next_bill_on ? fmtDate(r.next_bill_on) : r.status === "reserved" ? h("span", { class: "muted" }, "after approval") : pnDash()) },
  ];
  const giveBack = async (r) => {
    const reserved = r.status === "reserved";
    const text = reserved ? "The number goes back. It was never activated, so what you paid for it goes back to your balance."
      : "You stop getting its calls and lose the number. Money already paid is not returned.";
    if (!await confirmBox(`Give back ${phoneNum(r.number)}?`, text, "Give back", true, reserved ? { impact: ["Refunded to your balance"] } : { impact: ["This cannot be undone"], phrase: String(r.number) })) return;
    await run(() => papi("POST", `numbers/${r.id}/release`, {}), "Number given back."); reload();
  };
  let q = "", chip = 0;
  const CHIPS = [["All", () => true], ["Active", (r) => r.status === "active"], ["Reserved", (r) => r.status === "reserved"], ["No destination", (r) => !pnDest(r)], ["Texting", (r) => !!r.sms_enabled]];
  const slot = h("div");
  const paint = () => {
    const match = (r) => !q || `${r.number} ${r.number_type} ${pnDest(r) || ""}`.toLowerCase().includes(q.toLowerCase());
    const rows = mine.rows.filter((r) => match(r) && CHIPS[chip][1](r));
    slot.replaceChildren(table(cols, rows, {
      card: true, columnsKey: "portal-my-numbers",
      toolbar: { search: { value: q, placeholder: "Search numbers", onInput: (v) => {
        q = v; paint();
        const i = slot.querySelector(".tsearch input"); if (i) { i.focus(); i.setSelectionRange(i.value.length, i.value.length); }
      } },
      chips: CHIPS.map(([label, test], i) => ({ label, count: mine.rows.filter((r) => match(r) && test(r)).length, on: chip === i, onClick: () => { chip = i; paint(); } })),
      onRefresh: reload },
      actions: [
        { label: "Forwarding", icon: "l-external", show: (r) => ["active", "suspended", "reserved"].includes(r.status), run: (r) => setDestination(r, mine.sip_accounts, mine.ivrs || [], reload) },
        { label: "Give back", tone: "crit", run: giveBack }],
      emptyTitle: q || chip ? "Nothing matches" : "You don't hold any numbers yet",
      emptyText: q || chip ? "Clear the search or pick All." : "Buy your first number to receive calls.",
    }));
  };
  paint();
  root.replaceChildren(h("div", { class: "grid" },
    pnStrip(
      pnKpi("Numbers held", fmtInt(sum.held || 0), null, null, { caption: `${fmtInt(sum.active || 0)} active` }),
      pnKpi("Monthly total", fmtMoney(sum.monthly || 0), null, null, { caption: "recurring, per month" }),
      pnKpi("No destination", fmtInt(noDest), null, noDest ? "warn" : "", { caption: noDest ? "calls to these are refused" : "every active number is set" }),
      pnKpi("Balance", fmtMoney(mine.balance || 0), null, null, { href: "#/billing", caption: "monthly fees come from here" })),
    anyReserved || kyc.status !== "none" ? pnKycCard(kyc, reload) : null,
    slot,
    pnCard("Recent orders", "Purchases, monthly fees and money back", null, portalNumberHistory())));
}

function pnKycCard(kyc, reload) {
  const st = kyc.status || "none";
  const text = st === "approved" ? "Your identity is verified. Our team activates each KYC number you buy; it works once activated."
    : st === "rejected" ? `Your submission was not approved${kyc.submission && kyc.submission.decision_note ? ": " + kyc.submission.decision_note : "."} You can send it again.`
      : st === "submitted" ? "Your submission is under review. Reserved numbers start working once approved."
        : "A KYC number is paid for and reserved; it carries calls only after our team checks who you are. Add a document and send the form.";
  const open = st === "none" || st === "rejected";
  const docs = h("div", { class: "pn-docs" }, (kyc.documents || []).map((d) => h("div", { class: "pn-doc" },
    h("a", { href: `/api/portal/kyc/documents/${d.id}`, target: "_blank", rel: "noreferrer" }, d.original_name),
    h("span", { class: "faint" }, `${Math.max(1, Math.round(d.size_bytes / 1024))} KB`), h("div", { class: "spacer" }),
    open ? h("button", { class: "btn xs danger", onclick: busy(async () => { await run(() => papi("DELETE", `kyc/documents/${d.id}`), "Document removed."); reload(); }) }, "Remove") : null)));
  const file = h("input", { type: "file", hidden: true, accept: ".pdf,.jpg,.jpeg,.png,.gif,.webp,.doc,.docx", onchange: async () => {
    const f = file.files[0]; file.value = "";
    if (!f) return;
    if (f.size > (kyc.max_mb || 10) * 1048576) { toast(`The file is larger than ${kyc.max_mb || 10} MB.`, true); return; }
    const data = await new Promise((ok, bad) => { const rd = new FileReader(); rd.onload = () => ok(String(rd.result)); rd.onerror = () => bad(rd.error); rd.readAsDataURL(f); });
    await run(() => papi("POST", "kyc/documents", { name: f.name, data }), "Document added.");
    reload();
  } });
  return pnCard("Identity verification (KYC)", "Some numbers can only be activated once your identity and use case are verified.", pnBadge(PN_KYC[st] || ["", st]),
    h("div", { class: "pn-kyc" }, h("p", {}, text),
      open ? [h("div", { class: "field-label small muted" }, "Supporting documents (required)"), docs,
        (kyc.documents || []).length < (kyc.max_files || 10) ? h("button", { class: "pn-drop", type: "button", onclick: () => file.click() }, icon("l-upload"), `Add a document — ${kyc.types || "PDF, JPG, PNG"}, up to ${kyc.max_mb || 10} MB`) : null, file,
        h("div", {}, h("button", { class: "btn primary", onclick: () => pnKycSubmit(kyc, reload) }, "Submit KYC"))] : docs));
}

function pnKycSubmit(kyc, reload) {
  if (!(kyc.documents || []).length) { toast("Add at least one document first, like an ID or a company registration.", true); return; }
  const s0 = kyc.submission || {};
  const f = form([
    { type: "heading", label: "Use" },
    { name: "use_case", label: "How will you use the number?", type: "textarea", required: true, placeholder: "e.g. inbound customer support for our online store",
      help: "Some countries let these numbers be used only for certain kinds of calls." },
    { type: "heading", label: "Business" },
    { name: "business_name", label: "Business name", placeholder: "Registered business name", help: "Leave empty if you are a private person." },
    { name: "business_details", label: "Business details", type: "textarea", required: true, placeholder: "What your business does, where it operates, registration info" },
    { type: "heading", label: "Contact" },
    { name: "contact", label: "Contact (email or phone)", placeholder: "Someone we can reach about this request", help: "Only used if we have a question about this request." },
  ], s0);
  const close = drawer("Submit KYC", f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
    await run(() => papi("POST", "kyc", f.read()), "KYC submitted for review."); close(); reload();
  }) }, "Submit KYC")], { sub: `${kyc.documents.length} document(s) attached. Our team reads this with your documents.` });
}

function portalNumberHistory() {
  const el = h("div", { class: "muted card-body" }, "Loading…");
  const LABEL = { buy: "Bought", renew: "Monthly fee", release: "Given back", suspend: "Paused", resume: "Working again", assign: "Given by your provider",
    activate: "Activated", block: "Blocked", unblock: "Unblocked", refund: "Money back", reserve: "Reserved" };
  PGET("number-orders").then((res) => el.replaceWith(table([
    { label: "When", render: (r) => fmtTime(r.created_at) },
    { label: "Number", render: (r) => h("span", { class: "mono" }, phoneNum(r.number)) },
    { label: "What", render: (r) => LABEL[r.action] || r.action },
    { label: "Amount", num: true, render: (r) => (Number(r.amount) && r.action !== "suspend" ? fmtMoney(r.amount) : "") },
  ], res.rows.slice(0, 50), { emptyTitle: "Nothing yet." }))).catch((e) => { el.textContent = e.message; });
  return el;
}

/* setDestination: where a number's calls go (SIP user, IVR, IP address or phone number) and a failover number. */
function setDestination(r, sips, ivrs, reload) {
  const now = ["forward", "ip", "ivr"].includes(r.dest_type) ? r.dest_type : "sip";
  // the IVR it goes to now can always stay, also when IVRs are switched off for customers
  if (now === "ivr" && r.ivr && !ivrs.some((x) => x.id === r.ivr_id)) ivrs = [...ivrs, { id: r.ivr_id, name: r.ivr, ready: true }];
  const f = form([
    { type: "heading", label: "Destination" },
    { name: "dest_type", label: "Calls go to", type: "select", options: [["sip", "My SIP user"], ivrs.length ? ["ivr", "An IVR"] : null, ["ip", "An IP address"], ["forward", "Another phone number"]].filter(Boolean),
      help: "A phone number is billed as a normal outgoing call at your price." },
    { name: "sip_account_id", label: "SIP user", type: "select", int: true, search: true, options: sips.map((x) => [x.id, x.name]) },
    acsIvr.destField(ivrs),
    { name: "forward_ip", label: "IP address", placeholder: "203.0.113.10:5060", help: "Your server or PBX. Add :port when it is not 5060." },
    { name: "forward_to", label: "Phone number", placeholder: "447700900123", help: "With country code." },
    { type: "heading", label: "Failover" },
    { name: "failover_to", label: "Failover number", placeholder: "447700900123", help: "Optional. Rings when the SIP user or IP address does not answer, is busy or offline, or when the IVR is switched off. Billed as an outgoing call." },
  ], { dest_type: now, sip_account_id: r.sip_account_id || (sips[0] && sips[0].id), ivr_id: r.ivr_id || "", forward_to: r.forward_to, forward_ip: r.forward_ip, failover_to: r.failover_to });
  acsIvr.destReady(f.inputs.ivr_id, ivrs, r.ivr_id);
  const sync = () => {
    const t = f.inputs.dest_type.value;
    f.inputs.sip_account_id.closest("label").hidden = t !== "sip";
    f.inputs.ivr_id.closest("label").hidden = t !== "ivr";
    f.inputs.forward_ip.closest("label").hidden = t !== "ip";
    f.inputs.forward_to.closest("label").hidden = t !== "forward";
    f.inputs.failover_to.closest("label").hidden = t === "forward";
  };
  f.inputs.dest_type.addEventListener("change", sync); sync();
  const close = drawer(`Forwarding ${phoneNum(r.number)}`, f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
    const v = f.read();
    if (v.dest_type === "forward") v.failover_to = "";
    if (v.dest_type !== "ivr") v.ivr_id = 0;
    await run(() => papi("PATCH", `numbers/${r.id}`, v), "Saved."); close(); reload();
  }) }, "Save")], { sub: sips.length ? "Where this number's calls ring." : "You have no SIP user. Use an IP address or a phone number, or ask for a SIP user." });
}

// ------------------------------------------------------------------ Buy Number

async function portalBuyNumberPage(root, ctx) {
  ctx = pnCtx(ctx);
  ctx.sub("Browse available DID and toll-free numbers and buy in one click. The monthly price is shown before you buy.");
  ctx.actions(h("a", { class: "btn", href: "#/numbers" }, "My numbers"));
  const buy = (r) => {
    const kycNum = !!r.kyc_required;
    const total = Number(r.setup_price) + Number(r.monthly_price);
    const close = drawer(`Buy ${phoneNum(r.number)}`, h("div", { class: "grid" },
      h("p", { class: "muted" }, kycNum
        ? "This is a KYC number: your payment is taken now and the number is reserved until our team verifies your identity (send it from My numbers)."
        : "The setup fee and the first month are charged now and the number works immediately."),
      h("dl", { class: "facts" },
        h("dt", {}, "Setup"), h("dd", {}, fmtMoney(r.setup_price)),
        h("dt", {}, "Monthly"), h("dd", {}, `${fmtMoney(r.monthly_price)} / month`),
        h("dt", {}, "Incoming calls"), h("dd", {}, Number(r.minute_price) ? `${fmtRate(r.minute_price)} / min` : "Free"),
        Number(r.connect_price) ? [h("dt", {}, "Per answered call"), h("dd", {}, fmtMoney(r.connect_price, 4))] : null,
        h("dt", {}, "Paid now"), h("dd", {}, h("b", {}, fmtMoney(total))))),
    [h("button", { class: "btn primary", onclick: busy(async () => {
      const res = await run(() => papi("POST", `numbers/${r.id}/buy`, {}));
      toast(res.message || "Number purchased. Now choose where its calls go.");
      close();
      location.hash = "#/numbers";
    }) }, `Pay ${fmtMoney(total)}`)], { sub: `${PN_TYPES[r.number_type] || r.number_type}${r.country ? " · " + r.country : ""}`, status: kycNum ? pnBadge(["warn", "KYC"]) : pnBadge(["ok", "INSTANT"]) });
    return close;
  };
  const cols = [
    { label: "Number", key: "number", render: (r) => h("span", { class: "mono" }, phoneNum(r.number)) },
    { label: "Type", key: "number_type", render: (r) => h("span", { class: "mono" }, String(r.number_type || "").toUpperCase()) },
    { label: "Country", key: "country", render: (r) => r.country || pnDash() },
    { label: "Setup", key: "setup_price", num: true, render: (r) => h("span", {}, fmtMoney(r.setup_price), r.price_overridden ? [" ", pnBadge(["ok", "YOUR PRICE"], "A price agreed for your account")] : null) },
    { label: "Monthly", key: "monthly_price", num: true, render: (r) => fmtMoney(r.monthly_price) },
    { label: "Per minute", key: "minute_price", num: true, render: (r) => (Number(r.minute_price) ? fmtRate(r.minute_price) : "Free") },
    { label: "KYC", key: "kyc_required", render: (r) => (r.kyc_required ? pnBadge(["warn", "KYC"], "Needs an identity check before it works") : pnBadge(["ok", "INSTANT"])) },
  ];
  const CH = [{ key: "", label: "All" }, { key: "instant", label: "Instant", p: { kyc: "0" } }, { key: "kyc", label: "KYC", p: { kyc: "1" } },
    { key: "local", label: "Local / DID", p: { type: "local" } }, { key: "tollfree", label: "Toll-Free", p: { type: "tollfree" } }, { key: "mobile", label: "Mobile", p: { type: "mobile" } }];
  const lv = pnListView(root, {
    endpoint: "numbers/available", search: "Search number", columns: cols, pageSize: 50, chips: CH,
    params: (c) => (CH.find((x) => x.key === c) || {}).p || {},
    tiles: (res) => [pnKpi("Available", fmtInt(res.total), null, null, { caption: "match your filters" }), pnKpi("Balance", fmtMoney(res.balance), null, null, { href: "#/billing", caption: "purchases are paid from here" }),
      pnKpi("Identity (KYC)", (PN_KYC[res.kyc_status] || ["", res.kyc_status])[1], null, res.kyc_status === "approved" ? "ok" : "", { caption: "needed for KYC numbers", href: "#/numbers" })],
    actions: [{ label: "Buy", run: (r) => buy(r) }],
    onRow: (r) => buy(r),
    empty: "No numbers available right now", emptyHint: "Try another filter, or check back later.",
  });
  await lv.load();
}

// IVR and voicemail: the pages themselves are shared with the staff panel (ivr.js)
const pnIvrCtx = (c) => ({ api: (m, p, b) => papi(m, p, b), base: "/api/portal/", portal: true, edit: true, customers: [], shell: c.head,
  head: { title: c.title, sub: c.sub, badges: c.badge, right: c.actions } });
async function portalIvrPage(root, ctx) { await acsIvr.page(root, pnIvrCtx(ctx)); }
async function portalVoicemailPage(root, ctx) { await acsIvr.voicemail(root, pnIvrCtx(ctx)); }
