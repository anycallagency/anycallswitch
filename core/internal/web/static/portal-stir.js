// Customer-portal account deletion request. Owned by the stir module.
"use strict";

async function portalDeletionRequest(root) {
  const d = await PGET("deletion-request");
  const req = d.request;
  const reload = () => portalDeletionRequest(root);
  const STATUS = {
    pending: "We have your request and will answer within 30 days. You can still use your account until then.",
    approved: "Your account was deleted.",
    rejected: "Your request was refused.",
    cancelled: "You cancelled your request.",
  };
  const current = req ? h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Your request")),
    h("div", { class: "card-body grid" },
      h("div", { class: "note" }, h("b", { class: req.status === "rejected" ? "bad" : "" }, STATUS[req.status] || req.status)),
      h("p", {}, h("span", { class: "muted" }, "Sent "), fmtTime(req.created_at)),
      req.reason ? h("p", {}, h("span", { class: "muted" }, "Your reason: "), req.reason) : null,
      req.decision_note ? h("p", {}, h("span", { class: "muted" }, "Our answer: "), req.decision_note) : null,
      req.status === "pending" ? h("div", { class: "toolbar" }, h("button", { class: "btn", onclick: busy(async () => {
        if (!await confirmBox("Cancel your deletion request?", "Your account stays as it is.", "Cancel request")) return;
        await run(() => papi("POST", "deletion-request/cancel"), "Request cancelled."); reload();
      }) }, "Cancel request")) : null)) : null;

  let ask = null;
  if (!req || req.status === "rejected" || req.status === "cancelled") {
    const reason = h("textarea", { rows: 4, maxlength: 2000, placeholder: "Optional: tell us why you are leaving." });
    const confirm = h("input", { type: "text", autocomplete: "off", placeholder: "DELETE" });
    ask = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Delete my account")),
      h("div", { class: "card-body grid" },
        h("p", {}, "When we approve the request we remove your name, email, phone, address and sign-in, disable your SIP accounts and release your numbers. We keep call records, invoices and payments as the law requires, without your personal details."),
        Number(d.balance) > 0 ? h("div", { class: "note" }, `Your balance is ${fmtMoney(d.balance)}. Ask us about a refund before the account is deleted — it cannot be used afterwards.`) : null,
        h("label", { class: "field" }, h("span", {}, "Reason"), reason),
        h("label", { class: "field" }, h("span", {}, "Type DELETE to confirm"), confirm),
        h("div", { class: "toolbar" }, h("button", { class: "btn danger", onclick: busy(async () => {
          await run(() => papi("POST", "deletion-request", { reason: reason.value, confirm: confirm.value }), "Request sent.");
          reload();
        }) }, "Request deletion"))));
  }
  root.replaceChildren(h("div", { class: "grid narrow" }, current, ask));
}
