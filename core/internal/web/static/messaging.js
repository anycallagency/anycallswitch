/* Any Call Switch panel: SMS (Overview, Message log, Providers, Sell prices, Routing, Sender names, Sender ID by country,
   SMS numbers, Bulk sends, Opt-outs, Settings) and eSIM (Overview, Packages, Suppliers, Orders). Uses the kit in core.js and app.js. */
"use strict";

const MSG_STATUS = { queued: "warn", sending: "warn", sent: "ok", delivered: "ok", failed: "err", received: "ok", ready: "ok", pending: "warn", refunded: "", available: "ok", sold: "", void: "err",
  approved: "ok", rejected: "err", running: "info", done: "ok", cancelled: "", active: "ok", disabled: "" };
const msgBadge = (st, label) => h("span", { class: "badge nodot " + (MSG_STATUS[st] ?? "") }, String(label || st || "").toUpperCase());
const msgNum = (n) => phoneNum(n) || "—";
const mbText = (n) => (Number(n) >= 1024 ? `${Math.round(Number(n) / 102.4) / 10} GB` : `${fmtInt(n)} MB`);
const msgRow = (k, v) => (v === "" || v == null ? null : h("div", { class: "msg-kv" }, h("span", {}, k), h("b", {}, v)));
const smsPct = (a, b) => (b > 0 ? Math.round((a / b) * 1000) / 10 : null);
const msgEditable = () => can("messaging", "edit");
const msgHead = (title, sub, ...right) => {
  if (!state.head) return;
  if (title) state.head.setTitle?.(title);
  state.head.setSub?.(sub || null);
  state.head.setRight?.(...right.flat().filter(Boolean));
};

/* msgEdit: add or edit one row of a generic resource in a sheet. */
function msgEdit(o) {
  const f = form(o.fields, o.row || o.defaults || {});
  const close = drawer(o.row ? o.editTitle || "Edit" : o.newLabel || "Add", f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
    const v = { ...f.read(), ...(o.extra || {}) };
    if (o.row) await run(() => api("PATCH", `${o.path}/${o.row.id}`, v), "Saved.");
    else await run(() => api("POST", o.path, v), "Added.");
    close(); o.reload();
  }) }, o.row ? "Save" : o.newLabel || "Add")], { sub: o.sub || null });
}
/* msgSpan: for a form drawn in a page card (two columns), long fields span both columns. Sheets are one column. */
const msgSpan = (fields) => fields.map((f) => (f && (f.type === "textarea" || /url$/.test(f.name || "")) ? { ...f, wide: true } : f));
async function msgRemove(path, row, title, text, reload, impact) {
  if (!await confirmBox(title, text || "This cannot be undone.", "Remove", true, impact ? { impact } : {})) return;
  await run(() => api("DELETE", `${path}/${row.id}`), "Removed.");
  reload();
}
async function msgSwitchButton(key, label, redraw) {
  const sw = await GET("messaging/switches");
  const on = sw[key] === "1";
  state.head?.setBadges?.(h("span", { class: "badge " + (on ? "ok" : "") }, on ? `${label} on` : `${label} off`));
  return msgEditable() ? h("button", { class: "btn", type: "button", onclick: busy(async () => {
    if (on && !await confirmBox(`Turn ${label} off for customers?`, "Customers stop seeing it in the portal at once. Nothing is deleted.", "Turn off", true)) return;
    await run(() => api("PUT", "messaging/switches", { [key]: on ? "0" : "1" }), on ? "Turned off." : "Turned on.");
    redraw();
  }) }, icon("l-power"), on ? "Turn off" : "Turn on") : null;
}

// ================================================================== SMS: overview
async function pageSmsOverview(root) {
  const [ov, pendSenders, jobs] = await Promise.all([GET("sms/overview"), GET("sms/senders?status=pending&limit=1").catch(() => ({ total: 0 })),
    GET("sms/jobs?status=running&limit=1").catch(() => ({ total: 0 }))]);
  const t = ov.today, s = ov.setup, money = !hidePrices();
  msgHead("SMS Overview", "How texting is doing today and over the last two weeks.",
    h("a", { class: "btn", href: "#/sms" }, "Message log"), h("a", { class: "btn primary", href: "#/sms-providers" }, "Providers"));
  state.head?.setBadges?.(h("span", { class: "badge " + (s.enabled ? "ok" : "") }, s.enabled ? "On for customers" : "Off for customers"));
  const pct = t.delivered_pct;
  const strip = h("div", { class: "kgrid kstrip" },
    ktile("Delivered today", pct == null ? "—" : `${pct}%`, { caption: t.sent ? `${fmtInt(t.delivered)} of ${fmtInt(t.sent)} sent` : "nothing sent yet", tone: pct != null && pct < 80 ? "warn" : "ok" }),
    ktile("Sent today", fmtInt(t.sent), { caption: `${fmtInt(t.pending)} on the way`, spark: ov.by_day.map((d) => d.sent) }),
    ktile("Received today", fmtInt(t.received), { caption: "on customers' numbers" }),
    ktile("Failed today", fmtInt(t.failed), { tone: t.failed ? "crit" : "", caption: "refunded if never sent", href: t.failed ? "#/sms?problem=1" : null }),
    money ? ktile("Profit today", fmtMoney(t.profit), { caption: `${fmtMoney(t.revenue)} paid` }) : null,
    money ? ktile("Profit, 30 days", fmtMoney(ov.month.profit), { caption: `${fmtInt(ov.month.messages)} texts` }) : ktile("Texts, 30 days", fmtInt(ov.month.messages)));
  const max = Math.max(1, ...ov.by_day.map((d) => d.sent));
  const bars = h("div", { class: "sms-strip", role: "img", "aria-label": "Texts sent per day over 14 days, split into delivered, on the way and failed" },
    ov.by_day.map((d) => {
      const col = h("div", { class: "sms-col", title: `${d.day}: ${d.sent} sent · ${d.delivered} delivered · ${d.pending} on the way · ${d.failed} failed` });
      const bar = h("div", { class: "sms-bar" });
      for (const [k, cls] of [["failed", "f"], ["pending", "p"], ["delivered", "d"]]) {
        if (!d[k]) continue;
        const seg = h("i", { class: cls }); seg.style.height = `${(d[k] / max) * 100}%`; bar.append(seg);
      }
      col.append(bar, h("span", {}, d.day.slice(8)));
      return col;
    }));
  const chart = h("div", { class: "card" }, cardHead("Texts by day", h("div", { class: "legend" }, h("span", {}, h("i", { class: "sms-sw d" }), "Delivered"),
    h("span", {}, h("i", { class: "sms-sw p" }), "On the way"), h("span", {}, h("i", { class: "sms-sw f" }), "Failed")), "Last 14 days"), h("div", { class: "card-body" }, bars));
  const waits = [
    pendSenders.total ? { text: `${fmtInt(pendSenders.total)} sender name(s) to review`, href: "#/sms-senders" } : null,
    ov.queued ? { text: `${fmtInt(ov.queued)} text(s) waiting to go out`, href: "#/sms?status=queued" } : null,
    t.failed ? { text: `${fmtInt(t.failed)} text(s) failed today`, href: "#/sms?problem=1" } : null,
    jobs.total ? { text: `${fmtInt(jobs.total)} bulk send(s) running`, href: "#/sms-bulk" } : null,
    s.providers_all > s.providers ? { text: `${s.providers_all - s.providers} provider(s) switched off`, href: "#/sms-providers" } : null,
  ].filter(Boolean);
  const waiting = h("div", { class: "card" }, cardHead("Waiting for you"),
    waits.length ? h("ul", { class: "sms-list" }, waits.map((w) => h("li", {}, h("a", { href: w.href }, w.text, " →"))))
      : stateEmpty("Nothing needs you right now", "Sender names to review, failures and stuck texts show here."));
  const provs = h("div", { class: "card" }, cardHead("Providers", null, "Last 30 days"),
    ov.providers.length ? h("div", { class: "sms-provs" }, ov.providers.map((p) => {
      const u = p.usage_30d, dp = smsPct(u.delivered, u.sent);
      const bar = h("i"); bar.style.width = `${dp ?? 0}%`;
      return h("a", { class: "sms-prov", href: `#/sms-providers?id=${p.id}` },
        h("div", { class: "sms-prov-top" }, h("b", {}, p.name), msgBadge(p.enabled ? "active" : "disabled", p.enabled ? "On" : "Off"), h("div", { class: "spacer" }),
          h("span", { class: "muted small" }, `${fmtInt(u.sent)} sent${money && u.profit != null ? " · " + fmtMoney(u.profit) + " profit" : ""}`)),
        h("div", { class: "sms-meter", title: dp == null ? "No texts" : `${dp}% delivered` }, bar),
        h("span", { class: "muted small" }, dp == null ? "No texts in 30 days" : `${dp}% delivered`));
    })) : stateEmpty("No providers yet", h("a", { href: "#/sms-providers" }, "Add a provider →")));
  const totalDest = ov.destinations.reduce((n, d) => n + d.n, 0);
  const dests = h("div", { class: "card" }, cardHead("Where texts go", null, "Top destinations, 30 days"),
    ov.destinations.length ? h("div", { class: "sms-provs" }, ov.destinations.map((d) => {
      const bar = h("i"); bar.style.width = `${smsPct(d.n, totalDest)}%`;
      return h("div", { class: "sms-prov" }, h("div", { class: "sms-prov-top" }, h("b", {}, d.country), h("div", { class: "spacer" }), h("span", { class: "muted small" }, `${fmtInt(d.n)} · ${smsPct(d.n, totalDest)}%`)),
        h("div", { class: "sms-meter info" }, bar));
    })) : stateEmpty("No texts sent in 30 days", ""));
  const steps = [
    [s.providers_all > 0, "Add a provider", "#/sms-providers"],
    [s.providers > 0, "Switch a provider on", "#/sms-providers"],
    [s.routes > 0, "Route countries to a provider", "#/sms-routing"],
    [s.prices > 0, "Set customer prices", "#/sms-prices"],
    [s.enabled, "Turn SMS on for customers", "#/sms-settings"],
  ];
  const done = steps.filter((x) => x[0]).length;
  const setup = done === steps.length ? null : h("div", { class: "card" }, cardHead("Finish setting up", null, `${done} of ${steps.length} done`),
    h("ul", { class: "sms-list sms-check" }, steps.map(([okd, label, href]) => h("li", { class: okd ? "done" : "" }, okd ? h("span", {}, "✓ ", label) : h("a", { href }, label, " →")))));
  root.replaceChildren(h("div", { class: "grid" }, strip, setup, chart, h("div", { class: "sms-three" }, waiting, provs, dests)));
}

