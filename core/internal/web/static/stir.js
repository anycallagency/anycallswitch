/* STIR/SHAKEN, Servers & IPs, Security Center, Abuse Reports and Deletion requests (staff panel).
   Plain JavaScript on the core.js / app.js kit; every server value goes in through h() as text. */
"use strict";

// ------------------------------------------------------------------ small shared pieces
const stirMono = (t) => h("span", { class: "mono" }, noPlus(t) || "—");
const stirShort = (fp) => (fp ? fp.slice(0, 8) + "…" + fp.slice(-8) : "—");
const stirAttest = (a) => a ? h("span", { class: "st-att st-att-" + a }, a) : h("span", { class: "muted" }, "—");
const stirMuted = (t) => h("span", { class: "muted" }, t);
function stirCopyBtn(text, label = "Copy") {
  return h("button", { class: "btn xs", type: "button", onclick: async () => { try { await navigator.clipboard.writeText(text); toast("Copied."); } catch { toast("Copy failed; select the text instead.", true); } } }, icon("l-copy"), label);
}
function stirPre(text, cls = "") { return h("pre", { class: "st-pre " + cls }, text); }
// the page title row: title, badges beside it, the muted description and the buttons on the right
function stirHead(title, sub, badges, right) {
  const hd = state.head;
  if (!hd || hd.hidden) return;
  hd.setTitle?.(title); hd.setSub?.(sub || null);
  hd.setBadges?.(...[badges || []].flat().filter(Boolean));
  hd.setRight?.(...[right || []].flat().filter(Boolean));
}
// a titled card; flat = no padding (tables)
function stirCard(title, body, o = {}) {
  return h("div", { class: "card" + (o.cls ? " " + o.cls : "") }, cardHead(title, o.right || null, o.sub || null), o.flat ? body : h("div", { class: "card-body" }, body));
}
// dense key–value rows: label, value, optional pill on the right
function stirRows(rows) {
  return h("div", { class: "st-rows" }, rows.filter(Boolean).map(([k, v, pill]) => h("div", { class: "st-row" },
    h("span", { class: "st-rk" }, k), h("span", { class: "st-rv" }, v instanceof Node ? v : (v === "" || v == null ? "—" : String(v))), pill || h("span"))));
}
const stirPill = (ok, yes = "Enforced", no = "Off", tone) => h("span", { class: "badge " + (tone || (ok ? "ok" : "")) }, ok ? yes : no);
// a ✓/✕ chain with mono detail on the right
function stirChain(items) {
  return h("ul", { class: "st-chain" }, items.map((c) => h("li", { class: c.ok ? "ok" : c.info ? "info" : "bad" },
    h("i", { "aria-hidden": "true" }, c.ok ? "✓" : c.info ? "i" : "✕"),
    h("div", {}, h("b", {}, c.name), c.note ? h("small", {}, c.note) : null),
    h("span", { class: "mono st-cd" }, c.detail || (c.ok ? "OK" : "MISSING")))));
}
const stirStateTone = (st) => ({ LIVE: "ok", EXPIRED: "err", MISSING: "err", INCOMPLETE: "warn", OFF: "" }[st] ?? (st.startsWith("ON ") ? "ok" : "warn"));
const stirDays = (d, expired) => expired ? h("b", { class: "bad" }, "EXPIRED") : h("span", { class: "mono " + (d < 14 ? "bad" : d < 30 ? "st-warn" : "") }, String(d));
const stirTiles = (...t) => h("div", { class: "kgrid kstrip" }, t.filter(Boolean));
const stirToCSV = (columns, rows) => {
  const cols = columns.filter((c) => c && c.label);
  const text = (c, r) => { const v = c.render ? c.render(r) : r[c.key]; return v instanceof Node ? v.textContent : (v ?? ""); };
  return [cols.map((c) => csvCell(c.label)).join(","), ...rows.map((r) => cols.map((c) => csvCell(text(c, r))).join(","))].join("\n");
};
// a file picker that fills a textarea (certificates and keys are text)
function stirFilePick(target, accept) {
  const inp = h("input", { type: "file", accept, onchange: async () => { if (inp.files[0]) { target.value = await inp.files[0].text(); target.dispatchEvent(new Event("input")); } } });
  return h("label", { class: "field wide" }, h("span", {}, "Or choose a file"), inp);
}

// a list that should open on a facet other than "All": put f=<index> in the hash before listPage reads it
function stirDefaultFacet(idx) {
  const [path, qs] = location.hash.split("?");
  const p = new URLSearchParams(qs || "");
  if (p.has("f") || p.has("id")) return;
  p.set("f", String(idx));
  history.replaceState(null, "", `${path}?${p}`);
}

// ------------------------------------------------------------------ STIR/SHAKEN overview
async function pageStirOverview(root) {
  const editable = can("stir", "edit");
  const d = await GET("stir/overview");
  const cert = d.cert, key = d.key;
  const reload = () => pageStirOverview(root);
  stirHead("STIR/SHAKEN", "Signing and verification as this switch is actually configured. What signs a call is the trunk, the certificate and the number table together.",
    cert ? (cert.expired ? statusBadge("bad", "Certificate expired") : statusBadge("ok", "Certificate valid")) : statusBadge("warn", "No certificate"),
    [h("a", { class: "btn", href: "#/stir-identity" }, "Run an identity test"), h("button", { class: "btn", type: "button", onclick: reload }, icon("l-refresh"), "Refresh")]);

  const ast = d.asterisk || {}, ib = d.inbound || {};
  const counted = ib.pass_24h != null; // null: too many calls to count now
  const vPass = d.verify_24h.pass + (ib.pass_24h || 0), vFail = d.verify_24h.fail + (ib.fail_24h || 0);
  const tiles = stirTiles(
    ktile("TN rows", fmtInt(d.tn_count), { sub: "realtime", caption: `${fmtInt(d.tn_a)} at A · ${fmtInt(d.tn_overrides)} pinned` }),
    ktile("Trunks signing", fmtInt(d.trunks_signing), { sub: `of ${d.trunks.length}`, tone: d.trunks_signing ? "ok" : "" }),
    ktile("Asterisk", !ast.configured ? "not set" : ast.connected ? "running" : "down", { tone: ast.connected ? "ok" : "crit", caption: ast.connected ? "manager connected" : "manager not connected" }),
    ktile("PJSIP endpoints", fmtInt(ast.endpoints), { caption: "SIP accounts and trunks" }),
    ktile("Signed (24h)", fmtInt(d.signed_24h), { sub: d.unsigned_24h ? `${fmtInt(d.unsigned_24h)} not signed` : "none refused", caption: `A ${d.by_attest.A} · B ${d.by_attest.B} · C ${d.by_attest.C}` }),
    ktile("Verifications (24h)", counted ? fmtInt(vPass) : "—", { sub: counted ? `pass · ${fmtInt(vFail)} fail` : "too many to count now", tone: counted && vFail ? "warn" : "", caption: `${fmtInt(ib.tool_24h || 0)} by hand` }));

  const outNote = {
    LIVE: "Every outbound call on a signing trunk gets a signed Identity header.",
    "READY — NOT SIGNING": "The key and certificate pair, but no call is signed: switch signing on and pick the trunks below.",
    EXPIRED: "An expired certificate cannot sign. Replace it before relying on attestation.",
    INCOMPLETE: "Part of the signing path is missing. The chain below says what.",
    MISSING: "Nothing is set up yet. Start with a key on Private Keys, then a certificate.",
  }[d.state] || "";
  const path = (title, st, note, chain, foot) => h("div", { class: "card st-path" },
    h("div", { class: "card-head" }, h("h2", {}, title), h("span", { class: "spacer" }), h("span", { class: "badge st-state " + stirStateTone(st) }, st)),
    h("div", { class: "card-body" }, h("p", { class: "muted st-note" }, note), chain, foot ? h("p", { class: "mono st-foot" }, foot) : null));
  const outbound = path("Outbound signing", d.state, outNote, stirChain(d.checks.map((c) => ({ ...c, detail: c.ok ? "OK" : "NO" }))),
    `unknown numbers sign at ${d.unknown_attest} · ${d.us_only ? "US and Canada calls only" : "all destinations"}`);
  const on = Number(ib.plans_on) || 0, plansN = (n) => `${fmtInt(n)} ${n === 1 ? "plan" : "plans"}`;
  const inbound = path("Inbound verification", on ? `ON for ${plansN(on)}` : "OFF",
    on ? "Calls to numbers of customers on these plans are checked against their Identity header before the phone rings." : "Incoming calls are not checked. Switch it on for a plan: Rates → Plans, tab STIR/SHAKEN.",
    stirChain([
      { name: "Plans that check incoming calls", ok: on > 0, info: !on, note: ib.plans_refusing ? `${plansN(Number(ib.plans_refusing))} ${Number(ib.plans_refusing) === 1 ? "refuses" : "refuse"} calls whose check fails.` : on ? "Results are only recorded; no call is refused." : "No plan checks incoming calls.", detail: on ? fmtInt(on) : "OFF" },
      { name: "Trusted authorities", ok: Number(ib.trusted_cas) > 0, info: !on, note: Number(ib.trusted_cas) ? "Signers are believed when one of these issued their certificate." : "None set, so no call can pass the check. Add them on Identity Verification.", detail: Number(ib.trusted_cas) ? fmtInt(ib.trusted_cas) : "NONE" },
      { name: "Results in 24 hours", ok: on > 0 && counted && !Number(ib.fail_24h), info: !on || !counted || Number(ib.fail_24h) > 0, note: !counted ? "Too many calls to count now." : `${fmtInt(ib.pass_24h || 0)} passed, ${fmtInt(ib.fail_24h || 0)} failed, ${fmtInt(ib.unchecked_24h || 0)} not judged, ${fmtInt(ib.none_24h || 0)} without a signature.`, detail: counted ? `${fmtInt(ib.refused_24h || 0)} refused` : "—" }]),
    "every result is kept on Identity Verification");

  const certCard = stirCard("Certificate", cert ? stirRows([
    ["Status", cert.state, statusBadge(cert.state === "VALID" ? "ok" : cert.state === "EXPIRING_SOON" ? "warn" : "bad", cert.state.replace("_", " "))],
    ["Subject", cert.subject || cert.common_name], ["Issuer", cert.issuer], ["SPC", cert.spc || "none", stirPill(!!cert.spc, "Present", "Missing", cert.spc ? "ok" : "warn")],
    ["TNAuthList", cert.tn_auth_list ? "present" : "absent", stirPill(cert.tn_auth_list, "Present", "Lab only", cert.tn_auth_list ? "ok" : "warn")],
    ["Not after", fmtTime(cert.not_after)], ["Days remaining", stirDays(cert.days_left, cert.expired)],
    ["Key match", cert.key_match.toUpperCase(), stirPill(cert.key_match === "match", "Pairs", "Does not pair", cert.key_match === "match" ? "ok" : "err")],
    ["Certificate URL", stirMono(cert.x5u_url)],
  ]) : stateEmpty("No certificate installed", "Add the certificate your STI-CA issued on Certificates.", h("a", { class: "btn", href: "#/stir-certs" }, "Certificates")),
  { right: h("a", { class: "btn xs", href: "#/stir-certs" }, "Certificates"), sub: "what verifiers download" });
  const keyCard = stirCard("Signing key", key ? stirRows([
    ["Key", key.name, statusBadge("ok", "Live")], ["Algorithm", key.alg], ["Fingerprint", stirMono(stirShort(key.spki_fp))],
    ["Source", key.source], ["Added", fmtTime(key.created_at)], ["Key material", "withheld", statusBadge("bad", "Never shown")],
  ]) : stateEmpty("No signing key", "Generate one on Private Keys.", h("a", { class: "btn", href: "#/stir-keys" }, "Private Keys")),
  { right: h("a", { class: "btn xs", href: "#/stir-keys" }, "Private Keys"), sub: "stored encrypted" });
  const profCard = stirCard("Signing profile", stirRows([
    ["Sign outbound calls", d.enabled ? "on" : "off", stirPill(d.enabled)],
    ["Numbers not registered", `attestation ${d.unknown_attest}`, stirPill(true)],
    ["North American calls only", d.us_only ? "US and Canada" : "all", stirPill(d.us_only, "Enforced", "Off")],
    ["Per-number attestation", `${fmtInt(d.tn_count)} rows`, stirPill(d.tn_count > 0, "Enforced", "Empty", d.tn_count ? "ok" : "")],
    ["Certificate overrides", `${fmtInt(d.tn_overrides)} pinned`, stirPill(true, "Enforced")],
    ["Expiry alerts", d.alert_email || "not set", stirPill(!!d.alert_email, "On", "Off")],
  ]), { sub: "what the signer reads" });

  const settings = form([
    { name: "enabled", label: "Sign outbound calls", type: "bool", options: [["1", "On"], ["0", "Off"]], help: "Off stops all signing at once, whatever the trunks say." },
    { name: "unknown_attest", label: "Numbers not registered to the caller", type: "select", options: [["B", "B — Partial (customer known)"], ["C", "C — Gateway"]],
      help: "Numbers on Signing TNs that belong to the calling customer sign at their own level (usually A)." },
    { name: "us_only", label: "Sign only North American calls", type: "bool", help: "STIR/SHAKEN is a US and Canada framework; other carriers ignore the header." },
    { name: "alert_email", label: "Expiry alerts to", type: "email", placeholder: "noc@example.com", help: "Warnings at 30, 14, 7, 3 and 1 days before the certificate expires." },
  ], { enabled: d.enabled ? "1" : "0", unknown_attest: d.unknown_attest, us_only: d.us_only ? "1" : "0", alert_email: d.alert_email });
  const saveSettings = editable ? h("div", { class: "toolbar end" }, h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
    await run(() => api("PUT", "stir/settings", settings.read()), "Signing settings saved."); reload();
  }) }, "Save")) : null;
  if (!editable) Object.values(settings.inputs).forEach((i) => { i.disabled = true; });

  const trunks = table([
    { label: "Trunk", key: "name", plain: true },
    { label: "Host", key: "host", render: (t) => stirMono(t.host) },
    { label: "Status", key: "status", render: (t) => statusBadge(t.status) },
    { label: "Identity header", key: "sign", render: (t) => editable
      ? h("label", { class: "st-switch" }, h("input", { type: "checkbox", checked: t.sign, "aria-label": `Sign calls on ${t.name}`, onchange: busy(async (e) => {
        const on = e.target.checked;
        try { await run(() => api("PUT", `stir/trunks/${t.id}`, { sign: on }), on ? `${t.name} now signs.` : `${t.name} no longer signs.`); } catch { e.target.checked = !on; }
      }) }), h("span", {}, t.sign ? "Signs" : "Off"))
      : (t.sign ? statusBadge("ok", "Signs") : stirMuted("Off")) },
  ], d.trunks, { emptyTitle: "No trunks yet.", emptyText: "Add a trunk under Routes → Trunks first." });

  const recent = table([
    { label: "Time", key: "at", render: (r) => fmtTime(r.at) },
    { label: "From", key: "orig", render: (r) => stirMono(r.orig) },
    { label: "To", key: "dest", render: (r) => stirMono(r.dest) },
    { label: "Attest", key: "attest", render: (r) => stirAttest(r.attest) },
    { label: "Trunk", key: "trunk" },
    { label: "Customer", key: "customer" },
    { label: "Result", key: "signed", render: (r) => r.signed ? statusBadge("ok", "Signed") : h("span", { class: "st-warn" }, r.note) },
  ], d.recent, { card: true, emptyTitle: "No signed calls yet.", emptyText: "Calls appear here once a signing trunk carries traffic." });

  root.replaceChildren(h("div", { class: "grid" }, tiles,
    h("div", { class: "st-two even" }, outbound, inbound),
    h("div", { class: "st-three" }, certCard, keyCard, profCard),
    h("div", { class: "st-two" }, stirCard("Outbound signing settings", h("div", {}, settings.el, saveSettings), { sub: "applies within 30 seconds" }),
      stirCard("Trunks", trunks, { flat: true, sub: "which trunks add an Identity header" })),
    h("div", {}, h("h2", { class: "st-sect" }, "Recent signing"), recent)));
}

