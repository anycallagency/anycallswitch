/* Any Call Switch staff panel. Plain JavaScript, no build step. Helpers live in core.js. */
"use strict";

const state = { me: null, timers: [], lk: null };
setMoneyStyle("code", "USD"); // staff panel: "1020.43 USD", times "2026-12-26 03:20:28"
const api = makeApi("/api/", {
  unauthorized: () => { state.me = null; renderSignIn(); },
  skip401: (p) => p === "login",
  passwordChange: () => renderChangePassword(true),
});
const GET = (p) => api("GET", p);
// the switch's currency and time zone (Settings → General)
function useBrandUnits(b) { setMoneyStyle("code", b.currency || "USD"); setZone(b.timezone); }
function clearTimers() { state.timers.forEach(clearInterval); state.timers = []; }
function every(ms, fn) { state.timers.push(setInterval(fn, ms)); }
const can = (screen, level = "view") => {
  const p = state.me?.permissions?.[screen] || "none";
  return level === "view" ? p === "view" || p === "edit" : p === "edit";
};
const hidePrices = () => !!state.me?.hide_prices;
async function lookups(force) {
  if (!state.lk || force) state.lk = await GET("lookups");
  return state.lk;
}
const nameIn = (list, id) => ((list || []).find((r) => r.id === id) || {}).name || (id ? `#${id}` : "—");
// the customer of a money, sales or call record: a link, or only the name once the customer is deleted
const custLink = (r, cls) => (r.customer_deleted || !r.customer_id ? h("b", {}, r.customer)
  : h("a", { class: cls || null, href: `#/customers?id=${r.customer_id}` }, cls ? h("b", {}, r.customer) : r.customer));
const custName = (id) => ((state.lk.customers || []).some((c) => c.id === id) ? nameIn(state.lk.customers, id) : nameIn(state.lk.deleted_customers, id));
const opts = (list, empty) => [...(empty ? [["", empty]] : []), ...(list || []).map((r) => [r.id, r.name])];

// ------------------------------------------------------------------ navigation
const NAV = [
  { group: "Overview" },
  { path: "dashboard", label: "Dashboard", screen: "dashboard", page: pageDashboard },
  { path: "dialer", label: "Web Dialer", screen: "dialer", page: pageDialer },
  { path: "live", label: "Live Calls", screen: "live", page: pageLive },
  { path: "app-users", label: "App users", screen: "customers", page: pageAppUsers },
  { group: "Clients" },
  { path: "customers", label: "Customers", screen: "customers", page: pageCustomers },
  { path: "sip", label: "SIP Users", screen: "sip", page: pageSip },
  // Resellers removed from the menu; clients.js keeps the page code
  { group: "Numbers" },
  { path: "numbers-overview", label: "Overview", screen: "numbers", page: pageNumbersOverview },
  { path: "numbers", label: "Inventory", screen: "numbers", page: pageNumbers },
  { path: "number-providers", label: "Provider", screen: "numbers", page: pageNumberProviders },
  { path: "number-pricing", label: "Custom pricing", screen: "numbers", page: pageNumberPricing },
  { path: "ivr", label: "IVR", screen: "numbers", page: pageIvr },
  { path: "voicemail", label: "Voicemail", screen: "numbers", page: pageVoicemail },
  { path: "kyc", label: "KYC Review", screen: "numbers", page: pageKyc },
  { group: "AI" },
  { path: "ai-setup", label: "AI Setup", screen: "ai", page: pageAiSetup },
  { path: "ai-agents", label: "AI agents", screen: "ai", page: pageAiAgents },
  ...(typeof pageAiPlans === "function" ? [{ path: "ai-plans", label: "AI plans", screen: "ai", page: pageAiPlans }] : []),
  { path: "campaigns", label: "P1 Campaigns", screen: "ai", page: pageCampaigns },
  { path: "contact-lists", label: "Contact lists", screen: "ai", page: pageContactLists },
  { path: "ai-calls", label: "AI call log", screen: "ai", page: pageAiCalls },
  { group: "SMS" },
  { path: "sms-overview", label: "Overview", screen: "messaging", page: pageSmsOverview },
  { path: "sms", label: "Messages", screen: "messaging", page: pageSms },
  { path: "sms-providers", label: "SMS Providers", screen: "messaging", page: pageSmsProviders },
  { path: "sms-prices", label: "Sell prices", screen: "messaging", page: pageSmsPrices },
  { path: "sms-routing", label: "Routing", screen: "messaging", page: pageSmsRouting },
  { path: "sms-senders", label: "Sender names", screen: "messaging", page: pageSmsSenders },
  { path: "sms-sender-rules", label: "Sender ID by country", screen: "messaging", page: pageSmsSenderRules },
  { path: "sms-numbers", label: "SMS numbers", screen: "messaging", page: pageSmsNumbers },
  { path: "sms-bulk", label: "Bulk sends", screen: "messaging", page: pageSmsJobs },
  { path: "sms-optouts", label: "Opt-outs", screen: "messaging", page: pageSmsOptouts },
  { path: "sms-settings", label: "Settings", screen: "messaging", page: pageSmsSettings },
  { group: "eSIM" },
  { path: "esim-overview", label: "Overview", screen: "messaging", page: pageEsimOverview },
  { path: "esim-packages", label: "Packages", screen: "messaging", page: pageEsimPackages },
  { path: "esim-suppliers", label: "Suppliers", screen: "messaging", page: pageEsimSuppliers },
  { path: "esim-orders", label: "Orders", screen: "messaging", page: pageEsimOrders },
  { group: "Billing" },
  { path: "payments", label: "Payments", screen: "billing", page: pagePayments },
  { path: "refill", label: "Refill", screen: "billing", page: pageRefill },
  { path: "transactions", label: "Transactions", screen: "billing", page: pageInvoices },
  { path: "vouchers", label: "Vouchers", screen: "billing", page: pageVouchers },
  { path: "methods", label: "Payment Method", screen: "billing", page: pageMethods },
  { group: "Rates" },
  { path: "plans", label: "Plans", screen: "plans", page: pagePlans },
  { path: "prefix-rates", label: "Prefix Rates", screen: "plans", page: pagePrefixRates },
  { path: "destinations", label: "Prefix Dictionary", screen: "plans", page: pageDestinations },
  { path: "surcharges", label: "Surcharges", screen: "plans", page: pageSurcharges },
  { group: "Import" },
  { path: "import-rates", label: "Import Rates", screen: "plans", page: pageImportRates },
  { path: "import-surcharges", label: "Import Surcharges", screen: "plans", page: pageImportSurcharges },
  { path: "import-lerg", label: "Import Jurisdiction (LERG)", screen: "plans", page: pageImportLerg },
  { path: "import-jobs", label: "Import Jobs", screen: "plans", page: pageImportJobs },
  { path: "import-history", label: "Import History", screen: "plans", page: pageImportHistory },
  { path: "import-rejected", label: "Rejected Rows", screen: "plans", page: pageRejectedRows },
  { group: "Routes" },
  { path: "routes", label: "Trunk Groups", screen: "routes", page: pageRoutes },
  { path: "carriers", label: "Trunks", screen: "carriers", page: pageCarriers },
  { path: "providers", label: "Providers", screen: "carriers", page: pageProviders, prices: true },
  { path: "provider-rates", label: "Provider Rates", screen: "carriers", page: pageProviderRates, prices: true },
  { path: "provider-refill", label: "Provider Refill", screen: "carriers", page: pageProviderRefill, prices: true },
  { group: "Reports" },
  { path: "reports", label: "Summary", screen: "reports", page: pageReports },
  { path: "cdrs", label: "CDR", screen: "cdrs", page: pageCdrs },
  { path: "cdr-failed", label: "Failed Calls", screen: "cdrs", page: pageCdrFailed },
  { path: "cdr-blocked", label: "Blocked Calls", screen: "cdrs", page: pageCdrBlocked },
  { path: "carrier-health", label: "Carrier Health", screen: "reports", page: pageCarrierHealth, prices: true },
  { group: "Security" },
  { path: "cid-blocklist", label: "Caller ID Blocklist", screen: "security", page: pageCidBlock },
  { path: "cid-allowlist", label: "Caller ID Allowlist", screen: "security", page: pageCidAllow },
  { path: "calling-blocklist", label: "Calling Number Blocklist", screen: "security", page: pageCallingBlock },
  { path: "npanxx-allowlist", label: "NPA-NXX Allowlist", screen: "security", page: pageNpaAllow },
  { path: "npanxx-blocklist", label: "NPA-NXX Blocklist", screen: "security", page: pageNpaBlock },
  { path: "cid-pool", label: "Random Caller ID Pool", screen: "security", page: pageCidPool },
  { path: "cid-pools", label: "Caller ID Pools", screen: "security", page: pageCidPools },
  { group: "Account Security" },
  { path: "acct-security", label: "Overview", screen: "security", page: pageAcctSecurity },
  { path: "acct-activity", label: "Activity Log", screen: "security", page: pageAcctActivity },
  { path: "acct-devices", label: "Login Devices", screen: "security", page: pageAcctDevices },
  { group: "Security Groups" },
  { path: "grp-cid-blocklist", label: "Caller ID Blocklist Groups", screen: "security", page: pageGrpCidBlock },
  { path: "grp-cid-allowlist", label: "Caller ID Allowlist Groups", screen: "security", page: pageGrpCidAllow },
  { path: "grp-calling-blocklist", label: "Calling Number Blocklist Groups", screen: "security", page: pageGrpCallingBlock },
  { path: "grp-npanxx-allowlist", label: "NPA-NXX Allowlist Groups", screen: "security", page: pageGrpNpaAllow },
  { path: "grp-npanxx-blocklist", label: "NPA-NXX Blocklist Groups", screen: "security", page: pageGrpNpaBlock },
  { group: "STIR/SHAKEN" },
  { path: "stir", label: "Overview", screen: "stir", page: pageStirOverview },
  { path: "stir-certs", label: "Certificates", screen: "stir", page: pageStirCerts },
  { path: "stir-keys", label: "Private Keys", screen: "stir", page: pageStirKeys },
  { path: "stir-identity", label: "Identity", screen: "stir", page: pageStirIdentity },
  { path: "stir-verify", label: "Identity Verification", screen: "stir", page: pageStirVerify },
  { path: "stir-tn", label: "TN / Attestation", screen: "stir", page: pageStirTn },
  { group: "Support" },
  { path: "tickets", label: "Tickets", screen: "support", page: pageTickets },
  { group: "System" },
  { path: "health", label: "System Health", screen: "dashboard", page: pageHealth },
  { path: "servers", label: "Servers & IPs", screen: "system", page: pageServers },
  { path: "access", label: "Access control", screen: "staff", page: pageAccessControl },
  { path: "security-center", label: "Security Center", screen: "system", page: pageSecurityCenter },
  { path: "abuse-reports", label: "Abuse Reports", screen: "system", page: pageAbuseReports },
  { path: "deletion-requests", label: "Deletion requests", screen: "system", page: pageDeletionRequests },
  { path: "settings", label: "Settings", screen: "settings", page: pageSettings },
  { path: "announcements", label: "Announcements", screen: "system", page: pageAnnouncements },
  { path: "promotions", label: "Promotions", screen: "system", page: pagePromotions },
  { path: "branding", label: "Branding", screen: "system", page: pageBranding },
  { path: "mail", label: "Mail", screen: "system", page: pageMail },
  { path: "email-templates", label: "Email templates", screen: "system", page: pageEmailTemplates },
  { path: "lead-promo", label: "Lead Promo Email", screen: "system", page: pageLeadPromo },
  { path: "telegram", label: "Telegram", screen: "system", page: pageTelegram },
  { path: "recordings", label: "Recordings", screen: "system", page: pageRecordings },
  { path: "events", label: "System Events", screen: "system", page: pageSystemEvents },
  { path: "audit", label: "Audit Log", screen: "staff", page: pageAudit },
  { path: "staff", label: "Administrators", screen: "staff", page: pageStaff },
  { path: "backups", label: "Backup", screen: "settings", page: pageBackups },
];
const allowedNav = () => {
  const items = NAV.filter((n) => n.group || (can(n.screen) && !(n.prices && hidePrices())));
  return items.filter((n, i) => !n.group || (items[i + 1] && !items[i + 1].group));
};
function currentPath() { return (location.hash.replace(/^#\/?/, "") || "dashboard").split("?")[0]; }
function hashParam(k) { return new URLSearchParams(location.hash.split("?")[1] || "").get(k); }
window.addEventListener("hashchange", () => state.me && !state.me.must_change_password && renderShell());

async function boot() {
  try { state.brand = await (await fetch("/api/brand")).json(); applyBrand(state.brand); useBrandUnits(state.brand); } catch { /* defaults */ }
  acsTranslate.setEnabled(state.brand?.translate);
  if (themePreset().id !== "amber") applyThemePreset();
  try {
    state.me = await GET("me");
    if (state.me.must_change_password) return renderChangePassword(true);
    renderShell();
  } catch { if (!state.me) renderSignIn(); }
}
function setApp(...nodes) { document.getElementById("app").replaceChildren(...nodes); }

// ------------------------------------------------------------------ sign in
function renderSignIn() {
  clearTimers();
  if (window.acsNews) window.acsNews.unmount();
  document.querySelectorAll(".scrim, .dialog").forEach((el) => el.remove());
  const err = h("div", { class: "err", role: "alert" });
  const user = h("input", { type: "text", name: "username", autocomplete: "username", autocapitalize: "none", spellcheck: "false", required: true, autofocus: true });
  const pass = h("input", { type: "password", name: "password", autocomplete: "current-password", required: true });
  const btn = h("button", { class: "btn primary signin-go", type: "submit" }, "Sign in");
  const b = state.brand || {};
  const name = b.name || "Any Call Switch";
  const brand = h("span", { class: "signin-brand" }, b.logo_url ? h("img", { src: b.logo_url, alt: "", width: 32, height: 32, class: "brand-logo" }) : signalMark(32),
    h("b", {}, name, h("small", {}, "Staff panel")));
  const form = h("form", {
    class: "signin-box",
    onsubmit: async (e) => {
      e.preventDefault(); err.textContent = ""; btn.disabled = true; btn.textContent = "Signing in…";
      try {
        state.me = await api("POST", "login", { username: user.value.trim(), password: pass.value });
        state.lk = null;
        if (state.me.must_change_password) renderChangePassword(true); else renderShell();
      } catch (x) { err.textContent = x.message; btn.disabled = false; btn.textContent = "Sign in"; pass.select(); }
    },
  },
    h("h1", {}, "Sign in to the panel"),
    h("p", { class: "muted" }, "Use your staff account. A new install starts with the user root."),
    h("label", { class: "field" }, h("span", {}, "Username"), user),
    passwordField("Password", pass),
    btn, err,
    h("p", { class: "signin-alt" }, "Customers sign in at ", h("a", { href: "/portal" }, "the customer portal"), "."));
  setApp(signinPage({
    brand,
    tools: h("div", { class: "signin-tools" }, acsTranslate.button(), themePicker()),
    title: "Every call, priced while it is talking.",
    text: "Outbound and inbound calls, numbers, SMS and eSIM in one panel. A call ends before it costs more than the customer has.",
    form,
    foot: b.version ? "Open-source switch, version " + String(b.version).replace(/^v/, "") : "Open-source switch",
  }));
}

function renderChangePassword(forced) {
  clearTimers();
  document.querySelectorAll(".scrim, .dialog").forEach((el) => el.remove());
  const err = h("div", { class: "err", role: "alert" });
  const cur = h("input", { type: "password", autocomplete: "current-password", required: true });
  const nw = h("input", { type: "password", autocomplete: "new-password", required: true, minlength: 10 });
  const nw2 = h("input", { type: "password", autocomplete: "new-password", required: true, minlength: 10 });
  const btn = h("button", { class: "btn primary signin-go", type: "submit" }, "Save new password");
  const b = state.brand || {};
  setApp(signinPage({
    brand: h("span", { class: "signin-brand" }, b.logo_url ? h("img", { src: b.logo_url, alt: "", width: 32, height: 32, class: "brand-logo" }) : signalMark(32),
      h("b", {}, b.name || "Any Call Switch", h("small", {}, "Staff panel"))),
    title: forced ? "First, a password only you know." : "Change your password.",
    text: "Pick at least 10 characters. Your other sessions are signed out when you save.",
    form:
      h("form", {
        class: "signin-box",
        onsubmit: async (e) => {
          e.preventDefault(); err.textContent = "";
          if (nw.value !== nw2.value) { err.textContent = "The two new passwords are different."; return; }
          btn.disabled = true;
          try {
            await api("POST", "password", { current: cur.value, new: nw.value });
            state.me = await GET("me");
            toast("Password changed.");
            renderShell();
          } catch (x) { err.textContent = x.message; btn.disabled = false; }
        },
      },
        h("h1", {}, forced ? "Set your password" : "Change password"),
        passwordField("Current password", cur),
        passwordField("New password", nw, "At least 10 characters."),
        passwordField("New password again", nw2),
        btn, err,
        forced ? h("button", { class: "btn", type: "button", onclick: signOut }, "Sign out")
          : h("button", { class: "btn", type: "button", onclick: () => renderShell() }, "Cancel")),
  }));
}
async function signOut() { await api("POST", "logout").catch(() => {}); state.me = null; state.lk = null; renderSignIn(); }

// ------------------------------------------------------------------ shell
// One line under each page title, in plain words (Any Call's own page descriptions).
const GRP_DESC = "Groups are attached to plans. Entries join a group from the list screen; deleting a group detaches it from every plan that uses it.";
/* Page titles where the live screens differ from the menu label (several groups have an "Overview"). */
const TITLE = {
  "app-users": "App users", "numbers-overview": "Numbers Overview", numbers: "Numbers", "number-providers": "Providers", kyc: "Number KYC",
  "sms-overview": "SMS Overview", sms: "Message log", "sms-providers": "Providers", "esim-packages": "eSIM packages", "esim-orders": "eSIM orders",
  "sms-prices": "SMS sell prices", "sms-routing": "SMS routing", "sms-senders": "Sender names", "sms-sender-rules": "Sender ID by country", "sms-numbers": "SMS numbers",
  "sms-bulk": "Bulk sends", "sms-optouts": "Opt-outs", "sms-settings": "SMS Settings", "esim-overview": "eSIM Overview", "esim-suppliers": "eSIM suppliers",
  "acct-security": "Account Security", stir: "STIR/SHAKEN", tickets: "Support desk", "deletion-requests": "Account deletion requests",
};
const pageTitleOf = (r) => TITLE[r.path] || r.label;
const DESC = {
  dashboard: "Live figures from the switch and the database. A tile reading “Not available” means the value could not be read — it is never shown as a zero.",
  dialer: "Place a call from the browser through any SIP account, to test a route or reach a customer.",
  live: "Calls in progress on the switch. One row per call, including the carrier leg.",
  "app-users": "Everyone on the apps: Windows, iOS and Android. One row per customer per platform, with the account each one belongs to.",
  customers: "The plan set here is what the switch bills from, for this customer and every SIP account it owns.",
  sip: "SIP accounts: password or IP sign-in, caller ID and limits. Saving rewrites the phone configuration and reloads it.",
  resellers: "Businesses that resell capacity under their own brand. Each reseller has its own admin login, client base and rate deck.",
  numbers: "All numbers across providers, with lifecycle, owner and where calls go. Numbers are stocked under a provider.",
  "number-providers": "Inbound traffic and cost per number provider — what holders are charged against what the provider costs you.",
  "number-pricing": "Per-customer number prices — the highest priority, above the number's own price and the provider default.",
  ivr: "Voice menus for incoming numbers: what callers hear, which keys they can press and where their calls go.",
  voicemail: "Messages callers left in the IVRs of your customers.",
  kyc: "Identity documents customers sent for numbers that need them. Approve or refuse each one.",
  "ai-setup": "The voice AI provider and its API key. ElevenLabs is the default provider.",
  "ai-agents": "AI agents a number can forward to — they answer the call and the owner is billed per minute.",
  campaigns: "Outbound dialer — dial a list and connect answered calls to an agent or a menu. Billed through the owner's plan.",
  "contact-lists": "Reusable lists of contacts for outbound campaigns. Create a list, paste contacts, then pick it on a campaign.",
  "ai-calls": "AI agent calls across all customers, with transcript, recording and cost.",
  sms: "Every SMS sent and received, with price and status.",
  "sms-providers": "SMS suppliers, the countries they route and what customers pay per message.",
  "esim-packages": "Data plans you sell and the supplier each one comes from.",
  "esim-orders": "eSIMs customers bought, with activation details and status.",
  payments: "Card and wallet top-ups. A balance is credited only by a verified provider callback or an approval here — this screen never invents a payment.",
  refill: "Money arriving against an account. A refill states the exact balance before and after, and only then moves it.",
  transactions: "The billing ledger. Every movement carries the balance after it, so a balance can always be explained by the rows that produced it.",
  vouchers: "Prepaid codes customers can redeem for credit.",
  methods: "Payment routes a customer can top up through, with limits and fees. Gateway secrets are never shown on this page.",
  plans: "Plans are shared between customers — a change here applies to every customer assigned to the plan.",
  "prefix-rates": "Selling prices by prefix, per plan. The longest matching prefix wins.",
  destinations: "Prefix to country and network names, used on rates, CDRs and reports.",
  surcharges: "Amounts added to the termination rate, chosen by where the call came from.",
  "import-rates": "Upload a carrier rate file, check how it is read, then publish it. The whole file is validated before anything is written.",
  "import-surcharges": "Upload origination surcharges. A surcharge adds to a termination rate — it never replaces one.",
  "import-lerg": "The NPA-NXX to state table that intrastate and interstate rates are decided from.",
  "import-jobs": "Rate files are imported in the background, not by the upload. This is what each import is doing.",
  "import-history": "Every rate import on this switch, with what it produced and whether it can still be undone.",
  "import-rejected": "Every row an import refused, with the exact reason and the original line kept as it was.",
  routes: "A trunk group is a route: it owns the trunk order and the selection mode a plan's calls use.",
  carriers: "Carrier interconnects. Creating or editing one rewrites the trunk configuration and reloads it.",
  providers: "The carriers you buy minutes from. Each trunk belongs to a provider.",
  "provider-rates": "What each provider charges you, by prefix.",
  "provider-refill": "What each provider has been used for and paid, and where you record a payment or a correction. Accounting only — it never blocks a call.",
  reports: "Totals by day, customer, trunk and destination, for any date range.",
  cdrs: "Rated calls as the switch wrote them. All customers.",
  "carrier-health": "Answer rate, call length and failures per trunk.",
  stir: "Signing and verification as the switch is configured. What signs a call is the trunk, the certificate and the number table together.",
  "stir-certs": "Certificates used to sign outbound calls, with their expiry.",
  "stir-keys": "Signing keys behind the certificates. Key material is never sent to this page — only file details and which certificate each key pairs with.",
  "stir-identity": "Build a signed identity for a test call and see exactly what the switch produced.",
  "stir-verify": "Results of signature checks on incoming calls, and the authorities whose signers are believed.",
  "stir-tn": "Which numbers sign, and at which attestation level.",
  tickets: "Call-issue tickets from customers.",
  health: "Server resources and service status. Refreshes every 10 seconds.",
  servers: "Every server and IP address this switch uses, and what each one is for.",
  access: "Staff and the roles that decide what each one can see and change.",
  "security-center": "Block an address or range — everything, the panel only, or one port.",
  "abuse-reports": "Abuse complaints sent through the public form, and what was done about each one.",
  "deletion-requests": "Requests to delete an account and its data.",
  settings: "Platform defaults, alarms and email. Changes apply to new calls at once.",
  announcements: "Post a news card to customers. It shows in their portal's News widget.",
  promotions: "Promo codes customers redeem for bonus credit, and the signup bonus for new customers.",
  branding: "The name and mark this panel and the portal show. Saved changes appear on the next page load.",
  mail: "The mail server used for receipts, alerts and password emails.",
  "email-templates": "The text of every email the switch sends.",
  "lead-promo": "The promotional email sent to new leads.",
  telegram: "The Telegram bot that sends alerts: its token, the chats it writes to and a test message.",
  recordings: "Call recording, how long recordings are kept and when to warn on disk.",
  events: "Events derived from live system state. Read only.",
  audit: "Append-only. Who changed what, and when — rows cannot be edited or removed from this panel.",
  staff: "Staff accounts that can sign in to this panel. A customer can never be created here.",
  backups: "Database copies, made every day, with download and delete.",
};
const GROUP_ICON = { Overview: "l-dash", Clients: "l-users", Numbers: "l-phone", AI: "l-bot", SMS: "l-msg", eSIM: "l-sim", Billing: "l-wallet", Rates: "l-receipt",
  Import: "l-upload", Routes: "l-route", Reports: "l-fileclock", Security: "l-shield", "Account Security": "l-shieldalert", "Security Groups": "l-listchecks",
  "STIR/SHAKEN": "l-badge", Support: "l-buoy", System: "l-settings" };

// stored UI state: collapsed menu groups (kept across visits) and open page tabs (this browser tab)
const store = {
  get(k, d, ses) { try { return JSON.parse((ses ? sessionStorage : localStorage).getItem(k)) ?? d; } catch { return d; } },
  set(k, v, ses) { try { (ses ? sessionStorage : localStorage).setItem(k, JSON.stringify(v)); } catch { /* private mode */ } },
};
// A detail page (a customer, say) names its own tab: setTabLabel("customers?id=4", "Acme").
function setTabLabel(key, label) {
  const tabs = store.get("acs-tabs", [], true);
  const t = tabs.find((x) => x.k === key);
  if (t && label) { t.l = label; store.set("acs-tabs", tabs, true); const a = document.querySelector(`.pagetabs a[data-k="${CSS.escape(key)}"] span`); if (a) a.textContent = label; }
}
const tabKey = (path) => { const id = hashParam("id"); return id ? `${path}?id=${id}` : path; };

function renderShell() {
  clearTimers();
  document.querySelectorAll(".scrim, .dialog, .menu-pop").forEach((el) => el.remove()); // never carry a drawer to another page
  const nav = allowedNav();
  const pages = nav.filter((n) => !n.group);
  if (!pages.length) {
    setApp(h("div", { class: "signin-form full" }, h("div", { class: "empty" }, h("b", {}, "Your account has no screens yet."), "Ask an admin to give your role access.",
      h("p", {}, h("button", { class: "btn", onclick: signOut }, "Sign out")))));
    return;
  }
  const path = currentPath();
  const route = pages.find((n) => n.path === path) || pages[0];
  const brand = state.brand || {};
  const sections = [];
  for (const n of nav) {
    if (n.group) sections.push({ group: n.group, items: [] });
    else if (sections.length) sections[sections.length - 1].items.push(n);
    else sections.push({ group: "", items: [n] });
  }
  const collapsed = new Set(store.get("acs-nav-collapsed", []));
  const liveCount = h("span", { class: "count", hidden: true });
  const liveChip = h("span", { class: "live-chip", title: "Checking the switch…" }, "—");
  const scrim = h("div", { class: "scrim-nav", onclick: () => closeDrawer() });
  const closeDrawer = () => { rail.classList.remove("open"); scrim.classList.remove("open"); };
  const rail = h("aside", { class: "rail", "aria-label": "Navigation" },
    h("a", { class: "brand", href: "#/" + pages[0].path }, brand.logo_url ? h("img", { src: brand.logo_url, alt: "", width: 30, height: 30 }) : signalMark(30),
      h("span", {}, h("b", {}, brand.name || "Any Call Switch"), h("small", {}, "Admin")), liveChip,
      h("button", { class: "drawer-close", type: "button", "aria-label": "Close navigation", onclick: (e) => { e.preventDefault(); closeDrawer(); } }, icon("l-x"))),
    h("nav", { class: "nav", "aria-label": "Main" },
      sections.map((sc) => {
        const open = !collapsed.has(sc.group) || sc.items.includes(route);
        const sec = h("section", { class: open ? "" : "collapsed" });
        const btn = h("button", { class: "nav-group", type: "button", "aria-expanded": String(open), onclick: () => {
          const now = !sec.classList.toggle("collapsed");
          btn.setAttribute("aria-expanded", String(now));
          if (now) collapsed.delete(sc.group); else collapsed.add(sc.group);
          store.set("acs-nav-collapsed", [...collapsed]);
        } }, GROUP_ICON[sc.group] ? icon(GROUP_ICON[sc.group]) : null, sc.group || "Menu", h("span", { class: "n" }, sc.items.length), icon("l-chev"));
        sec.append(btn, h("div", { class: "nav-items" }, sc.items.map((n) => h("a", { href: "#/" + n.path, "aria-current": n === route ? "page" : null, onclick: closeDrawer },
          n.label, n.path === "live" ? liveCount : null))));
        return sec;
      })));

  // header search: jump to any page, or search customers
  const pop = h("div", { class: "hsearch-pop", hidden: true });
  let hits = [], hi = 0;
  const groupOfItem = (n) => (sections.find((sc) => sc.items.includes(n)) || {}).group || "";
  const paintHits = () => {
    const q = search.value.trim().toLowerCase();
    if (!q) { pop.hidden = true; return; }
    hits = pages.filter((n) => `${n.label} ${groupOfItem(n)}`.toLowerCase().includes(q)).slice(0, 8).map((n) => ({ href: "#/" + n.path, label: n.label, group: groupOfItem(n) }));
    if (can("customers")) hits.push({ href: "#/customers?q=" + encodeURIComponent(search.value.trim()), label: `Search customers for “${search.value.trim()}”`, group: "Clients" });
    if (can("cdrs")) hits.push({ href: "#/cdrs?q=" + encodeURIComponent(search.value.trim()), label: `Search calls for “${search.value.trim()}”`, group: "Reports" });
    hi = Math.min(hi, hits.length - 1);
    pop.replaceChildren(...(hits.length ? hits.map((x, i) => h("a", { href: x.href, class: i === hi ? "on" : "", onclick: () => { search.value = ""; pop.hidden = true; } }, x.label, h("small", {}, x.group)))
      : [h("div", { class: "none" }, "No page matches.")]));
    pop.hidden = false;
  };
  const search = h("input", { type: "search", placeholder: "Search customers, trunks…", "aria-label": "Search pages and customers", autocomplete: "off",
    oninput: () => { hi = 0; paintHits(); },
    onblur: () => setTimeout(() => { pop.hidden = true; }, 150),
    onkeydown: (e) => {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); hi = Math.max(0, Math.min(hits.length - 1, hi + (e.key === "ArrowDown" ? 1 : -1))); paintHits(); }
      if (e.key === "Escape") { search.value = ""; pop.hidden = true; search.blur(); }
      if (e.key === "Enter" && hits[hi]) { location.hash = hits[hi].href; search.value = ""; pop.hidden = true; }
    } });

  // status chips: calls on the switch and whether it is healthy (one probe for header, menu and footer)
  const chipLive = h("b", {}, "—");
  const liveSChip = h("a", { class: "schip", href: "#/live", title: "Calls in progress on the switch" }, icon("l-call"), chipLive, "live");
  const healthChip = h("span", { class: "schip dot mute" }, "Status unavailable");
  const themeBtn = h("button", { class: "hbtn", type: "button", "aria-label": "Toggle light or dark", title: "Light or dark", onclick: () => { toggleTheme(); paintTheme(); } });
  const paintTheme = () => themeBtn.replaceChildren(icon(document.documentElement.dataset.theme === "light" ? "l-moon" : "l-sun"));
  paintTheme();
  const bellPip = h("span", { class: "pip", hidden: true });
  const bell = can("settings") ? h("button", { class: "hbtn", type: "button", "aria-label": "Notifications", title: "Alerts sent", onclick: (e) => { e.stopPropagation(); openBell(bellPip); } }, icon("l-bell"), bellPip) : null;
  const initials = (state.me.username || "?").replace(/[^a-z0-9]/gi, "").slice(0, 2) || "?";
  const profile = h("button", { class: "profile", type: "button", "aria-haspopup": "menu", onclick: (e) => { e.stopPropagation(); openUserMenu(); } },
    h("i", { class: "avatar" }, initials), h("span", {}, h("b", {}, state.me.username), h("small", {}, state.me.role_name || state.me.role || "Administrator")));

  // open-page tabs: Home is pinned; every page visited stays open until closed
  const key = tabKey(route.path);
  const home = pages[0];
  let opened = store.get("acs-tabs", [], true).filter((t) => t && t.k);
  if (key !== home.path && !opened.some((t) => t.k === key)) {
    opened.push({ k: key, l: route.label });
    if (opened.length > 12) opened = opened.slice(-12);
    store.set("acs-tabs", opened, true);
  }
  const labelOf = (t) => { const p = pages.find((n) => n.path === t.k); return p ? p.label : t.l; };
  const tabsBar = opened.length ? h("div", { class: "pagetabs", role: "tablist", "aria-label": "Open pages" },
    [{ k: home.path, l: "Home" }, ...opened.filter((t) => t.k !== home.path && (pages.some((n) => n.path === t.k.split("?")[0])))].map((t, i) =>
      h("a", { href: "#/" + t.k, role: "tab", "data-k": t.k, "aria-selected": String(t.k === key), title: "#/" + t.k },
        icon(i === 0 ? "l-home" : "l-monitor"), h("span", {}, i === 0 ? "Home" : labelOf(t)),
        i === 0 ? null : h("i", { role: "button", "aria-label": `Close ${labelOf(t)}`, onclick: (e) => {
          e.preventDefault(); e.stopPropagation();
          const list = store.get("acs-tabs", [], true);
          const at = list.findIndex((x) => x.k === t.k);
          const next = list.filter((x) => x.k !== t.k);
          store.set("acs-tabs", next, true);
          if (t.k === key) location.hash = "#/" + ((next[Math.max(0, at - 1)] || {}).k || home.path);
          else e.target.closest("a").remove();
        } }, icon("l-x"))))) : null;

  const content = h("main", { class: "content" });
  // Licence: calls run only while a valid Any Call API key is connected (Settings → Default provider)
  const licBar = h("div", { class: "lic-bar", role: "alert", hidden: true });
  // read again every minute, so a panel left open shows a key that was disabled or enabled at Any Call
  const showLic = () => GET("license").then((l) => {
    if (l.active) { licBar.hidden = true; return; }
    licBar.replaceChildren(h("b", {}, "Calls are stopped. "), l.reason || "No valid Any Call API key.",
      can("settings") ? [" ", h("a", { href: "#/settings?tab=anycall" }, "Open Settings → Default provider"),
        " · No Any Call account yet? ", h("a", { href: "https://anycallagency.org/signup?ref=SWITCH", target: "_blank", rel: "noopener" }, "Create one free")] : null);
    licBar.hidden = false;
  }).catch(() => {});
  showLic();
  every(60000, showLic);
  const desc = DESC[route.path];
  const head = pageTitle({ title: pageTitleOf(route), sub: desc });
  const upDot = h("a", { class: "up", href: can("system") ? "#/events" : "#/health" }, "Checking…");
  const dbText = h("span", { class: "mono" }, "DB —");
  const navScroll = document.querySelector(".rail .nav")?.scrollTop || 0;
  setApp(h("div", { class: "shell" }, scrim, rail,
    h("div", { class: "main" },
      h("header", { class: "topbar" },
        h("button", { class: "burger", type: "button", "aria-label": "Open navigation", onclick: () => { rail.classList.add("open"); scrim.classList.add("open"); } }, icon("l-menu")),
        h("span", { class: "mobile-brand" }, signalMark(22), h("b", {}, brand.name || "Any Call Switch")),
        h("label", { class: "hsearch" }, icon("l-search"), search, h("kbd", {}, "/"), pop),
        h("div", { class: "flex" }),
        can("dashboard") ? h("div", { class: "hgroup hstatus" }, can("live") ? liveSChip : null, healthChip) : null,
        can("dashboard") ? h("span", { class: "hsep", "aria-hidden": "true" }) : null,
        h("div", { class: "hgroup" }, acsTranslate.button(), themePicker(), themeBtn, bell),
        h("span", { class: "hsep", "aria-hidden": "true" }),
        h("div", { class: "hgroup" }, profile,
          h("button", { class: "hbtn logout", type: "button", "aria-label": "Log out", title: "Log out", onclick: signOut }, icon("l-logout")))),
      tabsBar,
      licBar,
      window.acsNews ? window.acsNews.banner() : null, // Any Call announcements (news-widget.js)
      content,
      h("footer", { class: "statusbar" },
        h("span", { class: "brandname" }, brand.name || "Any Call Switch"), h("span", { class: "mono", title: "Switch version" }, "v" + String(brand.version || "").replace(/^v/, "")),
        can("dashboard") ? [h("span", { class: "sep" }), upDot, dbText] : null,
        h("span", { class: "flex" }),
        can("settings") ? h("a", { href: "#/settings" }, "Settings") : null,
        can("staff") ? h("a", { href: "#/audit" }, "Audit log") : null,
        h("span", {}, `© ${new Date().getFullYear()} ${brand.name || "Any Call Switch"}`))),
    can("dialer") && route.path !== "dialer" ? h("a", { class: "fab-dial", href: "#/dialer", title: "Web Dialer", "aria-label": "Open the Web Dialer",
      // the dialer module may supply a popover; without one the button opens the Web Dialer page
      onclick: (e) => { if (typeof window.openDialerPopover === "function") { e.preventDefault(); window.openDialerPopover(e.currentTarget); } } }, icon("l-call")) : null));
  rail.querySelector(".nav").scrollTop = navScroll;
  if (window.acsNews) window.acsNews.mount(); // floating "Any Call updates" window (news-widget.js)
  const pageRoot = h("div", { class: "page" });
  content.append(head, pageRoot);
  state.head = head; state.pageRoot = pageRoot;
  if (can("dashboard")) {
    const tick = async () => {
      try {
        const st = await GET("stats?hours=1");
        const n = st.live, sts = st.status || {};
        chipLive.textContent = fmtInt(n);
        liveCount.textContent = n; liveCount.hidden = !n;
        const up = !!sts.ami_connected;
        liveChip.className = "live-chip" + (up ? " on" : ""); liveChip.textContent = up ? "LIVE" : "—";
        liveChip.title = up ? "The switch is answering" : "The Asterisk manager is not connected";
        const ok = sts.db_ok && up;
        healthChip.className = "schip dot " + (ok ? "ok" : !sts.db_ok ? "crit" : sts.ami_configured ? "crit" : "warn");
        healthChip.textContent = ok ? "Healthy" : !sts.db_ok ? "Database down" : sts.ami_configured ? "Asterisk down" : "Manager not set";
        upDot.className = "up" + (up ? " on" : ""); upDot.textContent = up ? "Switch up" : "Switch down";
        dbText.textContent = sts.db_ok ? `DB ${sts.db_ms}ms` : "DB unavailable";
      } catch { healthChip.className = "schip dot mute"; healthChip.textContent = "Status unavailable"; }
    };
    tick(); every(10000, tick);
  }
  if (bell) {
    const seen = Number(store.get("acs-bell-seen", 0));
    GET("notifications?limit=20").then((rows) => { const n = rows.filter((r) => r.id > seen).length; bellPip.textContent = n > 9 ? "9+" : n; bellPip.hidden = !n; }).catch(() => {});
  }
  lookups().then(() => route.page(pageRoot)).catch((e) => pageRoot.replaceChildren(h("div", { class: "card empty" }, h("b", {}, "This page could not load."), e.message)));
}
function popAt(pop) {
  document.querySelectorAll(".menu-pop").forEach((el) => el.remove());
  document.body.append(pop);
  setTimeout(() => document.addEventListener("click", function off(e) { if (!pop.contains(e.target)) { pop.remove(); document.removeEventListener("click", off); } }));
}
function openUserMenu() {
  const close = () => pop.remove();
  const pop = h("div", { class: "menu-pop", role: "menu" },
    h("div", { class: "who" }, h("b", {}, state.me.username), h("small", {}, state.me.email || state.me.role_name || state.me.role || "Administrator")),
    h("button", { role: "menuitem", onclick: () => { close(); renderChangePassword(false); } }, icon("l-lock"), "Change password"),
    can("staff") ? h("a", { role: "menuitem", href: "#/staff", onclick: close }, icon("l-user"), "Administrators") : null,
    h("button", { role: "menuitem", onclick: () => { close(); toggleTheme(); renderShell(); } }, icon("l-sun"), "Switch light or dark"),
    h("button", { role: "menuitem", class: "danger", onclick: () => { close(); signOut(); } }, icon("l-logout"), "Log out"));
  popAt(pop);
}
async function openBell(pip) {
  const list = h("div", {}, h("div", { class: "n-row" }, h("small", {}, "Loading…")));
  const pop = h("div", { class: "menu-pop notes-pop", role: "dialog", "aria-label": "Alerts sent" }, h("div", { class: "who" }, h("b", {}, "Alerts sent"), h("small", {}, "Email and Telegram messages the switch sent")), list);
  popAt(pop);
  try {
    const rows = await GET("notifications?limit=20");
    if (rows[0]) store.set("acs-bell-seen", rows[0].id);
    pip.hidden = true;
    list.replaceChildren(...(rows.length ? rows.map((r) => h("div", { class: "n-row" }, h("b", {}, r.subject || r.channel),
      h("small", {}, `${r.channel} to ${r.recipient} · ${fmtTime(r.created_at)}`, r.status !== "sent" ? ` · ${r.status}` : ""))) : [h("div", { class: "n-row" }, h("small", {}, "Nothing sent yet."))]));
  } catch (e) { list.replaceChildren(h("div", { class: "n-row" }, h("small", {}, e.message))); }
}
document.addEventListener("keydown", (e) => {
  if (e.key === "/" && !/INPUT|TEXTAREA|SELECT/.test(document.activeElement?.tagName || "")) {
    const el = document.querySelector(".hsearch input"); if (el) { e.preventDefault(); el.focus(); }
  }
});

// ------------------------------------------------------------------ list page: search, filters, paging, tick boxes, batch change, CSV import
/* listPage(root, cfg): Any Call list screen. KPI strip, then ONE table card: search, filters and quick-filter chips
   (with counts) in its header, the bulk bar, the rows (optional "⋯" menu per row) and the pager.
   Import / Export / New go on the page-title row when the list is the page (cfg.headActions, default: root is the page). */
/* listHash(urlKey): the list's own view of the hash params. With a urlKey ("tickets") every key is stored as
   "tickets.q", "tickets.f", … so a list nested under a title card keeps its filters without clashing with another list. */
function listHash(urlKey) {
  const all = new URLSearchParams(location.hash.split("?")[1] || "");
  const pre = urlKey ? urlKey + "." : "";
  const own = new URLSearchParams();
  for (const [k, v] of all) if (!pre || k.startsWith(pre)) own.set(k.slice(pre.length), v);
  return { get: (k) => own.get(k), has: (k) => own.has(k), key: (k) => pre + k };
}
function writeListHash(urlKey, entries) {
  const [route, qs] = location.hash.split("?");
  const p = new URLSearchParams(qs || "");
  const pre = urlKey ? urlKey + "." : "";
  for (const [k, v] of entries) v ? p.set(pre + k, v) : p.delete(pre + k);
  const next = route + (p.toString() ? "?" + qsText(p) : "");
  if (next !== location.hash) history.replaceState(history.state, "", next);
}
// "1,3" → [1, 3]: facet indexes in the hash ("f=2" from an older link still loads)
const idxList = (v, max) => [...new Set(String(v || "").split(",").map(Number).filter((n) => Number.isInteger(n) && n > 0 && n <= max))].sort((a, b) => a - b);
async function listPage(root, cfg) {
  let offset = 0, q = "";
  let size = cfg.pageSize || Number(store.get("acs-rows", 0)) || 50;
  const sel = new Set();
  const editable = cfg.screen ? can(cfg.screen, "edit") : true;
  const slot = h("div");
  // the list is the page: its filter state lives in the hash, so a reload or Back keeps it
  // the list is the page (not a tab of a record page): cfg.hash overrides
  const isPage = cfg.urlKey ? true : cfg.hash ?? (root === state.pageRoot || (!!state.pageRoot?.contains(root) && !hashParam("id") && !root.closest(".drawer, .dialog")));
  const hp = isPage ? listHash(cfg.urlKey) : new URLSearchParams();
  // filters: [{name, label, options:[[v,l]], title, multi}] — a checkbox list in the Filters panel; several values go
  // to the server as one comma list (plan=3,7). multi:false keeps one filter single-choice.
  const filters = (cfg.filters || []).filter(Boolean).map((f) => {
    const el = h("select", { "aria-label": f.label, onchange: () => { offset = 0; load(); } }, h("option", { value: "" }, f.label), f.options.map(([v, l]) => h("option", { value: v }, l)));
    el.dataset.name = f.name;
    if (f.title) el.dataset.flabel = f.title;
    if (f.multi === false) el.dataset.multi = "0";
    filterDefault(el, "");
    if (hp.get(f.name)) filterSet(el, hp.get(f.name));
    return el;
  });
  // dateRange: true | {from, to} (the parameter names, default from/to) adds From/To to the Filters panel
  const dr = cfg.dateRange ? { from: cfg.dateRange.from || "from", to: cfg.dateRange.to || "to" } : null;
  const dates = dr ? [h("input", { type: "date", "aria-label": "From", onchange: () => { offset = 0; load(); } }), h("input", { type: "date", "aria-label": "To", onchange: () => { offset = 0; load(); } })] : [];
  dates.forEach((el, i) => { filterDefault(el, ""); el.dataset.name = i ? dr.to : dr.from; if (hp.get(el.dataset.name)) el.value = hp.get(el.dataset.name); });
  const file = h("input", { type: "file", accept: ".csv,text/csv", hidden: true, onchange: async () => {
    const fl = file.files[0]; file.value = "";
    if (!fl) return;
    importReport(await uploadCSV(`${cfg.path}/import`, fl, cfg.importQuery || "").catch(() => null)); load();
  } });
  const kpiSlot = h("div", { class: "kgrid kstrip", hidden: true });
  if (!cfg.noSearch) q = hp.get("q") || "";
  // facets: several can be ticked (cfg.facetsMulti:false keeps one). Ticked facets that set the same parameter
  // join into one comma list (status=active,suspended = either); different parameters narrow the list together.
  const nFacets = (cfg.facets || []).length, fMultiOn = cfg.facetsMulti !== false;
  let fset = new Set(idxList(hp.get("f"), nFacets)), counts = null, last = null, seq = 0;
  if (!fMultiOn && fset.size > 1) fset = new Set([[...fset][0]]);
  // facets on different parameters get one labelled group each (f.group, else from the parameter name; the first
  // parameter's group is cfg.facetsLabel), so either value matches inside a group and the groups narrow together
  const fKeys = [...new Set((cfg.facets || []).map((f) => Object.keys(f.params || {})[0]))];
  const facetGroup = (f) => {
    if (f.group) return f.group;
    if (fKeys.length < 2) return null;
    const k = Object.keys(f.params || {})[0] || "";
    if (k === fKeys[0] && cfg.facetsLabel) return cfg.facetsLabel;
    const t = k.replace(/_id$/, "").replace(/_/g, " ");
    return t.charAt(0).toUpperCase() + t.slice(1);
  };
  // Export saves the whole filter, not only the page shown: it walks the list 1,000 rows at a time (50,000 at most)
  const doExport = cfg.noExport ? null : busy(async () => {
    const p = queryParams();
    if (cfg.onExport) return cfg.onExport(p);
    const rows = [];
    for (let off = 0; off < 50000; off += 1000) {
      p.set("limit", "1000"); p.set("offset", String(off));
      const res = await run(() => GET(`${cfg.path}?${qsText(p)}`));
      rows.push(...(res.rows || []));
      if (!res.rows || res.rows.length < 1000 || rows.length >= res.total) break;
    }
    const cols = cfg.columns.filter((c) => c && c.label);
    const text = (c, r) => { const v = c.render ? c.render(r) : r[c.key]; return v instanceof Node ? v.textContent : (v ?? ""); };
    downloadText(`${cfg.path.split("?")[0].replace(/\W+/g, "-")}-${today()}.csv`, [cols.map((c) => csvCell(c.label)).join(","), ...rows.map((r) => cols.map((c) => csvCell(text(c, r))).join(","))].join("\n"));
    toast(`${fmtInt(rows.length)} rows exported.`);
  });
  const actions = [
    cfg.extraButtons ? cfg.extraButtons(() => load()) : null,
    editable && cfg.importHelp ? [h("button", { class: "btn", type: "button", onclick: () => file.click(), title: cfg.importHelp }, icon("l-upload"), "Import"), file] : null,
    editable && cfg.onNew ? h("button", { class: "btn primary", type: "button", onclick: () => cfg.onNew(load) }, icon("plus"), cfg.newLabel) : null,
  ];
  const inHead = (cfg.headActions ?? root === state.pageRoot) && state.head && state.head.setRight && !state.head.hidden;
  if (inHead) state.head.setRight(...actions);
  // the intro replaces the shell's description line when the list is the page (never two description lines)
  if (cfg.intro && inHead && state.head.setSub) state.head.setSub(cfg.intro);
  root.replaceChildren(kpiSlot, cfg.intro && !(inHead && state.head.setSub) ? h("p", { class: "muted intro" }, cfg.intro) : null, slot);
  const baseParams = () => {
    const p = new URLSearchParams({ q, ...(cfg.params || {}) });
    for (const f of [...filters, ...dates]) if (f.value) p.set(f.dataset.name, f.value);
    return p;
  };
  // the filter as the server sees it: search, selects, dates and the chosen facet
  const queryParams = () => {
    const p = baseParams();
    const merged = {};
    for (const i of fset) for (const [k, v] of Object.entries((cfg.facets[i - 1] || {}).params || {})) (merged[k] ||= []).includes(String(v)) || merged[k].push(String(v));
    for (const [k, v] of Object.entries(merged)) p.set(k, v.join(","));
    return p;
  };
  const saveHash = () => {
    if (isPage) writeListHash(cfg.urlKey, [["q", q], ["f", [...fset].sort((a, b) => a - b).join(",")], ...[...filters, ...dates].map((f) => [f.dataset.name, f.value])]);
  };
  const filtered = () => !!(q || fset.size || filters.some((f) => f.value) || dates.some((f) => f.value));
  const countFacets = async () => {
    if (!cfg.facets || cfg.facetCounts === false) return null;
    const one = (extra) => { const p = baseParams(); p.set("limit", "1"); for (const [k, v] of Object.entries(extra || {})) p.set(k, v); return GET(`${cfg.path}?${qsText(p)}`).then((r) => r.total).catch(() => null); };
    return Promise.all([one({}), ...cfg.facets.map((f) => one(f.params))]);
  };
  const paint = (res, error) => {
    const pick = (idx) => { fset = new Set(idx); offset = 0; load(); };
    const chips = !cfg.facets ? null : fMultiOn
      ? cfg.facets.map((f, i) => ({ label: f.label, group: facetGroup(f), count: counts ? counts[i + 1] : null, on: fset.has(i + 1), onClick: () => { const n = new Set(fset); n.has(i + 1) ? n.delete(i + 1) : n.add(i + 1); pick(n); } }))
      : [{ label: "All" }, ...cfg.facets].map((f, i) => ({ label: f.label, count: counts ? counts[i] : null, on: i ? fset.has(i) : !fset.size, onClick: () => pick(i ? [i] : []) }));
    slot.replaceChildren(table(cfg.columns.filter(Boolean), res ? res.rows : null, {
      card: true, error, onRetry: () => load(),
      toolbar: { search: cfg.noSearch ? null : { value: q, placeholder: cfg.searchHint || "Search", onInput: (v) => { q = v; offset = 0; load(true); } },
        filters: filters.length || dates.length ? [...dates, ...filters] : null, chips, filterLabel: cfg.facetsLabel, right: inHead ? null : actions, onRefresh: () => load(), onExport: doExport,
        onChips: cfg.facets && fMultiOn ? (idx) => pick(idx.map((i) => i + 1)) : null, chipsAll: counts ? counts[0] : null },
      columnsKey: cfg.columnsKey === false ? null : (cfg.columnsKey || cfg.path.split("?")[0]), footNote: cfg.footNote,
      actions: cfg.actions ? (r) => cfg.actions(r, load) : null, inlineMax: cfg.inlineMax,
      onRow: cfg.onRow ? (r) => cfg.onRow(r, load) : null, emptyTitle: filtered() ? "Nothing matches those filters" : cfg.emptyTitle,
      emptyText: filtered() ? `${res ? fmtInt(res.total) : 0} rows match. Clear the search or filters to see everything.` : cfg.emptyText,
      emptyAction: filtered() ? h("button", { class: "btn", type: "button", onclick: () => { q = ""; fset = new Set(); offset = 0; [...filters, ...dates].forEach((f) => filterSet(f, "")); load(true); } }, "Clear filters")
        : (editable && cfg.onNew ? h("button", { class: "btn primary", type: "button", onclick: () => cfg.onNew(load) }, icon("plus"), cfg.newLabel) : null),
      rowMenu: cfg.rowMenu ? (r) => cfg.rowMenu(r, load) : null,
      select: editable && cfg.batch ? sel : null, onSelect: () => res && paint(res),
      bulk: editable && cfg.batch ? { actions: [
        cfg.batch.fields?.length ? { label: "Change selected", onClick: () => batchChange() } : null,
        cfg.batch.delete ? { label: "Delete selected", destructive: true, onClick: () => batchDelete() } : null], onClear: () => { sel.clear(); paint(res); } } : null,
      pager: res ? { offset, size, total: res.total, onPage: (o) => { offset = o; load(); }, onSize: cfg.pageSize ? null : (n) => { size = n; offset = 0; store.set("acs-rows", n); load(); } } : null,
    }));
    // keep typing in the search box after a repaint
    const inp = slot.querySelector(".tsearch input");
    if (inp && document.activeElement === document.body && last === "search") { inp.focus(); inp.setSelectionRange(inp.value.length, inp.value.length); }
  };
  async function load(fromSearch) {
    last = fromSearch ? "search" : null;
    const params = queryParams();
    params.set("limit", size); params.set("offset", offset);
    saveHash();
    const my = ++seq;
    let res, cn;
    try { [res, cn] = await Promise.all([GET(`${cfg.path}?${qsText(params)}`), countFacets()]); }
    catch (e) { if (my === seq) paint(null, e); return; }
    if (my !== seq) return; // a newer filter is loading: never paint an older answer over it
    counts = cn;
    if (cfg.onLoaded) cfg.onLoaded(res); // pages with their own summary tiles refresh them with the list
    if (cfg.kpis) {
      const ks = cfg.kpis(res) || [];
      kpiSlot.hidden = !ks.length;
      kpiSlot.replaceChildren(...ks.map((k) => ktile(k.label, k.value, k)));
    }
    paint(res);
  }
  function batchChange() {
    const pick = h("select", {}, cfg.batch.fields.map((f) => h("option", { value: f.name }, f.label)));
    const fslot = h("div");
    let f;
    const repaint = () => { f = form([{ ...cfg.batch.fields.find((x) => x.name === pick.value), required: false }]); fslot.replaceChildren(f.el); };
    pick.onchange = repaint; repaint();
    const close = drawer(`Change ${fmtInt(sel.size)} rows`, h("div", { class: "form" },
      h("label", { class: "field" }, h("span", {}, "Field to change"), pick), fslot,
      h("p", { class: "muted small" }, "Every selected row gets the same value. Changes reach the phone system at once.")), [
      h("button", { class: "btn primary", onclick: busy(async () => {
        const r = await run(() => api("POST", `${cfg.path}/batch`, { ids: [...sel], set: f.read() }));
        toast(`${fmtInt(r.changed)} rows changed.`); close(); load();
      }) }, "Change rows")], { sub: "One field, every selected row." });
  }
  async function batchDelete() {
    if (!await confirmBox(`Delete ${fmtInt(sel.size)} rows?`, cfg.batch.deleteText || "This cannot be undone.", "Delete", true)) return;
    const r = await run(() => api("POST", `${cfg.path}/batch`, { ids: [...sel], delete: true }));
    toast(`${fmtInt(r.changed ?? r.deleted ?? sel.size)} rows deleted.`); sel.clear(); load();
  }
  paint(null);
  await load();
  return load;
}
function importReport(r) {
  if (!r) return;
  if (!r.problems || !r.problems.length) { toast(`${fmtInt(r.added ?? r.imported ?? 0)} rows imported.`); return; }
  drawer("Import finished with problems", h("div", {},
    h("div", { class: "note" }, `${fmtInt(r.added ?? r.imported ?? 0)} rows imported. These rows were skipped:`),
    h("ul", { class: "problems" }, r.problems.slice(0, 200).map((p) => h("li", {}, typeof p === "string" ? p : JSON.stringify(p))))));
}
async function uploadCSV(path, file, query = "") {
  return run(async () => api("POST", `${path}${query}`, await file.text(), true));
}

/* subList: a small editable table inside a drawer tab (caller IDs, rates, notes…). */
async function subList(el, cfg) {
  let q = "";
  const editable = cfg.screen ? can(cfg.screen, "edit") : true;
  const body = h("div");
  const count = h("span", { class: "muted" });
  const mode = cfg.importModes ? h("select", { "aria-label": "Import mode" }, h("option", { value: "merge" }, "Add and update"), h("option", { value: "replace" }, "Replace all")) : null;
  const file = h("input", { type: "file", accept: ".csv,text/csv", hidden: true, onchange: async () => {
    const fl = file.files[0]; file.value = ""; if (!fl) return;
    let query = cfg.importQuery || "";
    if (mode && mode.value === "replace" && !await confirmBox("Replace every row?", "Rows missing from the file are removed.", "Replace", true)) return;
    if (mode) query += (query ? "&" : "?") + "mode=" + mode.value;
    importReport(await uploadCSV(cfg.importPath, fl, query).catch(() => null)); load();
  } });
  const right = [count, editable && cfg.importPath ? [mode, h("button", { class: "btn small", type: "button", onclick: () => file.click() }, icon("l-upload"), "Import CSV"), file] : null,
    editable && cfg.fields ? h("button", { class: "btn small primary", type: "button", onclick: () => edit(null) }, icon("plus"), cfg.newLabel || "Add") : null];
  el.replaceChildren(
    cfg.intro ? h("p", { class: "muted intro" }, cfg.intro) : null,
    cfg.importHelp && editable ? h("p", { class: "muted small" }, cfg.importHelp) : null,
    body);
  const remove = async (r) => {
    if (!await confirmBox(cfg.confirmDelete || "Remove this row?", "This cannot be undone.", "Remove", true)) return;
    await run(() => api("DELETE", `${cfg.path}/${r.id}`), "Removed."); load(); cfg.onChange?.();
  };
  const canEdit = editable && cfg.fields && !cfg.noEdit;
  async function load() {
    const p = new URLSearchParams({ limit: cfg.limit || 200, q, ...cfg.filter });
    let res;
    try { res = await GET(`${cfg.path}?${p}`); }
    catch (e) { body.replaceChildren(table(cfg.columns, null, { card: true, error: e, onRetry: load, toolbar: { right } })); return; }
    count.textContent = `${fmtInt(res.total)} ${cfg.noun || "rows"}`;
    const searchBox = cfg.search ? { value: q, placeholder: cfg.search, onInput: (v) => { q = v; load().then(() => { const i = body.querySelector(".tsearch input"); if (i) { i.focus(); i.setSelectionRange(i.value.length, i.value.length); } }); } } : null;
    body.replaceChildren(table(cfg.columns, res.rows, {
      card: true, toolbar: { search: searchBox, right, onRefresh: () => load() },
      onRow: canEdit ? edit : null, emptyTitle: q ? "Nothing matches that search" : (cfg.emptyTitle || "Nothing here yet."), emptyText: cfg.emptyText,
      rowMenu: editable && (canEdit || !cfg.noDelete) ? (r) => [canEdit ? { label: "Edit", onSelect: () => edit(r) } : null, !cfg.noDelete ? { label: "Remove", destructive: true, onSelect: () => remove(r) } : null] : null,
    }));
  }
  function edit(row) {
    const f = form(cfg.fields, row || cfg.defaults || {});
    const close = drawer(row ? (cfg.editTitle || "Edit") : (cfg.newLabel || "Add"), f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
      const v = { ...f.read(), ...cfg.filter };
      if (row) await run(() => api("PATCH", `${cfg.path}/${row.id}`, v), "Saved.");
      else await run(() => api("POST", cfg.path, v), "Added.");
      close(); load(); cfg.onChange?.();
    }) }, row ? "Save" : (cfg.newLabel || "Add"))]);
  }
  await load();
  return load;
}

