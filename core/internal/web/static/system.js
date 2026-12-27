/* System module pages: Support desk (tickets), Announcements, Promotions, Branding, Mail, Email templates,
   Lead Promo Email, Telegram, Recordings, System Events, Access control.
   Built on the core.js / app.js kit (page head, ktile strip, table card, sheet, confirmBox, detailShell).
   Every name here starts with sys or page to stay clear of other modules. */
"use strict";

// ------------------------------------------------------------------ shared bits
const SYS_FAULTS = { NO_CONNECT: "Fails to connect", NO_AUDIO: "No audio", ONE_WAY: "One-way audio", DROPS: "Call drops", QUALITY: "Poor quality", CALLER_ID: "Wrong caller ID", BILLING: "Billing question", OTHER: "Other" };
const SYS_SCOPES = { ALL_CALLS: "All calls failing", SINGLE_NUMBER: "A single number", BY_DESTINATION: "Calls to a destination" };
const SYS_DETECTED = { CUSTOMER: "The customer noticed it", MONITORING: "Monitoring or an alert", TEST_CALL: "A test call" };
const SYS_STATUSES = ["OPEN", "IN_PROGRESS", "WAITING_CUSTOMER", "RESOLVED", "CLOSED"];
const SYS_PRIORITIES = ["LOW", "NORMAL", "HIGH", "URGENT"];
const SYS_STATUS_TONE = { OPEN: "info", IN_PROGRESS: "warn", WAITING_CUSTOMER: "warn", RESOLVED: "ok", CLOSED: "" };
const SYS_PRIO_TONE = { LOW: "", NORMAL: "", HIGH: "warn", URGENT: "err" };
const sysStatusText = (v) => (v === "WAITING_CUSTOMER" ? "Waiting on customer" : String(v || "").replace(/_/g, " ").toLowerCase().replace(/^\w/, (c) => c.toUpperCase()));
const sysBadge = (tone, text) => h("span", { class: "badge " + (tone || "") }, text);
const sysDash = () => h("span", { class: "faint" }, "—");
const sysEdit = (screen = "system") => can(screen, "edit");
// a server time: RFC 3339, or "YYYY-MM-DD HH:MM:SS" in UTC
const sysUTC = (v) => (!v ? null : new Date(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}/.test(v) ? String(v).replace(" ", "T") + "Z" : v));
const sysTime = (v) => (v ? fmtTime(sysUTC(v)) : "");
// a datetime-local value (the browser's time) from a server time, and back to UTC for the server
const sysLocalInput = (v) => { const d = sysUTC(v); return d && !isNaN(d) ? `${isoDay(d)}T${pad2(d.getHours())}:${pad2(d.getMinutes())}` : ""; };
const sysToUTC = (v) => (v ? new Date(v).toISOString() : "");
function sysBytes(n) {
  n = Number(n || 0);
  if (n >= 1 << 30) return (n / (1 << 30)).toFixed(1) + " GB";
  if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + " MB";
  if (n >= 1 << 10) return Math.round(n / (1 << 10)) + " KB";
  return n + " B";
}
/* sysHead fills the shell's page head: title, description, badges and the buttons on the right. */
function sysHead(o) {
  const hd = state.head;
  if (!hd || hd.hidden || !hd.setTitle) return;
  if (o.title) hd.setTitle(o.title);
  if (o.sub !== undefined) hd.setSub(o.sub);
  hd.setBadges(...[o.badges || []].flat().filter(Boolean));
  hd.setRight(...[o.right || []].flat().filter(Boolean));
}
const sysTiles = (list) => h("div", { class: "kgrid kstrip" }, list.filter(Boolean).map((k) => ktile(k.label, k.value, k)));
function sysCard(title, sub, body, right, cls) {
  return h("div", { class: "card sys-card" + (cls ? " " + cls : "") }, cardHead(title, right || null, sub || null), h("div", { class: "card-body" }, body));
}
/* a table card with a heading row above its toolbar */
function sysTableCard(title, sub, columns, rows, opts = {}) {
  const t = table(columns, rows, { card: true, ...opts });
  if (t.classList && t.classList.contains("card")) { t.prepend(cardHead(title, opts.headRight || null, sub || null)); return t; }
  return h("div", { class: "card tcard" }, cardHead(title, opts.headRight || null, sub || null), t);
}
function sysSwitch(on, label, onchange, disabled) {
  return h("button", { type: "button", role: "switch", class: "sys-switch" + (on ? " on" : ""), "aria-checked": on ? "true" : "false", "aria-label": label, disabled: !!disabled,
    onclick: busy(async () => { await onchange(!on); }) }, h("i"));
}
const sysField = (label, control, help) => h("label", { class: "field" }, h("span", {}, label), control, help ? h("small", {}, help) : null);
async function sysCopy(text, msg) {
  try { await navigator.clipboard.writeText(text); toast(msg || "Copied."); } catch { toast("Could not copy — it is " + text, true); }
}
function sysReadFile(fl, asText) {
  return new Promise((ok, bad) => { const rd = new FileReader(); rd.onload = () => ok(rd.result); rd.onerror = bad; asText ? rd.readAsText(fl) : rd.readAsDataURL(fl); });
}

/* sysTitled keeps a card head (title, sub, right) on the kit table card that localList repaints inside root. */
function sysTitled(root, title, sub, right) {
  const head = cardHead(title, right || null, sub || " ");
  head.classList.add("sys-th");
  const put = () => { const c = root.querySelector(".card"); if (c && head.parentNode !== c) c.prepend(head); };
  new MutationObserver(put).observe(root, { childList: true, subtree: true });
  return { head, setSub: (t) => { const el = head.querySelector(".sub"); if (el) el.textContent = t; } };
}

// ------------------------------------------------------------------ Support desk (tickets)
async function pageTickets(root) {
  const id = Number(hashParam("id")) || 0;
  if (id) return sysTicketDetail(root, id);
  const edit = sysEdit("support");
  sysHead({ title: "Support desk", sub: "Call-issue tickets from customers. A reply here is emailed to the customer; they answer in their portal.",
    right: edit ? [h("button", { class: "btn", type: "button", onclick: () => sysTicketSettings() }, icon("l-settings"), "Settings"),
      h("button", { class: "btn primary", type: "button", onclick: () => sysTicketNew() }, icon("plus"), "New ticket")] : [] });
  const kp = h("div"), box = h("div");
  root.replaceChildren(kp, box);
  const th = sysTitled(box, "Tickets", " ");
  const st = (v) => (t) => t.status === v;
  await localList(box, {
    key: "sys-tickets", urlKey: "tickets", searchHint: "Ref, subject or customer",
    search: (t) => [t.ref, t.subject, t.customer, t.email, t.fault_label].join(" "),
    fetch: async () => {
      const res = await GET("tickets?status=all&limit=1000");
      const k = res.kpis;
      kp.replaceChildren(sysTiles([
        { label: "Open", value: fmtInt(k.open), sub: "awaiting first action", tone: k.open > 0 ? "warn" : "" },
        { label: "In progress", value: fmtInt(k.in_progress), sub: "being worked" },
        { label: "Waiting on customer", value: fmtInt(k.waiting), sub: "replied, their move" },
        { label: "Resolved today", value: fmtInt(k.resolved_today), sub: "closed out", tone: "ok" },
      ]));
      return res.tickets;
    },
    onData: (rows) => th.setSub(`${fmtInt(rows.length)} in all · ${fmtInt(rows.filter((t) => t.status !== "CLOSED").length)} active`),
    chipsLabel: "Status", chip: "active",
    chips: [{ key: "active", label: "Active", test: (t) => t.status !== "CLOSED" }, { label: "Open", test: st("OPEN") }, { label: "In progress", test: st("IN_PROGRESS") },
      { label: "Waiting", test: st("WAITING_CUSTOMER") }, { label: "Resolved", test: st("RESOLVED") }, { label: "Closed", test: st("CLOSED") }],
    filters: [{ name: "priority", label: "Priority", any: "Any priority", options: SYS_PRIORITIES.map((p) => [p, sysStatusText(p)]) }],
    columns: [
      { key: "ref", label: "Ref", render: (t) => h("span", { class: "mono" }, t.ref) },
      { key: "customer", label: "Customer", render: (t) => t.customer || sysDash() },
      { key: "source", label: "Source", render: (t) => sysBadge("nodot", t.opened_by === "staff" ? "staff" : "customer") },
      { key: "problem", label: "Problem", cls: "wrap", render: (t) => h("span", { title: t.subject }, t.fault_label) },
      { key: "subject", label: "Subject", cls: "wrap", hideBelow: "md", render: (t) => h("span", { class: "muted" }, t.subject) },
      { key: "priority", label: "Priority", render: (t) => sysBadge(SYS_PRIO_TONE[t.priority], sysStatusText(t.priority)) },
      { key: "status", label: "Status", render: (t) => h("span", {}, sysBadge(SYS_STATUS_TONE[t.status], sysStatusText(t.status)),
        t.last_author === "customer" && t.status !== "CLOSED" && t.status !== "RESOLVED" ? h("small", { class: "sys-new" }, "awaiting reply") : null) },
      { key: "updated", label: "Updated", render: (t) => sysTime(t.updated_at) },
    ],
    onRow: (t) => { location.hash = "#/tickets?id=" + t.id; },
    emptyTitle: "No tickets", emptyText: "Nothing in the queue.",
  });
}

async function sysTicketDetail(root, id) {
  if (state.head) state.head.hidden = true;
  const lk = await lookups().catch(() => ({ staff: [] }));
  const reload = async () => {
    let t;
    try { ({ ticket: t } = await GET("tickets/" + id)); } catch (e) {
      root.replaceChildren(h("div", { class: "detail" }, h("a", { class: "back", href: "#/tickets" }, icon("l-back"), "Back to support desk"), stateFailed(e, reload)));
      return;
    }
    if (typeof setTabLabel === "function") setTabLabel(`tickets?id=${id}`, t.ref);
    const edit = sysEdit("support");
    const act = async (patch, msg) => { await run(() => api("PATCH", "tickets/" + id, patch), msg); reload(); };
    const stSel = h("select", { "aria-label": "Status", disabled: !edit, onchange: busy(() => act({ status: stSel.value }, "Status updated.")) },
      SYS_STATUSES.map((s) => h("option", { value: s, selected: s === t.status }, sysStatusText(s))));
    const prSel = h("select", { "aria-label": "Priority", disabled: !edit, onchange: busy(() => act({ priority: prSel.value }, "Priority updated.")) },
      SYS_PRIORITIES.map((s) => h("option", { value: s, selected: s === t.priority }, sysStatusText(s) + " priority")));
    const asSel = h("select", { "aria-label": "Assigned to", disabled: !edit, onchange: busy(() => act({ assigned_to: Number(asSel.value) || 0 }, "Assigned.")) },
      h("option", { value: "0" }, "Unassigned"), (lk.staff || []).map((s) => h("option", { value: s.id, selected: s.id === t.assigned_to }, s.name || s.username)));
    // reply box: Send reply, or Add note when "Internal note" is ticked; disabled while empty
    const body = h("textarea", { placeholder: "Write a reply to the customer…", "aria-label": "Reply", rows: 4 });
    const internal = h("input", { type: "checkbox" });
    const send = h("button", { class: "btn primary", type: "button", disabled: true, onclick: busy(async () => {
      if (!body.value.trim()) return;
      await run(() => api("POST", `tickets/${id}/messages`, { body: body.value, internal: internal.checked }), internal.checked ? "Note added." : "Reply sent.");
      reload();
    }) }, "Send reply");
    body.addEventListener("input", () => { send.disabled = !body.value.trim(); });
    internal.addEventListener("change", () => {
      body.placeholder = internal.checked ? "Internal note — the customer never sees this…" : "Write a reply to the customer…";
      send.textContent = internal.checked ? "Add note" : "Send reply";
    });
    const who = (m) => (m.author === "customer" ? (t.customer || "Customer") : m.author === "system" ? "System" : (m.author_name || "Support"));
    // a system line (status or priority change) is never shown as a note, even when it is desk-only
    const note = (m) => m.internal && m.author !== "system";
    const thread = h("div", { class: "thread" }, t.messages.map((m) => h("div", { class: "msg" + (m.author === "staff" ? " staff" : "") + (note(m) ? " sys-internal" : "") + (m.author === "system" ? " sys-system" : "") },
      h("header", {}, note(m) ? h("span", { class: "sys-lock" }, icon("l-lock")) : null, h("b", {}, who(m)), note(m) ? h("span", {}, "· Internal note") : null, h("span", { class: "mono" }, sysTime(m.created_at))),
      h("p", {}, m.body))));
    const callLine = (c) => h("div", { class: "sys-call mono" },
      h("span", { class: "muted" }, sysTime(c.start)), " ", statusBadge(c.disposition), c.sip_code ? h("span", { class: "bad" }, ` ${c.sip_code}`) : null,
      c.carrier ? h("span", { class: "muted" }, " " + c.carrier) : null, " ", c.billsec ? fmtDur(c.billsec) : h("span", { class: "muted" }, "0s"));
    const samples = sysTableCard("Sample numbers — with live call records", t.timezone ? `Reported times in the customer's zone (${t.timezone}) are shown in yours.` : "Pulled from the switch, scoped to this customer.", [
      { key: "number", label: "Number", plain: true, render: (s) => h("span", { class: "mono sys-num-cell" }, icon("l-phone"), phoneNum(s.number)) },
      { key: "at", label: "Reported time", render: (s) => (s.at ? sysTime(s.at) : sysDash()) },
      { key: "calls", label: "Call records", cls: "wrap", render: (s) => (s.calls.length ? h("div", { class: "sys-calls" }, s.calls.slice(0, 3).map(callLine))
        : h("span", { class: "muted" }, "no matching call for this customer")) },
    ], t.samples || [], { emptyTitle: "No sample numbers", emptyText: t.scope === "ALL_CALLS" ? "The customer reports that all calls fail." : "The customer gave no numbers." });
    const shell = detailShell({
      back: { href: "#/tickets", label: "Back to support desk" },
      title: `${t.ref} · ${t.subject}`, status: sysBadge(SYS_STATUS_TONE[t.status], sysStatusText(t.status)),
      sub: [t.opened_by === "staff" ? "opened by staff" : t.customer, t.fault_label, t.scope_label].filter(Boolean).join(" · "),
      metas: [{ label: "Customer", value: t.customer || "—" }, { label: "Priority", value: t.priority.toLowerCase() }, { label: "Assigned", value: t.assignee || "nobody" },
        t.detected_label ? { label: "Noticed by", value: t.detected_label } : null, t.timezone ? { label: "Zone", value: t.timezone } : null],
      actions: [h("div", { class: "sys-head-sel" }, picker(asSel, { label: "Assigned to", placeholder: "Unassigned" }), prSel, stSel)],
      body: h("div", {},
        sysTiles([
          { label: "Balance", value: fmtMoney(t.balance), caption: t.email || "" },
          { label: "Status", value: sysStatusText(t.status), sub: "priority " + t.priority.toLowerCase(), tone: SYS_STATUS_TONE[t.status] === "ok" ? "ok" : "" },
          { label: "Opened", value: fmtDate(t.created_at), caption: (t.incident_at ? "problem at " + sysTime(t.incident_at) : "") + (t.timezone ? ` · ${t.timezone}` : "") },
          { label: "Messages", value: fmtInt(t.messages.filter((m) => m.author !== "system").length), caption: t.resolved_at ? "resolved " + fmtDate(t.resolved_at) : "" },
        ]),
        samples,
        sysCard("Conversation", "Replies go to the customer by email and in their portal. Internal notes stay on the desk.", h("div", {}, thread,
          edit ? h("div", { class: "sys-reply" }, body, h("div", { class: "toolbar end" },
            h("label", { class: "check" }, internal, "Internal note (desk only)"), h("div", { class: "spacer" }), send)) : null))),
    });
    root.replaceChildren(shell.el);
  };
  await reload();
}