// ------------------------------------------------------------------ certificates
async function pageStirCerts(root) {
  const editable = can("stir", "edit");
  const d = await GET("stir/certs");
  const rows = d.rows || [];
  const active = rows.find((c) => c.status === "active" && c.role === "signing");
  const staged = rows.filter((c) => c.role === "signing" && c.status === "staged");
  const installed = rows.filter((c) => !(c.role === "signing" && c.status === "staged"));
  const expired = rows.filter((c) => c.role === "signing" && c.expired && c.status !== "retired").length;
  const reload = () => pageStirCerts(root);

  const addCert = () => {
    const f = form([
      { type: "heading", label: "Certificate" },
      { name: "pem", label: "Certificate (PEM)", type: "textarea", required: true, placeholder: "-----BEGIN CERTIFICATE-----", help: "Leaf first; any CA certificates after it are kept as the chain." },
      { type: "heading", label: "Where it is announced" },
      { name: "name", label: "Name", placeholder: "Signing certificate 2027", help: "Shown in this panel only." },
      { name: "x5u_url", label: "Certificate URL (x5u)", placeholder: "https://cert.example.com/sp.pem", help: "Where verifiers download it. Leave empty to publish it from this switch." },
      { name: "activate", label: "After saving", type: "bool", options: [["0", "Stage it for review"], ["1", "Activate it now, if it pairs with the live key"]] },
    ], { activate: "0" });
    f.inputs.pem.closest(".field").after(stirFilePick(f.inputs.pem, ".pem,.crt,.cer,application/x-pem-file"));
    const close = drawer("Add certificate", f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      await run(() => api("POST", "stir/certs", f.read()), "Certificate saved."); close(); reload();
    }) }, "Save")], { sub: "Refused when malformed or the wrong key type. A certificate without a TNAuthList is accepted with a warning (lab certificates lack it)." });
  };
  const testCert = () => {
    const f = form([
      { type: "heading", label: "Test certificate" },
      { name: "common_name", label: "Common name", placeholder: "SHAKEN TEST", help: "Shown as the certificate's name in this panel." },
      { name: "days", label: "Valid for (days)", type: "number", default: 90, help: "1 to 365." },
      { type: "heading", label: "Where it is announced" },
      { name: "x5u_url", label: "Certificate URL (x5u)", help: "Leave empty to publish it from this switch." },
    ]);
    const close = drawer("Test certificate", h("div", {}, h("div", { class: "note" }, "For a lab only. It is issued by a throw-away CA for the live key, so real carriers will not trust it. Production certificates come from an approved STI-CA."), f.el),
      [h("button", { class: "btn primary", type: "button", onclick: busy(async () => { await run(() => api("POST", "stir/certs/test", f.read()), "Test certificate made."); close(); reload(); }) }, "Create")],
      { sub: "Made for the live key; the first one becomes active." });
  };
  const changeURL = (c) => {
    const f = form([{ type: "heading", label: "Where it is announced" }, { name: "x5u_url", label: "Certificate URL (x5u)", required: true, help: "Must serve this same certificate over public HTTPS." }], c);
    const close = drawer("Change URL", f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => { await run(() => api("PUT", `stir/certs/${c.id}`, f.read()), "Certificate URL updated."); close(); reload(); }) }, "Save")],
      { sub: "Verifiers fetch the certificate from this address for every call. Signing picks the change up within 30 seconds." });
  };
  const details = (c) => drawer(c.name, h("div", { class: "grid" }, stirRows([
    ["Role", c.role === "ca" ? "CA certificate" : "Signing certificate"], ["Status", c.state, statusBadge(c.state === "VALID" ? "ok" : c.state === "EXPIRING_SOON" ? "warn" : "bad", c.state.replace("_", " "))],
    ["Subject", c.subject], ["Common name", c.common_name], ["Issuer", c.issuer], ["SPC", c.spc || "none"], ["Serial", stirMono(c.serial)],
    ["Not before", fmtTime(c.not_before)], ["Not after", fmtTime(c.not_after)], ["Days remaining", stirDays(c.days_left, c.expired)],
    ["Algorithm", c.algorithm], ["Key usage", c.key_usage || "—"], ["CA", c.is_ca ? "yes" : "no"], ["TNAuthList", c.tn_auth_list ? "present" : "absent"],
    ["CRL distribution", (c.crl || []).join(", ") || "none"], ["SHA-256 fingerprint", stirMono(c.fingerprint)],
    ["Key match", c.role === "ca" ? "—" : c.key_match.toUpperCase()], ["Certificate URL", stirMono(c.x5u_url)], ["Numbers pinned to it", fmtInt(c.tn_overrides)],
  ]), (c.warnings || []).map((w) => h("div", { class: "note warn" }, w)), stirPre(c.pem), h("div", { class: "toolbar" }, stirCopyBtn(c.pem, "Copy PEM"),
    h("button", { class: "btn xs", type: "button", onclick: () => downloadText((c.common_name || "certificate").replace(/[^\w.-]+/g, "_") + ".pem", c.pem, "application/x-pem-file") }, icon("l-download"), "Download"))),
  [], { wide: true, status: c.status === "active" ? statusBadge("ok", "Live — announced") : null });
  const activate = async (c) => {
    if (!await confirmBox("Activate this certificate?", "New calls announce it straight away.", "Activate", false, { impact: [
      `Calls sign with "${c.common_name}" from the next call on.`, active ? `The current certificate "${active.common_name}" is retired.` : "This becomes the only announced certificate.",
      `Verifiers download it from ${c.x5u_url}.`, "Numbers pinned to the old certificate show as broken overrides."] })) return;
    await run(() => api("POST", `stir/certs/${c.id}/activate`), "Certificate activated."); reload();
  };
  const del = async (c) => {
    if (!await confirmBox("Delete this certificate?", "It is removed from this switch.", "Delete", true, { impact: [
      `"${c.name}" (${c.role === "ca" ? "CA" : "signing"}) is deleted.`, c.tn_overrides ? `${fmtInt(c.tn_overrides)} pinned numbers go back to the signing profile.` : "No number is pinned to it.",
      "The signing key is not touched."] })) return;
    await run(() => api("DELETE", `stir/certs/${c.id}`), "Certificate deleted."); reload();
  };
  const matchCell = (c) => c.role === "ca" ? stirMuted("—") : statusBadge(c.key_match === "match" ? "ok" : c.key_match === "mismatch" ? "bad" : "", c.key_match.toUpperCase());

  stirHead("Certificates", "The certificate your STI-CA issued. A new one is staged first; activate it once it pairs with the live key. The announced one is what verifiers download for every signed call.",
    expired ? statusBadge("bad", `${expired} expired — replacement required`) : statusBadge("ok", "No expired certificate"),
    editable ? [h("button", { class: "btn", type: "button", onclick: testCert }, "Test certificate"), h("button", { class: "btn primary", type: "button", onclick: addCert }, icon("plus"), "Add certificate")] : null);

  const tiles = stirTiles(
    ktile("Active certificate", active ? active.state.replace("_", " ") : "None", { tone: !active ? "crit" : active.state === "VALID" ? "ok" : active.state === "EXPIRING_SOON" ? "warn" : "crit", caption: active ? active.common_name : "nothing announced" }),
    ktile("Days remaining", active ? (active.expired ? "0" : String(active.days_left)) : "—", { tone: active && active.days_left < 30 ? "crit" : "", caption: active && active.expired ? "past not-after" : "until expiry" }),
    ktile("SPC", active ? (active.spc || "none") : "—", { caption: "service provider code" }),
    ktile("Staged", fmtInt(staged.length), { caption: "uploaded, not installed", tone: staged.length ? "brand" : "" }));

  const expiredCard = active && active.expired ? h("div", { class: "card st-alarm" }, h("div", { class: "card-body" }, h("b", {}, "CERTIFICATE EXPIRED — REPLACEMENT REQUIRED"),
    h("p", {}, `"${active.common_name}" expired ${fmtTime(active.not_after)}. Calls are not signed until a valid certificate for the live key is active.`))) : null;

  const urlCard = active ? stirCard("Announced certificate URL", stirRows([
    ["Configured", h("span", { class: "st-urlrow" }, stirMono(active.x5u_url), stirCopyBtn(active.x5u_url), editable ? h("button", { class: "btn xs", type: "button", onclick: () => changeURL(active) }, icon("l-edit"), "Change URL") : null)],
    ["What that URL serves", "not checked — this switch never fetches it", statusBadge("", "Unknown")],
    ["Also served here", h("span", { class: "mono st-url-note" }, d.public_base + active.fingerprint.slice(0, 16) + ".pem"), statusBadge("ok", "Published")],
  ]), { right: active.key_match === "match" ? statusBadge("ok", "Pairs with the signing key") : statusBadge("bad", "Does NOT pair with the signing key"), sub: "x5u in every Identity header" })
    : stirCard("Announced certificate URL", stateEmpty("No certificate installed", "Add the certificate your STI-CA issued, or make a test certificate for a lab."));

  const stagedT = table([
    { label: "Common name", key: "common_name" },
    { label: "SPC", key: "spc", render: (c) => c.spc || stirMuted("none") },
    { label: "Expires", key: "not_after", render: (c) => fmtTime(c.not_after) },
    { label: "Days", key: "days_left", render: (c) => stirDays(c.days_left, c.expired) },
    { label: "Status", key: "blockers", cls: "wrap", render: (c) => h("div", {}, statusBadge(c.activatable ? "ok" : "warn", c.activatable ? "Ready to activate" : "Blocked"),
      (c.blockers || []).map((b) => h("small", { class: "muted st-block" }, b)), (c.warnings || []).map((w) => h("small", { class: "st-warn st-block" }, w))) },
    { label: "Key match", key: "key_match", render: matchCell },
    { label: "Staged", key: "created_at", render: (c) => fmtTime(c.created_at) },
  ], staged, { card: true, onRow: details, emptyTitle: "Nothing staged", emptyText: "A certificate you add without activating it waits here.",
    actions: (c) => [{ label: "Details", icon: "l-list", run: details },
      editable ? { label: "Activate", icon: "l-power", tone: "brand", disabled: !c.activatable, title: (c.blockers || []).join(" "), run: activate } : null,
      editable ? { label: "Delete", icon: "l-trash", tone: "crit", run: del } : null] });
  const installedT = table([
    { label: "Name", key: "name" },
    { label: "Role", key: "role", render: (c) => c.role === "ca" ? "CA" : "Signing" },
    { label: "Status", key: "status", render: (c) => c.role === "ca" ? statusBadge("", "Trust chain") : c.status === "active" ? statusBadge("ok", "Live — announced") : statusBadge("", "Retired copy") },
    { label: "Common name", key: "common_name" },
    { label: "SPC", key: "spc", render: (c) => c.spc || stirMuted("—") },
    { label: "Expires", key: "not_after", render: (c) => fmtTime(c.not_after) },
    { label: "Days", key: "days_left", render: (c) => stirDays(c.days_left, c.expired) },
    { label: "Key match", key: "key_match", render: matchCell },
  ], installed, { card: true, onRow: details, emptyTitle: "No certificates installed", emptyText: "Add one to start signing.",
    actions: (c) => [{ label: "Details", icon: "l-list", run: details },
      editable && c.activatable ? { label: "Activate", icon: "l-power", tone: "brand", run: activate } : null,
      editable && c.deletable ? { label: "Delete", icon: "l-trash", tone: "crit", run: del } : null] });

  root.replaceChildren(h("div", { class: "grid" }, tiles, expiredCard, urlCard,
    h("div", {}, h("h2", { class: "st-sect" }, "Staged — awaiting review"), stagedT),
    h("div", {}, h("h2", { class: "st-sect" }, "Installed certificates"), installedT)));
}