// ------------------------------------------------------------------ dashboard (Any Call "Network Operations")
const kgrid = (...tiles) => h("div", { class: "kgrid" }, tiles.filter(Boolean));
const cardHead = (title, right, sub) => h("div", { class: "card-head" }, h("div", {}, h("h2", {}, title), sub ? h("div", { class: "sub" }, sub) : null), h("div", { class: "spacer" }), right || null);
const mono = (v) => h("span", { class: "mono" }, noPlus(v));
const signed = (v, d = 2) => h("span", { class: "num " + (Number(v) < 0 ? "bad" : Number(v) > 0 ? "good" : "") }, fmtMoney(v, d));

async function pageDashboard(root) {
  const [d, st, health] = await Promise.all([
    GET("dashboard"),
    can("live") ? GET("stats?hours=24").catch(() => null) : null,
    !hidePrices() && can("reports") ? GET("reports/carrier-health").catch(() => null) : null,
  ]);
  const money = !hidePrices();
  const t = d.today, m = d.month || {}, dy = d.day || {}, p = d.platform || {};
  const hourly = d.hourly || [];
  const up = p.ami_connected;
  if (state.head) { state.head.querySelector("h1").textContent = "Network Operations"; state.head.setBadges?.(h("span", { class: "badge " + (up ? "ok" : "err") }, up ? "Switch up" : "Switch down")); }
  const samples = (st && st.samples) || [];
  const peakLive = samples.reduce((a, x) => (x.live > a.live ? x : a), { live: 0 });
  const peakCps = samples.reduce((a, x) => Math.max(a, x.cps || 0), 0);
  const peakHour = hourly.reduce((a, x) => (x.attempts > a.attempts ? x : a), { attempts: 0 });
  const att = hourly.map((x) => x.attempts), ans = hourly.map((x) => x.answered), fl = hourly.map((x) => x.failed);
  const liveB = ktile("Active calls", fmtInt(d.live), { href: "#/live", hint: "Calls in progress right now." });
  if (can("live")) every(5000, async () => { try { const n = (await GET("calls/live")).rows.length; liveB.querySelector(".k-val b").textContent = fmtInt(n); } catch { /* */ } });
  const marginTone = (v) => (Number(v) < 0 ? "crit" : "");
  const mLabel = m.label || "this month";
  root.replaceChildren(h("div", { class: "stack" },
    d.counts.pending_payments ? h("a", { class: "banner", href: "#/payments" }, h("b", {}, `${d.counts.pending_payments} payment(s) waiting for approval.`), " Open Payments to approve or reject them.") : null,
    kgrid(
      ktile("Customers", fmtInt(d.counts.customers), { href: "#/customers", caption: d.counts.low_balance ? `${fmtInt(d.counts.low_balance)} below their alert` : "active accounts" }),
      ktile("SIP accounts", fmtInt(d.counts.sip_accounts), { href: "#/sip", caption: "active lines" }),
      liveB,
      ktile("Calls today", fmtInt(t.calls), { spark: att, sparkCls: "amber", caption: peakHour.attempts ? `peak ${fmtInt(peakHour.attempts)} at ${hhmm(peakHour.t)}` : "no calls in 24 hours" }),
      ktile("ASR today", t.calls ? `${t.asr}%` : null, { caption: t.calls ? `ACD ${fmtDur(t.acd)} · ${fmtInt(t.answered)} answered` : null, hint: "Answered calls out of all calls today." })),
    kgrid(
      ktile(`Calls · ${mLabel}`, fmtInt(m.billed_calls), { caption: "Resets on the 1st. Earlier months stay on the CDR and reports." }),
      ktile("Minutes this month", m.minutes, { caption: "billed minutes" }),
      ktile("Revenue this month", fmtMoney(m.revenue), { unit: MONEY.code, caption: "outbound calls" }),
      money ? ktile("Margin this month", fmtMoney(m.margin), { unit: MONEY.code, tone: marginTone(m.margin), caption: "revenue minus carrier cost" }) : null),
    kgrid(
      ktile(`Inbound revenue · ${mLabel}`, fmtMoney(m.inbound_revenue), { unit: MONEY.code, caption: `${fmtInt(m.inbound_calls)} calls ${fmtMoney(m.inbound_charges)} + rentals ${fmtMoney(m.rentals)}` }),
      money ? ktile("Inbound margin this month", fmtMoney(m.inbound_margin), { unit: MONEY.code, tone: marginTone(m.inbound_margin), caption: "inbound revenue minus provider cost" }) : null,
      ktile("Inbound revenue today", fmtMoney(dy.inbound_revenue), { unit: MONEY.code, caption: "incoming-call charges + rentals today" }),
      money ? ktile("Inbound margin today", fmtMoney(dy.inbound_margin), { unit: MONEY.code, tone: marginTone(dy.inbound_margin) }) : null),
    kgrid(
      ktile("Revenue today", fmtMoney(dy.revenue), { unit: MONEY.code }),
      money ? ktile("Carrier cost", fmtMoney(dy.carrier_cost), { unit: MONEY.code }) : null,
      money ? ktile("Margin today", fmtMoney(dy.margin), { unit: MONEY.code, tone: marginTone(dy.margin) }) : null,
      ktile("Answered", fmtInt(t.answered), { spark: ans, caption: "connected today" }),
      ktile("Failed / blocked", fmtInt(Number(t.failed) + Number(dy.blocked || 0)), { spark: fl, sparkCls: "red", tone: t.failed ? "" : "", caption: `${fmtInt(dy.blocked || 0)} blocked by a rule` }),
      ktile("Wallet balance", d.wallet != null ? fmtMoney(d.wallet) : null, { unit: MONEY.code, caption: "active customers' balances" })),
    volumeCard(hourly),
    h("div", { class: "cols-3" },
      h("div", { class: "card" }, cardHead("Top destinations", h("span", { class: "sub" }, "today")),
        (d.destinations || []).length ? h("div", {}, (() => { const max = Math.max(1, ...d.destinations.map((x) => x.calls)); return d.destinations.map((x) =>
          h("div", { class: "bar-row" }, h("b", {}, x.name), h("span", { class: "mono" }, fmtInt(x.calls)), h("div", { class: "track" }, h("i", { style: { width: `${Math.round((x.calls / max) * 100)}%` } })),
            h("small", {}, `${x.minutes} min · ASR ${x.asr}%${money ? ` · ${fmtMoney(x.revenue)}` : ""}`))); })())
          : h("div", { class: "empty" }, h("b", {}, "No calls today."), "Destinations appear here once calls go out.")),
      h("div", { class: "card" }, cardHead("Route health", money && can("reports") ? h("a", { class: "more", href: "#/carrier-health" }, "All trunks") : null),
        health && health.rows.length ? h("div", { class: "health-list" }, health.rows.slice(0, 6).map((c) => {
          const cls = c.health === "bad" ? "bad" : c.health === "watch" ? "warn" : "";
          return h("a", { class: "health-row " + cls, href: "#/carrier-health" }, h("b", {}, c.carrier), h("span", { class: "pct" }, `${c.asr}%`),
            h("div", { class: "bar w-bar" }, h("i", { class: "w" + Math.round(Math.min(100, Number(c.asr)) / 5) * 5 })),
            h("em", {}, `${fmtInt(c.tries)} tries · ${fmtInt(c.answered)} answered · ${c.failed_pct}% failed`));
        })) : h("div", { class: "empty" }, h("b", {}, "No trunk traffic yet."), "Answer rate per trunk shows here after calls go out.")),
      h("div", { class: "card" }, cardHead("Live call stats", h("a", { class: "more", href: "#/live" }, "Live calls")),
        h("div", { class: "kv" },
          h("div", {}, h("span", {}, "In progress now"), mono(fmtInt(d.live))),
          h("div", {}, h("span", {}, "Peak, last 24 hours"), mono(peakLive.live ? `${fmtInt(peakLive.live)} at ${hhmm(peakLive.t)}` : "—")),
          h("div", {}, h("span", {}, "Peak calls per second"), mono(peakCps ? String(peakCps) : "—")),
          h("div", {}, h("span", {}, "Answered today"), mono(fmtInt(t.answered))),
          h("div", {}, h("span", {}, "Billed minutes today"), mono(t.minutes)),
          h("div", {}, h("span", {}, "Average call (ACD)"), mono(t.answered ? fmtDur(t.acd) : "—"))))),
    h("div", { class: "cols-2" },
      h("div", { class: "card" }, cardHead("Revenue by customer", h("span", { class: "sub" }, "today")),
        table([
          { label: "Customer", render: (r) => (r.deleted ? r.name : h("a", { href: `#/customers?id=${r.id}` }, r.name)) },
          { label: "Calls", num: true, render: (r) => fmtInt(r.calls) },
          { label: "Minutes", num: true, render: (r) => r.minutes },
          { label: "Revenue", num: true, render: (r) => fmtMoney(r.revenue) },
        ], d.top, { emptyTitle: "No calls yet today.", emptyText: "Customers appear here once they make calls." })),
      h("div", { class: "card" }, cardHead("Balances at risk", h("span", { class: "badge " + ((d.at_risk || []).some((x) => x.critical) ? "err" : (d.at_risk || []).length ? "warn" : "ok") }, `${(d.at_risk || []).length} negative`)),
        (d.at_risk || []).length ? table([
          { label: "Customer", render: (r) => h("a", { href: `#/customers?id=${r.id}` }, r.name) },
          { label: "Balance", num: true, render: (r) => h("span", { class: r.critical ? "bad" : "" }, fmtMoney(r.balance)) },
          { label: "Limit", num: true, render: (r) => (Number(r.credit_limit) > 0 ? fmtMoney(r.credit_limit) : h("span", { class: "muted" }, "none")) },
          { label: "State", render: (r) => h("span", { class: "badge " + (r.critical ? "err" : "warn") }, r.level) },
        ], d.at_risk) : h("div", { class: "empty" }, "No customer has a negative balance."))),
    h("div", { class: "cols-3" },
      h("div", { class: "card" }, cardHead("Customers", h("a", { class: "more", href: "#/customers" }, "All customers")),
        table([
          { label: "Customer", render: (r) => h("a", { href: `#/customers?id=${r.id}` }, r.name) },
          { label: "Plan", render: (r) => r.plan || h("span", { class: "muted" }, "none") },
          { label: "Balance", num: true, render: (r) => fmtMoney(r.balance) },
          { label: "SIP", num: true, render: (r) => fmtInt(r.sip) },
          { label: "Status", render: (r) => statusBadge(r.status, r.status === "active" ? "Active" : "Suspended") },
        ], d.customers || [], { emptyTitle: "No customers yet." })),
      h("div", { class: "card" }, cardHead("Recent calls", can("cdrs") ? h("a", { class: "more", href: "#/cdrs" }, "CDR") : null),
        table([
          { label: "Time", render: (r) => mono(hms(r.started_at)) },
          { label: "To", render: (r) => mono(r.dst) },
          { label: "Result", render: (r) => statusBadge(r.disposition) },
          { label: "Sec", num: true, render: (r) => fmtInt(r.billsec) },
        ], d.recent_calls || [], { emptyTitle: "No calls yet." })),
      h("div", { class: "card" }, cardHead("Platform"),
        h("div", { class: "kv" },
          h("div", {}, h("span", {}, "Asterisk"), h("span", { class: "badge " + (p.ami_connected ? "ok" : p.ami_configured ? "err" : "") }, p.ami_connected ? "connected" : p.ami_configured ? "down" : "manager not set")),
          h("div", {}, h("span", {}, "Database"), h("span", { class: "badge " + (p.database ? "ok" : "err") }, p.database ? "reachable" : "unreachable")),
          h("div", {}, h("span", {}, "Trunks"), mono(`${fmtInt(p.trunks_active)} / ${fmtInt(p.trunks)}`)),
          h("div", {}, h("span", {}, "Trunk groups"), mono(fmtInt(p.trunk_groups))),
          h("div", {}, h("span", {}, "Plans"), mono(fmtInt(p.plans))),
          d.server && d.server.mem_total_mb ? h("div", {}, h("span", {}, "CPU / memory"), mono(`${Math.min(100, Math.round((d.server.load1 / Math.max(1, d.server.cpus)) * 100))}% / ${Math.round((d.server.mem_used_mb / d.server.mem_total_mb) * 100)}%`)) : null,
          d.server ? h("div", {}, h("span", {}, "Uptime"), h("span", { class: "mono muted" }, fmtAgo(d.server.uptime_seconds || 0))) : null,
          h("div", {}, h("span", {}, "Version"), mono(d.version || "")))))));
}
// volumeChart: 24 hourly groups of three bars — attempts, answered, failed.
/* Call volume, drawn like Any Call's dashboard chart:
   a filled gold area for attempts, a green line for answered, a dashed red line for failed, four quiet grid
   lines and range buttons 1h / 6h / 24h / 7d. 24h comes with the dashboard; the others ask
   /api/dashboard/volume. Drawn at the card's real width so text never scales up on wide screens. */
