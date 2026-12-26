/* Customer portal: SMS (Send, Inbox, Sent, Bulk sends, Sender names, Prices) and eSIM (Buy, My eSIMs).
   Uses the kit in core.js; papi/PGET, kpi, kstrip and listView come from portal.js at run time.
   Each section is a page function of its own (for the menu) and also a tab of the SMS / eSIM page. */
"use strict";

const pmBadge = (st) => {
  const map = { queued: ["warn", "SENDING"], sending: ["warn", "SENDING"], sent: ["ok", "SENT"], delivered: ["ok", "DELIVERED"], failed: ["err", "FAILED"],
    received: ["ok", "RECEIVED"], ready: ["ok", "READY"], pending: ["warn", "PREPARING"], refunded: ["", "REFUNDED"], approved: ["ok", "APPROVED"],
    rejected: ["err", "REJECTED"], running: ["info", "SENDING"], done: ["ok", "DONE"], cancelled: ["", "STOPPED"] };
  const [cls, label] = map[st] || ["", String(st || "").toUpperCase()];
  return h("span", { class: "badge nodot " + cls }, label);
};
const pmPlus = (n) => (n && /^\d+$/.test(n) ? "+" + n : n || "");
const pmCtx = (ctx) => ctx || { title() {}, sub() {}, actions() {}, badge() {} };
const pmTab = () => new URLSearchParams(location.hash.split("?")[1] || "").get("tab");
const pmOff = (what) => stateEmpty(`${what} is not available yet.`, "Ask support if you need it.");
const pmGB = (n) => (Number(n) >= 1024 ? `${Math.round(Number(n) / 102.4) / 10} GB` : `${fmtInt(n)} MB`);

/* Same part rules as the server: GSM 160 (153 per part when split), Unicode 70 (67). */
const PM_GSM = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà";
const PM_GSMX = "^{}\\[~]|€\f";
function pmParts(text) {
  text = (text || "").trim();
  let units = 0, ucs = false;
  for (const ch of text) {
    if (PM_GSM.includes(ch)) units += 1;
    else if (PM_GSMX.includes(ch)) units += 2;
    else { ucs = true; break; }
  }
  if (ucs) units = [...text].reduce((n, ch) => n + (ch.codePointAt(0) > 0xffff ? 2 : 1), 0);
  const [one, many] = ucs ? [70, 67] : [160, 153];
  return { ucs, units, parts: units === 0 ? 0 : units <= one ? 1 : Math.ceil(units / many) };
}

// ================================================================== SMS page (tabs)
async function portalSmsPage(root, ctx) {
  ctx = pmCtx(ctx);
  const [info, sum] = await Promise.all([PGET("sms/info"), PGET("sms/summary").catch(() => ({}))]);
  if (!info.enabled) { root.replaceChildren(pmOff("SMS")); return; }
  ctx.sub("Send texts from your numbers or an approved sender name, and read the texts sent to your numbers.");
  const strip = h("div");
  const paintStrip = (s) => strip.replaceChildren(pnStrip(
    pnKpi("Unread", fmtInt(s.unread || 0), null, s.unread ? "warn" : "", { caption: "texts to your numbers" }),
    pnKpi("Sent today", fmtInt(s.sent_today || 0), s.daily_limit ? `of ${fmtInt(s.daily_limit)}` : null, null, { caption: s.daily_limit ? "daily limit" : "no daily limit" }),
    pnKpi("Delivered, 30 days", s.sent_30d ? `${Math.round((s.delivered_30d / s.sent_30d) * 1000) / 10}%` : "—", null, null, { caption: `${fmtInt(s.delivered_30d || 0)} of ${fmtInt(s.sent_30d || 0)}` }),
    pnKpi("Spent, 30 days", fmtMoney(s.spent_30d || 0), null, null, { caption: "less refunds" })));
  paintStrip(sum);
  const again = async () => paintStrip(await PGET("sms/summary").catch(() => sum));
  const start = pmTab() || "send";
  const t = tabs([
    { key: "send", label: "Send", load: (el) => pmSend(el, info, sum, () => { again(); }) },
    { key: "inbox", label: "Inbox", count: sum.unread || null, load: (el) => pmInbox(el, info, again) },
    { key: "sent", label: "Sent", load: (el) => pmSent(el) },
    { key: "bulk", label: "Bulk sends", load: (el) => pmBulk(el, info, sum, again) },
    { key: "senders", label: "Sender names", load: (el) => pmSenders(el) },
    { key: "prices", label: "Prices", load: (el) => pmPrices(el) },
  ], start);
  root.replaceChildren(h("div", { class: "grid" }, strip, t.el));
}
/* Pages of their own, for when the menu lists them. */
async function portalSmsInboxPage(root, ctx) { const info = await pmInfo(root); if (info) { pmCtx(ctx).sub("Texts sent to your numbers."); await pmInbox(root, info, () => {}); } }
async function portalSmsSentPage(root, ctx) { if (await pmInfo(root)) { pmCtx(ctx).sub("Every text you sent, what it cost and whether it arrived."); await pmSent(root); } }
async function portalSmsBulkPage(root, ctx) { const info = await pmInfo(root); if (info) { pmCtx(ctx).sub("One text to many numbers at once."); await pmBulk(root, info, await PGET("sms/summary"), () => {}); } }
async function portalSmsSendersPage(root, ctx) { if (await pmInfo(root)) { pmCtx(ctx).sub("Names you can send texts from, like your company name. Each name is checked by our team first."); await pmSenders(root); } }
async function portalSmsPricesPage(root, ctx) { if (await pmInfo(root)) { pmCtx(ctx).sub("What one text part costs, by country."); await pmPrices(root); } }
async function pmInfo(root) {
  const info = await PGET("sms/info");
  if (!info.enabled) { root.replaceChildren(pmOff("SMS")); return null; }
  return info;
}