// ------------------------------------------------------------------ private keys
async function pageStirKeys(root) {
  const editable = can("stir", "edit");
  const d = await GET("stir/keys");
  const rows = d.rows || [];
  const reload = () => pageStirKeys(root);
  const gen = () => {
    const f = form([{ type: "heading", label: "Key" }, { name: "name", label: "Name", placeholder: "Signing key 2027", help: "Shown in this panel only." },
      { type: "heading", label: "Use" },
      { name: "live", label: "Make it the live key", type: "bool", options: [["0", "No — keep the current live key"], ["1", "Yes"]], help: "The first key is always live. Switching keys needs a certificate for the new key." }]);
    const close = drawer("Generate key", f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => { await run(() => api("POST", "stir/keys/generate", f.read()), "Key generated."); close(); reload(); }) }, "Generate")],
      { sub: "A new ES256 (P-256) key is made on this server and stored encrypted. It is never shown or downloaded; send the public key to your STI-CA for a certificate." });
  };
  const upload = () => {
    const pem = h("textarea", { class: "mono st-csv", placeholder: "-----BEGIN PRIVATE KEY-----", "aria-label": "Private key (PEM)" });
    const result = h("div"), step2 = h("div", { hidden: true });
    const f = form([{ type: "heading", label: "Install" }, { name: "name", label: "Name", placeholder: "Uploaded key", help: "Shown in this panel only." },
      { name: "live", label: "Replaces the live key", type: "bool", options: [["1", "Yes — calls sign with it from now on"], ["0", "No — keep it superseded"]] }], { live: "1" });
    const mismatch = h("input", { type: "checkbox" });
    const misBox = h("label", { class: "st-tick", hidden: true }, mismatch, h("span", {}, "Install even though it does not match the announced certificate"));
    step2.append(f.el, misBox);
    const install = h("button", { class: "btn primary", type: "button", disabled: true, onclick: busy(async () => {
      const v = f.read();
      await run(() => api("POST", "stir/keys", { ...v, pem: pem.value, allow_mismatch: mismatch.checked }), "Key stored."); close(); reload();
    }) }, "Install");
    pem.addEventListener("input", () => { step2.hidden = true; install.disabled = true; result.replaceChildren(); });
    const check = h("button", { class: "btn", type: "button", onclick: busy(async () => {
      const r = await run(() => api("POST", "stir/keys/check", { pem: pem.value }));
      result.replaceChildren(h("div", { class: "note" }, h("b", {}, "Checked — nothing written. "), `${r.key_type} · ${stirShort(r.spki_fp)} `,
        statusBadge(r.match === "MATCH" ? "ok" : r.match === "MISMATCH" ? "bad" : "", r.match === "NONE" ? "No certificate to compare" : r.match),
        r.duplicate_of ? h("div", { class: "bad" }, `Already stored as "${r.duplicate_of}".`) : null));
      misBox.hidden = r.match !== "MISMATCH"; mismatch.checked = false;
      step2.hidden = false; install.disabled = !!r.duplicate_of;
    }) }, "Check");
    const close = drawer("Upload key", h("div", { class: "form" }, h("div", { class: "fsec" }, h("span", {}, "Key"), h("i")),
      h("label", { class: "field wide" }, h("span", {}, "Private key (PEM)"), pem, h("small", {}, "An unencrypted ES256 (P-256) key. Check it first: nothing is stored until Install.")),
      stirFilePick(pem, ".pem,.key"), result, step2), [check, install],
      { sub: "Encrypted at rest the moment it is installed; it can never be read back through this panel." });
  };
  const pub = (k) => drawer(k.name, h("div", { class: "grid" }, stirRows([["Algorithm", k.alg], ["Role", k.status === "live" ? "Live" : "Superseded"],
    ["Fingerprint (SPKI SHA-256)", stirMono(k.spki_fp)], ["Paired certificate", k.active_cert || "none"], ["Cert status", k.cert_status.replace("_", " ")],
    ["Source", k.source], ["Added by", k.created_by], ["Added", fmtTime(k.created_at)], ["Replaced", k.replaced_at ? fmtTime(k.replaced_at) : "—"]]),
  h("div", { class: "note" }, "Key material withheld. Only the public half is shown."), stirPre(k.public_pem), h("div", { class: "toolbar" }, stirCopyBtn(k.public_pem, "Copy public key"))), [], { wide: true });
  const makeLive = async (k) => {
    if (!await confirmBox("Make this the live key?", "Calls sign with it from the next call on.", "Make live", false, { impact: [
      `"${k.name}" signs every outbound call on a signing trunk.`, "The current live key becomes superseded (it can be made live again).",
      k.paired_certs ? "A certificate for this key is held; activate it on Certificates if it is not already." : "No certificate holds this key: signing fails until you add one."] })) return;
    await run(() => api("POST", `stir/keys/${k.id}/activate`), "Live key changed."); reload();
  };
  const shred = async (k) => {
    if (!await confirmBox("Shred this superseded key?", "The encrypted key is overwritten and deleted. This cannot be undone.", "Shred key", true, { impact: [
      `"${k.name}" (${stirShort(k.spki_fp)}) is gone for good.`, k.paired_certs ? `${k.paired_certs} certificate(s) for this key can no longer sign.` : "No certificate uses this key.",
      "The live key and signing are not touched."] })) return;
    await run(() => api("DELETE", `stir/keys/${k.id}`), "Key shredded."); reload();
  };
  const purge = async (mode) => {
    const full = mode === "full";
    const phrase = full ? "REMOVE EVERYTHING" : "REMOVE KEYS";
    if (!await confirmBox(full ? "Remove STIR fully?" : "Remove every key?", "Signing is switched off first. This cannot be undone.", full ? "Remove everything" : "Remove keys", true, { phrase, impact: [
      `${rows.length} key(s) are overwritten and deleted.`, full ? "Every certificate (signing and CA) is deleted." : "Certificates stay, but none can sign without its key.",
      "Signing is switched off: outbound calls go out without an Identity header.", "Signing numbers and trunk choices are kept."] })) return;
    await run(() => api("POST", "stir/keys/purge", { mode, phrase }), full ? "STIR removed: keys and certificates deleted, signing off." : "Keys removed, signing off."); reload();
  };

  stirHead("Private Keys", "The ES256 keys outbound calls are signed with. They are stored encrypted with a server key (data directory, mode 0600); only the public half and fingerprint ever leave this server.",
    statusBadge("bad", "Key material withheld"),
    editable ? [h("button", { class: "btn danger", type: "button", disabled: !rows.length, onclick: () => purge("keys") }, "Remove keys"),
      h("button", { class: "btn danger", type: "button", onclick: () => purge("full") }, "Remove STIR fully"),
      h("button", { class: "btn", type: "button", onclick: gen }, "Generate key"),
      h("button", { class: "btn primary", type: "button", onclick: upload }, icon("l-upload"), "Upload key")] : null);

  let q = "";
  const slot = h("div");
  const columns = [
    { label: "Key", key: "name" },
    { label: "Role", key: "status", render: (k) => k.status === "live" ? h("span", {}, statusBadge("ok", "Live"), h("small", { class: "muted st-block" }, "Live — no row action")) : statusBadge("", "Superseded") },
    { label: "Replaced", key: "replaced_at", render: (k) => k.replaced_at ? fmtTime(k.replaced_at) : stirMuted("—") },
    { label: "Algorithm", key: "alg" },
    { label: "Fingerprint", key: "spki_fp", render: (k) => stirMono(stirShort(k.spki_fp)) },
    { label: "Source", key: "source" },
    { label: "Paired certificate", key: "active_cert", render: (k) => k.active_cert || (k.paired_certs ? `${k.paired_certs} staged` : stirMuted("none")) },
    { label: "Cert status", key: "cert_status", render: (k) => statusBadge({ VALID: "ok", EXPIRING_SOON: "warn", EXPIRED: "bad" }[k.cert_status] || "", k.cert_status.replace("_", " ")) },
    { label: "Added", key: "created_at", render: (k) => fmtTime(k.created_at) },
  ];
  const paint = () => {
    const shown = rows.filter((k) => !q || (k.name + " " + k.spki_fp + " " + k.source).toLowerCase().includes(q.toLowerCase()));
    slot.replaceChildren(table(columns, shown, { card: true, onRow: pub, columnsKey: "stir-keys",
      toolbar: { search: { value: q, placeholder: "Search key name or fingerprint", onInput: (v) => { q = v; paint(); const i = slot.querySelector(".tsearch input"); if (i) { i.focus(); i.setSelectionRange(i.value.length, i.value.length); } } }, onRefresh: reload,
        onExport: () => downloadText(`stir-keys-${today()}.csv`, toCSV(["name", "status", "alg", "spki_fp", "source", "active_cert", "cert_status", "created_at", "replaced_at"], rows)) },
      actions: (k) => [{ label: "Public key", icon: "l-list", run: pub },
        editable && k.status !== "live" ? { label: "Make live", icon: "l-power", tone: "brand", run: makeLive } : null,
        editable && k.status !== "live" ? { label: "Shred", icon: "l-trash", tone: "crit", run: shred } : null],
      footNote: "Export holds fingerprints and public data only — never key material.",
      emptyTitle: "No signing keys found", emptyText: "Generate a key here, then ask your STI-CA for a certificate." }));
  };
  paint();
  const old = rows.filter((k) => k.status !== "live").length;
  root.replaceChildren(h("div", { class: "grid" },
    d.mismatch ? h("div", { class: "banner st-bad" }, h("b", {}, "The live key does not match the certificate this switch announces."), " Calls would fail verification. Make the matching key live or activate a certificate for this key.") : null,
    rows.length && !old ? h("div", { class: "note" }, h("b", {}, "There are no old keys to delete. "), "A key you replace stays here as superseded until you shred it.") : null,
    slot));
}