const VOL_RANGES = [["1h", "Last hour, every 5 minutes"], ["6h", "Last 6 hours, every 15 minutes"], ["24h", "Last 24 hours, by hour"], ["7d", "Last 7 days, every 6 hours"]];
function volumeCard(hourly) {
  let range = "24h", points = hourly, seq = 0;
  const body = h("div", { class: "card-body vchart" });
  const sub = h("div", { class: "sub" }, VOL_RANGES[2][1]);
  const tabs = h("div", { class: "vtabs", role: "tablist", "aria-label": "Time range" });
  const line = (cls, label) => h("span", {}, h("i", { class: cls }), label);
  const paintTabs = () => tabs.replaceChildren(...VOL_RANGES.map(([k]) => h("button", { type: "button", role: "tab", "aria-selected": String(k === range),
    class: k === range ? "on" : "", onclick: () => pick(k) }, k)));
  const draw = () => { const w = Math.round(body.clientWidth - 28); if (w > 50) body.replaceChildren(volumeChart(points, range, w)); };
  async function pick(k) {
    if (k === range) return;
    range = k; paintTabs(); sub.textContent = VOL_RANGES.find((x) => x[0] === k)[1];
    const my = ++seq;
    if (k === "24h") { points = hourly; draw(); return; }
    body.classList.add("loading");
    try {
      const r = await GET("dashboard/volume?range=" + k);
      if (my !== seq) return;
      points = r.points || [];
      draw();
    } catch (e) { if (my === seq) body.replaceChildren(h("div", { class: "empty" }, h("b", {}, "Could not load the chart."), e.message)); }
    finally { if (my === seq) body.classList.remove("loading"); }
  }
  paintTabs();
  const card = h("div", { class: "card vcard" },
    h("div", { class: "card-head" }, h("div", {}, h("h2", {}, "Call volume"), sub), h("div", { class: "spacer" }),
      h("div", { class: "vhead-r" }, h("div", { class: "legend vlegend" }, line("ln-att", "Attempts"), line("ln-ans", "Answered"), line("ln-fail", "Failed")), tabs)),
    body);
  let last = 0;
  const ro = new ResizeObserver(() => { if (!body.isConnected) { ro.disconnect(); return; } const w = body.clientWidth; if (w !== last) { last = w; draw(); } });
  ro.observe(body);
  return card;
}
function volumeChart(points, range, W) {
  const H = 240, pad = { l: 12, r: 12, t: 12, b: 26 };
  const svg = s("svg", { viewBox: `0 0 ${W} ${H}`, width: W, height: H, role: "img", "aria-label": "Call attempts, answered and failed over time" });
  if (!points.length || points.every((p) => !Number(p.attempts))) {
    svg.append(s("text", { class: "axis empty-t", x: W / 2, y: H / 2, "text-anchor": "middle" }, "No calls in this window."));
    return svg;
  }
  const n = points.length, max = Math.max(1, ...points.map((p) => Math.max(+p.attempts, +p.answered, +p.failed)));
  const x = (i) => pad.l + (i / Math.max(1, n - 1)) * (W - pad.l - pad.r);
  const y = (v) => H - pad.b - (v / max) * (H - pad.t - pad.b);
  [0.25, 0.5, 0.75, 1].forEach((f) => svg.append(s("line", { class: "grid-line", x1: pad.l, x2: W - pad.r, y1: y(f * max), y2: y(f * max) })));
  const path = (k) => points.map((p, i) => `${i ? "L" : "M"}${x(i).toFixed(1)} ${y(+p[k] || 0).toFixed(1)}`).join(" ");
  svg.append(s("path", { class: "v-area", d: `${path("attempts")} L${x(n - 1).toFixed(1)} ${H - pad.b} L${x(0).toFixed(1)} ${H - pad.b} Z` }));
  svg.append(s("path", { class: "v-att", d: path("attempts") }));
  svg.append(s("path", { class: "v-ans", d: path("answered") }));
  svg.append(s("path", { class: "v-fail", d: path("failed") }));
  const label = (t) => { const d = new Date(t); return range === "7d" ? d.toLocaleDateString(undefined, { day: "numeric", month: "short", timeZone: ZONE || undefined }) + " " + hhmm(d) : hhmm(d); };
  const step = Math.max(1, Math.ceil(n / Math.max(2, Math.min(7, Math.floor(W / 110)))));
  points.forEach((p, i) => {
    if (i % step === 0) svg.append(s("text", { class: "axis", x: x(i), y: H - 8, "text-anchor": i === 0 ? "start" : "middle" }, label(p.t)));
    // hover: a thin column per point with the exact numbers
    const cw = (W - pad.l - pad.r) / Math.max(1, n - 1);
    const hit = s("rect", { class: "v-hit", x: x(i) - cw / 2, y: pad.t, width: cw, height: H - pad.t - pad.b });
    hit.append(s("title", {}, `${label(p.t)}: ${fmtInt(+p.attempts)} attempts, ${fmtInt(+p.answered)} answered, ${fmtInt(+p.failed)} failed`));
    svg.append(hit);
  });
  svg.append(s("text", { class: "axis ymax", x: W - pad.r, y: pad.t - 2, "text-anchor": "end" }, "max " + fmtInt(max)));
  return svg;
}
function chart24(b) {
  const W = 700, H = 230, pad = { l: 36, r: 8, t: 10, b: 24 };
  const svg = s("svg", { viewBox: `0 0 ${W} ${H}`, role: "img", "aria-label": "Channels and new calls, last 24 hours" });
  if (!b.length) { svg.append(s("text", { class: "axis", x: W / 2, y: H / 2, "text-anchor": "middle" }, "No calls in the last 24 hours.")); return svg; }
  const t0 = Date.now() - 864e5;
  const raw = Math.max(4, ...b.map((x) => Math.max(x.live, x.calls)));
  const mag = 10 ** Math.floor(Math.log10(raw / 4));
  const max = [1, 2, 5, 10].map((m) => m * mag).find((st) => st * 4 >= raw) * 4;
  const x = (tt) => pad.l + ((new Date(tt).getTime() - t0) / 864e5) * (W - pad.l - pad.r);
  const y = (v) => pad.t + (H - pad.t - pad.b) * (1 - v / max);
  for (let i = 0; i <= 4; i++) {
    const v = (max / 4) * i;
    svg.append(s("line", { class: "grid-line", x1: pad.l, x2: W - pad.r, y1: y(v), y2: y(v) }));
    svg.append(s("text", { class: "axis", x: pad.l - 6, y: y(v) + 4, "text-anchor": "end" }, fmtInt(Math.round(v))));
  }
  for (let hr = 0; hr <= 24; hr += 4) {
    const tt = new Date(t0 + hr * 36e5);
    svg.append(s("text", { class: "axis", x: x(tt), y: H - 6, "text-anchor": hr === 0 ? "start" : hr === 24 ? "end" : "middle" }, hhmm(tt)));
  }
  const path = (key) => b.map((p, i) => (i ? "L" : "M") + x(p.t).toFixed(1) + " " + y(p[key]).toFixed(1)).join(" ");
  svg.append(s("path", { class: "area", d: path("live") + ` L${x(b[b.length - 1].t).toFixed(1)} ${y(0)} L${x(b[0].t).toFixed(1)} ${y(0)} Z` }));
  svg.append(s("path", { class: "line a", d: path("live") }));
  svg.append(s("path", { class: "line b", d: path("calls") }));
  svg.append(s("path", { class: "line c", d: path("cps") }));
  return svg;
}
function meter(label, frac, text) {
  const pct = Math.max(0, Math.min(1, frac || 0));
  return h("div", { class: "meter" + (pct > 0.9 ? " hot" : pct > 0.75 ? " warm" : "") },
    h("span", {}, label), h("div", { class: "meter-bar", role: "meter", "aria-valuemin": 0, "aria-valuemax": 100, "aria-valuenow": Math.round(pct * 100), "aria-label": label },
      h("i", { class: "w" + Math.round(pct * 20) * 5 })), h("em", {}, text));
}
function chart14(series) {
  const byDay = Object.fromEntries(series.map((r) => [r.day, r]));
  const days = Array.from({ length: 14 }, (_, i) => daysAgo(13 - i));
  const vals = days.map((d) => Number((byDay[d] || {}).minutes || 0));
  const raw = Math.max(4, ...vals);
  const mag = 10 ** Math.floor(Math.log10(raw / 4));
  const step = [1, 2, 5, 10].map((m) => m * mag).find((st) => st * 4 >= raw);
  const max = step * 4;
  const W = 700, H = 220, pad = { l: 44, r: 8, t: 10, b: 26 };
  const bw = (W - pad.l - pad.r) / 14;
  const y = (v) => pad.t + (H - pad.t - pad.b) * (1 - v / max);
  const svg = s("svg", { viewBox: `0 0 ${W} ${H}`, role: "img", "aria-label": "Billed minutes per day for the last 14 days" });
  for (let i = 0; i <= 4; i++) {
    const v = (max / 4) * i;
    svg.append(s("line", { class: "grid-line", x1: pad.l, x2: W - pad.r, y1: y(v), y2: y(v) }));
    svg.append(s("text", { class: "axis", x: pad.l - 6, y: y(v) + 4, "text-anchor": "end" }, fmtInt(Math.round(v))));
  }
  days.forEach((d, i) => {
    const v = vals[i];
    const x = pad.l + i * bw + bw * 0.18;
    const bar = s("rect", { class: "bar" + (i === 13 ? " today" : ""), x, y: y(v), width: bw * 0.64, height: Math.max(0, H - pad.b - y(v)), rx: 2 });
    bar.append(s("title", {}, `${d}: ${fmtInt(v)} minutes, ${fmtInt((byDay[d] || {}).calls || 0)} calls`));
    svg.append(bar);
    if (i % 2 === 1 || i === 13) svg.append(s("text", { class: "axis", x: x + bw * 0.32, y: H - 8, "text-anchor": "middle" }, d.slice(5)));
  });
  return svg;
}

// ------------------------------------------------------------------ live calls
async function pageLive(root) {
  const body = h("div");
  const kpis = h("div", { class: "kgrid kstrip" });
  let note = "Updates every 3 seconds";
  state.head?.setBadges?.(h("span", { class: "badge ok" }, "Polling 3s"), h("span", { class: "badge err nodot" }, "Operator only"));
  let filter = "", q = "", offset = 0, size = Number(store.get("acs-rows", 50)) || 50;
  root.replaceChildren(kpis, body);
  const control = can("live", "edit");
  const listen = (r) => {
    const f = form([{ name: "sip_account", label: "Ring this SIP account", type: "select", options: state.lk.sip_accounts.map((x) => [x.name, x.name]),
      help: "Its phone rings; answer to hear the call. The caller and the person called are not told." }]);
    const close = drawer(`Listen to ${r.dst}`, f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
      await run(() => api("POST", `calls/live/${encodeURIComponent(r.id)}/listen`, f.read()), "Ringing your phone."); close();
    }) }, "Ring my phone")]);
  };
  const load = async () => {
    const res = await GET("calls/live");
    const rows = res.rows;
    const connected = rows.filter((r) => r.carrier || hidePrices()).length;
    const custs = new Set(rows.map((r) => r.customer_id)).size;
    const longest = rows.reduce((a, r) => Math.max(a, r.seconds), 0);
    kpis.replaceChildren(
      ktile("Active calls", fmtInt(rows.length), { sub: `as of ${hms(new Date())}` }),
      ktile("Customers on a call", fmtInt(custs)),
      ktile("On a trunk", fmtInt(connected), { sub: "connected" }),
      ktile("Choosing a route", fmtInt(rows.length - connected)),
      ktile("Longest call", rows.length ? fmtDur(longest) : null, { hint: "No call in progress." }));
    note = res.can_control || !control ? "Updates every 3 seconds" : "Updates every 3 seconds. Hang up and listen need the Asterisk manager, which is not connected.";
    const onTrunk = (r) => !!r.carrier || hidePrices();
    const needle = q.trim().toLowerCase().replace(/[\s+()-]/g, "");
    const hit = (r) => !needle || [r.src, r.dst, r.customer, r.sip_account, hidePrices() ? "" : r.carrier]
      .some((v) => String(v || "").toLowerCase().replace(/[\s+()-]/g, "").includes(needle));
    const matched = rows.filter(hit);
    const shown = matched.filter((r) => !filter || (filter === "on" ? onTrunk(r) : !onTrunk(r)));
    if (offset >= shown.length) offset = Math.max(0, Math.floor((shown.length - 1) / size) * size);
    // keep the search box focused across the 3-second refresh
    const typing = document.activeElement && document.activeElement.closest?.(".tsearch");
    const caret = typing ? document.activeElement.selectionStart : null;
    body.replaceChildren(table([
      { label: "Caller", render: (r) => mono(r.src) },
      { label: "Destination", render: (r) => h("b", { class: "mono" }, noPlus(r.dst)) },
      { label: "State", render: (r) => (r.carrier || hidePrices() ? h("span", { class: "badge ok" }, "On trunk") : h("span", { class: "badge warn" }, "Routing")) },
      { label: "Customer", render: (r) => h("a", { href: `#/customers?id=${r.customer_id}` }, r.customer) },
      { label: "SIP account", render: (r) => mono(r.sip_account) },
      hidePrices() ? null : { label: "Trunk", render: (r) => r.carrier || h("span", { class: "muted" }, "choosing…") },
      { label: "Rate /min", num: true, render: (r) => fmtRate(r.sell_rate) },
      { label: "Duration", num: true, render: (r) => fmtDur(r.seconds) },
      { label: "Limit", num: true, render: (r) => (r.max_seconds ? fmtDur(r.max_seconds) : "∞") },
      { label: "Started", render: (r) => mono(hms(r.started_at)) },
      control && res.can_control ? { label: "Action", render: (r) => h("span", { class: "row-actions" },
        h("button", { class: "btn small", onclick: () => listen(r) }, "Listen"),
        h("button", { class: "btn small danger", onclick: busy(async () => {
          if (!await confirmBox("Hang up this call?", `${r.customer} to ${r.dst}. The call ends at once for both sides.`, "Hang up", true)) return;
          await run(() => api("POST", `calls/live/${encodeURIComponent(r.id)}/hangup`), "Call ended."); load();
        }) }, "Hang up")) } : null,
    ].filter(Boolean), shown.slice(offset, offset + size), {
      emptyTitle: rows.length ? "No call matches." : "No calls in progress.",
      emptyText: rows.length ? "Change the search or the filter." : "Calls show here the moment they start.",
      toolbar: {
        search: { value: q, placeholder: "Search number, customer, SIP account or trunk", onInput: (v) => { q = v; offset = 0; load(); } },
        chips: [["", "All", matched.length], ["on", "On a trunk", matched.filter(onTrunk).length], ["route", "Choosing a route", matched.filter((r) => !onTrunk(r)).length]]
          .map(([k, label, count]) => ({ label, count, on: filter === k, onClick: () => { filter = k; offset = 0; load(); } })),
      },
      pager: { offset, size, total: shown.length, sizes: [25, 50, 100, 200, 500],
        onPage: (o) => { offset = o; load(); }, onSize: (n) => { size = n; offset = 0; store.set("acs-rows", n); load(); } },
      footNote: note,
    }));
    if (typing) {
      const inp = body.querySelector(".tsearch input");
      if (inp) { inp.focus(); if (caret != null) inp.setSelectionRange(caret, caret); }
    }
  };
  await load();
  every(3000, () => { if (!document.querySelector(".scrim, .dialog")) load().catch(() => {}); });
}

// ------------------------------------------------------------------ system health
async function pageHealth(root) {
  const draw = async () => {
    const [checks, st, d] = await Promise.all([GET("checks"), GET("stats?hours=24"), GET("dashboard")]);
    const sv = d.server || {};
    const samples = st.samples || [];
    const labels = samples.map((x) => new Date(x.t).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", timeZone: ZONE || undefined }));
    const cpu = Math.min(100, Math.round(((sv.load1 || 0) / Math.max(1, sv.cpus)) * 100));
    const mem = sv.mem_total_mb ? Math.round((sv.mem_used_mb / sv.mem_total_mb) * 100) : null;
    const tone = (v) => (v >= 90 ? "crit" : v >= 75 ? "warn" : "");
    const sts = st.status || {};
    root.replaceChildren(h("div", { class: "stack" },
      kgrid(
        ktile("CPU", `${cpu}%`, { tone: tone(cpu), caption: `load ${(sv.load1 || 0).toFixed(2)} on ${sv.cpus} CPU` }),
        ktile("Memory", mem != null ? `${mem}%` : null, { tone: tone(mem || 0), caption: mem != null ? `${fmtInt(sv.mem_used_mb)} of ${fmtInt(sv.mem_total_mb)} MB` : null }),
        ktile("Disk", `${Math.round(sv.disk_used_pct || 0)}%`, { tone: tone(sv.disk_used_pct || 0), caption: `${sv.disk_free_gb} GB free of ${sv.disk_total_gb} GB` }),
        ktile("Uptime", fmtAgo(sv.uptime_seconds || 0), { caption: `version ${d.version || ""}` }),
        ktile("Active calls", fmtInt(st.live), { href: "#/live" }),
        ktile("Database", sts.db_ok ? `${sts.db_ms} ms` : null, { tone: sts.db_ok ? "ok" : "crit", caption: sts.db_ok ? "reachable" : "unreachable", hint: "Database did not answer." })),
      h("div", { class: "cols-2" },
        h("div", { class: "card" }, cardHead("Services", null, "Everything a working switch needs, checked live"),
          table([
            { label: "Check", render: (r) => h("b", {}, r.name) },
            { label: "Status", render: (r) => h("span", { class: "badge " + ({ ok: "ok", warn: "warn", fail: "err" }[r.status] || "") }, { ok: "OK", warn: "Look at this", fail: "Problem" }[r.status] || r.status) },
            { label: "Detail", render: (r) => h("span", { class: "muted" }, r.detail) },
          ], checks)),
        h("div", { class: "card" }, cardHead("Calls, last 24 hours", h("div", { class: "legend" }, h("span", {}, h("i", { class: "sw-att" }), "Calls at once"), h("span", {}, h("i", { class: "sw-ans" }), "Peak CPS"))),
          h("div", { class: "card-body chart" }, samples.length > 1
            ? lineChart([{ values: samples.map((x) => x.live), cls: "a" }, { values: samples.map((x) => x.cps), cls: "b" }], labels, "Calls at once and new calls per second, per minute")
            : h("div", { class: "empty" }, h("b", {}, "Not enough data yet."), "The switch records one point a minute while it runs."))))));
  };
  await draw();
  every(10000, () => { if (!document.querySelector(".scrim, .dialog")) draw().catch(() => {}); });
}

// ------------------------------------------------------------------ customers
const customerFields = (lk, isNew) => [
  { type: "heading", label: "General" },
  { name: "name", label: "Name", required: true },
  isNew ? null : { name: "username", label: "Portal username", readonly: true, help: "Set by the customer on the sign-up page. They sign in with it or with the email." },
  { name: "company", label: "Company" },
  { name: "email", label: "Email", type: "email", help: "Signs them in to the portal and receives receipts and alerts." },
  { name: "phone", label: "Phone" },
  { name: "address", label: "Address" },
  { name: "city", label: "City" },
  { name: "country", label: "Country" },
  { name: "vat_number", label: "VAT or tax number" },
  { name: "telegram_chat_id", label: "Telegram chat ID", help: "Low-balance alerts also go here." },
  { name: "telegram", label: "Telegram", placeholder: "@username", help: "How to reach the customer on Telegram." },
  { name: "whatsapp", label: "WhatsApp", placeholder: "1 555 000 0000" },
  { type: "heading", label: "Billing" },
  { name: "billing", label: "Account type", type: "select", options: [["prepaid", "Prepaid (pays first)"], ["postpaid", "Postpaid (credit limit)"]] },
  { name: "rate_plan_id", label: "Rate plan", type: "select", int: true, options: opts(lk.rate_plans, "No plan (cannot call)"), help: isNew ? "A plan with starting credit adds it now." : null },
  { name: "credit_limit", label: "Credit limit", type: "money", default: "0", help: "Postpaid only: how far below zero the balance may go." },
  { name: "low_balance_alert", label: "Low-balance alert at", type: "money", placeholder: "Default from Settings" },
  { name: "currency", label: "Currency", default: MONEY.code },
  { type: "heading", label: "Limits" },
  { name: "max_channels", label: "Calls at once", type: "number", default: 0, help: "0 means no limit." },
  { name: "cps_limit", label: "New calls per second", type: "number", default: 0, help: "0 means no limit." },
  { name: "max_sip_accounts", label: "Most SIP accounts", type: "number", default: 0, help: "0 means no limit." },
  { name: "expires_on", label: "Account ends on", type: "date", help: "Calls stop after this day. Empty: never." },
  { name: "restriction", label: "Number rules", type: "select", options: [["off", "Off"], ["block_listed", "Block numbers on the list"], ["only_listed", "Allow only numbers on the list"]] },
  state.me.own_customers_only ? null : { name: "account_manager_id", label: "Account manager", type: "select", int: true, options: opts(lk.staff, "None") },
  { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["suspended", "Suspended (all lines stop)"]] },
];

async function pageCustomers(root) {
  const open = hashParam("id");
  if (open) return customerDetail(root, Number(open));
  const lk = state.lk;
  const strip = h("div", { class: "kgrid kstrip" });
  const listEl = h("div");
  root.replaceChildren(strip, listEl);
  // account counts across all customers, not just this page of rows
  const count = (qs) => GET(`customers?limit=1&${qs}`).then((r) => r.total).catch(() => null);
  Promise.all([count("status=active"), count("status=suspended"), count("billing=postpaid"), can("dashboard") ? GET("dashboard").catch(() => null) : null, count("")]).then(([act, sus, post, d, all]) => {
    strip.replaceChildren(
      ktile("Active accounts", act != null ? fmtInt(act) : null, { sub: all != null ? `of ${fmtInt(all)}` : null }),
      ktile("Prepaid balance", d && d.wallet != null ? fmtMoney(d.wallet) : null, { hint: "Needs the dashboard permission." }),
      ktile("Postpaid accounts", post != null ? fmtInt(post) : null, { sub: "on a credit limit" }),
      ktile("Low balance", d ? fmtInt(d.counts.low_balance) : null, { tone: d && d.counts.low_balance ? "warn" : "", sub: "below their alert" }),
      ktile("Suspended", sus != null ? fmtInt(sus) : null, { sub: "no traffic", tone: sus ? "warn" : "" }));
  });
  await listPage(listEl, {
    path: "customers", screen: "customers", newLabel: "New customer", searchHint: "Search name, email, company or phone", facetsLabel: "Status",
    facets: [
      { label: "Active", group: "Status", params: { status: "active" } }, { label: "Suspended", group: "Status", params: { status: "suspended" } },
      { label: "Prepaid", group: "Billing", params: { billing: "prepaid" } }, { label: "Postpaid", group: "Billing", params: { billing: "postpaid" } },
    ],
    filters: [
      { name: "rate_plan_id", label: "Any plan", options: lk.rate_plans.map((p) => [p.id, p.name]) },
      state.me.own_customers_only ? null : { name: "account_manager_id", label: "Any manager", options: lk.staff.map((p) => [p.id, p.name]) },
    ].filter(Boolean),
    columns: [
      { label: "Customer", key: "name", render: (r) => h("span", { class: "cell-2" }, h("b", {}, r.name), r.company && r.company !== r.name ? h("small", {}, r.company) : null) },
      { label: "Portal login", key: "email", render: (r) => (r.portal_enabled && r.email ? mono(r.email) : h("span", { class: "badge warn nodot" }, "none")) },
      { label: "Plan", render: (r) => (r.rate_plan_id ? nameIn(lk.rate_plans, r.rate_plan_id) : h("span", { class: "muted" }, "No plan")) },
      { label: "Balance", key: "balance", num: true, render: (r) => h("span", { class: Number(r.balance) < 0 ? "bad" : Number(r.balance) < Number(r.low_balance_alert || 0) ? "warn" : "" }, fmtMoney(r.balance)) },
      { label: "Credit", key: "credit_limit", num: true, render: (r) => fmtMoney(r.credit_limit) },
      { label: "Concurrent", key: "max_channels", num: true, hideBelow: "xxl", render: (r) => (r.max_channels || "∞") },
      { label: "Account type", key: "billing", hideBelow: "xxl", render: (r) => h("span", { class: "badge nodot" }, r.billing === "postpaid" ? "Postpaid" : "Prepaid") },
      { label: "Created", key: "created_at", render: (r) => fmtDate(dayKey(r.created_at)) },
      { label: "Status", render: (r) => statusBadge(r.status, r.status === "active" ? "Active" : "Suspended") },
    ],
    batch: {
      fields: [
        { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["suspended", "Suspended"]] },
        { name: "rate_plan_id", label: "Rate plan", type: "select", int: true, options: opts(lk.rate_plans) },
        { name: "billing", label: "Billing", type: "select", options: [["prepaid", "Prepaid"], ["postpaid", "Postpaid"]] },
        { name: "max_channels", label: "Calls at once", type: "number" },
        { name: "cps_limit", label: "New calls per second", type: "number" },
        { name: "low_balance_alert", label: "Low-balance alert at", type: "money" },
        { name: "credit_limit", label: "Credit limit", type: "money" },
        { name: "expires_on", label: "Account ends on", type: "date" },
        state.me.own_customers_only ? null : { name: "account_manager_id", label: "Account manager", type: "select", int: true, options: opts(lk.staff, "None") },
      ].filter(Boolean),
      delete: true, deleteText: `${CUST_DELETE} This cannot be undone.`,
    },
    importHelp: "CSV with a header row: name, email, company, phone, billing, rate_plan_id, credit_limit, max_channels…",
    extraButtons: (load) => h("span", { class: "row-actions" }, h("button", { class: "btn", onclick: busy(deletedCustomers) }, "Deleted"),
      can("customers", "edit") ? h("button", { class: "btn", onclick: () => bulkCustomers(load) }, "Create many") : null),
    emptyTitle: "No customers yet.", emptyText: "Add your first customer, then give them a SIP account.",
    onNew: (load) => editCustomer(null, load),
    onRow: (r) => { location.hash = `#/customers?id=${r.id}`; },
    headActions: true,
    footNote: "Capacity of 0 means unlimited.",
    actions: (r, load) => {
      const ed = can("customers", "edit");
      const go = (tab) => { location.hash = `#/customers?id=${r.id}${tab ? "&tab=" + tab : ""}`; };
      return [
        ed ? { label: "Edit", icon: "l-edit", run: async () => editCustomer(await run(() => GET(`customers/${r.id}`)), load) } : null,
        can("billing") ? { label: "Balance", icon: "l-wallet", run: () => go("billing") } : null,
        { label: "Security", icon: "l-shield", tone: "brand", run: () => go("security") },
        ed ? { label: "Delete", icon: "l-trash", tone: "crit", run: async () => {
          if (!await confirmBox(`Delete ${r.name}?`, "This cannot be undone.", "Delete customer", true, { impact: CUST_DELETE_IMPACT, phrase: r.name })) return;
          await run(() => api("DELETE", `customers/${r.id}`), "Customer deleted."); lookups(true); load();
        } } : null,
        { label: "Manage", icon: "l-external", tone: "brand", run: () => go() },
      ];
    },
    rowMenu: (r, load) => {
      const ed = can("customers", "edit");
      return [
        ed ? { label: "Log in as customer", disabled: r.status !== "active", onSelect: () => loginAsCustomer(r).catch(() => {}) } : null,
        can("sip") ? { label: "SIP accounts", onSelect: () => { location.hash = `#/customers?id=${r.id}&tab=sip`; } } : null,
        can("cdrs") ? { label: "Call records", onSelect: () => { location.hash = `#/customers?id=${r.id}&tab=cdr`; } } : null,
        ed ? { label: r.status === "active" ? "Suspend" : "Enable", destructive: r.status === "active", onSelect: async () => {
          const to = r.status === "active" ? "suspended" : "active";
          if (to === "suspended" && !await confirmBox(`Suspend ${r.name}?`, "All their lines stop at once. Calls in progress are not cut.", "Suspend", true,
            { impact: ["New calls from every SIP account of this customer are refused", "They are signed out of the portal and the app and cannot sign in", "Balance and records are kept"] })) return;
          await run(() => api("PATCH", `customers/${r.id}`, { status: to }), to === "active" ? "Customer enabled." : "Customer suspended."); load();
        } } : null,
      ];
    },
  });
}