async function sysTicketNew() {
  const lk = await lookups();
  const f = form([
    { type: "heading", label: "Account" },
    { name: "customer_id", label: "Customer", type: "select", search: true, int: true, required: true, placeholder: "Search customers…", options: opts(lk.customers, "Pick a customer"), help: "The ticket shows in this customer's portal; your first message is emailed to them." },
    { type: "heading", label: "What goes wrong" },
    { name: "fault", label: "Problem", type: "select", options: Object.entries(SYS_FAULTS), help: "What goes wrong on the calls. It names the ticket when the subject is empty." },
    { name: "scope", label: "Problem with", type: "select", options: [["", "—"], ...Object.entries(SYS_SCOPES)], help: "Optional. One number, one country or every call." },
    { name: "detected_by", label: "How was it noticed", type: "select", options: [["", "—"], ...Object.entries(SYS_DETECTED)], help: "Optional. Who or what reported it." },
    { name: "priority", label: "Priority", type: "select", options: SYS_PRIORITIES.map((p) => [p, sysStatusText(p)]), help: "Urgent and high tickets sort first on the desk." },
    { name: "subject", label: "Subject", placeholder: "Left empty, the problem names the ticket", help: "Optional. Up to 160 characters." },
    { type: "heading", label: "Sample numbers" },
    { name: "numbers", label: "Numbers dialed", placeholder: "447700900123, 13105550100", help: "Up to 10, separated by commas. Their call records show on the ticket." },
    { type: "heading", label: "Message" },
    { name: "message", label: "Message to the customer", type: "textarea", required: true, help: "Emailed to the customer and shown first on the ticket." },
  ], { fault: "NO_CONNECT", priority: "NORMAL" });
  const close = drawer("New ticket", f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
    const r = await run(() => api("POST", "tickets", f.read()), "Ticket opened.");
    close(); location.hash = "#/tickets?id=" + r.id;
  }) }, "Open ticket")], { sub: "Open a ticket for a customer, for example after a phone call." });
}

async function sysTicketSettings() {
  const vals = await GET("system/settings/tickets");
  const f = form([
    { type: "heading", label: "Mail" },
    { name: "support_email", label: "Support email", type: "email", placeholder: "support@example.com", help: "New tickets and customer replies are emailed here. Customers also see it in the portal." },
    { type: "heading", label: "Closing" },
    { name: "ticket_autoclose_days", label: "Close solved tickets after (days)", type: "number", help: "A resolved ticket the customer does not answer is closed after this many days. 0 never closes them." },
  ], vals);
  const close = drawer("Ticket settings", f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
    await run(() => api("PUT", "system/settings/tickets", f.read()), "Saved."); close();
  }) }, "Save settings")], { sub: "Where ticket mail goes and when solved tickets close." });
}

// ------------------------------------------------------------------ Announcements
const SYS_AUDIENCE = { customers: "Customers", all: "Customers and resellers" };
async function pageAnnouncements(root) {
  const edit = sysEdit();
  sysHead({ sub: "Post a news card to customers. It shows in their portal's News widget until it is hidden or switched off." });
  let editing = null, reads = {};
  const editor = h("div"), preview = h("div"), list = h("div");
  root.replaceChildren(h("div", { class: "two sys-two sys-ann" }, editor, preview), list);
  let img = { file: null, url: "", removed: false };
  const paintPreview = (v) => {
    preview.replaceChildren(sysCard("Preview", "This is how the card appears in the recipient's News widget.", h("div", { class: "announce " + (v.tone || "info") },
      img.url ? h("img", { class: "sys-ann-img", src: img.url, alt: "" }) : null,
      h("span", { class: "psys-new-badge" }, v.pinned ? "Pinned" : "News"),
      h("b", {}, v.title || "e.g. New lower USA rates"),
      h("p", {}, v.message || "Your message to the selected audience appears here."),
      v.link_url ? h("span", { class: "sys-link" }, (v.link_label || "Learn more") + " →") : null)));
  };
  const paintEditor = () => {
    const row = editing;
    img = { file: null, url: row?.image ? "/api/announcement-image/" + row.image : "", removed: false };
    const f = form([
      { name: "title", label: "Title", required: true, wide: true, placeholder: "e.g. New lower USA rates", help: "Up to 120 characters." },
      { name: "message", label: "Message", type: "textarea", required: true, wide: true, placeholder: "What do you want to tell them?", help: "Plain text, up to 4000 characters." },
      { name: "link_url", label: "Button link (optional)", placeholder: "https://…", help: "Adds a button to the card." },
      { name: "link_label", label: "Button label", placeholder: "Learn more" },
      { name: "tone", label: "Style", type: "select", options: [["info", "News"], ["success", "Good news"], ["warning", "Warning"]] },
    ], row || { tone: "info" });
    const aud = row ? row.audience : "customers";
    const audBox = (k, label, hint) => h("label", { class: "sys-optcard" }, h("input", { type: "checkbox", name: "aud-" + k, checked: aud === k || aud === "all" }),
      h("span", {}, h("b", {}, label), h("small", {}, hint)));
    const audience = h("div", { class: "sys-optcards", role: "group", "aria-label": "Audience" },
      audBox("customers", "Customers", "Their portal's News widget"));
    const audErr = h("small", { class: "ferr", hidden: true }, "Pick at least one audience.");
    const from = h("input", { type: "datetime-local", value: sysLocalInput(row?.starts_at), "aria-label": "Show from" });
    const until = h("input", { type: "datetime-local", value: sysLocalInput(row?.ends_at), "aria-label": "Hide after" });
    const pinned = h("input", { type: "checkbox", checked: !!row?.pinned });
    const active = h("input", { type: "checkbox", checked: !row || row.status === "active" });
    const file = h("input", { type: "file", accept: "image/png,image/jpeg,image/gif,image/webp", "aria-label": "Picture", hidden: true, onchange: async () => {
      const fl = file.files[0]; file.value = ""; if (!fl) return;
      if (fl.size > 1 << 20) return toast("The picture is larger than 1024 KB.", true);
      img = { file: fl, url: await sysReadFile(fl), removed: false }; paintImg(); update();
    } });
    const imgBox = h("div", { class: "sys-imgrow" });
    const paintImg = () => imgBox.replaceChildren(
      h("div", { class: "sys-upload-img" }, img.url ? h("img", { src: img.url, alt: "Picture" }) : h("span", { class: "faint small" }, "No picture")),
      h("div", { class: "row-actions" }, file, h("button", { class: "btn xs", type: "button", onclick: () => file.click() }, icon("l-upload"), img.url ? "Replace" : "Choose picture"),
        img.url ? h("button", { class: "btn xs t-crit", type: "button", onclick: () => { img = { file: null, url: "", removed: true }; paintImg(); update(); } }, "Remove") : null),
      h("small", { class: "muted" }, "PNG, JPEG, GIF or WEBP, up to 1 MB. Optional."));
    paintImg();
    const values = () => ({ ...Object.fromEntries(Object.entries(f.inputs).map(([k, el]) => [k, el.value.trim()])), pinned: pinned.checked });
    const update = () => paintPreview(values());
    [f.el, audience, pinned].forEach((el) => { el.addEventListener("input", update); el.addEventListener("change", update); });
    update();
    const save = h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      const v = f.read();
      const c = audience.querySelector("[name=aud-customers]").checked, r = false;
      audErr.hidden = c || r;
      if (!c && !r) { toast("Pick at least one audience.", true); return; }
      Object.assign(v, { audience: c && r ? "all" : c ? "customers" : "resellers", starts_at: sysToUTC(from.value), ends_at: sysToUTC(until.value),
        pinned: pinned.checked, status: active.checked ? "active" : "archived" });
      const out = row ? await run(() => api("PATCH", "announcements/" + row.id, v)) : await run(() => api("POST", "announcements", v));
      const aid = row ? row.id : out.id;
      if (img.file) await run(async () => api("POST", `announcements/${aid}/image`, { data: await sysReadFile(img.file) }));
      else if (img.removed && row?.image) await run(() => api("DELETE", `announcements/${aid}/image`));
      toast(row ? "Saved." : "Posted.");
      editing = null; paintEditor(); load();
    }) }, row ? "Save changes" : "Post announcement");
    const clear = h("button", { class: "btn ghost", type: "button", onclick: () => { editing = null; paintEditor(); } }, row ? "Cancel edit" : "Clear");
    editor.replaceChildren(sysCard(row ? "Edit announcement" : "New announcement", row ? `Posted ${sysTime(row.created_at)} by ${row.created_by || "staff"}.` : "Fill in the card, check the preview, then post it.", h("div", {},
      f.el,
      h("div", { class: "fsec" }, h("span", {}, "Audience"), h("i")), audience, audErr,
      h("div", { class: "fsec" }, h("span", {}, "Picture"), h("i")), imgBox,
      h("div", { class: "fsec" }, h("span", {}, "When"), h("i")),
      h("div", { class: "form" }, sysField("Show from (optional)", from, "Your local time. Empty shows it at once."), sysField("Hide after (optional)", until, "Empty keeps it until you switch it off.")),
      h("div", { class: "sys-checks" }, h("label", { class: "check" }, pinned, "Pin to top"), h("label", { class: "check" }, active, "Active (visible now)")),
      edit ? h("div", { class: "toolbar end" }, clear, save) : null)));
  };
  const statusOf = (r) => {
    const now = Date.now(), st = sysUTC(r.starts_at), en = sysUTC(r.ends_at);
    if (r.status !== "active") return sysBadge("", "Off");
    if (en && en.getTime() <= now) return sysBadge("", "Ended");
    if (st && st.getTime() > now) return sysBadge("warn", "Scheduled");
    return sysBadge("ok", "Active");
  };
  async function load() {
    let res;
    try { [res, reads] = await Promise.all([GET("announcements?limit=200"), GET("announcement-reads")]); } catch (e) { list.replaceChildren(stateFailed(e, load)); return; }
    list.replaceChildren(sysTableCard("Posted announcements", `${fmtInt(res.total)} in all`, [
      { key: "title", label: "Title", render: (r) => h("span", {}, r.pinned ? h("span", { class: "sys-pin", title: "Pinned" }, "📌 ") : null, r.title) },
      { key: "audience", label: "Audience", render: (r) => sysBadge("nodot", SYS_AUDIENCE[r.audience] || r.audience) },
      { key: "status", label: "Status", render: statusOf },
      { key: "reads", label: "Reads", num: true, render: (r) => fmtInt(reads[r.id] || 0) },
      { key: "showing", label: "Showing", render: (r) => (r.starts_at || r.ends_at ? `${r.starts_at ? sysTime(r.starts_at) : "now"} → ${r.ends_at ? sysTime(r.ends_at) : "no end"}` : "Always") },
      { key: "posted", label: "Posted", render: (r) => sysTime(r.created_at) },
    ], res.rows, {
      columnsKey: "sys-announcements", plain: true,
      toolbar: { onRefresh: () => load() },
      actions: edit ? (r) => [
        { label: "Edit", icon: "l-edit", run: () => { editing = r; paintEditor(); window.scrollTo(0, 0); } },
        { label: "Delete", icon: "l-trash", tone: "crit", run: busy(async () => {
          if (!await confirmBox(`Delete "${r.title}"?`, "This cannot be undone.", "Delete", true,
            { impact: [`${SYS_AUDIENCE[r.audience] || r.audience} stop seeing it at once`, `${fmtInt(reads[r.id] || 0)} recorded reads are removed`, r.image ? "Its picture is deleted" : null].filter(Boolean) })) return;
          await run(() => api("DELETE", "announcements/" + r.id), "Deleted."); if (editing && editing.id === r.id) { editing = null; paintEditor(); } load();
        }) },
      ] : null,
      emptyTitle: "No announcements yet", emptyText: "Post one above and it appears in the selected portals.",
    }));
  }
  paintEditor();
  await load();
}