// ------------------------------------------------------------------ identity test
async function pageStirIdentity(root) {
  stirHead("Identity Test", "Signs a PASSporT with the live key and certificate exactly as a call would, then checks it. Nothing is dialled and nothing is logged.",
    statusBadge("info", "Probe — not logged"), null);
  const f = form([
    { name: "orig", label: "Origination TN", placeholder: "12025550100", required: true, help: "The caller ID the call would carry." },
    { name: "dest", label: "Destination TN", placeholder: "13105550123", required: true },
    { name: "attest", label: "Attestation", type: "select", options: [["A", "A — Full"], ["B", "B — Partial"], ["C", "C — Gateway"]], help: "The level the PASSporT claims." },
  ], { attest: "A" });
  const out = h("div", { class: "card-body" }, stateEmpty("No test run yet", "Run a test to see the signed Identity header, its claims and every check."));
  const runBtn = h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
    runBtn.textContent = "Signing…";
    try {
      const r = await run(() => api("POST", "stir/identity-test", f.read()));
      out.replaceChildren(h("div", { class: "grid" },
        h("div", { class: "st-result " + (r.valid ? "ok" : "bad") }, h("b", {}, r.valid ? "Signed and verified" : "Signed, but it does not verify")),
        h("div", {}, h("small", { class: "muted" }, "Identity header"), stirPre("Identity: " + r.identity, "wrap"), h("div", { class: "toolbar" }, stirCopyBtn("Identity: " + r.identity, "Copy header"), stirCopyBtn(r.token, "Copy token"))),
        h("div", { class: "st-two even" }, h("div", {}, h("small", { class: "muted" }, "Header"), stirPre(JSON.stringify(r.header, null, 2))), h("div", {}, h("small", { class: "muted" }, "Payload"), stirPre(JSON.stringify(r.claims, null, 2)))),
        stirChain((r.checks || []).map((c) => ({ ...c, detail: c.ok ? "PASS" : "FAIL" })))));
    } finally { runBtn.textContent = "Run test"; }
  }) }, "Run test");
  root.replaceChildren(h("div", { class: "st-two even" },
    stirCard("Request", h("div", { class: "grid" }, f.el, h("div", { class: "toolbar end" }, runBtn)), { sub: "uses the live key and active certificate" }),
    h("div", { class: "card" }, cardHead("Result", null, "header, payload and checks"), out)));
}

// ------------------------------------------------------------------ identity verification
const STIR_RESULT = { pass: ["ok", "PASS"], fail: ["bad", "FAIL"], none: ["", "NO SIGNATURE"], unchecked: ["warn", "NOT JUDGED"] };
const stirResult = (r) => { const [tone, t] = STIR_RESULT[r] || ["", r]; return statusBadge(tone, t); };

/* Trusted authorities: whose signers are believed when an incoming call is checked. */
async function stirCAs(slot, editable) {
  const load = () => stirCAs(slot, editable);
  const rows = (await GET("stir/cas")).rows || [];
  const add = () => {
    const f = form([
      { name: "pem", label: "Certificates (PEM)", type: "textarea", required: true, placeholder: "-----BEGIN CERTIFICATE-----", help: "One or more CA certificates, one below the other." },
      { name: "name", label: "Name", placeholder: "Approved authorities 2027", help: "Shown in this panel only. Empty, or with several certificates: the name in each certificate." },
    ]);
    f.inputs.pem.closest(".field").after(stirFilePick(f.inputs.pem, ".pem,.crt,.cer,application/x-pem-file"));
    const close = drawer("Add trusted authorities", f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      await run(() => api("POST", "stir/cas", f.read()), "Trusted authorities saved."); close(); load();
    }) }, "Save")], { sub: "Get the list of approved authorities from the body that runs STIR/SHAKEN in your country. Add only certificates you got from there." });
  };
  const del = async (c) => {
    if (!await confirmBox("Remove this authority?", "Its signers are no longer believed.", "Remove", true, { impact: [
      `"${c.name || c.subject}" leaves the list.`, rows.some((x) => x.id !== c.id && !x.expired) ? "Calls signed under it fail the check, and plans that refuse such calls refuse them." : "It is the last one: no call can pass the check until you add another."] })) return;
    await run(() => api("DELETE", `stir/cas/${c.id}`), "Authority removed."); load();
  };
  slot.replaceChildren(stirCard("Trusted authorities", h("div", {},
    rows.some((c) => !c.expired) ? null : h("div", { class: "note warn st-inset" }, "No valid trusted authority is set. A right signature then shows as NOT JUDGED, because the switch cannot know who signed it."),
    table([
      { label: "Name", key: "name", cls: "wrap", render: (c) => h("div", { title: c.fingerprint }, c.name || c.subject, c.name && c.subject && c.name !== c.subject ? h("small", { class: "muted st-block" }, c.subject) : null) },
      { label: "Expires", key: "not_after", render: (c) => fmtTime(c.not_after) },
      { label: "Days", key: "days_left", render: (c) => stirDays(c.days_left, c.expired) },
    ], rows, { emptyTitle: "No trusted authorities", emptyText: "Add the CA certificates of the authorities approved in your country.",
      actions: editable ? () => [{ label: "Remove", icon: "l-trash", tone: "crit", run: del }] : null })),
  { flat: true, sub: "for incoming calls", right: editable ? h("button", { class: "btn small", type: "button", onclick: add }, icon("plus"), "Add") : null }));
}

async function pageStirVerify(root) {
  const editable = can("stir", "edit");
  stirHead("Identity Verification", "The results of signature checks on incoming calls and on this page, and the authorities whose signers are believed. Which calls are checked is set on each plan.", null, null);
  const out = h("div");
  const hist = h("div");
  const cas = h("div");
  const columns = [
    { label: "Time", key: "at", render: (r) => fmtTime(r.at) },
    { label: "Source", key: "source", render: (r) => r.source === "tool" ? "This page" : "Incoming call" },
    { label: "From", key: "orig", render: (r) => stirMono(r.orig) },
    { label: "To", key: "dest", render: (r) => stirMono(r.dest) },
    { label: "Customer", key: "customer" },
    { label: "Trunk", key: "carrier" },
    { label: "Attest", key: "attest", render: (r) => stirAttest(r.attest) },
    { label: "Result", key: "result", render: (r) => stirResult(r.result) },
    { label: "Call", key: "refused", render: (r) => r.source === "tool" ? stirMuted("—") : r.refused ? statusBadge("bad", "Refused") : "Let through" },
    { label: "Details", key: "detail", cls: "wrap", render: (r) => stirMuted(r.detail || "—") },
    { label: "By", key: "by" },
  ];
  const pickF = (name, label, opts) => { const el = h("select", { "aria-label": label, "data-multi": "0", onchange: () => loadHist() }, [["", label], ...opts].map(([v, t]) => h("option", { value: v }, t))); el.name = name; filterDefault(el, ""); return el; };
  const flt = [pickF("source", "Any source", [["inbound", "Incoming calls"], ["tool", "This page"]]),
    pickF("result", "Any result", [["pass", "Pass"], ["fail", "Fail"], ["unchecked", "Not judged"], ["none", "No signature"]])];
  const loadHist = async () => {
    const on = flt.filter((el) => el.value);
    const q = new URLSearchParams([["source", "inbound,tool"], ["limit", "200"]]); // without a source the API gives only the tool's
    on.forEach((el) => q.set(el.name, el.value));
    const d = await GET("stir/verifications?" + q);
    hist.replaceChildren(h("h2", { class: "st-sect" }, "Verification results"), table(columns, d.rows, { card: true, columnsKey: "stir-verify",
      toolbar: { filters: flt, onRefresh: loadHist, onExport: () => downloadText(`stir-verifications-${today()}.csv`, stirToCSV(columns, d.rows || [])) },
      footNote: (d.rows || []).length === 200 ? "The newest 200 results. Filter to see others." : null, emptyTitle: on.length ? "No results match." : "No verifications yet.", emptyText: on.length ? "Change or clear the filters." : "Switch on inbound verification for a plan, or paste an Identity header above." }));
  };
  const f = form([
    { name: "identity", label: "Identity header", type: "textarea", wide: true, placeholder: "eyJhbGciOiJFUzI1NiIs…;info=<https://…>;alg=ES256;ppt=shaken", required: true },
    { name: "cert_pem", label: "Signer's certificate (optional)", type: "textarea", wide: true, placeholder: "-----BEGIN CERTIFICATE-----", help: "The signer's first, then the others of its file. Leave empty to use a certificate this switch holds for the same x5u address. This page does not download certificates." },
    { name: "max_age", label: "Allowed age (seconds)", type: "number", default: 60, help: "RFC 8224 allows 60 seconds. Raise it to check an old header from a log." },
  ]);
  root.replaceChildren(h("div", { class: "grid" }, h("div", { class: editable ? "st-two" : "" },
    editable ? stirCard("Verify an Identity header", h("div", {}, f.el, h("div", { class: "toolbar end" }, h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      const r = await run(() => api("POST", "stir/verify", f.read()));
      out.replaceChildren(stirCard("Result", h("div", { class: "grid" },
        h("div", { class: "st-result " + (r.valid ? "ok" : r.result === "unchecked" ? "" : "bad") }, h("b", {}, r.valid ? "Valid — the signature checks out" : r.result === "unchecked" ? "Not judged" : "Not valid"),
          stirMuted(r.cert_source ? `Certificate: ${r.cert_source === "pasted" ? "pasted" : "held by this switch"}` : "No certificate to check against")),
        stirChain([...(r.checks || []).map((c) => ({ ...c, detail: c.ok ? "PASS" : "FAIL" })),
          ...(r.result === "unchecked" ? [{ name: r.cert_source ? "Certificate chains to a trusted CA" : "Signature matches the certificate", info: true, note: r.note, detail: "NOT JUDGED" }] : [])]),
        h("div", { class: "st-two even" }, h("div", {}, h("small", { class: "muted" }, "Header"), stirPre(JSON.stringify(r.header, null, 2))),
          h("div", {}, h("small", { class: "muted" }, "Payload"), stirPre(JSON.stringify(r.claims, null, 2)))),
        stirRows([["Signed at", r.iat_time ? fmtTime(r.iat_time) : "—"], ["Header parameters", Object.entries(r.params || {}).map(([k, v]) => `${k}=${v}`).join("; ") || "—"]]))));
      loadHist();
    }) }, "Verify"))), { sub: "nothing is sent anywhere" }) : null, cas),
    out, hist));
  await Promise.all([stirCAs(cas, editable), loadHist()]);
}