// What deleting a customer does; the server side is customer_delete.go.
const CUST_DELETE = "Their SIP accounts, sign-ins, IVRs, recordings, voicemail, contacts, notes, tickets and KYC documents are removed, and their numbers go back to stock. Call records, payments, invoices and orders stay with the customer's name.";
const CUST_DELETE_IMPACT = ["SIP accounts, portal and app sign-in, IVRs with their recordings and voicemail, contacts, notes, tickets and KYC documents are deleted", "Numbers go back to stock, AI plans and campaigns stop",
  "The balance left on the account is gone: refund it first", "Call records, payments, invoices and orders stay, marked with the name and “deleted”", "The billing details on invoices and the content of campaigns, AI calls and SMS stay until you use “Erase name” under Deleted"];
// Customers who were deleted, for whom records are kept. The name can still be erased when the person asks for it.
async function deletedCustomers() {
  const box = h("div");
  const load = async () => {
    const res = await GET("deleted-customers");
    box.replaceChildren(table([
      { label: "Customer", render: (r) => h("div", {}, h("b", {}, r.name), r.company ? h("div", { class: "muted small" }, r.company) : null) },
      { label: "Deleted", render: (r) => fmtTime(r.deleted_at) },
      { label: "By", key: "deleted_by" },
      { label: "", render: (r) => (can("customers", "edit") && !r.erased ? h("button", { class: "btn small danger", type: "button", onclick: busy(async () => {
        if (!await confirmBox(`Erase the name of ${r.name}?`, `Payments, invoices, orders and reports then show “Customer #${r.id}”. Invoices lose the billing details, and texts, names and numbers in campaigns, AI agents, AI calls and SMS are erased. This cannot be undone.`, "Erase name", true)) return;
        await run(() => api("POST", `deleted-customers/${r.id}/erase`), "Name erased."); lookups(true); load();
      }) }, "Erase name") : "") },
    ], res.rows, { emptyTitle: "No deleted customers." }));
  };
  drawer("Deleted customers", box, [], { wide: true, sub: "Their call records, payments, invoices and orders are kept." });
  await load();
}

function bulkCustomers(reload) {
  const f = form([
    { name: "count", label: "How many", type: "number", default: 10, required: true },
    { name: "name_prefix", label: "Name starts with", default: "Customer", help: "They are numbered: Customer-0001, Customer-0002…" },
    { name: "rate_plan_id", label: "Rate plan", type: "select", int: true, options: opts(state.lk.rate_plans, "No plan") },
    { name: "billing", label: "Billing", type: "select", options: [["prepaid", "Prepaid"], ["postpaid", "Postpaid"]] },
    { name: "credit", label: "Credit each", type: "money", default: "0" },
    { name: "with_sip", label: "Give each a SIP account", type: "bool", default: "1" },
  ]);
  const close = drawer("Create many customers", h("div", {}, h("div", { class: "note" }, "Up to 500 at once. You get a CSV with every SIP username and password; it is shown only once."), f.el), [
    h("button", { class: "btn primary", onclick: busy(async () => {
      const r = await run(() => api("POST", "customers/bulk", f.read()));
      close(); reload(); lookups(true);
      downloadText(`customers-${today()}.csv`, r.csv);
      toast(`${fmtInt(r.created)} customers created. The CSV with their logins is downloading.`);
    }) }, "Create customers")]);
}

// editCustomer: the create form (new) or the edit form (existing) in a drawer.
async function editCustomer(row, reload) {
  const lk = await lookups(!row);
  // the portal password, like a SIP account's: type one or press New; the stored one is a hash and is never shown
  const pwFields = row ? [{ type: "heading", label: "Portal sign-in" },
    { name: "portal_password", label: "Portal password", type: "password", placeholder: "Unchanged", help: "The current password can't be shown. Type or generate a new one to change it." }] : [];
  const f = form([...customerFields(lk, !row).filter(Boolean), ...pwFields], row || { restriction: "off", status: "active", billing: "prepaid", currency: MONEY.code });
  const close = drawer(row ? `Edit ${row.name}` : "New customer", f.el, [
    h("button", { class: "btn primary", onclick: busy(async () => {
      const v = f.read();
      if (v.low_balance_alert === "") delete v.low_balance_alert;
      const pw = String(v.portal_password || "").trim();
      delete v.portal_password;
      if (pw && pw.length < 10) { close.error("Use at least 10 characters for the portal password."); f.inputs.portal_password.focus(); return; }
      if (row) {
        await run(() => api("PATCH", `customers/${row.id}`, v), pw ? null : "Saved.");
        if (pw) {
          const cur = await GET(`customers/${row.id}`);
          await run(() => api("POST", `customers/${row.id}/portal`, { enabled: !!cur.portal_enabled, password: pw }), "Saved. The customer was signed out of the portal and the apps.");
          close(); await reload();
          showOnce("New portal password", `Give this to ${cur.name}. It is shown only once.${cur.email ? ` They sign in with ${cur.email}.` : ""}${cur.portal_enabled ? "" : " The portal is off for them: turn it on from the Portal tab."}`, pw);
          return;
        }
        close(); reload(); return;
      }
      const c = await run(() => api("POST", "customers", v), "Customer created.");
      close(); await lookups(true); location.hash = `#/customers?id=${c.id}`;
    }) }, row ? "Save" : "Create customer")], {
    sub: row ? "Changes apply to the live switch at once." : "The customer gets a portal login when an email is set. Add SIP accounts after saving.",
    status: row ? statusBadge(row.status, row.status === "active" ? "Active" : "Suspended") : null });
}

// customerDetail is Any Call's customer page: identity strip, actions and one tab per concern.
async function customerDetail(root, id, startTab) {
  if (state.head) state.head.hidden = true;
  const lk = state.lk;
  let c;
  try { c = await GET(`customers/${id}`); } catch (e) {
    root.replaceChildren(h("div", { class: "detail" }, h("a", { class: "back", href: "#/customers" }, icon("l-back"), "Back to customers"),
      h("div", { class: "card empty" }, h("b", {}, "Customer not found."), e.message)));
    return;
  }
  setTabLabel(`customers?id=${id}`, c.name);
  let t;
  const reload = () => {
    if (currentPath() !== "customers" || hashParam("id") !== String(id)) return;
    const cur = t && Object.entries(t.panes).find(([, p]) => !p.hidden);
    customerDetail(root, id, cur ? cur[0] : null);
  };
  const editable = can("customers", "edit");
  const active = c.status === "active";
  const plan = c.rate_plan_id ? nameIn(lk.rate_plans, c.rate_plan_id) : "—";
  const meta = (label, value, tone) => h("span", { class: "meta " + (tone || "") }, h("span", {}, label), h("b", {}, value));
  const sipRes = can("sip") ? await GET(`sip-accounts?customer_id=${id}&limit=200`).catch(() => ({ rows: [], total: 0 })) : { rows: [], total: 0 };
  const defs = [
    { key: "overview", label: "Overview", load: (el) => custOverview(el, c, sipRes) },
    can("sip") ? { key: "sip", label: "SIP Users", count: sipRes.total, load: (el) => sipTab(el, c) } : null,
    can("live") ? { key: "live", label: "Live Calls", load: (el) => custLive(el, c) } : null,
    can("billing") ? { key: "billing", label: "Billing", load: (el) => custBilling(el, c, reload) } : null,
    { key: "rates", label: "Rates", load: (el) => custRates(el, c) },
    state.me.own_customers_only ? null : { key: "agent", label: "Agent", load: (el) => custAgent(el, c, reload) },
    can("cdrs") ? { key: "cdr", label: "CDR", load: (el) => custCdr(el, c) } : null,
    { key: "security", label: "Security", load: (el) => custSecurity(el, c) },
    // sign-in security from the security module's /api/security/account endpoint (RBAC screen "security")
    can("security") ? { key: "account-security", label: "Account security", load: (el) => custAccountSecurity(el, c) } : null,
    { key: "capacity", label: "Capacity", load: (el) => custCapacity(el, c, sipRes) },
    { key: "notes", label: "Notes", load: (el) => subList(el, {
      path: "customer-notes", screen: "customers", filter: { customer_id: id }, noun: "notes", newLabel: "Add note", noEdit: true,
      columns: [{ label: "When", render: (r) => fmtTime(r.created_at) }, { label: "By", key: "created_by" }, { label: "Note", render: (r) => h("div", { class: "pre" }, r.note) }],
      fields: [{ name: "note", label: "Note", type: "textarea", required: true, plain: true }],
    }) },
    can("staff") ? { key: "audit", label: "Audit", load: (el) => custAudit(el, c) } : null,
    { key: "access", label: "Portal access", load: (el) => portalTab(el, c, reload) },
    editable ? { key: "danger", label: "Delete", load: (el) => custDelete(el, c) } : null,
  ].filter(Boolean);
  const want = startTab || hashParam("tab");
  const shell = detailShell({
    back: { href: "#/customers", label: "Back to customers" },
    title: c.name, status: statusBadge(c.status, active ? "Active" : "Suspended"),
    sub: "The plan chosen here is authoritative: the switch bills from it, and every SIP account this customer owns inherits it.",
    metas: [{ label: "ID", value: c.id }, { label: "Plan", value: plan, tone: c.rate_plan_id ? "" : "warn" }, { label: "Currency", value: c.currency || MONEY.code },
      { label: "Billing", value: c.billing === "postpaid" ? "postpaid" : "prepaid" },
      c.portal_enabled && c.email ? { label: "Login", value: c.email } : { label: "Portal", value: "none", tone: "warn" }],
    actions: [
      editable ? h("button", { class: "btn", type: "button", disabled: !active, title: active ? "Open this customer's portal, signed in as them, in a new tab (1 hour)" : "Enable the customer first",
        onclick: busy(() => loginAsCustomer(c)) }, "Log in as customer") : null,
      editable ? h("button", { class: "btn", type: "button", onclick: () => editCustomer(c, reload) }, "Edit") : null,
      editable ? h("button", { class: "btn" + (active ? "" : " primary"), type: "button", onclick: busy(async () => {
        const to = active ? "suspended" : "active";
        if (active && !await confirmBox(`Suspend ${c.name}?`, "All their lines stop at once. Calls in progress are not cut.", "Suspend", true,
          { impact: [`New calls from ${fmtInt(sipRes.total)} SIP account${sipRes.total === 1 ? "" : "s"} are refused`, "They are signed out of the portal and the app and cannot sign in", "Balance and records are kept"] })) return;
        await run(() => api("PATCH", `customers/${id}`, { status: to }), active ? "Customer suspended." : "Customer enabled."); reload();
      }) }, active ? "Disable" : "Enable") : null,
      rowMenu([
        can("billing", "edit") ? { label: "Add money", onSelect: () => t.show("billing") } : null,
        { label: "Open in CDR", onSelect: () => { location.hash = `#/cdrs?customer_id=${id}`; } },
        { label: "Copy customer ID", onSelect: () => navigator.clipboard?.writeText(String(id)).then(() => toast("Copied.")) },
        editable ? { label: "Delete customer", destructive: true, onSelect: () => t.show("danger") } : null,
      ], "More actions"),
    ],
    tabs: defs, tab: defs.some((d) => d.key === want) ? want : "overview",
  });
  t = shell.tabs;
  root.replaceChildren(shell.el);
}
async function custOverview(el, c, sipRes) {
  const lk = state.lk;
  const capacity = (v) => (Number(v) ? fmtInt(v) : "Unlimited");
  const live = can("live") ? (await GET("calls/live").catch(() => ({ rows: [] }))).rows.filter((r) => r.customer_id === c.id) : null;
  const row = (k, v) => h("div", {}, h("span", {}, k), v || h("span", { class: "muted" }, "—"));
  el.replaceChildren(h("div", { class: "stack" },
    h("div", { class: "kgrid kstrip" },
      ktile("Balance", fmtMoney(c.balance), { unit: c.currency, tone: Number(c.balance) < 0 ? "crit" : "" }),
      ktile("Credit limit", fmtMoney(c.credit_limit), { unit: c.currency, caption: c.billing === "postpaid" ? "may go this far below zero" : "prepaid: not used" }),
      ktile("Available", fmtMoney(Number(c.balance) + (c.billing === "postpaid" ? Number(c.credit_limit) : 0)), { unit: c.currency, caption: "balance + credit, before calls in progress" }),
      ktile("SIP accounts", fmtInt(sipRes.total), { caption: c.max_sip_accounts ? `at most ${c.max_sip_accounts}` : "no limit" }),
      ktile("Max concurrent", capacity(c.max_channels), { caption: "0 = unlimited" }),
      ktile("Max CPS", capacity(c.cps_limit), { caption: "0 = unlimited" }),
      ktile("Plan", c.rate_plan_id ? nameIn(lk.rate_plans, c.rate_plan_id) : "No plan", { tone: c.rate_plan_id ? "" : "warn", caption: c.rate_plan_id ? "SIP accounts inherit it" : "calls are refused until one is set" }),
      ktile("Created", dayKey(c.created_at) || null)),
    h("div", { class: "cols-2" },
      h("div", { class: "card" }, cardHead("Contact & signup", c.email ? h("span", { class: "badge " + (c.portal_enabled ? "ok" : "") }, c.portal_enabled ? "Portal on" : "Portal off") : null),
        h("div", { class: "kv" },
          row("Email", c.email ? mono(c.email) : null), row("Company", c.company), row("Phone", c.phone ? mono(c.phone) : null),
          row("Address", [c.address, c.city, c.country].filter(Boolean).join(", ")), row("VAT / tax number", c.vat_number),
          row("Telegram chat", c.telegram_chat_id ? mono(c.telegram_chat_id) : null),
          row("Account ends", c.expires_on ? fmtDate(c.expires_on) : "never"),
          row("Account manager", c.account_manager_id ? nameIn(lk.staff, c.account_manager_id) : null))),
      h("div", { class: "card" }, cardHead(h("span", {}, "Live calls ", h("span", { class: "badge " + (live && live.length ? "ok" : "") }, live ? fmtInt(live.length) : "—"))),
        live ? table([
          { label: "To", render: (r) => mono(r.dst) }, { label: "SIP", render: (r) => mono(r.sip_account) },
          { label: "Duration", num: true, render: (r) => fmtDur(r.seconds) },
        ], live, { emptyTitle: "No calls in progress." }) : h("div", { class: "empty" }, "You cannot see live calls."))),
    can("sip") ? h("div", { class: "card" }, cardHead("SIP accounts", h("span", { class: "sub" }, `${fmtInt(sipRes.total)} total`)),
      table([
        { label: "Username", render: (r) => h("b", { class: "mono" }, r.username) },
        { label: "IP mode", render: (r) => (r.auth_type === "ip" ? "IP" : "Password") },
        { label: "IP", render: (r) => mono(r.auth_type === "ip" ? r.ip_allow : "—") },
        { label: "Caller ID", render: (r) => mono(r.callerid || "—") },
        { label: "Plan (inherited)", render: () => (c.rate_plan_id ? nameIn(lk.rate_plans, c.rate_plan_id) : "—") },
        { label: "Concurrent", num: true, render: (r) => (r.max_channels || "∞") },
        { label: "Status", render: (r) => statusBadge(r.status, r.status === "active" ? "Enabled" : "Disabled") },
      ], sipRes.rows.slice(0, 10), { emptyTitle: "No SIP accounts.", emptyText: "Add one on the SIP Users tab so this customer can call." })) : null));
}
async function custLive(el, c) {
  const body = h("div");
  el.replaceChildren(h("div", { class: "card" }, cardHead("Calls in progress", h("span", { class: "sub" }, "Updates every 3 seconds")), body));
  const load = async () => {
    if (!el.isConnected) return;
    const rows = (await GET("calls/live")).rows.filter((r) => r.customer_id === c.id);
    body.replaceChildren(table([
      { label: "Caller", render: (r) => mono(r.src) }, { label: "Destination", render: (r) => h("b", { class: "mono" }, noPlus(r.dst)) },
      { label: "SIP account", render: (r) => mono(r.sip_account) },
      hidePrices() ? null : { label: "Trunk", render: (r) => r.carrier || h("span", { class: "muted" }, "choosing…") },
      { label: "Rate /min", num: true, render: (r) => fmtRate(r.sell_rate) },
      { label: "Duration", num: true, render: (r) => fmtDur(r.seconds) },
    ].filter(Boolean), rows, { emptyTitle: "No calls in progress.", emptyText: "Calls show here the moment they start." }));
  };
  await load();
  every(3000, () => load().catch(() => {}));
}
async function custBilling(el, c, reload) {
  const d = await GET(`dashboard?customer_id=${c.id}`).catch(() => null);
  const top = h("div");
  el.replaceChildren(h("div", { class: "stack" },
    h("div", { class: "kgrid kstrip" },
      ktile("Balance", fmtMoney(c.balance, 4), { unit: c.currency, tone: Number(c.balance) < 0 ? "crit" : "" }),
      ktile("Credit limit", fmtMoney(c.credit_limit), { unit: c.currency }),
      ktile("Charged today", d ? fmtMoney(Number(d.day.revenue) + Number(d.day.inbound_revenue)) : null, { unit: c.currency, caption: "calls and number rentals" }),
      ktile("Charged this month", d ? fmtMoney(Number(d.month.revenue) + Number(d.month.inbound_revenue)) : null, { unit: c.currency }),
      ktile("Charged all time", d ? fmtMoney(d.charged_total) : null, { unit: c.currency, caption: "call charges" }),
      ktile("Billing enabled", c.status === "active" ? "Yes" : "No", { tone: c.status === "active" ? "ok" : "crit", caption: c.billing === "postpaid" ? "postpaid" : "prepaid" })),
    top));
  await moneyTab(top, c, reload);
}
function custRates(el, c) {
  const lk = state.lk;
  return subList(el, {
    path: "customer-rates", screen: "customers", filter: { customer_id: c.id }, noun: "prices", newLabel: "Add price", search: "Search prefix",
    intro: c.rate_plan_id ? `Calls are priced from the plan ${nameIn(lk.rate_plans, c.rate_plan_id)}. Prices below win over the plan for this customer only; the longest matching prefix is used.`
      : "This customer has no plan, so calls are refused unless a price below matches.",
    columns: [{ label: "Prefix", render: (r) => h("b", { class: "mono" }, r.prefix) }, { label: "Destination", key: "description" },
      { label: "Per minute", num: true, render: (r) => fmtRate(r.rate) }, { label: "Connect", num: true, render: (r) => fmtRate(r.connect_fee) },
      { label: "Billing", num: true, render: (r) => `${r.min_seconds}/${r.increment}` }],
    fields: rateFields(false, false), defaults: { increment: 60, min_seconds: 0 },
    importPath: "customer-rates/import", importQuery: `?customer_id=${c.id}`, importHelp: "CSV columns: prefix, description, rate, connect_fee, increment, min_seconds.",
  });
}
function custAgent(el, c, reload) {
  const lk = state.lk;
  const f = form([{ name: "account_manager_id", label: "Account manager", type: "select", int: true, options: opts(lk.staff, "None"),
    help: "A staff member limited to their own customers sees this customer and no others." }], { account_manager_id: c.account_manager_id || "" });
  el.replaceChildren(h("div", { class: "card card-body" }, h("h3", { class: "form-heading" }, "Who looks after this customer"), f.el,
    can("customers", "edit") ? h("div", { class: "toolbar end" }, h("button", { class: "btn primary", onclick: busy(async () => {
      await run(() => api("PATCH", `customers/${c.id}`, f.read()), "Saved."); reload();
    }) }, "Save")) : null));
}
async function custCdr(el, c) {
  const res = await GET(`cdrs?customer_id=${c.id}&from=${daysAgo(30)}&limit=100`);
  el.replaceChildren(h("div", { class: "card" }, cardHead("Recent calls", h("a", { class: "more", href: `#/cdrs?customer_id=${c.id}` }, "Open in CDR"), "last 30 days, newest first"),
    table([
      { label: "Started", render: (r) => mono(fmtTime(r.started_at)) },
      { label: "Dir", render: (r) => (r.direction === "in" ? "In" : "Out") },
      { label: "From", render: (r) => mono(r.src) }, { label: "To", render: (r) => mono(r.dst) },
      { label: "Destination", render: (r) => r.destination },
      { label: "Result", render: (r) => statusBadge(r.disposition) },
      { label: "Billed", num: true, render: (r) => fmtDur(r.billsec) },
      { label: "Charge", num: true, render: (r) => fmtMoney(r.charge, 4) },
    ], res.rows || [], { emptyTitle: "No calls in the last 30 days." })));
}
/* Account security tab: sessions, devices and sign-ins of the customer's portal and app logins. */
async function custAccountSecurity(el, c) {
  const load = async () => {
    let d;
    try { d = await GET(`security/account/customer/${c.id}`); }
    catch (e) {
      if (e && e.status === 403) { el.replaceChildren(h("p", { class: "muted" }, "Your role cannot see account security.")); return; }
      el.replaceChildren(h("div", { class: "card card-body" }, h("p", { class: "bad" }, e.message || "Could not load account security."), h("button", { class: "btn", type: "button", onclick: load }, "Try again")));
      return;
    }
    const k = d.kpis || {}, edit = can("security", "edit");
    const na = () => h("span", { class: "faint" }, "Not recorded");
    const dev = (r) => [r.browser, r.os].filter(Boolean).join(" · ") || r.device_type || "Unknown device";
    const facts = (pairs) => h("dl", { class: "facts" }, pairs.flatMap(([t, v]) => [h("dt", {}, t), h("dd", {}, v)]));
    const ll = d.last_login, ld = d.last_device, su = d.signup || {}, seen = ll || ld;
    const sessions = d.sessions || [];
    const outAll = edit ? h("button", { class: "btn xs t-crit", type: "button", disabled: !k.active_sessions || null, onclick: busy(async () => {
      if (!await confirmBox("Log out all devices?", `${c.name} is signed out everywhere.`, "Log out all", true,
        { impact: [`Ends ${fmtInt(k.active_sessions || 0)} active ${k.active_sessions === 1 ? "session" : "sessions"} on the portal and the apps`, "The customer signs in again"] })) return;
      const r = await run(() => api("POST", `security/account/customer/${c.id}/revoke-all`, { reason: "Logged out by an administrator" }));
      toast(`${fmtInt(r.ended || 0)} ${r.ended === 1 ? "session" : "sessions"} ended.`); load();
    }) }, icon("l-power"), "Log out all devices") : null;
    el.replaceChildren(
      h("div", { class: "kgrid kstrip" },
        ktile("Active sessions", fmtInt(k.active_sessions || 0), { sub: "portal and apps" }),
        ktile("Recent devices", fmtInt(k.recent_devices || 0), { sub: "distinct, last 30 days" }),
        ktile("Failed logins", fmtInt(k.failed_logins_30d || 0), { sub: "last 30 days", tone: k.failed_logins_30d > 0 ? "crit" : "" }),
        ktile("Revoked sessions", fmtInt(k.revoked_sessions || 0), { sub: "ended by an administrator" })),
      h("div", { class: "acs-2" },
        h("div", { class: "card" }, cardHead("Signup"), h("div", { class: "card-body" }, facts([
          ["Created", fmtTime(su.created_at || d.account?.created_at) || "—"],
          ["Email verified", su.email_verified_at ? fmtTime(su.email_verified_at) : na()],
          ["Signup IP", su.ip_address ? mono(su.ip_address) : na()]]))),
        h("div", { class: "card" }, cardHead("Last login", d.links?.activity ? h("a", { class: "btn xs", href: d.links.activity }, icon("l-list"), "All activity") : null),
          h("div", { class: "card-body" }, facts([
            ["Last login", ll ? fmtTime(ll.created_at) : h("span", { class: "faint" }, "Never signed in")],
            ["Last active", ld ? fmtTime(ld.last_seen_at) : "—"],
            ["IP", seen?.ip_address ? mono(seen.ip_address) : na()],
            ["Browser / OS", seen ? dev(seen) : "—"],
            ["Device", seen?.device_type || "—"]])))),
      h("div", { class: "gap" }),
      table([
        { key: "device", label: "Device", render: (r) => h("div", { class: "cell-2" }, h("b", {}, dev(r)), h("small", {}, `${r.role || r.actor_type}${r.current ? " · this session" : ""}`)) },
        { key: "ip", label: "IP", cls: "mono", render: (r) => r.last_ip || r.ip_address || "—" },
        { key: "created_at", label: "Signed in", render: (r) => fmtTime(r.created_at) },
        { key: "last_seen_at", label: "Last active", render: (r) => fmtTime(r.last_seen_at) || "—" },
        { key: "status", label: "Status", render: (r) => statusBadge(r.status === "active" ? "active" : r.status === "revoked" ? "disabled" : "pending", r.status === "active" ? "Active" : r.status === "revoked" ? "Logged out" : "Expired") },
      ], sessions, {
        card: true, columnsKey: "cust-acct-sessions",
        toolbar: { right: [d.links?.devices ? h("a", { class: "btn xs", href: d.links.devices }, icon("l-external"), "Open in Account Security") : null, outAll], onRefresh: load },
        actions: edit ? [{ label: "Logout", tone: "crit", icon: "l-power", show: (r) => r.status === "active" && !r.current, run: async (r) => {
          if (!await confirmBox("Log out this device?", `${dev(r)} at ${r.last_ip || r.ip_address || "an unknown address"} is signed out.`, "Log out", true)) return;
          await run(() => api("POST", `security/sessions/${r.id}/revoke`, { reason: "Logged out by an administrator" }), "Device logged out."); load();
        } }] : null,
        footNote: d.sessions_total > sessions.length ? `Newest ${fmtInt(sessions.length)} of ${fmtInt(d.sessions_total)} sessions.` : null,
        emptyTitle: "No sign-ins yet", emptyText: "Portal and app sessions show here once the customer signs in.",
      }));
  };
  await load();
}
function custSecurity(el, c) {
  const cli = h("div"), rules = h("div");
  el.replaceChildren(h("div", { class: "stack" },
    h("div", { class: "card card-body" }, h("h3", { class: "form-heading" }, "Caller IDs"), cli),
    h("div", { class: "card card-body" }, h("h3", { class: "form-heading" }, "Number rules"), rules)));
  subList(cli, {
    path: "caller-ids", screen: "customers", filter: { customer_id: c.id }, noun: "numbers", newLabel: "Add caller ID",
    intro: "When this list has numbers, calls may only show one of them. A call sending another number shows the first active one instead. Empty list: no check.",
    columns: [{ label: "Number", render: (r) => h("b", { class: "mono" }, r.number) }, { label: "Name", key: "name" }, { label: "Note", key: "description" }, { label: "Status", render: (r) => statusBadge(r.status) }],
    fields: [{ name: "number", label: "Number", required: true, placeholder: "13105550199" }, { name: "name", label: "Name" }, { name: "description", label: "Note" },
      { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["disabled", "Disabled"]] }],
    importPath: "caller-ids/import", importQuery: `?customer_id=${c.id}`, importHelp: "CSV columns: number, name, description.",
  });
  subList(rules, {
    path: "number-rules", screen: "customers", filter: { customer_id: c.id }, noun: "prefixes", newLabel: "Add prefix",
    intro: `Mode now: ${{ off: "off, the list is not used", block_listed: "numbers starting with these prefixes are blocked", only_listed: "only numbers starting with these prefixes may be called" }[c.restriction || "off"]}. Change the mode with Edit.`,
    columns: [{ label: "Number starts with", render: (r) => h("b", { class: "mono" }, r.prefix) }, { label: "Note", key: "description" }],
    fields: [{ name: "prefix", label: "Number starts with", required: true, placeholder: "1900" }, { name: "description", label: "Note" }],
    importPath: "number-rules/import", importQuery: `?customer_id=${c.id}`, importHelp: "CSV columns: prefix, description.",
  });
}
async function custCapacity(el, c, sipRes) {
  const held = can("live") ? (await GET("calls/live").catch(() => ({ rows: [] }))).rows.filter((r) => r.customer_id === c.id) : [];
  const per = {};
  held.forEach((r) => { per[r.sip_account] = (per[r.sip_account] || 0) + 1; });
  el.replaceChildren(h("div", { class: "stack" },
    kgrid(
      ktile("Customer max concurrent", Number(c.max_channels) ? fmtInt(c.max_channels) : "unlimited"),
      ktile("Customer max CPS", Number(c.cps_limit) ? fmtInt(c.cps_limit) : "unlimited"),
      ktile("Currently held", fmtInt(held.length), { caption: "calls in progress" }),
      ktile("SIP accounts allowed", Number(c.max_sip_accounts) ? fmtInt(c.max_sip_accounts) : "unlimited", { caption: `${fmtInt(sipRes.total)} in use` })),
    h("div", { class: "card" }, cardHead("Per SIP account"),
      table([
        { label: "Username", render: (r) => h("b", { class: "mono" }, r.username) },
        { label: "Max concurrent", num: true, render: (r) => (r.max_channels || "∞") },
        { label: "Held now", num: true, render: (r) => fmtInt(per[r.username] || 0) },
        { label: "Status", render: (r) => statusBadge(r.status) },
      ], sipRes.rows, { emptyTitle: "No SIP accounts." }))));
}
async function custAudit(el, c) {
  const rows = (await GET(`audit?q=${encodeURIComponent(`customers #${c.id}`)}&limit=200`)).filter((r) => r.target === `customers #${c.id}` || r.target.startsWith(`customers #${c.id} `));
  el.replaceChildren(h("div", { class: "card" }, cardHead("Audit trail", h("span", { class: "sub" }, `${fmtInt(rows.length)} entries`)),
    table([
      { label: "When", render: (r) => mono(fmtTime(r.created_at)) }, { label: "Who", render: (r) => r.username },
      { label: "Action", render: (r) => h("b", {}, r.action) }, { label: "Detail", render: (r) => h("span", { class: "muted" }, r.detail) },
      { label: "From", render: (r) => mono(r.ip) },
    ], rows, { emptyTitle: "No audit entries for this customer yet." })));
}
function custDelete(el, c) {
  el.replaceChildren(h("div", { class: "card card-body" },
    h("h3", { class: "form-heading" }, "Delete this customer"),
    h("p", {}, `${CUST_DELETE} This cannot be undone.`),
    h("p", { class: "muted" }, "If the customer asked for their data to be erased, the name is not kept: approve the request on System > Deletion requests, or delete here and then choose Deleted > Erase name on the customers page."),
    h("div", { class: "toolbar end" }, h("button", { class: "btn danger", onclick: busy(async () => {
      if (!await confirmBox(`Delete ${c.name}?`, "This cannot be undone.", "Delete", true, { impact: CUST_DELETE_IMPACT })) return;
      await run(() => api("DELETE", `customers/${c.id}`), "Customer deleted."); lookups(true); location.hash = "#/customers";
    }) }, "Delete customer"))));
}

async function sipTab(el, cust) {
  const load = async () => {
    const res = await GET(`sip-accounts?customer_id=${cust.id}&limit=200`);
    el.replaceChildren(
      h("div", { class: "toolbar" }, h("span", { class: "muted" }, `${res.total} account(s)${cust.max_sip_accounts ? ` of at most ${cust.max_sip_accounts}` : ""}`), h("div", { class: "spacer" }),
        can("sip", "edit") ? h("button", { class: "btn small", onclick: () => bulkSip(load, cust.id) }, "Create many") : null,
        can("sip", "edit") ? h("button", { class: "btn primary small", onclick: () => editSip(null, load, cust.id) }, icon("plus"), "Add SIP account") : null),
      h("div", { class: "card" }, table(sipColumns(true), res.rows, { onRow: (r) => editSip(r, load), emptyTitle: "No SIP accounts.", emptyText: "Add one so this customer can make calls." })));
  };
  await load();
}

async function moneyTab(el, cust, reload) {
  const bal = h("b", {}, fmtMoney(cust.balance, 4));
  const list = h("div");
  const loadLedger = async () => {
    const res = await GET(`ledger?customer_id=${cust.id}&from=2000-01-01&limit=200`);
    list.replaceChildren(table([
      { label: "When", render: (r) => fmtTime(r.created_at) },
      { label: "Invoice", render: (r) => r.invoice_no ? h("a", { href: "#", onclick: (e) => { e.preventDefault(); openInvoice(r.id, loadLedger); } }, r.invoice_no) : "" },
      { label: "Type", render: (r) => r.kind },
      { label: "Amount", num: true, render: (r) => h("span", { class: Number(r.amount) < 0 ? "bad" : "good" }, fmtMoney(r.amount, 4)) },
      { label: "Balance after", num: true, render: (r) => fmtMoney(r.balance_after, 4) },
      { label: "Paid", render: (r) => (r.paid ? "" : statusBadge("unpaid", "Not paid")) },
      { label: "Note", render: (r) => noPlus(r.note) },
      { label: "By", render: (r) => r.created_by },
    ], res.rows, { emptyTitle: "No payments yet." }));
    const c = await GET(`customers/${cust.id}`);
    bal.textContent = fmtMoney(c.balance, 4);
  };
  const parts = [h("div", { class: "note" }, "Balance now: ", bal, ". Calls take money off automatically; payments and corrections go here and are logged.")];
  if (can("billing", "edit")) {
    const f = form([
      { name: "amount", label: "Amount", type: "money", placeholder: "25.00", required: true },
      { name: "kind", label: "Type", type: "select", options: [["topup", "Payment (gets an invoice number)"], ["adjust", "Correction (+ or −)"], ["refund", "Refund"]] },
      { name: "note", label: "Note", placeholder: "Bank transfer 12 Jan" },
      { name: "unpaid", label: "Money received?", type: "bool", options: [["0", "Yes, it is paid"], ["1", "Not yet (credit now, collect later)"]], default: "0" },
    ]);
    const code = h("input", { type: "text", placeholder: "ABCD-EFGH-JKLM", "aria-label": "Voucher code" });
    parts.push(h("div", { class: "card card-body" }, h("h3", { class: "form-heading" }, "Add money"), f.el,
      h("div", { class: "toolbar end" }, h("button", { class: "btn primary", onclick: busy(async () => {
        await run(() => api("POST", `customers/${cust.id}/topup`, f.read()), "Balance updated.");
        f.inputs.amount.value = ""; f.inputs.note.value = ""; loadLedger(); reload();
      }) }, "Add to balance"))),
    h("div", { class: "card card-body" }, h("h3", { class: "form-heading" }, "Use a voucher"),
      h("div", { class: "with-btn" }, code, h("button", { class: "btn", onclick: busy(async () => {
        const r = await run(() => api("POST", `customers/${cust.id}/voucher`, { code: code.value }));
        toast(`Voucher worth ${fmtMoney(r.amount)} added.`); code.value = ""; loadLedger(); reload();
      }) }, "Redeem"))));
  }
  parts.push(h("h3", { class: "form-heading" }, "History"), h("div", { class: "card" }, list));
  el.replaceChildren(...parts);
  await loadLedger();
}

/* Opens the customer's portal in a new tab, already signed in as them (a 1-hour staff session, audited). */
async function loginAsCustomer(c) {
  const tab = window.open("about:blank", "_blank"); // opened inside the click so pop-up blockers allow it
  try {
    const r = await run(() => api("POST", `customers/${c.id}/login-as`, {}));
    if (tab) tab.location = r.url; else location.href = r.url;
    toast(`Signed in to ${c.name}'s portal for one hour.`);
  } catch (e) { if (tab) tab.close(); throw e; }
}

async function portalTab(el, cust, reload) {
  const c = await GET(`customers/${cust.id}`);
  const on = !!c.portal_enabled;
  const editable = can("customers", "edit");
  const act = (body, msg) => busy(async () => {
    const r = await run(() => api("POST", `customers/${cust.id}/portal`, body), msg);
    reload();
    if (r && r.password) showOnce("Portal password", `Give this to ${c.name}. It is shown only once. They sign in at ${location.origin}/portal with ${c.email}.`, r.password);
    portalTab(el, cust, reload);
  });
  el.replaceChildren(h("div", {},
    h("div", { class: "note" }, on ? `The portal is on. ${c.name} signs in with ${c.email} at ${location.origin}/portal.` : "The portal is off. On the portal customers see their calls, balance and invoices, top up, and read their SIP settings."),
    !c.email ? h("p", { class: "bad" }, "Add an email on Details first: it is the portal sign-in.") : null,
    editable && c.email ? h("div", { class: "toolbar" },
      on ? [h("button", { class: "btn", onclick: act({ enabled: true, generate: true }, "New password made.") }, "Make a new password"),
        h("button", { class: "btn", onclick: act({ enabled: true, generate: true, send_welcome: true }, "New password sent by email.") }, "Email a new password"),
        h("button", { class: "btn danger", onclick: act({ enabled: false }, "Portal turned off.") }, "Turn off")]
        : [h("button", { class: "btn primary", onclick: act({ enabled: true, generate: true }, "Portal turned on.") }, "Turn on and make a password"),
          h("button", { class: "btn", onclick: act({ enabled: true, generate: true, send_welcome: true }, "Portal turned on and welcome email sent.") }, "Turn on and email the password")]) : null));
}

// ------------------------------------------------------------------ SIP accounts
const sipColumns = (inCustomer) => [
  { label: "Username", render: (r) => h("b", { class: "mono" }, r.username) },
  inCustomer ? null : { label: "Customer", render: (r) => nameIn(state.lk.customers, r.customer_id) },
  { label: "Sign-in", render: (r) => (r.auth_type === "ip" ? `IP ${r.ip_allow}` : "Password") },
  { label: "Short no.", render: (r) => r.alias, cls: "mono" },
  { label: "Caller ID", render: (r) => noPlus(r.callerid), cls: "mono" },
  { label: "Calls at once", num: true, render: (r) => (r.max_channels || "∞") },
  { label: "Status", render: (r) => statusBadge(r.status) },
].filter(Boolean);
// codecs: a multi-select; the row's own codecs come first in their saved order, so saving never reorders them.
// Saved as "ulaw,alaw".
const codecField = (row) => ({ name: "codecs", label: "Codecs", type: "multiselect", join: ",", default: "ulaw,alaw", help: "Offered in the order listed.",
  options: [...new Set([...String(row?.codecs || "ulaw,alaw").split(",").map((c) => c.trim()).filter(Boolean), "ulaw", "alaw", "g729", "g722", "opus", "gsm"])].map((c) => [c, c]) });
const sipBatch = () => [
  { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["disabled", "Disabled"]] },
  { name: "customer_id", label: "Customer", type: "select", int: true, options: opts(state.lk.customers) },
  { name: "codecs", label: "Codecs" },
  { name: "nat", label: "Behind NAT", type: "select", options: [["yes", "Yes"], ["no", "No"]] },
  { name: "dtmf_mode", label: "Keypad tones (DTMF)", type: "select", options: [["rfc4733", "RFC 4733"], ["inband", "In audio"], ["info", "SIP INFO"], ["auto", "Auto"]] },
  { name: "max_channels", label: "Calls at once", type: "number" },
  { name: "max_contacts", label: "Phones at once", type: "number" },
  { name: "qualify_seconds", label: "Check phone every (seconds)", type: "number" },
  { name: "callerid", label: "Caller ID" },
];
async function pageSip(root) {
  const strip = h("div", { class: "kgrid kstrip" });
  const listEl = h("div");
  root.replaceChildren(strip, listEl);
  const count = (qs) => GET(`sip-accounts?limit=1&${qs}`).then((r) => r.total).catch(() => null);
  const tiles = () => Promise.all([count(""), count("status=active"), count("auth_type=ip"), count("auth_type=password"), count("status=disabled")]).then(([all, act, ip, pw, dis]) => {
    strip.replaceChildren(
      ktile("SIP accounts", all != null ? fmtInt(all) : null, { sub: act != null ? `${fmtInt(act)} enabled` : null }),
      ktile("Password sign-in", pw != null ? fmtInt(pw) : null, { sub: "username + secret" }),
      ktile("IP sign-in", ip != null ? fmtInt(ip) : null, { sub: "trusted by address" }),
      ktile("Disabled", dis != null ? fmtInt(dis) : null, { sub: "refused at sign-in", tone: dis ? "warn" : "" }));
  });
  const ed = can("sip", "edit");
  await listPage(listEl, {
    onLoaded: () => tiles(), // first paint and after every create, edit or delete
    path: "sip-accounts", screen: "sip", newLabel: "New SIP account", searchHint: "Search username, short number, caller ID or IP", facetsLabel: "Status",
    facets: [
      { label: "Active", group: "Status", params: { status: "active" } }, { label: "Disabled", group: "Status", params: { status: "disabled" } },
      { label: "Password", group: "Sign-in", params: { auth_type: "password" } }, { label: "IP address", group: "Sign-in", params: { auth_type: "ip" } },
    ],
    filters: [
      { name: "customer_id", label: "Any customer", options: state.lk.customers.map((c) => [c.id, c.name]) },
    ],
    columns: sipColumns(false),
    batch: { fields: sipBatch(), delete: true, deleteText: "Phones using these accounts stop working at once." },
    importHelp: "CSV with a header row: customer_id, username, secret, auth_type, ip_allow, callerid, max_channels…",
    extraButtons: (load) => ed ? h("button", { class: "btn", onclick: () => bulkSip(load) }, "Create many") : null,
    emptyTitle: "No SIP accounts yet.", emptyText: state.lk.customers.length ? "Create one for a customer." : "Create a customer first.",
    footNote: "Each account belongs to one customer and uses that customer's plan.",
    onNew: (load) => editSip(null, load),
    onRow: (r, load) => editSip(r, load),
    headActions: true,
    actions: (r, load) => [
      { label: "Edit", icon: "l-edit", run: () => editSip(r, load) },
      ed ? { label: "Allowlist", icon: "l-shield", tone: "brand", run: () => sipAllowlist(r, load) } : null,
      ed ? { label: "Delete", icon: "l-trash", tone: "crit", run: async () => {
        if (!await confirmBox(`Delete SIP account ${r.username}?`, "Phones using it stop working at once.", "Delete", true,
          { impact: ["Phones signed in with this account are refused", "Its call records stay"] })) return;
        await run(() => api("DELETE", `sip-accounts/${r.id}`), "Deleted."); load(); lookups(true);
      } } : null,
    ],
    rowMenu: (r, load) => [
      { label: "Open customer", onSelect: () => { location.hash = `#/customers?id=${r.customer_id}`; } },
      ed ? { label: r.status === "active" ? "Disable" : "Enable", destructive: r.status === "active", onSelect: async () => {
        await run(() => api("PATCH", `sip-accounts/${r.id}`, { status: r.status === "active" ? "disabled" : "active" }), "Saved."); load();
      } } : null,
    ],
  });
}
/* sipAllowlist: the addresses an account may sign in or call from. */
function sipAllowlist(r, reload) {
  const f = form([
    { name: "ip_allow", label: "Allowed IPs", placeholder: "203.0.113.10, 198.51.100.0/24", help: "For IP sign-in: calls from these addresses use this account. Commas between." },
    { name: "permit", label: "Allow sign-in only from", placeholder: "203.0.113.0/24", help: "Optional. Password sign-in is refused from anywhere else." },
    { name: "deny", label: "Refuse sign-in from", placeholder: "0.0.0.0/0" },
  ], r);
  const close = drawer(`Allowlist · ${r.username}`, f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
    await run(() => api("PATCH", `sip-accounts/${r.id}`, f.read()), "Allowlist saved."); close(); reload();
  }) }, "Save")], { sub: "Changes reach the phone system at once." });
}
function bulkSip(reload, customerID) {
  const f = form([
    { name: "customer_id", label: "Customer", type: "select", int: true, options: opts(state.lk.customers), default: customerID, readonly: !!customerID },
    { name: "count", label: "How many", type: "number", default: 5 },
    { name: "prefix", label: "Usernames start with", default: "u", help: "Numbered: u0001, u0002… Passwords are random." },
  ]);
  const close = drawer("Create many SIP accounts", h("div", {}, h("div", { class: "note" }, "You get a CSV with every username and password; it is shown only once."), f.el), [
    h("button", { class: "btn primary", onclick: busy(async () => {
      const v = f.read(); if (customerID) v.customer_id = customerID;
      const r = await run(() => api("POST", "sip-accounts/bulk", v));
      close(); reload(); lookups(true);
      downloadText(`sip-accounts-${today()}.csv`, r.csv);
      toast(`${fmtInt(r.created)} SIP accounts created. The CSV is downloading.`);
    }) }, "Create accounts")]);
}
function editSip(row, reload, fixedCustomer) {
  const editable = can("sip", "edit");
  const f = form([
    { type: "heading", label: "Sign-in" },
    { name: "customer_id", label: "Customer", type: "select", int: true, required: true, options: opts(state.lk.customers), default: fixedCustomer },
    { name: "username", label: "Username", required: true, default: row ? undefined : "u" + Math.floor(100000 + Math.random() * 900000) },
    { name: "auth_type", label: "Sign-in", type: "select", options: [["password", "Username and password"], ["ip", "IP address only"]] },
    { name: "secret", label: "Password", type: "password", default: row ? undefined : genSecret(), help: "For password sign-in. Press New for a strong one." },
    { name: "ip_allow", label: "Allowed IPs", placeholder: "203.0.113.10, 198.51.100.0/24", help: "For IP sign-in. Commas between addresses." },
    { name: "tech_prefix", label: "Tech prefix", help: "IP lines sharing an address are told apart by this prefix; it is removed before routing." },
    { type: "heading", label: "Calls" },
    { name: "alias", label: "Short number", help: "Other lines on this switch call this number for free." },
    { name: "callerid", label: "Caller ID", help: "Number shown to the person called. Empty keeps what the phone sends." },
    { name: "max_channels", label: "Calls at once", type: "number", default: 0, help: "0 means no limit." },
    codecField(row),
    { type: "heading", label: "Phone connection" },
    { name: "nat", label: "Behind NAT", type: "select", options: [["yes", "Yes (most phones)"], ["no", "No"]] },
    { name: "dtmf_mode", label: "Keypad tones (DTMF)", type: "select", options: [["rfc4733", "RFC 4733 (default)"], ["inband", "In audio"], ["info", "SIP INFO"], ["auto", "Auto"]] },
    { name: "max_contacts", label: "Phones at once", type: "number", default: 1 },
    { name: "qualify_seconds", label: "Check phone every (seconds)", type: "number", default: 0, help: "0 turns the check off." },
    { name: "permit", label: "Allow sign-in only from", placeholder: "203.0.113.0/24", help: "Optional networks, commas between." },
    { name: "deny", label: "Refuse sign-in from", placeholder: "0.0.0.0/0" },
    { name: "description", label: "Note" },
    { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["disabled", "Disabled"]] },
  ], row || { nat: "yes", dtmf_mode: "rfc4733", status: "active" });
  let close;
  const save = busy(async () => {
    const v = f.read();
    if (row) await run(() => api("PATCH", `sip-accounts/${row.id}`, v), "Saved.");
    else await run(() => api("POST", "sip-accounts", v), "SIP account created.");
    close(); reload(); lookups(true);
  });
  const acts = editable ? [h("button", { class: "btn primary", onclick: save }, row ? "Save changes" : "Create SIP account")] : [];
  if (row && editable) acts.unshift(h("button", { class: "btn danger", onclick: busy(async () => {
    if (!await confirmBox("Delete this SIP account?", "Phones using it stop working at once.", "Delete", true)) return;
    await run(() => api("DELETE", `sip-accounts/${row.id}`), "Deleted."); close(); reload(); lookups(true);
  }) }, "Delete"));
  close = drawer(row ? `SIP account ${row.username}` : "New SIP account", h("div", {}, h("div", { class: "note" }, "Changes reach the phone system at once. No reload, no dropped calls."), f.el), acts);
}

