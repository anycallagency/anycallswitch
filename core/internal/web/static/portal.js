/* Any Call Switch customer portal. Plain JavaScript, no build step. Helpers live in core.js.
   The shell, menu and pages follow the Any Call customer portal: grouped sidebar, status chips,
   page tabs, page title with a one-line description, KPI tiles, filter chips, tables that turn
   into cards on a phone. Pages owned by other modules are used when their script is loaded. */
"use strict";

const P = { me: null, timers: [], acct: null };
// countries for the sign-up form: the ISO codes the flag set covers, named by the browser
const SU_CODES = ["ad", "ae", "af", "ag", "ai", "al", "am", "ao", "aq", "ar", "as", "at", "au", "aw", "ax", "az", "ba", "bb", "bd", "be", "bf", "bg", "bh", "bi", "bj", "bl", "bm", "bn", "bo", "bq", "br", "bs", "bt", "bv", "bw", "by", "bz", "ca", "cc", "cd", "cf", "cg", "ch", "ci", "ck", "cl", "cm", "cn", "co", "cp", "cr", "cu", "cv", "cw", "cx", "cy", "cz", "de", "dg", "dj", "dk", "dm", "do", "dz", "ec", "ee", "eg", "eh", "er", "es", "et", "eu", "fi", "fj", "fk", "fm", "fo", "fr", "ga", "gb", "gd", "ge", "gf", "gg", "gh", "gi", "gl", "gm", "gn", "gp", "gq", "gr", "gs", "gt", "gu", "gw", "gy", "hk", "hm", "hn", "hr", "ht", "hu", "ic", "id", "ie", "il", "im", "in", "io", "iq", "ir", "is", "it", "je", "jm", "jo", "jp", "ke", "kg", "kh", "ki", "km", "kn", "kp", "kr", "kw", "ky", "kz", "la", "lb", "lc", "li", "lk", "lr", "ls", "lt", "lu", "lv", "ly", "ma", "mc", "md", "me", "mf", "mg", "mh", "mk", "ml", "mm", "mn", "mo", "mp", "mq", "mr", "ms", "mt", "mu", "mv", "mw", "mx", "my", "mz", "na", "nc", "ne", "nf", "ng", "ni", "nl", "no", "np", "nr", "nu", "nz", "om", "pa", "pc", "pe", "pf", "pg", "ph", "pk", "pl", "pm", "pn", "pr", "ps", "pt", "pw", "py", "qa", "re", "ro", "rs", "ru", "rw", "sa", "sb", "sc", "sd", "se", "sg", "sh", "si", "sj", "sk", "sl", "sm", "sn", "so", "sr", "ss", "st", "sv", "sx", "sy", "sz", "tc", "td", "tf", "tg", "th", "tj", "tk", "tl", "tm", "tn", "to", "tr", "tt", "tv", "tw", "tz", "ua", "ug", "um", "un", "us", "uy", "uz", "va", "vc", "ve", "vg", "vi", "vn", "vu", "wf", "ws", "xk", "xx", "ye", "yt", "za", "zm", "zw"];
const papi = makeApi("/api/portal/", {
  unauthorized: () => { P.me = null; portalSignIn(); },
  skip401: (p) => p === "login",
});
const PGET = (p) => papi("GET", p);