function pmFromSelect(info, sum) {
  return h("select", { "aria-label": "From" },
    h("option", { value: "" }, info.default_sender ? `Default (${info.default_sender})` : "Default sender"),
    info.numbers.length ? h("optgroup", { label: "Your numbers" }, info.numbers.map((n) => h("option", { value: n }, pmPlus(n)))) : null,
    (sum.sender_names || []).length ? h("optgroup", { label: "Your sender names" }, sum.sender_names.map((n) => h("option", { value: n }, n))) : null);
}
/* Same design as the Any Call portal. Two panes: the form (To, From, Message) on the left and,
   filling the rest, a phone preview with the sender, each number's country and price per part, and the
   estimated total. The server still sets and charges the real price (sms/quote, sms/send). */
let pmPriceList = null;
async function pmPriceOf(number) {
  if (!pmPriceList) pmPriceList = PGET("sms/prices").catch(() => []);
  const rows = await pmPriceList, d = String(number).replace(/\D/g, "");
  let best = null;
  for (const r of rows) if (d.startsWith(r.prefix) && (!best || r.prefix.length > best.prefix.length)) best = r;
  return best;
}
function pmCompose(info, sum, o) {
  const to = h("textarea", { class: "pm-to", placeholder: "447700900123\n12025550123", "aria-label": "To" });
  const from = pmFromSelect(info, sum);
  // many numbers / names: the kit's searchable picker (type to filter, arrows, Enter); the select stays the value
  const fromEl = from.options.length > 7 && typeof picker === "function" ? picker(from, { label: "From", placeholder: "Search numbers and names…" }) : from;
  const text = h("textarea", { class: "pm-text", "aria-label": "Message", maxlength: 1600, placeholder: "Write your message" });
  const counter = h("div", { class: "pm-counter" });
  const quote = h("div", { class: "pm-quote" });
  // right pane
  const pvFrom = h("div", { class: "pm-pv-from" });
  const pvText = h("div", { class: "pm-bubble" });
  const nums = h("div", { "aria-live": "polite" });
  const total = h("div");
  const fromLabel = () => { const opt = from.options[from.selectedIndex]; return from.value ? (opt ? opt.textContent : from.value) : (info.default_sender || "Default sender"); };
  const list = () => to.value.split(/[\s,;]+/).map((x) => x.trim()).filter(Boolean);
  let seq = 0;
  const refresh = debounce(async () => {
    const my = ++seq;
    const p = pmParts(text.value), maxP = sum.max_parts || 0;
    counter.replaceChildren(h("span", {}, `${fmtInt(p.units)} characters`),
      h("span", {}, h("b", { class: maxP && p.parts > maxP ? "pm-bad" : "" }, String(p.parts)), ` part${p.parts === 1 ? "" : "s"}${maxP ? ` (up to ${maxP})` : ""}`),
      h("span", {}, p.ucs ? "Unicode: 70 characters per part (67 when split)" : "Standard: 160 characters per part (153 when split)"));
    pvFrom.textContent = fromLabel();
    pvText.textContent = text.value || "Your message shows here as you type.";
    pvText.classList.toggle("empty", !text.value);
    const rs = list().slice(0, 20);
    if (!rs.length) {
      nums.replaceChildren(h("div", { class: "pm-side-h" }, "Numbers"), h("p", { class: "faint small" }, "Type a number to see its country and what it costs."));
      total.replaceChildren(); quote.replaceChildren(); return;
    }
    const parts = Math.max(1, p.parts);
    const checks = await Promise.all(rs.map(async (n) => ({ n, pr: /^\+?\d{6,16}$/.test(n) ? await pmPriceOf(n) : null, ok: /^\+?\d{6,16}$/.test(n) })));
    if (my !== seq) return;
    let est = 0, known = 0;
    nums.replaceChildren(h("div", { class: "pm-side-h" }, `Numbers (${fmtInt(list().length)})`),
      h("div", { class: "pm-rows" }, checks.map((c) => {
        const tone = !c.ok ? ["err", "Invalid number"] : c.pr ? ["ok", "Allowed"] : ["err", "No price, not sent"];
        if (c.pr) { est += Number(c.pr.price) * parts; known++; }
        return h("div", { class: "pm-row" },
          h("span", { class: "pm-row-n" }, h("span", { class: "mono" }, pmPlus(c.n.replace(/^\+/, ""))), c.pr ? h("span", { class: "muted" }, " " + c.pr.country) : null),
          h("span", { class: "badge nodot " + tone[0] }, tone[1]),
          c.pr ? h("span", { class: "muted" }, `${fmtMoney(c.pr.price, 4)} per part`) : h("span"),
          c.pr ? h("span", { class: "mono pm-row-c" }, fmtMoney(Number(c.pr.price) * parts, 4)) : h("span"));
      })),
      list().length > 20 ? h("p", { class: "faint small" }, `and ${fmtInt(list().length - 20)} more`) : null);
    total.replaceChildren(known ? h("div", { class: "pm-total" },
      h("span", {}, "Estimated total", h("small", {}, `${known} number${known > 1 ? "s" : ""} × ${parts} part${parts > 1 ? "s" : ""}`)),
      h("b", {}, fmtMoney(est, 4))) : null);
    if (!text.value.trim()) { quote.replaceChildren(); return; }
    try {
      const qq = await papi("POST", "sms/quote", { to: to.value, text: text.value });
      if (my !== seq) return;
      quote.replaceChildren(h("span", { class: "muted" }, "Cost"), h("b", {}, fmtMoney(qq.total, 4)),
        qq.unpriced.length ? h("span", { class: "pm-warn" }, `No price for ${qq.unpriced.slice(0, 3).map(pmPlus).join(", ")}${qq.unpriced.length > 3 ? "…" : ""}: not sent.`) : null);
    } catch { quote.replaceChildren(); }
  }, 300);
  to.addEventListener("input", refresh); text.addEventListener("input", refresh); from.addEventListener("change", refresh); refresh();
  const name = o.bulk ? h("input", { type: "text", "aria-label": "Name", placeholder: "December offer", maxlength: 120 }) : null;
  const el = h("div", { class: "card pm-compose2" },
    h("div", { class: "pm-form" },
      name ? h("label", { class: "field" }, h("span", {}, "Name"), name, h("small", {}, "Only for you, to find this send later.")) : null,
      h("label", { class: "field" }, h("span", {}, "From"), fromEl, h("small", {}, info.numbers.length ? "Send from one of your numbers so people can reply, or from an approved name." : "Your numbers and approved sender names show here.")),
      h("label", { class: "field" }, h("span", {}, "To"), to, h("small", {}, o.bulk ? "One number per line, international form. 2 to 2000 numbers." : "International form. One per line, or separated by commas. Up to 100 numbers.")),
      h("label", { class: "field" }, h("span", {}, "Message"), text), counter,
      h("div", { class: "pm-foot" }, o.button, quote)),
    h("aside", { class: "pm-side", "aria-label": "Preview and cost" },
      h("div", {}, h("div", { class: "pm-side-h" }, "How it arrives"),
        h("div", { class: "pm-phone", role: "img", "aria-label": "Preview of the text" }, h("div", { class: "pm-notch" }), pvFrom, pvText)),
      nums, total));
  return { el, read: () => ({ name: name ? name.value : undefined, to: to.value, from: from.value, text: text.value }),
    clear: () => { text.value = ""; to.value = ""; if (name) name.value = ""; refresh(); } };
}
function pmProblems(r, what) {
  drawer("Some texts were not sent", h("div", {},
    h("p", {}, `${fmtInt(r.queued)} ${what} for ${fmtMoney(r.total, 4)}. These were not sent:`),
    h("ul", { class: "problems" }, r.problems.map((p) => h("li", {}, `${pmPlus(p.number)}: ${p.reason}`)))), [], { sub: r.refused ? `${fmtInt(r.refused)} refused` : null });
}
function pmSend(el, info, sum, after) {
  const btn = h("button", { class: "btn primary", type: "button" }, "Send");
  const c = pmCompose(info, sum, { button: btn });
  btn.onclick = busy(async () => {
    const v = c.read();
    const r = await run(() => papi("POST", "sms/send", { to: v.to, from: v.from, text: v.text }));
    if (r.problems.length) pmProblems(r, "sent");
    else toast(`${r.queued} text${r.queued === 1 ? "" : "s"} sent for ${fmtMoney(r.total, 4)}.`);
    if (r.queued) { c.clear(); after(); }
  });
  el.replaceChildren(c.el);
}
function pmInbox(el, info, after) {
  const box = h("div");
  el.replaceChildren(box);
  const lv = pnListView(box, {
    endpoint: "sms/messages", search: "Number or text", pageSize: 50,
    chips: [{ key: "", label: "All" }, { key: "unread", label: "Unread" }],
    params: (c) => (c === "unread" ? { direction: "in", unread: "1" } : { direction: "in" }),
    columns: [
      { label: "", render: (r) => (r.read_at ? null : h("span", { class: "pm-dot", title: "Unread" })) },
      { label: "Received", render: (r) => fmtTime(r.created_at) },
      { label: "From", render: (r) => h("span", { class: "mono" }, pmPlus(r.sender)) },
      { label: "To", render: (r) => h("span", { class: "mono" }, pmPlus(r.recipient)) },
      { label: "Message", cls: "wrap", render: (r) => h("span", { class: "pm-body" + (r.read_at ? "" : " unread") }, r.body) },
    ],
    actions: [{ label: "Mark read", show: (r) => !r.read_at, run: busy(async (r) => { await run(() => papi("POST", "sms/read", { ids: [r.id] })); lv.load(); after(); }) }],
    onRow: (r) => pmMessage(r, () => { lv.load(); after(); }),
    empty: "No texts received yet", emptyHint: info.numbers.length ? `Texts sent to ${info.numbers.slice(0, 3).map(pmPlus).join(", ")} show here.` : "Texts sent to your numbers show here once you hold a number with texting on.",
  });
  const readAll = h("button", { class: "btn", type: "button", onclick: busy(async () => {
    const r = await run(() => papi("POST", "sms/read", { all: true })); toast(r.message || "All marked read."); lv.load(); after();
  }) }, "Mark all read");
  box.prepend(h("div", { class: "nm-actions pm-head" }, readAll));
  return lv.load();
}
function pmMessage(r, after) {
  if (r.direction === "in" && !r.read_at) papi("POST", "sms/read", { ids: [r.id] }).then(after).catch(() => {});
  drawer(r.direction === "in" ? `From ${pmPlus(r.sender)}` : `To ${pmPlus(r.recipient)}`, h("div", {},
    h("div", { class: "msg-bubble " + (r.direction || "out") }, r.body),
    h("div", { class: "msg-kv" }, h("span", {}, "Time"), h("b", {}, fmtTime(r.created_at))),
    h("div", { class: "msg-kv" }, h("span", {}, "From"), h("b", { class: "mono" }, pmPlus(r.sender))),
    h("div", { class: "msg-kv" }, h("span", {}, "To"), h("b", { class: "mono" }, pmPlus(r.recipient))),
    r.direction === "out" ? [h("div", { class: "msg-kv" }, h("span", {}, "Parts"), h("b", {}, String(r.parts))),
      h("div", { class: "msg-kv" }, h("span", {}, "Price"), h("b", {}, fmtMoney(r.price, 4), Number(r.refunded) ? " (returned)" : "")),
      r.refund_reason ? h("div", { class: "msg-kv" }, h("span", {}, "Refund note"), h("b", {}, r.refund_reason)) : null,
      r.error ? h("div", { class: "msg-kv" }, h("span", {}, "Problem"), h("b", {}, r.error)) : null] : null),
  [], { status: pmBadge(r.status) });
}
function pmSent(el, jobId) {
  const box = h("div");
  el.replaceChildren(box);
  const st = { delivered: "delivered", failed: "failed", queued: "queued" };
  return pnListView(box, {
    endpoint: "sms/messages", search: "Number or text", pageSize: 50, colKey: jobId ? "job" : "",
    chips: [{ key: "", label: "All" }, { key: "delivered", label: "Delivered" }, { key: "queued", label: "On the way" }, { key: "failed", label: "Failed" }],
    params: (c) => ({ direction: "out", ...(st[c] ? { status: st[c] } : {}), ...(jobId ? { job_id: jobId } : {}) }),
    columns: [
      { label: "Sent", render: (r) => fmtTime(r.created_at) },
      { label: "From", render: (r) => h("span", { class: "mono" }, pmPlus(r.sender)) },
      { label: "To", render: (r) => h("span", { class: "mono" }, pmPlus(r.recipient)) },
      { label: "Message", render: (r) => h("span", { class: "pm-body", title: r.body }, r.body) },
      { label: "Parts", num: true, render: (r) => String(r.parts) },
      { label: "Price", num: true, render: (r) => (Number(r.refunded) ? h("s", { title: r.refund_reason || "Returned to your balance" }, fmtMoney(r.price, 4)) : fmtMoney(r.price, 4)) },
      { label: "Status", render: (r) => h("span", { title: r.error || null }, pmBadge(r.status)) },
    ],
    onRow: (r) => pmMessage(r, () => {}),
    empty: "No texts sent yet", emptyHint: "Texts you send show here with their delivery status.",
  }).load();
}
function pmBulk(el, info, sum, after) {
  const btn = h("button", { class: "btn primary", type: "button" }, "Start bulk send");
  const c = pmCompose(info, sum, { button: btn, bulk: true });
  const list = h("div");
  const loadJobs = async () => {
    const res = await PGET("sms/jobs?limit=100");
    list.replaceChildren(table([
      { label: "Name", render: (r) => r.name },
      { label: "Started", render: (r) => fmtTime(r.created_at) },
      { label: "From", render: (r) => h("span", { class: "mono" }, pmPlus(r.sender) || "default") },
      { label: "Numbers", num: true, render: (r) => fmtInt(r.total) },
      { label: "Delivered", num: true, render: (r) => fmtInt(r.delivered) },
      { label: "Failed", num: true, render: (r) => fmtInt(r.failed) },
      { label: "Refused", num: true, render: (r) => fmtInt(r.refused) },
      { label: "Spent", num: true, render: (r) => fmtMoney(r.spent, 4) },
      { label: "Status", render: (r) => pmBadge(r.status) },
    ], res.rows, { card: true, columnsKey: "portal-sms-jobs", onRow: (r) => {
      const box = h("div");
      drawer(r.name, box, [], { wide: true, sub: `${fmtInt(r.total)} numbers · ${fmtTime(r.created_at)}`, status: pmBadge(r.status) });
      pmSent(box, r.id);
    }, toolbar: { onRefresh: loadJobs }, emptyTitle: "No bulk sends yet", emptyText: "Paste a list of numbers above to start one." }));
  };
  btn.onclick = busy(async () => {
    const v = c.read();
    const r = await run(() => papi("POST", "sms/bulk", v));
    if (r.problems.length) pmProblems(r, "queued");
    else toast(`${fmtInt(r.queued)} texts queued for ${fmtMoney(r.total, 4)}.`);
    c.clear(); loadJobs(); after();
  });
  el.replaceChildren(h("div", { class: "grid" }, c.el, h("div", { class: "card" }, pnCardHead("Your bulk sends"), list)));
  return loadJobs();
}
async function pmSenders(el) {
  const list = h("div");
  const load = async () => {
    const res = await PGET("sms/senders");
    list.replaceChildren(table([
      { label: "Sender name", render: (r) => h("span", { class: "mono" }, r.sender) },
      { label: "What it is for", cls: "wrap", render: (r) => r.use_case },
      { label: "Status", render: (r) => pmBadge(r.status === "pending" ? "pending" : r.status) },
      { label: "Note from our team", cls: "wrap", render: (r) => r.note || h("span", { class: "faint" }, "—") },
      { label: "Asked", render: (r) => fmtTime(r.created_at) },
    ], res.rows, { card: true, columnsKey: "portal-sms-senders",
      actions: [{ label: "Remove", tone: "crit", run: async (r) => {
        if (!await confirmBox(`Remove ${r.sender}?`, "You can no longer send from this name. Ask again to use it later.", "Remove", true)) return;
        await run(() => papi("DELETE", `sms/senders/${r.id}`), "Removed."); load();
      } }],
      toolbar: { right: h("button", { class: "btn primary", type: "button", onclick: () => pmAskSender(load) }, icon("plus"), "Ask for a name"), onRefresh: load },
      emptyTitle: "No sender names yet", emptyText: "Ask for a name like your company's. Texts then show it instead of a number." }));
  };
  el.replaceChildren(list);
  await load();
}
function pmAskSender(after) {
  const f = form([
    { type: "heading", label: "Sender name" },
    { name: "sender", label: "Sender name", required: true, placeholder: "AnyShop", help: "3 to 11 letters or digits, starting with a letter. Some countries only show numbers." },
    { type: "heading", label: "Use" },
    { name: "use_case", label: "What it is for", type: "textarea", required: true, placeholder: "Order and delivery updates to our own customers", help: "Our team reads this before approving." },
  ]);
  const close = drawer("Ask for a sender name", f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
    try { await papi("POST", "sms/senders", f.read()); } catch (e) { close.error?.(e.message); return; }
    toast("Sent for review."); close(); after();
  }) }, "Send for review")], { sub: "You can send from it once it is approved." });
}
async function pmPrices(el) {
  let rows = await PGET("sms/prices");
  let q = "";
  const box = h("div");
  const paint = () => {
    const ql = q.toLowerCase();
    const list = rows.filter((r) => !q || `${r.country} ${r.prefix}`.toLowerCase().includes(ql));
    box.replaceChildren(table([{ label: "Country", render: (r) => r.country }, { label: "Prefix", render: (r) => h("span", { class: "mono" }, "+" + r.prefix) },
      { label: "Send, per part", num: true, render: (r) => fmtMoney(r.price, 4) }, { label: "Receive", num: true, render: () => "Free" }], list, {
      card: true, columnsKey: "portal-sms-prices",
      toolbar: { search: { value: q, placeholder: "Country or prefix", onInput: (v) => {
        q = v; paint(); const i = box.querySelector(".tsearch input"); if (i) { i.focus(); i.setSelectionRange(i.value.length, i.value.length); }
      } }, onExport: () => downloadText("sms-prices.csv", toCSV(["prefix", "country", "price"], rows)), onRefresh: async () => { rows = await PGET("sms/prices"); paint(); } },
      footNote: "One part is 160 GSM or 70 Unicode characters; a longer text uses several parts.",
      emptyTitle: "No prices found", emptyText: "Try another country." }));
  };
  el.replaceChildren(box);
  paint();
}

