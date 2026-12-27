/* Customer portal: support tickets, news cards (announcements) and promo codes. Owned by the system module.
   portalTicketsPage(root, ctx) is the Support page; portalAnnouncements(root) fills the news slot above each page;
   portalPromoBox(root) adds a promo-code card (older portal builds only). Uses core.js helpers and papi/PGET/P from portal.js. */
"use strict";

const PSYS_FAULTS = { NO_CONNECT: "Fails to connect", NO_AUDIO: "No audio", ONE_WAY: "One-way audio", DROPS: "Call drops", QUALITY: "Poor quality", CALLER_ID: "Wrong caller ID", BILLING: "Billing question", OTHER: "Other" };
const PSYS_SCOPES = [
  ["ALL_CALLS", "All calls failing", "Nothing connects, to any number."],
  ["SINGLE_NUMBER", "A single number", "One number, or a few, fail."],
  ["BY_DESTINATION", "Calls to a destination", "One country or network fails."],
];
const PSYS_DETECTED = { CUSTOMER: "I noticed it", MONITORING: "Monitoring or an alert", TEST_CALL: "A test call" };
const PSYS_TONE = { OPEN: "info", IN_PROGRESS: "warn", WAITING_CUSTOMER: "warn", RESOLVED: "ok", CLOSED: "" };
const PSYS_TEXT = { OPEN: "Open", IN_PROGRESS: "In progress", WAITING_CUSTOMER: "Waiting for you", RESOLVED: "Solved", CLOSED: "Closed" };
const PSYS_MAX_SAMPLES = 6;
const psysBadge = (st) => h("span", { class: "badge " + (PSYS_TONE[st] || "") }, PSYS_TEXT[st] || st);
const psysTime = (v) => (v ? fmtTime(v) : "—");
const psysHead = (title, sub) => h("div", { class: "card-head" }, h("div", {}, h("h2", {}, title), sub ? h("div", { class: "sub" }, sub) : null), h("div", { class: "spacer" }));
// a KPI tile in the kit's markup (portal.js keeps its own kpi() private)
const psysTile = (label, value, sub, caption) => ktile(label, value, { sub: sub || null, caption: caption || null }); // the kit's tile (core.js)
const psysField = (label, control, help) => h("label", { class: "field" }, h("span", {}, label), control, help ? h("small", {}, help) : null);
function psysCardTable(title, sub, t) {
  const head = psysHead(title, sub);
  if (t.classList && t.classList.contains("card")) { t.prepend(head); return t; }
  return h("div", { class: "card tcard" }, head, t);
}

async function portalTicketsPage(root, ctx) {
  const qs = new URLSearchParams(location.hash.split("?")[1] || "");
  const id = Number(qs.get("id")) || 0;
  if (id) return psysTicket(root, id, ctx);
  const res = await PGET("tickets");
  const tb = tabs([
    { key: "list", label: "My tickets", count: res.tickets.length, el: psysTicketList(res.tickets) },
    { key: "new", label: "Open a ticket", el: psysTicketForm() },
  ], qs.get("new") ? "new" : "list");
  if (ctx) ctx.actions(h("button", { class: "btn primary", type: "button", onclick: () => tb.show("new") }, icon("plus"), "Open a ticket"));
  root.replaceChildren(tb.el);
}

function psysTicketList(list) {
  const open = list.filter((t) => t.status !== "CLOSED" && t.status !== "RESOLVED").length;
  return psysCardTable("Tickets", `${fmtInt(list.length)} total · ${fmtInt(open)} open`, table([
    { key: "ref", label: "Ref", render: (x) => h("span", { class: "mono" }, x.ref) },
    { key: "subject", label: "Subject", cls: "wrap", render: (x) => x.subject },
    { key: "problem", label: "Problem", render: (x) => h("span", { class: "muted" }, x.fault_label) },
    { key: "status", label: "Status", render: (x) => h("span", {}, psysBadge(x.status), x.last_author === "staff" && x.status !== "CLOSED" ? h("small", { class: "sys-new" }, "new answer") : null) },
    { key: "updated", label: "Updated", render: (x) => psysTime(x.updated_at) },
  ], list, { card: true, onRow: (x) => { location.hash = "#/support?id=" + x.id; }, emptyTitle: "No tickets yet", emptyText: "Use Open a ticket to report a call issue." }));
}