/* Everything below is private to this file: a block keeps its names from clashing with the
   portal scripts of other modules, which load first and share the page's global scope. */
{
const ext = (name) => (typeof window[name] === "function" ? window[name] : comingSoonPage);

/* The customer menu, grouped as in Any Call. `title`/`desc` head the page; `alias` keeps old links working.
   A page given as () => ext("name") belongs to another module and is looked up when it opens. */
const NAVP = [
  { group: "Overview", icon: "dash", items: [
    { path: "dashboard", label: "Dashboard", page: dashboardPage, alias: ["home"] },
  ] },
  { group: "Client", icon: "phone", items: [
    { path: "dialer", label: "Web Dialer", page: () => ext("portalDialerPage"), desc: "Call from your browser on one of your SIP lines." },
    { path: "sip-users", label: "My SIP Users", title: "SIP Accounts", page: sipUsersPage, alias: ["sip"],
      desc: "The SIP lines on your account and how to connect a phone, softphone or PBX to them." },
    { path: "live-calls", label: "Live Calls", page: liveCallsPage, desc: "Calls in progress on your endpoints, refreshed every five seconds." },
  ] },
  { group: "Numbers", icon: "list", items: [
    { path: "buy-number", label: "Buy Number", page: () => ext("portalBuyNumberPage"), desc: "Pick a phone number from the catalogue. The monthly price is shown before you buy." },
    { path: "numbers", label: "My Numbers", page: () => ext("portalNumbersPage"), desc: "The numbers you hold and where their calls go." },
    { path: "ivr", label: "IVR", page: () => ext("portalIvrPage"), desc: "Voice menus that answer the calls of your numbers." },
    { path: "voicemail", label: "Voicemail", page: () => ext("portalVoicemailPage"), desc: "Messages callers left in your IVRs." },
  ] },
  { group: "Billing", icon: "wallet", items: [
    { path: "billing", label: "Balance", page: balancePage, alias: ["topup"],
      desc: "Top up your wallet with a card, PayPal, a bank transfer or crypto. Your balance is credited once the payment is confirmed — never before." },
    { path: "transactions", label: "Wallet", page: walletPage, alias: ["payments"],
      desc: "Money into and out of your account: top-ups, operator adjustments, and charges that were not calls. Call charges are itemised on CDR, with the destination, duration and rate behind each one." },
    { path: "balance", label: "Payment Info", page: paymentInfoPage, desc: "What this account holds, and the payments you have told us about." },
  ] },
  { group: "AI", icon: "pulse", items: [
    // ext() checks typeof: the page belongs to the dialer module (portal-dialer.js) and is used only when it is loaded
    { path: "ai-plans", label: "AI plans", page: () => ext("portalAiPlansPage"),
      desc: "Subscribe to an AI plan to answer calls with AI voice agents and run outbound AI campaigns." },
    { path: "ai-agents", label: "AI agents", page: () => ext("portalAiAgentsPage"), desc: "Voice agents that answer and place calls for you." },
    { path: "ai-campaigns", label: "Campaigns", page: () => ext("portalCampaignsPage"), desc: "Call lists your AI agents work through." },
    { path: "ai-cdr", label: "AI call history", page: () => ext("portalAiCallsPage"), desc: "Every call an AI agent made or answered." },
    { path: "ai-subscription", label: "AI subscription", page: () => ext("portalAiSubscriptionPage"),
      desc: "Your AI plan and its monthly charges. The plan is assigned by an administrator." },
  ] },
  { group: "SMS & eSIM", icon: "globe", items: [
    { path: "sms", label: "SMS", page: () => ext("portalSmsPage"), desc: "Send text messages and see the ones you sent and received." },
    { path: "esim", label: "eSIM", page: () => ext("portalEsimPage"), desc: "Mobile data for travel, installed with a QR code." },
  ] },
  { group: "Rates", icon: "rates", items: [
    { path: "plan", label: "My Plan", page: myPlanPage, desc: "Your plan first, then the plans your provider publishes — the prefixes each may route to, and the screening each applies." },
    { path: "change-plan", label: "Change Plan", title: "Change plan", page: changePlanPage,
      desc: "The plan your calls are priced on, and the plans your administrator has made available to you." },
    { path: "rates", label: "My Rates", title: "Rates", page: ratesPage, desc: "Your selling rates. These are the prices billed to your account — carrier cost and margin are not part of this view." },
  ] },
  { group: "Calls", icon: "cdr", items: [
    { path: "cdr", label: "CDR", title: "Call History", page: (r, c) => cdrPage(r, c, "all"), alias: ["calls"],
      desc: "Your rated calls. Carrier, trunk and cost-side figures are not part of this view." },
    { path: "cdr-failed", label: "Failed Calls", page: (r, c) => cdrPage(r, c, "failed"),
      desc: "Calls that did not complete, with the reason recorded for your account." },
    { path: "cdr-blocked", label: "Blocked Calls", page: (r, c) => cdrPage(r, c, "blocked"),
      desc: "Calls stopped by a security rule before routing." },
  ] },
  { group: "Support", icon: "ticket", items: [
    { path: "support", label: "Tickets", title: "Support", page: () => ext("portalTicketsPage"), desc: "Report a call issue and track its progress." },
  ] },
  { group: "Account", icon: "users", items: [
    { path: "account", label: "Profile", page: profilePage, desc: "Your account details as they are held on the switch." },
    { path: "security", label: "Security", page: securityPage, desc: "Your portal password and the devices signed in to this login." },
    { path: "delete-account", label: "Delete account", page: () => ext("portalDeletionRequest"), desc: "Ask us to close this account and erase its data." },
  ] },
];
const PAGES = NAVP.flatMap((g) => g.items.map((it) => ({ ...it, group: g.group })));
const ppath = () => (location.hash.replace(/^#\/?/, "") || "dashboard").split("?")[0];
const pparam = (k) => new URLSearchParams(location.hash.split("?")[1] || "").get(k);
const findPage = (path) => PAGES.find((p) => p.path === path || (p.alias || []).includes(path));
/* Sections the operator switched off (Settings → Customer portal), from /api/portal/me: gone from the menu,
   search and page tabs; opened by link they say so. Their API answers 403 as well. */
const isOff = (p) => !!p && (P.me?.off || []).includes(p.path);
const offPage = (root) => root.replaceChildren(h("div", { class: "card empty" }, h("b", {}, "This page is switched off."),
  "It is not available on your account. Ask support if you need it."));
window.addEventListener("hashchange", () => P.me && portalShell());

async function portalBoot() {
  try { P.me = await PGET("me"); signedIn(); } catch { if (!P.me) portalSignIn(); }
}
/* After sign-in: Any Call's customer formats (money "24.94 USD", times "2026-12-25 20:53:19"), then the shell. */
function signedIn() {
  setMoneyStyle("code", P.me.currency || "USD");
  Promise.resolve(P.brandReady).finally(() => portalShell()); // the shell shows the brand name, logo and version
}

function portalSignIn(mode) {
  P.timers.forEach(clearInterval); P.timers = [];
  document.querySelectorAll(".scrim, .dialog").forEach((el) => el.remove());
  // the language button and the sign-up tab need /api/brand: draw once it is read (or failed)
  const tools = h("div", { class: "signin-tools" }, themePicker());
  const holder = h("div");
  document.getElementById("app").replaceChildren(holder);
  Promise.resolve(P.brandReady).finally(() => {
    const b = P.brand || {};
    const t = acsTranslate.button(); if (t) tools.prepend(t);
    const canSignup = !!b.signup;
    let signup = canSignup && (mode === "signup" || /^#\/?signup/.test(location.hash));
    const name = b.name || "Any Call";
    const brand = h("span", { class: "signin-brand" }, b.logo_url ? h("img", { src: b.logo_url, alt: "", width: 32, height: 32, class: "brand-logo" }) : signalMark(32),
      h("b", {}, name, h("small", {}, "Customer portal")));
    const box = h("div", { class: "signin-box" });
    const pitch = { title: h("h2"), text: h("p") };
    const page = signinPage({ brand, tools, title: "", text: "", form: box });
    page.querySelector(".signin-pitch").replaceChildren(pitch.title, pitch.text);
    holder.replaceWith(page);

    const tabs = canSignup ? h("div", { class: "signin-tabs", role: "tablist", "aria-label": "Sign in or create an account" }) : null;
    function draw() {
      pitch.title.textContent = signup ? "Open an account and start calling." : "Your lines, calls and balance.";
      pitch.text.textContent = signup
        ? "Create your account, add credit, then call from the dialer in the portal or set up your own phone."
        : "See every call and what it cost, top up, change your plan and find the settings for your phones.";
      if (tabs) tabs.replaceChildren(
        h("button", { type: "button", role: "tab", "aria-selected": String(!signup), onclick: () => { if (signup) { signup = false; history.replaceState(null, "", location.pathname); draw(); } } }, "Sign in"),
        h("button", { type: "button", role: "tab", "aria-selected": String(signup), onclick: () => { if (!signup) { signup = true; history.replaceState(null, "", "#signup"); draw(); } } }, "Create account"));
      box.replaceChildren(...[tabs, signup ? signupForm() : signinForm()]);
      const first = box.querySelector("input"); if (first) first.focus();
    }
    function signinForm() {
      const err = h("div", { class: "err", role: "alert" });
      const email = h("input", { type: "text", name: "email", autocomplete: "username", autocapitalize: "none", spellcheck: "false", required: true });
      const pass = h("input", { type: "password", name: "password", autocomplete: "current-password", required: true });
      const btn = h("button", { class: "btn primary signin-go", type: "submit" }, "Sign in");
      return h("form", { onsubmit: async (e) => {
        e.preventDefault(); err.textContent = ""; btn.disabled = true; btn.textContent = "Signing in…";
        try { P.me = await papi("POST", "login", { email: email.value.trim(), password: pass.value }); P.me = await PGET("me"); signedIn(); }
        catch (x) {
          // a staff login typed here (root, admin…) is not a customer account: say where staff sign in
          err.replaceChildren(x.message, x.status === 401 && !email.value.includes("@")
            ? h("span", {}, " Staff accounts sign in at ", h("a", { href: "/" }, "the staff panel"), ".") : null);
          btn.disabled = false; btn.textContent = "Sign in"; pass.select();
        }
      } },
        h("h1", {}, "Sign in"),
        h("p", { class: "muted" }, "Use the email or username and the portal password of your account."),
        h("label", { class: "field" }, h("span", {}, "Email or username"), email),
        passwordField("Password", pass),
        btn, err,
        h("p", { class: "signin-alt" }, "Forgot your password? Ask your provider to set a new one."));
    }
    /* Create account: the same questions as Any Call's sign-up, in the same two steps.
       Step 1 is the account (username, email, password twice), step 2 the person (name, contacts, plan). */
    const SU = { step: 1, v: {}, form: null };
    function signupForm() {
      const err = h("div", { class: "err", role: "alert" });
      const wrap = h("div", { class: "su" });
      const loadForm = SU.form ? Promise.resolve(SU.form) : PGET("signup/form").then((f) => (SU.form = f)).catch(() => ({ open: false }));
      loadForm.then((f) => {
        if (!f.open) { wrap.replaceChildren(h("p", { class: "muted" }, "New accounts are not open here. Ask your provider for an account.")); return; }
        wrap.replaceChildren(SU.step === 1 ? stepOne(f) : stepTwo(f));
        const first = wrap.querySelector("input"); if (first) first.focus();
      });
      const steps = () => h("div", { class: "su-steps", "aria-label": `Step ${SU.step} of 2` },
        h("span", { class: SU.step >= 1 ? "on" : "" }), h("span", { class: SU.step >= 2 ? "on" : "" }),
        h("small", {}, SU.step === 1 ? "Step 1 of 2: your account" : "Step 2 of 2: about you"));
      const keep = (inp, k) => { inp.value = SU.v[k] || ""; inp.addEventListener("input", () => { SU.v[k] = inp.value; }); return inp; };
      const opt = (t) => h("em", {}, t);

      function stepOne(f) {
        const user = keep(h("input", { type: "text", name: "username", autocomplete: "username", autocapitalize: "none", spellcheck: "false", required: true, maxlength: 32 }), "username");
        const avail = h("small", { class: "su-avail" });
        const email = keep(h("input", { type: "email", name: "email", autocomplete: "email", autocapitalize: "none", spellcheck: "false", required: true, maxlength: 160 }), "email");
        const pass = keep(h("input", { type: "password", name: "new-password", autocomplete: "new-password", required: true }), "password");
        const pass2 = keep(h("input", { type: "password", name: "confirm-password", autocomplete: "new-password", required: true }), "confirm");
        let free = null, t = null;
        const check = () => {
          clearTimeout(t); free = null; avail.textContent = ""; avail.className = "su-avail";
          const u = user.value.trim();
          if (!u) return;
          if (!/^[A-Za-z0-9_]{4,32}$/.test(u)) { avail.textContent = "4 to 32 letters, digits or _."; return; }
          t = setTimeout(async () => {
            const r = await PGET("signup/username?u=" + encodeURIComponent(u)).catch(() => ({}));
            if (user.value.trim() !== u || typeof r.available !== "boolean") return;
            free = r.available; avail.textContent = free ? "Available." : "Taken. Choose another.";
            avail.className = "su-avail " + (free ? "good" : "bad");
          }, 350);
        };
        user.addEventListener("input", check); if (user.value) check();
        return h("form", { onsubmit: (e) => {
          e.preventDefault(); err.textContent = "";
          if (!/^[A-Za-z0-9_]{4,32}$/.test(user.value.trim())) { err.textContent = "Choose a username of 4 to 32 letters, digits or _."; user.focus(); return; }
          if (free === false) { err.textContent = "That username is taken. Choose another."; user.focus(); return; }
          if (pass.value.length < (f.min_password || 10)) { err.textContent = `Choose a password of at least ${f.min_password || 10} characters.`; pass.focus(); return; }
          if (pass.value !== pass2.value) { err.textContent = "The two passwords are different."; pass2.focus(); return; }
          SU.step = 2; box.replaceChildren(...[tabs, signupForm()]);
        } },
          h("h1", {}, "Create your account"), steps(),
          h("label", { class: "field" }, h("span", {}, "Username"), user, avail),
          h("label", { class: "field" }, h("span", {}, "Email address"), email),
          passwordField("Password", pass, `At least ${f.min_password || 10} characters.`),
          passwordField("Confirm password", pass2),
          h("button", { class: "btn primary signin-go", type: "submit" }, "Continue"), err);
      }

      function stepTwo(f) {
        const need = f.contacts === "required", ask = f.contacts !== "off";
        const nm = keep(h("input", { type: "text", name: "name", autocomplete: "name", required: true, maxlength: 100 }), "name");
        const co = keep(h("input", { type: "text", name: "organization", autocomplete: "organization", maxlength: 160 }), "company");
        const ph = keep(h("input", { type: "tel", name: "tel", autocomplete: "tel", maxlength: 40, placeholder: "1 555 000 0000" }), "phone");
        const names = (() => { try { return new Intl.DisplayNames(["en"], { type: "region" }); } catch { return null; } })();
        const countries = SU_CODES.map((c) => [c, (names && names.of(c.toUpperCase())) || c.toUpperCase()]).sort((a, b) => a[1].localeCompare(b[1]));
        const ctry = h("select", { name: "country", autocomplete: "country-name" }, h("option", { value: "" }, "Choose a country"),
          ...countries.map(([, n]) => h("option", { value: n }, n)));
        ctry.value = SU.v.country || ""; ctry.addEventListener("change", () => { SU.v.country = ctry.value; });
        const tg = keep(h("input", { type: "text", name: "telegram", autocapitalize: "none", spellcheck: "false", maxlength: 65, placeholder: "@username", required: need }), "telegram");
        const wa = keep(h("input", { type: "tel", name: "whatsapp", maxlength: 32, placeholder: "1 555 000 0000", required: need }), "whatsapp");
        const plans = f.plans || [];
        if (!plans.some((p) => String(p.id) === String(SU.v.plan))) SU.v.plan = plans[0] ? String(plans[0].id) : "";
        const planList = plans.length ? h("fieldset", { class: "su-plans" }, h("legend", {}, "Choose your plan"),
          ...plans.map((p) => h("label", { class: "su-plan" },
            h("input", { type: "radio", name: "plan", value: String(p.id), checked: String(p.id) === SU.v.plan, onchange: () => { SU.v.plan = String(p.id); } }),
            h("span", {}, h("b", {}, p.name), p.note ? h("small", {}, p.note) : null)))) : null;
        const btn = h("button", { class: "btn primary signin-go", type: "submit" }, "Create account");
        return h("form", { onsubmit: async (e) => {
          e.preventDefault(); err.textContent = "";
          if (nm.value.trim().length < 2) { err.textContent = "Enter your full name."; nm.focus(); return; }
          if (need && (!tg.value.trim() || !wa.value.trim())) { err.textContent = "Enter your Telegram username and your WhatsApp number. They are how we reach you."; (tg.value.trim() ? wa : tg).focus(); return; }
          btn.disabled = true; btn.textContent = "Creating your account…";
          try {
            await papi("POST", "signup", { username: SU.v.username.trim(), email: SU.v.email.trim(), password: SU.v.password, password_confirm: SU.v.confirm,
              name: nm.value, company: co.value, phone: ph.value.trim(), country: ctry.value, telegram: tg.value.trim(), whatsapp: wa.value.trim(),
              plan_id: Number(SU.v.plan) || 0 });
            P.me = await PGET("me");
            SU.v = {}; SU.step = 1;
            history.replaceState(null, "", location.pathname);
            toast("Account created. Welcome.");
            signedIn();
          } catch (x) {
            err.textContent = x.message; btn.disabled = false; btn.textContent = "Create account";
            if (/^(That username|Choose a username|Choose a password|The two passwords|Enter a valid email|An account with this email)/.test(x.message)) { SU.step = 1; const msg = x.message; box.replaceChildren(...[tabs, signupForm()]); setTimeout(() => { const e2 = box.querySelector(".err"); if (e2) e2.textContent = msg; }, 50); }
          }
        } },
          h("h1", {}, "Create your account"), steps(),
          h("label", { class: "field" }, h("span", {}, "Full name"), nm),
          h("label", { class: "field" }, h("span", {}, "Company ", opt("optional")), co),
          h("div", { class: "su-two" },
            h("label", { class: "field" }, h("span", {}, "Phone ", opt("optional")), ph),
            h("label", { class: "field" }, h("span", {}, "Country ", opt("optional")), ctry)),
          ask ? h("div", { class: "su-two" },
            h("label", { class: "field" }, h("span", {}, "Telegram ", need ? null : opt("optional")), tg),
            h("label", { class: "field" }, h("span", {}, "WhatsApp ", need ? null : opt("optional")), wa)) : null,
          need ? h("small", { class: "su-note" }, "We reach you on Telegram and WhatsApp about your account.") : null,
          planList,
          h("div", { class: "su-actions" },
            h("button", { class: "btn", type: "button", onclick: () => { SU.step = 1; box.replaceChildren(...[tabs, signupForm()]); } }, "Back"),
            btn),
          err);
      }
      return wrap;
    }
    draw();
  });
}

// ------------------------------------------------------------------ shell

const GROUP_ICON_P = { Overview: "l-dash", Client: "l-call", Numbers: "l-phone", Billing: "l-wallet", AI: "l-bot", "SMS & eSIM": "l-msg",
  Rates: "l-receipt", Calls: "l-fileclock", Support: "l-buoy", Account: "l-user" };
const pstore = {
  get(k, d, ses) { try { return JSON.parse((ses ? sessionStorage : localStorage).getItem(k)) ?? d; } catch { return d; } },
  set(k, v, ses) { try { (ses ? sessionStorage : localStorage).setItem(k, JSON.stringify(v)); } catch { /* private mode */ } },
};

function portalShell() {
  P.timers.forEach(clearInterval); P.timers = [];
  document.querySelectorAll(".scrim, .dialog, .menu-pop").forEach((el) => el.remove());
  const cur = findPage(ppath()) || PAGES[0];
  const brandName = P.brand?.name || P.me.seller || "Any Call";
  const collapsed = new Set(pstore.get("acs-portal-nav-collapsed", []));
  const scrim = h("div", { class: "scrim-nav", onclick: () => closeDrawer() });
  const closeDrawer = () => { rail.classList.remove("open"); scrim.classList.remove("open"); };
  const rail = h("aside", { class: "rail", "aria-label": "Navigation" },
    h("a", { class: "brand", href: "#/dashboard" }, P.brand?.logo_url ? h("img", { src: P.brand.logo_url, alt: brandName, width: 30, height: 30, class: "brand-logo" }) : signalMark(30),
      h("span", {}, h("b", { class: "brand-up" }, brandName), h("small", {}, "Customer Portal")),
      h("button", { class: "drawer-close", type: "button", "aria-label": "Close navigation", onclick: (e) => { e.preventDefault(); closeDrawer(); } }, icon("l-x"))),
    h("nav", { class: "nav", "aria-label": "Portal" },
      NAVP.map((g0) => ({ ...g0, items: g0.items.filter((it) => !isOff(it)) })).filter((g) => g.items.length).map((g) => {
        const open = !collapsed.has(g.group) || g.items.includes(cur) || g.items.some((it) => it.path === cur.path);
        const sec = h("section", { class: open ? "" : "collapsed" });
        const btn = h("button", { class: "nav-group", type: "button", "aria-expanded": String(open), onclick: () => {
          const now = !sec.classList.toggle("collapsed");
          btn.setAttribute("aria-expanded", String(now));
          if (now) collapsed.delete(g.group); else collapsed.add(g.group);
          pstore.set("acs-portal-nav-collapsed", [...collapsed]);
        } }, icon(GROUP_ICON_P[g.group] || "l-dash"), g.group, h("span", { class: "n" }, g.items.length), icon("l-chev"));
        sec.append(btn, h("div", { class: "nav-items" }, g.items.map((it) => h("a", { href: "#/" + it.path, "aria-current": it.path === cur.path ? "page" : null, onclick: closeDrawer },
          it.label, it.path === "live-calls" ? h("span", { class: "count", hidden: true, "data-live": "" }) : null))));
        return sec;
      })));

  // status chips, as Any Call's customer header: calls in progress and the wallet, every ten seconds
  const liveN = h("b", {}, "—"), walletN = h("b", {}, num(P.me.balance));
  const liveChip = h("a", { class: "schip", href: "#/live-calls", title: "Calls in progress on your account" }, icon("l-call"), liveN, "live");
  const walletChip = h("a", { class: "schip", href: "#/balance", title: "Your balance" }, icon("l-wallet"), walletN, P.me.currency || "USD");
  const paintStatus = (b) => {
    P.acct = b;
    liveN.textContent = fmtInt(b.live);
    walletN.textContent = num(b.balance);
    const avail = Number(b.available);
    walletChip.className = "schip" + (avail <= 0 ? " crit" : Number(b.balance) < 0 ? " warn" : "");
    walletChip.title = `Balance ${usd(b.balance)}. Available to spend ${usd(b.available)}` + (b.billing === "postpaid" ? ` (balance + credit limit ${usd(b.credit_limit)}).` : ".")
      + (avail <= 0 ? " No funds are available, so new calls will be refused." : "");
    document.querySelectorAll("[data-live]").forEach((el) => { el.textContent = b.live; el.hidden = !b.live; });
  };
  const status = async () => {
    try { paintStatus(await PGET("balance")); }
    catch { liveN.textContent = "—"; liveChip.title = "The number of calls in progress is unknown just now — this is not a report that you have none."; }
  };

  // header search: jump to any page of the portal
  const pop = h("div", { class: "hsearch-pop", hidden: true });
  let hits = [], hi = 0;
  const paintHits = () => {
    const q = search.value.trim().toLowerCase();
    if (!q) { pop.hidden = true; return; }
    hits = PAGES.filter((p) => !isOff(p) && `${p.label} ${p.group} ${p.title || ""}`.toLowerCase().includes(q)).slice(0, 8);
    hi = Math.max(0, Math.min(hi, hits.length - 1));
    pop.replaceChildren(...(hits.length ? hits.map((p, i) => h("a", { href: "#/" + p.path, class: i === hi ? "on" : "", onclick: () => { search.value = ""; pop.hidden = true; } },
      p.label, h("small", {}, p.group))) : [h("div", { class: "none" }, "No page matches.")]));
    pop.hidden = false;
  };
  const search = h("input", { type: "search", placeholder: "Search your portal…", "aria-label": "Search your portal", autocomplete: "off",
    oninput: () => { hi = 0; paintHits(); },
    onblur: () => setTimeout(() => { pop.hidden = true; }, 150),
    onkeydown: (e) => {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); hi += e.key === "ArrowDown" ? 1 : -1; paintHits(); }
      if (e.key === "Escape") { search.value = ""; pop.hidden = true; search.blur(); }
      if (e.key === "Enter" && hits[hi]) { location.hash = "#/" + hits[hi].path; search.value = ""; pop.hidden = true; }
    } });
  const themeBtn = h("button", { class: "hbtn", type: "button", "aria-label": "Toggle light or dark", title: "Light or dark", onclick: () => { toggleTheme(); paintTheme(); } });
  const paintTheme = () => themeBtn.replaceChildren(icon(document.documentElement.dataset.theme === "light" ? "l-moon" : "l-sun"));
  paintTheme();
  const profile = h("a", { class: "profile", href: "#/account", title: "Profile" },
    h("i", { class: "avatar" }, initials(P.me.name)), h("span", {}, h("b", {}, P.me.name), h("small", {}, P.me.company || "Customer")));

  // open-page tabs: Dashboard is pinned; every page visited stays open until closed
  let opened = pstore.get("acs-portal-tabs", [], true).filter((k) => typeof k === "string" && findPage(k) && !isOff(findPage(k)));
  if (cur.path !== "dashboard" && !isOff(cur) && !opened.includes(cur.path)) {
    opened.push(cur.path);
    if (opened.length > 12) opened = opened.slice(-12);
    pstore.set("acs-portal-tabs", opened, true);
  }
  const tabsBar = h("div", { class: "pagetabs", role: "tablist", "aria-label": "Open pages" },
    ["dashboard", ...opened.filter((k) => k !== "dashboard")].map((k, i) => {
      const pg = findPage(k);
      return h("a", { href: "#/" + k, role: "tab", "aria-selected": String(k === cur.path), title: pg.label },
        icon(i === 0 ? "l-home" : "l-monitor"), h("span", {}, i === 0 ? "Home" : pg.label),
        i === 0 ? null : h("i", { role: "button", "aria-label": `Close ${pg.label}`, onclick: (e) => {
          e.preventDefault(); e.stopPropagation();
          const list = pstore.get("acs-portal-tabs", [], true);
          const at = list.indexOf(k);
          const next = list.filter((x) => x !== k);
          pstore.set("acs-portal-tabs", next, true);
          if (k === cur.path) location.hash = "#/" + (next[Math.max(0, at - 1)] || "dashboard");
          else e.target.closest("a").remove();
        } }, icon("l-x")));
    }));

  // the kit's page title: h1, badges beside it, a muted description under it, page buttons on the right; no breadcrumbs
  const head = pageTitle({ title: cur.title || cur.label, sub: cur.desc || "" });
  const ctx = {
    title: (t) => head.setTitle(t),
    badge: (...b) => head.setBadges(...b),
    sub: (t) => head.setSub(t),
    actions: (...a) => head.setRight(...a.filter(Boolean)),
    timer: (fn, ms) => P.timers.push(setInterval(fn, ms)),
    head,
  };
  const announce = h("div", { class: "ac-announce" });
  const pageRoot = h("div", { class: "page" });
  const content = h("main", { class: "content portal-content" }, head, announce, pageRoot);
  const navScroll = document.querySelector(".rail .nav")?.scrollTop || 0;
  document.getElementById("app").replaceChildren(h("div", { class: "shell portal" }, scrim, rail,
    h("div", { class: "main" },
      h("header", { class: "topbar" },
        h("button", { class: "burger", type: "button", "aria-label": "Open navigation", onclick: () => { rail.classList.add("open"); scrim.classList.add("open"); } }, icon("l-menu")),
        h("span", { class: "mobile-brand" }, signalMark(22), h("b", {}, brandName)),
        h("label", { class: "hsearch" }, icon("l-search"), search, h("kbd", {}, "/"), pop),
        h("div", { class: "flex" }),
        h("div", { class: "hgroup pstatus" }, isOff({ path: "live-calls" }) ? null : liveChip, walletChip),
        h("span", { class: "hsep", "aria-hidden": "true" }),
        h("div", { class: "hgroup" }, acsTranslate.button(), themePicker(), themeBtn),
        h("span", { class: "hsep", "aria-hidden": "true" }),
        h("div", { class: "hgroup" }, profile,
          h("button", { class: "hbtn logout", type: "button", "aria-label": "Log out", title: "Log out", onclick: async () => {
            await papi("POST", "logout").catch(() => {}); P.me = null; portalSignIn();
          } }, icon("l-logout")))),
      tabsBar,
      content,
      h("footer", { class: "statusbar" },
        h("span", { class: "brandname" }, brandName), P.brand?.version ? h("span", { class: "mono", title: "Portal build" }, "v" + String(P.brand.version).replace(/^v/, "")) : null,
        h("span", { class: "flex" }),
        h("a", { href: "#/account" }, "Account"),
        h("span", {}, `© ${new Date().getFullYear()} ${brandName}`))),
    // the floating dialer button, as on every Any Call portal; a dialer module may supply a popover
    cur.path !== "dialer" && !isOff({ path: "dialer" }) ? h("a", { class: "fab-dial", href: "#/dialer", title: "Web Dialer", "aria-label": "Open the Web Dialer",
      onclick: (e) => { if (typeof window.openDialerPopover === "function") { e.preventDefault(); window.openDialerPopover(e.currentTarget); } } }, icon("l-call")) : null));
  rail.querySelector(".nav").scrollTop = navScroll;
  document.title = `${cur.title || cur.label} · ${brandName}`;
  if (typeof window.portalAnnouncements === "function") { try { window.portalAnnouncements(announce); } catch { /* their module */ } }
  let page = isOff(cur) ? offPage : cur.page;
  if (page.length === 0) page = page(); // a page of another module, looked up now
  Promise.resolve().then(() => page(pageRoot, ctx))
    .catch((e) => pageRoot.replaceChildren(failedCard(e.message, () => portalShell())));
  const paid = pparam("paid");
  if (paid !== null) {
    history.replaceState(null, "", location.pathname + "#/" + cur.path);
    // returning from the payment page: say what happens next, above the page, until the next navigation
    content.insertBefore(paid === "1"
      ? h("div", { class: "ac-alert info", role: "status" }, h("div", {}, h("b", {}, "Thanks — waiting for the payment provider to confirm."),
        " Your balance updates automatically; there is no need to pay again or refresh."))
      : paid === "review" ? h("div", { class: "ac-alert warn", role: "status" }, h("div", {}, h("b", {}, "We received your payment."), " Our team will add it to your balance. Do not pay again."))
      : h("div", { class: "ac-alert warn", role: "status" }, h("div", {}, h("b", {}, "Payment cancelled."), " Nothing was charged.")), pageRoot);
  }
  status();
  P.timers.push(setInterval(status, 10000));
}
document.addEventListener("keydown", (e) => {
  if (e.key !== "/" || !P.me || e.target.closest("input,textarea,select")) return;
  const el = document.querySelector(".hsearch input"); if (el) { e.preventDefault(); el.focus(); }
});

const initials = (n) => String(n || "?").split(/\s+/).filter(Boolean).map((w) => w[0]).join("").slice(0, 2).toUpperCase();

// ------------------------------------------------------------------ shared pieces

function comingSoonPage(root) {
  root.replaceChildren(h("div", { class: "card empty" }, h("b", {}, "Not switched on yet."),
    "This part of the portal is not available on this server. Ask your provider if you need it."));
}
function failedCard(msg, retry) {
  return h("div", { class: "card empty" }, h("b", {}, "This page could not load."), msg,
    retry ? h("p", {}, h("button", { class: "btn", onclick: retry }, "Try again")) : null);
}
const NA = (hint) => h("span", { class: "na", title: hint || "Not available" }, "Not available");
const mono = (v) => h("span", { class: "mono" }, noPlus(v));
const dash = () => h("span", { class: "faint" }, "—");
/* Any Call formats: money "24.94 USD" (code after the number), times "2026-12-25 20:53:19", durations mm:ss. */
const CUR = () => (P.me && P.me.currency) || "USD";
const num = (v, d = 2) => { const n = Number(v || 0); return (n < 0 ? "-" : "") + Math.abs(n).toFixed(d); };
const usd = (v, d = 2) => fmtMoney(v, d); // setMoneyStyle("code", currency) at sign-in: "24.94 USD"
const money2 = (v) => (v == null || v === "" ? NA() : usd(v, 2));
const pad2 = (n) => String(n).padStart(2, "0"); // also in core.js; this block keeps its own
const ts = (v) => fmtTime(v); // "2026-12-25 20:53:19"
const mmss = (s) => { s = Math.max(0, Math.round(Number(s) || 0)); return `${pad2(Math.floor(s / 60))}:${pad2(s % 60)}`; };
const durS = mmss;
const pct = (v) => (v == null ? NA() : `${Number(v).toFixed(1)}%`);
const secs = (v) => (v == null ? NA() : `${Number(v).toFixed(1)}s`);
const plural = (n, one, many) => `${fmtInt(n)} ${n === 1 ? one : (many || one + "s")}`;
const SIP_TEXT = { 200: "OK", 400: "Bad Request", 401: "Unauthorized", 402: "Payment Required", 403: "Forbidden", 404: "Not Found", 405: "Method Not Allowed",
  407: "Proxy Authentication Required", 408: "Request Timeout", 410: "Gone", 413: "Request Entity Too Large", 415: "Unsupported Media Type", 420: "Bad Extension",
  480: "Temporarily Unavailable", 481: "Call Does Not Exist", 482: "Loop Detected", 483: "Too Many Hops", 484: "Address Incomplete", 485: "Ambiguous",
  486: "Busy Here", 487: "Request Terminated", 488: "Not Acceptable Here", 491: "Request Pending", 500: "Server Internal Error", 501: "Not Implemented",
  502: "Bad Gateway", 503: "Service Unavailable", 504: "Server Time-out", 505: "Version Not Supported", 513: "Message Too Large", 600: "Busy Everywhere",
  603: "Decline", 604: "Does Not Exist Anywhere", 606: "Not Acceptable" };
const sipLabel = (c) => (c ? `${c} ${SIP_TEXT[c] || ""}`.trim() : null);
const copyBtn = (value, label) => h("button", { class: "btn xs", type: "button", "aria-label": label || "Copy", onclick: async () => {
  try { await navigator.clipboard.writeText(value); toast("Copied."); } catch { toast("Copying is not allowed in this browser. Select the text instead.", true); }
} }, "Copy");

/* A KPI tile: the kit's ktile (core.js). kpi(label, value, sub, tone, {hint, href, wide, caption, foot}) keeps the portal's call order. */
const kpi = (label, value, sub, tone, o = {}) => ktile(label, value, { ...o, sub: sub || null, tone: tone || "" });
const kstrip = (...tiles) => h("div", { class: "kgrid kstrip" }, tiles.flat().filter(Boolean));
function statGrid(pairs) {
  return h("div", { class: "ac-stats" }, pairs.map(([k, v]) => h("div", {}, h("small", {}, k), h("b", {}, v ?? NA()))));
}
function cardHead(title, right) { return h("div", { class: "card-head" }, h("h2", {}, title), h("div", { class: "spacer" }), right || null); }

/* cards() marks a table so a phone shows each row as a card: every cell carries its column name. */
function cards(el) {
  const t = el.querySelector("table");
  if (!t) return el;
  const heads = [...t.querySelectorAll("thead th")].map((th) => th.textContent);
  t.querySelectorAll("tbody tr").forEach((tr) => [...tr.children].forEach((td, i) => td.setAttribute("data-label", heads[i] || "")));
  el.classList.add("cards");
  return el;
}

function dirBadge(d) { return h("span", { class: "badge " + (d === "in" ? "info" : "") }, d === "in" ? "Inbound" : "Outbound"); }
function walletBadge(t, label) { return h("span", { class: "badge " + ({ credit: "ok", debit: "warn", adjustment: "info" }[t] || "") }, label); }

/* listView: an Any Call table card — search, chips with counts and filters in the toolbar; Refresh, Columns and
   Export on its right; "1–100 of N" and the Rows pager in the foot. Rows come from a portal endpoint page by page. */
function listView(root, o) {
  const from = o.dates ? h("input", { type: "date", value: o.datesEmpty ? "" : daysAgo(6), "aria-label": "From" }) : null;
  const to = o.dates ? h("input", { type: "date", value: o.datesEmpty ? "" : today(), "aria-label": "To" }) : null;
  const sizeKey = "acs-portal-rows-" + o.endpoint.replace(/[^a-z]/gi, "");
  let size = o.fixedSize ? (o.pageSize || 100) : pstore.get(sizeKey, o.pageSize || 100);
  // chips are checkboxes in the kit's Filters panel: o.params gets the ticked keys (none = all). An "All" chip
  // (key "") is not drawn: ticking nothing means all.
  const chipDefs = (o.chips || []).filter((c) => c.key !== "");
  let offset = 0, picked = [], last = null, q = "";
  const params = (extra) => {
    const p = new URLSearchParams(o.params ? o.params(picked) : {});
    if (q) p.set("q", q);
    if (from && from.value) p.set("from", from.value);
    if (to && to.value) p.set("to", to.value);
    for (const [k, v] of Object.entries(extra || {})) p.set(k, v);
    return p;
  };
  const host = h("div", { class: "ac-listview" });
  const tilesEl = o.tiles ? h("div", { class: "kgrid kstrip" }) : null;
  const draw = (res, err) => {
    const total = res ? (res.total ?? res.rows.length) : 0;
    const range = from && (from.value || to.value) ? `${from.value || "first call"} – ${to.value || "today"}` : (from ? "All dates" : "");
    host.replaceChildren(table(o.columns, err ? [] : (res ? res.rows : null), {
      card: true, columnsKey: "portal-" + o.endpoint.replace(/\W/g, "") + (o.colKey || ""), onRow: o.onRow, actions: o.actions,
      error: err || null, onRetry: load,
      emptyTitle: o.empty || "No records", emptyText: o.emptyHint || "",
      footNote: [range, typeof o.footNote === "function" ? (res ? o.footNote(res) : "") : o.footNote].filter(Boolean).join(" · ") || null,
      toolbar: {
        search: o.search ? { value: q, placeholder: o.search, onInput: (v) => { q = v.trim(); offset = 0; load(); } } : null,
        chips: chipDefs.map((c) => ({ label: c.label, group: c.group, on: picked.includes(c.key), count: c.count && res ? (c.count(res) ?? 0) : null,
          onClick: () => { picked = picked.includes(c.key) ? picked.filter((k) => k !== c.key) : [...picked, c.key]; offset = 0; load(); } })),
        onChips: chipDefs.length ? (idx) => { picked = idx.map((i) => chipDefs[i].key); offset = 0; load(); } : null,
        filterLabel: o.chipsLabel || null,
        filters: from ? [from, to] : null, // the kit's Filters panel takes the two date inputs as its Date range
        onRefresh: () => load(),
        onExport: o.csv ? () => { location.href = `/api/portal/${o.endpoint}?${params({ format: "csv" })}`; } : null,
      },
      pager: { offset, size, total, onPage: (n) => { offset = n; load(); }, onSize: o.fixedSize ? null : (n) => { size = n; pstore.set(sizeKey, n); offset = 0; load(); }, sizes: [25, 50, 100, 200] },
    }));
    // the search box is redrawn with the table; keep the caret where the customer is typing
    const inp = host.querySelector(".tsearch input");
    if (inp && document.activeElement?.dataset?.lv === o.endpoint) { inp.focus(); inp.setSelectionRange(inp.value.length, inp.value.length); }
    if (inp) inp.dataset.lv = o.endpoint;
  };
  const load = async () => {
    let res;
    try { res = await PGET(`${o.endpoint}?${params({ limit: size, offset })}`); }
    catch (e) { draw(null, e); return; }
    last = res;
    if (tilesEl) tilesEl.replaceChildren(...[o.tiles(res)].flat());
    draw(res);
  };
  if (from) { from.onchange = () => { offset = 0; load(); }; to.onchange = from.onchange; }
  draw(null);
  root.replaceChildren(...[tilesEl, host].filter(Boolean));
  return { load, reload: () => { offset = 0; return load(); }, last: () => last };
}

// ------------------------------------------------------------------ Overview: dashboard

async function dashboardPage(root, ctx) {
  const [d, calls, wal, sips] = await Promise.all([PGET("dashboard"), PGET(`cdr?limit=6&from=${daysAgo(89)}&to=${today()}`), PGET("wallet?limit=6"), PGET("sip-accounts")]);
  ctx.title(d.customer_name || "Account");
  ctx.badge(h("span", { class: "badge " + (d.status === "active" ? "ok" : "err") }, d.status === "active" ? "Active" : "Disabled"));
  ctx.sub("Your balance, plan and endpoints. Figures come from the switch and the billing tables — a tile reading “Not available” means the value could not be supplied, and is never replaced with a zero.");
  const bal = Number(d.balance), limit = Number(d.credit_limit || 0), cur = d.currency || "USD";
  const alerts = [];
  if (d.status !== "active") alerts.push(["err", "Account disabled", "Calls are rejected while the account is disabled. Contact your administrator to re-enable it."]);
  if (limit > 0 && bal <= -limit) alerts.push(["err", "Credit limit reached", `Balance ${num(bal)} ${cur} has reached the ${num(limit)} ${cur} limit. New calls will be refused until a payment is applied.`, "#/billing", "Add balance"]);
  else if (bal < 0 && !limit) alerts.push(["warn", "Negative balance", `Your balance is ${num(bal)} ${cur}. Top up to avoid interruption.`, "#/billing", "Add balance"]);
  else if (bal <= 0 && !limit) alerts.push(["warn", "No funds available", "New calls are refused until you add balance.", "#/billing", "Add balance"]);
  if (!d.plan_name) alerts.push(["warn", "No plan assigned", "Without a plan your calls cannot be rated. Your administrator assigns this."]);
  if (!d.sip_accounts.total) alerts.push(["info", "No SIP users yet", "You have no endpoints configured, so no traffic can reach the switch.", "#/sip-users", "Create SIP account"]);
  const t = d.today, m = d.month, a = d.all_time;
  const block = (w, extra) => statGrid([
    ["Calls", fmtInt(w.calls)], ["Answered", fmtInt(w.answered)], ["Failed", fmtInt(w.failed)], ...(extra || []),
    ["ASR", pct(w.asr)], ["ACD", secs(w.acd)], ["Charge", money2(w.charge)],
    ["Inbound calls", fmtInt(w.inbound_calls)], ["Inbound spend", money2(w.inbound_spend)], ["AI calls", fmtInt(w.ai_calls)], ["AI spend", money2(w.ai_spend)]]);
  const result = (r) => h("span", { class: "badge " + (r.disposition === "ANSWERED" || r.disposition === "ON-NET" ? "ok" : "warn") }, dispLabel[r.disposition] || r.disposition);
  root.replaceChildren(h("div", { class: "grid" },
    alerts.length ? h("div", { class: "ac-alerts", role: "status" }, alerts.map(([tone, b, txt, href, cta]) => h("div", { class: "ac-alert " + tone },
      h("div", {}, h("b", {}, b), h("div", { class: "ac-alert-t" }, txt)), href ? h("a", { class: "btn small primary", href }, cta) : null))) : null,
    kstrip(
      kpi("Balance", usd(d.balance), null, bal < 0 ? "crit" : ""),
      kpi("Calls today", fmtInt(t.calls), `${fmtInt(t.answered)} answered · ${fmtInt(t.failed)} failed`),
      kpi("Active SIP users", fmtInt(d.sip_accounts.active), `of ${fmtInt(d.sip_accounts.total)}`),
      kpi("Current plan", d.plan_name || null, null, "", { hint: "Assigned by your administrator." })),
    h("div", { class: "card" }, cardHead("Today", h("small", { class: "faint" }, "Since 00:00 switch time")), block(t, [["Blocked", fmtInt(t.blocked)]])),
    h("div", { class: "card" }, cardHead(`This month · ${m.label}`), block(m, [["Minutes", m.minutes]])),
    h("div", { class: "card" }, cardHead("All time"), block(a, [["Billable", `${a.minutes} min`]])),
    h("p", { class: "ac-note" }, h("b", {}, "ASR"), " is answered ÷ calls of the figures above — your own calls only, never the switch's. ", h("b", {}, "ACD"),
      " averages billable seconds over answered calls. Either reads “Not available” when there is nothing to average or no call to rate; that is not a zero."),
    h("div", { class: "cols-2" },
      h("div", { class: "card" }, cardHead("Recent calls", (isOff({ path: "cdr" }) ? null : h("a", { href: "#/cdr" }, "All calls"))),
        cards(table([
          { label: "Started", render: (r) => ts(r.started_at) },
          { label: "Destination", cls: "mono", render: (r) => r.destination },
          { label: "Duration", num: true, cls: "mono", render: (r) => mmss(r.duration) },
          { label: "Result", render: result },
        ], calls.rows, { emptyTitle: "No calls yet", emptyText: "Calls appear here as soon as your endpoints start sending traffic." }))),
      h("div", { class: "card" }, cardHead("Recent wallet activity", (isOff({ path: "transactions" }) ? null : h("a", { href: "#/transactions" }, "All movements"))),
        cards(table([
          { label: "When", render: (r) => ts(r.occurred_at) },
          { label: "Type", render: (r) => walletBadge(r.type, r.label) },
          { label: "Amount", num: true, render: (r) => h("span", { class: "mono " + (Number(r.amount) < 0 ? "bad" : "good") }, usd(r.amount)) },
          { label: "Balance after", num: true, cls: "mono muted", render: (r) => num(r.balance_after) },
        ], wal.rows.slice(0, 6), { emptyTitle: "No wallet movements yet", emptyText: "Top-ups and adjustments appear here. Call charges are on CDR." })))),
    h("div", { class: "card" }, cardHead("SIP registration", (isOff({ path: "sip-users" }) ? null : h("a", { href: "#/sip-users" }, "My SIP users"))),
      cards(table([
        { label: "SIP username", cls: "mono", render: (r) => r.username },
        { label: "Status", render: (r) => h("span", { class: "badge " + (r.status === "active" ? "ok" : "nodot") }, r.status === "active" ? "Enabled" : "Disabled") },
        { label: "IP mode", cls: "muted", render: (r) => (r.auth_type === "ip" ? "IP" : "AUTH") },
        { label: "Address", cls: "mono muted", render: (r) => r.ip_allow || "—" },
        { label: "Registration", render: (r) => (r.auth_type === "ip" ? h("span", { class: "badge info" }, "Does not register") : NA("The switch does not report registration to the portal yet.")) },
      ], sips.slice(0, 6), { emptyTitle: "No SIP users yet", emptyText: "Create a SIP account to connect a phone or PBX." })))));
}

// ------------------------------------------------------------------ Client: SIP users, live calls

async function sipUsersPage(root, ctx) {
  const [rows, pol] = await Promise.all([PGET("sip-accounts"), PGET("sip-policy").catch(() => ({ self_service: false }))]);
  const self = !!pol.self_service;
  const full = pol.limit > 0 && rows.length >= pol.limit;
  const reload = () => sipUsersPage(root, ctx);
  const unlimited = (n) => (Number(n) > 0 ? fmtInt(n) : "Unlimited");
  const server = rows[0]?.server || location.hostname;
  ctx.badge(h("span", { class: "badge info" }, self ? "Self-service" : "Managed by your provider"));
  ctx.sub(`Your SIP endpoints. Plan and capacity are inherited from your account — 0 means unlimited at every scope — and cannot be changed here. Point your device at ${server}:5060 over UDP.`);
  const create = self ? h("button", { class: "btn primary", type: "button", disabled: full || null,
    title: full ? `Your account may have at most ${pol.limit} SIP accounts.` : null, onclick: () => edit(null) }, "+ Create SIP account") : null;
  ctx.actions(create);

  const save = async (r, close, f) => {
    const v = f.read();
    const body = { auth_type: v.auth_type, ip_allow: v.auth_type === "ip" ? v.ip_allow : undefined, callerid: v.callerid, status: v.enabled ? "active" : "disabled" };
    if (v.secret) body.secret = v.secret;
    if (!r) body.username = v.username;
    const res = await run(() => (r ? papi("PUT", `sip-accounts/${encodeURIComponent(r.username)}`, body) : papi("POST", "sip-accounts", body)));
    close();
    toast(r ? "SIP account updated." : "SIP account created.");
    if (!r && res.secret) showOnce("SIP password", `Enter this password on the device that uses ${res.username}. You can see it again under View details.`, res.secret);
    reload();
  };
  const edit = (r) => {
    const f = form([
      { type: "heading", label: "Identity" },
      { name: "username", label: "SIP username", required: !r, readonly: !!r, placeholder: "office-1",
        help: r ? "The username cannot be changed — it is the endpoint name your device registers." : "Becomes the endpoint name. Must be unique across the switch." },
      { type: "heading", label: "Authentication" },
      { name: "auth_type", label: "IP mode", type: "select", options: [["password", "Dynamic (registers)"], ["ip", "Dedicated IP"]],
        help: "Dynamic: the endpoint registers and the switch learns its address. Dedicated IP: calls are accepted from one fixed address, and the endpoint does not register." },
      { name: "ip_allow", label: "Dedicated IP address", placeholder: "203.0.113.25", help: "Calls are accepted only from this address. There is no port field — the endpoint is matched on address alone." },
      { name: "secret", label: r ? "Password (blank keeps the current one)" : "Password (blank makes one for you)", type: "password", keepSecret: !!r,
        help: "Used for SIP digest authentication. At least 8 characters." },
      { type: "heading", label: "Calling" },
      { name: "callerid", label: "Caller ID number", placeholder: "15551234567", help: "Presented on outbound calls, and used as the caller ID name too. Your operator may override it." },
      { name: "enabled", label: "Account enabled", type: "bool", help: "Off: the device can no longer register or place calls. Nothing is deleted." },
    ], r ? { ...r, secret: "", enabled: r.status === "active" } : { auth_type: "password", enabled: true });
    const sync = () => {
      const ip = f.inputs.auth_type.value === "ip";
      f.inputs.ip_allow.closest("label").hidden = !ip;
      f.inputs.secret.closest("label").hidden = ip;
    };
    f.inputs.auth_type.addEventListener("change", sync);
    sync();
    let close = () => {};
    close = drawer(r ? "Edit SIP account" : "Create SIP account", h("div", {}, f.el,
      h("p", { class: "muted small" }, "Changes are applied to the switch and the endpoint configuration is reloaded.")),
    [h("button", { class: "btn primary", type: "button", onclick: busy(() => save(r, close, f).catch(() => {})) }, r ? "Save changes" : "Create account")],
    { sub: "This account belongs to your organisation. Its plan is inherited from your account and is what your calls are billed against." });
  };
  const setStatus = async (r, on) => {
    try { await run(() => papi("PUT", `sip-accounts/${encodeURIComponent(r.username)}`, { status: on ? "active" : "disabled" })); } catch { return; }
    toast(on ? "SIP account enabled." : "SIP account disabled."); reload();
  };
  const remove = async (r) => {
    if (!(await confirmBox("Delete this SIP account?", `${r.username} is removed. Any device using it will stop working.`, "Delete account", true,
      { impact: ["The endpoint is removed from the switch configuration", "Devices using these credentials stop being able to place calls", "Your call history is not deleted"] }))) return;
    try { await run(() => papi("DELETE", `sip-accounts/${encodeURIComponent(r.username)}`)); } catch { return; }
    toast("SIP account deleted."); reload();
  };
  const resetSip = async (r) => {
    if (!(await confirmBox("Reset SIP password", `A new password is made for ${r.username}. Devices using the old one stop working until you enter the new one.`, "Reset password"))) return;
    let res;
    try { res = await run(() => papi("POST", `sip-accounts/${encodeURIComponent(r.username)}/reset`)); } catch { return; }
    document.querySelectorAll(".scrim").forEach((el) => el.remove());
    showOnce("New SIP password", `Enter this password on every device that uses ${r.username}. It is shown here until you close this panel.`, res.secret);
    reload();
  };
  const detail = (r) => {
    const ip = r.auth_type === "ip";
    const secret = h("input", { type: "password", value: r.secret || "", readonly: true, class: "secret", "aria-label": "SIP password" });
    const row = (k, v) => [h("dt", {}, k), h("dd", {}, v ?? dash())];
    drawer(`SIP account ${r.username}`, h("div", {},
      h("dl", { class: "facts" },
        row("Username", h("span", { class: "mono" }, r.username, " ", copyBtn(r.username, "Copy username"))),
        row("SIP server", h("span", { class: "mono" }, r.server, " ", copyBtn(r.server, "Copy server"))),
        row("Port", h("span", { class: "mono" }, `${r.port} · UDP`)),
        ip ? null : row("Password", r.secret_hidden ? "Hidden for your role" : h("div", { class: "with-btn" }, secret,
          h("button", { class: "btn small", type: "button", onclick: (e) => { secret.type = secret.type === "password" ? "text" : "password"; e.currentTarget.textContent = secret.type === "password" ? "Show" : "Hide"; } }, "Show"),
          copyBtn(r.secret || "", "Copy password"))),
        row("Mode", ip ? "Dedicated IP" : "Dynamic"),
        row("Accepted from", ip ? h("span", { class: "mono" }, r.ip_allow || "not set") : h("span", { class: "faint" }, "learned at registration")),
        row("Registration", ip ? h("span", { class: "badge info" }, "Does not register") : NA("The switch does not report registration to the portal yet.")),
        ip && r.tech_prefix ? row("Dial first", h("span", { class: "mono" }, r.tech_prefix)) : null,
        r.alias ? row("Short number", h("span", { class: "mono" }, r.alias)) : null,
        row("Caller ID", r.callerid ? h("span", { class: "mono" }, noPlus(r.callerid)) : null),
        row("Plan · concurrent", `${pol.plan || "No plan"} · ${unlimited(r.max_channels || pol.max_channels)}`),
        row("Status", h("span", { class: "badge " + (r.status === "active" ? "ok" : "nodot") }, r.status === "active" ? "Enabled" : "Disabled"))),
      h("p", { class: "muted small" }, "Keep the password private: anyone with it can call on your balance.")),
    [], { sub: "The settings your device needs, including the password." }); // read-only: the × and the kit's own footer close it
  };
  // filter chips: several at once; chips of one group match any, groups narrow together; none ticked = all
  const SIP_CHIPS = [["on", "Enabled", "Status", (r) => r.status === "active"], ["off", "Disabled", "Status", (r) => r.status !== "active"], ["ip", "Dedicated IP", "Mode", (r) => r.auth_type === "ip"]];
  let picked = new Set();
  const passes = (r) => ["Status", "Mode"].every((g) => { const on = SIP_CHIPS.filter((c) => c[2] === g && picked.has(c[0])); return !on.length || on.some((c) => c[3](r)); });
  const body = h("div");
  const paint = () => {
    body.replaceChildren(table([
      { key: "username", label: "SIP username", render: (r) => r.username },
      { key: "status", label: "Status", render: (r) => h("span", { class: "badge " + (r.status === "active" ? "ok" : "nodot") }, r.status === "active" ? "Enabled" : "Disabled") },
      { key: "mode", label: "IP mode", render: (r) => (r.auth_type === "ip" ? h("span", { class: "badge info" }, "Dedicated IP") : h("span", { class: "badge nodot" }, "Dynamic")) },
      { key: "address", label: "Address", render: (r) => (r.auth_type === "ip" ? (r.ip_allow ? mono(r.ip_allow) : h("span", { class: "badge err" }, "not set")) : h("span", { class: "faint" }, "learned at registration")) },
      { key: "reg", label: "Registration", render: (r) => (r.auth_type === "ip" ? h("span", { class: "badge info" }, "Does not register") : NA("The switch does not report registration to the portal yet.")) },
      { key: "cid", label: "Caller ID", cls: "mono", render: (r) => noPlus(r.callerid) || "—" },
      { key: "cname", label: "Caller name", render: (r) => noPlus(r.callerid) || dash() },
      { key: "conc", label: "Concurrent", num: true, render: (r) => unlimited(r.max_channels || pol.max_channels) },
      { key: "cps", label: "CPS", num: true, render: () => unlimited(pol.cps) },
    ], rows.filter(passes), {
      card: true, columnsKey: "portal-sip", onRow: detail,
      actions: (r) => [
        { label: "View details", icon: "l-external", run: () => detail(r) },
        self ? { label: "Edit", icon: "l-edit", run: () => edit(r) } : null,
      ],
      rowMenu: (r) => [
        self ? { label: r.status === "active" ? "Disable" : "Enable", onSelect: () => setStatus(r, r.status !== "active") } : null,
        r.auth_type === "password" ? { label: "Reset password…", onSelect: () => resetSip(r) } : null,
        self ? { label: "Delete", icon: "l-trash", destructive: true, onSelect: () => remove(r) } : null,
      ],
      toolbar: {
        chips: SIP_CHIPS.map(([k, l, g, test]) => ({ label: l, group: g, count: rows.filter(test).length, on: picked.has(k), onClick: () => { picked.has(k) ? picked.delete(k) : picked.add(k); paint(); } })),
        onChips: (idx) => { picked = new Set(idx.map((i) => SIP_CHIPS[i][0])); paint(); }, chipsAll: rows.length,
        onRefresh: reload,
      },
      footNote: pol.limit > 0 ? `${fmtInt(rows.length)} of ${fmtInt(pol.limit)} allowed` : null,
      emptyTitle: rows.length ? "No SIP account matches" : "No SIP accounts",
      emptyText: rows.length ? "Pick another filter." : (self ? "Create one to start placing calls. The plan and capacity come from your account." : "Your provider creates the SIP accounts your devices sign in with."),
    }));
  };
  paint();
  root.replaceChildren(h("div", { class: "grid" }, body,
    h("p", { class: "ac-note" }, "Open View details to see an account's password and the settings your device needs. Capacity and plan are set by your operator.")));
}

async function liveCallsPage(root, ctx) {
  const kpis = h("div", { class: "kgrid kstrip" }), body = h("div");
  ctx.badge(h("span", { class: "badge ok" }, "Polling 5s"));
  ctx.sub("Calls in progress on your endpoints, refreshed every five seconds.");
  const refresh = h("button", { class: "btn small", type: "button" }, "Refresh");
  const load = async () => {
    let d;
    try { d = await PGET("live"); } catch (e) {
      body.replaceChildren(h("div", { class: "empty failed", role: "alert" }, h("b", {}, "Could not check"),
        h("div", { class: "empty-text" }, `${e.message} This is not a report that you have no calls in progress.`)));
      return;
    }
    kpis.replaceChildren(kpi("Calls in progress", fmtInt(d.count), `as of ${hms(new Date())}`),
      kpi("Your endpoints", fmtInt(d.endpoints), "SIP accounts"));
    body.replaceChildren(cards(table([
      { label: "Call ID", cls: "mono muted", render: (r) => r.id },
      { label: "Caller ID", cls: "mono", render: (r) => r.caller_id || "—" },
      { label: "Destination", cls: "mono", render: (r) => r.destination },
      { label: "SIP user or IVR", render: (r) => r.sip_account || "—" },
      { label: "Status", render: (r) => h("span", { class: "badge ok" }, r.status || "Up") },
      { label: "Duration", num: true, cls: "mono", render: (r) => mmss(r.seconds) },
    ], d.rows, { emptyTitle: "No calls in progress", emptyText: "Nothing is active on your endpoints right now." })));
  };
  refresh.onclick = async () => {
    refresh.disabled = true; refresh.textContent = "Refreshing…";
    try { await load(); } finally { refresh.disabled = false; refresh.textContent = "Refresh"; }
  };
  root.replaceChildren(h("div", { class: "grid" }, kpis, h("div", { class: "card" }, cardHead("Calls in progress", refresh), body)));
  await load();
  ctx.timer(() => load().catch(() => {}), 5000);
}

// ------------------------------------------------------------------ Billing: balance, wallet, payment info

/* psec: a sheet section label (micro uppercase + rule), as the kit's form headings draw it. */
const psec = (label) => h("div", { class: "fsec" }, h("span", {}, label), h("i"));
function addBalanceDialog(methods, done) {
  const online = methods.filter((m) => m.provider !== "manual");
  if (!online.length) { toast("Online top-up is not set up yet. See Payment Info for other ways to pay.", true); location.hash = "#/balance"; return; }
  let chosen = online[0];
  const amount = h("input", { type: "text", inputmode: "decimal", placeholder: "25.00", "aria-label": `Amount in ${CUR()}` });
  const info = h("small", {});
  const picks = h("div", { class: "methods", role: "radiogroup", "aria-label": "How to pay" });
  let close = () => {};
  const go = h("button", { class: "btn primary", onclick: busy(async () => {
    const r = await run(() => papi("POST", "pay", { method_id: chosen.id, amount: amount.value.trim() }));
    if (r.redirect) { location.href = r.redirect; return; }
    toast(r.message || "Thank you."); close(); done?.();
  }) });
  const paint = () => {
    const fee = Number(chosen.fee_percent || 0), a = Number(amount.value || 0);
    info.textContent = `From ${usd(chosen.min_amount)} to ${usd(chosen.max_amount)}.` + (fee ? ` A ${fee}% fee is added${a ? `: you pay ${usd(a * (1 + fee / 100))}` : ""}.` : "");
    for (const b of picks.children) b.setAttribute("aria-checked", b.dataset.id === String(chosen.id));
    go.textContent = `Pay with ${chosen.name}`;
  };
  online.forEach((m) => picks.append(h("button", { type: "button", role: "radio", class: "method", "data-id": m.id, onclick: () => { chosen = m; paint(); } },
    h("b", {}, m.name), h("span", {}, { stripe: "Card, paid now", paypal: "PayPal, paid now" }[m.provider] || "Paid now"))));
  const presets = h("div", { class: "facets" }, [10, 25, 50, 100].map((v) => h("button", { type: "button", onclick: () => { amount.value = v.toFixed(2); paint(); } }, usd(v, 0))));
  amount.addEventListener("input", paint);
  paint();
  close = drawer("Add balance", h("div", { class: "form" },
    psec("Payment method"), h("div", { class: "field" }, picks, h("small", { class: "muted" }, "Card and PayPal payments are confirmed in a few seconds.")),
    psec("Amount"), h("label", { class: "field" }, h("span", {}, `Amount in ${CUR()}`), amount, info), presets,
    h("p", { class: "muted small" }, "Your balance is credited once the payment provider confirms — never before.")), [go],
    { sub: "Top up your wallet now. The amount is added as soon as the payment is confirmed." });
}

const payState = { pending: "Confirming", paid: "Credited", cancelled: "Cancelled", failed: "Failed" };
const CREDIT_KINDS = new Set(["adjust", "refund", "voucher", "bonus", "starting", "refill"]);
async function balancePage(root, ctx) {
  const [b, methods, pays, wal] = await Promise.all([PGET("balance"), PGET("methods"), PGET("payments"), PGET("wallet?limit=1000")]);
  const reload = () => portalShell();
  const online = methods.some((m) => m.provider !== "manual");
  const brand = P.me.seller || "Any Call";
  ctx.sub(`Top up your ${brand} wallet by card or another way your provider offers. Your balance is credited once the payment is confirmed — never before.`);
  ctx.actions(online ? h("button", { class: "btn primary", onclick: () => addBalanceDialog(methods, reload) }, "+ Add balance") : null);
  const since = Date.now() - 30 * 864e5;
  const recent = pays.filter((p) => p.status === "paid" && new Date(p.created_at).getTime() >= since);
  const pending = pays.filter((p) => p.status === "pending");
  const sum = (list) => list.reduce((s, p) => s + Number(p.amount), 0);
  const neg = Number(b.balance) < 0;
  const code = h("input", { type: "text", placeholder: "ABCD-EFGH-JKLM", "aria-label": "Voucher code" });
  const cancelPay = async (p) => {
    if (!(await confirmBox("Cancel this payment report?", `You told us you sent ${usd(p.amount)} (${p.reference || "no reference"}). Cancel it if you did not send it after all.`, "Cancel report", true))) return;
    try { await run(() => papi("POST", `payments/${p.id}/cancel`), "Payment report cancelled."); } catch { return; }
    reload();
  };
  const credits = wal.rows.filter((r) => CREDIT_KINDS.has(r.kind) && Number(r.amount) > 0);
  const numberCharges = wal.rows.filter((r) => r.kind === "number");
  const before = (r) => (r.balance_before == null ? dash() : num(r.balance_before));
  const after = (r) => (r.balance_after == null ? dash() : num(r.balance_after));
  root.replaceChildren(h("div", { class: "grid" },
    online ? null : h("div", { class: "ac-alert info" }, h("div", {}, h("b", {}, "Online top-up is not enabled on this server yet."), " You can still pay by bank transfer or crypto and tell us about it on Payment Info."),
      h("a", { class: "btn small", href: "#/balance" }, "Payment Info")),
    kstrip(
      kpi("Current balance", usd(b.balance), null, neg ? "crit" : "", { wide: true,
        caption: neg ? "You are in debit. Calls may be refused until this is cleared." : "Confirmed payments only — a top-up appears here once the provider confirms it.",
        foot: online ? h("div", { class: "k-act" }, h("button", { class: "btn small primary", type: "button", onclick: () => addBalanceDialog(methods, reload) }, "+ Add balance")) : null }),
      kpi("Topped up · 30 days", usd(sum(recent)), recent.length ? `${plural(recent.length, "payment")} · last ${ts(recent[0].created_at).slice(0, 10)}` : "no top-ups in the last 30 days"),
      kpi("Confirming", fmtInt(pending.length), pending.length ? `${usd(sum(pending))} waiting` : "nothing pending")),
    h("div", { class: "cols-2" },
      h("div", { class: "card card-body" },
        h("h3", { class: "form-heading" }, "Add balance"),
        h("p", { class: "muted" }, online
          ? "Pay online and the money is on your balance as soon as the payment is confirmed."
          : "Online payment is not set up on this server. Pay by bank transfer or crypto — see Payment Info."),
        h("div", { class: "toolbar" }, online ? h("button", { class: "btn primary", onclick: () => addBalanceDialog(methods, reload) }, "+ Add balance") : null,
          h("a", { class: "btn", href: "#/balance" }, "Other ways to pay"))),
      h("div", { class: "card card-body" }, h("h3", { class: "form-heading" }, "Voucher or promo code"),
        h("p", { class: "muted" }, "Enter a voucher or promo code to add its value or bonus to your balance."),
        h("div", { class: "with-btn" }, code, h("button", { class: "btn", onclick: busy(async () => {
          const c = code.value.trim();
          if (!c) return;
          // promo codes first (system module); an unknown promo code falls through to vouchers
          if (typeof portalPromoBox === "function") {
            try {
              const r = await papi("POST", "promo", { code: c });
              toast(r.message || "Promo code applied."); code.value = ""; reload(); return;
            } catch (e) {
              if (!(e instanceof ApiError) || e.message !== "That promo code is not valid.") { toast(e.message, "error"); return; }
            }
          }
          const r = await run(() => papi("POST", "voucher", { code: c }));
          toast(`Voucher worth ${usd(r.amount)} added. Balance now ${usd(r.balance)}.`); code.value = ""; reload();
        }) }, "Apply")))),
    h("div", { class: "card" }, cardHead("Payments", h("div", { class: "toolbar" }, h("small", { class: "faint" }, "Credited only on confirmation from the provider."),
      h("button", { class: "btn small", type: "button", onclick: reload }, "Refresh"))),
      cards(table([
        { label: "Date", cls: "mono", render: (r) => ts(r.created_at) },
        { label: "Method", render: (r) => h("span", { class: "badge nodot" }, r.method) },
        { label: "Source", cls: "muted", render: (r) => r.source || "—" },
        { label: "Amount", num: true, cls: "mono", render: (r) => usd(r.amount) },
        { label: "Before", num: true, cls: "mono muted", render: before },
        { label: "After", num: true, cls: "mono", render: after },
        { label: "Status", render: (r) => statusBadge(r.status, payState[r.status]) },
        { label: "Reference", cls: "mono muted", render: (r) => r.reference || "—" },
        { label: "", render: (r) => (r.cancellable ? h("button", { class: "btn small", type: "button", onclick: () => cancelPay(r) }, "Cancel") : null) },
      ], pays, { emptyTitle: "No payments yet", emptyText: "Your top-ups appear here with their state." }))),
    h("div", { class: "card" }, cardHead("Account credits", h("small", { class: "faint" }, "Vouchers, bonuses, refunds and adjustments in your favour.")),
      cards(table([
        { label: "Date", cls: "mono", render: (r) => ts(r.occurred_at) },
        { label: "Credit", render: (r) => [h("b", {}, r.label), r.description ? h("small", { class: "faint block" }, noPlus(r.description)) : null] },
        { label: "Amount", num: true, cls: "mono good", render: (r) => `+${usd(r.amount)}` },
        { label: "Before", num: true, cls: "mono muted", render: before },
        { label: "After", num: true, cls: "mono", render: after },
      ], credits, { emptyTitle: "No account credits", emptyText: "Credits your provider adds to your balance are listed here." }))),
    h("div", { class: "card" }, cardHead("Number charges", h("a", { href: "#/numbers" }, "My numbers")),
      cards(table([
        { label: "Month", cls: "mono", render: (r) => (/from (\d{4}-\d{2})/.exec(r.description || "") || [])[1] || ts(r.occurred_at).slice(0, 7) },
        { label: "Number", cls: "mono", render: (r) => (/Number \+?(\d+)/.exec(r.description || "") || [])[1] || "—" },
        { label: "Amount", num: true, cls: "mono", render: (r) => usd(Math.abs(Number(r.amount))) },
        { label: "Before", num: true, cls: "mono muted", render: before },
        { label: "After", num: true, cls: "mono", render: after },
        { label: "Status", render: (r) => (Number(r.amount) < 0 ? h("span", { class: "badge ok" }, "Charged") : h("span", { class: "badge nodot" }, "No charge")) },
        { label: "Date", cls: "mono muted", render: (r) => ts(r.occurred_at) },
      ], numberCharges, { emptyTitle: "No number charges", emptyText: "Monthly fees for the numbers on your account are listed here." })))));
}

async function walletPage(root, ctx) {
  const d = await PGET("wallet?limit=2000");
  ctx.sub("Money into and out of your account: top-ups, operator adjustments, and charges that were not calls. Call charges are itemised on CDR, with the destination, duration and rate behind each one.");
  const WALLET_TYPES = [["credit", "Top-ups"], ["debit", "Charges"], ["adjustment", "Adjustments"]];
  let types = new Set(), q = "", offset = 0, size = pstore.get("acs-portal-rows-wallet", 100); // ticked types; none = all
  const body = h("div");
  const show = async (r) => {
    if (!r.invoice_no) return;
    let inv;
    try { inv = await run(() => PGET(`invoice/${r.id}`)); } catch { return; }
    drawer(inv.invoice_no || "Entry", invoiceView(inv), [h("button", { class: "btn primary", onclick: () => printInvoice(inv) }, "Print or save as PDF")]);
  };
  const typeBadge = (r) => h("span", { class: "badge nodot " + ({ credit: "ok", debit: "err", adjustment: "info" }[r.type] || "") }, r.label);
  const paint = () => {
    const rows = d.rows.filter((r) => (!types.size || types.has(r.type)) && (!q || `${r.description} ${r.label} ${r.invoice_no}`.toLowerCase().includes(q)));
    if (offset >= rows.length) offset = 0;
    body.replaceChildren(table([
      { key: "when", label: "When", render: (r) => ts(r.occurred_at) },
      { key: "type", label: "Type", render: typeBadge },
      { key: "amount", label: "Amount", num: true, render: (r) => h("span", { class: "mono " + (Number(r.amount) < 0 ? "bad" : "good") }, num(r.amount, 6)) }, // the currency is its own column, as on Any Call
      { key: "before", label: "Before", num: true, cls: "mono muted", render: (r) => num(r.balance_before, 6) },
      { key: "after", label: "After", num: true, cls: "mono", render: (r) => num(r.balance_after, 6) },
      { key: "cur", label: "Cur", cls: "mono", render: (r) => r.currency },
      { key: "desc", label: "Description", cls: "muted wrap", render: (r) => [noPlus(r.description) || "—", r.invoice_no ? h("small", { class: "mono faint" }, " · " + r.invoice_no) : null] },
    ], rows.slice(offset, offset + size), {
      card: true, columnsKey: "portal-wallet", onRow: (r) => (r.invoice_no ? show(r) : null),
      toolbar: {
        search: { value: q, placeholder: "Search description", onInput: (v) => { q = v.trim().toLowerCase(); offset = 0; paint(); } },
        filterLabel: "Type", chipsAll: d.rows.length,
        chips: WALLET_TYPES.map(([k, l]) => ({ label: l, count: d.rows.filter((r) => r.type === k).length, on: types.has(k), onClick: () => { types.has(k) ? types.delete(k) : types.add(k); offset = 0; paint(); } })),
        onChips: (idx) => { types = new Set(idx.map((i) => WALLET_TYPES[i][0])); offset = 0; paint(); },
        onRefresh: () => walletPage(root, ctx),
        onExport: () => downloadText("wallet.csv", toCSV(["occurred_at", "label", "amount", "balance_before", "balance_after", "currency", "description", "invoice_no"], rows)),
      },
      pager: { offset, size, total: rows.length, onPage: (n) => { offset = n; paint(); }, onSize: (n) => { size = n; pstore.set("acs-portal-rows-wallet", n); offset = 0; paint(); } },
      footNote: "Your current balance is on the Balance screen, not derived from this list. Where one row closes at a higher figure than the next row opens at, the difference is call spend — every call is itemised on CDR.",
      emptyTitle: "No wallet movements yet", emptyText: "Top-ups and adjustments appear here. Call charges are on CDR.",
    }));
    const inp = body.querySelector(".tsearch input");
    if (inp) { inp.setAttribute("aria-label", "Search description"); if (q) { inp.focus(); inp.setSelectionRange(inp.value.length, inp.value.length); } }
  };
  root.replaceChildren(h("div", { class: "grid" },
    kstrip(
      kpi("Money in", usd(d.money_in), null, "ok"),
      kpi("Money out", usd(d.money_out), null, "crit"),
      kpi("Movements", fmtInt(d.rows.length), "most recent first"),
      kpi("Adjustments", fmtInt(d.adjustments), "made by an operator")),
    body));
  paint();
}

const reportState = { pending: ["Waiting", "We have not seen this payment arrive yet."], paid: ["Received", "It arrived and was added to your balance."],
  cancelled: ["Cancelled", "This report was withdrawn; nothing was added."], failed: ["Not received", "We could not match this payment. Open a ticket if you sent it."] };
async function paymentInfoPage(root, ctx) {
  const [b, methods, pays] = await Promise.all([PGET("balance"), PGET("methods"), PGET("payments")]);
  const manual = methods.filter((m) => m.provider === "manual");
  const cur = b.currency || "USD";
  const waiting = pays.filter((p) => p.status === "pending");
  const avail = Number(b.available);
  const postpaid = b.billing === "postpaid" && Number(b.credit_limit) > 0;
  ctx.sub("What this account holds, and the payments you have told us about.");
  const tell = () => {
    const f = form([
      { type: "heading", label: "Payment" },
      { name: "amount", label: "Amount you sent", type: "money", required: true, placeholder: "100.00", help: `In ${cur} — your account currency. We do not convert.` },
      { name: "method", label: "How you sent it", type: "select", options: manual.map((m) => [m.id, m.name]), help: "The way you paid, as listed on this page." },
      { type: "heading", label: "Matching" },
      { name: "reference", label: "Your payment reference", required: true, help: "This is how we match your payment when it arrives." },
      { name: "note", label: "Anything we should know", type: "textarea", help: "Optional. For example the sender's name if it differs from yours." },
    ], { method: manual[0]?.id });
    // a crypto method asks for the transaction id instead of a bank reference
    const refField = f.inputs.reference.closest(".field");
    const refLabel = refField && refField.querySelector("span");
    const refHelp = refField && refField.querySelector("small, .help");
    const paintRef = () => {
      const m = manual.find((x) => String(x.id) === String(f.inputs.method.value)) || manual[0];
      const crypto = m && m.kind === "crypto";
      if (refLabel && refLabel.firstChild) refLabel.firstChild.nodeValue = crypto ? "Transaction ID (TXID)" : "Your payment reference";
      if (refHelp) refHelp.textContent = crypto ? `The transaction hash from your wallet or exchange, after you sent ${m.coin} on ${m.network}.` : "This is how we match your payment when it arrives.";
      f.inputs.reference.placeholder = crypto ? "e.g. 3f1c9a…" : "";
    };
    f.inputs.method.addEventListener("change", paintRef); paintRef();
    let close = () => {};
    close = drawer("Record a payment", f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      let v;
      try { v = f.read(); } catch { return; }
      const m = manual.find((x) => String(x.id) === String(v.method)) || manual[0];
      const reference = v.note ? `${v.reference} — ${v.note}` : v.reference;
      try { await run(() => papi("POST", "pay", { method_id: m.id, amount: v.amount, reference })); } catch { return; }
      toast("Payment recorded. We add it to your balance once it arrives."); close(); paymentInfoPage(root, ctx);
    }) }, "Record payment")],
    { sub: "This records that you sent money. It does not add anything to your balance — we credit it once the payment is confirmed." });
  };
  const cancelPay = async (p) => {
    if (!(await confirmBox("Cancel this payment report?", `You told us you sent ${usd(p.amount)} (${p.reference || "no reference"}). Cancel it if you did not send it after all.`, "Cancel report", true))) return;
    try { await run(() => papi("POST", `payments/${p.id}/cancel`), "Payment report cancelled."); } catch { return; }
    paymentInfoPage(root, ctx);
  };
  ctx.actions(manual.length ? h("button", { class: "btn primary", onclick: tell }, "Record a payment") : null);
  const exact = (v) => h("span", { class: "mono" }, `${v} ${cur}`);
  root.replaceChildren(h("div", { class: "grid" },
    kstrip(
      kpi("Balance", num(b.balance), cur, Number(b.balance) < 0 ? "crit" : ""),
      kpi("Credit limit", postpaid ? num(b.credit_limit) : null, postpaid ? cur : "not set on this account"),
      kpi("Held for calls", b.live ? null : num(0), b.live ? `${cur} · ${plural(b.live, "call")} in progress` : `${cur} · nothing held`),
      kpi("Available to spend", num(avail), `${cur} · balance + credit − held`, avail <= 0 ? "crit" : ""),
      kpi("Awaiting confirmation", fmtInt(waiting.length), `${waiting.length === 1 ? "payment" : "payments"} · not yet in your balance`)),
    b.account_active === false ? h("div", { class: "ac-alert warn" }, h("div", {}, "This account is currently disabled, so it cannot place calls. Your balance is unaffected.")) : null,
    h("div", { class: "cols-2" },
      h("div", { class: "card" }, cardHead("Exact balance", h("small", { class: "faint" }, "Shown to the full precision the account is held in, not rounded.")),
        h("dl", { class: "facts pad" },
          h("dt", {}, "Balance"), h("dd", {}, exact(b.balance)),
          h("dt", {}, "Credit limit"), h("dd", {}, postpaid ? exact(b.credit_limit) : h("span", { class: "faint" }, "not set")),
          h("dt", {}, "Held for calls"), h("dd", {}, b.live ? NA("Money held by calls in progress is not reported to the portal yet.") : exact("0.000000")),
          h("dt", {}, "Available"), h("dd", {}, exact(b.available)))),
      h("div", { class: "card card-body" }, h("h3", { class: "form-heading" }, "How to send us money"),
        h("p", { class: "muted small" }, "Send the payment first, then tell us about it here — we credit it once it arrives."),
        methods.length ? h("div", { class: "ac-ways" }, methods.map((m) => h("div", { class: "ac-way" },
          h("div", { class: "ac-way-h" }, h("b", {}, m.name), h("span", { class: "badge nodot" }, m.kind === "crypto" ? "Crypto" : m.provider === "manual" ? "Bank transfer" : "Online"), h("small", { class: "mono faint" }, cur)),
          h("p", { class: "muted small" }, `From ${usd(m.min_amount)} to ${usd(m.max_amount)}` + (Number(m.fee_percent) ? ` · ${m.fee_percent}% fee` : "")),
          m.kind === "crypto" ? cryptoWay(m)
            : m.provider === "manual" ? (m.instructions ? h("div", { class: "note pre" }, m.instructions) : null)
            : h("a", { class: "btn small", href: "#/billing" }, "Add balance"))))
          : h("p", { class: "muted" }, "No payment method is set up yet. Contact your provider to add money."))),
    h("div", { class: "card" }, cardHead("Payments you have told us about", manual.length ? h("button", { class: "btn small", type: "button", onclick: tell }, "Record a payment") : null),
      cards(table([
        { label: "Recorded", cls: "mono", render: (r) => ts(r.created_at) },
        { label: "Route", render: (r) => r.method },
        { label: "Reference", cls: "mono muted", render: (r) => r.reference || "—" },
        { label: "Amount", num: true, cls: "mono", render: (r) => usd(r.amount) },
        { label: "State", render: (r) => [statusBadge(r.status, (reportState[r.status] || [r.status])[0]), h("small", { class: "faint block" }, (reportState[r.status] || [])[1] || "")] },
        { label: "Added to balance", render: (r) => (r.status === "paid" ? h("span", { class: "good mono" }, ts(r.paid_at) || "Yes") : "Not yet") },
        { label: "", render: (r) => (r.cancellable ? h("button", { class: "btn small", type: "button", onclick: () => cancelPay(r) }, "Cancel") : null) },
      ], pays.filter((p) => p.kind === "manual"), { emptyTitle: "Nothing recorded yet", emptyText: "Payments you send by bank transfer or crypto and tell us about are listed here." })))));
}