// ------------------------------------------------------------------ carriers
async function pageCarriers(root) {
  const ed = can("carriers", "edit");
  const strip = h("div", { class: "kgrid kstrip" });
  root.replaceChildren(strip);
  state.head?.setBadges?.(h("span", { class: "badge warn nodot" }, "Rewrites the phone configuration on save"));
  if (ed) state.head?.setRight?.(h("button", { class: "btn primary", type: "button", onclick: () => editCarrier(null, () => reload()) }, icon("plus"), "Add trunk"));
  const provOf = {};
  let live = { available: false, trunks: {} };
  const auth = (r) => (r.username ? "AUTH" : "IP");
  const lv = (r) => live.trunks[String(r.id)] || {};
  // Registration: what Asterisk says now. IP trunks never register (they are trusted by address).
  const regState = (r) => {
    if (!r.register) return auth(r) === "IP" ? "ip" : "none";
    if (!live.available) return "unknown";
    const s = lv(r).registration || "";
    return s === "Registered" ? "ok" : s ? "fail" : "unknown";
  };
  const farState = (r) => { const s = lv(r).far_end; return !live.available || !s ? "unknown" : s === "Avail" ? "ok" : s === "Unavail" || s === "Unreachable" ? "fail" : "nq"; };
  const attention = (r) => r.status === "active" && (regState(r) === "fail" || farState(r) === "fail");
  const reload = await localList(root, {
    key: "carriers", searchHint: "Search name, provider or host",
    fetch: async () => {
      const [res, pv, lvRes] = await Promise.all([GET("carriers?limit=500"), GET("providers-view").catch(() => null), GET("carriers-live").catch(() => null)]);
      live = lvRes && lvRes.trunks ? lvRes : { available: false, trunks: {} };
      const rows = res.rows || [];
      const provs = (pv && (pv.rows || pv.providers)) || [];
      for (const k of Object.keys(provOf)) delete provOf[k];
      const byId = Object.fromEntries(provs.map((p) => [p.id, p.name]));
      for (const r of rows) if (r.provider_id && byId[r.provider_id]) provOf[r.id] = byId[r.provider_id];
      for (const p of provs) for (const n of String(p.trunk_names || "").split(", ").filter(Boolean)) { const c = rows.find((x) => x.name === n); if (c && !provOf[c.id]) provOf[c.id] = p.name; }
      return rows;
    },
    onData: (rows) => {
      const on = rows.filter((r) => r.status === "active").length;
      const regd = rows.filter((r) => regState(r) === "ok").length;
      const att = rows.filter(attention).length;
      strip.replaceChildren(
        ktile("Trunks", fmtInt(rows.length), { sub: `${fmtInt(on)} enabled` }),
        ktile("Registered", fmtInt(regd), { sub: live.available ? "carrier accepted" : "status unavailable" }),
        ktile("Needs attention", fmtInt(att), { sub: "registration failing or carrier unreachable", tone: att ? "warn" : "" }),
        ktile("IP-based", fmtInt(rows.filter((r) => auth(r) === "IP").length), { sub: "never register" }));
    },
    chips: [
      { label: "Enabled", group: "Status", test: (r) => r.status === "active" }, { label: "Disabled", group: "Status", test: (r) => r.status !== "active" },
      { label: "Registered", group: "Registration", test: (r) => regState(r) === "ok" },
      { label: "Registration failing", group: "Registration", test: (r) => regState(r) === "fail" },
      { label: "Needs attention", group: "Registration", test: attention },
    ],
    search: (r) => `${r.name} ${r.company || ""} ${r.host} ${provOf[r.id] || ""}`,
    columns: [
      { label: "Trunk", key: "name", render: (r) => h("div", { class: "cell-2" }, h("b", {}, r.name), r.company ? h("span", { class: "faint small" }, r.company) : null) },
      { label: "Auth", key: "auth", render: (r) => h("span", { class: "badge nodot" }, auth(r)) },
      { label: "Provider", key: "provider", render: (r) => (provOf[r.id] ? h("span", { class: "badge info nodot" }, provOf[r.id]) : h("span", { class: "faint", title: "No provider is set, so this trunk's costs are not grouped under one." }, "—")) },
      { label: "Host", key: "host", render: (r) => mono(`${r.host}:${r.port || 5060}`) },
      { label: "Transport", key: "transport", render: (r) => String(r.transport || "udp").toUpperCase() },
      { label: "Registration", key: "registration", render: (r) => {
        const st = regState(r), d = lv(r);
        if (st === "ip") return h("span", { class: "badge nodot" }, "IP auth");
        if (st === "none") return h("span", { class: "badge nodot", title: "This trunk has a login but does not register. Turn on Register with the carrier if they ask for it." }, "Does not register");
        if (st === "unknown") return h("span", { class: "badge nodot", title: live.available ? "Asterisk has not reported this registration yet." : "The phone system is not answering, so the state can't be read." }, "Unknown");
        return h("span", { class: "badge " + (st === "ok" ? "ok" : "err"), title: d.registration_detail || "" }, d.registration || "Failing");
      } },
      { label: "Far end", key: "far_end", render: (r) => {
        const st = farState(r), d = lv(r);
        if (st === "unknown") return h("span", { class: "faint", title: "Set Check carrier every (seconds) to watch this trunk." }, "—");
        if (st === "nq") return h("span", { class: "badge nodot", title: "Checking is off for this trunk. Set Check carrier every (seconds) to watch it." }, "Not checked");
        return h("div", { class: "cell-2" }, h("span", { class: "badge " + (st === "ok" ? "ok" : "err") }, st === "ok" ? "Avail" : "Unreachable"),
          st === "ok" && d.rtt_ms ? h("span", { class: "faint small mono" }, `${Math.round(d.rtt_ms)} ms`) : null);
      } },
      { label: "Prefix in/out", key: "tech_prefix", render: (r) => {
        const parts = [r.strip_digits ? `strip ${r.strip_digits}` : "", r.tech_prefix ? `add ${r.tech_prefix}` : ""].filter(Boolean);
        return parts.length ? mono(parts.join(" ")) : h("span", { class: "faint" }, "—");
      } },
      { label: "Concurrent", key: "max_channels", num: true, render: (r) => (r.max_channels ? fmtInt(r.max_channels) : "Unlimited") },
      { label: "Balance", key: "balance", num: true, render: (r) => h("span", { class: Number(r.balance) < 0 ? "bad" : "" }, fmtMoney(r.balance)) },
      { label: "Status", key: "status", render: (r) => statusBadge(r.status, r.status === "active" ? "Active" : "Disabled") },
    ],
    footNote: "Registration and Far end are read live from the phone system on each load, not stored.",
    emptyTitle: "No trunks yet.", emptyText: "Add the carrier that will carry your calls.",
    onRow: (r, load) => editCarrier(r, load),
    rowMenu: (r, load) => [
      { label: "Edit", onSelect: () => editCarrier(r, load) },
      ed ? { label: r.status === "active" ? "Disable" : "Enable", destructive: r.status === "active", onSelect: async () => {
        await run(() => api("PATCH", `carriers/${r.id}`, { status: r.status === "active" ? "disabled" : "active" }), "Saved."); load();
      } } : null,
    ],
  });
}
const rateFields = (withFree, withGroup) => [
  { name: "prefix", label: "Prefix", required: true, placeholder: "44" },
  { name: "description", label: "Destination", placeholder: "United Kingdom" },
  { name: "rate", label: "Rate per minute", type: "money", required: true, placeholder: "0.0125" },
  { name: "connect_fee", label: "Connect fee", type: "money", default: "0" },
  { name: "increment", label: "Billing step (seconds)", type: "number", default: 60 },
  { name: "min_seconds", label: "Minimum seconds", type: "number", default: 0 },
  withFree ? { name: "free_seconds", label: "Free seconds", type: "number", default: 0, help: "Calls this short are not charged." } : null,
  withGroup ? { name: "route_group_id", label: "Route group for this prefix", type: "select", int: true, options: opts(state.lk.route_groups, "Same as the plan") } : null,
  withGroup ? { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["disabled", "Disabled (prefix cannot be called)"]] } : null,
].filter(Boolean);
async function editCarrier(row, reload) {
  const editable = can("carriers", "edit");
  const pv = await GET("providers-view").catch(() => null);
  const provs = (pv && (pv.rows || pv.providers)) || [];
  const isAuth = !!(row && row.username);
  // Laid out like the Any Call trunk sheet: one column, each field explained under it.
  const f = form([
    provs.length ? { name: "provider_id", label: "Carrier provider", type: "select", int: true, nullable: true, options: opts(provs, "No provider"),
      help: "The company this trunk buys from. Its payments and balance are kept on the provider." } : null,
    { name: "name", label: "Trunk name", required: true, help: "Shown in route groups and call records." },
    { name: "company", label: "Company", help: "Optional. The carrier's company name, for your records." },
    { name: "auth_mode", label: "Authentication", type: "select", required: true, options: [["ip", "IP: the carrier knows us by our address"], ["auth", "AUTH: we sign in with a username and password"]],
      help: "IP trunks need only a host. AUTH trunks need the login the carrier gave you. AUTH alone does not register: that is the switch below." },
    { name: "host", label: "Host", required: true, placeholder: "sip.carrier.example", help: "The carrier's SIP address or IP." },
    { name: "port", label: "Port", type: "number", default: 5060 },
    { name: "transport", label: "Transport", type: "select", options: [["udp", "UDP"], ["tcp", "TCP"]] },
    { name: "inbound_ips", label: "Inbound IPs", placeholder: "203.0.113.10, 198.51.100.0/24", help: "Other addresses this carrier sends calls from. The host above is always trusted." },
    { name: "username", label: "Username", help: "AUTH trunks only." },
    { name: "secret", label: "Password", type: "password", help: "AUTH trunks only. Leave as it is to keep the saved password." },
    { name: "register", label: "Register with the carrier", type: "bool", help: "Only if the carrier asks for it: the switch signs in to them every few minutes." },
    { name: "from_user", label: "From user", help: "Rarely needed. Sent as the From user part." },
    { name: "from_domain", label: "From domain", help: "Rarely needed. Sent as the From domain." },
    codecField(row),
    { name: "dtmf_mode", label: "Keypad tones (DTMF)", type: "select", options: [["rfc4733", "RFC 4733 (default)"], ["inband", "In audio"], ["info", "SIP INFO"], ["auto", "Auto"]] },
    { name: "strip_digits", label: "Remove prefix (digits)", type: "number", default: 0, help: "How many digits to take off the front of the number before it is sent." },
    { name: "tech_prefix", label: "Add prefix", placeholder: "4455#", help: "Put in front of every number sent to this carrier (their tech prefix)." },
    { name: "cli_strip", label: "Caller ID: remove first digits", type: "number", default: 0 },
    { name: "cli_prefix", label: "Caller ID: add in front", placeholder: "+", help: "Some carriers want the caller ID with a + or a country code." },
    { name: "max_channels", label: "Max concurrent calls", type: "number", default: 0, help: "0 means no limit." },
    { name: "qualify_seconds", label: "Check carrier every (seconds)", type: "number", default: 60, help: "Sends a check so Far end shows whether the carrier answers. 0 turns checking off." },
    { name: "stop_at_zero", label: "When our prepaid balance with them runs out", type: "bool", options: [["1", "Stop sending calls"], ["0", "Keep sending calls"]], default: "0" },
    { name: "status", label: "Trunk active", type: "select", options: [["active", "Active"], ["disabled", "Disabled"]], help: "A disabled trunk is skipped by routing but stays in its route groups." },
  ], { ...(row || { transport: "udp", status: "active", dtmf_mode: "rfc4733", qualify_seconds: 60 }), auth_mode: isAuth ? "auth" : "ip" });
  // IP trunks hide the login fields, like the Any Call sheet.
  const loginRows = ["username", "secret", "register"].map((n) => f.inputs[n]?.closest(".field")).filter(Boolean);
  const syncAuth = () => { const ip = f.inputs.auth_mode?.value === "ip"; for (const el of loginRows) el.hidden = ip; };
  f.inputs.auth_mode?.addEventListener("change", syncAuth); syncAuth();
  const payload = () => {
    const v = f.read();
    if (v.auth_mode === "ip") { v.username = ""; v.secret = ""; v.register = 0; }
    else if (!String(v.username || "").trim()) throw new Error("An AUTH trunk needs the username the carrier gave you.");
    delete v.auth_mode;
    if (!provs.length) delete v.provider_id;
    return v;
  };
  let close;
  const save = busy(async () => {
    let v;
    try { v = payload(); } catch (e) { if (e.message) toast(e.message, "err"); return; }
    if (row) await run(() => api("PATCH", `carriers/${row.id}`, v), "Saved.");
    else { await run(() => api("POST", "carriers", v), "Trunk added."); close(); }
    reload(); lookups(true);
  });
  const sub = "Changes apply to the live switch configuration on save.";
  if (!row) { close = drawer("Add trunk", f.el, [h("button", { class: "btn primary", onclick: save }, "Add trunk")], { sub }); return; }
  const t = tabs([
    { key: "details", label: "Details", el: f.el },
    { key: "rates", label: "Buy prices", load: (el) => subList(el, {
      path: "carrier-rates", screen: "carriers", filter: { carrier_id: row.id }, noun: "prefixes", newLabel: "Add price", search: "Search prefix or name",
      intro: "What this carrier charges you. Used for cheapest-first routing, profit, and to skip carriers that would lose money.",
      columns: [{ label: "Prefix", render: (r) => h("b", { class: "mono" }, r.prefix) }, { label: "Destination", key: "description" },
        { label: "Per minute", num: true, render: (r) => fmtRate(r.rate) }, { label: "Billing", num: true, render: (r) => `${r.min_seconds}/${r.increment}` }],
      fields: rateFields(false, false).filter((x) => x.name !== "connect_fee"), defaults: { increment: 60, min_seconds: 0 },
      importPath: `carriers/${row.id}/import`, importModes: true, importHelp: "CSV columns: prefix, description, rate, increment, min_seconds.",
    }) },
    { key: "balance", label: "Balance", load: (el) => carrierBalance(el, row, reload) },
  ]);
  close = drawer("Edit trunk", t.el, editable ? [
    h("button", { class: "btn danger", onclick: busy(async () => {
      if (!await confirmBox("Delete this trunk?", "Route groups lose it at once.", "Delete", true)) return;
      await run(() => api("DELETE", `carriers/${row.id}`), "Deleted."); close(); reload(); lookups(true);
    }) }, "Delete"),
    h("button", { class: "btn primary", onclick: save }, "Save changes")] : [], { wide: true, sub });
}
async function carrierBalance(el, row, reload) {
  const bal = h("b", {}, fmtMoney(row.balance, 4));
  const list = h("div");
  const load = async () => {
    const rows = await GET(`carriers/${row.id}/ledger`);
    list.replaceChildren(table([
      { label: "When", render: (r) => fmtTime(r.created_at) },
      { label: "Amount", num: true, render: (r) => fmtMoney(r.amount, 4) },
      { label: "Balance after", num: true, render: (r) => fmtMoney(r.balance_after, 4) },
      { label: "Note", key: "note" }, { label: "By", key: "created_by" },
    ], rows, { emptyTitle: "No payments to this carrier yet." }));
  };
  const f = form([{ name: "amount", label: "Amount paid to the carrier", type: "money", required: true }, { name: "note", label: "Note" }]);
  el.replaceChildren(
    h("div", { class: "note" }, "Our balance with this carrier: ", bal, ". Each call's cost is taken off. Set \"stop sending calls\" on Details to stop when it runs out."),
    can("carriers", "edit") ? h("div", { class: "card card-body" }, f.el, h("div", { class: "toolbar end" }, h("button", { class: "btn primary", onclick: busy(async () => {
      const r = await run(() => api("POST", `carriers/${row.id}/topup`, f.read()), "Carrier balance updated.");
      bal.textContent = fmtMoney(r.balance, 4); f.inputs.amount.value = ""; f.inputs.note.value = ""; load(); reload();
    }) }, "Add payment"))) : null,
    h("div", { class: "card" }, list));
  await load();
}

// ------------------------------------------------------------------ route groups
const MODE = { priority: "Fixed order", lcr: "Cheapest first (LCR)", weighted: "Share by weight" };
async function pageRoutes(root) {
  await listPage(root, {
    path: "route-groups", screen: "routes", newLabel: "New route group",
    columns: [{ label: "Name", render: (r) => h("b", {}, r.name) }, { label: "Order", render: (r) => MODE[r.mode] || r.mode }],
    emptyTitle: "No route groups yet.", emptyText: "A route group is an ordered list of carriers. If one fails, the next is tried.",
    onNew: (load) => editRoute(null, load),
    onRow: (r, load) => editRoute(r, load),
  });
}
async function editRoute(row, reload) {
  const editable = can("routes", "edit");
  const f = form([
    { name: "name", label: "Name", required: true },
    { name: "mode", label: "Order", type: "select", options: [["priority", "Fixed order (the list below)"], ["lcr", "Cheapest first (uses buy prices)"], ["weighted", "Share calls by weight"]] },
  ], row || { mode: "priority" });
  let close;
  if (!row) {
    close = drawer("New route group", f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
      const r = await run(() => api("POST", "route-groups", f.read()), "Created."); close(); reload(); await lookups(true); editRoute(r, reload);
    }) }, "Create")]);
    return;
  }
  const carriers = state.lk.carriers || [];
  const chosen = (await GET(`route-groups/${row.id}/carriers`)).map((c) => ({ id: c.carrier_id, weight: c.weight || 1 }));
  const listEl = h("div", { class: "order-list" });
  const add = h("select", { "aria-label": "Add a carrier" });
  const hint = h("p", { class: "muted" });
  const paint = () => {
    const weighted = f.inputs.mode.value === "weighted";
    listEl.replaceChildren(...(chosen.length ? chosen.map((c, i) => h("div", { class: "order-item" },
      h("b", {}, i + 1), h("span", {}, nameIn(carriers, c.id)),
      weighted ? h("label", { class: "inline" }, "Weight ", h("input", { type: "number", min: 1, max: 1000, value: c.weight, class: "w-num", onchange: (e) => { c.weight = Math.max(1, Number(e.target.value) || 1); } })) : null,
      editable ? [
        h("button", { class: "btn small", disabled: i === 0, "aria-label": "Move up", onclick: () => { [chosen[i - 1], chosen[i]] = [chosen[i], chosen[i - 1]]; paint(); } }, "Up"),
        h("button", { class: "btn small", disabled: i === chosen.length - 1, "aria-label": "Move down", onclick: () => { [chosen[i + 1], chosen[i]] = [chosen[i], chosen[i + 1]]; paint(); } }, "Down"),
        h("button", { class: "btn small danger", onclick: () => { chosen.splice(i, 1); paint(); } }, "Remove")] : null))
      : [h("div", { class: "empty" }, "No carriers in this group yet.")]));
    add.replaceChildren(h("option", { value: "" }, "Add a carrier…"), ...carriers.filter((c) => !chosen.some((x) => x.id === c.id)).map((c) => h("option", { value: c.id }, c.name)));
    hint.textContent = { priority: "Calls try the first carrier, then the next on failure.", lcr: "Calls try the carrier with the lowest buy price for the number first. Carriers without a price for it are skipped.", weighted: "Calls are shared by weight: weight 3 gets three times the calls of weight 1. On failure the others are tried." }[f.inputs.mode.value];
  };
  add.onchange = () => { if (add.value) { chosen.push({ id: Number(add.value), weight: 1 }); paint(); } };
  f.inputs.mode.addEventListener("change", paint);
  paint();
  close = drawer(row.name, h("div", {}, f.el, h("h3", { class: "form-heading" }, "Carriers"), hint, listEl, editable ? h("div", { class: "order-add" }, picker(add, { label: "Add a carrier" })) : null,
    h("p", { class: "muted small" }, "Failover happens on the SIP codes listed in Settings.")), editable ? [
    h("button", { class: "btn danger", onclick: busy(async () => {
      if (!await confirmBox("Delete this route group?", "Rate plans using it will have no carriers.", "Delete", true)) return;
      await run(() => api("DELETE", `route-groups/${row.id}`), "Deleted."); close(); reload(); lookups(true);
    }) }, "Delete"),
    h("button", { class: "btn primary", onclick: busy(async () => {
      await run(async () => {
        await api("PATCH", `route-groups/${row.id}`, f.read());
        await api("PUT", `route-groups/${row.id}/carriers`, chosen.map((c, i) => ({ carrier_id: c.id, priority: i + 1, weight: c.weight })));
      }, "Saved.");
      close(); reload();
    }) }, "Save changes")] : []);
}

// ------------------------------------------------------------------ rate plans
/* localList: a list whose rows all fit in one request (plans, trunks). Search, chips with counts, Columns,
   Export, Rows and paging run in the browser; the table is the kit's table card. Returns load(). */