// ================================================================== eSIM
async function portalEsimPage(root, ctx) {
  ctx = pmCtx(ctx);
  const res = await PGET("esim/packages");
  if (!res.enabled) { root.replaceChildren(pmOff("eSIM")); return; }
  ctx.sub("Mobile data for travel. Pay from your balance and install with a QR code in a minute.");
  const t = tabs([
    { key: "buy", label: "Buy eSIM", load: (el) => pmShop(el, res.packages, () => { t.panes.mine.replaceChildren(); pmMine(t.panes.mine); t.show("mine"); }) },
    { key: "mine", label: "My eSIMs", load: (el) => pmMine(el) },
  ], pmTab() || "buy");
  root.replaceChildren(t.el);
}
async function portalEsimBuyPage(root, ctx) {
  const res = await PGET("esim/packages");
  if (!res.enabled) { root.replaceChildren(pmOff("eSIM")); return; }
  pmCtx(ctx).sub("Pick a country or region. The price is taken from your balance.");
  pmShop(root, res.packages, () => { location.hash = "#/esim-mine"; });
}
async function portalEsimMinePage(root, ctx) { pmCtx(ctx).sub("The eSIMs you bought, with their QR codes."); await pmMine(root); }

/* eSIM shop, by destination (same design as the Any Call portal). First a destination:
   search, Countries / Regions / Global, popular places with flags, A-Z. Then that place's plans, sorted
   by price, data or days: plans for the country alone first, then regional and global plans that cover it. */