// ================================================================== SMS: message log
function smsLogColumns(money) {
  return [
    { label: "ID", key: "id", render: (r) => "#" + r.id },
    { label: "Time", key: "created_at", render: (r) => fmtTime(r.created_at) },
    { label: "Customer", key: "customer", render: (r) => r.customer || h("span", { class: "muted" }, "staff test") },
    { label: "From", key: "sender", render: (r) => h("span", { class: "nm-flags" }, h("span", { class: "msg-dir " + r.direction, title: r.direction === "in" ? "Received" : "Sent" }, r.direction === "in" ? "IN" : "OUT"),
      h("span", { class: "mono" }, msgNum(r.sender))) },
    { label: "To", key: "recipient", render: (r) => h("span", { class: "mono" }, msgNum(r.recipient)) },
    { label: "Text", key: "body", render: (r) => h("span", { class: "msg-clip", title: r.body }, r.body) },
    { label: "Parts", key: "parts", num: true },
    money ? { label: "Provider", key: "provider", hideBelow: "lg", render: (r) => r.provider || h("span", { class: "faint" }, "—") } : null,
    // one badge: a refunded text reads REFUNDED (its send state is in the title and the detail sheet)
    { label: "Status", key: "status", render: (r) => h("span", { title: [r.refunded ? `${r.status}, refunded` : "", r.error].filter(Boolean).join(" · ") || null },
      r.refunded ? msgBadge("refunded", "Refunded") : msgBadge(r.status)) },
    { label: "Price", key: "price", num: true, render: (r) => (Number(r.price) ? h("span", { class: r.refunded ? "faint" : "" }, fmtMoney(r.price, 4)) : "") },
    money ? { label: "Cost", key: "cost", num: true, render: (r) => (Number(r.cost) ? fmtMoney(r.cost, 4) : "") } : null,
    money ? { label: "Profit", key: "profit", num: true, render: (r) => {
      if (r.direction !== "out" || (!Number(r.price) && !Number(r.cost))) return "";
      const p = (r.refunded ? 0 : Number(r.price)) - Number(r.cost || 0);
      return h("span", { class: p > 0 ? "good" : p < 0 ? "bad" : "" }, fmtMoney(p, 4));
    } } : null,
  ];
}
function smsRefund(r, reload) {
  const f = form([{ type: "heading", label: "Refund" }, { name: "reason", label: "Reason", type: "textarea", required: true, placeholder: "Not delivered: the handset was off", help: "Shown in the customer's wallet next to the refund." }]);
  const close = drawer(`Refund text #${r.id}?`, h("div", {}, h("p", { class: "muted" }, `${fmtMoney(r.price, 4)} goes back to ${r.customer}'s balance. The message itself is not changed.`), f.el),
    [h("button", { class: "btn primary", onclick: busy(async () => {
      const res = await run(() => api("POST", `sms/messages/${r.id}/refund`, f.read()));
      toast(res.message); close(); reload();
    }) }, "Refund")]);
}
async function pageSms(root) {
  await lookups();
  const money = !hidePrices();
  const params = {};
  for (const k of ["status", "problem", "job_id", "provider_id", "customer_id"]) if (hashParam(k)) params[k] = hashParam(k);
  await listPage(root, {
    path: "sms/messages", params, screen: "messaging", columnsKey: "sms-log",
    intro: params.job_id ? `Texts of bulk send #${params.job_id}.` : "Every text sent and received, with what it cost and what it earned.",
    searchHint: "Number, customer or ID",
    facets: [{ label: "Sent", params: { direction: "out" } }, { label: "Received", params: { direction: "in" } }, { label: "Problems", params: { problem: "1" } }],
    filters: [{ name: "status", label: "Any status", options: [["queued", "Queued"], ["sent", "Sent"], ["delivered", "Delivered"], ["failed", "Failed"], ["received", "Received"]] },
      { name: "customer_id", label: "All customers", options: (state.lk.customers || []).map((c) => [c.id, c.name]) }],
    kpis: (res) => {
      const m = res.summary || {}, dp = smsPct(m.delivered, m.sent);
      return [
        { label: "Texts", value: fmtInt(m.texts || 0), caption: `${fmtInt(m.sent || 0)} sent · ${fmtInt(m.received || 0)} received` },
        { label: "Delivered", value: dp == null ? "—" : `${dp}%`, caption: `${fmtInt(m.delivered || 0)} delivered`, tone: "ok" },
        { label: "Failed", value: fmtInt(m.failed || 0), tone: m.failed ? "crit" : "", caption: "refunded if never sent" },
        { label: "Customers paid", value: fmtMoney(m.paid || 0), caption: "less refunds" },
        money ? { label: "Our cost", value: fmtMoney(m.cost || 0), caption: "provider charges" } : null,
        money ? { label: "Profit", value: fmtMoney(m.profit || 0), tone: Number(m.profit) >= 0 ? "ok" : "crit", caption: "paid − cost" } : null].filter(Boolean);
    },
    columns: smsLogColumns(money),
    actions: msgEditable() ? (r, load) => [{ label: "Refund…", show: () => r.direction === "out" && r.customer && Number(r.price) && !r.refunded, run: () => smsRefund(r, load) }] : null,
    inlineMax: 1,
    onRow: (r) => smsDetail(r),
    extraButtons: (load) => msgEditable() ? h("button", { class: "btn primary", type: "button", onclick: () => smsTestSend(load) }, icon("plus"), "Send test SMS") : null,
    emptyTitle: "No messages yet.", emptyText: "Messages sent and received show here.",
  });
}
function smsDetail(r) {
  drawer(`SMS #${r.id}`, h("div", {},
    h("div", { class: "msg-bubble " + r.direction }, r.body),
    msgRow("Status", msgBadge(r.status)), msgRow("Problem", r.error), msgRow("From", msgNum(r.sender)), msgRow("To", msgNum(r.recipient)),
    msgRow("Customer", r.customer), msgRow("Parts", `${r.parts} (${r.encoding === "ucs2" ? "Unicode" : "GSM"})`),
    msgRow("Price", Number(r.price) ? fmtMoney(r.price, 4) + (Number(r.refunded) ? " (returned)" : "") : ""),
    msgRow("Refund reason", r.refund_reason),
    r.cost != null && Number(r.cost) ? msgRow("Cost", fmtMoney(r.cost, 4)) : null,
    msgRow("Provider", r.provider), msgRow("Provider's id", r.provider_ref), msgRow("Tries", r.attempts || ""),
    msgRow("Bulk send", r.job_id ? h("a", { href: `#/sms?job_id=${r.job_id}` }, `#${r.job_id}`) : ""),
    msgRow("Created", fmtTime(r.created_at)), msgRow("Sent", fmtTime(r.sent_at)), msgRow("Finished", fmtTime(r.done_at)), msgRow("By", r.created_by)),
  [], { sub: r.direction === "in" ? "Received" : "Sent", status: msgBadge(r.status) });
}
function smsTestSend(reload, provider) {
  const f = form([
    { type: "heading", label: "Numbers" },
    { name: "to", label: "To", required: true, placeholder: "447700900123", help: "International form, digits only." },
    { name: "from", label: "From", help: "Empty uses the default sender." },
    { type: "heading", label: "Message" },
    { name: "text", label: "Text", type: "textarea", required: true, help: "Long texts are sent in parts; the counter below shows how many." },
  ]);
  const count = h("p", { class: "muted small" });
  const paint = () => { count.textContent = smsCountText(f.inputs.text.value); };
  f.inputs.text.addEventListener("input", paint); paint();
  const close = drawer("Send test SMS", h("div", {}, f.el, count), [
    h("button", { class: "btn primary", onclick: busy(async () => {
      await run(() => api("POST", "sms/send", f.read()), "Queued.");
      close(); setTimeout(reload, 1500);
    }) }, "Send")], { sub: provider ? `Goes through the route for the number (${provider}'s routes decide).` : "A test is not charged to anyone." });
}

/* Part counting for the live counter. The server counts again before it charges. */
const GSM7 = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà";
const GSM7X = "^{}\\[~]|€\f";
function smsParts(text) {
  text = (text || "").trim();
  let units = 0, ucs = false;
  for (const ch of text) {
    if (GSM7.includes(ch)) units += 1;
    else if (GSM7X.includes(ch)) units += 2;
    else { ucs = true; break; }
  }
  if (ucs) units = [...text].reduce((n, ch) => n + (ch.codePointAt(0) > 0xffff ? 2 : 1), 0);
  const [one, many] = ucs ? [70, 67] : [160, 153];
  return { ucs, units, parts: units === 0 ? 0 : units <= one ? 1 : Math.ceil(units / many) };
}
function smsCountText(text) {
  const p = smsParts(text);
  return `${p.units} characters · ${p.parts} part${p.parts === 1 ? "" : "s"} · ${p.ucs ? "Unicode, 70 per part" : "GSM, 160 per part"}`;
}