async function localList(root, cfg) {
  // cfg.urlKey keeps a nested list's filters in the hash under its own prefix
  const isPage = !!cfg.urlKey || root === state.pageRoot;
  const hp = isPage ? listHash(cfg.urlKey) : new URLSearchParams();
  const chipList = cfg.chips || [];
  // cfg.chip picks the chip shown first: its key, its label, or its index in cfg.chips
  const startChip = cfg.chip == null ? 0 : typeof cfg.chip === "number" ? cfg.chip + 1 : chipList.findIndex((c) => c.key === cfg.chip || c.label === cfg.chip) + 1;
  // chips: several can be ticked; a row shows when it passes ANY ticked chip. The hash keeps "f=1,3" ("f=0": none).
  const startSet = startChip > 0 ? [startChip] : [];
  let q = hp.get("q") || "", chip = new Set(hp.has("f") ? idxList(hp.get("f"), chipList.length) : startSet), offset = 0, size = Number(store.get("acs-rows", 0)) || 50, rows = null, err = null;
  const chipKey = (set) => [...set].sort((a, b) => a - b).join(",") || "0";
  // cfg.filters: [{name, label, options:[[v,l]], test(r, v)?, multi}] — checkbox lists in the Filters panel, matched in
  // the browser: a row passes when it matches ANY chosen value (test(r, v), or String(r[name]) === v). multi:false = one value.
  const filters = (cfg.filters || []).filter(Boolean).map((f) => {
    const el = h("select", { "aria-label": f.label, onchange: () => { offset = 0; paint(); } }, h("option", { value: "" }, f.any || "Any"), f.options.map(([v, l]) => h("option", { value: v }, l)));
    el.dataset.name = f.name; el.dataset.flabel = f.title || f.label;
    if (f.multi === false) el.dataset.multi = "0";
    filterDefault(el, "");
    if (hp.get(f.name)) filterSet(el, hp.get(f.name));
    el.spec = f;
    // counts beside each option: rows that pass the search, the chips and every other filter
    el.fcounts = () => {
      const base = rows ? rows.filter((r) => matchQ(r, el) && matchChips(r)) : [];
      return new Map([["", base.length], ...f.options.map(([v]) => [String(v), base.filter((r) => one(el, r, String(v))).length])]);
    };
    return el;
  });
  // cfg.dateRange: true | {field} (default created_at) — From/To in the panel, matched on the row's day
  const dField = cfg.dateRange ? (cfg.dateRange.field || "created_at") : null;
  const dates = dField ? ["from", "to"].map((k) => {
    const el = h("input", { type: "date", "aria-label": k === "from" ? "From" : "To", onchange: () => { offset = 0; paint(); } });
    el.dataset.name = k; filterDefault(el, ""); if (hp.get(k)) el.value = hp.get(k);
    return el;
  }) : [];
  const dayOf = (v) => { if (!v) return ""; const t = new Date(v); return isNaN(t) ? String(v).slice(0, 10) : isoDay(t); };
  const one = (el, r, v) => (el.spec.test ? el.spec.test(r, v) : String(r[el.spec.name] ?? "") === v);
  const matchF = (r, skip) => filters.every((el) => el === skip || !el.value || filterValues(el).some((v) => one(el, r, v))) &&
    (!dField || ((!dates[0].value || dayOf(r[dField]) >= dates[0].value) && (!dates[1].value || dayOf(r[dField]) <= dates[1].value)));
  const matchQ = (r, skip) => (!q || cfg.search(r).toLowerCase().includes(q.toLowerCase())) && matchF(r, skip);
  const matchChips = (r) => {
    if (!chip.size) return true;
    const by = new Map();
    for (const i of chip) { const c = chipList[i - 1]; if (c) (by.get(c.group || "") || by.set(c.group || "", []).get(c.group || "")).push(c); }
    return [...by.values()].every((list) => list.some((c) => c.test(r)));
  };
  const slot = h("div");
  root.append(slot);
  const saveHash = () => {
    if (!isPage) return;
    writeListHash(cfg.urlKey, [["q", q], ["f", chipKey(chip) !== chipKey(startSet) ? chipKey(chip) : ""], ...[...filters, ...dates].map((el) => [el.dataset.name, el.value])]);
  };
  const text = (c, r) => { const v = c.render ? c.render(r) : r[c.key]; return v instanceof Node ? v.textContent : (v ?? ""); };
  const paint = () => {
    const chips = cfg.chips || [];
    saveHash();
    const shown = rows ? rows.filter((r) => matchQ(r) && matchChips(r)) : null;
    const pickChips = (idx) => { chip = new Set(idx); offset = 0; paint(); };
    if (shown && offset >= shown.length) offset = 0;
    slot.replaceChildren(table(cfg.columns, shown ? shown.slice(offset, offset + size) : null, {
      card: true, error: err, onRetry: () => load(), columnsKey: cfg.key, footNote: cfg.footNote,
      toolbar: { search: { value: q, placeholder: cfg.searchHint || "Search…", onInput: (v) => { q = v; offset = 0; paint(); const i = slot.querySelector(".tsearch input"); if (i) { i.focus(); i.setSelectionRange(i.value.length, i.value.length); } } },
        chips: chips.length ? chips.map((c, i) => ({ label: c.label, group: c.group, count: rows ? rows.filter((r) => matchQ(r) && c.test(r)).length : null, on: chip.has(i + 1),
          onClick: () => { const n = new Set(chip); n.has(i + 1) ? n.delete(i + 1) : n.add(i + 1); pickChips(n); } })) : null,
        onChips: chips.length ? (idx) => pickChips(idx.map((i) => i + 1)) : null, chipsAll: rows ? rows.filter((r) => matchQ(r)).length : null,
        filterLabel: cfg.chipsLabel, filters: filters.length || dates.length ? [...dates, ...filters] : null,
        onRefresh: () => load(),
        onExport: () => { const cols = cfg.columns.filter((c) => c && c.label); downloadText(`${cfg.key}-${today()}.csv`, [cols.map((c) => csvCell(c.label)).join(","), ...(shown || []).map((r) => cols.map((c) => csvCell(text(c, r))).join(","))].join("\n")); } },
      onRow: cfg.onRow ? (r) => cfg.onRow(r, load) : null, actions: cfg.actions ? (r) => cfg.actions(r, load) : null, rowMenu: cfg.rowMenu ? (r) => cfg.rowMenu(r, load) : null,
      emptyTitle: q || chip.size || filters.some((e) => e.value) || dates.some((e) => e.value) ? "Nothing matches those filters" : cfg.emptyTitle,
      emptyText: q || chip.size || filters.some((e) => e.value) || dates.some((e) => e.value) ? "Clear the search or the filters." : cfg.emptyText,
      pager: shown ? { offset, size, total: shown.length, onPage: (o) => { offset = o; paint(); }, onSize: (n) => { size = n; offset = 0; store.set("acs-rows", n); paint(); } } : null,
    }));
  };
  async function load() {
    try { rows = await cfg.fetch(); err = null; } catch (e) { err = e; rows = []; }
    cfg.onData?.(rows);
    paint();
  }
  paint();
  await load();
  return load;
}

async function pagePlans(root) {
  const lk = state.lk, ed = can("plans", "edit");
  const strip = h("div", { class: "kgrid kstrip" });
  root.replaceChildren(strip);
  state.head?.setBadges?.(h("span", { class: "badge warn nodot" }, "Shared between customers"));
  if (ed) state.head?.setRight?.(h("button", { class: "btn primary", type: "button", onclick: () => editPlan(null, () => reload()) }, icon("plus"), "Create plan"));
  const custCount = {}, rateCount = {};
  const reload = await localList(root, {
    key: "rate-plans", searchHint: "Search name or tech prefix",
    fetch: async () => {
      const [plans, cust] = await Promise.all([GET("rate-plans?limit=500"), can("customers") ? GET("customers?limit=500").catch(() => null) : null]);
      const list = plans.rows || [];
      for (const k of Object.keys(custCount)) delete custCount[k];
      if (cust && cust.total <= (cust.rows || []).length) for (const c of cust.rows) custCount[c.rate_plan_id] = (custCount[c.rate_plan_id] || 0) + 1;
      else if (can("customers")) await Promise.all(list.map((p) => GET(`customers?limit=1&rate_plan_id=${p.id}`).then((r) => { custCount[p.id] = r.total; }).catch(() => {})));
      await Promise.all(list.map((p) => GET(`rates?plan_id=${p.id}&limit=1`).then((r) => { rateCount[p.id] = r.total; }).catch(() => {})));
      return list;
    },
    onData: (rows) => {
      const routable = rows.filter((r) => r.route_group_id).length, pre = rows.filter((r) => r.tech_prefix).length;
      const used = rows.filter((r) => custCount[r.id]).length, empty = rows.filter((r) => !rateCount[r.id]).length;
      strip.replaceChildren(
        ktile("Plans", fmtInt(rows.length), { sub: `${fmtInt(routable)} routable` }),
        ktile("In use", fmtInt(used), { sub: "have customers" }),
        ktile("Tech prefix set", fmtInt(pre), { sub: `of ${fmtInt(rows.length)}` }),
        ktile("No prices", fmtInt(empty), { sub: "calls are refused", tone: empty ? "warn" : "" }));
    },
    chips: [
      { label: "Routable", group: "Routing", test: (r) => !!r.route_group_id }, { label: "Not routable", group: "Routing", test: (r) => !r.route_group_id },
      { label: "In use", group: "Customers", test: (r) => !!custCount[r.id] }, { label: "Unused", group: "Customers", test: (r) => !custCount[r.id] },
    ],
    search: (r) => `${r.name} ${r.tech_prefix || ""}`,
    columns: [
      { label: "Plan", key: "name", render: (r) => r.name },
      { label: "Plan prefix", key: "tech_prefix", render: (r) => (r.tech_prefix ? mono(r.tech_prefix) : h("span", { class: "faint" }, "none")) },
      { label: "Trunk group", key: "route_group_id", render: (r) => (r.route_group_id ? nameIn(lk.route_groups, r.route_group_id) : h("span", { class: "bad" }, "no trunk group")) },
      { label: "Customers", key: "customers", num: true, render: (r) => (custCount[r.id] != null ? fmtInt(custCount[r.id]) : "—") },
      { label: "Billing", key: "prices", render: (r) => (rateCount[r.id] ? h("span", { class: "badge ok" }, `${fmtInt(rateCount[r.id])} ${rateCount[r.id] === 1 ? "price" : "prices"}`) : h("span", { class: "badge warn" }, "no prices")) },
      { label: "Starting credit", key: "starting_credit", num: true, render: (r) => fmtMoney(r.starting_credit) },
      { label: "Created", key: "created_at", render: (r) => fmtDate(dayKey(r.created_at)) },
      { label: "Status", key: "status", render: (r) => (r.route_group_id ? statusBadge("active", "Active") : statusBadge("warn", "Not routable")) },
    ],
    footNote: "A plan is shared: editing it changes every customer on it.",
    emptyTitle: "No rate plans yet.", emptyText: "A rate plan holds your selling prices and which trunk group carries the calls.",
    onRow: (r, load) => editPlan(r, load),
    actions: (r, load) => [{ label: "Rate sheet", icon: "l-list", run: () => editPlan(r, load, "rates") }],
    rowMenu: (r, load) => [
      { label: "Edit", onSelect: () => editPlan(r, load) },
      can("customers") ? { label: "Customers on this plan", onSelect: () => { location.hash = "#/customers"; } } : null,
      ed ? { label: "Delete", destructive: true, onSelect: async () => {
        if (!await confirmBox(`Delete ${r.name}?`, "Customers on it can no longer call.", "Delete plan", true,
          { impact: [`${fmtInt(custCount[r.id] || 0)} customers lose their plan`, "Its selling prices are deleted"], phrase: custCount[r.id] ? r.name : undefined })) return;
        await run(() => api("DELETE", `rate-plans/${r.id}`), "Deleted."); load(); lookups(true);
      } } : null,
    ],
  });
}
function editPlan(row, reload, startTab) {
  const editable = can("plans", "edit");
  const f = form([
    { name: "name", label: "Name", required: true },
    { name: "route_group_id", label: "Route group", type: "select", int: true, options: opts(state.lk.route_groups, "None (calls cannot route)") },
    { name: "tech_prefix", label: "Tech prefix", help: "A customer dialling this prefix first is priced on this plan (prefix removed)." },
    { name: "starting_credit", label: "Starting credit", type: "money", default: "0", help: "Given once to each new customer created on this plan." },
  ], row || {});
  let close;
  if (!row) {
    close = drawer("New rate plan", f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
      const p = await run(() => api("POST", "rate-plans", f.read()), "Created."); close(); reload(); await lookups(true); editPlan(p, reload);
    }) }, "Create")]);
    return;
  }
  const adj = form([
    { name: "percent", label: "Change by percent", type: "number", placeholder: "5 or -3", required: true },
    { name: "prefix", label: "Only prefixes starting with", placeholder: "Empty: every price" },
  ]);
  const t = tabs([
    { key: "overview", label: "Overview", load: (el) => planOverviewTab(el, row) },
    { key: "details", label: "Details", el: f.el },
    { key: "rates", label: "Selling prices", load: (el) => subList(el, {
      path: "rates", screen: "plans", filter: { plan_id: row.id }, noun: "prefixes", newLabel: "Add price", search: "Search prefix or name",
      columns: [{ label: "Prefix", render: (r) => h("b", { class: "mono" }, r.prefix) }, { label: "Destination", key: "description" },
        { label: "Per minute", num: true, render: (r) => fmtRate(r.rate) }, { label: "Connect", num: true, render: (r) => fmtRate(r.connect_fee) },
        { label: "Billing", num: true, render: (r) => `${r.min_seconds}/${r.increment}` + (r.free_seconds ? `, ${r.free_seconds}s free` : "") },
        { label: "Route", render: (r) => (r.route_group_id ? nameIn(state.lk.route_groups, r.route_group_id) : "") },
        { label: "Status", render: (r) => (r.status === "active" ? "" : statusBadge(r.status)) }],
      fields: rateFields(true, true), defaults: { increment: 60, min_seconds: 0, status: "active" },
      importPath: `rate-plans/${row.id}/import`, importModes: true, importHelp: "CSV columns: prefix, description, rate, connect_fee, increment, min_seconds.",
    }) },
    editable ? { key: "adjust", label: "Change all prices", el: h("div", {}, h("div", { class: "note" }, "Raise or lower many prices at once. Rounded to 6 decimals."), adj.el,
      h("div", { class: "toolbar end" }, h("button", { class: "btn primary", onclick: busy(async () => {
        const v = adj.read();
        if (!await confirmBox(`Change prices by ${v.percent}%?`, v.prefix ? `Only prefixes starting with ${v.prefix}.` : "Every price on this plan changes.", "Change prices")) return;
        const r = await run(() => api("POST", `rate-plans/${row.id}/adjust`, v));
        toast(`${fmtInt(r.changed)} prices changed.`);
      }) }, "Change prices"))) } : null,
    { key: "billing", label: "Billing", load: (el) => planBillingTab(el, row, (k) => t.show(k)) },
    can("security") ? { key: "security", label: "Security", load: (el) => planSecurityTab(el, row) } : null,
    { key: "jurisdiction", label: "Jurisdiction", load: (el) => planJurisdictionTab(el, row) },
    { key: "routing", label: "Prefix routing", load: (el) => planRoutesTab(el, row, "dialled") },
    { key: "cidrouting", label: "Caller ID routing", load: (el) => planRoutesTab(el, row, "callerid") },
    { key: "stir", label: "STIR/SHAKEN", load: (el) => planStirTab(el, row) },
    can("customers") ? { key: "customers", label: "Customers", load: (el) => planCustomersTab(el, row) } : null,
  ], startTab);
  t.el.querySelector(".tabs")?.classList.add("tabs-wrap"); // 12 tabs: wrap onto a second line, never hide any
  close = drawer(row.name, t.el, editable ? [
    h("button", { class: "btn danger", onclick: busy(async () => {
      if (!await confirmBox("Delete this rate plan?", "Customers on it can no longer call.", "Delete", true)) return;
      await run(() => api("DELETE", `rate-plans/${row.id}`), "Deleted."); close(); reload(); lookups(true);
    }) }, "Delete"),
    h("button", { class: "btn primary", onclick: busy(async () => { await run(() => api("PATCH", `rate-plans/${row.id}`, f.read()), "Saved."); reload(); lookups(true); }) }, "Save details")] : [], { wide: true });
}

async function pageDestinations(root) {
  await listPage(root, {
    path: "destinations", screen: "plans", newLabel: "New destination", searchHint: "Search prefix or name",
    intro: "Names for number prefixes, shown on call records and reports. The longest matching prefix wins.",
    columns: [{ label: "Prefix", render: (r) => h("b", { class: "mono" }, r.prefix) }, { label: "Name", key: "name" }],
    batch: { fields: [{ name: "name", label: "Name" }], delete: true },
    importHelp: "CSV columns: prefix, name",
    emptyTitle: "No destinations yet.", emptyText: "Import a CSV of prefixes and country or network names.",
    onNew: (load) => editDestination(null, load),
    onRow: (r, load) => editDestination(r, load),
  });
}
function editDestination(row, reload) {
  const f = form([{ name: "prefix", label: "Prefix", required: true }, { name: "name", label: "Name", required: true }], row || {});
  const close = drawer(row ? `Destination ${row.prefix}` : "New destination", f.el, can("plans", "edit") ? [
    row ? h("button", { class: "btn danger", onclick: busy(async () => { await run(() => api("DELETE", `destinations/${row.id}`), "Deleted."); close(); reload(); }) }, "Delete") : null,
    h("button", { class: "btn primary", onclick: busy(async () => {
      if (row) await run(() => api("PATCH", `destinations/${row.id}`, f.read()), "Saved."); else await run(() => api("POST", "destinations", f.read()), "Added.");
      close(); reload();
    }) }, row ? "Save" : "Add")].filter(Boolean) : []);
}

// ------------------------------------------------------------------ money: payments, invoices, vouchers, methods
async function pagePayments(root) {
  // status facets: several can be ticked (status=pending,paid); none ticked = every payment
  const STS = [["pending", "Pending"], ["paid", "Paid"], ["cancelled", "Rejected / cancelled"]];
  let picked = new Set(["pending"]);
  const strip = h("div", { class: "kgrid kstrip" });
  const body = h("div");
  const load = async () => {
    const [rows, all] = await Promise.all([GET(`payments?status=${[...picked].join(",")}`), GET("payments?status=")]);
    const by = (st) => all.filter((r) => r.status === st);
    const sum = (list) => list.reduce((a, r) => a + Number(r.amount || 0), 0);
    const monthStr = today().slice(0, 7);
    const paidMonth = by("paid").filter((r) => dayKey(r.created_at).slice(0, 7) === monthStr);
    strip.replaceChildren(
      ktile("Awaiting decision", fmtInt(by("pending").length), { caption: `${fmtMoney(sum(by("pending")))} reported, not credited`, tone: by("pending").length ? "warn" : "" }),
      ktile("Credited this month", fmtMoney(sum(paidMonth)), { unit: MONEY.code, tone: "ok", caption: `${fmtInt(paidMonth.length)} payments` }),
      ktile("Fees this month", fmtMoney(paidMonth.reduce((a, r) => a + Number(r.fee || 0), 0)), { unit: MONEY.code }),
      ktile("Rejected / cancelled", fmtInt(by("cancelled").length)));
    const chips = STS.map(([k, l]) => ({ label: l, count: by(k).length, on: picked.has(k), onClick: () => { picked.has(k) ? picked.delete(k) : picked.add(k); load(); } }));
    const onChips = (idx) => { picked = new Set(idx.map((i) => STS[i][0])); load(); };
    const onlyPending = picked.size === 1 && picked.has("pending");
    const pend = (r) => r.status === "pending" && can("billing", "edit");
    body.replaceChildren(table([
      { label: "When", render: (r) => fmtTime(r.created_at) },
      { label: "Customer", render: (r) => custLink(r) },
      { label: "Method", render: (r) => r.method || r.provider },
      { label: "Reference", render: (r) => r.reference, cls: "mono" },
      { label: "Amount", num: true, render: (r) => fmtMoney(r.amount) },
      { label: "Fee", num: true, render: (r) => (Number(r.fee) ? fmtMoney(r.fee) : "") },
      { label: "Status", render: (r) => statusBadge(r.status, { pending: "Waiting", paid: "Paid", cancelled: "Rejected" }[r.status]) },
      can("billing", "edit") ? { label: "", render: (r) => r.status === "pending" ? h("span", { class: "row-actions" },
        r.customer_deleted ? null : h("button", { class: "btn small primary", onclick: busy(async () => {
          if (!await confirmBox(`Approve ${fmtMoney(r.amount)} from ${r.customer}?`, "Only approve once the money is in your account. The balance goes up at once and a receipt is emailed.", "Approve")) return;
          await run(() => api("POST", `payments/${r.id}/approve`), "Approved and credited."); load();
        }) }, "Approve"),
        h("button", { class: "btn small danger", onclick: busy(async () => {
          if (!await confirmBox("Reject this payment?", "Nothing is credited. The customer sees it as rejected.", "Reject", true)) return;
          await run(() => api("POST", `payments/${r.id}/reject`, {}), "Rejected."); load();
        }) }, "Reject")) : "" } : null,
    ].filter(Boolean), rows, { card: true, toolbar: { chips, onChips, chipsAll: all.length, filterLabel: "Status" }, emptyTitle: onlyPending ? "Nothing waiting." : "No payments.",
      emptyText: onlyPending ? "Bank transfers and crypto payments customers report in the portal wait here for you to approve." : "",
      rowMenu: (r) => [r.customer_deleted ? null : { label: "Open customer", onSelect: () => { location.hash = `#/customers?id=${r.customer_id}`; } },
        pend(r) && !r.customer_deleted ? { label: "Approve and credit", onSelect: async () => {
          if (!await confirmBox(`Approve ${fmtMoney(r.amount)} from ${r.customer}?`, "Only approve once the money is in your account. The balance goes up at once and a receipt is emailed.", "Approve", false)) return;
          await run(() => api("POST", `payments/${r.id}/approve`), "Approved and credited."); load(); } } : null,
        pend(r) ? { label: "Reject", destructive: true, onSelect: async () => {
          if (!await confirmBox("Reject this payment?", "Nothing is credited. The customer sees it as rejected.", "Reject", true)) return;
          await run(() => api("POST", `payments/${r.id}/reject`, {}), "Rejected."); load(); } } : null] }));
  };
  root.replaceChildren(strip, body);
  await load();
}

async function openInvoice(id, after) {
  const d = await run(() => GET(`ledger/${id}`));
  const editable = can("billing", "edit");
  const file = h("input", { type: "file", accept: "image/png,image/jpeg,image/webp,application/pdf", hidden: true, onchange: async () => {
    const fl = file.files[0]; file.value = ""; if (!fl) return;
    await run(() => api("POST", `ledger/${id}/receipt`, fl), "File attached.").catch(() => {}); close(); openInvoice(id, after);
  } });
  const close = drawer(d.invoice_no || `Ledger entry ${id}`, h("div", {}, invoiceView(d), file,
    d.has_receipt ? h("div", { class: "toolbar" }, h("a", { class: "btn", href: `/api/ledger/${id}/receipt` }, "Download attached file")) : null), [
    editable ? h("button", { class: "btn", onclick: () => file.click() }, d.has_receipt ? "Replace attached file" : "Attach a file") : null,
    editable ? h("button", { class: "btn", onclick: busy(async () => {
      await run(() => api("PATCH", `ledger/${id}`, { paid: !d.paid }), d.paid ? "Marked not paid." : "Marked paid."); close(); after?.(); openInvoice(id, after);
    }) }, d.paid ? "Mark not paid" : "Mark paid") : null,
    h("button", { class: "btn primary", onclick: () => printInvoice(d) }, "Print"),
  ].filter(Boolean));
}
// Ledger kinds in plain words, and their tone (debit red, credit green), like Any Call's ledger badges.
const KIND = { topup: ["Payment", "ok"], payment: ["Online payment", "ok"], voucher: ["Voucher", "ok"], starting: ["Starting credit", "info"], bonus: ["Bonus", "info"],
  refill: ["Refill", "ok"], adjust: ["Correction", "warn"], refund: ["Refund", "warn"], charge: ["Call charge", "err"], number: ["Number rental", "err"], sms: ["SMS", "err"],
  esim: ["eSIM", "err"], subscription: ["Subscription", "err"], kyc: ["KYC", "err"], ai: ["AI calls", "err"], campaign: ["Campaign", "err"], reseller: ["Reseller", "info"] };
const kindBadge = (k) => h("span", { class: "badge nodot " + ((KIND[k] || [])[1] || "") }, (KIND[k] || [k])[0]);
const before = (r) => Number(r.balance_after) - Number(r.amount);

async function pageInvoices(root) {
  const from = h("input", { type: "date", value: daysAgo(30), "aria-label": "From" });
  const to = h("input", { type: "date", value: today(), "aria-label": "To" });
  const cust = h("select", { "aria-label": "Customer" }, h("option", { value: "" }, "All customers"), state.lk.customers.map((c) => h("option", { value: c.id }, c.name)));
  const q = h("input", { type: "search", placeholder: "Search customer, invoice or note", "aria-label": "Search" });
  const paid = h("select", { "aria-label": "Paid", "data-multi": "0" }, [["", "Paid or not"], ["0", "Not paid"], ["1", "Paid"]].map(([v, l]) => h("option", { value: v }, l)));
  // type facets: several can be ticked; they become one kind=a,b list ("Money in" = payments, top-ups and vouchers)
  const FACETS = [["topup,payment,voucher", "Money in"], ["topup", "Payments"], ["voucher", "Vouchers"], ["adjust", "Corrections"], ["refund", "Refunds"], ["number", "Rentals"], ["starting", "Starting credit"]];
  let facet = new Set();
  const body = h("div"), strip = h("div", { class: "kgrid kstrip" });
  let rows = [];
  const exportCsv = () => downloadText(`transactions-${from.value}-to-${to.value}.csv`, toCSV(["created_at", "customer", "kind", "amount", "balance_after", "invoice_no", "paid", "note", "created_by"], rows));
  const load = async () => {
    const p = new URLSearchParams({ from: from.value, to: to.value, customer_id: cust.value, paid: paid.value, q: q.value, limit: 1000 });
    if (facet.size) p.set("kind", [...new Set([...facet].flatMap((i) => FACETS[i][0].split(",")))].join(","));
    const res = await GET(`ledger?${qsText(p)}`);
    rows = res.rows;
    const credits = rows.filter((r) => Number(r.amount) > 0), debits = rows.filter((r) => Number(r.amount) < 0);
    const sum = (list) => list.reduce((a, r) => a + Number(r.amount), 0);
    strip.replaceChildren(
      ktile("Movements", fmtInt(res.total), { sub: "in this window" }),
      ktile("Credits", fmtInt(credits.length), { sub: `${fmtMoney(sum(credits))} in`, tone: "ok" }),
      ktile("Debits", fmtInt(debits.length), { sub: `${fmtMoney(-sum(debits))} out`, tone: debits.length ? "crit" : "" }),
      ktile("Net", fmtMoney(res.totals.amount), { unit: MONEY.code, tone: Number(res.totals.amount) < 0 ? "crit" : "" }),
      ktile("Not paid yet", fmtMoney(res.totals.unpaid), { unit: MONEY.code, tone: Number(res.totals.unpaid) ? "warn" : "", caption: "credited, money not received" }));
    const chips = FACETS.map(([, l], i) => ({ label: l, on: facet.has(i), onClick: () => { facet.has(i) ? facet.delete(i) : facet.add(i); load(); } }));
    const onChips = (idx) => { facet = new Set(idx); load(); };
    const hadFocus = document.activeElement === q;
    body.replaceChildren(table([
      { label: "When", key: "created_at", plain: true, render: (r) => fmtTime(r.created_at) },
      { label: "Customer", key: "customer", render: (r) => custLink(r, "plain-link") },
      { label: "Type", render: (r) => kindBadge(r.kind) },
      { label: "Amount", num: true, render: (r) => signed(r.amount, 4) },
      { label: "Before", num: true, render: (r) => h("span", { class: "muted" }, fmtMoney(before(r), 4)) },
      { label: "After", num: true, render: (r) => fmtMoney(r.balance_after, 4) },
      { label: "Invoice", render: (r) => (r.invoice_no ? mono(r.invoice_no) : h("span", { class: "muted" }, "—")) },
      { label: "Paid", render: (r) => (r.paid ? statusBadge("paid", "Paid") : statusBadge("unpaid", "Not paid")) },
      { label: "Description", render: (r) => h("span", { class: "muted" }, noPlus(r.note) || "—") },
      { label: "By", render: (r) => h("span", { class: "muted" }, r.created_by), hideBelow: "lg" },
    ], rows, { onRow: (r) => openInvoice(r.id, load), emptyTitle: "No ledger movements in this window.", card: true,
      toolbar: { filters: [h("label", { class: "tsearch" }, icon("l-search"), q), from, to, cust, paid], chips, onChips, filterLabel: "Type", onRefresh: () => load(), onExport: exportCsv },
      columnsKey: "transactions",
      footNote: "Credits and debits are counted apart, never added together. Before is the balance after the movement minus its amount." }));
    if (hadFocus) q.focus();
  };
  for (const el of [from, to, cust, paid]) el.onchange = load;
  q.oninput = debounce(load, 250);
  if (state.head?.setBadges) {
    state.head.setBadges(h("span", { class: "badge info nodot" }, "Append-only source"));
    state.head.setRight(h("button", { class: "btn", type: "button", onclick: exportCsv }, icon("l-download"), "Export"));
  }
  root.replaceChildren(strip, body);
  await load();
}

// pageRefill is Any Call's Refill screen: record money against an account. It shows the exact balance
// before and after and asks for confirmation before the balance moves.
async function pageRefill(root) {
  const editable = can("billing", "edit");
  const strip = h("div", { class: "kgrid kstrip" });
  const body = h("div");
  let tab = "refills", facet = new Set();
  const tabBar = h("div", { class: "tabs", role: "tablist" });
  const methods = await GET("payment-methods?limit=200").then((r) => r.rows).catch(() => []);
  const paintTabs = () => tabBar.replaceChildren(...[["refills", "Refills"], ["recurring", "Recurring charges"]].map(([k, l]) =>
    h("button", { role: "tab", type: "button", "aria-selected": String(tab === k), onclick: () => { tab = k; facet = new Set(); paintTabs(); load(); } }, l)));
  paintTabs();
  const load = async () => {
    const kinds = tab === "refills" ? ["topup", "adjust", "refund", "voucher", "payment", "starting"] : ["number", "subscription", "kyc"];
    const res = await GET(`ledger?from=${daysAgo(90)}&to=${today()}&limit=1000`);
    const all = res.rows.filter((r) => kinds.includes(r.kind));
    const FAC = tab === "refills"
      ? [["topup", "Payments", (r) => r.kind === "topup" || r.kind === "payment"], ["adjust", "Corrections", (r) => r.kind === "adjust"], ["refund", "Refunds", (r) => r.kind === "refund"], ["unpaid", "Not paid", (r) => !r.paid]]
      : [["number", "Number rentals", (r) => r.kind === "number"], ["other", "Other", (r) => r.kind !== "number"]];
    // a row shows when it passes ANY ticked facet; none ticked = all
    const rows = facet.size ? all.filter((r) => FAC.some((f) => facet.has(f[0]) && f[2](r))) : all;
    const monthStr = today().slice(0, 7);
    const thisMonth = all.filter((r) => dayKey(r.created_at).slice(0, 7) === monthStr);
    const sum = (list) => list.reduce((a, r) => a + Number(r.amount), 0);
    const todayRows = all.filter((r) => dayKey(r.created_at) === today());
    strip.replaceChildren(...(tab === "refills" ? [
      ktile("Refills today", fmtInt(todayRows.length), { caption: `${fmtMoney(sum(todayRows))}` }),
      ktile("Credited this month", fmtMoney(sum(thisMonth.filter((r) => Number(r.amount) > 0))), { unit: MONEY.code, tone: "ok" }),
      ktile("Corrections this month", fmtInt(thisMonth.filter((r) => r.kind === "adjust").length), { caption: `${fmtMoney(sum(thisMonth.filter((r) => r.kind === "adjust")))} net` }),
      ktile("Not paid yet", fmtMoney(sum(all.filter((r) => !r.paid))), { unit: MONEY.code, tone: all.some((r) => !r.paid) ? "warn" : "", caption: "credited before the money arrived" }),
    ] : [
      ktile("Charged this month", fmtMoney(-sum(thisMonth)), { unit: MONEY.code }),
      ktile("Charges this month", fmtInt(thisMonth.length)),
      ktile("Last 90 days", fmtMoney(-sum(all)), { unit: MONEY.code }),
    ]));
    const chips = FAC.map(([k, l, fn]) => ({ label: l, count: all.filter(fn).length, on: facet.has(k), onClick: () => { facet.has(k) ? facet.delete(k) : facet.add(k); load(); } }));
    const onChips = (idx) => { facet = new Set(idx.map((i) => FAC[i][0])); load(); };
    body.replaceChildren(table([
      { label: "Created", render: (r) => mono(fmtTime(r.created_at)) },
      { label: "Customer", render: (r) => custLink(r) },
      { label: "Type", render: (r) => kindBadge(r.kind) },
      { label: "Amount", num: true, render: (r) => signed(r.amount, 2) },
      { label: "Cur", render: () => mono(MONEY.code) },
      { label: "Before", num: true, render: (r) => h("span", { class: "muted" }, fmtMoney(before(r), 2)) },
      { label: "After", num: true, render: (r) => fmtMoney(r.balance_after, 2) },
      tab === "refills" ? { label: "Invoice", render: (r) => (r.invoice_no ? mono(r.invoice_no) : h("span", { class: "muted" }, "—")) } : null,
      { label: "Decided by", render: (r) => h("span", { class: "muted" }, r.created_by) },
      { label: "Status", render: (r) => (r.paid ? statusBadge("paid", tab === "refills" ? "Applied" : "Charged") : statusBadge("unpaid", "Not paid")) },
      { label: "Note", render: (r) => h("span", { class: "muted" }, noPlus(r.note) || "—") },
    ].filter(Boolean), rows, { onRow: (r) => openInvoice(r.id, load), card: true, toolbar: { chips, onChips, chipsAll: all.length }, footNote: "last 90 days",
      emptyTitle: tab === "refills" ? "No refills in the last 90 days." : "No recurring charges in the last 90 days.",
      emptyText: tab === "refills" ? "Record a refill when money arrives by bank transfer, cash or any route the gateways do not cover." : "Monthly number rentals and subscriptions appear here." }));
  };
  const rec = editable ? h("button", { class: "btn primary", type: "button", onclick: () => recordRefill(methods, load) }, icon("plus"), "Record refill") : null;
  if (state.head?.setRight) state.head.setRight(rec);
  root.replaceChildren(tabBar, strip, body,
    h("p", { class: "muted small" }, "A refill moves the balance only after you confirm the exact before and after figures. Card and wallet top-ups arrive on Payments by themselves."));
  await load();
}
function recordRefill(methods, after) {
  const f = form([
    { name: "customer_id", label: "Customer", type: "select", int: true, required: true, options: opts(state.lk.customers, "Choose a customer") },
    { name: "kind", label: "Type", type: "select", options: [["topup", "Payment (gets an invoice number)"], ["adjust", "Correction (+ or −)"], ["refund", "Refund"]] },
    { name: "amount", label: "Amount", type: "money", required: true, placeholder: "100.00" },
    { name: "via", label: "Received via", type: "select", options: [["", "Manual / not recorded"], ...methods.map((m) => [m.name, m.name])] },
    { name: "reference", label: "External reference", placeholder: "Bank or gateway reference" },
    { name: "unpaid", label: "Money received?", type: "bool", options: [["0", "Yes, it is in our account"], ["1", "Not yet (credit now, collect later)"]], default: "0" },
    { name: "note", label: "Note", type: "textarea", plain: true },
  ]);
  const close = drawer("Record refill", h("div", {}, h("div", { class: "note" }, "Money arriving against an account. You see the exact balance before and after on the next step; nothing moves until you confirm."), h("div", { class: "gap" }), f.el), [
    h("button", { class: "btn primary", onclick: busy(async () => {
      const v = f.read();
      if (!v.customer_id) { toast("Choose a customer.", true); return; }
      const amt = Number(v.amount);
      if (!amt) { toast("Enter an amount like 25 or -5.50.", true); return; }
      const c = await run(() => GET(`customers/${v.customer_id}`));
      const bal = Number(c.balance);
      const note = [v.via && `Via ${v.via}`, v.reference && `ref ${v.reference}`, v.note].filter(Boolean).join(" · ");
      const ok = await confirmBox(`Apply ${fmtMoney(amt)} to ${c.name}?`,
        `Balance before ${fmtMoney(bal, 4)} → after ${fmtMoney(bal + amt, 4)}. ${v.kind === "topup" ? "An invoice number is given and a receipt is emailed if the customer has an email." : "Logged in the ledger and the audit log."}`, "Apply — credit balance");
      if (!ok) return;
      await run(() => api("POST", `customers/${v.customer_id}/topup`, { amount: v.amount, kind: v.kind, note, unpaid: v.unpaid === "1" || v.unpaid === true }), "Refill applied.");
      close(); after();
    }) }, "Continue")]);
}