// ------------------------------------------------------------------ Promotions
async function pagePromotions(root) {
  const edit = sysEdit();
  sysHead({ sub: "Promo codes customers redeem in their portal for bonus credit, and the bonus every new customer gets.",
    right: edit ? [h("button", { class: "btn primary", type: "button", onclick: () => sysPromoEdit(null, () => refresh()) }, icon("plus"), "New promo code")] : [] });
  const kp = h("div"), bonus = h("div"), box = h("div");
  root.replaceChildren(kp, bonus, box);
  let st = { codes: {} }, reloadList = null;
  const uses = (id) => st.codes[id] || { uses: 0, credited: "0" };
  async function paintTop() {
    const [s, set, all] = await Promise.all([GET("promo-stats"), GET("system/settings/promotions"), GET("promo-codes?limit=500")]);
    st = s;
    const totalUses = all.rows.reduce((a, r) => a + uses(r.id).uses, 0);
    const totalCredit = all.rows.reduce((a, r) => a + Number(uses(r.id).credited), 0);
    kp.replaceChildren(sysTiles([
      { label: "Promo codes", value: fmtInt(all.total), sub: `${fmtInt(all.rows.filter((r) => r.active).length)} active` },
      { label: "Redeemed", value: fmtInt(totalUses), sub: "customers who used a code" },
      { label: "Bonus credit given", value: fmtMoney(totalCredit), caption: "through promo codes", tone: totalCredit > 0 ? "ok" : "" },
      { label: "Signup bonuses", value: fmtInt(s.signup_bonus_paid), caption: fmtMoney(s.signup_bonus_total) + " in all" },
    ]));
    const amount = h("input", { type: "text", inputmode: "decimal", value: Number(set.signup_bonus || 0).toFixed(2), "aria-label": "Bonus per signup", class: "sys-amount" });
    const on = Number(set.signup_bonus) > 0;
    bonus.replaceChildren(sysCard("Signup bonus", on && set.signup_bonus_since ? `Paid once to every customer created since ${sysTime(set.signup_bonus_since)}.` : "Off: new customers start with no bonus.",
      h("div", { class: "sys-inline" }, sysField("Bonus per signup", amount, "Credit added once to every new customer 0 switches it off."),
        edit ? h("button", { class: "btn primary", type: "button", onclick: busy(async () => { await run(() => api("PUT", "system/settings/promotions", { signup_bonus: amount.value }), "Signup bonus saved."); paintTop(); }) }, "Save") : null),
      sysBadge(on ? "ok" : "", on ? "On" : "Off")));
  }
  async function refresh() { await paintTop(); if (reloadList) reloadList(); }
  await paintTop();
  const statusOf = (r) => (!r.active ? sysBadge("", "Off") : r.expires_on && r.expires_on < today() ? sysBadge("warn", "Expired")
    : r.max_uses > 0 && uses(r.id).uses >= r.max_uses ? sysBadge("", "Used up") : sysBadge("ok", "Active"));
  reloadList = await listPage(box, {
    path: "promo-codes", screen: "system", headActions: false, searchHint: "Code or label",
    facets: [{ label: "Active", params: { active: "1" } }, { label: "Off", params: { active: "0" } }],
    columns: [
      { key: "code", label: "Code", render: (r) => h("span", { class: "mono" }, r.code) },
      { key: "label", label: "Label", render: (r) => r.label || sysDash() },
      { key: "bonus", label: "Bonus credit", render: (r) => (Number(r.bonus_credit) > 0 ? fmtMoney(r.bonus_credit) : "—") },
      { key: "used", label: "Used", num: true, render: (r) => fmtInt(uses(r.id).uses) + (r.max_uses > 0 ? ` / ${fmtInt(r.max_uses)}` : "") },
      { key: "expires", label: "Expires", render: (r) => r.expires_on || "—" },
      { key: "status", label: "Status", render: statusOf },
      { key: "created", label: "Created", render: (r) => fmtDate(r.created_at) },
    ],
    actions: (r, load) => [
      edit ? { label: "Edit", icon: "l-edit", run: () => sysPromoEdit(r, () => { paintTop(); load(); }) } : null,
      { label: "Customers", icon: "l-users", run: () => sysPromoCustomers(r) },
      { label: "Copy", icon: "l-copy", run: () => sysCopy(r.code, "Code copied.") },
      edit ? { label: "Delete", icon: "l-trash", tone: "crit", run: busy(async () => {
        if (!await confirmBox(`Delete ${r.code}?`, "This cannot be undone.", "Delete", true,
          { impact: ["Customers can no longer redeem it", `${fmtInt(uses(r.id).uses)} redemption records are deleted`, "Customers keep the credit they already got"] })) return;
        await run(() => api("DELETE", "promo-codes/" + r.id), "Deleted."); paintTop(); load();
      }) } : null,
    ].filter(Boolean),
    onRow: edit ? (r, load) => sysPromoEdit(r, () => { paintTop(); load(); }) : null,
    emptyTitle: "No promo codes yet", emptyText: "Make one, then share it with your customers.",
  });
}
function sysPromoEdit(row, done) {
  const f = form([
    { type: "heading", label: "Code" },
    { name: "code", label: "Code", required: true, readonly: !!row, placeholder: "SPRING25", help: row ? "The code cannot change: it may already be shared." : "3 to 32 letters, digits, - or _. Customers type it in their portal." },
    { name: "label", label: "Label", placeholder: "Spring campaign", help: "For you only. Customers never see it." },
    { type: "heading", label: "Reward" },
    { name: "bonus_credit", label: "Bonus credit", type: "money", help: "Added to the balance once per customer. At most 1000." },
    { name: "max_uses", label: "Uses allowed", type: "number", help: "0 means no limit. Each customer can use a code once." },
    { type: "heading", label: "Availability" },
    { name: "expires_on", label: "Expires on", type: "date", help: "Last day it works. Empty never expires." },
    { name: "active", label: "Active", type: "bool", help: "Off: customers get “That promo code is not valid.”" },
  ], row || { active: 1, max_uses: 0, bonus_credit: "1" });
  const close = drawer(row ? row.code : "New promo code", f.el, [
    h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      const v = f.read();
      if (row) await run(() => api("PATCH", "promo-codes/" + row.id, v), "Saved."); else await run(() => api("POST", "promo-codes", v), "Promo code made.");
      close(); done?.();
    }) }, row ? "Save" : "Make code")], { sub: row ? "Changes apply to the next redemption." : "Share the code by email, chat or social posts." });
}
async function sysPromoCustomers(row) {
  const d = await run(() => GET(`promo-codes/${row.id}/customers`));
  const total = d.customers.reduce((a, c) => a + Number(c.amount || 0), 0);
  const exp = h("button", { class: "btn", type: "button", disabled: !d.customers.length, onclick: () => downloadText(`promo-${d.code}-${today()}.csv`,
    toCSV(["name", "customer_id", "email", "created_at", "ip", "status", "amount", "balance"], d.customers)) }, icon("l-download"), "Export CSV");
  const close = drawer(`${d.code} — customers`, h("div", {},
    sysTiles([{ label: "Total", value: fmtInt(d.count), sub: "redeemed" }, { label: "Bonus given", value: fmtMoney(total) },
      { label: "Bonus per use", value: fmtMoney(row.bonus_credit) }, { label: "Uses left", value: row.max_uses > 0 ? fmtInt(Math.max(0, row.max_uses - d.count)) : "no limit" }]),
    table([
      { label: "Customer", render: (c) => c.name },
      { label: "Email / login", render: (c) => c.email || "—" },
      { label: "Redeemed", render: (c) => sysTime(c.created_at) },
      { label: "IP", render: (c) => (c.ip ? h("span", { class: "mono" }, c.ip) : "—") },
      { label: "Status", render: (c) => statusBadge(c.status) },
      { label: "Balance", render: (c) => fmtMoney(c.balance) },
    ], d.customers, { emptyTitle: "Nobody used it yet", footNote: `${fmtInt(d.count)} customers` })),
    [exp, h("button", { class: "btn", type: "button", onclick: () => close() }, "Close")], { wide: true, sub: "Customers who redeemed this code." });
}