// ================================================================== SMS: providers
function smsProviderFields() {
  return [
    { type: "heading", label: "Provider" },
    { name: "name", label: "Name", required: true, help: "Staff see this name; customers never do." },
    { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["disabled", "Off"]], help: "Off: no texts go through it; its routes fall to the next match." },
    { type: "heading", label: "Sending" },
    { name: "method", label: "Method", type: "select", options: [["POST", "POST"], ["GET", "GET"]] },
    { name: "content_type", label: "Body", type: "select", options: [["json", "JSON"], ["form", "Form"]], help: "How the body below is sent." },
    { name: "url", label: "Address", required: true, placeholder: "https://api.example.com/sms/send", help: "May use {to}, {from}, {text} and {ref}." },
    { name: "body_template", label: "Body template", type: "textarea", placeholder: '{"to":"{to}","from":"{from}","text":"{text}"}', help: "Empty sends to, from, text and reference." },
    { type: "heading", label: "Sign-in" },
    { name: "auth_header", label: "Key header", placeholder: "Authorization", help: "The header the provider reads its key from." },
    { name: "auth_value", label: "Key value", type: "password", keepSecret: true, help: "Stored secretly and never shown again." },
    { name: "headers", label: "Other headers", type: "textarea", placeholder: "X-Account: 1234", help: "One per line, Name: value." },
    { type: "heading", label: "Answer" },
    { name: "success_contains", label: "Answer must contain", help: "Empty means any 2xx answer is a success." },
    { name: "id_path", label: "Message id in the answer", placeholder: "data.id", help: "Dot path into the JSON answer." },
    { type: "heading", label: "Cost and speed" },
    { name: "cost", label: "Your cost per part", type: "money", help: "Feeds profit on the message log. Never shown to customers." },
    { name: "max_per_second", label: "Messages per second", type: "number", help: "The most texts sent to it each second." },
    { type: "heading", label: "Delivery reports" },
    { name: "dlr_id_field", label: "Message id field", help: "Field names in the provider's delivery report." }, { name: "dlr_status_field", label: "Status field" },
    { name: "dlr_delivered", label: "Delivered values", help: "Comma-separated." }, { name: "dlr_failed", label: "Failed values", help: "Comma-separated." },
    { type: "heading", label: "Received messages" },
    { name: "in_from_field", label: "From field", help: "Field names in the provider's incoming-text call." }, { name: "in_to_field", label: "To field" },
    { name: "in_text_field", label: "Text field" }, { name: "in_id_field", label: "Id field" },
  ];
}
const SMS_PROVIDER_DEFAULTS = { method: "POST", content_type: "json", status: "active", max_per_second: 10, dlr_id_field: "id", dlr_status_field: "status",
  dlr_delivered: "delivered,DELIVRD", dlr_failed: "failed,undelivered,UNDELIV,REJECTD,EXPIRED", in_from_field: "from", in_to_field: "to", in_text_field: "text", in_id_field: "id" };
function smsHooks(p) {
  const base = location.origin + "/api/sms/";
  showOnce(`Webhooks for ${p.name}`, "Give these addresses to the provider. They hold a secret, so share them only with the provider.",
    base + "inbound/" + p.webhook_token,
    h("div", {}, h("p", { class: "muted small" }, "Above: received messages. Below: delivery reports."),
      h("input", { type: "text", readonly: true, class: "secret", value: base + "dlr/" + p.webhook_token })));
}
async function pageSmsProviders(root) {
  const id = Number(hashParam("id") || 0);
  if (id) return smsProviderPage(root, id);
  const ed = msgEditable(), money = !hidePrices();
  const reload = () => pageSmsProviders(root);
  const [ov, routes] = await Promise.all([GET("sms/overview").catch(() => ({ providers: [] })), GET("sms-routes?limit=500").catch(() => ({ rows: [] }))]);
  const use = Object.fromEntries((ov.providers || []).map((p) => [p.id, p.usage_30d || {}]));
  const nRoutes = (pid) => routes.rows.filter((r) => r.provider_id === pid).length;
  msgHead(null, "The companies texts go through. Open one for its traffic, texts, routes and setup.",
    ed ? h("button", { class: "btn primary", type: "button", onclick: () => msgEdit({ path: "sms-providers", fields: smsProviderFields(), defaults: SMS_PROVIDER_DEFAULTS, newLabel: "Add provider", reload }) }, icon("plus"), "Add provider") : null);
  const note = await anycallNote("sms"), slot = h("div");
  root.replaceChildren(...[note, slot].filter(Boolean));
  await localList(slot, { key: "sms-providers", fetch: async () => (await GET("sms-providers?limit=200")).rows, searchHint: "Search providers…",
    search: (r) => [r.name, r.url].join(" "), chips: [{ label: "On", test: (r) => r.status === "active" }, { label: "Off", test: (r) => r.status !== "active" }, { label: "No routes", test: (r) => !nRoutes(r.id) }],
    columns: [
      { label: "Name", key: "name", render: (r) => [r.name, r.source === "anycall" ? [" ", h("span", { class: "badge ok nodot" }, "Default")] : null] },
      { label: "Address", key: "url", hideBelow: "lg", render: (r) => h("span", { class: "msg-clip mono" }, `${r.method} ${r.url}`) },
      { label: "Routes", key: "routes", num: true, render: (r) => fmtInt(nRoutes(r.id)) },
      { label: "Sent, 30 days", key: "sent", num: true, render: (r) => fmtInt((use[r.id] || {}).sent || 0) },
      { label: "Delivered", key: "delivered", num: true, render: (r) => { const u = use[r.id] || {}, dp = smsPct(u.delivered, u.sent); return dp == null ? h("span", { class: "faint" }, "—") : `${dp}%`; } },
      money ? { label: "Cost per part", key: "cost", num: true, render: (r) => (r.source === "anycall" && !Number(r.cost) ? h("span", { class: "muted" }, "By country") : fmtMoney(r.cost, 4)) } : null,
      money ? { label: "Profit, 30 days", key: "profit", num: true, render: (r) => ((use[r.id] || {}).profit != null ? fmtMoney(use[r.id].profit) : "") } : null,
      { label: "Status", key: "status", render: (r) => msgBadge(r.status === "active" ? "active" : "disabled", r.status === "active" ? "On" : "Off") },
    ],
    onRow: (r) => { location.hash = `#/sms-providers?id=${r.id}`; },
    actions: () => [
      { label: "Open", icon: "l-external", run: (r) => { location.hash = `#/sms-providers?id=${r.id}`; } },
      { label: "Webhooks", show: (r) => !r.secret_hidden, run: (r) => smsHooks(r) },
      ed ? { label: "Switch off", show: (r) => r.status === "active", run: busy(async (r) => { await run(() => api("PATCH", `sms-providers/${r.id}`, { status: "disabled" }), "Provider switched off."); reload(); }) } : null,
      ed ? { label: "Switch on", tone: "ok", show: (r) => r.status !== "active", run: busy(async (r) => { await run(() => api("PATCH", `sms-providers/${r.id}`, { status: "active" }), "Provider switched on."); reload(); }) } : null,
      ed ? { label: "Delete", icon: "l-trash", tone: "crit", run: (r) => msgRemove("sms-providers", r, `Delete ${r.name}?`, "This cannot be undone.", reload, [`${nRoutes(r.id)} route(s) through it are deleted`, "Its past texts keep their history"]) } : null,
    ].filter(Boolean),
    emptyTitle: "No providers yet", emptyText: "Any SMS service with an HTTP API works: tell the switch how to call it." });
}
async function smsProviderPage(root, id) {
  const ed = msgEditable(), money = !hidePrices();
  if (state.head) state.head.hidden = true;
  const [p, st] = await Promise.all([GET(`sms-providers/${id}`), GET(`sms/providers/${id}/stats?days=14`)]);
  const reload = () => smsProviderPage(root, id);
  const t = st.totals, dp = smsPct(t.delivered, t.texts);
  const traffic = (el) => el.replaceChildren(h("div", { class: "grid" },
    h("div", { class: "kgrid kstrip" },
      ktile("Sent", fmtInt(t.texts), { caption: "last 14 days", spark: st.by_day.map((d) => d.texts) }),
      ktile("Delivered", dp == null ? "—" : `${dp}%`, { caption: `${fmtInt(t.delivered)} texts`, tone: "ok" }),
      ktile("Failed", fmtInt(t.failed), { tone: t.failed ? "crit" : "" }),
      money ? ktile("Our cost", fmtMoney(t.cost)) : null,
      money ? ktile("Profit", fmtMoney(t.profit), { tone: Number(t.profit) >= 0 ? "ok" : "crit", caption: `${fmtMoney(t.revenue)} paid` }) : null),
    h("div", { class: "nm-two" },
      h("div", { class: "card" }, cardHead("By day", null, "Texts sent through this provider"),
        table([{ label: "Day", render: (d) => fmtDate(d.day), plain: true }, { label: "Texts", num: true, key: "texts" }, { label: "Parts", num: true, key: "parts" },
          { label: "Delivered", num: true, key: "delivered" }, { label: "Failed", num: true, key: "failed" },
          money ? { label: "Cost", num: true, render: (d) => fmtMoney(d.cost) } : null, money ? { label: "Paid", num: true, render: (d) => fmtMoney(d.revenue) } : null],
        [...st.by_day].reverse(), { emptyTitle: "No texts in 14 days" })),
      h("div", { class: "card" }, cardHead("By country", null, "Last 14 days"),
        table([{ label: "Country", key: "country", plain: true }, { label: "Texts", num: true, key: "texts" }, { label: "Delivered", num: true, key: "delivered" },
          { label: "Failed", num: true, key: "failed" }, money ? { label: "Profit", num: true, render: (c) => fmtMoney(c.profit) } : null],
        st.by_country, { emptyTitle: "No texts in 14 days" })))));
  const texts = (el) => listPage(el, { path: "sms/messages", params: { provider_id: id }, screen: "messaging", columnsKey: "sms-provider-texts", headActions: false,
    searchHint: "Number or ID", facets: [{ label: "Delivered", params: { status: "delivered" } }, { label: "Failed", params: { status: "failed" } }],
    columns: smsLogColumns(money).filter((c) => c && c.key !== "provider"), onRow: (r) => smsDetail(r), emptyTitle: "No texts through this provider yet." });
  const routes = (el) => subList(el, { path: "sms-routes", screen: "messaging", noun: "routes", filter: { provider_id: id },
    intro: "Numbers starting with these prefixes go through this provider. The longest matching prefix across all providers wins.",
    columns: [{ label: "Prefix", render: (r) => (r.prefix ? r.prefix : h("span", { class: "muted" }, "every other number")) }],
    fields: [{ name: "prefix", label: "Prefix", help: "Digits, like 44. Empty catches every number with no other route." }],
    newLabel: "Add route", editTitle: "Edit route", emptyTitle: "No routes yet.", emptyText: "Add a prefix to send texts through this provider." });
  const setup = (el) => {
    const f = form(msgSpan(smsProviderFields()), p);
    el.replaceChildren(h("div", { class: "card" }, h("div", { class: "card-body" }, f.el,
      ed ? h("div", { class: "nm-actions" }, h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
        await run(() => api("PATCH", `sms-providers/${id}`, f.read()), "Provider saved."); reload();
      }) }, "Save setup")) : null)));
  };
  const shell = detailShell({
    back: { href: "#/sms-providers", label: "All providers" }, title: p.name,
    status: msgBadge(p.status === "active" ? "active" : "disabled", p.status === "active" ? "On" : "Off"),
    sub: `${p.method} ${p.url}`,
    metas: [{ label: "Routes", value: fmtInt(st.routes.length) }, money ? { label: "Cost per part", value: fmtMoney(p.cost, 4) } : null, { label: "Per second", value: String(p.max_per_second) }],
    actions: [h("button", { class: "btn", type: "button", onclick: () => smsHooks(p) }, "Webhooks"),
      ed ? h("button", { class: "btn", type: "button", onclick: () => smsTestSend(reload, p.name) }, "Send test SMS") : null,
      ed ? h("button", { class: "btn", type: "button", onclick: busy(async () => {
        const on = p.status === "active";
        await run(() => api("PATCH", `sms-providers/${id}`, { status: on ? "disabled" : "active" }), on ? "Provider switched off." : "Provider switched on."); reload();
      }) }, icon("l-power"), p.status === "active" ? "Switch off" : "Switch on") : null].filter(Boolean),
    tabs: [{ key: "traffic", label: "Traffic", load: traffic }, { key: "texts", label: "Texts", count: t.texts, load: texts },
      { key: "routes", label: "Routes", count: st.routes.length, load: routes }, { key: "setup", label: "Setup", load: setup }],
  });
  root.replaceChildren(shell.el);
}

