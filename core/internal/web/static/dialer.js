/* Any Call Switch staff panel: Web Dialer, AI Overview (AI Setup), AI plans, AI agents, P1 Campaigns, Contact lists,
   AI call log, and the floating phone button's popover. The screens live in dialer-widget.js (shared with the
   customer portal). Owned by the dialer module. */
"use strict";

/* dlStaffHead: the panel's page title row (state.head), in the shape the shared screens use. */
const dlStaffHead = () => ({
  title: (t) => state.head && state.head.setTitle && state.head.setTitle(t),
  sub: (t) => state.head && state.head.setSub && state.head.setSub(t),
  badges: (...b) => state.head && state.head.setBadges && state.head.setBadges(...b.filter(Boolean)),
  right: (...r) => state.head && state.head.setRight && state.head.setRight(...r.filter(Boolean)),
});
const dlStaff = () => ({
  api: (m, p, b) => api(m, p, b), base: "/api/", portal: false, edit: can("ai", "edit"), hideCost: hidePrices(),
  customers: (state.lk && state.lk.customers) || [], timer: (fn, ms) => every(ms, fn), head: dlStaffHead(),
});
const dlPlansHref = () => (typeof NAV !== "undefined" && NAV.some((n) => n.path === "ai-plans") ? "#/ai-plans" : "#/ai-setup?view=plans");

async function pageDialer(root) {
  const hd = dlStaffHead();
  hd.title("Web Dialer");
  hd.sub("Place and manage calls from your browser.");
  // a call still up in the popover stays there; the page opens a fresh line once it ends
  const pop = document.getElementById("dl-pop");
  if (pop && pop.widget && pop.widget.state.call !== "none") {
    root.replaceChildren(h("div", { class: "banner" }, h("b", {}, "A call is up in the floating dialer. "), "Finish it there, then this page connects again."));
    pop.hidden = false;
    return;
  }
  if (pop) { if (pop.widget) pop.widget.close(); pop.remove(); }
  dialerWidget(root, { api: (m, p, b) => api(m, p, b), showOwner: true, plans: can("customers", "edit") ? "staff" : "none",
    planList: (state.lk && state.lk.rate_plans) || null });
}

/* openDialerPopover: the floating phone button opens a small dialer above it; a call keeps going between pages. */
window.openDialerPopover = (anchor) => dlDialerPopover(anchor, (m, p, b) => api(m, p, b));

async function pageAiAgents(root) { await dlAgentsPage(root, dlStaff()); }
async function pageCampaigns(root) { await dlCampaignsPage(root, dlStaff()); }
async function pageContactLists(root) { await dlListsPage(root, dlStaff()); }
async function pageAiCalls(root) { await dlAiCallsPage(root, dlStaff()); }
async function pageAiPlans(root) { await dlAiPlansPage(root, dlStaff()); }