// ------------------------------------------------------------------ Branding
async function pageBranding(root) {
  const edit = sysEdit();
  sysHead({ sub: "The name and mark this switch calls itself. Saved changes appear on the next page load — no rebuild.", badges: [sysBadge("ok", "Applies everywhere, including sign-in")] });
  const brand = await (await fetch("/api/brand")).json();
  const vals = await GET("system/settings/branding");
  const f = form([
    { name: "company_name", label: "Company name", required: true, wide: true, help: "Required. Shown in the sidebar and on the sign-in page. At most 120 characters." },
    { name: "brand_title", label: "Browser / page title", wide: true, help: "Optional. Left empty, the browser tab uses the company name. At most 160 characters." },
    { name: "brand_accent", label: "Accent colour", placeholder: "#fbbf24", help: "Buttons and highlights. Leave empty for the default amber." },
    { name: "support_email", label: "Support email", type: "email", help: "Customers see it in the portal; new tickets are emailed here." },
  ], vals);
  const swatch = h("span", { class: "sys-swatch", "aria-hidden": "true" });
  const accent = f.inputs.brand_accent;
  const paintSwatch = () => { swatch.style.background = /^#[0-9a-f]{6}$/i.test(accent.value) ? accent.value : "transparent"; };
  accent.addEventListener("input", paintSwatch); paintSwatch(); accent.after(swatch);
  const tab = h("b", {});
  const save = h("button", { class: "btn primary", type: "button", disabled: !edit, onclick: busy(async () => {
    const v = await run(() => api("PUT", "system/settings/branding", f.read()), "Branding saved. It shows on the next page load.");
    applyBrand({ ...brand, name: v.company_name, title: v.brand_title, accent: v.brand_accent }); paintFoot();
  }) }, "Save changes");
  const paintTab = () => { tab.textContent = f.inputs.brand_title.value.trim() || f.inputs.company_name.value.trim() || "—"; save.disabled = !edit || !f.inputs.company_name.value.trim(); };
  f.el.addEventListener("input", paintTab); paintTab();
  const files = h("div"), foot = h("p", { class: "muted small sys-foot" });
  const paintFoot = () => foot.replaceChildren("Currently serving: ", h("b", {}, f.inputs.company_name.value.trim() || "Any Call Switch"),
    brand.logo_url ? " with a configured logo." : " with the default mark.", " Uploaded files are stored outside the web root and survive upgrades.");
  const asset = (kind) => {
    const url = brand[kind + "_url"];
    let picked = null;
    const prev = h("div", { class: "sys-upload-img" + (kind === "favicon" ? " small" : "") }, url ? h("img", { src: url, alt: kind === "logo" ? "Logo" : "Favicon" }) : h("span", { class: "faint small" }, "Default"));
    const note = h("small", { class: "muted", hidden: true }, "Nothing is saved until you press Upload this file.");
    const up = h("button", { class: "btn xs primary", type: "button", disabled: true, onclick: busy(async () => {
      if (!picked) return;
      const max = kind === "logo" ? 1 << 20 : 256 << 10;
      if (picked.size > max) return toast(`The file is larger than ${max >> 10} KB.`, true);
      const b = await run(async () => api("POST", "branding/" + kind, { data: await sysReadFile(picked) }), kind === "logo" ? "Logo uploaded." : "Favicon uploaded.");
      Object.assign(brand, b); applyBrand(brand); paintFiles(); paintFoot();
    }) }, icon("l-upload"), "Upload this file");
    const input = h("input", { type: "file", "aria-label": kind === "logo" ? "Logo file" : "Favicon file", accept: kind === "favicon" ? "image/png,image/jpeg,image/gif,image/webp,image/x-icon,.ico" : "image/png,image/jpeg,image/gif,image/webp",
      disabled: !edit, onchange: async () => {
        picked = input.files[0] || null; up.disabled = !picked; note.hidden = !picked;
        if (picked) {
          const src = await sysReadFile(picked);
          prev.replaceChildren(h("img", { src, alt: "Preview" }));
          // tell the admin the picked image's size against the recommended one
          const img = new Image();
          img.onload = () => {
            const w = img.naturalWidth, hgt = img.naturalHeight, want = kind === "logo" ? 256 : 64;
            const tips = [];
            if (w && hgt && Math.abs(w - hgt) > Math.max(w, hgt) * 0.1) tips.push("it is not square, so it is shrunk to fit a square and looks small");
            if (Math.min(w, hgt) < (kind === "logo" ? 64 : 32)) tips.push(`it is smaller than ${kind === "logo" ? "64 × 64" : "32 × 32"} px and may look blurry`);
            note.replaceChildren(`This file is ${w} × ${hgt} px (${Math.ceil(picked.size / 1024)} KB). `,
              tips.length ? h("b", {}, `Recommended ${want} × ${want} px: ${tips.join("; ")}. `) : "Good size. ",
              "Nothing is saved until you press Upload this file.");
          };
          img.src = src;
        }
      } });
    return h("div", { class: "sys-asset" },
      h("div", { class: "sys-asset-head" }, h("div", {}, h("b", {}, kind === "logo" ? "Logo" : "Favicon"),
        h("p", { class: "muted small" }, kind === "logo"
          ? "Shown at 30 × 30 px in the sidebar of the admin panel and the customer portal. Best: a square PNG with a transparent background, 256 × 256 px (at least 64 × 64). A wide logo is shrunk to fit the square. Up to 1 MB. Removing it restores the default mark."
          : "The small icon in the browser tab. Best: a square PNG 64 × 64 px, or an .ico with 32 × 32 and 48 × 48 inside. Up to 256 KB. Removing it restores the default.")),
        sysBadge(url ? "ok" : "nodot", url ? "Configured" : "Using the default")),
      h("div", { class: "sys-upload" }, prev, h("div", { class: "sys-upload-ctl" }, input,
        h("div", { class: "row-actions" }, up, url && edit ? h("button", { class: "btn xs t-crit", type: "button", onclick: busy(async () => {
          if (!await confirmBox(`Remove the ${kind}?`, kind === "logo" ? "The sidebar and sign-in page show the default mark again." : "The browser tab shows the default icon again.", "Remove", true)) return;
          Object.assign(brand, await run(() => api("DELETE", "branding/" + kind), "Removed.")); applyBrand(brand); paintFiles(); paintFoot();
        }) }, icon("l-trash"), "Remove") : null), note)));
  };
  const paintFiles = () => files.replaceChildren(asset("logo"), asset("favicon"));
  paintFiles(); paintFoot();
  root.replaceChildren(
    sysCard("Name and title", "Plain text. Both are shown to everyone who reaches the panel or the portal, signed in or not.", h("div", {}, f.el,
      h("div", { class: "sys-strip" }, h("span", { class: "muted" }, "Browser tab:"), tab), h("div", { class: "toolbar end" }, save))),
    sysCard("Logo and favicon", "Logo: square, 256 × 256 px, up to 1 MB. Favicon: square, 64 × 64 px, up to 256 KB. PNG, JPEG, GIF or WEBP; a favicon may also be an .ico. SVG is not accepted — it is XML and can carry script.", files),
    foot);
}

// ------------------------------------------------------------------ Mail
async function pageMail(root) {
  const edit = sysEdit();
  let v, cur = null;
  const listBox = h("div"), editBox = h("div"), senderBox = h("div"), testBox = h("div"), logBox = h("div");
  root.replaceChildren(h("div", { class: "two sys-two sys-mail" }, listBox, editBox), h("div", { class: "cols-2 sys-cols" }, senderBox, testBox), logBox);
  const head = () => sysHead({ sub: "The SMTP servers every email goes through: receipts, low balance, tickets, alarms and promo email. Tried in order.",
    badges: [sysBadge(v.configured ? "ok" : "warn", v.configured ? "Configured" : "Not configured")],
    right: edit ? [h("button", { class: "btn primary", type: "button", onclick: () => { cur = "new"; paintEditor(); } }, icon("plus"), "Add SMTP server")] : [] });
  async function load(keep) {
    v = await GET("system/mail/servers");
    if (keep !== undefined) cur = keep;
    if (cur !== "new" && !v.servers.some((s) => s.id === cur)) cur = v.servers[0]?.id ?? "new";
    head(); paintList(); paintEditor(); paintSender(); paintTest();
  }
  const dot = (s) => h("span", { class: "sys-dot" + (s.last_status === "ok" ? " on" : s.last_status === "failed" ? " bad" : ""),
    title: s.last_status === "ok" ? "Last send or test worked " + sysTime(s.last_at) : s.last_status === "failed" ? "Failed " + sysTime(s.last_at) + ": " + s.last_error : "Not used yet" });
  const move = async (id, dir) => {
    const ids = v.servers.map((s) => s.id); const i = ids.indexOf(id), j = i + dir;
    if (j < 0 || j >= ids.length) return;
    [ids[i], ids[j]] = [ids[j], ids[i]];
    v = await run(() => api("POST", "system/mail/servers/order", { ids }), "Order saved."); load();
  };
  function paintList() {
    listBox.replaceChildren(sysCard("SMTP servers", "Tried in order. The first one that accepts the message wins.", h("div", {},
      v.servers.length ? h("div", { class: "sys-srvlist" }, v.servers.map((s, i) => h("div", { class: "sys-srv" + (cur === s.id ? " on" : ""), role: "button", tabindex: "0",
        onclick: (e) => { if (!e.target.closest("button")) { cur = s.id; paintList(); paintEditor(); } }, onkeydown: (e) => { if (e.key === "Enter") { cur = s.id; paintList(); paintEditor(); } } },
        h("span", { class: "sys-srv-n mono" }, String(i + 1)),
        h("div", { class: "sys-srv-main" }, h("div", {}, h("b", {}, s.label), s.primary ? sysBadge("ok", "PRIMARY") : null, !s.enabled ? sysBadge("", "off") : null, s.marketing ? sysBadge("nodot", "promo") : null),
          h("small", { class: "mono muted" }, `${s.host}:${s.port} · ${s.security}`)),
        dot(s),
        edit ? h("div", { class: "row-actions" }, h("button", { class: "btn xs ghost", type: "button", "aria-label": "Move up", disabled: i === 0, onclick: busy(() => move(s.id, -1)) }, "↑"),
          h("button", { class: "btn xs ghost", type: "button", "aria-label": "Move down", disabled: i === v.servers.length - 1, onclick: busy(() => move(s.id, 1)) }, "↓")) : null)))
        : stateEmpty("No SMTP server yet", "Add one: until then the switch sends no email.", edit ? h("button", { class: "btn primary", type: "button", onclick: () => { cur = "new"; paintEditor(); } }, icon("plus"), "Add SMTP server") : null),
      h("div", { class: "sys-toggle-row" }, h("span", {}, h("b", {}, "Automatic failover"), h("small", { class: "muted sys-block" }, "Retry the next server when one refuses.")),
        sysSwitch(v.failover, "Automatic failover", async (on) => { v = await run(() => api("PUT", "system/mail/failover", { on }), on ? "Failover on." : "Failover off."); load(); }, !edit)))));
  }
  function paintEditor() {
    const s = cur === "new" ? null : v.servers.find((x) => x.id === cur);
    if (cur !== "new" && !s) { editBox.replaceChildren(); return; }
    const f = form([
      { type: "heading", label: "Server" },
      { name: "label", label: "Label", required: true, placeholder: "Primary", help: "Your name for it, shown in the list and the mail log." },
      { name: "host", label: "Host", required: true, placeholder: "smtp.example.com", help: "Host name or IP address of the mail server." },
      { name: "port", label: "Port", type: "number", help: "587 for STARTTLS, 465 for TLS, 25 for a local relay." },
      { name: "security", label: "Encryption", type: "select", options: [["starttls", "STARTTLS (port 587)"], ["tls", "TLS (port 465)"], ["none", "None (port 25, local relay)"]], help: "Match the port: STARTTLS on 587, TLS on 465." },
      { type: "heading", label: "Sign-in" },
      { name: "username", label: "Username", placeholder: "Leave empty if the server needs none", help: "Usually the full mailbox address." },
      { name: "password", label: "Password", type: "password", keepSecret: !!s, help: s ? (s.has_password ? "A password is saved. Leave empty to keep it; - removes it." : "No password saved.") : "Kept secret: never shown again." },
      { type: "heading", label: "Use" },
      { name: "enabled", label: "Enabled", type: "bool", help: "Off: the server is skipped." },
      { name: "marketing", label: "Use for promo mail", type: "bool", help: "Lead promo email goes only through servers marked here." },
      { name: "daily_limit", label: "Promo emails per day", type: "number", help: "0 = no limit. Other mail is never limited." },
    ], s ? { ...s, enabled: s.enabled ? 1 : 0, marketing: s.marketing ? 1 : 0 } : { port: 587, security: "starttls", enabled: 1, marketing: 1, daily_limit: 0, label: v.servers.length ? "Backup" : "Primary" });
    const btns = edit ? h("div", { class: "toolbar end" },
      s ? h("button", { class: "btn", type: "button", onclick: busy(async () => { const r = await run(() => api("POST", `system/mail/servers/${s.id}/test`)); toast(r.message); load(); }) }, "Test connection") : null,
      s ? h("button", { class: "btn t-crit", type: "button", onclick: busy(async () => {
        if (!await confirmBox(`Remove ${s.label}?`, "Its settings, including the password, are deleted.", "Remove", true,
          { impact: [s.primary ? "The next server becomes the primary one" : "Mail no longer goes through it", v.servers.length === 1 ? "No server is left: the switch sends no email" : null].filter(Boolean) })) return;
        await run(() => api("DELETE", `system/mail/servers/${s.id}`), "Server removed."); cur = null; load();
      }) }, "Remove") : null,
      h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
        const x = f.read();
        x.enabled = !!x.enabled; x.marketing = !!x.marketing;
        if (s) { await run(() => api("PATCH", `system/mail/servers/${s.id}`, x), "Server saved."); load(s.id); }
        else { const out = await run(() => api("POST", "system/mail/servers", x), "Server added."); load(out.servers[out.servers.length - 1]?.id); }
      }) }, s ? "Save server" : "Add server")) : null;
    editBox.replaceChildren(sysCard(s ? s.label : "New SMTP server", s ? (s.last_status === "failed" ? "Last attempt failed: " + s.last_error : s.last_status === "ok" ? "Last attempt worked " + sysTime(s.last_at) + "." : "Not used yet.") : "Added at the end of the list.", h("div", {}, f.el, btns)));
  }
  function paintSender() {
    const f = form([
      { name: "from_address", label: "From address", type: "email", placeholder: "no-reply@example.com", help: "Every email is sent from this address. Your servers must allow it." },
      { name: "from_name", label: "From name", placeholder: "Any Call Support", help: "Shown as the sender's name." },
      { name: "mail_reply_to", label: "Reply-to", type: "email", placeholder: "support@example.com", help: "Optional. Where answers go." },
    ], v);
    senderBox.replaceChildren(sysCard("Sender", "Who the email comes from.", h("div", {}, f.el, edit ? h("div", { class: "toolbar end" },
      h("button", { class: "btn ghost", type: "button", onclick: () => paintSender() }, "Discard changes"),
      h("button", { class: "btn primary", type: "button", onclick: busy(async () => { await run(() => api("PUT", "system/settings/mail", f.read()), "Sender saved."); load(); }) }, "Save settings")) : null)));
  }
  async function paintTest() {
    const tpls = await GET("system/email-templates").catch(() => []);
    const to = h("input", { type: "email", placeholder: "you@example.com", "aria-label": "Send to" });
    const tpl = h("select", { "aria-label": "Template" }, h("option", { value: "" }, "Plain test message"), tpls.map((t) => h("option", { value: t.key }, t.name)));
    const via = h("select", { "aria-label": "Send through" }, h("option", { value: "0" }, "Normal order, with failover"), v.servers.map((s) => h("option", { value: s.id }, "Only: " + s.label)));
    testBox.replaceChildren(sysCard("Send a test email", "Uses the saved settings. Templates are filled with example values.", h("div", {},
      h("div", { class: "form" }, sysField("Send to", to), sysField("Template", picker(tpl, { label: "Template", placeholder: "Search templates…" })),
        sysField("Send through", picker(via, { label: "Send through" }), "Pick one server to check it alone.")),
      h("div", { class: "toolbar end" }, h("button", { class: "btn", type: "button", disabled: !edit, onclick: busy(async () => {
        if (!to.value.includes("@")) return toast("Enter a valid email address.", true);
        try { const r = await run(() => api("POST", "system/mail/test", { to: to.value, template: tpl.value, server_id: Number(via.value) })); toast(r.message); } finally { loadLog(); load(); }
      }) }, "Send test email")))));
  }
  let logRows = [];
  async function loadLog() {
    const r = await GET("system/mail/log?channel=email&limit=100");
    logRows = r.rows;
    logBox.replaceChildren(sysTiles([{ label: "Sent (24 h)", value: fmtInt(r.sent_24h), tone: "ok" }, { label: "Failed (24 h)", value: fmtInt(r.failed_24h), tone: r.failed_24h ? "crit" : "" }]),
      sysTableCard("Recent mail", "The last 100 emails, sent or failed.", [
        { key: "time", label: "Time", render: (m) => sysTime(m.created_at) },
        { key: "to", label: "To", render: (m) => m.recipient },
        { key: "subject", label: "Subject", cls: "wrap", render: (m) => m.subject },
        { key: "status", label: "Status", render: (m) => statusBadge(m.status) },
        { key: "error", label: "Error", cls: "wrap", render: (m) => (m.error ? h("small", { class: "muted" }, m.error) : "") },
      ], r.rows, { columnsKey: "sys-mail-log", plain: true, toolbar: { onRefresh: () => loadLog(), onExport: () => downloadText(`mail-log-${today()}.csv`, toCSV(["created_at", "recipient", "subject", "status", "error"], logRows)) },
        emptyTitle: "No mail sent yet" }));
  }
  await load();
  await loadLog();
}