// ------------------------------------------------------------------ signing TNs
async function pageStirTn(root) {
  const editable = can("stir", "edit");
  let certs = null, customers = null;
  const lookups = async () => {
    if (!certs) certs = ((await GET("stir/certs")).rows || []).filter((c) => c.role === "signing" && c.status !== "retired");
    if (!customers) customers = ((await GET("customers?limit=1000")).rows || []);
  };
  // short labels: the 440px sheet cuts long option text; what each level claims is in the help text
  const ATT = [["A", "A — Full"], ["B", "B — Partial"], ["C", "C — Gateway"]];
  const edit = async (r, load) => {
    await lookups();
    const certOpts = [...(r ? [["keep", "Leave unchanged"]] : []), ["", "Inherit the signing profile (recommended)"], ...certs.map((c) => [String(c.id), `Override: ${c.name}`])];
    const f = form([
      { type: "heading", label: "Number" },
      { name: "tn", label: "Telephone number (caller ID)", required: true, placeholder: "12025550100", help: "E.164 digits, 8 to 15. US and Canada numbers may be entered with 10 digits." },
      { name: "customer_id", label: "Belongs to", type: "select", search: true, options: [["", "This switch (no customer)"], ...customers.map((c) => [String(c.id), c.name])], help: "Calls from this customer with this caller ID sign at the level below. Anyone else using it gets the unknown-number level." },
      { name: "attest", label: "Attestation level", type: "select", required: true, options: [["", "Choose a level"], ...ATT], help: "What the signature claims about this caller. A (Full): you originate the call and have verified the caller may use this number. B (Partial): you originate it but cannot verify the number is theirs. C (Gateway): the call entered your network from elsewhere; no claim is made. Most carriers expect A for numbers you own." },
      { type: "heading", label: "Certificate" },
      r ? { name: "current", label: "Current certificate", readonly: true } : null,
      { name: "cert_id", label: "Certificate", type: "select", options: certOpts, help: "An override pins the number to one certificate. It will not follow a rotation." },
      { type: "heading", label: "Note" },
      { name: "note", label: "Note", help: "For your team, up to 160 characters." },
    ], r ? { ...r, customer_id: r.customer_id ? String(r.customer_id) : "", cert_id: "keep", current: r.override === "inherit" ? "Inherits the signing profile" : `${r.cert}${r.override === "broken" ? " (BROKEN)" : ""}` } : { attest: "" });
    const save = h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      const v = f.read();
      const body = { tn: v.tn, attest: v.attest, note: v.note, customer_id: Number(v.customer_id || 0), cert_id: v.cert_id === "keep" ? 0 : Number(v.cert_id || 0), cert_keep: v.cert_id === "keep" };
      await run(() => r ? api("PUT", `stir/tns/${r.id}`, body) : api("POST", "stir/tns", body), r ? "Signing number saved." : "Signing number created. It inherits the signing profile unless you set an override.");
      close(); load();
    }) }, r ? "Save changes" : "Add number");
    const close = drawer(r ? `Edit ${r.tn}` : "Add signing number", h("div", {}, f.el, h("p", { class: "muted st-foot" }, "The signer reads this table within 30 seconds. No restart is needed.")), [save],
      { sub: "A number registered to the calling customer signs at its own level; every other caller ID gets the unknown-number level from the Overview." });
  };
  const clearOverride = async (r, load) => {
    if (!await confirmBox(`Clear the override on ${r.tn}?`, "It follows the signing profile again.", "Clear override", false, { impact: [`${r.tn} stops pinning "${r.cert}".`, "Calls sign with the announced certificate."] })) return;
    await run(() => api("PUT", `stir/tns/${r.id}`, { tn: r.tn, attest: r.attest, customer_id: r.customer_id, note: r.note, cert_id: 0 }), "Override cleared."); load();
  };
  const del = async (r, load) => {
    if (!await confirmBox(`Delete ${r.tn}?`, "Per-number attestation removed. The number is still signed — at the unknown-number level.", "Delete", true, { impact: [`${r.tn} leaves the table.`, "Calls from it sign at the unknown-number level."] })) return;
    await run(() => api("DELETE", `stir/tns/${r.id}`), "Number deleted."); load();
  };
  const importCSV = async (load) => {
    await lookups();
    const ta = h("textarea", { class: "st-csv", placeholder: "number,attestation,customer_id,note\n12025550100,A,12,Main line", "aria-label": "Numbers (CSV)" });
    const f = form([
      { type: "heading", label: "How to import" },
      { name: "attest", label: "Attestation level for these numbers", type: "select", required: true, help: "Pick one level for every row, or read it from the file's second column.", options: [["", "Choose"], ["row", "Use the level in each row"], ["A", "A — Full"], ["B", "B — Partial"], ["C", "C — Gateway"]] },
      { name: "existing", label: "Numbers already in the table", type: "select", options: [["update", "Update them"], ["skip", "Skip them"]], help: "Update changes their level, customer and note to the file's." },
      { name: "cert_id", label: "Certificate override — optional", type: "select", options: [["", "None: inherit the signing profile"], ...certs.map((c) => [String(c.id), `Override: ${c.name}`])], help: "Pins every imported number to one certificate. It will not follow a rotation." },
    ]);
    const result = h("div");
    const body = () => { const v = f.read(); return { csv: ta.value, attest: v.attest === "row" ? "" : v.attest, existing: v.existing, cert_id: Number(v.cert_id || 0) }; };
    const go = (dry) => busy(async () => {
      const r = await run(() => api("POST", "stir/tns/import", { ...body(), dry_run: dry }));
      result.replaceChildren(h("div", { class: "note" }, dry ? `${r.added} new, ${r.updated} existing rows checked — nothing written.` : `${r.added} added, ${r.updated} updated, ${r.skipped} skipped.`, r.problems.length ? ` ${r.problems.length} refused:` : ""),
        r.problems.length ? h("ul", { class: "st-problems" }, r.problems.map((p) => h("li", {}, p))) : null);
      if (!dry) load();
    });
    const file = h("input", { type: "file", accept: ".csv,text/csv,text/plain", onchange: async () => { if (file.files[0]) ta.value = await file.files[0].text(); } });
    drawer("Import signing TNs", h("div", { class: "grid" }, f.el, h("div", { class: "form" }, h("div", { class: "fsec" }, h("span", {}, "Numbers"), h("i"))), h("label", { class: "field" }, h("span", {}, "Numbers"), ta, h("small", {}, "One per line: number, attestation, customer id, note. Only the number is needed.")),
      h("label", { class: "field" }, h("span", {}, "Or choose a file"), file, h("small", {}, "A .csv or .txt file fills the box above.")), result),
    [h("button", { class: "btn", type: "button", onclick: go(true) }, "Check"), h("button", { class: "btn primary", type: "button", onclick: go(false) }, "Import")],
    { sub: "Check first: it reads the file and writes nothing." });
  };
  const certCell = (r) => r.override === "inherit" ? stirMuted("Inherits profile") : r.override === "broken" ? statusBadge("bad", "Pinned, BROKEN") : statusBadge("ok", "Pinned: " + r.cert);

  stirHead("Signing TNs", "Which caller IDs sign at which attestation level, and for whom. A number not listed still signs, at the unknown-number level from the Overview.",
    statusBadge("info", "Read live by the signer"), null);
  await listPage(root, {
    path: "stir/tns", screen: "stir", searchHint: "Search number, customer or note", columnsKey: "stir-tns",
    facets: [{ label: "Attestation A", group: "Attestation", params: { attest: "A" } }, { label: "B / C", group: "Attestation", params: { attest: "BC" } },
      { label: "Broken override", group: "Override", params: { override: "broken" } }, { label: "Any override", group: "Override", params: { override: "any" } }],
    kpis: (res) => [
      { label: "Signing TNs", value: fmtInt(res.counts.A + res.counts.B + res.counts.C), caption: "in the realtime table" },
      { label: "Attestation A", value: fmtInt(res.counts.A), tone: "ok", caption: "full attestation" },
      { label: "Attestation B/C", value: fmtInt(res.counts.B + res.counts.C), caption: "partial or gateway" },
      { label: "Broken overrides", value: fmtInt(res.counts.broken), tone: res.counts.broken ? "crit" : "", caption: "pinned to a retired or unpaired certificate" }],
    columns: [
      { label: "Telephone number", key: "tn", render: (r) => r.tn },
      { label: "Customer", key: "customer", render: (r) => r.customer || stirMuted("This switch") },
      { label: "Attestation", key: "attest", render: (r) => stirAttest(r.attest) },
      { label: "Certificate", key: "override", render: certCell },
      { label: "Certificate URL", key: "cert_url", render: (r) => r.cert_url ? stirMono(r.cert_url) : stirMuted("announced certificate") },
      { label: "Note", key: "note" },
      { label: "Added", key: "created_at", render: (r) => fmtTime(r.created_at) },
    ],
    onRow: editable ? (r, load) => edit(r, load) : null,
    actions: editable ? (r, load) => [{ label: "Edit", icon: "l-edit", run: () => edit(r, load) },
      { label: "Clear override", icon: "l-refresh", show: () => r.has_override, run: () => clearOverride(r, load) },
      { label: "Delete", icon: "l-trash", tone: "crit", run: () => del(r, load) }] : null,
    extraButtons: editable ? (load) => h("button", { class: "btn", type: "button", onclick: () => importCSV(load) }, icon("l-upload"), "Import") : null,
    onNew: editable ? (load) => edit(null, load) : null, newLabel: "Add number",
    footNote: "Changes reach the signer within 30 seconds; no restart.",
    emptyTitle: "No signing TNs", emptyText: "Numbers not listed here still sign, at the unknown-number level from the Overview.",
  });
}