function psysTicketForm() {
  let scope = "SINGLE_NUMBER";
  const fault = h("select", { "aria-label": "Fault" }, Object.entries(PSYS_FAULTS).map(([v, l]) => h("option", { value: v, selected: v === "NO_CONNECT" }, l)));
  const detected = h("select", { "aria-label": "How did you notice it?" }, h("option", { value: "" }, "—"), Object.entries(PSYS_DETECTED).map(([v, l]) => h("option", { value: v }, l)));
  const subject = h("input", { type: "text", maxlength: 160, placeholder: PSYS_FAULTS.NO_CONNECT, "aria-label": "Subject" });
  fault.addEventListener("change", () => { subject.placeholder = PSYS_FAULTS[fault.value]; });
  const scopeCards = h("div", { class: "sys-optcards three", role: "radiogroup", "aria-label": "Problem with" }, PSYS_SCOPES.map(([v, l, hint]) =>
    h("label", { class: "sys-optcard" }, h("input", { type: "radio", name: "psys-scope", value: v, checked: v === scope, onchange: () => { scope = v; paintSamples(); } }),
      h("span", {}, h("b", {}, l), h("small", {}, hint)))));
  // sample rows: number + when it happened (on the clock every time in the portal is shown in; sent as UTC with the zone)
  const rows = h("div", { class: "psys-samples" });
  const more = h("button", { class: "btn xs ghost", type: "button" }, icon("plus"), "Add another number");
  const addRow = () => {
    if (rows.children.length >= PSYS_MAX_SAMPLES) return;
    const n = rows.children.length + 1;
    rows.append(h("div", { class: "psys-sample" },
      h("input", { type: "tel", placeholder: "e.g. 447700900123", "aria-label": `Number ${n}`, inputmode: "tel" }),
      h("input", { type: "datetime-local", "aria-label": `When, number ${n}` })));
    more.hidden = rows.children.length >= PSYS_MAX_SAMPLES;
  };
  more.onclick = addRow;
  const samplesBox = h("div", {}, h("div", { class: "fsec" }, h("span", {}, "Sample numbers — the number dialed + when it happened"), h("i")),
    rows, more, h("small", { class: "muted sys-block" }, "We look each number up in your call records automatically, so support sees what happened."));
  for (let i = 0; i < 3; i++) addRow();
  const paintSamples = () => { samplesBox.hidden = scope === "ALL_CALLS"; };
  paintSamples();
  const msg = h("textarea", { rows: 5, maxlength: 1000, placeholder: "What happens when you place the call? Any error you hear or see?", "aria-label": "Description" });
  const count = h("span", { class: "muted" }, "0/1000");
  msg.addEventListener("input", () => { count.textContent = `${msg.value.length}/1000`; });
  const err = h("div", { class: "ferr", hidden: true });
  const create = h("button", { class: "btn primary", type: "button", onclick: busy(async (e) => {
    err.hidden = true;
    const samples = scope === "ALL_CALLS" ? [] : [...rows.children].map((r) => {
      const [num, at] = r.querySelectorAll("input");
      return { number: num.value.trim(), at: fromLocalInput(at.value) };
    }).filter((s) => s.number);
    let zone = ZONE;
    if (!zone) try { zone = Intl.DateTimeFormat().resolvedOptions().timeZone || ""; } catch { /* old browser */ }
    const b = e.currentTarget; b.textContent = "Creating…";
    try {
      const t = await papi("POST", "tickets", { scope, fault: fault.value, detected_by: detected.value, subject: subject.value.trim(), message: msg.value, samples, timezone: zone });
      toast("Ticket created. We will answer soon.");
      location.hash = "#/support?id=" + t.id;
    } catch (x) { err.textContent = x.message; err.hidden = false; throw x; } finally { if (b.isConnected) b.textContent = "Create ticket"; }
  }) }, "Create ticket");
  const steps = (title, items) => h("div", { class: "card" }, psysHead(title), h("div", { class: "card-body" }, h("ol", { class: "psys-steps" }, items.map((x) => h("li", {}, x)))));
  return h("div", { class: "two sys-two" },
    h("div", { class: "card" }, psysHead("Open a call-issue ticket", "The more detail you give, the faster we can trace it."), h("div", { class: "card-body" },
      h("div", { class: "fsec" }, h("span", {}, "Problem with"), h("i")), scopeCards,
      h("div", { class: "form" }, psysField("Fault", typeof picker === "function" ? picker(fault, { label: "Fault", placeholder: "Search faults…" }) : fault), psysField("How did you notice it?", detected),
        h("label", { class: "field wide" }, h("span", {}, "Subject (optional)"), subject, h("small", {}, "Left empty, the fault names the ticket."))),
      samplesBox,
      h("label", { class: "field wide psys-desc" }, h("span", {}, "Description · ", count), msg),
      err,
      h("div", { class: "toolbar end" }, create))),
    h("div", {},
      steps("How it works", ["You open a ticket with the numbers that failed.", "We match them against your call records and trace the calls.", "We answer here and by email. Reply on the ticket until it is fixed."]),
      steps("For the fastest fix", ["Give the exact number you dialed, with the country code.", "Give the time it happened — the same clock as in your call records.", "Tell us what you heard: silence, a message, a busy tone."])));
}