/* A crypto top-up address: coin and network first (sending on the wrong network loses the coins), the address
   with a copy button, and a QR code to scan from a phone wallet. */
function cryptoWay(m) {
  const copyBtn = h("button", { class: "btn small", type: "button", onclick: async () => {
    try { await navigator.clipboard.writeText(m.address); toast("Address copied."); }
    catch { const r = document.createRange(); r.selectNodeContents(addr); const s = getSelection(); s.removeAllRanges(); s.addRange(r); toast("Address selected: copy it with Ctrl+C."); }
  } }, icon("l-copy"), "Copy address");
  const addr = h("code", { class: "mono crypto-addr" }, m.address);
  return h("div", { class: "crypto-way" },
    h("div", { class: "crypto-net" }, h("span", {}, "Send only "), h("b", {}, m.coin), h("span", {}, " on the "), h("b", {}, m.network), h("span", {}, " network.")),
    h("div", { class: "crypto-row" },
      h("img", { class: "crypto-qr", src: `/api/portal/methods/${m.id}/qr.svg`, alt: `QR code of the ${m.coin} address`, width: 132, height: 132 }),
      h("div", { class: "crypto-txt" }, h("small", { class: "faint" }, "Wallet address"), addr, copyBtn)),
    m.instructions ? h("div", { class: "note pre" }, m.instructions) : null,
    h("p", { class: "muted small" }, "After you send, use Record a payment with the transaction ID (TXID). We add it to your balance once it is confirmed."));
}