// ------------------------------------------------------------------ Email templates
const SYS_TPL_KINDS = [["system", "System"], ["lead", "Lead promo"]];
async function pageEmailTemplates(root) {
  const edit = sysEdit();
  sysHead({ sub: "Every message the switch sends. Words in braces, like {name}, are filled in when it is sent.", badges: [sysBadge("warn", "Admin only")],
    right: edit ? [h("button", { class: "btn primary", type: "button", onclick: () => sysTplNew(() => load()) }, icon("plus"), "New promo template")] : [] });
  let list = [], kinds = new Set(); // ticked kinds; none = every template
  const box = h("div");
  root.replaceChildren(box);
  async function load(openKey) {
    try { list = await GET("system/email-templates"); } catch (e) { box.replaceChildren(stateFailed(e, load)); return; }
    paint();
    if (openKey) { const t = list.find((x) => x.key === openKey); if (t) sysTplEditor(t, load); }
  }
  function paint() {
    const rows = list.filter((t) => !kinds.size || kinds.has(t.kind));
    const overrides = list.filter((t) => t.overridden).length;
    box.replaceChildren(sysTableCard("Templates", `${fmtInt(overrides)} overrides · ${fmtInt(list.length)} templates`, [
      { key: "name", label: "Template", cls: "wrap", render: (t) => h("div", {}, h("b", {}, t.name), h("small", { class: "muted sys-block" }, t.description || (t.kind === "lead" ? "Promo email for sales leads." : ""))) },
      { key: "key", label: "Key", render: (t) => h("span", { class: "mono" }, t.key) },
      { key: "subject", label: "Subject", cls: "wrap", render: (t) => (t.enabled ? t.subject : h("span", { class: "muted" }, "Off — never sent")) },
      { key: "source", label: "Source", render: (t) => (t.overridden ? sysBadge("info", t.revisions ? `Database · rev ${t.revisions + 1}` : "Database") : sysBadge("nodot", "Default")) },
      { key: "updated", label: "Last updated", render: (t) => (t.updated_at ? sysTime(t.updated_at) : "—") },
    ], rows, {
      columnsKey: "sys-templates", plain: true,
      toolbar: { filterLabel: "Kind", chipsAll: list.length,
        chips: SYS_TPL_KINDS.map(([k, l]) => ({ label: l, count: list.filter((t) => t.kind === k).length, on: kinds.has(k), onClick: () => { kinds.has(k) ? kinds.delete(k) : kinds.add(k); paint(); } })),
        onChips: (idx) => { kinds = new Set(idx.map((i) => SYS_TPL_KINDS[i][0])); paint(); },
        onRefresh: () => load() },
      actions: (t) => [
        { label: edit ? "Edit" : "View", icon: "l-edit", run: () => sysTplEditor(t, load) },
        { label: "Preview", icon: "l-external", run: () => sysTplPreview(t) },
        { label: "Revisions", icon: "l-fileclock", run: () => sysTplRevisions(t, load) },
        edit && t.kind === "lead" && t.key !== "lead_intro" ? { label: "Delete", icon: "l-trash", tone: "crit", run: busy(async () => {
          if (!await confirmBox(`Delete ${t.name}?`, "This cannot be undone.", "Delete", true, { impact: ["The template and its revisions are deleted", "Queued promo emails using it fail"], phrase: t.key })) return;
          await run(() => api("DELETE", `system/email-templates/${t.key}`), "Deleted."); load();
        }) } : null,
      ].filter(Boolean),
      onRow: (t) => sysTplEditor(t, load),
    }));
  }
  await load();
}
async function sysTplPreview(t, subject, body) {
  const p = await run(() => api("POST", `system/email-templates/${t.key}/preview`, subject !== undefined ? { subject, body } : {}));
  drawer("Preview — " + t.name, h("div", { class: "sys-preview", "aria-label": "Email preview" }, h("div", { class: "sys-preview-subj" }, h("small", {}, "Subject"), h("b", {}, p.subject)), h("pre", {}, p.body)),
    [], { sub: "Filled with example values.", wide: true });
}
async function sysTplRevisions(t, done) {
  const revs = await run(() => GET(`system/email-templates/${t.key}/revisions`));
  const edit = sysEdit();
  const close = drawer("Revisions — " + t.name, table([
    { label: "Rev", render: (r) => h("span", { class: "mono" }, String(revs.length - revs.indexOf(r))) },
    { label: "Action", render: (r) => r.action || "saved" },
    { label: "Subject", cls: "wrap", render: (r) => r.subject },
    { label: "By", render: (r) => r.saved_by || "—" },
    { label: "When", render: (r) => sysTime(r.created_at) },
    { label: "Size", num: true, render: (r) => fmtInt((r.body || "").length) + " ch" },
  ], revs, { actions: edit ? (r) => [{ label: "Restore", icon: "l-refresh", run: busy(async () => {
    await run(() => api("POST", `system/email-templates/${t.key}/revisions/${r.id}/restore`), "Restored."); close(); done(t.key);
  }) }] : null, emptyTitle: "No earlier versions", emptyText: "Each save keeps the previous text here (the last 20)." }), [], { wide: true, sub: "Earlier texts of this template." });
}
function sysTplEditor(t, done) {
  const edit = sysEdit();
  const subj = h("input", { type: "text", value: t.subject === t.default_subject ? "" : t.subject, placeholder: t.default_subject || "", "aria-label": "Subject", readonly: !edit });
  const body = h("textarea", { class: "plain sys-tpl-body", "aria-label": "Message", rows: 14, readonly: !edit }); body.value = t.body;
  const en = h("input", { type: "checkbox", checked: t.enabled, disabled: !edit });
  const insert = (f) => { const p = body.selectionStart ?? body.value.length; body.value = body.value.slice(0, p) + `{${f}}` + body.value.slice(body.selectionEnd ?? p); body.focus(); };
  const testTo = h("input", { type: "email", placeholder: "you@example.com", "aria-label": "Send test to" });
  const via = h("select", { "aria-label": "Send through" }, h("option", { value: "0" }, "Normal order, with failover"));
  GET("system/mail/servers").then((m) => via.append(...m.servers.map((s) => h("option", { value: s.id }, "Only: " + s.label)))).catch(() => {});
  const subjValue = () => subj.value.trim() || t.default_subject || "";
  const close = drawer("Edit — " + t.name, h("div", {},
    h("div", { class: "note" }, t.overridden ? `Currently overridden in the database${t.revisions ? ` (revision ${t.revisions + 1})` : ""}${t.updated_at ? ", saved " + sysTime(t.updated_at) : ""}.` : "Currently using the shipped default text."),
    h("div", { class: "fsec" }, h("span", {}, "Message"), h("i")),
    h("label", { class: "check" }, en, "Send this email (off: it is never sent)"),
    sysField("Subject", subj, t.default_subject ? `Leave empty to keep the built-in subject: ${t.default_subject}` : "Required for a promo template."),
    h("div", { class: "sys-fields" }, h("span", { class: "muted small" }, "Available placeholders — click to add (anything else is refused when you save):"),
      t.fields.map((f) => h("button", { type: "button", class: "chip", disabled: !edit, onclick: () => insert(f) }, `{${f}}`))),
    sysField("Message", body),
    edit ? h("div", { class: "sys-test" }, sysField("Send test to", testTo), sysField("Send through", picker(via, { label: "Send through" })),
      h("button", { class: "btn", type: "button", onclick: busy(async () => {
        if (!testTo.value.includes("@")) return toast("Enter a valid email address.", true);
        const r = await run(() => api("POST", `system/email-templates/${t.key}/test`, { to: testTo.value, subject: subjValue(), body: body.value, server_id: Number(via.value) })); toast(r.message);
      }) }, "Send test")) : null), [
    h("button", { class: "btn", type: "button", onclick: busy(() => sysTplPreview(t, subjValue(), body.value)) }, "Preview"),
    h("button", { class: "btn", type: "button", onclick: busy(() => sysTplRevisions(t, (k) => { close(); done(k); })) }, `Revisions (${t.revisions})`),
    edit && t.has_default ? h("button", { class: "btn", type: "button", title: "Put the shipped text in the editor; nothing is saved until you press Save", onclick: () => { subj.value = ""; body.value = t.default_body || ""; toast("Default text in the editor. Press Save to keep it."); } }, "Restore default text") : null,
    edit && t.has_default && t.overridden ? h("button", { class: "btn t-crit", type: "button", onclick: busy(async () => {
      if (!await confirmBox("Reset to the shipped default?", "The current text is kept as a revision.", "Reset to default", true)) return;
      await run(() => api("POST", `system/email-templates/${t.key}/reset`), "Reset to the shipped default."); close(); done(t.key);
    }) }, "Reset to default") : null,
    edit ? h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      await run(() => api("PUT", `system/email-templates/${t.key}`, { subject: subj.value.trim(), body: body.value, enabled: en.checked }), "Saved."); close(); done(t.key);
    }) }, "Save") : null], { wide: true, sub: `${t.key} · ${t.kind === "lead" ? "lead promo" : "system"} template`, status: t.enabled ? sysBadge("ok", "On") : sysBadge("", "Off") });
}
function sysTplNew(done) {
  const f = form([
    { type: "heading", label: "Template" },
    { name: "key", label: "Name", required: true, placeholder: "spring_offer", help: "Lower-case letters, digits and _. Saved as lead_<name>." },
    { type: "heading", label: "Email" },
    { name: "subject", label: "Subject", required: true, placeholder: "A better rate for {lead_company}", help: "The subject line leads see. Placeholders work here too." },
    { name: "body", label: "Message", type: "textarea", plain: true, required: true, default: "Hello {name},\n\n\n\n{company}\n{portal_url}\n\nTo stop these emails: {unsubscribe}",
      help: "Fields: {name}, {lead_company}, {company}, {portal_url}, {unsubscribe}." },
  ]);
  const close = drawer("New promo template", f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
    const v = f.read();
    await run(() => api("POST", "system/email-templates", v), "Template added."); close(); done?.("lead_" + v.key.replace(/^lead_/, ""));
  }) }, "Add template")], { sub: "A promo email for sales leads. It shows on the Lead Promo Email page." });
}