// ------------------------------------------------------------------ servers and IPs
async function pageServers(root) {
  stirHead("Servers & IPs", "The addresses this switch listens on, what each port is for, and where every trunk's signalling comes from. Refreshes every 30 seconds.", null,
    h("button", { class: "btn", type: "button", onclick: () => paint() }, icon("l-refresh"), "Refresh"));
  const paint = async () => {
    let d;
    try { d = await GET("system/servers"); } catch (e) {
      root.replaceChildren(h("div", { class: "card" }, h("div", { class: "card-body" }, stateFailed(new Error("Live server status is unavailable. " + e.message), paint))));
      return;
    }
    const s = d.health.server || {}, tr = d.traffic || {};
    state.head?.setBadges?.(statusBadge(d.fail2ban === "running" ? "ok" : "bad", "fail2ban " + d.fail2ban), statusBadge("", "Firewall " + d.firewall));
    const mem = s.mem_total_mb ? Math.round(100 * s.mem_used_mb / s.mem_total_mb) : 0;
    const cpu = s.cpus ? Math.round(100 * (s.load1 || 0) / s.cpus) : 0;
    const tiles = stirTiles(
      ktile("Calls now", fmtInt(tr.calls_now), { tone: tr.calls_now ? "brand" : "", caption: "in progress" }),
      ktile("Calls last hour", fmtInt(tr.calls_hour), { sub: `${fmtInt(tr.answered_hour)} answered`, caption: "from call records" }),
      ktile("CPU", cpu + "%", { tone: cpu > 90 ? "crit" : cpu > 70 ? "warn" : "", sub: `load ${(s.load1 || 0).toFixed(2)}`, caption: `${s.cpus || 0} cores` }),
      ktile("Memory", mem + "%", { tone: mem > 90 ? "crit" : "", caption: `${fmtInt(s.mem_used_mb)} of ${fmtInt(s.mem_total_mb)} MB` }),
      ktile("Disk", (s.disk_used_pct || 0).toFixed(0) + "%", { tone: s.disk_used_pct > 90 ? "crit" : "", caption: `${fmtInt(s.disk_free_gb)} GB free` }),
      ktile("Database", d.health.db_ok ? `${d.health.db_ms} ms` : "DOWN", { tone: d.health.db_ok ? "ok" : "crit", caption: "ping" }),
      ktile("Asterisk", d.health.ami === "connected" ? "up" : d.health.ami === "not configured" ? "not set" : "down", { tone: d.health.ami === "connected" ? "ok" : "crit", caption: "uptime " + fmtDur(s.uptime_seconds || 0) }));
    const healthy = d.health.db_ok && d.health.ami === "connected";
    const node = stirCard(d.hostname || "This server", stirRows([
      ["Public address", d.public_ip || "not set in pjsip.conf", d.public_ip ? statusBadge("ok", "Set") : statusBadge("warn", "Missing")],
      ["Role", "Switch: SIP, media, call engine and panel on one box"],
      ["fail2ban", d.fail2ban, statusBadge(d.fail2ban === "running" ? "ok" : "bad", d.fail2ban === "running" ? "Running" : "Not answering")],
      ["Firewall", d.firewall, statusBadge("", "Unknown")],
      ["RTP media ports", `${d.rtp.start}–${d.rtp.end}`],
      ["Version", d.health.version || "—"],
    ]), { sub: "single-box install", right: statusBadge(healthy ? "ok" : "warn", healthy ? "Healthy" : "Check") });
    const ifaces = table([
      { label: "Interface", key: "name", plain: true },
      { label: "State", key: "up", render: (i) => i.loopback ? stirMuted("Loopback") : statusBadge(i.up ? "ok" : "bad", i.up ? "Up" : "Down") },
      { label: "IPv4", key: "ipv4", render: (i) => h("div", { class: "codes" }, (i.ipv4 || []).map((a) => h("span", { class: "code" }, a))) },
      { label: "IPv6", key: "ipv6", render: (i) => h("div", { class: "codes" }, (i.ipv6 || []).map((a) => h("span", { class: "code" }, a))) },
      { label: "MAC", key: "mac", render: (i) => stirMono(i.mac) },
    ], d.interfaces, { emptyTitle: "No addresses found." });
    const ports = table([
      { label: "Service", key: "service", plain: true },
      { label: "Protocol", key: "proto" },
      { label: "Port / address", key: "port", render: (p) => stirMono(p.port) },
      { label: "Reachable from", key: "public", render: (p) => p.public ? statusBadge("warn", "Internet") : statusBadge("ok", "This server only") },
    ], d.ports);
    const transports = table([
      { label: "Transport", key: "name", plain: true },
      { label: "Protocol", key: "protocol" },
      { label: "Bind", key: "bind", render: (t) => stirMono(t.bind) },
      { label: "Public signalling", key: "external_signaling", render: (t) => stirMono(t.external_signaling) },
      { label: "Public media", key: "external_media", render: (t) => stirMono(t.external_media) },
    ], d.transports);
    const busyT = table([
      { label: "SIP account", key: "account", plain: true },
      { label: "Customer", key: "customer" },
      { label: "Calls", key: "calls", num: true, render: (b) => fmtInt(b.calls) },
      { label: "Answered", key: "answered", num: true, render: (b) => fmtInt(b.answered) },
      { label: "Minutes", key: "minutes", num: true, render: (b) => String(b.minutes) },
    ], tr.busiest || [], { emptyTitle: "No calls in the last hour." });
    const per = tr.per_trunk || {};
    const trunks = table([
      { label: "Trunk", key: "name", plain: true },
      { label: "Host", key: "host", render: (t) => stirMono(t.host + ":" + t.port) },
      { label: "Transport", key: "transport", render: (t) => (t.transport || "").toUpperCase() },
      { label: "Signalling IPs", key: "resolved", render: (t) => t.error ? h("span", { class: "bad" }, t.error) : h("div", { class: "codes" }, (t.resolved || []).map((a) => h("span", { class: "code" }, a))) },
      { label: "Last 24h", key: "calls", render: (t) => { const p = per[t.id]; return p ? h("span", { class: "mono" }, `${fmtInt(p.answered)} answered · `, h("span", { class: p.refused ? "bad" : "" }, `${fmtInt(p.refused)} refused`), ` of ${fmtInt(p.calls)}`) : stirMuted("no calls"); } },
      { label: "STIR", key: "stir_sign", render: (t) => t.stir_sign ? statusBadge("ok", "Signs") : stirMuted("—") },
      { label: "Status", key: "status", render: (t) => statusBadge(t.status) },
    ], d.trunks, { emptyTitle: "No trunks yet." });
    root.replaceChildren(h("div", { class: "grid" }, tiles,
      h("div", { class: "st-two" }, node, stirCard("Busiest accounts", busyT, { flat: true, sub: "last hour" })),
      stirCard("Addresses on this server", ifaces, { flat: true, sub: "give carriers and customers the public one" }),
      h("div", { class: "st-two even" }, stirCard("Ports", ports, { flat: true, sub: "what listens where" }),
        stirCard("SIP transports", h("div", {}, transports, d.config_read ? null : h("p", { class: "muted st-pad" }, "pjsip.conf could not be read here, so these are the install defaults.")), { flat: true, sub: `RTP ${d.rtp.start}–${d.rtp.end}` })),
      stirCard("Carriers on this server", trunks, { flat: true, sub: "answers or refuses (401 / 403 / 407) in the last 24 hours" })));
  };
  await paint();
  const timer = setInterval(() => { if (!root.isConnected || currentPath() !== "servers") { clearInterval(timer); return; } paint(); }, 30000);
}