async function pageVouchers(root) {
  await listPage(root, {
    path: "vouchers", screen: "billing", searchHint: "Search code or tag",
    intro: "Prepaid codes a customer can redeem in the portal or that you redeem for them. Each works once.",
    columns: [
      { label: "Code", render: (r) => h("b", { class: "mono" }, secretText(r, "code")) },
      { label: "Amount", num: true, render: (r) => fmtMoney(r.amount) },
      { label: "Moves to plan", render: (r) => (r.rate_plan_id ? nameIn(state.lk.rate_plans, r.rate_plan_id) : "") },
      { label: "Tag", key: "tag" },
      { label: "Used by", render: (r) => (r.used_by ? custName(r.used_by) : "") },
      { label: "Used", render: (r) => fmtTime(r.used_at) },
      { label: "Made", render: (r) => fmtDate(r.created_at) },
    ],
    batch: { fields: [{ name: "tag", label: "Tag" }, { name: "rate_plan_id", label: "Moves to plan", type: "select", int: true, options: opts(state.lk.rate_plans, "No change") }], delete: true },
    extraButtons: (load) => can("billing", "edit") ? h("button", { class: "btn primary", onclick: () => genVouchers(load) }, icon("plus"), "Make vouchers") : null,
    emptyTitle: "No vouchers yet.", emptyText: "Make a batch to sell or give away.",
  });
}
function genVouchers(reload) {
  const f = form([
    { name: "count", label: "How many", type: "number", default: 10, required: true },
    { name: "amount", label: "Value each", type: "money", required: true, placeholder: "10" },
    { name: "rate_plan_id", label: "Also move the customer to plan", type: "select", int: true, options: opts(state.lk.rate_plans, "No change") },
    { name: "tag", label: "Tag", placeholder: "Shop batch March", help: "Find this batch later by its tag." },
  ]);
  const close = drawer("Make vouchers", f.el, [h("button", { class: "btn primary", onclick: busy(async () => {
    const v = f.read();
    const r = await run(() => api("POST", "vouchers/generate", v));
    close(); reload();
    downloadText(`vouchers-${v.tag || today()}.csv`, toCSV(["code", "amount"], r.codes.map((c) => ({ code: c, amount: r.amount }))));
    toast(`${fmtInt(r.codes.length)} vouchers made. The CSV is downloading.`);
  }) }, "Make vouchers")]);
}

async function pageMethods(root) {
  await listPage(root, {
    path: "payment-methods", screen: "billing", newLabel: "New payment method", noSearch: true,
    intro: "How customers top up in the portal. Card and PayPal credit the balance by themselves; bank transfer and crypto wait for your approval under Payments.",
    columns: [
      { label: "Name", render: (r) => h("b", {}, r.name) },
      { label: "Kind", render: (r) => (r.provider === "manual" && r.manual_kind === "crypto" ? h("span", {}, "Crypto address ", h("span", { class: "mono muted" }, `${r.coin} · ${r.network}`))
        : { stripe: "Card (Stripe)", paypal: "PayPal", manual: "Bank transfer or other" }[r.provider]) },
      { label: "Smallest", num: true, render: (r) => fmtMoney(r.min_amount) },
      { label: "Largest", num: true, render: (r) => fmtMoney(r.max_amount) },
      { label: "Fee", num: true, render: (r) => (Number(r.fee_percent) ? `${Number(r.fee_percent)}%` : "") },
      { label: "Mode", render: (r) => (r.provider === "paypal" && r.sandbox ? "Sandbox" : r.provider === "manual" ? "" : "Live") },
      { label: "Status", render: (r) => statusBadge(r.status, r.status === "active" ? "Shown" : "Hidden") },
    ],
    emptyTitle: "No payment methods yet.", emptyText: "Add Stripe, PayPal, bank transfer or a crypto wallet address so customers can top up.",
    onNew: (load) => editMethod(null, load),
    onRow: (r, load) => editMethod(r, load),
  });
}
function editMethod(row, reload) {
  // "crypto" is a manual method with a wallet address: stored as provider manual + manual_kind crypto
  const kindOf = (r) => (r?.provider === "manual" && r.manual_kind === "crypto" ? "crypto" : r?.provider);
  const prov = h("select", { disabled: !!row, "aria-label": "Kind" }, [["stripe", "Card (Stripe)"], ["paypal", "PayPal"], ["manual", "Bank transfer or other"], ["crypto", "Crypto wallet address (you confirm each payment)"]]
    .map(([v, l]) => h("option", { value: v, selected: kindOf(row) === v }, l)));
  const COINS = [["USDT", "USDT (Tether)"], ["USDC", "USDC"], ["BTC", "Bitcoin (BTC)"], ["ETH", "Ether (ETH)"], ["TRX", "Tron (TRX)"], ["BNB", "BNB"], ["LTC", "Litecoin (LTC)"], ["SOL", "Solana (SOL)"]];
  const NETS = [["TRC20 (Tron)", "TRC20 (Tron)"], ["ERC20 (Ethereum)", "ERC20 (Ethereum)"], ["BEP20 (BNB Smart Chain)", "BEP20 (BNB Smart Chain)"], ["Polygon", "Polygon"],
    ["Solana", "Solana"], ["Arbitrum", "Arbitrum One"], ["Bitcoin", "Bitcoin"], ["Litecoin", "Litecoin"]];
  const slot = h("div");
  let f;
  const paint = () => {
    const p = prov.value;
    f = form([
      { name: "name", label: "Name customers see", required: true, default: { stripe: "Card", paypal: "PayPal", manual: "Bank transfer", crypto: "USDT (TRC20)" }[p] },
      { name: "status", label: "Status", type: "select", options: [["active", "Shown to customers"], ["disabled", "Hidden"]], default: "disabled" },
      { name: "min_amount", label: "Smallest top-up", type: "money", default: "5" },
      { name: "max_amount", label: "Largest top-up", type: "money", default: "1000" },
      { name: "fee_percent", label: "Fee added, percent", type: "money", default: "0", help: "Added on top; the balance gets the amount without the fee." },
      p === "stripe" ? { name: "secret_key", label: "Secret key", type: "password", keepSecret: !!row?.has_secret_key, help: "From Stripe, Developers, API keys. Starts with sk_live_ or sk_test_." } : null,
      p === "stripe" ? { name: "webhook_secret", label: "Webhook signing secret", type: "password", keepSecret: !!row?.has_webhook_secret, help: `In Stripe add a webhook to ${location.origin}/api/pay/stripe/webhook for checkout.session.completed, then paste its whsec_ secret here.` } : null,
      p === "paypal" ? { name: "public_key", label: "Client ID" } : null,
      p === "paypal" ? { name: "secret_key", label: "Secret", type: "password", keepSecret: !!row?.has_secret_key } : null,
      p === "paypal" ? { name: "sandbox", label: "Mode", type: "bool", options: [["1", "Sandbox (test money)"], ["0", "Live"]], default: "1" } : null,
      p === "manual" ? { name: "instructions", label: "What the customer must do", type: "textarea", plain: true, placeholder: "Bank, IBAN, SWIFT and the reference to use." } : null,
      p === "crypto" ? { type: "heading", label: "Wallet" } : null,
      p === "crypto" ? { name: "coin", label: "Coin", type: "select", required: true, options: COINS, default: "USDT", help: "The coin customers send." } : null,
      p === "crypto" ? { name: "network", label: "Network", type: "select", required: true, options: NETS, default: "TRC20 (Tron)",
        help: "Coins sent on another network are usually lost, so customers see this clearly." } : null,
      p === "crypto" ? { name: "address", label: "Your wallet address", required: true, placeholder: "T…", help: "Customers see it with a copy button and a QR code. Check it twice: payments to a wrong address cannot be undone." } : null,
      p === "crypto" ? { name: "instructions", label: "Note for the customer (optional)", type: "textarea", plain: true, placeholder: "Send only USDT on the Tron network. We add it to your balance once it is confirmed, usually within an hour." } : null,
    ], row ? { ...row, coin: row.coin || "USDT", network: row.network || "TRC20 (Tron)" } : {});
    slot.replaceChildren(f.el);
  };
  prov.onchange = paint; paint();
  const close = drawer(row ? row.name : "New payment method", h("div", {}, h("label", { class: "field" }, h("span", {}, "Kind"), prov), h("div", { class: "gap" }), slot), can("billing", "edit") ? [
    row ? h("button", { class: "btn danger", onclick: busy(async () => {
      if (!await confirmBox("Delete this payment method?", "Customers can no longer choose it. Past payments stay.", "Delete", true)) return;
      await run(() => api("DELETE", `payment-methods/${row.id}`), "Deleted."); close(); reload();
    }) }, "Delete") : null,
    h("button", { class: "btn primary", onclick: busy(async () => {
      const v = f.read();
      const k = prov.value;
      if (k === "crypto" || k === "manual") v.manual_kind = k === "crypto" ? "crypto" : "bank";
      if (row) await run(() => api("PATCH", `payment-methods/${row.id}`, v), "Saved.");
      else await run(() => api("POST", "payment-methods", { ...v, provider: k === "crypto" ? "manual" : k }), "Payment method added.");
      close(); reload();
    }) }, row ? "Save" : "Add")].filter(Boolean) : []);
}

// ------------------------------------------------------------------ call records
async function pageCdrs(root) {
  const hp = new URLSearchParams(location.hash.split("?")[1] || "");
  const mk = (name, el, def = "") => { el.dataset.name = name; filterDefault(el, def); if (hp.get(name) != null) filterSet(el, hp.get(name)); return el; };
  const from = mk("from", h("input", { type: "date", value: today(), "aria-label": "From" }), today());
  const to = mk("to", h("input", { type: "date", value: today(), "aria-label": "To" }), today());
  const cust = mk("customer_id", h("select", { "aria-label": "Customer" }, h("option", { value: "" }, "All customers"), state.lk.customers.map((c) => h("option", { value: c.id }, c.name))));
  const status = mk("status", h("select", { "aria-label": "Result" }, [["", "All calls"], ["answered", "Answered"], ["failed", "Not answered"], ["busy", "Busy"], ["no_answer", "No answer"], ["congestion", "Congestion"], ["blocked", "Blocked"], ["no_credit", "No credit"], ["no_route", "No route"], ["on-net", "Between own lines"]].map(([v, l]) => h("option", { value: v }, l))));
  const src = mk("src", h("input", { type: "search", placeholder: "From number", "aria-label": "From number" }));
  const dst = mk("dst", h("input", { type: "search", placeholder: "To number starts with", "aria-label": "To number" }));
  const archive = mk("archive", h("select", { "aria-label": "Records", "data-multi": "0" }, h("option", { value: "" }, "Recent records"), h("option", { value: "1" }, "Archive (older)")));
  const dir = mk("direction", h("select", { "aria-label": "Direction", "data-multi": "0" }, [["", "In and out"], ["out", "Outbound"], ["in", "Inbound"]].map(([v, l]) => h("option", { value: v }, l))));
  const ctl = [from, to, dir, cust, status, src, dst, archive];
  const body = h("div"), strip = h("div", { class: "kgrid kstrip" });
  const money = !hidePrices();
  let offset = 0, size = Number(store.get("acs-rows", 0)) || 100, seq = 0;
  const params = (extra) => new URLSearchParams({ from: from.value, to: to.value, customer_id: cust.value, status: status.value, src: src.value, dst: dst.value, archive: archive.value, direction: dir.value, ...extra });
  const saveHash = () => {
    const [route, qs] = location.hash.split("?");
    const p = new URLSearchParams(qs || "");
    for (const c of ctl) (c.value && c.value !== FDEF.get(c)) ? p.set(c.dataset.name, c.value) : p.delete(c.dataset.name);
    const next = route + (p.toString() ? "?" + qsText(p) : "");
    if (next !== location.hash) history.replaceState(history.state, "", next);
  };
  const csv = busy(async () => {
    const res = await run(() => GET(`cdrs?${qsText(params({ limit: 50000 }))}`));
    const cols = ["started_at", "direction", "did", "customer", "sip_account", "src", "dst", "prefix", "destination", "carrier", "attempts", "disposition", "sip_code", "hangup_side", "duration", "billsec", "sell_rate", "buy_rate", "charge", "cost", "reason"]
      .filter((c) => money || !["carrier", "buy_rate", "cost"].includes(c));
    downloadText(`calls-${from.value}-to-${to.value}.csv`, toCSV(cols, res.rows));
  });
  const columns = [
    { key: "started_at", label: "Start", plain: true, render: (r) => fmtTime(r.started_at) },
    { key: "direction", label: "Dir", render: (r) => h("span", { class: "badge " + (r.direction === "in" ? "info" : "nodot") }, r.direction === "in" ? "In" : "Out") },
    { key: "customer", label: "Customer", render: (r) => r.customer },
    { key: "src", label: "From", render: (r) => noPlus(r.src), cls: "mono" },
    { key: "dst", label: "To", render: (r) => noPlus(r.dst), cls: "mono" },
    { key: "destination", label: "Destination", render: (r) => r.destination },
    money ? { key: "carrier", label: "Carrier", hideBelow: "lg", render: (r) => (r.carrier || "") + (r.attempts > 1 && r.direction !== "in" ? ` (${r.attempts} tries)` : "") } : null,
    { key: "disposition", label: "Result", render: (r) => statusBadge(r.disposition) },
    { key: "sip_code", label: "SIP", render: (r) => r.sip_code ?? "", cls: "mono" },
    { key: "billsec", label: "Talk", num: true, render: (r) => fmtDur(r.billsec) },
    { key: "charge", label: "Charge", num: true, render: (r) => fmtMoney(r.charge, 4) },
    money ? { key: "profit", label: "Profit", num: true, render: (r) => { const p = Number(r.charge) - Number(r.cost); return h("span", { class: p < 0 ? "bad" : "" }, fmtMoney(p, 4)); } } : null,
  ].filter(Boolean);
  const paint = (res, error) => body.replaceChildren(table(columns, res ? res.rows : null, {
    card: true, error, onRetry: () => load(), columnsKey: "cdrs", onRow: (r) => diagnose(r),
    toolbar: { filters: ctl, onRefresh: () => load(), onExport: csv },
    emptyTitle: "No calls match.", emptyText: "Change the dates or filters.",
    pager: res ? { offset, size, total: res.total, onPage: (o) => { offset = o; load(); }, onSize: (n) => { size = n; offset = 0; store.set("acs-rows", n); load(); } } : null,
  }));
  async function load() {
    saveHash();
    const my = ++seq;
    let res;
    try { res = await GET(`cdrs?${qsText(params({ limit: size, offset }))}`); } catch (e) { if (my === seq) paint(null, e); return; }
    if (my !== seq) return;
    const t = res.totals;
    strip.replaceChildren(
      ktile("Calls", fmtInt(t.calls), { sub: "in this filter" }),
      ktile("Answer rate", `${t.asr}%`, {}),
      ktile("Minutes", String(t.minutes), {}),
      ktile("Charged", fmtMoney(t.charge), {}),
      money && t.cost != null ? ktile("Cost", fmtMoney(t.cost), {}) : null,
      money && t.profit != null ? ktile("Profit", fmtMoney(t.profit), { tone: Number(t.profit) < 0 ? "crit" : "ok" }) : null);
    paint(res);
  }
  const reset = () => { offset = 0; load(); };
  for (const el of [from, to, cust, status, archive, dir]) el.onchange = reset;
  for (const el of [src, dst]) el.oninput = debounce(reset, 300);
  if (state.head?.setRight) state.head.setRight(h("button", { class: "btn", type: "button", onclick: csv }, icon("l-download"), "Download CSV"));
  root.replaceChildren(strip, body);
  paint(null);
  await load();
}
async function diagnose(r) {
  const d = await run(() => GET(`cdrs/${r.id}/diagnose`));
  const money = !hidePrices();
  drawer(`Call to ${r.dst}`, h("div", {},
    h("dl", { class: "facts" },
      h("dt", {}, "Started"), h("dd", {}, fmtTime(r.started_at)),
      h("dt", {}, "Customer"), h("dd", {}, r.sip_account ? `${r.customer} on ${r.sip_account}` : r.customer),
      h("dt", {}, "From"), h("dd", { class: "mono" }, noPlus(r.src)),
      h("dt", {}, "To"), h("dd", { class: "mono" }, `${d.dst} (${d.destination || "no name"}, prefix ${d.prefix || "none"})`),
      h("dt", {}, "Rate plan"), h("dd", {}, d.plan || "—"),
      h("dt", {}, "Price"), h("dd", {}, `${fmtRate(d.sell_rate)} a minute`),
      h("dt", {}, "Result"), h("dd", {}, statusBadge(d.disposition), d.reason ? ` ${d.reason}` : ""),
      h("dt", {}, "Talk time"), h("dd", {}, `${fmtDur(r.billsec)}, charged ${fmtMoney(r.charge, 4)}`),
      h("dt", {}, "Hung up by"), h("dd", {}, r.hangup_side || "—")),
    (d.ivr || []).length ? [h("h3", { class: "form-heading" }, "Path through the IVR"),
      h("div", { class: "card" }, table([
        { label: "Time", render: (t) => fmtTime(t.started_at) },
        { label: "What happened", render: (t) => t.note, cls: "wrap" },
      ], d.ivr))] : null,
    money && ((d.tries || []).length || !(d.ivr || []).length) ? [h("h3", { class: "form-heading" }, (d.tries || []).some((t) => !t.carrier) ? "What was tried" : "Carriers tried"),
      h("div", { class: "card" }, table([
        { label: "#", render: (t) => t.seq },
        { label: "Carrier", render: (t) => t.carrier },
        { label: "Result", render: (t) => t.status },
        { label: "SIP", render: (t) => t.sip_code ?? "", cls: "mono" },
        { label: "What happened", render: (t) => t.note },
      ], d.tries || [], { emptyTitle: "No carrier was tried.", emptyText: "The call was stopped before routing; see the result above." }))] : null));
}

// ------------------------------------------------------------------ reports
async function pageReports(root) {
  const money = !hidePrices();
  const from = h("input", { type: "date", value: daysAgo(6), "aria-label": "From" });
  const to = h("input", { type: "date", value: today(), "aria-label": "To" });
  const group = h("select", { "aria-label": "Per" }, [["day", "Per day"], ["month", "Per month"], ["none", "Whole period"]].map(([v, l]) => h("option", { value: v }, l)));
  const BY = [["none", "All traffic"], ["direction", "By direction (in / out)"], ["customer", "By customer"], money ? ["carrier", "By carrier"] : null, ["prefix", "By prefix"], ["destination", "By destination"], ["manager", "By account manager"], ["plan", "By rate plan"]].filter(Boolean);
  const by = h("select", { "aria-label": "By" }, BY.map(([v, l]) => h("option", { value: v }, l)));
  const archive = h("select", { "aria-label": "Where" }, h("option", { value: "" }, "Recent records"), h("option", { value: "1" }, "Archive (older)"));
  const dir = h("select", { "aria-label": "Direction" }, [["", "In and out"], ["out", "Outbound only"], ["in", "Inbound only"]].map(([v, l]) => h("option", { value: v }, l)));
  const body = h("div");
  let rows = [];
  const load = async () => {
    const res = await GET(`reports/summary?${new URLSearchParams({ from: from.value, to: to.value, group: group.value, by: by.value, archive: archive.value, direction: dir.value })}`);
    rows = res.rows;
    const tot = res.total;
    const byLabel = (BY.find((x) => x[0] === by.value) || ["", ""])[1].replace("By ", "");
    body.replaceChildren(
      h("div", { class: "kpis" },
        h("div", { class: "kpi" }, h("span", {}, "Calls"), h("b", {}, fmtInt(tot.calls)), h("em", {}, `${fmtInt(tot.failed)} failed`)),
        h("div", { class: "kpi" }, h("span", {}, "Answer rate"), h("b", {}, `${tot.asr}%`), h("em", {}, `ACD ${fmtDur(tot.acd)}`)),
        h("div", { class: "kpi" }, h("span", {}, "Minutes"), h("b", {}, fmtInt(Math.round(tot.minutes)))),
        h("div", { class: "kpi" }, h("span", {}, "Revenue"), h("b", {}, fmtMoney(tot.revenue))),
        money && tot.cost != null ? h("div", { class: "kpi" }, h("span", {}, "Cost"), h("b", {}, fmtMoney(tot.cost)), h("em", {}, `markup ${tot.markup}%`)) : null,
        money && tot.profit != null ? h("div", { class: "kpi" }, h("span", {}, "Profit"), h("b", { class: Number(tot.profit) < 0 ? "bad" : "" }, fmtMoney(tot.profit))) : null),
      h("div", { class: "gap" }),
      h("div", { class: "card" }, table([
        group.value !== "none" ? { label: group.value === "month" ? "Month" : "Day", render: (r) => String(r.period).slice(0, group.value === "month" ? 7 : 10) } : null,
        by.value !== "none" ? { label: byLabel.charAt(0).toUpperCase() + byLabel.slice(1), render: (r) => r.key } : null,
        { label: "Calls", num: true, render: (r) => fmtInt(r.calls) },
        { label: "Failed", num: true, render: (r) => fmtInt(r.failed) },
        { label: "ASR", num: true, render: (r) => r.asr + "%" },
        { label: "ACD", num: true, render: (r) => fmtDur(r.acd) },
        { label: "Minutes", num: true, render: (r) => r.minutes },
        { label: "Revenue", num: true, render: (r) => fmtMoney(r.revenue) },
        money ? { label: "Cost", num: true, render: (r) => fmtMoney(r.cost) } : null,
        money ? { label: "Profit", num: true, render: (r) => h("span", { class: Number(r.profit) < 0 ? "bad" : "" }, fmtMoney(r.profit)) } : null,
        money ? { label: "Markup", num: true, render: (r) => `${r.markup}%` } : null,
      ].filter(Boolean), rows, { emptyTitle: "No traffic in this period." })));
  };
  for (const el of [from, to, group, by, archive]) el.onchange = load;
  root.replaceChildren(h("div", { class: "toolbar" }, from, to, group, by, dir, archive, h("div", { class: "spacer" }),
    h("button", { class: "btn", onclick: () => downloadText(`summary-${by.value}-${from.value}-to-${to.value}.csv`, toCSV(Object.keys(rows[0] || { period: 1 }), rows)) }, "Download CSV")), body);
  await load();
}
async function pageCarrierHealth(root) {
  const since = h("select", { "aria-label": "Period" }, [["1", "Last hour"], ["6", "Last 6 hours"], ["24", "Last 24 hours"], ["168", "Last 7 days"]].map(([v, l]) => h("option", { value: v, selected: v === "24" }, l)));
  const body = h("div");
  const load = async () => {
    const t = new Date(Date.now() - Number(since.value) * 3600e3).toISOString();
    const res = await GET(`reports/carrier-health?since=${encodeURIComponent(t)}`);
    body.replaceChildren(table([
      { label: "Carrier", render: (r) => h("b", {}, r.carrier) },
      { label: "Health", render: (r) => statusBadge(r.health, { good: "Good", watch: "Watch", bad: "Bad", idle: "No calls" }[r.health] || r.health) },
      { label: "Tries", num: true, render: (r) => fmtInt(r.tries) },
      { label: "Answered", num: true, render: (r) => fmtInt(r.answered) },
      { label: "ASR", num: true, render: (r) => `${r.asr}%` },
      { label: "Failed", num: true, render: (r) => `${r.failed_pct}%` },
      { label: "Busy", num: true, render: (r) => fmtInt(r.busy) },
      { label: "Skipped", num: true, render: (r) => fmtInt(r.skipped) },
      { label: "SIP answers", render: (r) => h("span", { class: "codes" }, (r.codes || []).slice(0, 6).map((c) => h("span", { class: "code" }, `${c.sip_code || c.status} × ${c.count}`))) },
    ], res.rows, { emptyTitle: "No carrier was tried in this period." }));
  };
  since.onchange = load;
  root.replaceChildren(h("div", { class: "toolbar" }, since, h("span", { class: "muted" }, "Good: normal answer and failure rates. Watch: many failures. Bad: almost nothing gets through.")), h("div", { class: "card" }, body));
  await load();
}

// ------------------------------------------------------------------ system: alarms, backups, blocked IPs, settings
const ALARM = {
  asr_below: ["Answer rate below", "%"],
  acd_below: ["Average call shorter than", "seconds"],
  no_calls: ["No calls for the period", ""],
  carrier_failures: ["Carrier failures above", "%"],
  carrier_balance: ["Carrier balance below", "money"],
  failed_logins: ["Failed staff sign-ins above", "tries"],
};
async function pageAlarms(root) {
  await listPage(root, {
    path: "alarms", screen: "settings", newLabel: "New alarm", noSearch: true,
    intro: "Checked every minute. An alarm sends at most one message per period, by email and Telegram. Set up mail and Telegram in Settings.",
    columns: [
      { label: "Watch", render: (r) => h("b", {}, ALARM[r.kind]?.[0] || r.kind) },
      { label: "Level", render: (r) => (r.kind === "no_calls" ? "" : r.kind === "carrier_balance" ? fmtMoney(r.threshold) : `${Number(r.threshold)} ${ALARM[r.kind]?.[1] || ""}`) },
      { label: "Period", render: (r) => `${r.period_minutes} min` },
      { label: "Carrier", render: (r) => (r.carrier_id ? nameIn(state.lk.carriers, r.carrier_id) : "") },
      { label: "Send to", render: (r) => [r.email, r.telegram_chat_id && `Telegram ${r.telegram_chat_id}`].filter(Boolean).join(", ") },
      { label: "Last fired", render: (r) => fmtTime(r.last_fired_at) },
      { label: "Status", render: (r) => statusBadge(r.status, r.status === "active" ? "On" : "Off") },
      can("settings", "edit") ? { label: "", render: (r) => h("button", { class: "btn small", onclick: busy(async () => {
        const c = await run(() => api("POST", `alarms/${r.id}/check`));
        toast(c.tripped ? `It would fire now: ${c.message}` : `All right now. ${c.message || ""}`, c.tripped);
      }) }, "Check now") } : null,
    ],
    emptyTitle: "No alarms yet.", emptyText: "Add one to hear about a carrier going bad before customers do.",
    onNew: (load) => editAlarm(null, load),
    onRow: (r, load) => editAlarm(r, load),
  });
}
function editAlarm(row, reload) {
  const f = form([
    { name: "kind", label: "Watch", type: "select", options: Object.entries(ALARM).map(([k, v]) => [k, v[0]]) },
    { name: "threshold", label: "Level", type: "money", help: "Percent, seconds, money or tries, as the watch says." },
    { name: "period_minutes", label: "Period (minutes)", type: "number", default: 60, help: "5 minutes to 7 days." },
    { name: "min_calls", label: "Only with at least this many calls", type: "number", default: 10, help: "Stops alarms on tiny samples." },
    { name: "carrier_id", label: "Carrier", type: "select", int: true, options: opts(state.lk.carriers, "All carriers") },
    { name: "email", label: "Email to", placeholder: "noc@example.com" },
    { name: "telegram_chat_id", label: "Telegram chat ID" },
    { name: "status", label: "Status", type: "select", options: [["active", "On"], ["disabled", "Off"]] },
  ], row || { kind: "asr_below", threshold: "20", status: "active" });
  const close = drawer(row ? "Alarm" : "New alarm", f.el, can("settings", "edit") ? [
    row ? h("button", { class: "btn danger", onclick: busy(async () => { await run(() => api("DELETE", `alarms/${row.id}`), "Deleted."); close(); reload(); }) }, "Delete") : null,
    h("button", { class: "btn primary", onclick: busy(async () => {
      if (row) await run(() => api("PATCH", `alarms/${row.id}`, f.read()), "Saved."); else await run(() => api("POST", "alarms", f.read()), "Alarm added.");
      close(); reload();
    }) }, row ? "Save" : "Add alarm")].filter(Boolean) : []);
}

const stringify = (o) => Object.fromEntries(Object.entries(o).map(([k, v]) => [k, typeof v === "boolean" ? (v ? "1" : "0") : String(v ?? "")]));
async function pageBackups(root) {
  const st = await GET("settings");
  const editable = can("settings", "edit");
  const f = form([
    { name: "backup_hour", label: "Daily backup at (hour)", type: "number", help: `0 to 23, on the switch's clock (${ZONE || "UTC"}).` },
    { name: "backup_keep", label: "Keep this many", type: "number", help: "Older ones are deleted." },
  ], st);
  const body = h("div");
  const load = async () => {
    if (!editable) { // a backup holds every password and key
      body.replaceChildren(h("div", { class: "empty" }, h("b", {}, HIDDEN), h("p", {}, "Only staff who may change the settings can see, make and download backups.")));
      return;
    }
    const rows = await GET("backups");
    body.replaceChildren(table([
      { label: "File", render: (r) => h("b", { class: "mono" }, r.name) },
      { label: "Made", render: (r) => fmtTime(r.created_at || r.time || r.mod_time) },
      { label: "Size", num: true, render: (r) => `${(Number(r.size) / 1048576).toFixed(2)} MB` },
      { label: "", render: (r) => h("span", { class: "row-actions" },
        h("a", { class: "btn small", href: `/api/backups/${encodeURIComponent(r.name)}` }, "Download"),
        h("button", { class: "btn small danger", onclick: busy(async () => {
          if (!await confirmBox("Delete this backup?", `${r.name} is removed from the server.`, "Delete", true)) return;
          await run(() => api("DELETE", `backups/${encodeURIComponent(r.name)}`), "Deleted."); load();
        }) }, "Delete")) },
    ], rows, { emptyTitle: "No backups yet.", emptyText: "The first one is made at the hour below, or press Back up now." }));
  };
  root.replaceChildren(h("div", { class: "grid" },
    h("div", { class: "toolbar" }, h("p", { class: "muted flat" }, "A backup is the whole database, compressed. Download copies to keep them off this server too."), h("div", { class: "spacer" }),
      editable ? h("button", { class: "btn primary", onclick: busy(async () => { await run(() => api("POST", "backups"), "Backup made."); load(); }) }, "Back up now") : null),
    h("div", { class: "card" }, body),
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Schedule")), h("div", { class: "card-body" }, f.el,
      editable ? h("div", { class: "toolbar end" }, h("button", { class: "btn primary", onclick: busy(() => run(() => api("PUT", "settings", stringify(f.read())), "Saved.")) }, "Save schedule")) : null))));
  await load();
}