// ------------------------------------------------------------------ Lead Promo Email
async function pageLeadPromo(root) {
  sysHead({ sub: "Send a promo template to sales leads (not customers). Every email carries an unsubscribe link; people who unsubscribe are never mailed again.",
    badges: [sysBadge("warn", "Admin only")] });
  const kp = h("div"), warn = h("div"), tabsBox = h("div");
  root.replaceChildren(warn, kp, tabsBox);
  let o;
  const loadKpis = async () => {
    o = await GET("lead-promo/overview");
    warn.replaceChildren(!o.mail_ready ? h("div", { class: "banner" }, "Set up an SMTP server on the Mail page before sending.") :
      !o.portal_url ? h("div", { class: "banner" }, "Set the portal address in Settings: the unsubscribe link points there.") : null);
    kp.replaceChildren(sysTiles([
      { label: "New leads", value: fmtInt(o.leads.new), sub: "never mailed" }, { label: "Mailed", value: fmtInt(o.leads.sent) },
      { label: "Unsubscribed", value: fmtInt(o.leads.unsubscribed), caption: `${fmtInt(o.suppressed)} on the do-not-mail list` },
      { label: "Queued", value: fmtInt(o.queued), caption: o.paused ? "paused" : `${o.per_tick || 30} sent per minute`, tone: o.paused && o.queued ? "warn" : "" },
      { label: "Sent today", value: fmtInt(o.sent_today), tone: "ok" }, { label: "Failed today", value: fmtInt(o.failed_today), tone: o.failed_today ? "crit" : "" },
    ]));
    return o;
  };
  await loadKpis();
  const t = tabs([
    { key: "send", label: "Send", load: (el) => sysLeadSendTab(el, loadKpis, () => t.show("log")) },
    { key: "log", label: "History", load: (el) => sysLeadLogTab(el, loadKpis) },
    { key: "leads", label: "Leads", count: o.leads.new + o.leads.sent + o.leads.failed + o.leads.unsubscribed, load: (el) => sysLeadsTab(el, loadKpis) },
    { key: "suppress", label: "Do not mail", count: o.suppressed, load: (el) => sysSuppressTab(el, loadKpis) },
  ]);
  tabsBox.replaceChildren(t.el);
}
async function sysLeadSendTab(el, refresh, toLog) {
  const edit = sysEdit();
  const [tpls, ov] = await Promise.all([GET("system/email-templates").then((l) => l.filter((x) => x.kind === "lead")), refresh()]);
  let src = "saved";
  const tpl = h("select", { "aria-label": "Template" }, tpls.map((x) => h("option", { value: x.key }, x.name + (x.enabled ? "" : " (off)"))));
  const status = h("select", { "aria-label": "Send to" }, [["new", "Leads never mailed"], ["sent", "Leads mailed before"], ["failed", "Leads whose last email failed"]].map(([v, l]) => h("option", { value: v }, l)));
  const limit = h("input", { type: "number", min: 1, max: 5000, value: 200, "aria-label": "At most" });
  const paste = h("textarea", { rows: 6, placeholder: "one@example.com\nTwo Person <two@example.com>\nthree@example.com, Three, Example Telecom", "aria-label": "Addresses" });
  const count = h("small", { class: "muted" }, "0 valid addresses");
  const reAddr = /[^\s<>,;"']+@[^\s<>,;"']+\.[^\s<>,;"']+/g;
  const recount = () => { const n = new Set((paste.value.match(reAddr) || []).map((x) => x.toLowerCase())).size; count.textContent = `${fmtInt(n)} valid address${n === 1 ? "" : "es"}`; return n; };
  paste.addEventListener("input", recount);
  const file = h("input", { type: "file", accept: ".csv,.txt,text/csv,text/plain", "aria-label": "Lead file", onchange: async () => {
    const fl = file.files[0]; if (!fl) return;
    if (fl.size > 2 << 20) { toast("The file is larger than 2 MB.", true); return; }
    paste.value = await sysReadFile(fl, true); recount();
  } });
  const srcPane = h("div");
  const paintSrc = () => {
    srcBtns.forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.k === src)));
    srcPane.replaceChildren(src === "saved" ? h("div", { class: "form" }, sysField("Send to", status), sysField("At most", limit, "Up to 5000 in one go."))
      : h("div", {}, src === "upload" ? sysField("File", file, "A CSV or text file: one address per line, or email,name,company.") : null, sysField(src === "upload" ? "Addresses in the file" : "Addresses", paste), count,
        h("p", { class: "muted small" }, "New addresses are saved as leads. People on the do-not-mail list are skipped.")));
  };
  const srcBtns = [["saved", "Saved leads"], ["paste", "Paste"], ["upload", "Upload file"]].map(([k, l]) => h("button", { type: "button", class: "kchip", "data-k": k, onclick: () => { src = k; paintSrc(); } }, l));
  const signup = h("input", { type: "url", value: ov.signup_url || "", placeholder: ov.portal_url || "https://…", "aria-label": "Sign-up URL" });
  const delay = h("input", { type: "number", min: 0, max: 60000, value: ov.delay_ms || 0, "aria-label": "Send delay" });
  const channels = h("div");
  const paintChannels = (list) => channels.replaceChildren(list.length ? list.map((c) => {
    const lim = h("input", { type: "number", min: 0, value: c.daily_limit, class: "sys-num", "aria-label": `Daily limit for ${c.label}`, disabled: !edit });
    return h("div", { class: "sys-toggle-row" }, h("span", {}, h("b", {}, c.label), !c.enabled ? sysBadge("", "off") : null, h("small", { class: "muted sys-block mono" }, `${c.host} · ${fmtInt(c.sent_today)} sent today`)),
      h("div", { class: "row-actions" }, lim, h("button", { class: "btn xs", type: "button", disabled: !edit, onclick: busy(async () => {
        await run(() => api("PATCH", `system/mail/servers/${c.id}`, { daily_limit: Number(lim.value) || 0 }), "Limit saved."); paintChannels((await refresh()).channels);
      }) }, "Set"), sysSwitch(c.marketing, `Use ${c.label} for promo mail`, async (on) => {
        await run(() => api("PATCH", `system/mail/servers/${c.id}`, { marketing: on }), on ? "Used for promo mail." : "Not used for promo mail."); paintChannels((await refresh()).channels);
      }, !edit)));
  }) : h("p", { class: "muted" }, "No SMTP server yet. Add one on the Mail page."));
  paintChannels(ov.channels);
  const preview = h("div"), prog = h("div");
  const paintPreview = async () => {
    const x = tpls.find((y) => y.key === tpl.value);
    if (!x) return preview.replaceChildren(stateEmpty("No promo template", "Add one on the Email templates page."));
    const p = await api("POST", `system/email-templates/${x.key}/preview`, {}).catch(() => null);
    preview.replaceChildren(p ? h("div", { class: "sys-preview" }, h("div", { class: "sys-preview-subj" }, h("small", {}, "Subject"), h("b", {}, p.subject)), h("pre", {}, p.body),
      h("p", { class: "muted small pad" }, "An unsubscribe line is added at the end when the template has no {unsubscribe} field.")) : null);
  };
  tpl.addEventListener("change", paintPreview);
  const paintProg = (v) => {
    const p = v.progress, done = p.sent + p.failed + p.skipped;
    const pct = p.total ? Math.round(done * 100 / p.total) : 0;
    const bar = h("div", { class: "sys-meter" }, h("div", { class: "sys-meter-bar" })); bar.firstChild.style.width = pct + "%";
    prog.replaceChildren(sysCard("Progress", p.batch ? `Last send: ${p.template} · started ${sysTime(p.started_at)}` : "Nothing sent yet.", h("div", {},
      p.batch ? [bar, h("div", { class: "sys-progress" }, [["Total", p.total], ["Sent", p.sent], ["Failed", p.failed], ["Skipped", p.skipped], ["Queued", p.queued]].map(([l, n]) => h("div", {}, h("small", {}, l), h("b", { class: "mono" }, fmtInt(n)))))] : null,
      h("div", { class: "toolbar end" }, edit ? h("button", { class: "btn", type: "button", onclick: busy(async () => {
        await run(() => api("PUT", "system/settings/leads", { lead_paused: !v.paused }), v.paused ? "Sending resumed." : "Sending paused."); paintProg(await refresh());
      }) }, v.paused ? "Resume" : "Pause") : null, v.paused ? sysBadge("warn", "Paused") : p.queued ? sysBadge("info", "Sending") : null))));
  };
  paintProg(ov);
  const timer = setInterval(async () => { if (!prog.isConnected) { clearInterval(timer); return; } try { const v = await refresh(); if (v.progress.queued || v.queued) paintProg(v); } catch { /* next tick */ } }, 4000);
  if (state.timers) state.timers.push(timer);
  const send = h("button", { class: "btn primary", type: "button", disabled: !edit || !tpls.length, onclick: busy(async () => {
    const name = tpl.selectedOptions[0]?.textContent || tpl.value;
    const body = { template: tpl.value };
    let who;
    if (src === "saved") { body.status = status.value; body.limit = Number(limit.value) || 200; who = `up to ${fmtInt(body.limit)} ${status.selectedOptions[0].textContent.toLowerCase()}`; }
    else { const n = recount(); if (!n) return toast("Paste or upload at least one address.", true); body.emails = paste.value; who = `${fmtInt(n)} pasted address${n === 1 ? "" : "es"}`; }
    const ch = ov.channels.filter((c) => c.enabled && c.marketing).map((c) => c.label);
    if (!await confirmBox("Confirm bulk send", `Send "${name}" to ${who}? Sent emails cannot be called back.`, "Send", false,
      { impact: [`Template: ${name}`, `Recipients: ${who}`, `Through: ${ch.length ? ch.join(", ") : "no promo server — the emails will fail"}`, Number(delay.value) ? `${fmtInt(delay.value)} ms between emails` : null].filter(Boolean) })) return;
    const sv = { lead_send_delay_ms: String(Number(delay.value) || 0), lead_signup_url: signup.value.trim() };
    await run(() => api("PUT", "system/settings/leads", sv));
    const r = await run(() => api("POST", "lead-promo/send", body)); toast(r.message); paintProg(await refresh());
  }) }, "Send");
  el.replaceChildren(h("div", { class: "two sys-two" },
    h("div", {},
      sysCard("Recipients", "Who gets this email.", h("div", {}, h("div", { class: "kchips sys-seg" }, srcBtns), srcPane)),
      sysCard("Message and sending", null, h("div", {},
        h("div", { class: "form" }, sysField("Template", picker(tpl, { label: "Template", placeholder: "Search templates…" }), "Promo templates from the Email templates page."),
          sysField("Sign-up URL", signup, "Fills {portal_url} in promo mail. Empty uses the portal address."),
          sysField("Send delay (ms)", delay, "Wait between two emails. 0 sends as fast as the server takes them.")),
        h("div", { class: "fsec" }, h("span", {}, "SMTP channels"), h("i")), channels,
        h("div", { class: "toolbar end" }, send)))),
    h("div", {}, prog, sysCard("Preview", "With example values.", preview))));
  paintSrc(); paintPreview();
}
async function sysLeadLogTab(el, refresh) {
  const servers = await GET("system/mail/servers").then((m) => m.servers).catch(() => []);
  let rows = [];
  const box = h("div");
  el.replaceChildren(box);
  const clear = sysEdit() ? h("button", { class: "btn xs t-crit", type: "button", onclick: busy(async () => {
    if (!await confirmBox("Clear ALL send log entries?", "This cannot be undone.", "Clear log", true, { impact: ["Sent, failed and skipped lines are removed", "Queued emails stay and still go out"] })) return;
    await run(() => api("DELETE", "lead-promo/sends"), "Log cleared."); reload(); refresh();
  }) }, icon("l-trash"), "Clear log") : null;
  const th = sysTitled(box, "Send log", " ", clear);
  const reload = await localList(box, {
    key: "sys-lead-log", urlKey: "leadhist", searchHint: "Search email or name",
    search: (m) => `${m.email} ${m.name || ""}`,
    fetch: async () => { rows = (await GET("lead-promo/sends?limit=5000")).rows; refresh(); return rows; },
    onData: (r) => th.setSub(`${fmtInt(r.length)} lines`),
    dateRange: { field: "created_at" },
    filters: [
      { name: "status", label: "Status", any: "All statuses", options: ["queued", "sent", "failed", "skipped"].map((s) => [s, sysStatusText(s)]) },
      { name: "channel", label: "Channel", any: "All channels", options: servers.map((s) => [s.label, s.label]) },
    ],
    columns: [
      { key: "time", label: "Timestamp", render: (m) => sysTime(m.sent_at || m.created_at) },
      { key: "email", label: "Email", render: (m) => m.email },
      { key: "name", label: "Name", render: (m) => m.name || "—" },
      { key: "channel", label: "Channel", render: (m) => m.channel || "—" },
      { key: "template", label: "Template", render: (m) => h("span", { class: "mono" }, m.template) },
      { key: "status", label: "Status", render: (m) => sysBadge({ queued: "info", sent: "ok", failed: "err", skipped: "" }[m.status], sysStatusText(m.status)) },
      { key: "error", label: "Error", cls: "wrap", render: (m) => (m.error ? h("small", { class: "muted" }, m.error) : "") },
    ],
    emptyTitle: "Nothing sent yet",
  });
}

async function sysLeadsTab(el, refresh) {
  const box = h("div");
  el.replaceChildren(box);
  await listPage(box, {
    path: "leads", screen: "system", searchHint: "Email, name or company", newLabel: "Add lead", headActions: false,
    facets: [{ label: "New", params: { status: "new" } }, { label: "Mailed", params: { status: "sent" } }, { label: "Failed", params: { status: "failed" } }, { label: "Unsubscribed", params: { status: "unsubscribed" } }],
    importHelp: "CSV with the columns email, name, company, source (a header row is optional).",
    batch: { delete: true, deleteText: "The leads are removed. Their send history stays in the log." },
    columns: [
      { key: "email", label: "Email", render: (r) => r.email },
      { key: "name", label: "Name", render: (r) => r.name || "—" },
      { key: "company", label: "Company", render: (r) => r.company || "—" },
      { key: "source", label: "Source", render: (r) => r.source || "—" },
      { key: "status", label: "Status", render: (r) => sysBadge({ new: "info", sent: "ok", failed: "err", unsubscribed: "" }[r.status], { new: "New", sent: "Mailed", failed: "Failed", unsubscribed: "Unsubscribed" }[r.status]) },
      { key: "sends", label: "Sent", num: true, render: (r) => fmtInt(r.sends) },
    ],
    actions: sysEdit() ? (r, load) => [{ label: "Edit", icon: "l-edit", run: () => editLead(r, load) },
      { label: "Delete", icon: "l-trash", tone: "crit", run: busy(async () => {
        if (!await confirmBox(`Delete ${r.email}?`, "The lead is removed. Its send history stays in the log.", "Delete", true)) return;
        await run(() => api("DELETE", "leads/" + r.id), "Deleted."); load(); refresh();
      }) }] : null,
    onNew: (load) => editLead(null, load), onRow: sysEdit() ? (r, load) => editLead(r, load) : null,
    emptyTitle: "No leads yet", emptyText: "Add them one by one, import a CSV, or paste addresses on the Send tab.",
  });
  function editLead(row, load) {
    const f = form([
      { type: "heading", label: "Contact" },
      { name: "email", label: "Email", type: "email", required: true, placeholder: "name@company.com", help: "Promo email goes here. One lead per address." },
      { name: "name", label: "Name", help: "Fills {name}. Empty reads “there”." }, { name: "company", label: "Company", help: "Fills {lead_company}." },
      { type: "heading", label: "Notes" },
      { name: "source", label: "Source", placeholder: "trade show", help: "Where the lead came from. For you only." },
    ], row || {});
    const close = drawer(row ? row.email : "Add lead", f.el, [
      h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
        if (row) await run(() => api("PATCH", "leads/" + row.id, f.read()), "Saved."); else await run(() => api("POST", "leads", f.read()), "Lead added.");
        close(); load(); refresh();
      }) }, row ? "Save" : "Add lead")], { sub: "A sales lead, not a customer. Leads never get a portal login." });
  }
}
async function sysSuppressTab(el, refresh) {
  const edit = sysEdit();
  const load = async () => {
    const rows = await GET("lead-suppress");
    const email = h("input", { type: "email", placeholder: "someone@example.com", "aria-label": "Address to stop mailing" });
    el.replaceChildren(sysTableCard("Do not mail", "Addresses here never get promo email. People who click the unsubscribe link are added automatically and stay on the list.", [
      { key: "email", label: "Email", render: (r) => r.email },
      { key: "why", label: "Why", render: (r) => sysBadge(r.reason === "unsubscribed" ? "warn" : "nodot", sysStatusText(r.reason)) },
      { key: "since", label: "Since", render: (r) => sysTime(r.created_at) },
    ], rows, {
      plain: true,
      toolbar: { right: edit ? h("div", { class: "with-btn sys-addrow" }, email, h("button", { class: "btn xs", type: "button", onclick: busy(async () => {
        const r = await run(() => api("POST", "lead-suppress", { email: email.value })); toast(r.message); load(); refresh();
      }) }, icon("plus"), "Add")) : null, onRefresh: () => load() },
      actions: edit ? (r) => (r.reason === "manual" ? [{ label: "Remove", icon: "l-trash", tone: "crit", run: busy(async () => {
        await run(() => api("DELETE", "lead-suppress/" + encodeURIComponent(r.email)), "Removed."); load(); refresh();
      }) }] : []) : null,
      emptyTitle: "Nobody is on the list.",
    }));
  };
  await load();
}

// ------------------------------------------------------------------ Telegram
async function pageTelegram(root) {
  const vals = await GET("system/settings/telegram");
  const edit = sysEdit();
  sysHead({ sub: "Alerts from the switch to a Telegram chat or group you own. Messages only go out; the bot reads nothing.",
    badges: [sysBadge(vals.has_telegram_bot_token ? "ok" : "warn", vals.has_telegram_bot_token ? "Bot token saved" : "No bot yet")] });
  const savedHint = "A token is saved — leave empty to keep it";
  const token = h("input", { type: "text", class: "secret", autocomplete: "off", placeholder: vals.has_telegram_bot_token ? savedHint : "123456789:AA…", "aria-label": "Bot token", readonly: !edit });
  const chat = h("input", { type: "text", value: vals.telegram_admin_chat || "", placeholder: "-1001234567890", "aria-label": "Chat id", readonly: !edit });
  const bots = h("div");
  const paintBots = (on, text) => bots.replaceChildren(h("div", { class: "sys-botrow" }, h("span", { class: "sys-dot" + (on ? " on" : "") }),
    h("div", {}, h("b", {}, "Notification bot"), h("small", { class: "muted sys-block" }, text))));
  paintBots(vals.has_telegram_bot_token, vals.has_telegram_bot_token ? "Sends alerts to the admin chat. Token saved." : "No token yet. Make a bot with @BotFather and paste its token.");
  const alertRow = (v, k, label, hint) => h("div", { class: "sys-toggle-row" }, h("span", {}, h("b", {}, label), h("small", { class: "muted sys-block" }, hint)), sysSwitch(v[k] === "1", label, async (on) => {
    paint(await run(() => api("PUT", "system/settings/telegram", { [k]: on }), on ? "Alert on." : "Alert off."));
  }, !edit));
  const signupBox = h("div"), alertsBox = h("div");
  const paint = (v) => {
    signupBox.replaceChildren(alertRow(v, "telegram_alert_customers", "Announce new customers", "One message for each new customer account, with its name and email."));
    alertsBox.replaceChildren(alertRow(v, "telegram_alert_tickets", "Support tickets", "New tickets and customer replies."),
      alertRow(v, "telegram_alert_events", "Critical system events", "Disk full, failed jobs and similar."));
  };
  paint(vals);
  const save = h("button", { class: "btn primary", type: "button", disabled: !edit, onclick: busy(async () => {
    const out = await run(() => api("PUT", "system/settings/telegram", { telegram_bot_token: token.value, telegram_admin_chat: chat.value }), "Saved.");
    token.value = ""; if (out.has_telegram_bot_token) token.placeholder = savedHint;
    paintBots(out.has_telegram_bot_token, out.has_telegram_bot_token ? "Sends alerts to the admin chat. Token saved." : "No token yet.");
  }) }, "Save");
  const check = h("button", { class: "btn", type: "button", disabled: !edit, onclick: busy(async () => { const r = await run(() => api("POST", "system/telegram/check")); paintBots(true, r.message); toast(r.message); }) }, "Check the token");
  const test = h("button", { class: "btn", type: "button", disabled: !edit, onclick: busy(async () => { const r = await run(() => api("POST", "system/telegram/test", { chat_id: chat.value })); toast(r.message); }) }, "Send a test message");
  root.replaceChildren(
    h("div", { class: "two sys-two" },
      sysCard("Notification bot", "The bot that writes to your admin chat.", h("div", {},
        sysField("Bot token", token, "Kept secret: never shown again after saving. Send - to remove it."),
        sysField("Admin chat ID", chat, "The admin chat or group (groups start with -), or a channel @name the bot may post in."),
        h("div", { class: "toolbar end" }, check, test, save))),
      h("div", {}, sysCard("Bots on this server", null, bots), sysCard("Signup notifications", null, signupBox))),
    sysCard("Alerts", "Each alert is one short message to the admin chat.", alertsBox),
    sysTableCard("Where each value comes from", "Everything is saved on this page; nothing is read from files or the environment.", [
      { label: "Value", render: (r) => r[0] }, { label: "Source", render: (r) => r[1] }, { label: "State", render: (r) => r[2] },
    ], [["Bot token", "Saved here (secret)", vals.has_telegram_bot_token ? sysBadge("ok", "Set") : sysBadge("warn", "Missing")],
      ["Admin chat ID", "Saved here", vals.telegram_admin_chat ? h("span", { class: "mono" }, vals.telegram_admin_chat) : sysBadge("warn", "Missing")],
      ["Alert switches", "Saved here", `${["tickets", "customers", "events"].filter((k) => vals["telegram_alert_" + k] === "1").length} of 3 on`]], { plain: true }));
}