// ------------------------------------------------------------------ Rates: my plan, change plan, my rates

const rate5 = (v) => num(v, 5);
const priceRange = (p) => (p.min_rate == null ? null : (p.min_rate === p.max_rate ? `${rate5(p.min_rate)}/min` : `${rate5(p.min_rate)} – ${rate5(p.max_rate)}/min`));
function planFacts(p, d) {
  return statGrid([
    ["Destinations", `${fmtInt(p.destinations)} priced`],
    ["Price range", priceRange(p) || NA("This plan publishes no rates.")],
    ["Billing", p.increments || "—"],
    ["Connect fee", p.connect_fee ? "On some prefixes" : "None"],
    ["Channels", d.max_channels ? fmtInt(d.max_channels) : "Unlimited"],
    ["Plan prefix", p.tech_prefix || "None"],
  ]);
}

const rateSource = { label: "Source", render: (r) => (r.source === "yours" ? h("span", { class: "badge info" }, "Your price") : h("span", { class: "faint" }, "Plan")) };
function ratesTable(endpoint, o = {}) {
  const host = h("div");
  listView(host, {
    endpoint, search: o.search || "Search destination or prefix", csv: true, pageSize: 100, empty: "No rates published", colKey: o.prefixes ? "p" : "",
    footNote: (res) => `${fmtInt(res.total)} rate${res.total === 1 ? "" : "s"} on this plan.`,
    emptyHint: "Your provider has not published prices for this plan yet.",
    columns: o.prefixes ? [
      { label: "Prefix", cls: "mono", render: (r) => h("b", {}, r.prefix) },
      { label: "Destination", render: (r) => r.destination || "—" },
      { label: "Rate / min", num: true, cls: "mono", render: (r) => usd(r.rate, 5) },
      { label: "Connect fee", num: true, cls: "mono", render: (r) => (Number(r.connect_fee) ? usd(r.connect_fee, 4) : "—") },
      { label: "Billing", num: true, cls: "mono", render: (r) => r.billing },
    ] : [
      { label: "Destination", render: (r) => h("b", {}, r.destination || "—") },
      { label: "Prefix", cls: "mono", render: (r) => r.prefix },
      { label: "Rate", num: true, cls: "mono", render: (r) => usd(r.rate, 5) },
      { label: "Connect fee", num: true, cls: "mono", render: (r) => (Number(r.connect_fee) ? usd(r.connect_fee, 4) : "—") },
      { label: "Billing", num: true, cls: "mono", render: (r) => r.billing },
      rateSource,
    ],
  }).load();
  return host;
}