/* AI Setup opens as Any Call's AI Overview: KPIs, billing pipeline, plans, agents and recent calls, then the provider. */
async function pageAiSetup(root) {
  if (hashParam("view") === "plans") { await pageAiPlans(root); return; }
  const edit = can("ai", "edit"), money = !hidePrices();
  const [cfg, ov] = await Promise.all([GET("ai/setup"), GET("ai/overview")]);
  const hd = dlStaffHead();
  const pipeN = Number(ov.pipeline.unbilled) + Number(ov.pipeline.stuck) + Number(ov.pipeline.sync_errors);
  hd.title("AI Overview");
  hd.sub("AI agent calling at a glance — volume, revenue, cost, live load and billing health.");
  hd.badges(pipeN ? h("span", { class: "badge warn" }, "Billing needs attention") : h("span", { class: "badge ok" }, "Billing healthy"),
    cfg.ai_provider === "anycall"
      ? h("span", { class: "badge " + (cfg.has_anycall_key ? "info nodot" : "err nodot") }, cfg.has_anycall_key ? "Any Call AI connected" : "Any Call key missing")
      : cfg.ai_provider === "off" ? h("span", { class: "badge nodot" }, "AI is off")
      : h("span", { class: "badge " + (cfg.has_elevenlabs_api_key ? "info nodot" : "err nodot") }, cfg.has_elevenlabs_api_key ? "ElevenLabs connected" : "No AI provider configured"));
  hd.right(h("a", { class: "btn", href: "#/ai-calls" }, "Open AI Call Log →"));
  const a = ov.all, t = ov.today, m = ov.money, sub = ov.subscriptions;
  const row1 = dlStrip(
    dlTile("AI calls (all time)", fmtInt(a.calls), { caption: `${fmtInt(a.calls_in)} inbound · ${fmtInt(a.calls_out)} outbound` }),
    dlTile("AI minutes", fmtInt(a.minutes), { unit: "min", caption: `${fmtInt(a.completed)} completed · ${fmtInt(a.abandoned)} abandoned` }),
    dlTile("Live AI calls now", fmtInt(ov.live), { tone: ov.live ? "ok" : "", caption: `${fmtInt(ov.campaigns.running)} campaigns running` }),
    dlTile("Today", fmtInt(t.calls), { unit: "calls", caption: `${fmtInt(t.minutes)} m · ${fmtMoney(t.revenue)}` }));
  const row2 = dlStrip(
    dlTile("Total AI revenue", fmtMoney(m.total), { caption: "minutes + telephony + plan fees" }),
    dlTile("AI minutes revenue", fmtMoney(m.ai_minutes), { caption: "per-minute at plan rate" }),
    dlTile("Telephony on AI calls", fmtMoney(m.telephony), { caption: "carrier minutes of AI campaign calls" }),
    dlTile("Plan-fee revenue", fmtMoney(m.plan_fees), { caption: `${fmtInt(sub.active)} active · ${fmtMoney(sub.mrr)} MRR` }),
    money ? dlTile("Provider cost", fmtMoney(m.cost), { caption: "AI provider minutes" }) : null,
    money ? dlTile("AI minutes margin", fmtMoney(m.margin), { tone: Number(m.margin) < 0 ? "crit" : "ok", caption: "revenue − provider cost" }) : null);
  const cnt = (n, label, tone) => h("span", { class: "dl-pipe" }, h("span", { class: "badge " + (Number(n) ? tone : "ok") }, fmtInt(n)), label);
  const pipeline = dlCard("Billing pipeline", "Each of these should read 0 — the sweeper bills finished calls and clears them every minute.", null,
    h("div", { class: "card-body dl-pipes" },
      cnt(ov.pipeline.unbilled, "finished calls not billed yet", "warn"),
      cnt(ov.pipeline.stuck, "calls stuck in progress", "err"),
      cnt(ov.pipeline.sync_errors, "agents with a sync error", "err"),
      h("span", { class: "muted small dl-pipe-n" }, `Next plan renewal: ${sub.next_bill_at ? fmtDate(sub.next_bill_at) : "—"} · ${fmtInt(sub.suspended)} suspended`)));
  const plans = dlCard("AI plans", "Monthly fee + per-minute rate + an included-minute bundle.", h("a", { class: "btn small", href: dlPlansHref() }, "Manage →"),
    table([
      { label: "Plan", render: (r) => h("span", {}, h("b", {}, r.name), r.status === "disabled" ? h("span", { class: "badge nodot dl-gapl" }, "Disabled") : null) },
      { label: "Monthly", render: (r) => fmtMoney(r.monthly_fee) },
      { label: "Per-min", render: (r) => fmtRate(r.per_min_rate) },
      { label: "Included", num: true, render: (r) => `${fmtInt(r.included_minutes)}m` },
      { label: "Concurrent", render: (r) => dlConc(r.max_concurrent) },
      { label: "Subscribers", num: true, render: (r) => fmtInt(r.subscribers) },
    ], ov.plans, { plain: true, emptyTitle: "No plans yet — create one, then assign customers.", emptyText: "",
      emptyAction: edit ? h("a", { class: "btn small", href: dlPlansHref() }, icon("plus"), "New plan") : null, onRow: () => { location.hash = dlPlansHref(); } }));
  const byAgent = dlCard("By AI agent", null, h("a", { class: "btn small", href: "#/ai-agents" }, "AI agents →"),
    table([
      { label: "Agent", key: "name" }, { label: "Owner", render: (r) => r.owner || dlMuted("House") },
      { label: "Calls", num: true, render: (r) => fmtInt(r.calls) },
      { label: "In / out", num: true, render: (r) => `${fmtInt(r.calls_in)} / ${fmtInt(r.calls_out)}` },
      { label: "Minutes", num: true, render: (r) => dlMin(r.secs) },
      { label: "Revenue", render: (r) => fmtMoney(r.revenue) },
      money ? { label: "Cost", render: (r) => fmtMoney(r.cost) } : null,
      money ? { label: "Margin", num: true, render: (r) => { const x = Number(r.revenue) - Number(r.cost); return h("span", { class: "mono " + (x < 0 ? "bad" : "good") }, fmtMoney(x)); } } : null,
    ].filter(Boolean), ov.agents, { plain: true, emptyTitle: "No AI agents yet", emptyText: "Create one under AI agents.", onRow: () => { location.hash = "#/ai-agents"; } }));
  const recent = dlCard("Recent AI calls", null, h("a", { class: "btn small", href: "#/ai-calls" }, "View all →"),
    table([
      { label: "Started", render: (r) => fmtTime(r.started_at) }, { label: "Agent", key: "agent" }, { label: "Customer", render: (r) => r.customer || "House" },
      { label: "Dir", render: (r) => h("span", { class: "badge nodot" }, r.direction === "in" ? "In" : "Out") },
      { label: "Caller / DID", render: (r) => (r.caller || r.called ? h("span", { class: "mono" }, `${phoneNum(r.caller) || "—"} → ${phoneNum(r.called) || "—"}`) : dlMuted("—")) },
      { label: "Talk", num: true, render: (r) => fmtDur(r.duration) }, { label: "Status", render: (r) => dlBadge(r.status) },
      { label: "Billed", render: (r) => (Number(r.included_min) > 0 && !Number(r.billed) ? h("span", { class: "badge info" }, "Included") : fmtMoney(r.billed, 4)) },
    ], ov.recent, { plain: true, emptyTitle: "No AI calls yet", emptyText: "", onRow: (r) => dlAiCallView(dlStaff(), r.id).catch(() => {}) }));

  const d = cfg.defaults;
  const f = form([
    { type: "heading", label: "Provider" },
    { name: "ai_provider", label: "AI provider", type: "select", options: [["anycall", "Any Call (uses your Any Call API key)"], ["elevenlabs", "ElevenLabs (your own key)"], ["off", "Off — no AI calls"]],
      help: "Any Call: agents live in your Any Call account, answer with Any Call AI voices and are billed by Any Call under your AI plan. New agents use the provider chosen here; existing agents keep theirs." },
    { name: "elevenlabs_api_key", label: "ElevenLabs API key", type: "password", keepSecret: true, placeholder: cfg.has_elevenlabs_api_key ? "Saved — leave empty to keep it" : "Paste the key from elevenlabs.io → Developers → API keys",
      help: "Stored on this server and never shown again. Type - (a dash) to remove it." },
    { name: "elevenlabs_base_url", label: "API address", placeholder: d.elevenlabs_base_url, readonly: cfg.base_url_from_env,
      help: cfg.base_url_from_env ? "Set by ANYCALL_ELEVENLABS_API on this server." : "Leave empty for the default." },
    { name: "elevenlabs_model", label: "Voice model (text to speech)", placeholder: d.elevenlabs_model },
    { name: "elevenlabs_llm", label: "Default AI model for agents", placeholder: d.elevenlabs_llm },
    { name: "ai_default_voice", label: "Default voice", type: "select", options: [["", "ElevenLabs default"]] },
    { name: "ai_sip_host", label: "ElevenLabs SIP address", placeholder: d.ai_sip_host, help: "Where calls to AI agents are sent." },
    { type: "heading", label: "Prices" },
    { name: "ai_sell_per_min", label: `AI sell price / min (${MONEY.code})`, type: "money", help: "Default for new agents, for customers without an AI plan. Charged per started minute." },
    money ? { name: "ai_cost_per_min", label: `AI cost / min (${MONEY.code})`, type: "money", help: "What your AI provider (Any Call or ElevenLabs) charges you per minute, for margin reports." } : null,
    { name: "campaign_fee_per_1k", label: `Campaign fee per 1,000 numbers (${MONEY.code})`, type: "money", help: "Charged per number dialled, on its first attempt. 0 for none." },
    { type: "heading", label: "Customers" },
    { name: "ai_customers", label: "Customers may create AI agents", type: "select", options: [["1", "Yes"], ["0", "No"]] },
    { name: "campaign_customers", label: "Customers may run campaigns", type: "select", options: [["1", "Yes"], ["0", "No"]] },
    { name: "campaign_max_cps", label: "Most calls per second, per campaign", type: "number", nullable: true, placeholder: d.campaign_max_cps },
    { name: "campaign_max_concurrent", label: "Most calls at once, per campaign", type: "number", nullable: true, placeholder: d.campaign_max_concurrent },
    { name: "ivr_voice_chars_day", label: "IVR texts read out a day (characters)", type: "number", nullable: true, placeholder: d.ivr_voice_chars_day, help: "Most characters of new IVR texts the voice reads for all customers together in 24 hours, on your ElevenLabs account. 0 for none." },
    { type: "heading", label: "Web Dialer and call events" },
    { name: "webrtc_ws_url", label: "Browser WebSocket address", placeholder: d.webrtc_ws_url, help: "Leave empty: browsers connect through this panel's own address." },
    { name: "webrtc_asterisk_ws", label: "Asterisk WebSocket address", placeholder: d.webrtc_asterisk_ws },
    { name: "webrtc_ice_servers", label: "STUN / TURN servers", placeholder: "stun:stun.example.com:3478", help: "Space separated. Empty: no STUN, which suits a server with a public address." },
    { name: "dialer_hook_url", label: "Address Asterisk reports call events to", placeholder: d.dialer_hook_url },
  ], { ...cfg, ai_customers: cfg.ai_customers || "1", campaign_customers: cfg.campaign_customers || "1" });
  const voiceSel = f.inputs.ai_default_voice;
  // ElevenLabs-only settings hide while Any Call is the provider
  const acNote = h("div", { class: "note" }, "Any Call AI uses the API key connected in ", h("a", { href: "#/settings?tab=anycall" }, "Settings → Default provider"),
    ". Your Any Call account needs an active AI plan. Campaign calls reach the agents over your trunk to Any Call (host sip.anycallagency.org), from a line of the same Any Call account.");
  f.inputs.ai_provider.closest(".field").after(acNote);
  const elOnly = ["elevenlabs_api_key", "elevenlabs_base_url", "elevenlabs_model", "elevenlabs_llm", "ai_sip_host"];
  const prov = () => f.inputs.ai_provider.value;
  const keyOK = () => (prov() === "anycall" ? cfg.has_anycall_key : cfg.has_elevenlabs_api_key);
  const paintProv = () => {
    const ac = prov() === "anycall";
    elOnly.forEach((k) => { const el = f.inputs[k] && f.inputs[k].closest(".field"); if (el) el.hidden = ac; });
    acNote.hidden = !ac;
  };
  const result = h("div", { class: "dl-test muted small" });
  const voices = h("div", { class: "muted small" });
  const loadVoices = async (fresh) => {
    if (!keyOK() || prov() === "off") { voices.replaceChildren(); return; }
    try {
      const res = await GET(`ai/voices?provider=${prov()}` + (fresh ? "&fresh=1" : ""));
      voiceSel.replaceChildren(h("option", { value: "" }, `${prov() === "anycall" ? "Any Call" : "ElevenLabs"} default`), ...res.voices.map((v) => h("option", { value: v.id, selected: v.id === cfg.ai_default_voice }, `${v.name}${v.labels && v.labels.accent ? " · " + v.labels.accent : v.category ? " · " + v.category : ""}`)));
      voices.replaceChildren(h("b", {}, `${fmtInt(res.voices.length)} voices`), prov() === "anycall" ? " available in your Any Call account." : " available to this key.");
    } catch (e) { voices.replaceChildren(e.message); }
  };
  f.inputs.ai_provider.addEventListener("change", () => { paintProv(); testBtn.disabled = reloadBtn.disabled = !keyOK() || prov() === "off"; result.replaceChildren(); loadVoices(false); });
  if (cfg.ai_default_voice && !voiceSel.querySelector(`option[value="${CSS.escape(cfg.ai_default_voice)}"]`)) voiceSel.append(h("option", { value: cfg.ai_default_voice, selected: true }, cfg.ai_default_voice));
  if (!edit) f.el.querySelectorAll("input,select,textarea").forEach((x) => { x.disabled = true; });
  const testBtn = h("button", { class: "btn small", type: "button", disabled: !keyOK() || prov() === "off", onclick: busy(async () => {
    if (prov() !== (cfg.ai_provider || "elevenlabs")) { result.replaceChildren(h("span", { class: "badge warn" }, "Save first"), " Save the new provider, then test it."); return; }
    result.textContent = "Checking the key…";
    try {
      const r = await api("POST", "ai/test");
      if (r.provider === "anycall") {
        result.replaceChildren(h("span", { class: "badge " + (r.plan_active ? "ok" : "warn") }, r.plan_active ? "Any Call AI ready" : "No active AI plan"),
          ` AI plan ${r.tier || "—"}${r.plan && r.plan.per_min_rate ? " · " + Number(r.plan.per_min_rate).toFixed(4) + " " + (r.plan.currency || "USD") + " / min" : ""} · ${fmtInt(r.agents)} agents · ${fmtInt(r.voices)} voices in your Any Call account.`,
          r.plan_active ? null : " Subscribe to an AI plan in your Any Call portal (AI → Plans) before agents can take calls.");
      } else {
        result.replaceChildren(h("span", { class: "badge ok" }, "Key works"), ` Plan ${r.tier || "—"} · ${fmtInt(r.characters_used)} of ${fmtInt(r.characters_limit)} characters used this month.`);
      }
    } catch (e) { result.replaceChildren(h("span", { class: "badge err" }, "Key refused"), " " + e.message); throw e; }
  }) }, "Test the key");
  const reloadBtn = h("button", { class: "btn small", type: "button", disabled: !keyOK() || prov() === "off", onclick: busy(() => loadVoices(true)) }, "Reload voices");
  const saveBtn = edit ? h("button", { class: "btn primary small", type: "button", onclick: busy(async () => {
    const v = f.read();
    for (const key of ["campaign_max_cps", "campaign_max_concurrent", "ivr_voice_chars_day"]) v[key] = v[key] == null ? "" : String(v[key]);
    await run(() => api("PUT", "ai/setup", v), "AI settings saved.");
    root.replaceChildren(); pageAiSetup(root);
  }) }, "Save") : null;
  paintProv();
  const provider = dlCard("AI provider", "Who runs your AI agents: Any Call (with your Any Call API key) or ElevenLabs (with your own key). Calls to agents go over SIP.",
    h("span", { class: "dl-row" }, testBtn, reloadBtn, saveBtn),
    h("div", { class: "card-body" }, result, voices, f.el));
  root.replaceChildren(h("div", { class: "dl-stack dl-page" }, row1, row2, pipeline, plans, byAgent, recent, provider));
  loadVoices(false);
}