// ------------------------------------------------------------------ Recordings
async function pageRecordings(root) {
  const info = await GET("recordings/info");
  const edit = sysEdit();
  const d = info.disk, g = info.growth || {};
  const tone = d.status === "critical" ? "crit" : d.status === "warning" ? "warn" : "";
  const again = () => pageRecordings(root);
  sysHead({ sub: "Answered calls are recorded when recording is on — for everyone, or per customer below. Retention deletes old recordings automatically.",
    badges: [sysBadge(info.enabled ? "ok" : "", info.enabled ? "Recording on" : "Recording off"), sysBadge(tone === "crit" ? "err" : tone, `Disk ${d.used_pct}% used`)],
    right: [h("span", { class: "muted small mono", title: "When these figures were read" }, "Updated " + fmtTime(new Date()).slice(-8)),
      h("button", { class: "btn", type: "button", onclick: () => again() }, icon("l-refresh"), "Refresh"),
      edit ? h("span", { class: "muted small" }, "Record all calls") : null, edit ? sysSwitch(info.enabled, "Record all calls", async (on) => {
        await run(() => api("PUT", "system/settings/recordings", { recording_enabled: on }), on ? "Recording is on." : "Recording is off."); again();
      }) : null] });
  const retLabel = (n) => (Number(n) === 0 ? "forever" : `${n} days`);
  const ret = async (days) => { await run(() => api("PUT", "system/settings/recordings", { recording_keep_days: String(days) }), `Retention set to ${retLabel(days)}.`); again(); };
  const custom = h("input", { type: "number", min: 0, max: 3650, placeholder: "days", class: "sys-num", "aria-label": "Exact number of days" });
  const vmDays = h("input", { type: "number", min: 0, max: 3650, value: info.voicemail_keep_days || 0, class: "sys-num", "aria-label": "Days voicemail messages are kept" });
  const warnPct = h("input", { type: "number", min: 50, max: 99, value: info.warn_pct, class: "sys-num", "aria-label": "Warning at percent" });
  const critPct = h("input", { type: "number", min: 50, max: 99, value: info.crit_pct, class: "sys-num", "aria-label": "Critical at percent" });
  // delete by date: preview first, then the button shows how many go
  const from = h("input", { type: "datetime-local", "aria-label": "From" }), to = h("input", { type: "datetime-local", "aria-label": "To" });
  const rangeOut = h("div", { class: "sys-out" });
  const delRange = h("button", { class: "btn t-crit", type: "button", hidden: true });
  const previewRange = busy(async () => {
    if (!to.value) return toast("Pick the end time: recordings made before it are deleted.", true);
    const r = await run(() => api("POST", "recordings/purge", { from: sysToUTC(from.value), to: sysToUTC(to.value), apply: false }));
    rangeOut.replaceChildren(h("p", {}, r.message), h("p", { class: "muted small" }, "Nothing has been removed yet."));
    delRange.hidden = !r.count; delRange.textContent = `Delete ${fmtInt(r.count)} recording${r.count === 1 ? "" : "s"}`;
    delRange.onclick = busy(async () => {
      if (!await confirmBox(`Delete ${fmtInt(r.count)} recordings?`, "This cannot be undone.", "Delete", true, { impact: [r.message, "The sound files are removed from the disk"] })) return;
      const x = await run(() => api("POST", "recordings/purge", { from: sysToUTC(from.value), to: sysToUTC(to.value), apply: true })); toast(x.message); again();
    });
  });
  [from, to].forEach((i) => i.addEventListener("change", () => { delRange.hidden = true; rangeOut.replaceChildren(); }));
  const allOut = h("div", { class: "sys-out" });
  const delAll = h("button", { class: "btn danger solid", type: "button", hidden: true });
  const previewAll = busy(async () => {
    const r = await run(() => api("POST", "recordings/purge", { all: true, apply: false }));
    allOut.replaceChildren(h("p", {}, r.message), h("p", { class: "muted small" }, "Nothing has been removed yet."));
    delAll.hidden = !r.count; delAll.textContent = `Delete all ${fmtInt(r.count)} recordings`;
    delAll.onclick = busy(async () => {
      if (!await confirmBox("Delete every recording?", "This cannot be undone.", "Delete all", true, { impact: [r.message, "Recording stays on: new calls are still recorded"], phrase: "DELETE ALL" })) return;
      const x = await run(() => api("POST", "recordings/purge", { all: true, apply: true, confirm: "DELETE ALL" })); toast(x.message); again();
    });
  });
  const listBox = h("div"), ovBox = h("div");
  const runway = g.runway_days == null ? "—" : g.runway_days === 0 ? "now" : `~${fmtInt(g.runway_days)} days`;
  root.replaceChildren(
    sysTiles([
      { label: "Recordings", value: fmtInt(info.count), sub: "WAV files on disk" }, { label: "Total size", value: sysBytes(info.total_bytes) },
      { label: "Oldest", value: info.oldest ? fmtDate(info.oldest) : "—", caption: info.oldest ? fmtTime(info.oldest).slice(11) : "" },
      { label: "Newest", value: info.newest ? fmtDate(info.newest) : "—", caption: info.newest ? fmtTime(info.newest).slice(11) : "" },
      { label: "Disk used", value: `${d.used_pct}%`, caption: `${sysBytes(d.used_bytes)} of ${sysBytes(d.total_bytes)}`, tone },
      { label: "Disk free", value: sysBytes(d.free_bytes), caption: `${d.free_pct}% free`, tone },
    ]),
    h("div", { class: "cols-2 sys-cols" },
      sysCard("Retention policy", `Recordings are kept ${retLabel(info.keep_days)}. Older ones are deleted every few minutes.`, h("div", {},
        h("div", { class: "kchips sys-wrap", role: "group", "aria-label": "Retention" }, [7, 30, 90, 365, 0].map((n) => h("button", { type: "button", class: "kchip", "aria-pressed": String(Number(info.keep_days) === n), disabled: !edit, onclick: busy(() => ret(n)) }, n === 0 ? "Forever" : `${n} days`))),
        h("div", { class: "toolbar sys-gap" }, h("span", { class: "muted small" }, "Or set an exact number of days"), custom, h("button", { class: "btn xs", type: "button", disabled: !edit, onclick: busy(async () => {
          const n = Number(custom.value);
          if (custom.value === "" || !Number.isInteger(n) || n < 0 || n > 3650) return toast("Enter a whole number of days between 0 and 3650. 0 keeps recordings forever.", true);
          await ret(n);
        }) }, "Set retention")),
        h("small", { class: "muted" }, "0 – 3650. 0 keeps everything forever."),
        h("div", { class: "toolbar sys-gap" }, h("span", { class: "muted small" }, "Voicemail messages of IVRs, in days"), vmDays, h("button", { class: "btn xs", type: "button", disabled: !edit, onclick: busy(async () => {
          const n = Number(vmDays.value);
          if (vmDays.value === "" || !Number.isInteger(n) || n < 0 || n > 3650) return toast("Enter a whole number of days between 0 and 3650. 0 keeps messages forever.", true);
          await run(() => api("PUT", "system/settings/recordings", { voicemail_keep_days: String(n) }), `Voicemail messages are kept ${retLabel(n)}.`); again();
        }) }, "Save")))),
      sysCard("Disk thresholds", "When the disk holding the recordings is this full, a System Event is written (critical ones also go to Telegram).", h("div", {},
        h("div", { class: "toolbar" }, h("span", { class: "muted small" }, "Warning at"), warnPct, h("span", { class: "muted small" }, "%"), h("span", { class: "muted small" }, "Critical at"), critPct, h("span", { class: "muted small" }, "%"),
          h("button", { class: "btn xs", type: "button", disabled: !edit, onclick: busy(async () => {
            await run(() => api("PUT", "system/settings/recordings", { recording_disk_warn_pct: warnPct.value, recording_disk_crit_pct: critPct.value }), "Thresholds saved."); again();
          }) }, "Save")),
        h("div", { class: "kv sys-kv" }, h("div", {}, h("span", {}, "Current status"), sysBadge(tone === "crit" ? "err" : tone || "ok", d.status === "unknown" ? "Unknown" : sysStatusText(d.status))),
          h("div", {}, h("span", {}, "Used"), h("span", { class: "mono" }, `${d.used_pct}%`))))),
      sysCard("Estimated growth", `Based on the ${g.basis || "last 7 days"}.`, h("div", { class: "kv sys-kv" },
        h("div", {}, h("span", {}, "Per day"), h("span", { class: "mono" }, "~" + sysBytes(g.per_day_bytes))),
        h("div", {}, h("span", {}, "Over 30 days"), h("span", { class: "mono" }, "~" + sysBytes(g.month_bytes))),
        h("div", {}, h("span", {}, "Runway to critical"), h("span", { class: "mono" }, runway)))),
      sysCard("Delete recordings by date", "Preview first; you confirm before anything is deleted.", h("div", {},
        h("div", { class: "form" }, sysField("From (optional)", from, "Empty: from the first recording."), sysField("To", to, "Recordings made before this time.")),
        h("div", { class: "toolbar" }, h("button", { class: "btn", type: "button", disabled: !edit, onclick: previewRange }, "Preview"), delRange), rangeOut))),
    sysCard("Delete all recordings", "Removes every recording and its sound file. Use it before handing the server over, for example.", h("div", {},
      h("div", { class: "toolbar" }, h("button", { class: "btn t-crit", type: "button", disabled: !edit, onclick: previewAll }, "Preview delete all"), delAll), allOut), null, "sys-danger"),
    listBox, ovBox,
    h("p", { class: "muted small sys-foot" }, "Recording directory: ", h("span", { class: "mono" }, info.dir)));
  await listPage(listBox, {
    path: "recordings", searchHint: "Number, customer or call ID", headActions: false, noExport: false,
    columns: [
      { key: "time", label: "Time", render: (r) => sysTime(r.created_at) },
      { key: "customer", label: "Customer", render: (r) => h("div", {}, r.customer || "—", r.sip ? h("small", { class: "muted sys-block" }, r.sip) : null) },
      { key: "from", label: "From", render: (r) => h("span", { class: "mono" }, noPlus(r.src)) },
      { key: "to", label: "To", render: (r) => h("span", { class: "mono" }, noPlus(r.dst)) },
      { key: "length", label: "Length", num: true, render: (r) => (r.checked ? fmtDur(r.billsec) : h("span", { class: "muted" }, "in call")) },
      { key: "size", label: "Size", num: true, render: (r) => (r.bytes ? sysBytes(r.bytes) : "—") },
    ],
    actions: (r, load) => [
      { label: "Play", icon: "l-call", run: (row, e) => sysPlay(e.currentTarget, row) },
      { label: "Download", icon: "l-download", run: () => { const a = h("a", { href: `/api/recordings/${r.id}/audio?download=1`, download: "" }); document.body.append(a); a.click(); a.remove(); } },
      edit ? { label: "Delete", icon: "l-trash", tone: "crit", run: busy(async () => {
        if (!await confirmBox("Delete this recording?", "This cannot be undone.", "Delete", true, { impact: [`${noPlus(r.src)} → ${noPlus(r.dst)} at ${sysTime(r.created_at)}`, "The sound file is removed from the disk"] })) return;
        await run(() => api("DELETE", "recordings/" + r.id), "Deleted."); load();
      }) } : null,
    ].filter(Boolean),
    emptyTitle: "No recordings yet", emptyText: info.enabled ? "Answered calls appear here a minute or two after they end." : "Switch recording on (top right) or for a customer below.",
  });
  await sysOverrides(ovBox, edit);
}
function sysPlay(btn, r) {
  const cell = btn.closest("td");
  const old = cell.querySelector("audio");
  if (old) { old.remove(); return; }
  const a = h("audio", { controls: true, preload: "none", src: `/api/recordings/${r.id}/audio`, class: "sys-audio" });
  cell.append(a); a.play().catch(() => {});
}
async function sysOverrides(el, edit) {
  const rows = await GET("recording-overrides");
  const lk = await lookups().catch(() => ({ customers: [] }));
  const pick = h("select", { "aria-label": "Customer" }, h("option", { value: "" }, "Pick a customer"), (lk.customers || []).map((c) => h("option", { value: c.id }, c.name)));
  const mode = h("select", { "aria-label": "Recording for this customer" }, h("option", { value: "on" }, "Always record"), h("option", { value: "off" }, "Never record"));
  const set = async (id, m) => { await run(() => api("PUT", "recording-overrides/" + id, { mode: m }), "Saved."); sysOverrides(el, edit); };
  el.replaceChildren(sysTableCard("Per customer", "A customer set here ignores the switch at the top: always or never recorded.", [
    { key: "customer", label: "Customer", render: (r) => r.customer },
    { key: "mode", label: "Recording", render: (r) => (r.mode === "on" ? sysBadge("ok", "Always") : sysBadge("", "Never")) },
  ], rows, {
    toolbar: edit ? { inline: true, filters: [picker(pick, { label: "Customer", placeholder: "Pick a customer" }), mode], right: h("button", { class: "btn xs", type: "button", onclick: busy(() => (pick.value ? set(pick.value, mode.value) : toast("Pick a customer.", true))) }, "Set") } : null,
    actions: edit ? (r) => [{ label: "Follow the switch", icon: "l-refresh", run: busy(() => set(r.customer_id, "default")) }] : null,
    emptyTitle: "No customer overrides.", emptyText: "Every customer follows the switch at the top.",
  }));
}