async function myPlanPage(root, ctx) {
  const [d, bal] = await Promise.all([PGET("plan"), PGET("balance").catch(() => null)]);
  ctx.sub("Your plan first, then the plans your provider publishes — the prefixes each may route to, and what each charges.");
  if (!d.plans.length) {
    root.replaceChildren(h("div", { class: "card empty" }, h("b", {}, "No plan assigned"), "Your administrator has not put a plan on your account yet.",
      d.change_mode !== "off" ? h("p", {}, h("a", { class: "btn", href: "#/change-plan" }, "Choose a plan")) : null));
    return;
  }
  const cur = d.plans.find((p) => p.current);
  const others = d.plans.filter((p) => !p.current);
  const pane = h("div");
  const chans = d.max_channels ? fmtInt(d.max_channels) : "Unlimited";
  const show = (p) => {
    yours.setAttribute("aria-pressed", String(!!p.current));
    if (p.current) pick.value = "";
    pane.replaceChildren(h("div", { class: "grid" },
      h("div", { class: "card card-body ac-planhead" },
        h("div", { class: "ac-planline" },
          h("h2", {}, p.name),
          p.current ? [h("span", { class: "badge ok" }, "Active"), h("span", { class: "badge nodot" }, "Read only")]
            : [h("span", { class: "badge warn" }, "Not your plan"), p.granted ? h("span", { class: "badge info" }, "Offered to you") : null],
          h("span", { class: "spacer" }),
          h("span", { class: "ac-prefix" }, h("small", {}, "plan prefix"), p.tech_prefix ? [h("code", { class: "mono" }, p.tech_prefix), copyBtn(p.tech_prefix, "Copy plan prefix")] : h("span", { class: "faint" }, "none")),
          !p.current && d.change_mode !== "off" ? h("a", { class: "btn small primary", href: "#/change-plan" }, "Switch to this plan") : null),
        p.note ? h("p", { class: "muted" }, p.note) : null,
        statGrid([
          ["Channels", p.current && bal ? `${fmtInt(bal.live || 0)} / ${chans}` : chans],
          ["Destinations", `${fmtInt(p.destinations)} priced`],
          ["Price range", priceRange(p) || NA("This plan publishes no rates.")],
          ["Rules enforced", NA("Call-screening rules are shown here once the switch reports them per plan.")],
          ["Billing", p.increments || "—"],
          ["Connect fee", p.connect_fee ? "On some prefixes" : "None"],
        ])),
      h("h3", { class: "form-heading" }, "Prefixes"), ratesTable(p.current ? "rates" : `plan/${p.id}/rates`, { prefixes: true, search: "Filter prefixes…" })));
  };
  const yours = h("button", { type: "button", "aria-pressed": "true", disabled: !cur || null, onclick: () => cur && show(cur) }, "Your plan");
  const pick = h("select", { "aria-label": "Available plans", onchange: (e) => { const p = others.find((x) => String(x.id) === e.target.value); if (p) show(p); else if (cur) show(cur); } },
    h("option", { value: "" }, `Browse a plan… (${others.length})`), others.map((p) => h("option", { value: p.id }, p.name)));
  root.replaceChildren(h("div", { class: "grid" },
    h("div", { class: "toolbar ac-plan-pick" }, h("div", { class: "facets" }, yours), others.length ? picker(pick, { label: "Available plans", placeholder: "Search plans…" }) : null), pane));
  show(cur || others[0]);
}