async function psysTicket(root, id, ctx) {
  const load = async () => {
    const t = await PGET("tickets/" + id);
    const closed = t.status === "CLOSED";
    if (ctx) {
      ctx.title(`${t.ref} · ${t.subject}`);
      ctx.sub([t.fault_label, t.scope_label].filter(Boolean).join(" · "));
      ctx.badge(psysBadge(t.status));
      ctx.actions(h("a", { class: "btn", href: "#/support" }, icon("l-back"), "Back"),
        !closed && t.status !== "RESOLVED" ? h("button", { class: "btn", type: "button", onclick: busy(async () => { await run(() => papi("POST", `tickets/${id}/solved`), "Marked as solved."); load(); }) }, "Mark as solved") : null);
    }
    const body = h("textarea", { placeholder: "Write a reply…", "aria-label": "Your reply", rows: 4 });
    const send = h("button", { class: "btn primary", type: "button", disabled: true, onclick: busy(async () => {
      if (!body.value.trim()) return;
      await run(() => papi("POST", `tickets/${id}/messages`, { body: body.value }), "Sent."); load();
    }) }, "Send");
    body.addEventListener("input", () => { send.disabled = !body.value.trim(); });
    const seen = (s) => (s.calls && s.calls.length ? h("div", { class: "sys-calls" }, s.calls.slice(0, 3).map((c) => h("div", { class: "sys-call" },
      h("span", { class: "mono muted" }, psysTime(c.start)), " ", statusBadge(c.disposition), " ", c.billsec ? `${fmtDur(c.billsec)} talk` : h("span", { class: "muted" }, "no answer"))))
      : h("span", { class: "muted" }, "no matching call found"));
    const samples = t.samples && t.samples.length ? psysCardTable("Numbers on this ticket", "Looked up in your call records.", table([
      { key: "number", label: "Number", render: (s) => h("span", { class: "mono" }, phoneNum(s.number)) },
      { key: "at", label: "When", render: (s) => (s.at ? psysTime(s.at) : "—") },
      { key: "seen", label: "What our records show", cls: "wrap", render: seen },
    ], t.samples, { card: true })) : null;
    root.replaceChildren(...[
      ctx ? null : h("div", { class: "toolbar" }, h("a", { class: "btn", href: "#/support" }, icon("l-back"), "Back"), h("b", {}, `${t.ref} · ${t.subject}`), psysBadge(t.status)),
      h("div", { class: "kgrid kstrip" },
        psysTile("Status", PSYS_TEXT[t.status] || t.status, t.status === "WAITING_CUSTOMER" ? "your move" : ""),
        psysTile("Opened", fmtDate(t.created_at), "", t.timezone || ""),
        psysTile("Messages", fmtInt(t.messages.filter((m) => m.author !== "system").length))),
      samples,
      h("div", { class: "card" }, psysHead("Conversation", "We answer here and by email."), h("div", { class: "card-body" },
        h("div", { class: "thread" }, t.messages.map((m) => h("div", { class: "msg" + (m.author === "customer" ? " staff" : "") + (m.author === "system" ? " sys-system" : "") },
          h("header", {}, h("b", {}, m.author === "customer" ? "You" : m.author === "system" ? "Update" : "Support"), h("span", { class: "mono" }, psysTime(m.created_at))),
          h("p", {}, m.body)))),
        closed ? h("div", { class: "note" }, "This ticket is closed. Open a new one if you need more help.") :
          h("div", { class: "sys-reply" }, body, h("div", { class: "toolbar end" }, send)))),
    ].filter(Boolean));
  };
  await load();
}

