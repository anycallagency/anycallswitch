/* Any Call Switch customer portal: Web Dialer, My AI agents, AI plans and AI subscription, Campaigns (with contact
   lists and the do-not-call list), AI call history, and the floating phone button's popover. The screens live in
   dialer-widget.js, shared with the staff panel. Owned by the dialer module. */
"use strict";

/* dlPortalHead: the portal page head (c.title/c.sub/c.badge/c.actions) in the shape the shared screens use. */
const dlPortalHead = (c) => ({
  title: (t) => c && c.title && c.title(t),
  sub: (t) => c && c.sub && c.sub(t),
  badges: (...b) => c && c.badge && c.badge(...b.filter(Boolean)),
  right: (...r) => c && c.actions && c.actions(...r),
});
const dlPortal = (c) => ({
  api: (m, p, b) => papi(m, p, b), base: "/api/portal/", portal: true, edit: true, hideCost: true, customers: [],
  timer: c && c.timer ? (fn, ms) => c.timer(fn, ms) : null, head: dlPortalHead(c),
});

/* dlGuard explains a part the operator has switched off (the API answers 403 for it). */
async function dlGuard(root, gate, fn) {
  try { await fn(); } catch (e) {
    if (e && /not available on your account/.test(e.message)) {
      root.replaceChildren(h("div", { class: "card empty" }, h("b", {}, gate === "ai" ? "AI agents are not available on this account." : "Campaigns are not available on this account."),
        "Ask support to switch them on."));
      return;
    }
    throw e;
  }
}

function portalDialerPage(root, c) {
  const hd = dlPortalHead(c);
  hd.title("Web Dialer");
  hd.sub("Place and manage calls from your browser.");
  const pop = document.getElementById("dl-pop");
  if (pop && pop.widget && pop.widget.state.call !== "none") {
    root.replaceChildren(h("div", { class: "banner" }, h("b", {}, "A call is up in the floating dialer. "), "Finish it there, then this page connects again."));
    pop.hidden = false;
    return;
  }
  if (pop) { if (pop.widget) pop.widget.close(); pop.remove(); }
  dialerWidget(root, { api: (m, p, b) => papi(m, p, b), plans: "portal" });
}

/* openDialerPopover: the floating phone button opens a small dialer above it; a call keeps going between pages. */
window.openDialerPopover = (anchor) => dlDialerPopover(anchor, (m, p, b) => papi(m, p, b));

async function portalAiAgentsPage(root, c) { await dlGuard(root, "ai", () => dlAgentsPage(root, dlPortal(c))); }

async function portalCampaignsPage(root, c) { await dlGuard(root, "campaigns", () => dlCampaignsPage(root, dlPortal(c))); }

async function portalAiCallsPage(root, c) { await dlGuard(root, "ai", () => dlAiCallsPage(root, dlPortal(c))); }

/* AI Plans: the plans a customer may subscribe to, the current one and how billing works. */
async function portalAiPlansPage(root, c) {
  await dlGuard(root, "ai", async () => {
    const hd = dlPortalHead(c);
    hd.title("AI Plans");
    hd.sub("Subscribe to an AI plan to answer calls with AI voice agents and run outbound AI campaigns.");
    hd.right(h("a", { class: "btn", href: "#/ai-subscription" }, "AI Subscription →"));
    await dlPortalPlans(root, dlPortal(c), () => portalAiPlansPage(root, c));
  });
}

/* AI Subscription: the current plan, its use this period and every charge it made. */
async function portalAiSubscriptionPage(root, c) { await dlGuard(root, "ai", () => dlPortalSubscription(root, dlPortal(c))); }