async function changePlanPage(root, ctx) {
  const d = await PGET("plan");
  const cur = d.plans.find((p) => p.current);
  const others = d.plans.filter((p) => !p.current);
  ctx.badge(h("span", { class: "badge nodot" }, `${plural(others.length, "plan")} available to you`));
  let q = "";
  const list = h("div", { class: "ac-plans-groups" });
  const self = d.change_mode === "self";
  const line = (p) => h("div", { class: "ac-planfacts mono" },
    h("span", {}, h("small", {}, "Rate "), priceRange(p) || "—"), h("span", {}, h("small", {}, "Billing "), p.increments || "—"), h("span", {}, h("small", {}, "Prefix "), p.tech_prefix || "none"));
  const done = async (r) => { toast(r.applied ? `You are now on ${r.plan}.` : `Request sent. Your plan changes to ${r.plan} once it is approved.`); P.me = await PGET("me"); portalShell(); };
  const ask = async (p) => {
    if (self) {
      if (!(await confirmBox(`Switch to ${p.name}?`, `Calls you place from now on are priced on ${p.name}. A call already in progress is unaffected, and calls you have already made keep the price they were charged.`, "Switch plan"))) return;
      let r;
      try { r = await run(() => papi("POST", "plan/change", { plan_id: p.id, note: "" })); } catch { return; }
      done(r);
      return;
    }
    const note = h("textarea", { placeholder: "Anything your provider should know (optional)", "aria-label": "Note" });
    let close = () => {};
    close = drawer(`Ask for ${p.name}`, h("div", { class: "form" }, psec("The plan"), h("div", { class: "field" }, planFacts(p, d)),
      psec("Your request"), h("label", { class: "field" }, h("span", {}, "Note"), note, h("small", {}, "Optional. Seen only by your provider."))),
      [h("button", { class: "btn primary", onclick: busy(async () => {
        let r;
        try { r = await run(() => papi("POST", "plan/change", { plan_id: p.id, note: note.value })); } catch { return; }
        close(); done(r);
      }) }, "Send request")],
      { sub: "Your provider reviews the request. Your plan does not change until they approve it." });
  };
  const why = d.change_mode === "off" ? "Plan changes are made by your provider." : (d.pending ? `You already asked for ${d.pending.plan_name}.` : "");
  const paint = () => {
    const rows = others.filter((p) => !q || `${p.name} ${p.destination}`.toLowerCase().includes(q));
    const groups = new Map();
    rows.forEach((p) => { const k = p.destination || "Several destinations"; if (!groups.has(k)) groups.set(k, []); groups.get(k).push(p); });
    list.replaceChildren(rows.length ? [...groups.entries()].map(([g, ps]) => h("section", { class: "ac-plan-group" },
      h("div", { class: "fsec" }, h("span", {}, g, " ", h("i", { class: "tab-n" }, fmtInt(ps.length))), h("i")),
      h("div", { class: "ac-plans" }, ps.map((p) => h("div", { class: "card ac-plan" },
        h("div", { class: "ac-plan-top" }, h("b", { class: "ac-plan-name" }, p.name), p.granted ? h("span", { class: "badge info" }, "Offered to you") : null),
        h("small", { class: "faint" }, p.destination || `${plural(p.destinations, "destination")}`),
        line(p),
        h("div", { class: "ac-plan-foot" }, h("a", { class: "btn small", href: "#/plan" }, "View rates"),
          why ? h("button", { class: "btn small wide", type: "button", disabled: true, title: why }, "Not available to you")
            : h("button", { class: "btn small primary wide", type: "button", onclick: busy(() => ask(p)) }, self ? "Switch to this plan" : "Ask for this plan")),
        why ? h("small", { class: "faint" }, why) : null)))))
      : h("div", { class: "card empty" }, h("b", {}, others.length ? "No plan matches." : "No other plans are currently available for your account."),
        others.length ? "Clear the filter to see every plan." : "Please contact your administrator if you need to change your plan."));
  };
  const filter = h("input", { type: "search", placeholder: "Filter plans", "aria-label": "Filter plans", oninput: (e) => { q = e.target.value.trim().toLowerCase(); paint(); } });
  paint();
  root.replaceChildren(h("div", { class: "grid" },
    d.change_mode === "off" ? h("div", { class: "ac-alert info" }, h("div", {}, h("b", {}, "Plan changes are made by your provider."), " Open a ticket to ask for one."),
      h("a", { class: "btn small", href: "#/support" }, "Open a ticket")) : null,
    d.pending ? h("div", { class: "ac-alert warn" }, h("div", {}, h("b", {}, `Waiting: ${d.pending.plan_name}.`), ` You asked on ${ts(d.pending.created_at).slice(0, 10)}. Your plan changes once it is approved.`),
      h("button", { class: "btn small", onclick: busy(async () => { await run(() => papi("POST", `plan/requests/${d.pending.id}/cancel`), "Request cancelled."); portalShell(); }) }, "Cancel request")) : null,
    h("div", { class: "card card-body ac-current" },
      h("span", { class: "badge ok" }, "Current plan"),
      h("div", { class: "ac-current-name" }, cur ? cur.name : "No plan yet"),
      cur ? line(cur) : null,
      h("p", { class: "muted small" }, cur ? "Calls you place are priced on this plan. Changing it does not change the price of calls already made." : "No plan is on your account yet. Pick one below.")),
    h("div", { class: "toolbar" }, h("h3", { class: "form-heading" }, "Available plans"), filter, h("div", { class: "spacer" }), h("small", { class: "faint" }, "Grouped by destination · ",
      { self: "switching takes effect at once.", request: "each change is approved by your provider.", off: "changes are made by your provider." }[d.change_mode])),
    list,
    d.history.length ? h("div", { class: "card" }, cardHead("Your plan changes"), cards(table([
      { label: "Asked", cls: "mono", render: (r) => ts(r.created_at) },
      { label: "From", render: (r) => r.from || "—" },
      { label: "To", render: (r) => r.to },
      { label: "State", render: (r) => statusBadge({ pending: "pending", approved: "ok", applied: "ok", declined: "failed", cancelled: "cancelled" }[r.status],
        { pending: "Waiting", approved: "Approved", applied: "Switched", declined: "Declined", cancelled: "Cancelled" }[r.status]) },
      { label: "Answer", cls: "muted", render: (r) => r.answer || "—" },
    ], d.history))) : null));
}