// ================================================================== SMS: sell prices
async function pageSmsPrices(root) {
  const ed = msgEditable(), money = !hidePrices();
  const [routes, provs] = await Promise.all([GET("sms-routes?limit=1000").then((r) => r.rows).catch(() => []), GET("sms-providers?limit=200").then((r) => r.rows).catch(() => [])]);
  const catchAll = routes.some((r) => !r.prefix);
  const routeOf = (prefix) => {
    let best = null;
    for (const r of routes) if ((r.prefix === "" || String(prefix).startsWith(r.prefix)) && (!best || r.prefix.length > best.prefix.length)) best = r;
    return best;
  };
  const provOf = (pr) => { const r = routeOf(pr.prefix); return r ? provs.find((x) => x.id === r.provider_id) : null; };
  const margin = (pr) => { const p = provOf(pr); return p ? Number(pr.price) - Number(p.cost) : null; };
  const strip = h("div", { class: "kgrid kstrip" });
  const reload = () => pageSmsPrices(root);
  const fields = [{ type: "heading", label: "Destination" }, { name: "prefix", label: "Prefix", required: true, help: "Digits, like 44 or 1212. The longest matching prefix wins." },
    { name: "country", label: "Country", help: "Shown to customers on their price list." },
    { type: "heading", label: "Price" }, { name: "price", label: "Price per part", type: "money", required: true, help: "What the customer pays for one part (160 GSM / 70 Unicode characters)." }];
  const file = h("input", { type: "file", accept: ".csv,text/csv", hidden: true, onchange: async () => {
    const fl = file.files[0]; file.value = ""; if (!fl) return;
    importReport(await uploadCSV("sms-prices/import", fl).catch(() => null)); reload();
  } });
  msgHead("Sell prices", "What customers pay per text part, by country prefix. A number with no price cannot be texted.",
    ed ? [h("button", { class: "btn", type: "button", title: "CSV columns: prefix,country,price — for example 44,United Kingdom,0.035", onclick: () => file.click() }, icon("l-upload"), "Import"), file] : null,
    ed ? h("button", { class: "btn primary", type: "button", onclick: () => msgEdit({ path: "sms-prices", fields, newLabel: "Add price", reload }) }, icon("plus"), "Add price") : null);
  root.replaceChildren(strip);
  await localList(root, { key: "sms-prices", fetch: async () => (await GET("sms-prices?limit=5000")).rows, searchHint: "Country or prefix",
    search: (r) => `${r.prefix} ${r.country}`,
    chips: [{ label: "Has a route", test: (r) => !!routeOf(r.prefix) }, { label: "No route", test: (r) => !routeOf(r.prefix) },
      money ? { label: "Losing money", test: (r) => (margin(r) ?? 0) < 0 } : null].filter(Boolean),
    onData: (rows) => strip.replaceChildren(
      ktile("Countries we can text", fmtInt(rows.filter((r) => routeOf(r.prefix)).length), { caption: catchAll ? "a catch-all route exists" : "priced and routed" }),
      ktile("Prices set", fmtInt(rows.length)),
      ktile("Without a route", fmtInt(rows.filter((r) => !routeOf(r.prefix)).length), { tone: rows.some((r) => !routeOf(r.prefix)) ? "warn" : "", caption: "texts to these fail" }),
      money ? ktile("Losing money", fmtInt(rows.filter((r) => (margin(r) ?? 0) < 0).length), { tone: rows.some((r) => (margin(r) ?? 0) < 0) ? "crit" : "ok", caption: "price below provider cost" }) : null),
    columns: [
      { label: "Prefix", key: "prefix", render: (r) => h("span", { class: "mono" }, r.prefix) },
      { label: "Country", key: "country" },
      { label: "Price per part", key: "price", num: true, render: (r) => fmtMoney(r.price, 4) },
      { label: "Provider", key: "provider", render: (r) => { const p = provOf(r); return p ? p.name : msgBadge("failed", "No route"); } },
      money ? { label: "Cost per part", key: "cost", num: true, render: (r) => { const p = provOf(r); return p ? fmtMoney(p.cost, 4) : ""; } } : null,
      money ? { label: "Margin", key: "margin", num: true, render: (r) => { const m = margin(r); return m == null ? "" : h("span", { class: m >= 0 ? "good" : "bad" }, fmtMoney(m, 4)); } } : null,
    ],
    onRow: ed ? (r) => msgEdit({ path: "sms-prices", fields, row: r, editTitle: "Edit price", reload }) : null,
    actions: ed ? () => [{ label: "Edit", icon: "l-edit", run: (r) => msgEdit({ path: "sms-prices", fields, row: r, editTitle: "Edit price", reload }) },
      { label: "Delete", icon: "l-trash", tone: "crit", run: (r) => msgRemove("sms-prices", r, `Delete the price for ${r.prefix}?`, "Texts to these numbers are refused until a price is set again.", reload) }] : null,
    emptyTitle: "No prices yet", emptyText: "Add a price per country, or import a CSV." });
}

// ================================================================== SMS: routing
async function pageSmsRouting(root) {
  const ed = msgEditable(), money = !hidePrices();
  const provs = (await GET("sms-providers?limit=200")).rows;
  const reload = () => pageSmsRouting(root);
  const fields = [{ type: "heading", label: "Route" }, { name: "prefix", label: "Prefix", help: "Digits, like 44. Empty catches every number with no other route." },
    { name: "provider_id", label: "Provider", type: "select", int: true, required: true, search: true, options: opts(provs), help: "Texts to numbers with this prefix go through it." }];
  msgHead("Routing", "Which provider sends to which numbers. The longest matching prefix wins; an empty prefix catches every other number.",
    ed ? h("button", { class: "btn primary", type: "button", onclick: () => msgEdit({ path: "sms-routes", fields, newLabel: "Add route", reload }) }, icon("plus"), "Add route") : null);
  const num = h("input", { type: "text", placeholder: "447700900123", "aria-label": "Phone number", class: "mono" });
  const out = h("div", { class: "msg-check-out" });
  const check = busy(async () => {
    const r = await run(() => GET(`sms/route-check?number=${encodeURIComponent(num.value)}`));
    out.replaceChildren(h("div", { class: "msg-kvs" },
      msgRow("Number", msgNum(r.number)), msgRow("Country", r.country || "—"),
      msgRow("Customer price per part", r.price == null ? msgBadge("failed", "No price: refused") : fmtMoney(r.price, 4)),
      msgRow("Provider", r.provider == null ? msgBadge("failed", "No route: refused") : `${r.provider} (route ${r.route_prefix ? r.route_prefix : "catch-all"})`),
      money && r.cost != null ? msgRow("Provider cost per part", fmtMoney(r.cost, 4)) : null,
      msgRow("Sender rule", r.sender_rule === "fixed" ? `Fixed sender ${r.sender_rule_sender}` : r.sender_rule === "number" ? "Numbers only" : "Any approved sender"),
      msgRow("Opted out", r.opted_out ? msgBadge("failed", "Yes: refused") : "No")));
  });
  num.addEventListener("keydown", (e) => { if (e.key === "Enter") check(e); });
  root.replaceChildren(h("div", { class: "card" }, cardHead("Check a number", null, "What would happen to a text sent there now"),
    h("div", { class: "card-body" }, h("div", { class: "msg-check" }, num, h("button", { class: "btn primary", type: "button", onclick: check }, "Check")), out)));
  await localList(root, { key: "sms-routes", fetch: async () => (await GET("sms-routes?limit=1000")).rows, searchHint: "Prefix or provider",
    search: (r) => `${r.prefix} ${nameIn(provs, r.provider_id)}`,
    chips: provs.slice(0, 6).map((p) => ({ label: p.name, test: (r) => r.provider_id === p.id })),
    columns: [{ label: "Prefix", key: "prefix", render: (r) => (r.prefix ? h("span", { class: "mono" }, r.prefix) : h("span", { class: "muted" }, "every other number")) },
      { label: "Provider", key: "provider_id", render: (r) => nameIn(provs, r.provider_id) },
      { label: "Provider status", key: "status", render: (r) => { const p = provs.find((x) => x.id === r.provider_id); return p ? msgBadge(p.status === "active" ? "active" : "disabled", p.status === "active" ? "On" : "Off") : ""; } }],
    onRow: ed ? (r) => msgEdit({ path: "sms-routes", fields, row: r, editTitle: "Edit route", reload }) : null,
    actions: ed ? () => [{ label: "Edit", icon: "l-edit", run: (r) => msgEdit({ path: "sms-routes", fields, row: r, editTitle: "Edit route", reload }) },
      { label: "Delete", icon: "l-trash", tone: "crit", run: (r) => msgRemove("sms-routes", r, `Delete the route for ${r.prefix ? r.prefix : "every other number"}?`, "Texts to these numbers use the next matching route, or are refused.", reload) }] : null,
    emptyTitle: "No routes yet.", emptyText: "One route with an empty prefix sends everything through one provider." });
}