/* portalAnnouncements: news cards in the slot above the page (pinned first). Read ones fold away. */
async function portalAnnouncements(root) {
  let list = [];
  try { list = await PGET("announcements"); } catch { return; }
  const unread = list.filter((a) => !a.read);
  if (!unread.length) return;
  const box = h("div", { class: "psys-news", "aria-label": "News" }, unread.map((a) => {
    const card = h("div", { class: "announce " + (a.tone || "info") + (a.image_url ? " with-img" : "") },
      a.image_url ? h("img", { class: "sys-ann-img", src: a.image_url, alt: "" }) : null,
      h("span", { class: "psys-new-badge" }, a.pinned ? "Pinned" : "News"),
      h("b", {}, a.title), h("p", {}, a.message),
      a.link_url && /^https?:\/\//.test(a.link_url) ? h("a", { href: a.link_url, target: "_blank", rel: "noopener noreferrer" }, (a.link_label || "Learn more") + " →") : null,
      h("button", { class: "btn small psys-dismiss", type: "button", onclick: async () => { card.remove(); await papi("POST", `announcements/${a.id}/read`).catch(() => {}); if (!box.children.length) box.remove(); } }, "Got it"));
    return card;
  }));
  root.prepend(box);
}

/* portalPromoBox: a card where the customer enters a promo code for bonus credit (older portal builds). */
function portalPromoBox(root) {
  const code = h("input", { type: "text", placeholder: "PROMO CODE", "aria-label": "Promo code", autocomplete: "off" });
  const btn = h("button", { class: "btn", type: "button", onclick: busy(async () => {
    if (!code.value.trim()) return;
    const r = await run(() => papi("POST", "promo", { code: code.value }));
    toast(r.message); code.value = "";
    if (typeof P !== "undefined" && P.me) { P.me.balance = r.balance; }
  }) }, "Apply");
  root.append(h("div", { class: "card card-body psys-promo-card" }, h("h3", { class: "form-heading" }, "Promo code"),
    h("p", { class: "muted small" }, "Have a promo code? Enter it to add its bonus credit to your balance. Each code works once per account."),
    h("div", { class: "psys-promo" }, code, btn)));
}

/* Wiring for older portal.js builds. The current one (NAVP menu) opens portalTicketsPage on #/support, calls
   portalAnnouncements(slot) on every page and has its own "Voucher or promo code" box on Billing. */
document.addEventListener("DOMContentLoaded", () => {
  if (typeof PAGES === "undefined" || !Array.isArray(PAGES) || typeof NAVP !== "undefined") return;
  const wrap = (paths, after) => {
    const pg = PAGES.find((p) => paths.includes(p.path));
    if (!pg || pg.page.length === 0 || pg.page.psysWrapped) return;
    const inner = pg.page;
    pg.page = async (root, ctx) => { await inner(root, ctx); await after(root); };
    pg.page.psysWrapped = true;
  };
  if (!PAGES.some((p) => p.path === "support")) {
    const at = PAGES.findIndex((p) => p.path === "account");
    PAGES.splice(at < 0 ? PAGES.length : at, 0, { path: "support", label: "Support", page: portalTicketsPage });
  }
  wrap(["home", "dashboard"], async (root) => portalAnnouncements(root));
  wrap(["billing", "topup"], async (root) => portalPromoBox(root));
  if (typeof P !== "undefined" && P.me && typeof portalShell === "function") portalShell();
});