async function ratesPage(root, ctx) {
  ctx.badge(P.me.plan ? h("span", { class: "badge" }, P.me.plan) : h("span", { class: "badge warn" }, "No plan"));
  root.replaceChildren(ratesTable("rates"));
}

// ------------------------------------------------------------------ Calls: CDR, failed, blocked

const dispLabel = { "NO CREDIT": "No funds", "NO ROUTE": "No route", "NO ANSWER": "No answer", CANCEL: "Cancelled", "ON-NET": "On-net" };
const CDR_DESC = {
  all: "Your rated calls. Carrier, trunk and cost-side figures are not part of this view.",
  failed: "Calls that did not complete, with the reason recorded for your account.",
  blocked: "Calls stopped by a security rule before routing.",
};
function cdrPage(root, ctx, kind) {
  ctx.sub(CDR_DESC[kind]);
  const sipCell = (r) => (r.sip_code ? h("span", { class: "mono", title: sipLabel(r.sip_code) }, sipLabel(r.sip_code)) : dash());
  const cols = [
    { label: "Started", cls: "mono", render: (r) => ts(r.started_at) },
    { label: "Plan", render: (r) => r.plan_name || "—" },
    { label: "Caller ID", cls: "mono", render: (r) => r.caller_id || "—" },
    { label: "Source", cls: "mono", render: (r) => r.source || "—" },
    { label: "Destination", cls: "mono", render: (r) => h("span", { title: r.destination_name || null }, r.destination) },
    { label: "Direction", render: (r) => dirBadge(r.direction) },
    { label: "Duration", num: true, cls: "mono", render: (r) => mmss(r.duration) },
  ];
  if (kind === "all") {
    cols.push(
      { label: "Billable", num: true, cls: "mono", render: (r) => mmss(r.billable_seconds) },
      { label: "Base", num: true, cls: "mono", render: (r) => num(r.base, 6) },
      { label: "Surcharge", num: true, cls: "mono muted", render: (r) => `+${num(r.surcharge, 6)}` },
      { label: "Rate", num: true, cls: "mono", render: (r) => `${num(r.rate, 6)}/min` },
      { label: "Amount", num: true, cls: "mono", render: (r) => usd(r.charge, 6) },
      { label: "SIP Code", render: sipCell });
  } else if (kind === "failed") {
    cols.push(
      { label: "Reason", render: (r) => [statusBadge(r.disposition, dispLabel[r.disposition]), r.reason ? h("small", { class: "faint block" }, r.reason) : null] },
      { label: "SIP Code", render: sipCell },
      { label: "Cause", cls: "mono muted", render: (r) => r.hangup_cause ?? "—" });
  } else {
    cols.push({ label: "Reason", render: (r) => r.reason || "Blocked" });
  }
  cols.push({ label: "Answered", cls: "mono muted", render: (r) => (r.answered_at ? ts(r.answered_at) : "—") });
  if (kind === "all") {
    cols.push({ label: "Recording", render: (r) => (r.recording ? h("a", { class: "btn xs", href: `/api/portal/calls/${r.id}/recording`, target: "_blank", rel: "noopener" }, "Play") : dash()) });
  }
  const chips = kind === "failed"
    ? [{ key: "4xx", label: "4xx Client", count: (r) => r.facets.sip4xx }, { key: "5xx", label: "5xx Server", count: (r) => r.facets.sip5xx },
      { key: "6xx", label: "6xx Global", count: (r) => r.facets.sip6xx }, { key: "none", label: "No code", count: (r) => r.facets.nosip }].map((c) => ({ ...c, group: "SIP class" }))
    : [{ key: "out", label: "Outbound", group: "Direction" }, { key: "in", label: "Inbound", group: "Direction" }].concat(kind === "all" ? [{ key: "answered", label: "Answered", group: "Result" }] : []);
  return listView(root, {
    endpoint: "cdr", search: "Search number or destination", dates: true, datesEmpty: true, csv: true, chips, columns: cols, pageSize: 100,
    empty: "No calls found", emptyHint: "Pick other dates, or clear the search.",
    params: (keys) => {
      const p = { kind };
      if (kind === "failed") { if (keys.length) p.sip = keys.join(","); return p; }
      const dir = keys.filter((k) => k === "in" || k === "out");
      if (dir.length) p.direction = dir.join(",");
      if (keys.includes("answered")) p.status = "answered";
      return p;
    },
  }).load();
}