// ================================================================== SMS: sender names
function smsSenderReview(r, status, reload) {
  const f = form([{ type: "heading", label: "Decision" }, { name: "note", label: status === "approved" ? "Note (optional)" : "Reason", type: "textarea", required: status === "rejected",
    help: "The customer sees it." }]);
  const close = drawer(status === "approved" ? `Approve ${r.sender}?` : `Reject ${r.sender}?`, h("div", {},
    h("div", { class: "msg-kvs" }, msgRow("Customer", r.customer), msgRow("Use", r.use_case)), f.el),
  [h("button", { class: "btn " + (status === "approved" ? "primary" : "danger"), onclick: busy(async () => {
    await run(() => api("POST", `sms/senders/${r.id}/review`, { status, note: f.read().note }), status === "approved" ? "Approved." : "Rejected.");
    close(); reload();
  }) }, status === "approved" ? "Approve" : "Reject")]);
}
async function pageSmsSenders(root) {
  const ed = msgEditable();
  await listPage(root, {
    path: "sms/senders", screen: "messaging", columnsKey: "sms-senders",
    intro: "Names customers asked to send texts from (letters instead of a number). A name works only after you approve it.",
    searchHint: "Name or customer",
    facets: [{ label: "Waiting", params: { status: "pending" } }, { label: "Approved", params: { status: "approved" } }, { label: "Rejected", params: { status: "rejected" } }],
    columns: [
      { label: "Sender name", key: "sender", render: (r) => h("span", { class: "mono" }, r.sender) },
      { label: "Customer", key: "customer" },
      { label: "What it is for", key: "use_case", cls: "wrap" },
      { label: "Status", key: "status", render: (r) => msgBadge(r.status, r.status === "pending" ? "Waiting" : r.status) },
      { label: "Note", key: "note", cls: "wrap", render: (r) => noPlus(r.note) || h("span", { class: "faint" }, "—") },
      { label: "Asked", key: "created_at", render: (r) => fmtTime(r.created_at) },
      { label: "Reviewed", key: "reviewed_at", render: (r) => (r.reviewed_at ? `${fmtTime(r.reviewed_at)} · ${r.reviewed_by}` : h("span", { class: "faint" }, "—")) },
    ],
    actions: ed ? (r, load) => [
      { label: "Approve", tone: "ok", show: () => r.status !== "approved", run: () => smsSenderReview(r, "approved", load) },
      { label: "Reject", tone: "crit", show: () => r.status !== "rejected", run: () => smsSenderReview(r, "rejected", load) }] : null,
    emptyTitle: "No sender names yet", emptyText: "Customers ask for names on their SMS page.",
  });
}

// ================================================================== SMS: sender ID by country
async function pageSmsSenderRules(root) {
  const ed = msgEditable();
  const reload = () => pageSmsSenderRules(root);
  const RULES = [["any", "Any approved sender"], ["number", "Phone numbers only"], ["fixed", "One fixed sender"]];
  const fields = [{ type: "heading", label: "Country" }, { name: "prefix", label: "Country prefix", required: true, placeholder: "1", help: "The dialling code, like 1 or 44. The longest match wins." },
    { name: "country", label: "Country", placeholder: "United States" },
    { type: "heading", label: "Sender" },
    { name: "rule", label: "Sender allowed", type: "select", options: RULES, help: "Many countries refuse letters as the sender; some carriers want one fixed sender." },
    { name: "sender", label: "Fixed sender", placeholder: "18005550100", help: "Only for One fixed sender: every text to this country carries it." },
    { name: "note", label: "Note", help: "For staff only." }];
  msgHead("Sender ID by country", "What each country accepts as the sender. Texts that break the rule are refused before they are charged.",
    ed ? h("button", { class: "btn primary", type: "button", onclick: () => msgEdit({ path: "sms-sender-rules", fields, defaults: { rule: "any" }, newLabel: "Add country rule", reload }) }, icon("plus"), "Add country rule") : null);
  await localList(root, { key: "sms-sender-rules", fetch: async () => (await GET("sms-sender-rules?limit=1000")).rows, searchHint: "Country or prefix",
    search: (r) => `${r.prefix} ${r.country} ${r.sender}`,
    chips: RULES.map(([v, l]) => ({ label: l, test: (r) => r.rule === v })),
    columns: [{ label: "Prefix", key: "prefix", render: (r) => h("span", { class: "mono" }, r.prefix) }, { label: "Country", key: "country" },
      { label: "Sender allowed", key: "rule", render: (r) => (RULES.find((x) => x[0] === r.rule) || [r.rule, r.rule])[1] },
      { label: "Fixed sender", key: "sender", render: (r) => (r.rule === "fixed" ? h("span", { class: "mono" }, r.sender) : h("span", { class: "faint" }, "—")) },
      { label: "Note", key: "note", cls: "wrap" }],
    onRow: ed ? (r) => msgEdit({ path: "sms-sender-rules", fields, row: r, editTitle: "Edit country rule", reload }) : null,
    actions: ed ? () => [{ label: "Edit", icon: "l-edit", run: (r) => msgEdit({ path: "sms-sender-rules", fields, row: r, editTitle: "Edit country rule", reload }) },
      { label: "Delete", icon: "l-trash", tone: "crit", run: (r) => msgRemove("sms-sender-rules", r, `Delete the rule for ${r.prefix}?`, "Texts to this country accept any approved sender again.", reload) }] : null,
    emptyTitle: "No country rules", emptyText: "Without a rule a country takes any approved sender." });
}

// ================================================================== SMS: numbers
async function pageSmsNumbers(root) {
  const ed = msgEditable();
  await listPage(root, {
    path: "sms/numbers", screen: "messaging", columnsKey: "sms-numbers",
    intro: "Customers' numbers and whether texting is on. Texts arriving on a number reach its holder's SMS inbox.",
    searchHint: "Number or customer",
    facets: [{ label: "Texting on", params: { texting: "1" } }, { label: "Calls only", params: { texting: "0" } }],
    columns: [
      { label: "Number", key: "number", render: (r) => h("span", { class: "mono" }, msgNum(r.number)) },
      { label: "Customer", key: "customer" },
      { label: "Type", key: "number_type", render: (r) => h("span", { class: "mono" }, String(r.number_type || "").toUpperCase()) },
      { label: "Status", key: "status", render: (r) => msgBadge(r.status === "active" ? "active" : "pending", r.status) },
      { label: "Texting", key: "sms_enabled", render: (r) => (r.sms_enabled ? msgBadge("active", "Texting") : h("span", { class: "muted" }, "Calls only")) },
      { label: "Sent", key: "sent", num: true, render: (r) => fmtInt(r.sent) },
      { label: "Received", key: "received", num: true, render: (r) => fmtInt(r.received) },
    ],
    actions: ed ? (r, load) => [
      { label: "Turn texting on", tone: "ok", show: () => !r.sms_enabled, run: busy(async () => { await run(() => api("POST", `sms/numbers/${r.id}`, { sms_enabled: true }), "Texting on."); load(); }) },
      { label: "Turn texting off", show: () => !!r.sms_enabled, run: busy(async () => { await run(() => api("POST", `sms/numbers/${r.id}`, { sms_enabled: false }), "Texting off."); load(); }) },
      { label: "Texts", icon: "l-list", run: () => { location.hash = `#/sms?q=${r.number}`; } }] : null,
    emptyTitle: "No customer numbers", emptyText: "Numbers show here once a customer holds one.",
  });
}

// ================================================================== SMS: bulk sends
async function pageSmsJobs(root) {
  const ed = msgEditable(), money = !hidePrices();
  await listPage(root, {
    path: "sms/jobs", screen: "messaging", columnsKey: "sms-jobs",
    intro: "Texts customers sent to many numbers at once. Stopping a send refunds the texts not yet sent.",
    searchHint: "Name, sender or customer",
    facets: [{ label: "Running", params: { status: "running" } }, { label: "Done", params: { status: "done" } }, { label: "Cancelled", params: { status: "cancelled" } }],
    columns: [
      { label: "#", key: "id", render: (r) => "#" + r.id },
      { label: "Name", key: "name" },
      { label: "Customer", key: "customer" },
      { label: "Sender", key: "sender", render: (r) => (r.sender ? h("span", { class: "mono" }, r.sender) : h("span", { class: "faint" }, "default")) },
      { label: "Numbers", key: "total", num: true, render: (r) => fmtInt(r.total) },
      { label: "Sent", key: "sent", num: true, render: (r) => fmtInt(r.sent) },
      { label: "Delivered", key: "delivered", num: true, render: (r) => fmtInt(r.delivered) },
      { label: "Failed", key: "failed", num: true, render: (r) => h("span", { class: r.failed ? "bad" : "" }, fmtInt(r.failed)) },
      { label: "Refused", key: "refused", num: true, render: (r) => fmtInt(r.refused) },
      { label: "Spent", key: "spent", num: true, render: (r) => fmtMoney(r.spent, money ? 4 : 2) },
      { label: "Status", key: "status", render: (r) => msgBadge(r.status) },
      { label: "Started", key: "created_at", render: (r) => fmtTime(r.created_at) },
    ],
    actions: (r, load) => [
      { label: "Texts", icon: "l-list", run: () => { location.hash = `#/sms?job_id=${r.id}`; } },
      ed ? { label: "Stop", tone: "crit", show: () => r.status === "running", run: async () => {
        if (!await confirmBox(`Stop bulk send #${r.id}?`, "Texts already sent stay sent.", "Stop", true, { impact: [`${fmtInt(r.waiting)} text(s) not yet sent are cancelled and refunded to ${r.customer}`] })) return;
        const res = await run(() => api("POST", `sms/jobs/${r.id}/cancel`, {})); toast(res.message); load();
      } } : null].filter(Boolean),
    onRow: (r) => { location.hash = `#/sms?job_id=${r.id}`; },
    emptyTitle: "No bulk sends yet", emptyText: "Customers start them on their SMS page.",
  });
}

// ================================================================== SMS: opt-outs
async function pageSmsOptouts(root) {
  const ed = msgEditable();
  const fields = [{ type: "heading", label: "Opt-out" }, { name: "number", label: "Number", required: true, placeholder: "447700900123", help: "International form. Texts to it are refused." },
    { name: "source", label: "Why", type: "select", options: [["staff", "Added by staff"], ["customer", "Customer asked"], ["stop", "Replied STOP"]] },
    { name: "note", label: "Note", help: "For staff only." }];
  await listPage(root, {
    path: "sms-optouts", screen: "messaging", columnsKey: "sms-optouts",
    intro: "Numbers that must not get texts. A reply with a stop word adds the number here by itself.",
    searchHint: "Number or note",
    facets: [{ label: "Replied STOP", params: { source: "stop" } }, { label: "Added by staff", params: { source: "staff" } }, { label: "Customer asked", params: { source: "customer" } }],
    columns: [{ label: "Number", key: "number", render: (r) => h("span", { class: "mono" }, msgNum(r.number)) },
      { label: "Why", key: "source", render: (r) => ({ stop: "Replied STOP", staff: "Added by staff", customer: "Customer asked" })[r.source] || r.source },
      { label: "Note", key: "note", cls: "wrap" }, { label: "Added", key: "created_at", render: (r) => fmtTime(r.created_at) }],
    actions: ed ? (r, load) => [{ label: "Remove", icon: "l-trash", tone: "crit", run: () => msgRemove("sms-optouts", r, `Allow texts to ${msgNum(r.number)} again?`, "Only do this when the person asked to get texts again.", load) }] : null,
    onNew: (load) => msgEdit({ path: "sms-optouts", fields, defaults: { source: "staff" }, newLabel: "Add number", reload: load }), newLabel: "Add number",
    importHelp: "CSV columns: number,source,note",
    emptyTitle: "No opt-outs", emptyText: "Numbers that replied STOP show here.",
  });
}