async function pageSecurity(root) {
  const editable = can("settings", "edit");
  const body = h("div"), problems = h("div");
  const paint = (res) => {
    problems.replaceChildren(...(res.problems || []).map((p) => h("p", { class: "bad" }, p)));
    body.replaceChildren(table([
      { label: "IP address", render: (r) => h("b", { class: "mono" }, r.ip) },
      { label: "Blocked from", render: (r) => ({ asterisk: "SIP (wrong passwords or scans)", sshd: "SSH sign-in" }[r.jail] || r.jail) },
      editable ? { label: "", render: (r) => h("button", { class: "btn small", onclick: busy(async () => {
        paint(await run(() => api("POST", "security/unban", { jail: r.jail, ip: r.ip }), `${r.ip} unblocked.`));
      }) }, "Unblock") } : null,
    ].filter(Boolean), res.rows || [], { emptyTitle: "No address is blocked right now.", emptyText: "fail2ban blocks an address after repeated wrong SIP or SSH passwords." }));
  };
  const f = form([
    { name: "ip", label: "IP address", placeholder: "203.0.113.7", required: true },
    { name: "jail", label: "Block from", type: "select", options: [["asterisk", "SIP"], ["sshd", "SSH"]] },
  ]);
  root.replaceChildren(h("div", { class: "grid" }, problems, h("div", { class: "card" }, body),
    editable ? h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Block an address")), h("div", { class: "card-body" }, f.el,
      h("div", { class: "toolbar end" }, h("button", { class: "btn danger", onclick: busy(async () => {
        const v = f.read();
        if (!await confirmBox(`Block ${v.ip}?`, "It cannot reach this service until unblocked. You cannot block your own address.", "Block", true)) return;
        paint(await run(() => api("POST", "security/ban", v), `${v.ip} blocked.`)); f.inputs.ip.value = "";
      }) }, "Block")))) : null));
  paint(await GET("security/blocked"));
}

// Settings → Customer portal: plan changes, profile editing, which plans customers see, and plan requests.
async function portalSettingsTab(el) {
  const st = await GET("settings");
  const editable = can("settings", "edit");
  const f = form([
    { name: "portal_plan_change", label: "Customers changing their plan", type: "select",
      options: [["request", "They ask, staff approve"], ["self", "They switch themselves"], ["off", "Not allowed"]] },
    { name: "portal_profile_edit", label: "Customers editing their contact details", type: "bool", options: [["1", "Allowed"], ["0", "Not allowed"]] },
  ], { portal_plan_change: st.portal_plan_change || "request", portal_profile_edit: st.portal_profile_edit ?? "1" });
  const save = editable ? h("div", { class: "toolbar end" }, h("button", { class: "btn primary", onclick: busy(async () => {
    await run(() => api("PUT", "settings", stringify(f.read()))); toast("Saved."); }) }, "Save")) : null;
  const plansBox = h("div", {}), reqBox = h("div", {});
  const loadPlans = async () => {
    const d = await GET("portal-plans");
    const boxes = d.plans.map((p) => ({ p, cb: h("input", { type: "checkbox", checked: !!p.published, disabled: !editable, "aria-label": "Show " + p.name }) }));
    plansBox.replaceChildren(table([
      { label: "Show", render: (r) => r.cb },
      { label: "Plan", render: (r) => r.p.name },
      { label: "Customers on it", num: true, render: (r) => fmtInt(r.p.customers) },
    ], boxes, { emptyTitle: "No rate plans yet" }),
    editable ? h("div", { class: "toolbar end" }, h("button", { class: "btn", onclick: busy(async () => {
      await run(() => api("PUT", "portal-plans", { plans: boxes.filter((b) => b.cb.checked).map((b, i) => ({ id: b.p.id, Sort: i, Note: b.p.note || "" })) }));
      toast("Plan list saved."); loadPlans(); }) }, "Save plan list")) : null);
  };
  const loadReqs = async () => {
    const rows = await GET("plan-requests?status=pending");
    const list = Array.isArray(rows) ? rows : (rows.requests || []);
    const decide = (r, yes) => busy(async () => {
      const answer = yes ? "" : (window.prompt("Reason shown to the customer (optional):") ?? null);
      if (answer === null) return;
      await run(() => api("POST", `plan-requests/${r.id}/${yes ? "approve" : "decline"}`, { Answer: answer }));
      toast(yes ? `${r.customer} moved to ${r.to}.` : "Request declined."); loadReqs();
    });
    reqBox.replaceChildren(table([
      { label: "Asked", cls: "mono", render: (r) => fmtTime(r.created_at) },
      { label: "Customer", render: (r) => h("a", { href: "#/customers/" + r.customer_id }, r.customer) },
      { label: "From", render: (r) => r.from || "—" },
      { label: "To", render: (r) => r.to },
      { label: "Note", render: (r) => noPlus(r.note) || "—" },
      { label: "", render: (r) => can("customers", "edit") ? h("div", { class: "toolbar end" },
        h("button", { class: "btn small primary", onclick: decide(r, true) }, "Approve"),
        h("button", { class: "btn small", onclick: decide(r, false) }, "Decline")) : null },
    ], list, { emptyTitle: "No plan requests waiting", emptyText: "When customers ask for another plan in the portal, the request shows here." }));
  };
  // sections customers see: one switch per menu page; an off page leaves the menu and its API refuses
  const secBox = h("div", { class: "srows" });
  const loadSections = async () => {
    const d = await GET("portal-sections");
    const off = new Set(d.sections.filter((x) => !x.on).map((x) => x.path));
    const groups = [...new Set(d.sections.map((x) => x.group))];
    const flip = (x) => busy(async () => {
      const next = new Set(off); if (next.has(x.path)) next.delete(x.path); else next.add(x.path);
      await run(() => api("PUT", "portal-sections", { off: [...next] }), `${x.label} ${next.has(x.path) ? "hidden from" : "shown to"} customers.`);
      loadSections();
    });
    secBox.replaceChildren(...groups.flatMap((g) => [
      h("div", { class: "srow-h" }, g),
      ...d.sections.filter((x) => x.group === g).map((x) => {
        const on = !off.has(x.path);
        return h("div", { class: "srow" },
          h("div", { class: "srow-l" }, h("b", {}, x.label),
            x.service_off ? h("p", {}, "Hidden while the service is off: " + x.service_off) : h("p", {}, on ? "Customers see this page." : "Hidden. Its page and API are closed to customers.")),
          h("div", { class: "srow-r" }, h("span", { class: "sv-on" }, on ? "On" : "Off"),
            h("button", { class: "switch", type: "button", role: "switch", "aria-checked": String(on), "aria-label": "Show " + x.label + " to customers",
              disabled: !editable || null, onclick: flip(x) }, h("i"))));
      })]));
  };
  // customer self sign-up: off by default; on adds a "Create account" tab to the portal sign-in
  const signupBox = h("div", { class: "srows" });
  const loadSignup = async () => {
    const [cur, plans] = await Promise.all([GET("settings"), GET("rate-plans?limit=500").catch(() => ({ rows: [] }))]);
    const on = cur.portal_signup === "1";
    const planId = String(cur.portal_signup_plan || "0");
    const rows = (plans.rows || plans || []);
    const pick = h("select", { "aria-label": "Plan for new sign-ups", disabled: !editable || null,
      onchange: busy(async () => { await run(() => api("PUT", "settings", { portal_signup_plan: pick.value }), "Plan for new sign-ups saved."); loadSignup(); }) },
      h("option", { value: "0" }, "No plan (staff give one later)"),
      ...rows.map((p) => h("option", { value: String(p.id), selected: String(p.id) === planId || null }, p.name)));
    pick.value = rows.some((p) => String(p.id) === planId) ? planId : "0";
    const portalLink = location.origin + "/portal#signup";
    const contacts = h("select", { "aria-label": "Telegram and WhatsApp on the sign-up form", disabled: !editable || null,
      onchange: busy(async () => { await run(() => api("PUT", "settings", { portal_signup_contacts: contacts.value }), "Saved."); loadSignup(); }) },
      h("option", { value: "required" }, "Required"), h("option", { value: "optional" }, "Optional"), h("option", { value: "off" }, "Not asked"));
    contacts.value = ["optional", "off"].includes(cur.portal_signup_contacts) ? cur.portal_signup_contacts : "required";
    signupBox.replaceChildren(
      h("div", { class: "srow" },
        h("div", { class: "srow-l" }, h("b", {}, "Customers can create an account"),
          h("p", {}, on ? "On. The portal sign-in page shows a Create account tab." : "Off. Only staff create customer accounts.")),
        h("div", { class: "srow-r" }, h("span", { class: "sv-on" }, on ? "On" : "Off"),
          h("button", { class: "switch", type: "button", role: "switch", "aria-checked": String(on), "aria-label": "Customers can create an account",
            disabled: !editable || null, onclick: busy(async () => {
              await run(() => api("PUT", "settings", { portal_signup: on ? "0" : "1" }), on ? "Sign-up switched off." : "Sign-up switched on.");
              loadSignup(); }) }, h("i")))),
      h("div", { class: "srow" },
        h("div", { class: "srow-l" }, h("b", {}, "Plan for new sign-ups"),
          h("p", {}, "Picked for them by default, with its starting credit. They can also choose a plan ticked under Plans customers can see. Without any plan they cannot call until staff give one.")),
        h("div", { class: "srow-r" }, pick)),
      h("div", { class: "srow" },
        h("div", { class: "srow-l" }, h("b", {}, "Telegram and WhatsApp"),
          h("p", {}, "The sign-up form asks for both, as on Any Call. Required means no account without them.")),
        h("div", { class: "srow-r" }, contacts)),
      h("div", { class: "srow" },
        h("div", { class: "srow-l" }, h("b", {}, "Sign-up link"),
          h("p", {}, on ? "Share it on your website. It opens the Create account tab." : "Works once sign-up is on.")),
        h("div", { class: "srow-r" }, h("span", { class: "mono small" }, portalLink),
          h("button", { class: "btn xs", type: "button", onclick: () => navigator.clipboard.writeText(portalLink).then(() => toast("Link copied."), () => toast("Copy did not work: select the link instead.")) }, "Copy"))));
  };
  el.replaceChildren(
    h("div", { class: "card" }, cardHead("New customer sign-up", null, "Let customers open an account themselves from the portal sign-in page. The signup bonus on Promotions is paid to them like to any new customer."), signupBox),
    h("div", { class: "card" }, cardHead("Sections customers see", null, "Switch off any page of the customer portal. It leaves the menu and search, and its API refuses customers. Dashboard, Profile and Security always stay."), secBox),
    h("div", { class: "card" }, cardHead("Customer portal", null, "What customers may change themselves."), h("div", { class: "card-body" }, f.el, save)),
    h("div", { class: "card" }, cardHead("Plans customers can see", null, "Ticked plans appear on Change Plan. Plans without rates are never offered. A customer's current plan always shows."), plansBox),
    h("div", { class: "card" }, cardHead("Plan requests", null, "Waiting for a decision."), reqBox));
  await Promise.all([loadSignup(), loadSections(), loadPlans(), loadReqs()]);
}

// "Asia/Kolkata" → "Asia/Kolkata (UTC+05:30)", with the difference as it is today
const zoneLabel = (z) => {
  try {
    const off = new Intl.DateTimeFormat("en-US", { timeZone: z, timeZoneName: "longOffset" }).formatToParts(new Date()).find((p) => p.type === "timeZoneName").value;
    return z === "UTC" ? "UTC" : `${z.replace(/_/g, " ")} (${off === "GMT" ? "UTC+00:00" : off.replace("GMT", "UTC")})`;
  } catch { return z; }
};
function timezoneField(st) {
  let mine = "", all = [];
  try { mine = Intl.DateTimeFormat().resolvedOptions().timeZone || ""; all = Intl.supportedValuesOf("timeZone"); } catch { /* old browser */ }
  const list = [...new Set([mine, "UTC", st.timezone, ...all].filter(Boolean))];
  return { name: "timezone", label: "Time zone", type: "select", search: true,
    show: (v) => (v.timezone ? zoneLabel(v.timezone) : "Not chosen"),
    options: [["", "Not chosen: days are counted in UTC, times show in each browser's zone"], ...list.map((z) => [z, zoneLabel(z) + (z === mine ? " · this browser" : "")])],
    help: "The clock the whole switch runs on.",
    more: "Today, this month, reports, number rent, daily limits, the backup hour and calling hours follow it, and staff, customers and resellers all see times in it. Stored records do not change: choosing another zone shows the same calls on that zone's days." };
}
function currencyField(st) {
  const names = (() => { try { return new Intl.DisplayNames(["en"], { type: "currency" }); } catch { return null; } })();
  const label = (c) => { try { return names ? `${c} · ${names.of(c)}` : c; } catch { return c; } };
  return { name: "currency", label: "Currency",
    show: () => (MONEY.code === "USD" ? "USD" : `${MONEY.code} · 1 USD = ${Number(st.usd_rate)} ${MONEY.code}`),
    help: "Balances, plans, rates and invoices are in it.",
    more: "Choose it before you add customers: amounts already on the switch are never converted. Any Call's own prices for numbers, texts and eSIM are in US dollars and are turned into your currency with the rate you enter here.",
    open: async (vals, paint) => {
      const d = await run(() => GET("settings/currency"));
      const code = h("select", { "aria-label": "Currency" }, d.codes.map((c) => h("option", { value: c, selected: c === d.currency }, label(c))));
      const rate = h("input", { type: "text", inputmode: "decimal", value: d.currency === "USD" ? "" : String(d.usd_rate), "aria-label": "Exchange rate" });
      const rateText = h("span", {}), note = h("div", { class: "banner" });
      const rateRow = h("label", { class: "field" }, rateText, rate, h("small", {}, "Any Call's prices are in US dollars. Change this when the exchange rate moves: prices from Any Call are recalculated."));
      const plural = (n, one) => `${fmtInt(n)} ${one}${n === 1 ? "" : "s"}`;
      const accounts = `${plural(d.customers, "customer")} and ${plural(d.resellers, "reseller")}`;
      const redraw = () => {
        const c = code.value;
        rateRow.hidden = c === "USD"; rateText.textContent = `1 US dollar in ${c}`; rate.placeholder = c === d.currency ? String(d.usd_rate) : "for example 0.92";
        note.hidden = c === d.currency;
        note.replaceChildren(h("b", {}, "Amounts are not converted. "), `10.00 ${d.currency} becomes 10.00 ${c}, in balances, plans, rates and old records. ${accounts} change to ${c}.`);
      };
      code.addEventListener("change", () => { if (code.value !== d.currency) rate.value = ""; redraw(); });
      redraw();
      const close = drawer("Currency", h("div", { class: "form" }, h("label", { class: "field" }, h("span", {}, "Currency"), code), rateRow, note), [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
        const c = code.value, changed = c !== d.currency;
        if (changed && d.customers + d.resellers > 0 && !await confirmBox(`Change the currency to ${c}?`, "Amounts are not converted.", `Change to ${c}`, true,
          { impact: [`10.00 ${d.currency} becomes 10.00 ${c}`, `${accounts} change to ${c}`, "Check your plans, rates and balances afterwards"] })) return;
        const r = await run(() => api("PUT", "settings/currency", { currency: c, usd_rate: rate.value.trim().replace(/^(0,\d+|\d+,\d{1,2})$/, (s) => s.replace(",", ".")), confirm: changed }), "Saved.");
        setMoneyStyle("code", r.currency); st.usd_rate = r.usd_rate; vals.currency = r.currency;
        if (state.brand) state.brand.currency = r.currency;
        close(); paint();
      }) }, "Save")]);
    } };
}
async function pageSettings(root) {
  const st = await GET("settings");
  const editable = can("settings", "edit");
  const testTo = h("input", { type: "text", placeholder: "you@example.com", "aria-label": "Test email address" });
  const testChat = h("input", { type: "text", placeholder: "-1001234567890", "aria-label": "Test chat ID" });
  // Any Call settings: a section list on the left (with counts), rows on the right; a switch or a value with "Change".
  const save = async (name, v) => { const r = await api("PUT", "settings", stringify({ [name]: v })); if (name === "timezone") { setZone(v); if (state.brand) state.brand.timezone = v; } return r; };
  const opts2 = { onSave: save, editable };
  const F = {
    general: [
      { name: "company_name", label: "Company name", help: "On invoices, emails and the portal." },
      { name: "portal_url", label: "Portal address", placeholder: "https://switch.example.com", help: "Used in emails and payment returns.", more: "Empty: the address the browser used is put in links." },
      { name: "sip_public_host", label: "SIP address for customers", placeholder: "This server's public IP", help: "Shown to customers and apps as the SIP server.", more: "Empty: the server's public IP. Use a host name only if it points straight at this server (not through a web proxy such as Cloudflare)." },
      { name: "company_address", label: "Company address", type: "textarea", plain: true, help: "Printed on invoices." },
      { name: "invoice_prefix", label: "Invoice number starts with", placeholder: "INV-", help: "Every receipt and credit note number begins with this." },
      { name: "invoice_next", label: "Next invoice number", type: "number", help: "The number the next receipt gets." },
      { name: "default_low_balance_alert", label: "Low-balance alert for new customers", type: "money", help: "New customers are warned when their balance drops below this." },
      timezoneField(st),
      currencyField(st),
      { name: "translate_button", label: "Google Translate button", type: "bool", help: "Sends page text to Google when a user picks a language.",
        more: "A language button in the header of the admin panel and the customer portal, and on both sign-in pages. Off: no button, and the pages load nothing from Google." },
    ],
    calls: [
      { name: "failover_sip_codes", label: "Try the next carrier on these SIP codes", help: "Commas between, e.g. 403,404,408,480,500,502,503.", more: "Add 486 to fail over on busy. Codes not listed end the call with that answer." },
      { name: "max_call_seconds", label: "Longest call (seconds)", type: "number", help: "Calls are cut after this long. 0: no limit." },
      { name: "block_negative_margin", label: "Skip carriers that cost more than the price", type: "bool", help: "A route is skipped when its cost is above the customer's price." },
      { name: "cdr_archive_days", label: "Move call records to the archive after (days)", type: "number", help: "Keeps day-to-day screens fast. 0: never." },
      { name: "cdr_keep_days", label: "Delete call records after (days)", type: "number", help: "0: keep them for ever." },
    ],
    mail: [
      { name: "smtp_host", label: "Mail server", placeholder: "smtp.example.com", help: "Receipts, low-balance warnings, alarms and portal passwords go through it." },
      { name: "smtp_port", label: "Port", type: "number", placeholder: "587", help: "587 for STARTTLS, 465 for TLS." },
      { name: "smtp_security", label: "Security", type: "select", options: [["starttls", "STARTTLS (port 587)"], ["tls", "TLS (port 465)"], ["none", "None (local relay only)"]], help: "How the connection to the mail server is protected." },
      { name: "smtp_user", label: "User", help: "The mail server account." },
      { name: "smtp_password", label: "Password", type: "password", keepSecret: true, help: "Kept on the switch; never shown again." },
      { name: "smtp_from", label: "Send from", placeholder: "Any Call <billing@example.com>", help: "The sender customers see." },
    ],
    telegram: [{ name: "telegram_bot_token", label: "Bot token", type: "password", keepSecret: true, help: "From @BotFather.", more: "Add the bot to your group, then use the group's chat ID in alarms and on customers." }],
  };
  const section = (title, sub, list, extra) => h("div", { class: "sset" }, h("div", { class: "sset-h" }, h("h2", {}, title), sub ? h("p", {}, sub) : null),
    settingList(list, { ...st, smtp_password: "", telegram_bot_token: "" }, opts2), extra || null);
  const tester = (input, label, path, key) => editable ? h("div", { class: "card srows" }, h("div", { class: "srow" },
    h("div", { class: "srow-l" }, h("b", {}, label), h("p", {}, "Sends one message now with the saved settings.")),
    h("div", { class: "srow-r" }, input, h("button", { class: "btn xs", type: "button", onclick: busy(() => run(() => api("POST", path, { [key]: input.value }), "Test sent.")) }, "Send test")))) : null;
  const find = h("input", { type: "search", placeholder: "Find a setting", "aria-label": "Find a setting" });
  const t = tabs([
    { key: "general", label: "General", count: F.general.length, el: section("General", "On invoices, emails and the portal.", F.general) },
    { key: "anycall", label: "Default provider", load: anycallTab },
    { key: "calls", label: "Calls & records", count: F.calls.length, el: section("Calls and call records", "Applied by the call engine to every new call.", F.calls) },
    can("settings") ? { key: "alarms", label: "Alarms", load: (el) => pageAlarms(el) } : null,
    { key: "mail", label: "Email", count: F.mail.length, el: section("Outgoing email", "Receipts, low-balance warnings, alarms and portal passwords.", F.mail, tester(testTo, "Send a test email", "settings/test-email", "to")) },
    { key: "telegram", label: "Telegram", count: F.telegram.length, el: section("Telegram alerts", "Alarms and low-balance warnings to a chat or group.", F.telegram, tester(testChat, "Send a test message", "settings/test-telegram", "chat_id")) },
    { key: "templates", label: "Email texts", load: templatesTab },
    { key: "portal", label: "Customer portal", load: portalSettingsTab },
    { key: "blocked", label: "Blocked IPs", load: (el) => pageSecurity(el) },
    { key: "sent", label: "Sent messages", load: async (el) => {
      const rows = await GET("notifications");
      el.replaceChildren(table([
        { label: "When", render: (r) => fmtTime(r.created_at) },
        { label: "By", render: (r) => r.channel },
        { label: "To", render: (r) => noPlus(r.recipient), cls: "mono" },
        { label: "Subject", render: (r) => r.subject },
        { label: "Result", render: (r) => [statusBadge(r.status), r.error ? h("div", { class: "muted small" }, r.error) : null] },
      ], rows, { card: true, emptyTitle: "Nothing sent yet." }));
    } },
  ].filter(Boolean), hashParam("tab") || undefined);
  t.el.classList.add("side");
  // "Find a setting": shows the matching rows of every section at once
  const results = h("div", { class: "sfind", hidden: true });
  find.oninput = debounce(() => {
    const v = find.value.trim().toLowerCase();
    results.hidden = !v; t.el.hidden = !!v;
    if (!v) return;
    const all = Object.values(F).flat().filter((f) => `${f.label} ${f.help || ""} ${f.more || ""}`.toLowerCase().includes(v));
    results.replaceChildren(all.length ? settingList(all, { ...st, smtp_password: "", telegram_bot_token: "" }, opts2) : stateEmpty("No setting matches", "Try another word."));
  }, 200);
  const total = Object.values(F).flat().length;
  state.head?.setSub?.(`${fmtInt(total)} platform-wide settings. Changes apply right away to new calls.`);
  state.head?.setRight?.(h("label", { class: "tsearch sfind-box" }, icon("l-search"), find));
  root.replaceChildren(results, t.el);
}
async function templatesTab(el) {
  const rows = await GET("email-templates");
  const NAMES = { topup: "Payment receipt", low_balance: "Low balance", welcome: "Portal welcome", alarm: "Alarm" };
  el.replaceChildren(h("p", { class: "muted" }, "Words in braces, like {name}, are filled in when the message is sent."),
    ...rows.map((tp) => {
      const f = form([
        { name: "subject", label: "Subject" },
        { name: "body", label: "Text", type: "textarea", plain: true },
        { name: "enabled", label: "Send it", type: "bool", options: [["1", "Yes"], ["0", "No, never send this one"]] },
      ], tp);
      return h("div", { class: "card card-body tmpl" }, h("h3", { class: "form-heading" }, NAMES[tp.key] || tp.key),
        (tp.fields || []).length ? h("p", { class: "muted small" }, "Fields: ", tp.fields.map((x) => `{${x}}`).join(" ")) : null, f.el,
        can("settings", "edit") ? h("div", { class: "toolbar end" }, h("button", { class: "btn primary", onclick: busy(() => run(() => api("PUT", `email-templates/${tp.key}`, f.read()), "Saved.")) }, "Save")) : null);
    }));
}

// ------------------------------------------------------------------ staff, roles, API keys, activity
const SCREEN_NAMES = { dashboard: "Dashboard and health", live: "Live calls", dialer: "Web dialer", customers: "Customers and app users", sip: "SIP users", carriers: "Trunks and providers", routes: "Trunk groups", plans: "Rates and imports", ai: "AI and campaigns", security: "Security lists and account security", stir: "STIR/SHAKEN", support: "Support tickets", system: "System pages", billing: "Money", cdrs: "Call records", reports: "Reports", numbers: "Inbound numbers", messaging: "SMS and eSIM", settings: "Settings, alarms, backups", staff: "Staff and access" };
async function pageStaff(root) {
  const t = tabs([
    { key: "staff", label: "Staff", load: staffTab },
    { key: "roles", label: "Custom roles", load: rolesTab },
    { key: "keys", label: "API keys", load: keysTab },
  ]);
  root.replaceChildren(h("div", { class: "card card-body" }, t.el));
}
async function staffTab(el) {
  const lk = await lookups(true);
  const load = async () => {
    const rows = await GET("admins");
    el.replaceChildren(
      h("div", { class: "toolbar" }, h("span", { class: "muted" }, "Built-in roles: admin can do everything; manager everything but staff and settings; support can only look."), h("div", { class: "spacer" }),
        can("staff", "edit") ? h("button", { class: "btn primary small", onclick: () => editStaff(null) }, icon("plus"), "Add staff") : null),
      h("div", { class: "card" }, table([
        { label: "Username", render: (r) => h("b", {}, r.username) },
        { label: "Name", render: (r) => r.name || "" },
        { label: "Role", render: (r) => r.role_name || r.role },
        { label: "Sees", render: (r) => (r.own_customers_only ? `Own customers (${r.customers})` : "All customers") },
        { label: "Last sign-in", render: (r) => fmtTime(r.last_login_at) || "never" },
        { label: "Status", render: (r) => statusBadge(r.status) },
      ], rows, { onRow: can("staff", "edit") ? (r) => (r.id === state.me.id ? toast("Change your own password from the menu.") : editStaff(r)) : null })));
  };
  const editStaff = (row) => {
    const f = form([
      row ? null : { name: "username", label: "Username", required: true },
      { name: "name", label: "Name", help: "The person behind the account, shown in the staff list and the audit log." },
      { name: "email", label: "Email" },
      row ? { name: "new_password", label: "New password", type: "password", help: "Leave empty to keep. They must change it at next sign-in.", default: "" }
        : { name: "password", label: "First password", type: "password", default: genSecret(14), help: "They must change it when they first sign in." },
      { name: "role", label: "Built-in role", type: "select", options: [["support", "Support (look only)"], ["manager", "Manager"], ["admin", "Admin (everything)"]] },
      { name: "role_id", label: "Custom role", type: "select", int: true, options: opts(lk.staff_roles, "None (use the built-in role)"), help: "A custom role replaces the built-in one's screens." },
      { name: "own_customers_only", label: "Customers", type: "bool", options: [["0", "All customers"], ["1", "Only customers they manage"]] },
      row ? { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["disabled", "Disabled (cannot sign in)"]] } : null,
    ], row || { role: "support", own_customers_only: 0 });
    const close = drawer(row ? row.username : "Add staff", f.el, [row ? h("button", { class: "btn danger", onclick: busy(async () => {
      if (!await confirmBox(`Delete ${row.username}?`, "They are signed out and cannot sign in again. Customers they manage keep working with no manager.", "Delete", true)) return;
      await run(() => api("DELETE", `admins/${row.id}`), "Staff account deleted."); close(); load(); lookups(true);
    }) }, "Delete") : null, h("button", { class: "btn primary", onclick: busy(async () => {
      const v = f.read();
      if (row && !v.new_password) delete v.new_password;
      if (row) await run(() => api("PATCH", `admins/${row.id}`, v), "Saved."); else await run(() => api("POST", "admins", v), "Staff account created.");
      close(); load(); lookups(true);
    }) }, row ? "Save" : "Create account")].filter(Boolean));
  };
  await load();
}
async function rolesTab(el) {
  const box = h("div");
  const reload = () => subList(box, {
    path: "staff-roles", screen: "staff", noun: "roles", noDelete: true,
    intro: "Pick exactly which screens a role may see or change. Hiding prices removes cost, carriers and profit everywhere for that role.",
    columns: [
      { label: "Name", render: (r) => h("b", {}, r.name) },
      { label: "Screens", render: (r) => { let p = {}; try { p = JSON.parse(r.permissions || "{}"); } catch { /* */ } return Object.entries(p).filter(([, v]) => v !== "none").map(([k, v]) => `${SCREEN_NAMES[k] || k} (${v === "edit" ? "change" : "see"})`).join(", "); } },
      { label: "Prices", render: (r) => (r.hide_prices ? "Hidden" : "Shown") },
      can("staff", "edit") ? { label: "", render: (r) => h("button", { class: "btn small", onclick: () => editRole(r) }, "Edit") } : null,
    ].filter(Boolean),
  });
  el.replaceChildren(can("staff", "edit") ? h("div", { class: "toolbar end" }, h("button", { class: "btn primary small", onclick: () => editRole(null) }, icon("plus"), "Add role")) : null, box);
  await reload();
  function editRole(row) {
    let p = {};
    try { p = row ? JSON.parse(row.permissions || "{}") : {}; } catch { /* */ }
    const name = h("input", { type: "text", value: row?.name || "", "aria-label": "Role name" });
    const hide = h("input", { type: "checkbox", checked: !!row?.hide_prices });
    const grid = h("table", { class: "perm" }, h("thead", {}, h("tr", {}, h("th", {}, "Screen"), ["none", "view", "edit"].map((l) => h("th", { class: "c" }, { none: "No", view: "See", edit: "Change" }[l])))),
      h("tbody", {}, state.lk.screens.filter((sc) => sc !== "staff").map((sc) => h("tr", {}, h("td", {}, SCREEN_NAMES[sc] || sc),
        ["none", "view", "edit"].map((l) => h("td", { class: "c" }, h("input", { type: "radio", name: "p-" + sc, value: l, checked: (p[sc] || "none") === l, "aria-label": `${SCREEN_NAMES[sc] || sc}: ${{ none: "no", view: "see", edit: "change" }[l]}` })))))));
    const close = drawer(row ? row.name : "New role", h("div", {},
      h("label", { class: "field" }, h("span", {}, "Name"), name), h("div", { class: "gap" }), grid,
      h("label", { class: "check" }, hide, " Hide prices, carriers and profit"),
      h("p", { class: "muted small" }, "Staff and access stays admin-only.")), [
      row ? h("button", { class: "btn danger", onclick: busy(async () => {
        if (!await confirmBox("Delete this role?", "Staff with this role fall back to their built-in role.", "Delete", true)) return;
        await run(() => api("DELETE", `staff-roles/${row.id}`), "Deleted."); close(); reload(); lookups(true);
      }) }, "Delete") : null,
      h("button", { class: "btn primary", onclick: busy(async () => {
        const perms = {};
        grid.querySelectorAll("input:checked").forEach((i) => { perms[i.name.slice(2)] = i.value; });
        const v = { name: name.value, permissions: JSON.stringify(perms), hide_prices: hide.checked };
        if (row) await run(() => api("PATCH", `staff-roles/${row.id}`, v), "Saved."); else await run(() => api("POST", "staff-roles", v), "Role added.");
        close(); reload(); lookups(true);
      }) }, row ? "Save" : "Add role")].filter(Boolean));
  }
}
async function keysTab(el) {
  const load = async () => {
    const rows = await GET("api-keys");
    el.replaceChildren(
      h("div", { class: "toolbar" }, h("span", { class: "muted" }, "For your own scripts and billing tools. Send the key as the header Authorization: Bearer followed by the key. Keys never change settings or staff."), h("div", { class: "spacer" }),
        can("staff", "edit") ? h("button", { class: "btn primary small", onclick: () => editKey(null) }, icon("plus"), "New key") : null),
      h("div", { class: "card" }, table([
        { label: "Name", render: (r) => h("b", {}, r.name) },
        { label: "Key ID", render: (r) => r.key_id, cls: "mono" },
        { label: "Access", render: (r) => (r.access === "write" ? "Read and change" : "Read only") },
        { label: "Only from", render: (r) => r.allowed_ips || "Any address", cls: "mono" },
        { label: "Last used", render: (r) => fmtTime(r.last_used_at) || "never" },
        { label: "Status", render: (r) => statusBadge(r.status) },
      ], rows, { onRow: can("staff", "edit") ? editKey : null, emptyTitle: "No API keys." })));
  };
  const editKey = (row) => {
    const f = form([
      { name: "name", label: "Name", required: true, placeholder: "Billing export" },
      { name: "access", label: "Access", type: "select", options: [["read", "Read only"], ["write", "Read and change"]] },
      { name: "allowed_ips", label: "Only from these IPs", placeholder: "203.0.113.10, 198.51.100.0/24", help: "Empty: any address." },
      row ? { name: "status", label: "Status", type: "select", options: [["active", "Active"], ["disabled", "Disabled"]] } : null,
    ], row || { access: "read" });
    const close = drawer(row ? row.name : "New API key", f.el, [
      row ? h("button", { class: "btn danger", onclick: busy(async () => {
        if (!await confirmBox("Delete this key?", "Scripts using it stop working at once.", "Delete", true)) return;
        await run(() => api("DELETE", `api-keys/${row.id}`), "Deleted."); close(); load();
      }) }, "Delete") : null,
      h("button", { class: "btn primary", onclick: busy(async () => {
        if (row) { await run(() => api("PATCH", `api-keys/${row.id}`, f.read()), "Saved."); close(); load(); return; }
        const r = await run(() => api("POST", "api-keys", f.read()));
        close(); load();
        showOnce("Your new API key", r.message, r.key);
      }) }, row ? "Save" : "Make key")].filter(Boolean));
  };
  await load();
}
async function pageAudit(root) {
  const q = h("input", { type: "search", placeholder: "Search who, action or target", "aria-label": "Search" });
  const body = h("div");
  const load = async () => {
    const rows = await GET(`audit?limit=300&q=${encodeURIComponent(q.value)}`);
    body.replaceChildren(table([
      { label: "When", render: (r) => fmtTime(r.created_at) },
      { label: "Who", render: (r) => r.username || "—" },
      { label: "Action", render: (r) => r.action },
      { label: "What", render: (r) => r.target },
      { label: "Detail", render: (r) => r.detail, cls: "mono wrap" },
      { label: "From IP", render: (r) => r.ip, cls: "mono" },
    ], rows, { emptyTitle: "Nothing logged." }));
  };
  q.oninput = debounce(load, 250);
  root.replaceChildren(h("div", { class: "toolbar" }, q, h("span", { class: "muted" }, "Every change and sign-in, newest first.")), h("div", { class: "card" }, body));
  await load();
}

boot();