// ------------------------------------------------------------------ Account: profile, security

async function profilePage(root, ctx) {
  const [d, b] = await Promise.all([PGET("profile"), PGET("balance").catch(() => null)]);
  ctx.badge(h("span", { class: "badge nodot" }, "Read only"));
  ctx.sub("Your account details as they are held on the switch.");
  const f = form([
    { type: "heading", label: "Contact" },
    { name: "company", label: "Company" },
    { name: "phone", label: "Phone" },
    { name: "address", label: "Address", wide: true },
    { name: "city", label: "City" },
    { name: "country", label: "Country" },
    { name: "vat", label: "VAT number" },
  ], { ...d, vat: d.vat_number });
  if (!d.editable) Object.values(f.inputs).forEach((i) => { i.readOnly = true; });
  const row = (k, v) => h("div", { class: "kv-row" }, h("span", {}, k), h("b", {}, v || dash()));
  const postpaid = d.billing === "postpaid";
  root.replaceChildren(h("div", { class: "grid narrow" },
    h("div", { class: "card" }, cardHead("Account"),
      h("div", { class: "kv" },
        row("Name", d.name), row("Username", mono(d.email)), row("Email", d.email), row("Company", d.company),
        row("Status", h("span", { class: "badge " + (d.status === "active" ? "ok" : "err") }, d.status === "active" ? "Active" : "Disabled")),
        row("Plan", P.me.plan || null), row("Currency", mono(d.currency)),
        row("Balance", b ? mono(usd(b.balance)) : null), row("Credit limit", postpaid && b ? mono(usd(b.credit_limit)) : h("span", { class: "faint" }, "not set")),
        row("Member since", mono(ts(d.created_at).slice(0, 10)))),
      h("p", { class: "muted small pad" }, "These values are set by your administrator. Contact them to change any of them.")),
    d.editable ? h("form", { class: "card card-body", onsubmit: async (e) => {
      e.preventDefault();
      try { await run(() => papi("PUT", "profile", f.read()), "Details saved."); } catch { /* shown */ }
    } }, h("h3", { class: "form-heading" }, "Contact details"), h("p", { class: "muted small" }, "Your provider lets you keep these up to date yourself."), f.el,
      h("div", { class: "toolbar end" }, h("button", { class: "btn primary", type: "submit" }, "Save details"))) : null,
    h("p", { class: "ac-note" }, d.telegram_linked ? "Telegram notifications are connected. " : "", "Your password and the devices signed in to this account are on the ", h("a", { href: "#/security" }, "Security"), " page.")));
}

/* appCard: "Use the Any Call app" — the app signs in with the portal email and password, against this server only.
   The QR (GET /api/mobile/connect-qr.svg) is drawn by the server: no library, no inline script or style. */
function appCard() {
  const server = location.origin;                       // same base the QR encodes (portal_url when set)
  const link = h("code", { class: "mono" }, server);
  const card = h("div", { class: "card card-body ac-narrow" },
    h("div", { class: "card-head flat" }, h("h2", {}, "Use the Any Call app"), h("div", { class: "spacer" }),
      h("a", { class: "btn xs", href: "/apps", target: "_blank", rel: "noopener" }, "Get the app")),
    h("p", { class: "muted small" }, "Sign in to the Any Call app (Android, Windows, iPhone) with the same email and password as this portal. ",
      "Scan the code with your phone, or type the server address on the app's sign-in screen."),
    h("div", { class: "toolbar" },
      h("img", { class: "app-qr", src: "/api/mobile/connect-qr.svg", alt: "QR code that sets the Any Call app to this server", width: 168, height: 168 }),
      h("div", {},
        h("small", { class: "faint" }, "Server address"), h("div", {}, link, " ", h("button", { class: "btn xs", type: "button", "aria-label": "Copy server address", onclick: async () => {
          try { await navigator.clipboard.writeText(link.textContent); toast("Copied."); } catch { toast("Copying is not allowed in this browser. Select the text instead.", true); }
        } }, "Copy")))),
    h("p", { class: "muted small" }, "Your app sign-in is for this server only. It is separate from any other Any Call account."));
  // show the address the server itself announces (portal_url), if it differs from the browser's
  fetch("/api/mobile/server.php", { credentials: "omit" }).then((r) => r.json()).then((s) => {
    const base = (s.apiBase || "").replace(/\/api\/mobile\/$/, "");
    if (base) link.textContent = base;
  }).catch(() => {});
  return card;
}

async function securityPage(root, ctx) {
  const d = await PGET("security");
  ctx && ctx.sub && ctx.sub("Your portal password and the devices signed in to this login.");
  const cur = h("input", { type: "password", autocomplete: "current-password", "aria-label": "Current password" });
  const nw = h("input", { type: "password", autocomplete: "new-password", minlength: d.min_password, "aria-label": "New password" });
  const nw2 = h("input", { type: "password", autocomplete: "new-password", minlength: d.min_password, "aria-label": "Confirm new password" });
  const mismatch = h("small", { class: "ferr", hidden: true }, "The two new passwords do not match.");
  const check = () => { mismatch.hidden = !nw2.value || nw.value === nw2.value; };
  nw.addEventListener("input", check); nw2.addEventListener("input", check);
  const others = d.sessions.filter((x) => !x.current).length;
  const again = () => securityPage(root, ctx);
  root.replaceChildren(h("div", { class: "grid" },
    h("form", { class: "card card-body ac-narrow", onsubmit: async (e) => {
      e.preventDefault();
      if (nw.value !== nw2.value) { mismatch.hidden = false; nw2.focus(); return; }
      try { await run(() => papi("POST", "password", { current: cur.value, new: nw.value }), "Password changed. This session stays signed in; other devices were signed out."); again(); } catch { /* shown */ }
    } }, h("div", { class: "card-head flat" }, h("h2", {}, "Change password"), h("div", { class: "spacer" }), h("span", { class: "badge info" }, "Verified server side")),
      h("div", { class: "form one" },
        h("label", { class: "field" }, h("span", {}, "Current password"), cur),
        h("label", { class: "field" }, h("span", {}, "New password"), nw, h("small", {}, `At least ${d.min_password} characters.`)),
        h("label", { class: "field" }, h("span", {}, "Confirm new password"), nw2, mismatch)),
      h("p", { class: "muted small" }, "Changing the password signs out every other device."),
      h("div", { class: "toolbar end" }, h("button", { class: "btn primary", type: "submit" }, "Change password"))),
    table([
      { key: "device", label: "Device", render: (x) => [x.device, x.current ? h("span", { class: "badge ok gap-l" }, "This device") : null] },
      { key: "ip", label: "IP address", cls: "mono", render: (x) => x.ip || "—" },
      { key: "in", label: "Signed in", render: (x) => ts(x.signed_in_at) },
      { key: "used", label: "Last used", render: (x) => ts(x.last_seen) },
      { key: "exp", label: "Expires", cls: "muted", render: (x) => ts(x.expires_at) },
    ], d.sessions, {
      card: true, plain: true,
      actions: (x) => [x.current ? null : { label: "Sign out", icon: "l-logout", tone: "crit", run: busy(async () => { await run(() => papi("POST", `security/sessions/${x.id}/end`), "Device signed out."); again(); }) }],
      toolbar: { right: h("button", { class: "btn xs", type: "button", disabled: !others || null, onclick: busy(async () => {
        if (!(await confirmBox("Sign out other devices", "Every other browser signed in to this account is signed out. This one stays signed in.", "Sign them out", true,
          { impact: [`${plural(others, "device")} signed out`, "This browser stays signed in"] }))) return;
        const r = await run(() => papi("POST", "security/sessions/end-others"));
        toast(`${r.ended} device${r.ended === 1 ? "" : "s"} signed out.`); again();
      }) }, "Sign out other devices") },
      footNote: "If you see a device you do not know, sign it out and change your password.",
      emptyTitle: "No devices",
    }), appCard()));
}

window.portalShell = portalShell; // other modules may redraw the shell after a purchase
// Branding: favicon, accent colour, company name, logo and version for the shell (Settings → Branding)
P.brandReady = fetch("/api/brand").then((r) => r.json()).then((b) => {
  P.brand = b;
  setZone(b.timezone);
  if (!P.me) setMoneyStyle("symbol", b.currency);
  applyBrand({ favicon_url: b.favicon_url, accent: b.accent });
}).catch(() => { /* defaults */ }).finally(() => {
  if (themePreset().id !== "amber") applyThemePreset(); // the customer's own colour theme wins over the brand accent, as in the admin
  acsTranslate.setEnabled(P.brand?.translate);
});
portalBoot();
}