// ------------------------------------------------------------------ security center
async function pageSecurityCenter(root) {
  const editable = can("system", "edit");
  const d = await GET("system/security-center");
  const k = d.kpis;
  const reload = () => pageSecurityCenter(root);
  const pct = d.score_max ? Math.round(100 * d.score / d.score_max) : 0;
  stirHead("Security Center", "Network firewall, PBX / SIP security and DDoS protection, plus the sign-in checks for this panel.",
    [statusBadge(pct >= 80 ? "ok" : pct >= 50 ? "warn" : "bad", `Score ${d.score} / ${d.score_max}`), d.last_change ? statusBadge("", "Last change " + fmtTime(d.last_change)) : null],
    h("button", { class: "btn", type: "button", onclick: reload }, icon("l-refresh"), "Refresh"));

  const levels = h("div", { class: "st-levels" }, (d.levels || []).map((l, i) => h("div", { class: "card st-level" + (l.ok ? " ok" : l.info ? "" : " warn") },
    h("div", { class: "card-body" }, h("small", { class: "mono" }, `L${i + 1}`), h("b", {}, l.name), statusBadge(l.ok ? "ok" : l.info ? "" : "warn", l.state), h("p", { class: "muted" }, l.note)))));
  const tiles = stirTiles(
    ktile("Active bans", fmtInt(k.bans), { tone: k.bans ? "warn" : "" }),
    ktile("Trusted sources", fmtInt(k.trusted), { caption: "never blocked from here" }),
    ktile("Scanner bans", fmtInt(k.scanner_bans), { caption: "set by fail2ban" }),
    ktile("Manual blocks", fmtInt(k.manual_bans), { caption: "set by staff" }),
    ktile("Managed rules", fmtInt(k.managed_rules), { caption: "fail2ban jails" }),
    ktile("Failed sign-ins", fmtInt(k.failed_24h), { tone: k.failed_24h > 20 ? "crit" : "", caption: "last 24 hours" }),
    ktile("Open abuse", fmtInt(k.open_abuse), { tone: k.open_abuse ? "crit" : "", href: "#/abuse-reports", caption: "reports waiting" }));

  const unban = async (b) => {
    if (!await confirmBox(`Unban ${b.ip}?`, "It can reach this service again at once.", "Unban", false, { impact: [`${b.ip} leaves the ${b.jail} jail.`, b.source === "Scanner" ? "fail2ban bans it again if it keeps failing." : "It was blocked by hand; nothing blocks it again automatically."] })) return;
    await run(() => api("POST", "system/security-center/unban", { jail: b.jail, ip: b.ip }), `${b.ip} unblocked.`); reload();
  };
  const bans = table([
    { label: "IP", key: "ip", render: (b) => stirMono(b.ip) },
    { label: "Reason", key: "reason" },
    { label: "Source", key: "source", render: (b) => statusBadge(b.source === "Manual" ? "info" : "warn", b.source) },
    { label: "Jail", key: "jail", render: (b) => ({ asterisk: "SIP", sshd: "SSH" }[b.jail] || b.jail) },
    { label: "Expires", key: "expires" },
  ], d.bans, { emptyTitle: "No active bans.", emptyText: "fail2ban blocks an address after repeated wrong SIP or SSH passwords.",
    actions: editable ? (b) => [{ label: "Unban", icon: "l-power", run: unban }] : null });
  const banForm = form([{ name: "ip", label: "IP address", placeholder: "203.0.113.7", required: true, help: "Your own address and this server are refused." },
    { name: "jail", label: "Block from", type: "select", options: [["asterisk", "SIP (signalling and registration)"], ["sshd", "SSH sign-in"]] }]);
  const block = h("button", { class: "btn danger", type: "button", onclick: busy(async () => {
    const v = banForm.read();
    if (!await confirmBox(`Block ${v.ip}?`, "It cannot reach this service until unblocked.", "Block", true, { impact: [`${v.ip} is added to the ${v.jail} jail.`, v.jail === "asterisk" ? "Its SIP registrations and calls stop." : "It can no longer reach SSH.", "Trusted addresses are refused."] })) return;
    await run(() => api("POST", "system/security-center/ban", v), `${v.ip} blocked.`); reload();
  }) }, "Block");

  const trusted = table([
    { label: "Type", key: "kind", render: (t) => ({ ip: "IP", range: "Range", carrier: "Carrier" }[t.kind] || t.kind) },
    { label: "Address", key: "address", render: (t) => stirMono(t.address) },
    { label: "Description", key: "description" },
    { label: "Added", key: "created_at", render: (t) => fmtTime(t.created_at) },
  ], d.trusted || [], { emptyTitle: "No trusted addresses.", emptyText: "Add carrier media servers and your office so they are never blocked from here.",
    actions: editable ? (t) => [{ label: "Remove", icon: "l-trash", tone: "crit", run: async () => {
      if (!await confirmBox(`Remove ${t.address}?`, "It can be blocked like any other address again.", "Remove", true)) return;
      await run(() => api("DELETE", `system/security-center/trusted/${t.id}`), "Trusted address removed."); reload();
    } }] : null });
  const addTrusted = () => {
    const f = form([{ type: "heading", label: "Address" }, { name: "address", label: "IP address or range", required: true, placeholder: "203.0.113.0/24", help: "One address, or a range up to /16." },
      { name: "description", label: "Description", required: true, placeholder: "Carrier media server", help: "Who it is, so the next person knows why it is trusted." }]);
    const close = drawer("Add trusted address", f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      await run(() => api("POST", "system/security-center/trusted", f.read()), "Trusted address added."); close(); reload();
    }) }, "Add")], { sub: "Blocking it from the Security Center is refused while it is on this list." });
  };

  const fails = table([
    { label: "Address", key: "ip", render: (f) => stirMono(f.ip) },
    { label: "Attempts", key: "count", num: true, render: (f) => h("b", { class: f.count >= 5 ? "bad" : "" }, fmtInt(f.count)) },
    { label: "Where", key: "kind" },
    { label: "Names tried", key: "users", cls: "wrap", render: (f) => stirMuted(f.users) },
    { label: "Last", key: "last", render: (f) => fmtTime(f.last) },
  ], d.failed_logins, { emptyTitle: "No failed sign-ins in the last 24 hours.",
    actions: editable ? (f) => [{ label: "Ban", icon: "l-power", tone: "crit", show: () => !d.bans.some((b) => b.ip === f.ip), run: async () => {
      if (!await confirmBox(`Ban ${f.ip}?`, "It cannot reach SIP until unbanned.", "Ban", true, { impact: [`${fmtInt(f.count)} failed sign-ins in 24 hours.`, "Its SIP traffic is dropped at once."] })) return;
      await run(() => api("POST", "system/security-center/ban", { jail: "asterisk", ip: f.ip }), `${f.ip} banned.`); reload();
    } }] : null });
  const staff = table([
    { label: "User", key: "username", plain: true },
    { label: "Role", key: "role" },
    { label: "Status", key: "status", render: (u) => statusBadge(u.status) },
    { label: "Two-factor", key: "two_factor", render: () => stirMuted("Not available") },
    { label: "Password", key: "must_change", render: (u) => u.must_change ? statusBadge("warn", "Must change") : statusBadge("ok", "Set") },
    { label: "Last sign-in", key: "last_login", render: (u) => u.last_login ? fmtTime(u.last_login) : stirMuted("Never") },
  ], d.staff);
  const recent = table([
    { label: "Time", key: "at", render: (r) => fmtTime(r.at) },
    { label: "Event", key: "action", render: (r) => h("span", { class: /failed/.test(r.action) ? "bad" : "" }, r.action.replace(/_/g, " ")) },
    { label: "Who", key: "user", render: (r) => r.user || r.target },
    { label: "Address", key: "ip", render: (r) => stirMono(r.ip) },
  ], d.recent, { emptyTitle: "No security events yet." });

  const overview = h("div", { class: "grid" },
    h("div", { class: "st-two" },
      stirCard("Active Bans", h("div", {}, (d.ban_problems || []).map((p) => h("p", { class: "bad st-pad" }, p)), bans), { flat: true, right: statusBadge(d.bans.length ? "warn" : "ok", `${d.bans.length} banned`), sub: "fail2ban jails on this server" }),
      h("div", { class: "grid" },
        stirCard("Checks", stirChain(d.checks.map((c) => ({ ...c, info: c.level === "info", detail: c.ok ? "OK" : c.level === "info" ? "INFO" : "FIX" }))), { sub: `${d.score} of ${d.score_max} pass` }),
        editable ? stirCard("Manual block", h("div", {}, banForm.el, h("div", { class: "toolbar end" }, block)), { sub: "blocks one address in one jail" }) : null)),
    h("div", { class: "st-two even" },
      stirCard("Trusted IPs & Carriers", trusted, { flat: true, sub: "never blocked from this page", right: editable ? h("button", { class: "btn xs", type: "button", onclick: addTrusted }, icon("plus"), "Add") : null }),
      stirCard("PBX / SIP Protection", stirRows((d.protection || []).map((p) => [p.name, p.value, statusBadge(p.ok ? "ok" : "bad", p.ok ? "Enforced" : "Check")])), { sub: "read only: set in the jail and account settings" })),
    h("div", { class: "st-two even" },
      stirCard("DDoS / Layer 7", h("div", {}, statusBadge("", "Planned"), h("p", { class: "muted" }, "Request filtering in front of the panel and SIP flood limits are planned. Until then, put the panel behind a filtering proxy and keep SIP closed to the countries you do not serve.")), { sub: "not built in this version" }),
      stirCard("Audit & Global Settings", stirRows([...(d.settings || []).map((s) => [s.name, s.value]), ["Last security change", d.last_change ? fmtTime(d.last_change) : "none recorded"]]), { sub: "how this panel protects itself" })),
    stirCard("Failed sign-ins — last 24 hours", fails, { flat: true, sub: "5 failures in 15 minutes locks an address out of the panel" }),
    h("div", { class: "st-two even" }, stirCard("Staff accounts", staff, { flat: true }), stirCard("Recent security events", recent, { flat: true })));

  const firewall = async (el) => {
    const s = await GET("system/servers");
    el.replaceChildren(h("div", { class: "grid" },
      h("div", { class: "note" }, h("b", {}, "This switch does not manage the network firewall. "), "Set the rules on the host or at your provider. Below is what listens here and whether it is reachable from the internet, so you know what to open."),
      stirCard("Ports & Protocols", table([
        { label: "Service", key: "service", plain: true }, { label: "Protocol", key: "proto" }, { label: "Port / address", key: "port", render: (p) => stirMono(p.port) },
        { label: "Reachable from", key: "public", render: (p) => p.public ? statusBadge("warn", "Internet — allow in the firewall") : statusBadge("ok", "This server only") },
      ], s.ports), { flat: true, sub: "read from this switch's configuration" }),
      stirCard("Carrier addresses to allow", table([
        { label: "Trunk", key: "name", plain: true }, { label: "Signalling IPs", key: "resolved", render: (t) => h("div", { class: "codes" }, (t.resolved || []).map((a) => h("span", { class: "code" }, a))) },
        { label: "Port", key: "port", render: (t) => stirMono(String(t.port)) }, { label: "Transport", key: "transport", render: (t) => (t.transport || "").toUpperCase() },
      ], s.trunks, { emptyTitle: "No trunks yet." }), { flat: true, sub: "allow SIP from these" })));
  };
  const t = tabs([
    { key: "overview", label: "Overview", el: overview },
    { key: "firewall", label: "Firewall", load: firewall },
    { key: "blocked", label: "Blocked IPs", count: d.bans.length, load: (el) => can("settings") ? pageSecurity(el) : el.replaceChildren(stateEmpty("Blocked IPs", "Your role cannot open the block list.")) },
    { key: "audit", label: "Audit Log", load: (el) => can("staff") ? pageAudit(el) : el.replaceChildren(stateEmpty("Audit Log", "Your role cannot read the audit log.")) },
  ], hashParam("tab"));
  root.replaceChildren(h("div", { class: "grid" }, levels, tiles, t.el));
}

// ------------------------------------------------------------------ abuse reports
const ABUSE_CAT = { robocall: "Robocall", spam: "Spam", fraud: "Fraud", spoofing: "Spoofing", harassment: "Harassment", other: "Other" };
const ABUSE_ST = { new: ["bad", "New"], investigating: ["warn", "Investigating"], actioned: ["ok", "Actioned"], not_ours: ["", "Not ours"], closed: ["", "Closed"] };
const abuseBadge = (st) => statusBadge(...(ABUSE_ST[st] || ["", st]));

async function pageAbuseReports(root) {
  const id = hashParam("id");
  if (id) return abuseDetail(root, Number(id));
  stirHead("Abuse Reports", "Reports of unwanted calls and messages, from the public form at /abuse. Check whether the call crossed this switch, then action it or mark it not ours.", null, null);
  stirDefaultFacet(1); // opens on Open
  await listPage(root, {
    extraButtons: () => h("a", { class: "btn", href: "/abuse", target: "_blank", rel: "noopener" }, icon("l-external"), "Open the public form"),
    path: "abuse", screen: "system", searchHint: "Reference, number, email, text", columnsKey: "abuse", facetsLabel: "Status",
    facets: [["Open", "open"], ["New", "new"], ["Investigating", "investigating"], ["Actioned", "actioned"], ["Not ours", "not_ours"], ["Closed", "closed"]]
      .map(([label, status]) => ({ label, params: { status } })),
    kpis: (res) => { const c = res.counts || {}; return [{ label: "New", value: fmtInt(c.new || 0), tone: c.new ? "crit" : "", caption: "not looked at yet" }, { label: "Investigating", value: fmtInt(c.investigating || 0), tone: c.investigating ? "warn" : "" },
      { label: "Actioned", value: fmtInt(c.actioned || 0), tone: "ok", caption: "customer warned or stopped" }, { label: "Not ours", value: fmtInt(c.not_ours || 0), caption: "did not cross this switch" }, { label: "Last 7 days", value: fmtInt(c.week || 0), caption: "received" }]; },
    columns: [
      { label: "Reference", key: "ref", render: (r) => r.evidence ? h("span", {}, r.ref, " ", h("span", { class: "badge st-file", title: "Evidence attached" }, "file")) : r.ref },
      { label: "Received", key: "created_at", render: (r) => fmtTime(r.created_at) },
      { label: "Category", key: "category", cls: "wrap", render: (r) => h("div", {}, h("b", {}, ABUSE_CAT[r.category] || r.category), h("small", { class: "muted st-block st-clip" }, r.details)) },
      { label: "Caller ID → called", key: "number", render: (r) => h("span", { class: "mono" }, phoneNum(r.number), r.called_number ? ` → ${phoneNum(r.called_number)}` : "") },
      { label: "Reporter", key: "email", render: (r) => r.name || r.email ? h("div", {}, r.name || "", r.email ? h("small", { class: "muted st-block" }, r.email) : null) : stirMuted("Anonymous") },
      { label: "Customer", key: "customer", render: (r) => r.customer || stirMuted("—") },
      { label: "Status", key: "status", render: (r) => abuseBadge(r.status) },
    ],
    onRow: (r) => { location.hash = `#/abuse-reports?id=${r.id}`; },
    actions: (r) => [{ label: "Open", icon: "l-external", run: () => { location.hash = `#/abuse-reports?id=${r.id}`; } }],
    emptyTitle: "No reports", emptyText: "The public form is at /abuse.",
    footNote: "Newest first. Open = new and investigating.",
  });
}