const PM_POPULAR = ["US", "GB", "AE", "TR", "FR", "TH", "JP", "SA", "IT", "ES", "DE", "IN"];
let pmNames = null;
function pmCountry(cc, fallback) {
  try { pmNames = pmNames || new Intl.DisplayNames(["en"], { type: "region" }); const n = pmNames.of(cc); if (n && n !== cc) return n; } catch { /* old browser */ }
  return fallback || cc;
}
function pmFlag(cc, size = 24) {
  const w = size, hh = Math.round(size * 0.75);
  if (!/^[A-Za-z]{2}$/.test(cc || "")) return h("span", { class: "pm-code", style: { width: w + "px", height: hh + "px" } }, String(cc || "").slice(0, 3));
  const img = h("img", { class: "pm-flag", src: `/flags/${cc.toLowerCase()}.svg`, alt: "", "aria-hidden": "true", width: w, height: hh, loading: "lazy", decoding: "async" });
  img.addEventListener("error", () => img.replaceWith(h("span", { class: "pm-code", style: { width: w + "px", height: hh + "px" } }, cc.toUpperCase())), { once: true });
  return img;
}
function pmSeg(label, opts, cur, on) {
  return h("div", { class: "pm-seg", role: "group", "aria-label": label },
    opts.map(([k, l]) => h("button", { type: "button", "aria-pressed": String(cur === k), onclick: () => on(k) }, l)));
}
function pmShop(el, packages, after) {
  const codes = (p) => String(p.countries || "").split(",").map((c) => c.trim().toUpperCase()).filter(Boolean);
  const coverage = (p) => { const c = codes(p); return /^global/i.test(p.region || "") || c.length > 60 ? "global" : c.length > 1 ? "region" : "country"; };
  const regionName = (p) => p.region || (coverage(p) === "global" ? "Global" : "Multi-country");
  // destinations: every country a plan covers; one entry per region / global name
  const dest = { country: new Map(), region: new Map(), global: new Map() };
  for (const p of packages) {
    const price = Number(p.price), cov = coverage(p), cs = codes(p);
    for (const cc of cs) {
      const e = dest.country.get(cc) || { key: cc, cc, name: pmCountry(cc, cs.length === 1 ? p.region : cc), n: 0, from: Infinity };
      e.n++; e.from = Math.min(e.from, price); dest.country.set(cc, e);
    }
    if (cov !== "country") {
      const m = dest[cov], k = regionName(p);
      const e = m.get(k) || { key: k, name: k, n: 0, from: Infinity, areas: 0 };
      e.n++; e.from = Math.min(e.from, price); e.areas = Math.max(e.areas, cs.length); m.set(k, e);
    }
  }
  const byName = (a, b) => a.name.localeCompare(b.name);
  const lists = { country: [...dest.country.values()].sort(byName), region: [...dest.region.values()].sort(byName), global: [...dest.global.values()].sort((a, b) => a.from - b.from) };
  let q = "", tab = "country", pick = null, sort = "price";
  const money = (v) => fmtMoney(v);

  const destCard = (d, type) => h("button", { class: "pm-dest", type: "button", onclick: () => { pick = { type, key: d.key }; paint(); el.scrollIntoView({ block: "start" }); } },
    d.cc ? pmFlag(d.cc) : h("span", { class: "pm-code pm-ico", "aria-hidden": "true" }, icon(type === "region" && !/^global/i.test(d.name) ? "l-route" : "l-globe")),
    h("span", { class: "pm-dest-t" }, h("b", { title: d.name }, d.name), h("small", {}, `${d.n} plan${d.n > 1 ? "s" : ""}${d.areas > 1 ? ` · ${d.areas} countries` : ""}`)),
    h("span", { class: "pm-from" }, "from", h("b", {}, money(d.from))));
  const pkgCard = (p) => {
    const cs = codes(p), cov = coverage(p);
    return h("div", { class: "pm-pkg" },
      h("div", { class: "pm-pkg-h" }, h("b", {}, pmGB(p.data_mb)), h("span", {}, `${p.days} day${Number(p.days) === 1 ? "" : "s"}`)),
      h("div", { class: "pm-pkg-n", title: p.name }, p.name),
      cov !== "country" ? h("div", { class: "pm-pkg-r", title: cs.map((c) => pmCountry(c)).join(", ") }, icon("l-globe"), ` ${regionName(p)} · ${cs.length} countries`) : null,
      p.description ? h("p", { class: "muted small" }, p.description) : null,
      h("div", { class: "pm-pkg-f" }, h("span", { class: "pm-price" }, money(p.price)),
        Number(p.available) === 0 ? h("span", { class: "badge nodot" }, "SOLD OUT") : h("button", { class: "btn primary", type: "button", onclick: () => pmBuy(p, after) }, "Buy")));
  };

  const body = h("div", { class: "pm-shop" });
  const search = h("input", { type: "search", class: "pm-search-in", placeholder: "Where are you going? Country or region", "aria-label": "Search destinations", value: q });
  search.addEventListener("input", () => { q = search.value; paint(true); });
  const match = (d) => { const n = q.trim().toLowerCase(); return !n || d.name.toLowerCase().includes(n) || (d.cc || "").toLowerCase() === n; };

  const paint = (keepSearch) => {
    if (pick) { body.replaceChildren(...plansView()); return; }
    const list = lists[tab].filter(match), needle = q.trim();
    const tabsEl = h("div", { class: "pm-tabs", role: "tablist" }, [["country", "Countries", "l-home"], ["region", "Regions", "l-route"], ["global", "Global", "l-globe"]].map(([k, l, ic]) =>
      h("button", { type: "button", role: "tab", "aria-selected": String(tab === k), onclick: () => { tab = k; paint(true); } }, icon(ic), l, h("span", { class: "pm-count" }, fmtInt(lists[k].filter(match).length)))));
    const popular = tab === "country" && !needle ? PM_POPULAR.map((cc) => dest.country.get(cc)).filter(Boolean).slice(0, 8) : [];
    const out = [h("div", { class: "pm-search" }, h("span", { class: "pm-search-ic" }, icon("l-search")), search), tabsEl];
    if (popular.length) out.push(h("div", { class: "pm-h" }, "Popular destinations"),
      h("div", { class: "pm-pop" }, popular.map((d) => h("button", { class: "pm-dest pm-dest-pop", type: "button", onclick: () => { pick = { type: "country", key: d.key }; paint(); } },
        pmFlag(d.cc, 34), h("b", {}, d.name), h("small", {}, "from ", h("b", {}, money(d.from)))))));
    if (!list.length) out.push(stateEmpty("No eSIM for that destination yet", "Try another spelling, or look under Regions and Global: a regional plan may cover it."));
    else if (tab === "country") {
      const groups = new Map();
      for (const d of list) { const L = d.name.normalize("NFD")[0].toUpperCase(); groups.set(L, [...(groups.get(L) || []), d]); }
      out.push(h("div", { class: "pm-h" }, needle ? `${list.length} match${list.length > 1 ? "es" : ""}` : "All countries"));
      if (!needle && groups.size > 6) out.push(h("nav", { class: "pm-az", "aria-label": "Jump to letter" }, [...groups.keys()].map((L) =>
        h("a", { href: "#", onclick: (e) => { e.preventDefault(); body.querySelector(`[data-letter="${L}"]`)?.scrollIntoView({ behavior: "smooth", block: "start" }); } }, L))));
      for (const [L, ds] of groups) out.push(h("section", {}, needle ? null : h("div", { class: "pm-letter", "data-letter": L }, L), h("div", { class: "pm-dgrid" }, ds.map((d) => destCard(d, "country")))));
    } else out.push(h("div", { class: "pm-dgrid", style: { marginTop: "4px" } }, list.map((d) => destCard(d, "region"))));
    body.replaceChildren(...out);
    if (keepSearch) { search.focus(); search.setSelectionRange(search.value.length, search.value.length); }
  };

  const plansView = () => {
    const sorter = (a, b) => sort === "data" ? (Number(b.data_mb) || 1e9) - (Number(a.data_mb) || 1e9) || a.price - b.price
      : sort === "days" ? b.days - a.days || a.price - b.price : Number(a.price) - Number(b.price);
    const picked = packages.filter((p) => pick.type === "country" ? codes(p).includes(pick.key) : coverage(p) !== "country" && regionName(p) === pick.key);
    const local = picked.filter((p) => pick.type !== "country" || coverage(p) === "country").sort(sorter);
    const wider = pick.type === "country" ? picked.filter((p) => coverage(p) !== "country").sort(sorter) : [];
    const name = pick.type === "country" ? (dest.country.get(pick.key)?.name || pick.key) : pick.key;
    const from = picked.length ? Math.min(...picked.map((p) => Number(p.price))) : 0;
    return [
      h("button", { class: "pm-back", type: "button", onclick: () => { pick = null; paint(); } }, icon("l-back"), "All destinations"),
      h("div", { class: "pm-head" },
        pick.type === "country" ? pmFlag(pick.key, 44) : h("span", { class: "pm-code pm-ico pm-big" }, icon("l-globe")),
        h("div", { class: "pm-head-t" }, h("b", {}, name), h("small", {}, `${picked.length} plan${picked.length === 1 ? "" : "s"}${picked.length ? " · from " + money(from) : ""}`)),
        pmSeg("Sort plans", [["price", "Cheapest"], ["data", "Most data"], ["days", "Longest"]], sort, (k) => { sort = k; paint(); })),
      local.length ? [pick.type === "country" ? h("div", { class: "pm-h" }, icon("l-home"), ` ${name} only `, h("span", { class: "pm-count" }, fmtInt(local.length))) : h("div", { style: { height: "14px" } }),
        h("div", { class: "pm-pgrid" }, local.map(pkgCard))] : null,
      wider.length ? [h("div", { class: "pm-h" }, icon("l-globe"), ` Regional and global plans that include ${name} `, h("span", { class: "pm-count" }, fmtInt(wider.length))),
        h("div", { class: "pm-pgrid" }, wider.map(pkgCard))] : null,
    ].flat().filter(Boolean);
  };
  el.replaceChildren(body);
  paint();
}
async function pmBuy(p, after) {
  if (!await confirmBox(`Buy ${p.name}?`, `${fmtMoney(p.price)} is taken from your balance. You get a QR code to install the eSIM on your phone.`, "Buy",
    false, { impact: [`${pmGB(p.data_mb)} for ${p.days} days`, p.region || "Worldwide"] })) return;
  const r = await run(() => papi("POST", "esim/buy", { package_id: p.id }));
  if (r.status === "failed") toast("The eSIM could not be prepared. Your money was returned.", true);
  else toast(r.status === "ready" ? "Your eSIM is ready." : "Your eSIM is being prepared. It shows under My eSIMs.");
  after();
}
async function pmMine(el) {
  const rows = await PGET("esim/orders");
  const cols = [
    { label: "Bought", render: (o) => fmtTime(o.created_at) },
    { label: "Package", render: (o) => o.package },
    { label: "Region", render: (o) => o.region || "Worldwide" },
    { label: "Data", num: true, render: (o) => pmGB(o.data_mb) },
    { label: "Days", num: true, render: (o) => String(o.days) },
    { label: "ICCID", render: (o) => h("span", { class: "mono" }, o.iccid || "") },
    { label: "Price", num: true, render: (o) => fmtMoney(o.price) },
    { label: "Status", render: (o) => pmBadge(o.status) },
  ];
  el.replaceChildren(table(cols, rows, { card: true, columnsKey: "portal-esim-mine",
    actions: [{ label: "Install", show: (o) => o.status === "ready", run: (o) => pmInstall(o) }],
    onRow: (o) => (o.status === "ready" ? pmInstall(o) : toast(o.status === "pending" ? "Being prepared. This usually takes a few minutes." : "Not delivered. Your money was returned.")),
    emptyTitle: "No eSIMs yet", emptyText: "Buy a package to get one." }));
}
function pmInstall(o) {
  const copy = (v) => h("button", { class: "btn xs", type: "button", onclick: async () => { try { await navigator.clipboard.writeText(v); toast("Copied."); } catch { /* */ } } }, "Copy");
  const parts = (o.lpa || "").split("$");
  const smdp = parts[1] || "", code = parts[2] || "";
  drawer(o.package, h("div", { class: "pm-install" },
    h("img", { class: "msg-qr", src: `/api/portal/esim/orders/${o.id}/qr.svg`, alt: "QR code to install the eSIM" }),
    h("p", { class: "muted small" }, "Scan this from the phone that will use the eSIM. Each QR code installs once: do not delete the eSIM after you add it."),
    h("h3", {}, "iPhone"),
    h("ol", {}, h("li", {}, "Open Settings, then Mobile Service (or Cellular)."), h("li", {}, "Tap Add eSIM, then Use QR Code."),
      h("li", {}, "Scan the code. If you are on this phone, tap Enter Details Manually and paste the address and code below."),
      h("li", {}, "Turn on Data Roaming for this eSIM when you travel.")),
    h("h3", {}, "Android"),
    h("ol", {}, h("li", {}, "Open Settings, then Network and internet (or Connections)."), h("li", {}, "Tap SIMs, then Add eSIM (or Add mobile plan)."),
      h("li", {}, "Scan the code, or choose Enter code and paste the activation code below."), h("li", {}, "Turn on roaming for this eSIM when you travel.")),
    h("h3", {}, "Enter by hand"),
    h("div", { class: "msg-kv" }, h("span", {}, "Activation code"), h("b", { class: "mono msg-break" }, o.lpa), copy(o.lpa)),
    smdp ? h("div", { class: "msg-kv" }, h("span", {}, "SM-DP+ address"), h("b", { class: "mono" }, smdp), copy(smdp)) : null,
    code ? h("div", { class: "msg-kv" }, h("span", {}, "Matching code"), h("b", { class: "mono msg-break" }, code), copy(code)) : null,
    o.iccid ? h("div", { class: "msg-kv" }, h("span", {}, "ICCID"), h("b", { class: "mono" }, o.iccid)) : null), [], { sub: `${pmGB(o.data_mb)} · ${o.days} days`, status: pmBadge(o.status) });
}