// ================================================================== SMS: settings
async function pageSmsSettings(root) {
  const sw = await GET("messaging/switches");
  msgHead("SMS Settings", "Switch texting on for customers and set the limits every text is checked against.");
  const fields = [
    { name: "sms_enabled", label: "SMS for customers", type: "bool", help: "When on, customers can send texts from the portal and read texts sent to their numbers." },
    { name: "sms_default_sender", label: "Default sender", help: "Used when a customer sends without choosing a sender. A number or a name of up to 11 letters.", placeholder: "AnyCall" },
    { name: "sms_daily_limit", label: "Texts per customer per day", type: "number", help: "0 means no limit. Counted from midnight UTC." },
    { name: "sms_max_parts", label: "Parts per text", type: "number", help: "Longest text a customer may send, 1 to 10 parts." },
    { name: "sms_stop_words", label: "Stop words", help: "A reply with one of these words opts the sender out. Comma separated.", placeholder: "STOP,UNSUBSCRIBE" },
  ];
  root.replaceChildren(settingList(fields, sw, { editable: msgEditable(),
    onSave: (name, v) => api("PUT", "messaging/switches", { [name]: typeof v === "boolean" ? (v ? "1" : "0") : String(v ?? "") }) }));
}

// ================================================================== eSIM: overview
async function pageEsimOverview(root) {
  const money = !hidePrices();
  const d = await GET("esim/overview");
  const btn = await msgSwitchButton("esim_enabled", "eSIM", () => pageEsimOverview(root));
  msgHead("eSIM Overview", "What eSIMs sold, what they earned and what needs a look.", btn,
    h("a", { class: "btn", href: "#/esim-orders" }, "Orders"), h("a", { class: "btn primary", href: "#/esim-packages" }, "Packages"));
  const max = Math.max(1, ...d.by_day.map((x) => Number(x.revenue)));
  const days = [];
  for (let i = 13; i >= 0; i--) { const t = new Date(Date.now() - i * 864e5); days.push(t.toISOString().slice(0, 10)); }
  const by = Object.fromEntries(d.by_day.map((x) => [String(x.day).slice(0, 10), x]));
  const bars = h("div", { class: "sms-strip", role: "img", "aria-label": "eSIM revenue per day over 14 days" }, days.map((day) => {
    const x = by[day] || { orders: 0, revenue: 0, profit: 0 };
    const col = h("div", { class: "sms-col", title: `${day}: ${x.orders} sold · ${fmtMoney(x.revenue)}${money ? " · " + fmtMoney(x.profit) + " profit" : ""}` });
    const bar = h("div", { class: "sms-bar" });
    if (Number(x.revenue)) { const seg = h("i", { class: "d" }); seg.style.height = `${(Number(x.revenue) / max) * 100}%`; bar.append(seg); }
    col.append(bar, h("span", {}, day.slice(8)));
    return col;
  }));
  root.replaceChildren(h("div", { class: "grid" },
    h("div", { class: "kgrid kstrip" },
      ktile("eSIMs sold", fmtInt(d.orders_30d), { caption: `${fmtInt(d.orders_today)} today`, spark: days.map((x) => (by[x] || {}).orders || 0) }),
      ktile("Revenue, 30 days", fmtMoney(d.revenue_30d), { caption: `${fmtMoney(d.revenue_today)} today` }),
      money ? ktile("Profit, 30 days", fmtMoney(d.profit_30d), { tone: Number(d.profit_30d) >= 0 ? "ok" : "crit", caption: `${fmtMoney(d.profit_today)} today` }) : null,
      ktile("Active eSIMs", fmtInt(d.ready), { caption: "installed codes sold" }),
      ktile("Waiting for a code", fmtInt(d.pending), { tone: d.pending ? "warn" : "", href: d.pending ? "#/esim-orders" : null }),
      ktile("Failed, 30 days", fmtInt(d.failed_30d), { tone: d.failed_30d ? "crit" : "", caption: "refunded" }),
      ktile("Own stock left", fmtInt(d.stock_available), { caption: `${fmtInt(d.packages_active)} packages on sale` })),
    h("div", { class: "nm-two" },
      h("div", { class: "card" }, cardHead("Revenue by day", null, "Last 14 days"), h("div", { class: "card-body" }, bars)),
      h("div", { class: "card" }, cardHead("Best sellers", h("a", { class: "btn small", href: "#/esim-packages" }, "All packages"), "Last 30 days"),
        table([{ label: "Package", key: "package", plain: true }, { label: "Region", key: "region" }, { label: "Sold", num: true, key: "orders" },
          { label: "Revenue", num: true, render: (x) => fmtMoney(x.revenue) }], d.top_packages, { emptyTitle: "Nothing sold in 30 days" })))));
}

// ================================================================== eSIM: packages
async function pageEsimPackages(root) {
  const ed = msgEditable(), money = !hidePrices();
  const [sup, counts] = await Promise.all([GET("esim-providers?limit=200").then((r) => r.rows), GET("esim/stock-counts")]);
  const reload = () => pageEsimPackages(root);
  const kindOf = (id) => (sup.find((s) => s.id === id) || {}).kind;
  const btn = await msgSwitchButton("esim_enabled", "eSIM", reload);
  const fields = [
    { type: "heading", label: "Package" },
    { name: "name", label: "Name", required: true, placeholder: "Europe 5 GB", help: "Customers see this name." },
    { name: "region", label: "Country or region", placeholder: "Europe" },
    { name: "countries", label: "Country codes", placeholder: "DE, FR, IT", help: "Where the eSIM works, for the customer's search." },
    { name: "data_mb", label: "Data in MB", type: "number", help: "1024 MB is 1 GB." },
    { name: "days", label: "Valid days", type: "number", help: "Counted from the day the eSIM is installed." },
    { type: "heading", label: "Supplier" },
    { name: "provider_id", label: "Supplier", type: "select", int: true, required: true, search: true, options: opts(sup) },
    { name: "provider_code", label: "Supplier's package code", help: "Only for API suppliers." },
    { type: "heading", label: "Price" },
    money ? { name: "cost", label: "Your cost", type: "money", help: "Never shown to customers." } : null,
    { name: "price", label: "Customer price", type: "money", required: true, help: "Taken from the customer's balance when they buy." },
    { name: "description", label: "Note for customers", help: "Shown on the package card." },
    { name: "status", label: "Status", type: "select", options: [["active", "On sale"], ["disabled", "Off"]] },
  ];
  msgHead("eSIM packages", "What customers can buy. Packages from your own stock sell only while codes are left.", btn,
    ed && sup.length ? h("button", { class: "btn primary", type: "button", onclick: () => msgEdit({ path: "esim-packages", fields, defaults: { status: "active", days: 30, data_mb: 1024, provider_id: sup[0].id }, newLabel: "Add package", reload }) }, icon("plus"), "Add package") : null);
  if (!sup.length) { root.replaceChildren(stateEmpty("Add a supplier first.", "Packages come from a supplier: codes you load yourself, or a supplier's API.", h("a", { class: "btn primary", href: "#/esim-suppliers" }, "Suppliers"))); return; }
  await localList(root, { key: "esim-packages", fetch: async () => (await GET("esim-packages?limit=2000")).rows, searchHint: "Name or country",
    search: (r) => `${r.name} ${r.region} ${r.countries}`,
    chips: [{ label: "On sale", test: (r) => r.status === "active" }, { label: "Off", test: (r) => r.status !== "active" },
      { label: "Own stock", test: (r) => kindOf(r.provider_id) === "manual" }, { label: "Sold out", test: (r) => kindOf(r.provider_id) === "manual" && !counts[r.id] }],
    columns: [
      { label: "Package", key: "name" },
      { label: "Supplier", key: "provider_id", render: (r) => nameIn(sup, r.provider_id) },
      { label: "Country or region", key: "region", render: (r) => h("span", {}, r.region || "—", r.countries ? h("span", { class: "faint" }, `  ${r.countries}`) : null) },
      { label: "Data", key: "data_mb", num: true, render: (r) => mbText(r.data_mb) },
      { label: "Days", key: "days", num: true },
      money ? { label: "Cost", key: "cost", num: true, render: (r) => fmtMoney(r.cost) } : null,
      { label: "Customer price", key: "price", num: true, render: (r) => fmtMoney(r.price) },
      money ? { label: "Profit", key: "profit", num: true, render: (r) => { const p = Number(r.price) - Number(r.cost); return h("span", { class: p >= 0 ? "good" : "bad" }, fmtMoney(p)); } } : null,
      { label: "Stock", key: "stock", num: true, render: (r) => (kindOf(r.provider_id) === "manual" ? h("span", { class: counts[r.id] ? "" : "bad" }, fmtInt(counts[r.id] || 0)) : h("span", { class: "muted" }, "API")) },
      { label: "Status", key: "status", render: (r) => msgBadge(r.status === "active" ? "active" : "disabled", r.status === "active" ? "On sale" : "Off") },
    ],
    onRow: ed ? (r) => msgEdit({ path: "esim-packages", fields, row: r, editTitle: "Edit package", reload }) : null,
    actions: ed ? () => [
      { label: "Edit", icon: "l-edit", run: (r) => msgEdit({ path: "esim-packages", fields, row: r, editTitle: "Edit package", reload }) },
      { label: "Codes", icon: "l-list", show: (r) => kindOf(r.provider_id) === "manual", run: (r) => esimStock(r) },
      { label: "Delete", icon: "l-trash", tone: "crit", run: (r) => msgRemove("esim-packages", r, `Delete ${r.name}?`, "This cannot be undone. A package with orders cannot be deleted; switch it off instead.", reload) }] : null,
    emptyTitle: "No packages yet", emptyText: "Add a package customers can buy." });
}
function esimStock(pkg) {
  const box = h("div");
  drawer(`Codes for ${pkg.name}`, box, [], { wide: true, sub: "Each code is sold once." });
  subList(box, {
    path: "esim-stock", screen: "messaging", noun: "codes", filter: { package_id: pkg.id }, search: "ICCID or code", confirmDelete: "Delete this code?",
    intro: "An activation code starts with LPA:1$ and is the text inside the supplier's QR code.",
    importPath: "esim-stock/import", importQuery: `?package_id=${pkg.id}`, importHelp: "CSV columns: iccid,lpa",
    columns: [{ label: "ICCID", render: (r) => h("span", { class: "mono" }, r.iccid) }, { label: "Activation code", render: (r) => h("span", { class: "msg-clip mono" }, secretText(r, "lpa")) },
      { label: "Status", render: (r) => msgBadge(r.status) }],
    fields: [{ type: "heading", label: "Code" }, { name: "iccid", label: "ICCID", help: "Optional. The SIM's serial number." },
      { name: "lpa", label: "Activation code", required: true, placeholder: "LPA:1$smdp.example.com$ABC123", help: "Starts with LPA:1$. Sold once." }],
    newLabel: "Add code", noEdit: true,
  });
}