async function abuseDetail(root, id) {
  if (state.head) state.head.hidden = true;
  const editable = can("system", "edit");
  let r;
  try { r = await GET(`abuse/${id}`); } catch (e) {
    root.replaceChildren(h("div", { class: "detail" }, h("a", { class: "back", href: "#/abuse-reports" }, icon("l-back"), "Back to abuse reports"), stateEmpty("Report not found.", e.message)));
    return;
  }
  setTabLabel(`abuse-reports?id=${id}`, r.ref);
  const reload = () => { if (currentPath() === "abuse-reports" && hashParam("id") === String(id)) abuseDetail(root, id); };
  const f = form([
    { name: "status", label: "Status", type: "select", options: [["new", "New"], ["investigating", "Investigating"], ["actioned", "Actioned — customer warned or stopped"], ["not_ours", "Not ours — did not cross this switch"], ["closed", "Closed"]] },
    { name: "customer_id", label: "Customer id", type: "number", help: "Filled in when the number belongs to a customer. 0 for none." },
    { name: "notes", label: "Staff note", type: "textarea", wide: true, help: "Never shown to the reporter." },
  ], r);
  if (!editable) Object.values(f.inputs).forEach((i) => { i.disabled = true; });
  const save = async (extra) => {
    const v = { ...f.read(), ...(extra || {}) };
    await run(() => api("PUT", `abuse/${id}`, v), "Report updated."); reload();
  };
  const evidence = r.evidence ? h("span", {}, h("a", { class: "btn xs", href: `/api/abuse/${id}/evidence`, download: "" }, icon("l-download"), r.evidence.name), stirMuted(` · ${r.evidence.type} · ${fmtInt(Math.ceil(r.evidence.size / 1024))} KB`)) : "none";
  const upload = editable ? h("input", { type: "file", "aria-label": "Attach evidence", accept: "image/png,image/jpeg,application/pdf,audio/mpeg,audio/wav,text/plain", onchange: busy(async (e) => {
    const file = e.target.files[0]; if (!file) return;
    if (file.size > 2 << 20) { toast("Attachments can be at most 2 MB.", true); e.target.value = ""; return; }
    const data = await new Promise((ok, no) => { const fr = new FileReader(); fr.onload = () => ok(String(fr.result).split(",")[1] || ""); fr.onerror = no; fr.readAsDataURL(file); });
    await run(() => api("POST", `abuse/${id}/evidence`, { name: file.name, data }), "Evidence attached.");
    reload();
  }) }) : null;
  const what = stirCard("What was reported", h("div", { class: "grid" }, stirRows([
    ["Category", ABUSE_CAT[r.category] || r.category], ["Number that called", stirMono(r.number)], ["Number called", stirMono(r.called_number)],
    ["Reported account / SIP user", r.reported_account || "—"], ["When (as reported)", r.call_time || "—"],
    ["Reporter", r.name || "anonymous"], ["Email", r.email || "—"], ["Phone / Telegram", r.reporter_contact || "—"], ["Sent from", stirMono(r.ip)],
    ["Evidence", evidence],
  ]), h("div", {}, h("small", { class: "muted" }, "Details"), stirPre(r.details, "wrap")),
  upload ? h("label", { class: "field" }, h("span", {}, r.evidence ? "Replace evidence" : "Attach evidence"), upload, h("small", {}, "PNG, JPEG, PDF, MP3, WAV or text, up to 2 MB.")) : null), { sub: "as the reporter sent it" });
  const handle = stirCard("Handle the report", h("div", {}, f.el, editable ? h("div", { class: "toolbar end" }, h("button", { class: "btn primary", type: "button", onclick: busy(() => save()) }, "Save")) : null,
    r.handled_by ? h("p", { class: "muted st-foot" }, `Last changed by ${r.handled_by} · ${fmtTime(r.handled_at)}`) : null), { sub: "the note is never shown to the reporter" });

  const at = new Date(r.created_at);
  const from = h("input", { type: "date", value: isoDay(new Date(at.getTime() - 7 * 864e5)), onchange: () => search() });
  const to = h("input", { type: "date", value: isoDay(at), onchange: () => search() });
  const dates = [h("label", {}, h("span", {}, "From"), from), h("label", {}, h("span", {}, "To"), to)];
  const callsSlot = h("div");
  const search = async () => {
    try {
      const c = await GET(`abuse/${id}/calls?from=${from.value}&to=${to.value}`);
      callsSlot.replaceChildren(table([
        { label: "Time", key: "started_at", render: (x) => fmtTime(x.started_at) },
        { label: "From", key: "src", render: (x) => stirMono(x.src) },
        { label: "To", key: "dst", render: (x) => stirMono(x.dst) },
        { label: "Result", key: "disposition", render: (x) => statusBadge(x.disposition) },
        { label: "Seconds", key: "billsec", num: true, render: (x) => fmtInt(x.billsec) },
        { label: "Customer", key: "customer", render: (x) => x.customer_deleted ? x.customer : x.customer_id ? h("a", { href: `#/customers?id=${x.customer_id}` }, x.customer) : stirMuted("—") },
        { label: "SIP account", key: "sip_account" },
      ], c.rows, { card: true, toolbar: { filters: dates, onRefresh: search }, footNote: "Matches the reported number as caller ID or called number, up to 92 days.",
        emptyTitle: "No call on this switch matches.", emptyText: "If the number and dates are right, the call did not cross this switch.",
        emptyAction: editable ? h("button", { class: "btn", type: "button", onclick: busy(() => save({ status: "not_ours" })) }, "Mark not ours") : null }));
    } catch (e) { callsSlot.replaceChildren(table([{ label: "Time" }], null, { card: true, toolbar: { filters: dates, onRefresh: search }, error: e, onRetry: search })); }
  };
  callsSlot.replaceChildren(stateLoading(3, 5));
  const cross = h("div", {}, h("h2", { class: "st-sect" }, "Did this call cross our network?"), callsSlot);
  const related = (r.related || []).length ? stirCard("Other reports about this number", table([
    { label: "Reference", key: "ref" }, { label: "Received", key: "created_at", render: (x) => fmtTime(x.created_at) },
    { label: "Category", key: "category", render: (x) => ABUSE_CAT[x.category] || x.category }, { label: "Status", key: "status", render: (x) => abuseBadge(x.status) },
  ], r.related, { onRow: (x) => { location.hash = `#/abuse-reports?id=${x.id}`; } }), { flat: true }) : null;

  const shell = detailShell({
    back: { href: "#/abuse-reports", label: "Back to abuse reports" },
    title: r.ref, status: abuseBadge(r.status), sub: `${ABUSE_CAT[r.category] || r.category} · received ${fmtTime(r.created_at)}`,
    metas: [{ label: "Number", value: phoneNum(r.number) }, r.called_number ? { label: "Called", value: phoneNum(r.called_number) } : null,
      { label: "Customer", value: r.customer || "not matched" }, { label: "From IP", value: r.ip || "—" }],
    actions: [r.email ? h("a", { class: "btn", href: `mailto:${r.email}?subject=${encodeURIComponent("Your report " + r.ref)}` }, "Reply by email") : null,
      r.customer_id ? h("a", { class: "btn", href: `#/customers?id=${r.customer_id}` }, icon("l-external"), "Open customer") : null].filter(Boolean),
    body: h("div", { class: "grid" }, h("div", { class: "st-two" }, what, handle), cross, related),
  });
  root.replaceChildren(shell.el);
  search();
}

// ------------------------------------------------------------------ deletion requests
async function pageDeletionRequests(root) {
  const editable = can("system", "edit");
  const ST = { pending: ["pending", "Pending"], approved: ["ok", "Approved — deleted"], rejected: ["bad", "Rejected"], cancelled: ["", "Cancelled by customer"] };
  stirHead("Account deletion requests", "Customers ask from the portal. Approving deletes the account and erases the personal data: contact details, sign-ins, SIP accounts, notes, tickets, KYC documents and the texts of campaigns, AI calls and SMS go, and numbers return to stock. Call records, invoices and payments stay for the books as “Customer #number”.", null, null);
  const approve = (r, load) => {
    const f = form([{ name: "note", label: "Note (optional)", type: "textarea", help: "Kept with the request; the customer can no longer sign in to read it." }]);
    const close = drawer(`Approve request from ${r.customer}`, h("div", { class: "grid" },
      (r.blockers || []).length ? h("div", { class: "note warn" }, h("b", {}, "Settle these first: "), r.blockers.join(" · ")) : h("div", { class: "note" }, "Nothing blocks closing this account."), f.el),
    [h("button", { class: "btn danger", type: "button", onclick: busy(async () => {
      const v = f.read();
      if (!await confirmBox(`Delete ${r.customer} and erase their data?`, "This cannot be undone.", "Approve and delete", true, { phrase: "DELETE", impact: [
        "Name, email, phone, address, sign-ins, notes, tickets and KYC documents are erased.", "Texts, names and numbers in campaigns, AI agents, AI calls and SMS are erased.", `${fmtInt(r.sip_accounts)} SIP account(s) are deleted.`, `${fmtInt(r.numbers)} number(s) go back to stock.`,
        Number(r.balance) > 0 ? `The balance of ${fmtMoney(r.balance)} is not refunded by this.` : "Call records, invoices and payments stay for the books."] })) return;
      await run(() => api("POST", `deletion-requests/${r.id}/approve`, v), "Account deleted and data erased."); close(); lookups(true); load();
    }) }, "Approve and delete")], { sub: "This is permanent." });
  };
  const reject = (r, load) => {
    const f = form([{ name: "note", label: "Reason shown to the customer", type: "textarea", required: true, help: "For example: settle the balance first." }]);
    const close = drawer(`Reject request from ${r.customer}`, f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      await run(() => api("POST", `deletion-requests/${r.id}/reject`, f.read()), "Request rejected."); close(); load();
    }) }, "Reject")], { sub: "The customer sees the reason in the portal and can ask again." });
  };
  stirDefaultFacet(1); // opens on Pending
  await listPage(root, {
    path: "deletion-requests", screen: "system", searchHint: "Customer, email or reason", columnsKey: "deletion-requests", facetsLabel: "Status",
    facets: [["Pending", "pending"], ["Approved", "approved"], ["Rejected", "rejected"], ["Cancelled", "cancelled"]].map(([label, status]) => ({ label, params: { status } })),
    kpis: (res) => { const c = res.counts || {}; return [{ label: "Pending", value: fmtInt(c.pending || 0), tone: c.pending ? "crit" : "", caption: "waiting for a decision" },
      { label: "Approved", value: fmtInt(c.approved || 0), caption: "deleted and erased" }, { label: "Rejected", value: fmtInt(c.rejected || 0) }, { label: "Cancelled", value: fmtInt(c.cancelled || 0), caption: "by the customer" }]; },
    columns: [
      { label: "Customer", key: "customer", render: (r) => h("div", {}, h("b", {}, r.customer), h("small", { class: "muted st-block" }, r.email, r.customer_deleted || r.account_enabled ? "" : " · account disabled")) },
      { label: "Asked", key: "created_at", render: (r) => fmtTime(r.created_at) },
      { label: "Where from", key: "source", render: (r) => r.source_detail || r.source },
      { label: "Reason", key: "reason", cls: "wrap", render: (r) => r.reason || stirMuted("none given") },
      { label: "What blocks closing it", key: "blockers", cls: "wrap", render: (r) => (r.blockers || []).length ? h("div", {}, r.blockers.map((b) => h("small", { class: "st-warn st-block" }, b))) : stirMuted("Nothing") },
      { label: "Balance", key: "balance", render: (r) => fmtMoney(r.balance) },
      { label: "Status", key: "status", cls: "wrap", render: (r) => h("div", {}, statusBadge(...(ST[r.status] || ["", r.status])),
        r.decided_by ? h("small", { class: "muted st-block" }, `${r.decided_by} · ${fmtTime(r.decided_at)}`) : null, r.decision_note ? h("small", { class: "muted st-block" }, `“${r.decision_note}”`) : null) },
    ],
    onRow: (r) => { if (!r.customer_deleted) location.hash = `#/customers?id=${r.customer_id}`; },
    actions: (r, load) => [r.customer_deleted ? null : { label: "Open account", icon: "l-external", run: () => { location.hash = `#/customers?id=${r.customer_id}`; } },
      editable && can("customers", "edit") && r.status === "pending" ? { label: "Approve", icon: "l-trash", tone: "crit", run: () => approve(r, load) } : null,
      editable && r.status === "pending" ? { label: "Reject", icon: "l-edit", run: () => reject(r, load) } : null],
    emptyTitle: "Nobody has asked", emptyText: "Customers ask from the portal under Account → Delete account.",
    footNote: "Approving deletes the account and erases the personal data; call records, invoices and payments stay.",
  });
}