// ------------------------------------------------------------------ System Events
async function pageSystemEvents(root) {
  const edit = sysEdit();
  sysHead({ sub: "What the switch noticed and changed: settings, tickets, mail failures, disk warnings, recording clean-up. Kept 90 days.",
    badges: [sysBadge("info", "Read-only"), sysBadge("nodot", "Last 30 days")] });
  await listPage(root, {
    path: "system/events", screen: "system", columnsKey: "sys-events", searchHint: "Search events", facetsLabel: "Severity",
    facets: [{ label: "Critical", params: { severity: "critical" } }, { label: "Warning", params: { severity: "warning" } }, { label: "Info", params: { severity: "info" } }],
    extraButtons: edit ? (load) => h("button", { class: "btn", type: "button", title: "Run recording retention, the signup bonus, ticket auto-close and the promo mail queue now",
      onclick: busy(async () => { await run(() => api("POST", "system/housekeeping"), "Housekeeping done."); load(); }) }, icon("l-refresh"), "Run housekeeping now") : null,
    kpis: (res) => [
      { label: "Events", value: fmtInt(res.total), sub: "most recent", caption: "in this view" },
      { label: "Critical", value: fmtInt(res.last_day.critical), sub: "needs action", caption: "last 24 h", tone: res.last_day.critical ? "crit" : "" },
      { label: "Warning", value: fmtInt(res.last_day.warning), sub: "review", caption: "last 24 h", tone: res.last_day.warning ? "warn" : "" },
      { label: "Info", value: fmtInt(res.last_day.info), sub: "informational", caption: "last 24 h" },
    ],
    columns: [
      { key: "time", label: "Time", render: (e) => sysTime(e.created_at) },
      { key: "severity", label: "Severity", render: (e) => sysBadge(e.severity === "critical" ? "err" : e.severity === "warning" ? "warn" : "info", e.severity) },
      { key: "scope", label: "Scope", render: (e) => h("span", { class: "muted" }, e.scope) },
      { key: "message", label: "Message", cls: "wrap", render: (e) => e.message },
    ],
    emptyTitle: "No events", emptyText: "Nothing happened in this period.",
  });
}

// ------------------------------------------------------------------ Access control
const SYS_SCREEN_NAMES = { dashboard: "Dashboard and health", live: "Live calls", dialer: "Web dialer", customers: "Customers and app users", sip: "SIP users", carriers: "Trunks and providers", routes: "Trunk groups", plans: "Rates and imports", billing: "Billing and payments", cdrs: "Call records", reports: "Reports", numbers: "Numbers", ai: "AI and campaigns", messaging: "SMS and eSIM", security: "Security", stir: "STIR/SHAKEN", support: "Support tickets", system: "System pages", settings: "Settings, alarms, backups", staff: "Staff and access" };
async function pageAccessControl(root) {
  const edit = can("staff", "edit");
  const [acc, admins] = await Promise.all([GET("system/access"), GET("admins")]);
  const again = () => pageAccessControl(root);
  sysHead({ sub: "Administrators and the roles that decide what each one can do. Built-in roles cannot change; add a role for anything in between.",
    right: edit ? [h("button", { class: "btn", type: "button", onclick: () => sysRoleEdit(null, acc.screens, again) }, icon("plus"), "Add role"),
      h("button", { class: "btn primary", type: "button", onclick: () => sysAdminEdit(null, acc, again) }, icon("plus"), "Add administrator")] : [] });
  const lvl = (v) => (v === "edit" ? sysBadge("ok", "Change") : v === "view" ? sysBadge("info", "See") : h("span", { class: "faint" }, "—"));
  const cols = [
    ...["admin", "manager", "support"].map((k) => ({ id: "b-" + k, name: k[0].toUpperCase() + k.slice(1), perms: acc.builtin[k], admins: acc.builtin_admins[k] || 0, builtin: true,
      description: { admin: "Full access to every module.", manager: "Runs the business: customers, rates, routes and money.", support: "Answers customers: tickets, call records, SIP users." }[k] })),
    ...acc.roles.map((r) => ({ id: r.id, name: r.name, perms: r.permissions, admins: r.admins, row: r, description: r.description })),
  ];
  const me = state.me && state.me.username;
  const roleName = (a) => (a.role_name || a.role || "").replace(/^\w/, (x) => x.toUpperCase());
  const matrix = h("div", { class: "sys-matrix table-wrap" }, h("table", { class: "dtbl" },
    h("thead", {}, h("tr", {}, h("th", {}, "Module"), cols.map((c) => h("th", { class: "c" }, c.name)))),
    h("tbody", {}, acc.screens.map((sc) => h("tr", {}, h("td", {}, SYS_SCREEN_NAMES[sc] || sc), cols.map((c) => h("td", { class: "c" }, lvl(sc === "staff" && !c.builtin ? "none" : c.perms[sc]))))))));
  root.replaceChildren(
    sysTableCard("Administrators", `${fmtInt(admins.length)} in all. Each one gets exactly their role's permissions.`, [
      { key: "name", label: "Name", render: (a) => h("span", {}, a.username, a.username === me ? sysBadge("nodot", "you") : null) },
      { key: "email", label: "Email", render: (a) => a.email || "—" },
      { key: "role", label: "Role", render: (a) => (a.role === "admin" && !a.role_name ? sysBadge("ok", "Full access") : sysBadge("info", roleName(a))) },
      { key: "status", label: "Status", render: (a) => statusBadge(a.status === "active" ? "active" : "suspended", a.status === "active" ? "Active" : "Disabled") },
      { key: "created", label: "Created", render: (a) => (a.created_at ? fmtDate(a.created_at) : "—") },
      { key: "last", label: "Last sign-in", render: (a) => (a.last_login_at ? sysTime(a.last_login_at) : "never") },
    ], admins, {
      columnsKey: "sys-admins",
      actions: edit ? (a) => [
        { label: "Edit", icon: "l-edit", run: () => sysAdminEdit(a, acc, again) },
        a.username !== me ? { label: a.status === "active" ? "Disable" : "Enable", icon: "l-power", tone: a.status === "active" ? "crit" : "ok", run: busy(async () => {
          const off = a.status === "active";
          if (off && !await confirmBox(`Disable ${a.username}?`, "They are signed out and cannot sign in until enabled again.", "Disable", true, { impact: ["Their sessions end at once", "Their audit history stays"] })) return;
          await run(() => api("PATCH", "admins/" + a.id, { status: off ? "disabled" : "active" }), off ? "Disabled." : "Enabled."); again();
        }) } : null,
      ].filter(Boolean) : null,
      emptyTitle: "No administrators",
    }),
    sysTableCard("Roles", "A role is a per-module permission matrix.", [
      { key: "role", label: "Role", cls: "wrap", render: (c) => h("div", {}, h("b", {}, c.name), c.builtin ? sysBadge("nodot", "built in") : null, c.description ? h("small", { class: "muted sys-block" }, c.description) : null) },
      { key: "can", label: "What it can do", cls: "wrap", render: (c) => { const ch = acc.screens.filter((x) => c.perms[x] === "edit").length, se = acc.screens.filter((x) => c.perms[x] === "view").length; return `Changes ${ch} module${ch === 1 ? "" : "s"}, sees ${se} more${c.row?.hide_prices ? " · prices hidden" : ""}`; } },
      { key: "admins", label: "Admins", num: true, render: (c) => fmtInt(c.admins) },
    ], cols, {
      plain: true,
      actions: edit ? (c) => (c.row ? [
        { label: "Edit", icon: "l-edit", run: () => sysRoleEdit(c.row, acc.screens, again) },
        { label: "Delete", icon: "l-trash", tone: "crit", disabled: c.admins > 0, title: c.admins > 0 ? "Move its administrators to another role first" : null, run: busy(async () => {
          if (!await confirmBox(`Delete the role ${c.name}?`, "This cannot be undone.", "Delete", true, { impact: ["Nobody uses it", "Its permission matrix is removed"] })) return;
          await run(() => api("DELETE", "staff-roles/" + c.row.id), "Deleted."); lookups(true); again();
        }) }] : []) : null,
    }),
    sysCard("Permission matrix", "See = read only. Change = read and change. Staff and access stays with the built-in admin role.", matrix));
}
function sysAdminEdit(row, acc, done) {
  const roles = [["admin", "Admin — full access"], ["manager", "Manager"], ["support", "Support"], ...acc.roles.map((r) => ["r" + r.id, r.name])];
  const f = form([
    { type: "heading", label: "Sign-in" },
    { name: "username", label: "Username", required: !row, readonly: !!row, help: row ? "A username cannot change." : "3 to 40 letters, digits, dots, dashes or underscores." },
    { name: "email", label: "Email", type: "email", help: "For password resets and alerts." },
    { name: "password", label: row ? "New password" : "Password", type: "password", required: !row, help: row ? "Leave empty to keep the current password. At least 10 characters." : "At least 10 characters. They can change it after signing in." },
    { type: "heading", label: "Access" },
    { name: "role", label: "Role", type: "select", options: roles, help: "Decides what they can see and change." },
    { name: "own_customers_only", label: "Only their own customers", type: "bool", help: "They see only customers they manage." },
    { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["disabled", "Disabled"]] },
  ], row ? { ...row, role: row.role_id ? "r" + row.role_id : row.role, own_customers_only: row.own_customers_only ? 1 : 0, password: "" } : { role: "support", status: "active", own_customers_only: 0 });
  const close = drawer(row ? row.username : "Add administrator", f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
    const v = f.read();
    const custom = String(v.role).startsWith("r");
    const body = { email: v.email, own_customers_only: !!v.own_customers_only, status: v.status, role: custom ? "support" : v.role, role_id: custom ? Number(v.role.slice(1)) : 0 };
    if (row) { if (v.password) body.new_password = v.password; await run(() => api("PATCH", "admins/" + row.id, body), "Saved."); }
    else { body.username = v.username; body.password = v.password; await run(() => api("POST", "admins", body), "Administrator added."); }
    close(); lookups(true); done();
  }) }, row ? "Save" : "Add administrator")], { sub: row ? "Changes apply at their next request." : "They sign in to this panel with the username and password." });
}
function sysRoleEdit(row, screens, done) {
  const p = row ? { ...row.permissions } : {};
  const name = h("input", { type: "text", value: row?.name || "", "aria-label": "Role name" });
  const desc = h("input", { type: "text", value: row?.description || "", "aria-label": "Description", maxlength: 160 });
  const hide = h("input", { type: "checkbox", checked: !!row?.hide_prices });
  const grid = h("table", { class: "perm dtbl" }, h("thead", {}, h("tr", {}, h("th", {}, "Module"), ["none", "view", "edit"].map((l) => h("th", { class: "c" }, { none: "No access", view: "See", edit: "Change" }[l])))),
    h("tbody", {}, screens.filter((sc) => sc !== "staff").map((sc) => h("tr", {}, h("td", {}, SYS_SCREEN_NAMES[sc] || sc),
      ["none", "view", "edit"].map((l) => h("td", { class: "c" }, h("input", { type: "radio", name: "sp-" + sc, value: l, checked: (p[sc] || "none") === l, "aria-label": `${SYS_SCREEN_NAMES[sc] || sc}: ${l}` })))))));
  const close = drawer(row ? row.name : "New role", h("div", {},
    h("div", { class: "fsec" }, h("span", {}, "Role"), h("i")),
    h("div", { class: "form" }, sysField("Name", name, "Shown in the role picker."), sysField("Description", desc, "Optional. What the role is for, in one line.")),
    h("div", { class: "fsec" }, h("span", {}, "Permissions"), h("i")), grid,
    h("div", { class: "fsec" }, h("span", {}, "Money"), h("i")),
    h("label", { class: "check" }, hide, " Hide prices, carriers and profit"),
    h("p", { class: "muted small" }, "On: this role never sees buy prices, carriers or profit anywhere. Staff and access stays with the built-in admin role.")), [
    h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      if (!name.value.trim()) return toast("A role name is required.", true);
      const perms = {};
      grid.querySelectorAll("input:checked").forEach((i) => { perms[i.name.slice(3)] = i.value; });
      const v = { name: name.value.trim(), permissions: JSON.stringify(perms), hide_prices: hide.checked };
      const out = row ? await run(() => api("PATCH", "staff-roles/" + row.id, v)) : await run(() => api("POST", "staff-roles", v));
      const rid = row ? row.id : out.id;
      if (rid && (desc.value.trim() !== (row?.description || ""))) await run(() => api("PUT", "system/access/roles/" + rid, { description: desc.value }));
      toast(row ? "Saved." : "Role added.");
      close(); lookups(true); done();
    }) }, row ? "Save" : "Add role")], { sub: "Pick what this role may see and change in each module." });
}