// ================================================================== eSIM: suppliers
function esimSupplierFields() {
  return [
    { type: "heading", label: "Supplier" },
    { name: "name", label: "Name", required: true, help: "Staff see this name; customers never do." },
    { name: "kind", label: "Kind", type: "select", options: [["manual", "Own stock"], ["http", "API"]], help: "Own stock: you load codes yourself. API: the switch orders each eSIM when a customer buys." },
    { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["disabled", "Off"]] },
    { type: "heading", label: "API (leave empty for own stock)" },
    { name: "order_url", label: "Order address", placeholder: "https://api.example.com/orders", help: "Called once for every eSIM a customer buys." },
    { name: "method", label: "Method", type: "select", options: [["POST", "POST"], ["GET", "GET"]] },
    { name: "content_type", label: "Body", type: "select", options: [["json", "JSON"], ["form", "Form"]] },
    { name: "body_template", label: "Body template", type: "textarea", placeholder: '{"package":"{package}","reference":"{ref}"}', help: "{package} is the package's supplier code." },
    { type: "heading", label: "Sign-in" },
    { name: "auth_header", label: "Key header", placeholder: "Authorization" },
    { name: "auth_value", label: "Key value", type: "password", keepSecret: true, help: "Stored secretly and never shown again." },
    { name: "headers", label: "Other headers", type: "textarea", help: "One per line, Name: value." },
    { type: "heading", label: "Answer" },
    { name: "path_lpa", label: "Activation code in the answer", placeholder: "data.lpa", help: "Dot paths into the JSON answer." },
    { name: "path_iccid", label: "ICCID in the answer", placeholder: "data.iccid" },
    { name: "path_order_id", label: "Order id in the answer", placeholder: "data.order_id" },
    { name: "path_qr_url", label: "QR picture address in the answer" },
    { name: "status_url", label: "Order status address", placeholder: "https://api.example.com/orders/{order_id}", help: "Optional. Asked every few minutes until the code arrives." },
  ];
}
async function pageEsimSuppliers(root) {
  const ed = msgEditable(), money = !hidePrices();
  const reload = () => pageEsimSuppliers(root);
  const [pkgs, counts] = await Promise.all([GET("esim-packages?limit=2000").then((r) => r.rows).catch(() => []), GET("esim/stock-counts").catch(() => ({}))]);
  const pk = (id) => pkgs.filter((p) => p.provider_id === id);
  const fields = esimSupplierFields();
  msgHead("eSIM suppliers", "Where eSIMs come from: codes you load yourself, or a supplier's API.",
    ed ? h("button", { class: "btn primary", type: "button", onclick: () => msgEdit({ path: "esim-providers", fields, defaults: { kind: "manual", status: "active", method: "POST", content_type: "json" }, newLabel: "Add supplier", reload }) }, icon("plus"), "Add supplier") : null);
  const note = await anycallNote("esim"), slot = h("div");
  root.replaceChildren(...[note, slot].filter(Boolean));
  await localList(slot, { key: "esim-suppliers", fetch: async () => (await GET("esim-providers?limit=200")).rows, searchHint: "Search suppliers…",
    search: (r) => `${r.name} ${r.order_url || ""}`, chips: [{ label: "Own stock", test: (r) => r.kind !== "http" }, { label: "API", test: (r) => r.kind === "http" }],
    columns: [
      { label: "Name", key: "name", render: (r) => [r.name, r.source === "anycall" ? [" ", h("span", { class: "badge ok nodot" }, "Default")] : null] },
      { label: "Kind", key: "kind", render: (r) => (r.kind === "http" ? "API" : "Own stock") },
      { label: "Address", key: "order_url", hideBelow: "lg", render: (r) => h("span", { class: "msg-clip mono" }, r.order_url || "") },
      { label: "Packages", key: "packages", num: true, render: (r) => fmtInt(pk(r.id).length) },
      { label: "On sale", key: "on_sale", num: true, render: (r) => fmtInt(pk(r.id).filter((p) => p.status === "active").length) },
      { label: "Codes left", key: "codes", num: true, render: (r) => (r.kind === "http" ? h("span", { class: "muted" }, "API") : fmtInt(pk(r.id).reduce((n, p) => n + (counts[p.id] || 0), 0))) },
      money ? { label: "Cheapest cost", key: "cost", num: true, render: (r) => { const c = pk(r.id).map((p) => Number(p.cost)); return c.length ? fmtMoney(Math.min(...c)) : ""; } } : null,
      { label: "Status", key: "status", render: (r) => msgBadge(r.status === "active" ? "active" : "disabled", r.status === "active" ? "On" : "Off") },
    ],
    onRow: ed ? (r) => msgEdit({ path: "esim-providers", fields, row: r, editTitle: "Edit supplier", reload }) : null,
    actions: ed ? () => [
      { label: "Edit", icon: "l-edit", run: (r) => msgEdit({ path: "esim-providers", fields, row: r, editTitle: "Edit supplier", reload }) },
      { label: "Packages", icon: "l-list", run: () => { location.hash = "#/esim-packages"; } },
      { label: "Delete", icon: "l-trash", tone: "crit", run: (r) => msgRemove("esim-providers", r, `Delete ${r.name}?`, "This cannot be undone. A supplier with packages cannot be deleted.", reload, [`${pk(r.id).length} package(s) use it`]) }] : null,
    emptyTitle: "No suppliers yet", emptyText: "Add your own stock or an API supplier." });
}

// ================================================================== eSIM: orders
async function pageEsimOrders(root) {
  const money = !hidePrices();
  await listPage(root, {
    path: "esim/orders", screen: "messaging", columnsKey: "esim-orders",
    intro: "Every eSIM bought. Refund puts the price back in the customer's wallet.",
    searchHint: "Customer, package or ICCID",
    facets: [{ label: "Ready", params: { status: "ready" } }, { label: "Waiting", params: { status: "pending" } }, { label: "Failed", params: { status: "failed" } }, { label: "Refunded", params: { status: "refunded" } }],
    columns: [
      { label: "#", key: "id", render: (r) => "#" + r.id },
      { label: "Date", key: "created_at", render: (r) => fmtTime(r.created_at) },
      { label: "Customer", key: "customer" },
      { label: "Package", key: "package", render: (r) => `${r.package} · ${mbText(r.data_mb)} · ${r.days} days` },
      { label: "ICCID", key: "iccid", render: (r) => h("span", { class: "mono" }, r.iccid || "") },
      { label: "Price", key: "price", num: true, render: (r) => fmtMoney(r.price) },
      money ? { label: "Cost", key: "cost", num: true, render: (r) => fmtMoney(r.cost) } : null,
      money ? { label: "Profit", key: "profit", num: true, render: (r) => (r.status === "refunded" || r.status === "failed" ? h("span", { class: "faint" }, "—") : h("span", { class: Number(r.profit) >= 0 ? "good" : "bad" }, fmtMoney(r.profit))) } : null,
      { label: "Status", key: "status", render: (r) => msgBadge(r.status, r.status === "pending" ? "Waiting" : r.status) },
    ],
    actions: msgEditable() ? (r, load) => [{ label: "Refund…", tone: "crit", show: () => r.status === "ready" || r.status === "pending", run: () => esimRefund(r, load) }] : null,
    onRow: (r, reload) => esimOrderDetail(r, reload),
    emptyTitle: "No eSIM orders yet.", emptyText: "Orders show here when customers buy in the portal.",
  });
}
function esimRefund(r, reload, after) {
  const f = form([{ type: "heading", label: "Refund" }, { name: "reason", label: "Reason", type: "textarea", required: true, placeholder: "The eSIM would not install", help: "Shown in the customer's wallet next to the refund." }]);
  const close = drawer(`Refund order #${r.id}?`, h("div", {}, h("p", { class: "muted" }, `${fmtMoney(r.price)} goes back to ${r.customer}. The eSIM code is marked void and not sold again.`), f.el),
    [h("button", { class: "btn danger", onclick: busy(async () => {
      await run(() => api("POST", `esim/orders/${r.id}/refund`, f.read()), "Refunded.");
      close(); after?.(); reload();
    }) }, "Refund")]);
}
function esimOrderDetail(r, reload) {
  const canRefund = msgEditable() && (r.status === "ready" || r.status === "pending");
  let close;
  close = drawer(`eSIM order #${r.id}`, h("div", {},
    r.status === "ready" && !r.secret_hidden ? h("img", { class: "msg-qr", src: `/api/esim/orders/${r.id}/qr.svg`, alt: "QR code to install the eSIM" }) : null,
    msgRow("Status", msgBadge(r.status)), msgRow("Problem", r.error), msgRow("Refund reason", r.refund_reason), msgRow("Customer", r.customer),
    msgRow("Package", `${r.package} · ${mbText(r.data_mb)} · ${r.days} days`), msgRow("Price", fmtMoney(r.price)),
    !hidePrices() ? msgRow("Profit", fmtMoney(r.profit)) : null,
    msgRow("ICCID", r.iccid), msgRow("Activation code", r.lpa ? h("span", { class: "mono msg-break" }, r.lpa) : secretText(r, "lpa")), msgRow("Supplier order", r.provider_ref),
    msgRow("Bought", fmtTime(r.created_at)), msgRow("Ready", fmtTime(r.ready_at))),
  canRefund ? [h("button", { class: "btn danger", onclick: () => esimRefund(r, reload, () => close()) }, "Refund…")] : [], { sub: r.customer, status: msgBadge(r.status) });
}

/* ------------------------------------------------------------------ Default provider: Any Call (Settings tab)
   Any Call is the switch's default SMS and eSIM provider. The admin pastes their Any Call account's API key; the
   switch checks it and loads the SMS provider, routes, prices per country, the eSIM supplier and its packages
   from that account, priced at Any Call's cost + the markups here, and refreshes them once a day. */
const SIGNUP_URL = "https://anycallagency.org/signup?ref=SWITCH";
async function anycallTab(el) {
  let timer = null;
  const ed = can("settings", "edit");
  const when = (t) => (t ? fmtTime(t) : "never");
  const badge = (st) => {
    const m = { ready: ["ok", "Loaded"], syncing: ["warn", "Loading…"], unavailable: ["warn", "Not opened by Any Call"], error: ["err", "Problem"], off: ["", "Not loaded"] }[st] || ["", st];
    return h("span", { class: "badge " + m[0] }, m[1]);
  };
  const row = (label, help, ...right) => h("div", { class: "srow" }, h("div", { class: "srow-l" }, h("b", {}, label), help ? h("p", {}, help) : null),
    h("div", { class: "srow-r" }, ...right.flat().filter(Boolean)));
  const paint = async () => {
    if (timer) { clearTimeout(timer); timer = null; }
    const v = await GET("anycall");
    const st = v.state || {}, a = st.account || {};
    const busyNow = v.running || st.sms?.status === "syncing" || st.esim?.status === "syncing" || st.numbers?.status === "syncing";
    const key = h("input", { type: "password", class: "mono", autocomplete: "off", placeholder: "ack_…", "aria-label": "Any Call API key", style: "width:240px" });
    const pct = (n, label) => h("input", { type: "number", min: "0", max: "1000", step: "0.1", value: String(n), class: "mono", "aria-label": label, style: "width:90px", disabled: !ed });
    const smsM = pct(v.sms_markup, "SMS markup per cent"), esimM = pct(v.esim_markup, "eSIM markup per cent"), numM = pct(v.numbers_markup ?? 30, "Numbers markup per cent");
    const connect = busy(async () => {
      await run(() => api("POST", "anycall/connect", { api_key: key.value.trim(), sms_markup: smsM.value, esim_markup: esimM.value, numbers_markup: numM.value }), "Key accepted. Loading prices, numbers and packages…");
      paint();
    });
    const keyRow = v.connected
      ? row("API key", st.key_error ? null : "Your Any Call account's key. Texts, numbers and eSIMs your customers buy are paid from that account's balance.",
          h("span", { class: "mono muted" }, v.secret_hidden ? HIDDEN : v.key_hint),
          ed ? h("button", { class: "btn xs", type: "button", onclick: (e) => {
            const r = e.currentTarget.closest(".srow-r");
            r.replaceChildren(key, h("button", { class: "btn xs primary", type: "button", onclick: connect }, "Save key"));
            key.focus();
          } }, "Change") : null)
      : row("API key", ["The switch takes calls only with a valid key. In your Any Call portal open API keys and make a key with write access (sending texts and buying eSIMs needs it), then paste it here. No Any Call account yet? ",
          h("a", { href: SIGNUP_URL, target: "_blank", rel: "noopener" }, "Create one free"), "."],
          ed ? [key, h("button", { class: "btn xs primary", type: "button", onclick: connect }, "Connect")] : h("span", { class: "muted" }, "Not set"));
    // each part has its own switch: off = not loaded from Any Call and taken off sale
    const uses = v.uses || { sms: true, numbers: true, esim: true };
    const useSwitch = (name, label) => h("button", { class: "switch", type: "button", role: "switch", "aria-checked": String(uses[name] !== false),
      "aria-label": `Use Any Call for ${label}`, title: uses[name] !== false ? `Stop using Any Call for ${label}` : `Use Any Call for ${label}`, disabled: !ed || null,
      onclick: busy(async () => {
        const on = uses[name] === false;
        if (!on && !(await confirmBox(`Stop using Any Call for ${label}?`, `Its ${label === "SMS" ? "prices" : label === "eSIM" ? "packages" : "numbers on sale"} are taken off sale now. History stays, and numbers customers already hold keep working. Switch it on again any time to reload.`, "Switch off", true))) return;
        await run(() => api("PUT", "anycall/parts", { [name]: on }), on ? `${label}: loading from Any Call…` : `${label} switched off.`);
        paint();
      }) }, h("i"));
    const part = (label, p, on, href, what, name) => row(label,
      uses[name] === false ? "Switched off: not loaded from Any Call, nothing of it on sale."
        : p.status === "ready" ? `${fmtInt(p.count)} ${what} loaded · last sync ${when(p.synced_at)} · ${on ? "on for customers" : "off for customers"}${p.note ? ". " + p.note : ""}`
        : (p.note || (v.connected ? "Press Sync now to load." : "Loads when the key is added.")),
      uses[name] === false ? null : badge(p.status), p.status === "ready" && uses[name] !== false ? h("a", { class: "btn xs", href }, "Open") : null,
      h("span", { class: "sv-on" }, uses[name] === false ? "Off" : "On"), useSwitch(name, label));
    const hook = v.hook_path ? location.origin + v.hook_path : "";
    const L = v.license || {};
    const licRow = row("Calls on this switch",
      L.active ? `Allowed. Checked with Any Call every 5 minutes; last answer ${when(L.last_ok)}${L.last_error ? ". Latest check failed (" + L.last_error + "); calls go on for up to 6 hours without an answer" : ""}.`
        : (L.reason || "Checking…"),
      h("span", { class: "badge " + (L.active ? "ok" : "err") }, L.active ? "Allowed" : "Stopped"),
      L.install_id ? h("span", { class: "mono muted", title: "This switch's install id, as Any Call sees it" }, L.install_id) : null);
    const rows = [
      licRow,
      keyRow,
      st.key_error ? h("div", { class: "srow" }, h("div", { class: "banner", style: "flex:1" }, st.key_error)) : null,
      v.connected && st.account ? row("Account", a.plan_name ? `Plan: ${a.plan_name}` : null, h("b", {}, a.display_name || "—"),
        h("span", { class: "mono" }, a.balance ? `${a.balance} ${a.currency || ""}` : "")) : null,
      part("SMS", st.sms || {}, v.sms_enabled, "#/sms-prices", "country prices", "sms"),
      part("Numbers", st.numbers || {}, true, "#/numbers", "numbers on sale", "numbers"),
      part("eSIM", st.esim || {}, v.esim_enabled, "#/esim-packages", "packages", "esim"),
      row("SMS markup", "Your SMS price per country = Any Call's price + this per cent.", smsM, h("span", { class: "muted" }, "%")),
      row("Numbers markup", "Your setup and monthly price for an Any Call number = Any Call's price + this per cent. Bought numbers are paid from your Any Call balance.", numM, h("span", { class: "muted" }, "%")),
      row("eSIM markup", "Your eSIM price = Any Call's price + this per cent, rounded up to the cent.", esimM, h("span", { class: "muted" }, "%"),
        ed ? h("button", { class: "btn xs", type: "button", disabled: busyNow, onclick: busy(async () => {
          await run(() => api("PUT", "anycall/markups", { sms_markup: smsM.value, esim_markup: esimM.value, numbers_markup: numM.value }), v.connected ? "Saved. Prices are being updated." : "Saved.");
          paint();
        }) }, v.connected ? "Save and reprice" : "Save") : null),
      hook ? row("Webhook (optional)", "Delivery reports are fetched from Any Call by themselves. Paste this in your Any Call portal (SMS → Settings) to also receive texts sent to your Any Call numbers and get reports at once.",
        h("input", { type: "text", readonly: true, class: "mono", value: hook, style: "width:260px", onclick: (e) => e.target.select() })) : null,
      v.connected && ed ? row("Refresh or stop", "Prices and packages refresh once a day by themselves. Disconnect stops texts and eSIMs through Any Call; history stays.",
        h("button", { class: "btn xs", type: "button", disabled: busyNow, onclick: busy(async () => { await run(() => api("POST", "anycall/sync"), "Loading from Any Call…"); paint(); }) }, "Sync now"),
        h("button", { class: "btn xs danger", type: "button", onclick: busy(async () => {
          if (!(await confirmBox("Disconnect Any Call?", "The Any Call SMS provider and eSIM supplier are switched off and the key is removed. Customers can no longer send texts or buy eSIMs through Any Call.", "Disconnect", true))) return;
          await run(() => api("POST", "anycall/disconnect"), "Disconnected.");
          paint();
        }) }, "Disconnect")) : null,
    ];
    el.replaceChildren(h("div", { class: "sset" },
      h("div", { class: "sset-h" }, h("h2", {}, "Default provider: Any Call"),
        h("p", {}, "The switch takes calls only while a valid Any Call API key is connected here. SMS, numbers and eSIM come from the same Any Call account: add its API key and the providers, routes, prices, numbers and packages load by themselves.")),
      h("div", { class: "card srows" }, rows.filter(Boolean))));
    if (busyNow) timer = setTimeout(() => { if (el.isConnected) paint().catch(() => {}); }, 3000);
  };
  await paint();
}

/* The line above the SMS provider and eSIM supplier lists: Any Call is the default provider, set in Settings. */
async function anycallNote(kind) {
  const v = await GET("anycall").catch(() => null);
  if (!v) return null;
  const p = (v.state || {})[kind] || {};
  const link = h("a", { href: "#/settings?tab=anycall" }, "Settings → Default provider");
  if (!v.connected) return h("div", { class: "banner" }, "Default provider: Any Call. Add your Any Call account's API key in ", link, ` and the ${kind === "sms" ? "provider, routes and prices" : "supplier and packages"} load by themselves.`);
  if (p.status === "ready") return h("p", { class: "muted" }, `Default provider: Any Call${v.key_hint ? ` (${v.key_hint})` : ""} · ${fmtInt(p.count)} ${kind === "sms" ? "country prices" : "packages"} loaded · `, link);
  return h("div", { class: "banner" }, `Default provider: Any Call — ${p.note || "loading…"} `, link);
}
