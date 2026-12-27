// Security module pages: the security lists, security groups, caller-ID pools, account security,
// and the Failed / Blocked Calls reports. Built on the core.js / app.js kit (listPage, table, ktile, drawer, confirmBox).
// Filters are declared in the listPage config only (facets, filters, dateRange); the kit draws them.
"use strict";

/* ------------------------------------------------------------------ shared pieces */

const SEC_ACTIONS = [
  ["reject", "Refuse the call"],
  ["random_tollfree", "Present a random toll-free caller ID"],
  ["random_local", "Present a random local caller ID"],
  ["random_mixed", "Present a random caller ID (either type)"],
];
const secActionLabel = (a) => (SEC_ACTIONS.find(([k]) => k === a) || [a, a || "—"])[1];
const secDash = () => h("span", { class: "sec-faint" }, "—");
const secInt = (v) => Number(v || 0).toLocaleString("en-US");
const secPlural = (n, one, many) => `${secInt(n)} ${Number(n) === 1 ? one : many || one + "s"}`;
const secTZ = () => { if (ZONE) return ZONE.replace(/_/g, " "); try { return Intl.DateTimeFormat().resolvedOptions().timeZone || "your local time"; } catch { return "your local time"; } };

/* secHead: badges beside the page title, and (when given) the description line under it. */
function secHead(badges, sub) {
  if (!state.head) return;
  state.head.setBadges?.(...(badges || []).map(([tone, text, title]) => h("span", { class: "badge " + (tone || "nodot"), title: title || null }, text)));
  if (sub !== undefined) state.head.setSub?.(sub);
}

function secEnabled(on, yes = "Active", no = "Inactive") {
  const y = Number(on) === 1 || on === true;
  return h("span", { class: "badge " + (y ? "ok" : "") }, y ? yes : no);
}

/* SEC_REFUSED: marks a request run() already reported, so the caller just stops. */
const SEC_REFUSED = Symbol("refused");

/* secSect: a sheet section heading, the kit's look (uppercase label + rule); extra nodes go on the right. */
const secSect = (label, ...extra) => h("div", { class: "fsec" + (extra.length ? " sec-row" : "") }, h("span", {}, label), h("i"), ...extra);

/* secChecklist: a multi-select picker for plans or customers (the kit's searchable tick list, shown as tags). */
function secChecklist(title, items, selected, help) {
  const want = new Set((selected || []).map(Number));
  const sel = h("select", { multiple: true, "aria-label": title }, items.map((i) => h("option", { value: String(i.id), selected: want.has(i.id) }, i.name)));
  const el = h("label", { class: "field" }, h("span", {}, title), picker(sel, { multi: true, label: title, placeholder: `No ${title.toLowerCase()}` }), help ? h("small", {}, help) : null);
  return { el, ids: () => [...sel.selectedOptions].map((o) => Number(o.value)) };
}

async function secTargets() {
  const lk = await lookups();
  return { plans: (lk.rate_plans || []).map((p) => ({ id: Number(p.id), name: p.name })), customers: (lk.customers || []).map((c) => ({ id: Number(c.id), name: c.name })) };
}

/* secImport: the Import CSV sheet. The server checks the file first (nothing saved) and the sheet shows what would happen;
   Import then saves it. o: {path, name, title, columns:[names], example:[values], help, reload}. */
function secImport(o) {
  const file = h("input", { type: "file", accept: ".csv,text/csv", "aria-label": "CSV file" });
  const out = h("div", { class: "sec-imp-out" });
  let picked = null;
  const go = h("button", { class: "btn primary", type: "button", disabled: true, onclick: busy(async () => {
    const r = await uploadCSV(`${o.path}/import`, picked);
    close(); importReport(r); o.reload();
  }) }, "Import");
  const template = () => downloadText(`${o.name}-template.csv`, [o.columns.join(","), o.example.map(csvCell).join(",")].join("\n") + "\n");
  file.onchange = async () => {
    picked = file.files[0] || null;
    go.disabled = true; go.textContent = "Import";
    if (!picked) { out.replaceChildren(); widen(false); return; }
    close.error("");
    out.replaceChildren(stateLoading(3, 3));
    let r;
    try { r = await uploadCSV(`${o.path}/import`, picked, "?preview=1"); } catch { out.replaceChildren(); widen(false); return; }
    widen(true);
    const skipped = (r.problems || []).length;
    go.disabled = !r.would_add;
    go.textContent = r.would_add ? `Import ${secPlural(r.would_add, "row")}` : "Nothing to import";
    out.replaceChildren(
      h("div", { class: "kgrid kstrip" },
        ktile("Rows read", secInt(r.rows), { sub: picked.name }),
        ktile("Will be added", secInt(r.would_add), { tone: r.would_add ? "ok" : "" }),
        ktile("Will be skipped", secInt(skipped), { tone: skipped ? "warn" : "", sub: skipped ? "listed below" : "none" })),
      r.sample && r.sample.length ? [secSect(`First ${secInt(r.sample.length)} rows to add`),
        table([
          { key: "line", label: "Row", num: true, plain: true, render: (x) => String(x.line) },
          { key: "value", label: o.columns[0], render: (x) => x.value },
          { key: "description", label: "Description", render: (x) => x.description || secDash() },
          { key: "status", label: "Status", render: (x) => secEnabled(x.status) },
        ], r.sample)] : null,
      skipped ? [secSect("Rows that will be skipped"), h("ul", { class: "problems" }, r.problems.slice(0, 200).map((p) => h("li", {}, p)))] : null);
  };
  // a 440px form sheet; it widens only while it shows the preview table (the kit's rule: wide is for a table)
  const widen = (on) => close.el.querySelector(".drawer").classList.toggle("wide", on);
  const close = drawer(o.title || "Import CSV", h("div", {}, h("div", { class: "form" },
    secSect("File"),
    h("label", { class: "field wide" }, h("span", {}, "CSV file"), file, h("small", {}, o.help)),
    h("div", { class: "field wide" }, h("span", {}, "Columns"), h("code", { class: "mono sec-cols" }, o.columns.join(",")),
      h("small", {}, "The first row names the columns. Only the first column is required.")),
    h("div", { class: "field wide" }, h("button", { class: "btn small", type: "button", onclick: template }, icon("l-download"), "Download template"))), out),
    [go], { sub: "The file is checked first. Nothing is saved until you press Import." });
}

/* ------------------------------------------------------------------ security lists */

const SEC_LISTS = {
  "callerid-block": {
    title: "Caller ID Blocklist", col: "callerid", colLabel: "Caller ID", placeholder: "19995551212", groupsPath: "grp-cid-blocklist", exportName: "callerid-blocklist",
    badges: [["warn", "Affects live call screening"]], help: "3 to 20 digits, as the caller ID arrives (country code first).",
    desc: "Calls presenting a caller ID on this list are refused before billing. Screening runs before rating, so a blocked call is never charged.",
  },
  "callerid-allow": {
    title: "Caller ID Allowlist", col: "callerid", colLabel: "Caller ID", placeholder: "19995551212", groupsPath: "grp-cid-allowlist", exportName: "callerid-allowlist",
    badges: [["warn", "Affects live call screening"]], help: "3 to 20 digits, as the caller ID arrives (country code first).",
    desc: "When caller-ID allowlisting is enforced, only the caller IDs on this list (and the customer's own active numbers) may originate. An empty list with enforcement on blocks everything.",
  },
  "calling-block": {
    title: "Calling Number Blocklist", col: "prefix", colLabel: "Destination prefix", placeholder: "1900", groupsPath: "grp-calling-blocklist", exportName: "calling-number-blocklist",
    badges: [["warn", "Affects live call screening"]], help: "1 to 20 digits. Every destination starting with these digits is blocked.",
    desc: "Blocks calls to destinations matching these prefixes. This is a destination prefix: not a customer tech prefix and not a trunk add/remove prefix.",
  },
  "npanxx-allow": {
    title: "NPA-NXX Allowlist", col: "npanxx", colLabel: "NPA-NXX", placeholder: "212555", groupsPath: "grp-npanxx-allowlist", exportName: "npanxx-allowlist",
    badges: [["warn", "Affects live call screening"]], help: "Exactly 6 digits: area code (NPA) and exchange (NXX).",
    desc: "Permits only these NPA-NXX combinations when NPA-NXX allowlisting is enforced.",
  },
  "npanxx-block": {
    title: "NPA-NXX Blocklist", col: "npanxx", colLabel: "NPA-NXX", placeholder: "212555", groupsPath: "grp-npanxx-blocklist", exportName: "npanxx-blocklist",
    badges: [["warn", "Affects live call screening"]], help: "Exactly 6 digits: area code (NPA) and exchange (NXX).",
    desc: "Blocks these NPA-NXX combinations. The number dialled is matched as country code then NPA-NXX, so 1 and 212555 catches every 1212555xxxx call.",
  },
};

async function secListPage(root, kind) {
  const cfg = SEC_LISTS[kind];
  const editable = can("security", "edit");
  const path = `security/lists/${kind}`;
  const npa = cfg.col === "npanxx";
  const groupId = hashParam("group_id") || "";
  const [groups, pol] = await Promise.all([GET(`security/group-options/${kind}`), GET(`security/policy/${kind}`).catch(() => null)]);
  secHead(cfg.badges);
  const enfBtn = h("button", { class: "btn", type: "button", title: "Whether this list is enforced, and what happens to a matching call",
    onclick: () => secEnforcement(kind, cfg, editable, (d) => paintEnf(d)) });
  const paintEnf = (d) => enfBtn.replaceChildren(icon("l-shield"), "Enforcement", h("span", { class: "badge " + (d && d.global.on ? "ok" : "nodot") + " sec-gap" }, d && d.global.on ? "On" : "Off"));
  paintEnf(pol);
  let reloadRef = () => {};
  const importBtn = editable ? h("button", { class: "btn", type: "button", onclick: () => secImport({ path, name: cfg.exportName, title: `Import ${cfg.title}`, reload: () => reloadRef(),
    columns: npa ? ["npanxx", "country_code", "description", "group", "status"] : [cfg.col, "description", "group", "status"],
    example: npa ? [cfg.placeholder, "1", "Example entry", "", "active"] : [cfg.placeholder, "Example entry", "", "active"],
    help: "Rows that already exist or fail the format check are skipped and listed. Group names must already exist." }) }, icon("l-upload"), "Import CSV") : null;
  const remove = async (r, reload) => {
    if (!await confirmBox(`Delete ${r.value}?`, "The entry is removed from call screening at once. Adding it again later is possible.", "Delete", true, {
      impact: [`${cfg.title}: ${r.value}${npa ? " (country code " + (r.country_code || "1") + ")" : ""}`,
        r.group_name ? `Group ${r.group_name} loses one entry` : "It applies to every customer: it has no group",
        "The next call is screened without it"] })) return;
    // a refusal is already shown by run(); keep the row and stop here
    if (await run(() => api("DELETE", `${path}/${r.id}`), "Entry deleted.").catch(() => SEC_REFUSED) === SEC_REFUSED) return;
    reload();
  };
  const load = await listPage(root, {
    path, screen: "security", intro: cfg.desc, newLabel: "Create", columnsKey: `sec-${kind}`,
    searchHint: `Search ${cfg.colLabel.toLowerCase()}, description, group`,
    // one "chip" param: the server ORs values of one group and ANDs the groups (Enforced + Scoped = both)
    facets: [{ label: "Enforced", group: "Status", params: { chip: "enforced" } }, { label: "Not enforced", group: "Status", params: { chip: "inactive" } },
      { label: "Scoped", group: "Scope", params: { chip: "grouped" } }, { label: "Global", group: "Scope", params: { chip: "global" } }],
    filters: [{ name: "group_id", label: "Any group", options: [["none", "Ungrouped"], ...groups.map((g) => [String(g.id), g.group_name])] }],
    kpis: (res) => {
      const sm = res.summary;
      return [
        { label: "Entries", value: secInt(sm.entries), sub: secPlural(sm.groups, "group") },
        { label: "Enforced", value: secInt(sm.enforced), sub: "status enabled", tone: sm.enforced > 0 ? "ok" : "" },
        { label: "Not enforced", value: secInt(sm.entries - sm.enforced), sub: "stored, inactive", tone: sm.entries - sm.enforced > 0 ? "warn" : "" },
        { label: "Global", value: secInt(sm.entries - sm.scoped), sub: "no group scope" },
      ];
    },
    columns: [
      { key: "value", label: cfg.colLabel, render: (r) => r.value },
      npa ? { key: "country_code", label: "Country code", render: (r) => r.country_code || secDash() } : null,
      { key: "description", label: "Description", render: (r) => r.description || secDash() },
      { key: "group", label: "Group", render: (r) => r.group_name ? h("span", {}, r.group_name, r.group_status === 0 ? h("span", { class: "badge warn sec-gap", title: "The group is not enforced, so neither is this entry" }, "group off") : null) : h("span", { class: "sec-faint" }, "Ungrouped") },
      { key: "status", label: "Status", render: (r) => secEnabled(r.status) },
      { key: "created_at", label: "Created", hideBelow: "lg", render: (r) => fmtTime(r.created_at) },
    ],
    onNew: (reload) => edit(null, reload),
    onRow: editable ? (r, reload) => edit(r, reload) : null,
    rowMenu: editable ? (r, reload) => [{ label: "Edit", icon: "l-edit", onSelect: () => edit(r, reload) },
      r.group_id ? { label: "Open groups", icon: "l-external", onSelect: () => { location.hash = `#/${cfg.groupsPath}`; } } : null,
      { label: "Delete", icon: "l-trash", destructive: true, onSelect: () => remove(r, reload) }] : null,
    batch: { fields: [{ name: "status", label: "Status", type: "select", options: [["1", "Active"], ["0", "Inactive"]] }], delete: true,
      deleteText: "The selected entries are removed from call screening at once. This cannot be undone." },
    extraButtons: () => [enfBtn, importBtn],
    emptyTitle: "Nothing on this list yet", emptyText: `Add a ${cfg.colLabel.toLowerCase()} or import a CSV file. An empty list screens nothing.`,
  });
  reloadRef = load;

  function edit(row, reload) {
    const gq = hashParam("group_id");
    const f = form([
      { type: "heading", name: "_h1", label: "Entry" },
      { name: "value", label: cfg.colLabel, required: true, placeholder: cfg.placeholder, help: cfg.help },
      npa ? { name: "country_code", label: "Country code", placeholder: "1", help: "Dialling code the NPA-NXX belongs to: 1 for North America." } : null,
      { name: "description", label: "Description", help: "Why it is on the list. Shown in the table and the export." },
      { type: "heading", name: "_h2", label: "Scope" },
      { name: "group_id", label: "Group", type: "select", search: true, options: [["", "Ungrouped (every customer)"], ...groups.map((g) => [g.id, g.group_name + (g.status ? "" : " (not enforced)")])],
        help: h("span", {}, "A grouped entry applies only to the plans and customers its group is attached to on the ", h("a", { href: "#/" + cfg.groupsPath }, "Security Groups"), " screen.") },
      { name: "status", label: "Status", type: "select", options: [["1", "Active"], ["0", "Inactive"]], help: "An inactive entry is kept but never matches a call." },
    ].filter(Boolean), row ? { ...row, group_id: row.group_id ?? "", status: String(row.status) } : { country_code: "1", status: "1", group_id: gq && gq !== "none" ? gq : "" });
    const save = h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      const v = f.read();
      const body = { value: v.value, description: v.description, group_id: v.group_id === "" ? null : Number(v.group_id), status: Number(v.status) };
      if (npa) body.country_code = v.country_code;
      await run(() => (row ? api("PATCH", `${path}/${row.id}`, body) : api("POST", path, body)), row ? "Entry saved." : "Entry added.");
      close(); reload();
    }) }, row ? "Save changes" : "Create");
    const close = drawer(row ? "Edit entry" : "New entry", f.el, [save], { sub: row ? `${cfg.title} · ${row.value}` : cfg.title });
  }
}

/* The switches that decide whether a list is enforced, and what happens to a matching call: one narrow sheet. */
async function secEnforcement(kind, cfg, editable, onSaved) {
  const t = await secTargets();
  const body = h("div", { class: "form" });
  let onSel, actSel;
  const close = drawer("Enforcement", body, editable ? [h("button", { class: "btn primary", type: "button", onclick: busy(() => saveGlobal()) }, "Save changes")] : [],
    { sub: `${cfg.title}: whether it screens calls, and what happens to a call that matches.` });
  async function paint() {
    const d = await GET(`security/policy/${kind}`);
    onSaved?.(d);
    onSel = h("select", { "aria-label": "Screening", disabled: !editable },
      h("option", { value: "1", selected: d.global.on }, "Enforced for every customer"), h("option", { value: "0", selected: !d.global.on }, "Not enforced"));
    actSel = h("select", { "aria-label": "Action", disabled: !editable }, SEC_ACTIONS.map(([k, l]) => h("option", { value: k, selected: d.global.action === k }, l)));
    body.replaceChildren(
      secSect("Every customer"),
      h("label", { class: "field" }, h("span", {}, "Screening"), onSel, h("small", {}, "Not enforced keeps the list stored without screening any call.")),
      h("label", { class: "field" }, h("span", {}, "When a call matches"), actSel,
        h("small", {}, "A random caller ID comes from the Random Caller ID Pool numbers that have no named pool.")),
      secSect("Plan and customer overrides",
        ...(editable ? [h("button", { class: "btn xs", type: "button", onclick: () => addOverride() }, icon("plus"), "Add override")] : [])),
      h("p", { class: "muted small wide sec-np" }, "A customer override wins over its plan's; a plan override wins over the switch above."),
      h("div", { class: "field wide" }, table([
        { key: "name", label: "Applies to", plain: true, cls: "wrap", render: (r) => h("span", { class: "sec-ov-who" },
          h("span", { class: "badge " + (r.scope === "customer" ? "info" : "nodot") }, r.scope === "customer" ? "Customer" : "Plan"), h("b", {}, r.name || `#${r.scope_id}`)) },
        { key: "change", label: "Changes", cls: "wrap", render: (r) => h("span", { class: "sec-ov-what" },
          r.on === null ? h("span", { class: "sec-faint" }, "Screening as above") : secEnabled(r.on, "Enforced", "Not enforced"),
          h("small", {}, r.action ? secActionLabel(r.action) : "Action as above")) },
      ], d.overrides, {
        emptyTitle: "No overrides", emptyText: "Every plan and customer follows the switch above.",
        actions: editable ? [{ label: "Remove", icon: "l-trash", tone: "crit", run: busy(async (r) => {
          if (!await confirmBox("Remove this override?", `${r.name || "#" + r.scope_id} goes back to following the switch above.`, "Remove", true)) return;
          await run(() => api("DELETE", `security/policy/${kind}/${r.scope}/${r.scope_id}`), "Override removed.");
          paint();
        }) }] : null,
      })));
  }
  async function saveGlobal() {
    await run(() => api("PUT", `security/policy/${kind}`, { scope: "global", on: onSel.value === "1", action: actSel.value }), "Screening saved.");
    close();
    onSaved?.(await GET(`security/policy/${kind}`));
  }
  function addOverride() {
    const scope = h("select", { "aria-label": "Applies to" }, h("option", { value: "plan" }, "A plan"), h("option", { value: "customer" }, "A customer"));
    const target = h("select", { "aria-label": "Plan or customer" });
    const fill = () => target.replaceChildren(...(scope.value === "plan" ? t.plans : t.customers).map((i) => h("option", { value: i.id }, i.name)));
    scope.onchange = fill; fill();
    const on = h("select", { "aria-label": "Screening" }, h("option", { value: "" }, "Same as above"), h("option", { value: "1" }, "Enforced"), h("option", { value: "0" }, "Not enforced"));
    const act = h("select", { "aria-label": "When a call matches" }, h("option", { value: "" }, "Same as above"), SEC_ACTIONS.map(([k, l]) => h("option", { value: k }, l)));
    const c2 = drawer("Add override", h("div", { class: "form" },
      secSect("Who"),
      h("label", { class: "field wide" }, h("span", {}, "Applies to"), scope, h("small", {}, "A customer override wins over its plan's.")),
      h("label", { class: "field wide" }, h("span", {}, "Plan or customer"), picker(target, { label: "Plan or customer", placeholder: "Choose…" }), h("small", {}, "Only this plan or customer changes. Everyone else keeps the switch above.")),
      secSect("What changes"),
      h("label", { class: "field wide" }, h("span", {}, "Screening"), on),
      h("label", { class: "field wide" }, h("span", {}, "When a call matches"), act, h("small", {}, "Leave both on Same as above and nothing changes, so nothing is saved."))), [
      h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
        if (!target.value) { c2.error("Pick a plan or a customer."); return; }
        if (on.value === "" && act.value === "") { c2.error("Choose Enforced or Not enforced, or an action. An override that changes nothing is not saved."); return; }
        await run(() => api("PUT", `security/policy/${kind}`, { scope: scope.value, scope_id: Number(target.value), on: on.value === "" ? null : on.value === "1", action: act.value || null }), "Override saved.");
        c2(); paint();
      }) }, "Create")], { sub: cfg.title });
  }
  try { await paint(); } catch (e) { body.replaceChildren(stateFailed(e, paint)); }
}

async function pageCidBlock(root) { await secListPage(root, "callerid-block"); }
async function pageCidAllow(root) { await secListPage(root, "callerid-allow"); }
async function pageCallingBlock(root) { await secListPage(root, "calling-block"); }
async function pageNpaAllow(root) { await secListPage(root, "npanxx-allow"); }
async function pageNpaBlock(root) { await secListPage(root, "npanxx-block"); }

/* ------------------------------------------------------------------ Random Caller ID Pool */

const secStir = (r) => r.stir_attest
  ? h("span", { class: "badge ok", title: `The switch can sign calls from this number with attestation ${r.stir_attest}` }, `Signable · ${r.stir_attest}`)
  : h("span", { class: "badge nodot", title: "Not on the STIR/SHAKEN number list: calls presenting it go out unsigned" }, "Unsigned");

async function pageCidPool(root) {
  const editable = can("security", "edit");
  const path = "security/lists/pool";
  const poolId = hashParam("pool_id") || "";
  const pools = await GET("security/pool-options");
  secHead([["info", "Substitution pool"], ["nodot", "Not a blocklist", "Nothing in the call path blocks on this list. To block a caller ID, use the Caller ID Blocklist."]]);
  let reloadRef = () => {};
  const importBtn = editable ? h("button", { class: "btn", type: "button", onclick: () => secImport({ path, name: "caller-id-pool", title: "Import numbers", reload: () => reloadRef(),
    columns: ["number", "type", "pool", "description", "status"], example: ["19995551212", "toll_free", "", "Example number", "active"],
    help: "type is toll_free or local. pool is the name of a Caller ID Pool, or empty for the global list." }) }, icon("l-upload"), "Import CSV") : null;
  const remove = async (r, reload) => {
    if (!await confirmBox(`Delete ${r.value}?`, "The number is removed from caller-ID substitution.", "Delete", true, {
      impact: [r.pool_name ? `Pool ${r.pool_name} loses one number` : "The global list the random caller-ID actions draw from loses one number",
        "Calls that would have presented it present another number from the pool",
        "If it was the last usable number, calls that need one are refused"] })) return;
    if (await run(() => api("DELETE", `${path}/${r.id}`), "Number deleted.").catch(() => SEC_REFUSED) === SEC_REFUSED) return;
    reload();
  };
  const load = await listPage(root, {
    path, screen: "security", newLabel: "Create", columnsKey: "sec-pool",
    intro: "Numbers the switch may present as the outbound caller ID. A number with no pool serves the random caller-ID actions of the security lists; a number in a named pool serves the plans and customers using that pool.",
    searchHint: "Search number, description, pool",
    facets: [{ label: "Usable", group: "Status", params: { chip: "usable" } }, { label: "Disabled", group: "Status", params: { chip: "inactive" } },
      { label: "Toll-free", group: "Type", params: { chip: "toll_free" } }, { label: "Local", group: "Type", params: { chip: "local" } },
      { label: "Signable", group: "STIR/SHAKEN", params: { chip: "stir" } }],
    filters: [{ name: "pool_id", label: "Any pool", options: [["none", "Global (random actions)"], ...pools.map((p) => [String(p.id), p.pool_name])] }],
    kpis: (res) => {
      const sm = res.summary;
      return [
        { label: "Numbers", value: secInt(sm.numbers), sub: "in pool" },
        { label: "Usable", value: secInt(sm.usable), sub: "status enabled", tone: sm.usable > 0 ? "ok" : "warn" },
        { label: "Toll-free", value: secInt(sm.toll_free), sub: "type toll_free" },
        { label: "Local", value: secInt(sm.local), sub: "type local" },
        { label: "STIR signable", value: secInt(sm.stir_eligible), sub: "on the STIR/SHAKEN list", tone: sm.stir_eligible > 0 ? "ok" : "" },
      ];
    },
    columns: [
      { key: "value", label: "Number", render: (r) => r.value },
      { key: "type", label: "Type", render: (r) => r.type === "toll_free" ? "Toll-free" : r.type === "local" ? "Local" : secDash() },
      { key: "pool", label: "Pool", render: (r) => r.pool_name ? h("span", { class: "badge info" }, r.pool_name) : h("span", { class: "badge nodot" }, "Global") },
      { key: "stir", label: "STIR/SHAKEN", render: secStir },
      { key: "description", label: "Description", render: (r) => r.description || secDash() },
      { key: "status", label: "Status", render: (r) => secEnabled(r.status, "In pool", "Excluded") },
    ],
    onNew: (reload) => edit(null, reload),
    onRow: editable ? (r, reload) => edit(r, reload) : null,
    rowMenu: editable ? (r, reload) => [{ label: "Edit", icon: "l-edit", onSelect: () => edit(r, reload) },
      { label: "Delete", icon: "l-trash", destructive: true, onSelect: () => remove(r, reload) }] : null,
    batch: { fields: [{ name: "status", label: "In pool", type: "select", options: [["1", "In pool"], ["0", "Excluded"]] }], delete: true,
      deleteText: "The selected numbers are removed from caller-ID substitution. This cannot be undone." },
    extraButtons: () => [importBtn],
    emptyTitle: "The pool is empty", emptyText: "No numbers are available for caller-ID substitution. A random caller-ID action with an empty pool refuses the call.",
  });
  reloadRef = load;

  function edit(row, reload) {
    const f = form([
      { type: "heading", name: "_h1", label: "Number" },
      { name: "value", label: "Number", required: true, placeholder: "19995551212", help: "Presented as the outbound caller ID when it is drawn from this pool. 3 to 20 digits." },
      { name: "type", label: "Type", type: "select", required: true, options: [["toll_free", "Toll-free"], ["local", "Local"]], help: "Decides which random action can draw it." },
      { name: "description", label: "Description", help: "For your team: where the number came from. Shown in the table and the export." },
      { type: "heading", name: "_h2", label: "Use" },
      { name: "pool_id", label: "Caller ID pool", type: "select", search: true, options: [["", "Global (random actions)"], ...pools.map((p) => [p.id, p.pool_name])],
        help: "Global keeps it available to the random caller-ID actions of the security lists. A named pool makes it presentable by the plans and customers using that pool instead." },
      { name: "status", label: "In pool", type: "select", options: [["1", "In pool"], ["0", "Excluded"]], help: "An excluded number is kept but never drawn." },
    ], row ? { ...row, pool_id: row.pool_id ?? "", status: String(row.status) } : { type: "toll_free", status: "1", pool_id: poolId && poolId !== "none" ? poolId : "" });
    const save = h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      const v = f.read();
      const b = { value: v.value, type: v.type, pool_id: v.pool_id === "" ? null : Number(v.pool_id), description: v.description, status: Number(v.status) };
      await run(() => (row ? api("PATCH", `${path}/${row.id}`, b) : api("POST", path, b)), row ? "Number saved." : "Number added.");
      close(); reload();
    }) }, row ? "Save changes" : "Create");
    const close = drawer(row ? "Edit number" : "New number", f.el, [save], { sub: row ? `Random Caller ID Pool · ${row.value}` : "Random Caller ID Pool" });
  }
}

/* ------------------------------------------------------------------ Caller ID Pools */

async function pageCidPools(root) {
  const editable = can("security", "edit");
  secHead([["info", "Outbound presentation"]]);
  const remove = async (r, reload) => {
    const users = Number(r.plan_count) + Number(r.customer_count);
    if (!await confirmBox(`Delete ${r.pool_name}?`, users || r.total_callerids ? "The server refuses while plans or customers present from it, or while it holds numbers. Disabling keeps it." : "The pool is removed. This cannot be undone.", "Delete", true, {
      impact: [`${secPlural(users, "plan or customer", "plans and customers")} present from it`, `${secPlural(r.total_callerids, "number")} belong to it`],
      phrase: r.pool_name })) return;
    // a refusal is already shown by run(); keep the row and stop here
    if (await run(() => api("DELETE", `security/pools/${r.id}`), "Pool deleted.").catch(() => SEC_REFUSED) === SEC_REFUSED) return;
    reload();
  };
  await listPage(root, {
    path: "security/pools", screen: "security", newLabel: "Create", columnsKey: "sec-pools",
    intro: "Named sets of caller IDs a plan or customer may present from. Numbers with no pool stay in the global list the random caller-ID actions use.",
    searchHint: "Search pools",
    facets: [{ label: "Enabled", group: "Status", params: { chip: "enabled" } }, { label: "Disabled", group: "Status", params: { chip: "disabled" } }, { label: "Unused", group: "Use", params: { chip: "unused" } }],
    kpis: (res) => {
      const sm = res.summary || {};
      return [
        { label: "Pools", value: secInt(sm.pools), sub: `${secInt(sm.enabled)} enabled` },
        { label: "Numbers", value: secInt(sm.numbers), sub: "in named pools" },
        { label: "STIR signable", value: secInt(sm.stir_eligible), sub: "on the STIR/SHAKEN list", tone: sm.stir_eligible > 0 ? "ok" : "" },
        { label: "In use", value: secInt(sm.in_use), sub: "by a plan or customer" },
      ];
    },
    columns: [
      { key: "pool_name", label: "Pool", render: (r) => r.pool_name },
      { key: "active", label: "Active", num: true, render: (r) => h("a", { href: `#/cid-pool?pool_id=${r.id}`, title: "Open this pool's numbers" }, secInt(r.active_callerids)) },
      { key: "numbers", label: "Numbers", num: true, render: (r) => secInt(r.total_callerids) },
      { key: "stir", label: "STIR eligible", num: true, render: (r) => secInt(r.stir_eligible) },
      { key: "stir_no", label: "Ineligible", num: true, render: (r) => secInt(Math.max(0, Number(r.total_callerids) - Number(r.stir_eligible))) },
      { key: "plans", label: "Plans", num: true, render: (r) => secInt(r.plan_count) },
      { key: "customers", label: "Customers", num: true, render: (r) => secInt(r.customer_count) },
      { key: "description", label: "Description", render: (r) => r.description || secDash() },
      { key: "status", label: "Status", render: (r) => secEnabled(r.status, "Active", "Disabled") },
    ],
    onNew: (reload) => edit(null, reload),
    onRow: editable ? (r, reload) => edit(r, reload) : null,
    rowMenu: (r, reload) => [editable ? { label: "Edit", icon: "l-edit", onSelect: () => edit(r, reload) } : null,
      { label: "Open numbers", icon: "l-list", onSelect: () => { location.hash = `#/cid-pool?pool_id=${r.id}`; } },
      editable ? { label: "Delete", icon: "l-trash", destructive: true, onSelect: () => remove(r, reload) } : null],
    emptyTitle: "No caller ID pools", emptyText: "A plan or customer can only present from a pool once one exists and holds at least one number.",
  });
  async function edit(row, reload) {
    const full = row ? await GET(`security/pools/${row.id}`) : { status: 1, plan_ids: [], customer_ids: [] };
    const t = await secTargets();
    const f = form([
      { type: "heading", name: "_h1", label: "Pool" },
      { name: "pool_name", label: "Pool name", required: true, placeholder: "US Local Pool", help: "What an operator selects by. Must be unique." },
      { name: "description", label: "Description", help: "What the pool is for. Only staff see it." },
      { name: "status", label: "Status", type: "select", options: [["1", "Active"], ["0", "Disabled"]],
        help: "A disabled pool cannot be presented from. Disabling one that a plan or customer presents from is refused: every one of their calls would be refused." },
    ], { ...full, status: String(full.status) });
    const plans = secChecklist("Plans", t.plans, full.plan_ids, "Every customer on these plans, unless the customer has a pool of its own.");
    const custs = secChecklist("Customers", t.customers, full.customer_ids, "These customers, whatever their plan.");
    const save = h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      const v = f.read();
      const b = { pool_name: v.pool_name, description: v.description, status: Number(v.status), plan_ids: plans.ids(), customer_ids: custs.ids() };
      await run(() => (row ? api("PATCH", `security/pools/${row.id}`, b) : api("POST", "security/pools", b)), row ? "Pool saved." : "Pool added.");
      close(); reload();
    }) }, row ? "Save changes" : "Create");
    const close = drawer(row ? "Edit pool" : "New pool", h("div", {}, f.el,
      h("div", { class: "form" }, secSect("Presented by"),
        h("p", { class: "muted small wide sec-np" }, "Calls from these plans and customers present a random number from this pool. A customer's pool wins over its plan's."),
        plans.el, custs.el)), [save], { sub: row ? row.pool_name : "Caller ID Pools" });
  }
}

/* ------------------------------------------------------------------ Security Groups */

const SEC_GROUPS = {
  "callerid-block": { title: "Caller ID Blocklist Groups", list: "cid-blocklist", listTitle: "Caller ID Blocklist" },
  "callerid-allow": { title: "Caller ID Allowlist Groups", list: "cid-allowlist", listTitle: "Caller ID Allowlist" },
  "calling-block": { title: "Calling Number Blocklist Groups", list: "calling-blocklist", listTitle: "Calling Number Blocklist" },
  "npanxx-allow": { title: "NPA-NXX Allowlist Groups", list: "npanxx-allowlist", listTitle: "NPA-NXX Allowlist" },
  "npanxx-block": { title: "NPA-NXX Blocklist Groups", list: "npanxx-blocklist", listTitle: "NPA-NXX Blocklist" },
};

async function secGroupPage(root, kind) {
  const cfg = SEC_GROUPS[kind];
  const editable = can("security", "edit");
  secHead([["info", "Bound to plans and customers"], ["nodot", "No effect until a plan uses it"]]);
  const remove = async (r, reload) => {
    if (!await confirmBox(`Delete ${r.group_name}?`, "The group is removed. Its entries stay on the list, ungrouped. This cannot be undone.", "Delete", true, {
      impact: [`${secPlural(r.member_count, "entry", "entries")} become ungrouped and apply to every customer`,
        `${secPlural(r.plan_count, "plan")} and ${secPlural(r.customer_count, "customer")} lose this group`],
      phrase: r.group_name })) return;
    // a refusal is already shown by run(); keep the row and stop here
    if (await run(() => api("DELETE", `security/groups/${kind}/${r.id}`), "Group deleted.").catch(() => SEC_REFUSED) === SEC_REFUSED) return;
    reload();
  };
  await listPage(root, {
    path: `security/groups/${kind}`, screen: "security", newLabel: "Create", columnsKey: `sec-grp-${kind}`,
    intro: "Groups are attached to plans and customers. Entries join a group from the security list screen; deleting a group detaches it from every plan and customer that uses it. With no group attached, only entries that are in no group apply.",
    searchHint: "Search groups",
    facets: [{ label: "Enforced", group: "Status", params: { chip: "enforced" } }, { label: "Not enforced", group: "Status", params: { chip: "inactive" } }, { label: "Empty", group: "Members", params: { chip: "empty" } }],
    kpis: (res) => {
      const sm = res.summary;
      return [
        { label: "Groups", value: secInt(sm.groups), sub: `${secInt(sm.enabled)} enabled` },
        { label: "Entries held", value: secInt(sm.entries), sub: "across all groups" },
        { label: "Empty groups", value: secInt(sm.empty), sub: "no entries", tone: sm.empty > 0 ? "warn" : "" },
        { label: "Not enforced", value: secInt(sm.groups - sm.enabled), sub: "status disabled", tone: sm.groups - sm.enabled > 0 ? "warn" : "" },
      ];
    },
    columns: [
      { key: "group_name", label: "Group", render: (r) => r.group_name },
      { key: "description", label: "Description", render: (r) => r.description || secDash() },
      { key: "members", label: "Members", num: true, render: (r) => h("a", { href: `#/${cfg.list}?group_id=${r.id}`, title: "Open these entries" }, secInt(r.member_count)) },
      { key: "plans", label: "Plans", num: true, render: (r) => secInt(r.plan_count) },
      { key: "customers", label: "Customers", num: true, render: (r) => secInt(r.customer_count) },
      { key: "status", label: "Status", render: (r) => secEnabled(r.status) },
      { key: "created_at", label: "Created", hideBelow: "lg", render: (r) => fmtTime(r.created_at) },
    ],
    onNew: (reload) => edit(null, reload),
    onRow: editable ? (r, reload) => edit(r, reload) : null,
    rowMenu: (r, reload) => [editable ? { label: "Edit", icon: "l-edit", onSelect: () => edit(r, reload) } : null,
      { label: "Open entries", icon: "l-list", onSelect: () => { location.hash = `#/${cfg.list}?group_id=${r.id}`; } },
      editable ? { label: "Delete", icon: "l-trash", destructive: true, onSelect: () => remove(r, reload) } : null],
    emptyTitle: "No groups", emptyText: "Create a group, then assign entries to it from the security list screen.",
  });
  async function edit(row, reload) {
    const full = row ? await GET(`security/groups/${kind}/${row.id}`) : { status: 1, plan_ids: [], customer_ids: [] };
    const t = await secTargets();
    const f = form([
      { type: "heading", name: "_h1", label: "Group" },
      { name: "group_name", label: "Group name", required: true, help: `Must be unique among the ${cfg.title.toLowerCase()}.` },
      { name: "description", label: "Description", help: "Who the group is for. Only staff see it." },
      { name: "status", label: "Status", type: "select", options: [["1", "Active"], ["0", "Inactive"]], help: "Entries in an inactive group are never enforced." },
    ], { ...full, status: String(full.status) });
    const plans = secChecklist("Plans", t.plans, full.plan_ids, "Every customer on these plans.");
    const custs = secChecklist("Customers", t.customers, full.customer_ids, "These customers, whatever their plan.");
    const save = h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
      const v = f.read();
      const b = { group_name: v.group_name, description: v.description, status: Number(v.status), plan_ids: plans.ids(), customer_ids: custs.ids() };
      await run(() => (row ? api("PATCH", `security/groups/${kind}/${row.id}`, b) : api("POST", `security/groups/${kind}`, b)), row ? "Group saved." : "Group added.");
      close(); reload();
    }) }, row ? "Save changes" : "Create");
    const close = drawer(row ? "Edit group" : "New group", h("div", {}, f.el,
      h("div", { class: "form" }, secSect("Applies to"),
        h("p", { class: "muted small wide sec-np" }, "A customer's groups win over its plan's. Leave both empty to keep the group stored without effect."),
        plans.el, custs.el)), [save], { sub: row ? `${cfg.listTitle} · ${row.group_name}` : cfg.listTitle });
  }
}

async function pageGrpCidBlock(root) { await secGroupPage(root, "callerid-block"); }
async function pageGrpCidAllow(root) { await secGroupPage(root, "callerid-allow"); }
async function pageGrpCallingBlock(root) { await secGroupPage(root, "calling-block"); }
async function pageGrpNpaAllow(root) { await secGroupPage(root, "npanxx-allow"); }
async function pageGrpNpaBlock(root) { await secGroupPage(root, "npanxx-block"); }

/* ------------------------------------------------------------------ Account Security */

const SEC_ACTOR = { admin: "Staff", customer: "Customer", reseller: "Reseller", app: "App user" };
const SEC_EVENT = {
  login_success: "Login", login_failed: "Failed login", logout: "Logout", session_revoked: "Session ended by admin",
  admin_forced_logout: "All sessions ended by admin", new_device: "New device", ip_changed: "New IP address", signup: "Signup",
};
const secEventLabel = (t) => (t ? SEC_EVENT[t] || t.replace(/_/g, " ") : "—");
const secFp = (id) => (id ? String(id).slice(0, 8) : "—");
const secActorLabel = (t) => (SEC_ACTOR[t] || "Staff").toLowerCase();
const secActHref = (f) => "#/acct-activity?" + new URLSearchParams(f || {}).toString();
const secIPOff = ["nodot", "IP lookups off", "No IP information provider is set up, so location, ISP and ASN stay blank."];

async function pageAcctSecurity(root) {
  secHead([["info", "Admin only"], secIPOff],
    `Signups, logins and sessions across every staff, customer, reseller and app account. Counts are for today (${ZONE || "UTC"}), computed by the database over the whole platform. Each tile opens the list it was counted from.`);
  const d = await GET("security/overview");
  const box = h("div");
  root.replaceChildren(h("div", { class: "sec" },
    h("div", { class: "kgrid kstrip" },
      ktile("New signups", secInt(d.today.signups), { sub: "today", href: "#/customers", hint: "Open the customers list" }),
      ktile("Successful logins", secInt(d.today.logins), { sub: "today", tone: "ok", href: secActHref(d.filters.logins) }),
      ktile("Failed logins", secInt(d.today.failed_logins), { sub: "today", tone: d.today.failed_logins > 0 ? "warn" : "", href: secActHref(d.filters.failed_logins) }),
      ktile("New devices", secInt(d.today.new_devices), { sub: "today", href: secActHref(d.filters.new_devices) }),
      ktile("IP changes", secInt(d.today.ip_changes), { sub: "today", href: secActHref(d.filters.ip_changes) }),
      ktile("Active sessions", secInt(d.sessions.active), { sub: "right now", tone: "ok", href: "#/acct-devices?status=active" }),
      ktile("Revoked sessions", secInt(d.sessions.revoked), { sub: "all time", href: "#/acct-devices?status=revoked" })),
    h("div", { class: "card" },
      h("div", { class: "card-head" }, h("h2", {}, "Where to go next")),
      h("div", { class: "sec-next" },
        h("a", { class: "sec-next-i", href: "#/acct-activity" }, h("b", {}, "Activity log"), h("span", { class: "muted" }, "Every login, failed login, new device and address change, filtered and paged in the database. Read-only: an audit record a request can change is not an audit record.")),
        h("a", { class: "sec-next-i", href: "#/acct-devices" }, h("b", {}, "Login devices"), h("span", { class: "muted" }, "Who is signed in, on what, from where. Logging a session out is final: its next request is refused.")),
        h("a", { class: "sec-next-i", href: "#/customers" }, h("b", {}, "A customer's sessions"), h("span", { class: "muted" }, "Open the customer and use its Security tab, or search the login devices by the customer's email.")))),
    h("div", { class: "sec-sect" }, h("h2", {}, "Active sessions"), h("span", { class: "muted" }, "Signed-in staff, customers, resellers and app users, newest first.")),
    box));
  await secDevices(box, { fixedStatus: true, params: { status: "active" } });
}

/* secScope: the hash narrows a list to one account, IP or device (pivot links). Returns the params, a head badge
   and a "Show everyone" button that opens the same page without them. */
function secScope(page, keys) {
  const scope = Object.fromEntries(keys.map((k) => [k, hashParam(k) || ""]).filter(([, v]) => v));
  const label = scope.user_id ? `Account #${scope.user_id}` : scope.ip ? `IP ${scope.ip}` : scope.device_id ? `Device ${secFp(scope.device_id)}…` : "";
  return {
    params: scope,
    badge: label ? ["info", label, "Narrowed by the link you followed"] : null,
    button: label ? h("a", { class: "btn ghost", href: `#/${page}` }, "Show everyone") : null,
  };
}

async function pageAcctActivity(root) {
  const scope = secScope("acct-activity", ["user_id", "ip", "device_id"]);
  secHead([["info", "Admin only"], ["ok", "Read-only"], secIPOff, scope.badge].filter(Boolean),
    "Logins, failed logins, devices, address changes and ended sessions, by the account they happened to. Filtering and paging run in the database; every filter combines with the others.");
  await listPage(root, {
    path: "security/activity", screen: "security", columnsKey: "sec-activity",
    searchHint: "User, email, IP or device id",
    params: scope.params,
    dateRange: { from: "from", to: "to" },
    filters: [
      { name: "event_type", label: "Any event", options: Object.entries(SEC_EVENT) },
      { name: "event_category", label: "Any category", options: [["auth", "auth"], ["security", "security"]] },
      { name: "actor_type", label: "Any account", options: [["admin", "Staff"], ["customer", "Customer"], ["reseller", "Reseller"], ["app", "App user"]] },
      { name: "success", label: "Any result", options: [["1", "Success"], ["0", "Failure"]] },
    ],
    extraButtons: () => [scope.button],
    columns: [
      { key: "created_at", label: "Time", render: (r) => fmtTime(r.created_at) },
      { key: "user", label: "User", render: (r) => r.user_id ? h("span", {}, r.username || `#${r.user_id}`, h("small", { class: "sec-sub" }, secActorLabel(r.actor_type))) : h("span", { class: "sec-faint", title: "A failed login against an identifier that matched no account" }, r.username ? `${r.username} (unknown)` : "unknown") },
      { key: "actor", label: "Done by", render: (r) => r.actor_username ? r.actor_username : h("span", { class: "sec-faint" }, "self") },
      { key: "event", label: "Event", render: (r) => secEventLabel(r.event_type) },
      { key: "category", label: "Category", render: (r) => h("span", { class: "badge " + (r.event_category === "security" ? "warn" : "info") }, r.event_category) },
      { key: "ip", label: "IP", cls: "mono", render: (r) => r.ip_address || secDash() },
      { key: "location", label: "Location", hideBelow: "xl", render: () => secDash() },
      { key: "device", label: "Device", cls: "mono", render: (r) => r.device_id ? secFp(r.device_id) + "…" : secDash() },
      { key: "browser", label: "Browser", hideBelow: "lg", render: (r) => [r.browser, r.os].filter(Boolean).join(" · ") || secDash() },
      { key: "result", label: "Result", render: (r) => h("span", { class: "badge " + (r.success ? "ok" : "err") }, r.success ? "Success" : "Failure") },
    ],
    onRow: (r) => detail(r),
    footNote: `Times shown in ${secTZ()}.`,
    emptyTitle: "No activity yet", emptyText: "Logins, failures and device changes appear here as they happen.",
  });

  function detail(r) {
    const row = (k, v) => [h("dt", {}, k), h("dd", {}, v || secDash())];
    const go = (fl) => () => { location.hash = secActHref(fl); };
    const ok = h("span", { class: "badge " + (r.success ? "ok" : "err") }, r.success ? "Success" : "Failure");
    drawer(secEventLabel(r.event_type), h("div", {},
      secSect("Who"),
      h("dl", { class: "facts" },
        row("Account", r.user_id ? `${r.username} (#${r.user_id}, ${secActorLabel(r.actor_type)})` : `${r.username || "unknown"} (no matching account)`),
        row("Done by", r.actor_username || "the account itself"), row("Time", h("span", { class: "mono" }, fmtTime(r.created_at))), row("Detail", r.detail)),
      secSect("Where"),
      h("dl", { class: "facts" }, row("IP address", r.ip_address ? h("span", { class: "mono" }, r.ip_address) : ""), row("Location", h("span", { class: "sec-faint" }, "IP lookups are off")),
        row("Route", r.route ? h("span", { class: "mono" }, r.route) : "")),
      secSect("What with"),
      h("dl", { class: "facts" }, row("Browser", r.browser), row("Operating system", r.os), row("Device type", r.device_type),
        row("Device id", r.device_id ? h("span", { class: "mono", title: "Derived from the browser. It authenticates nothing." }, secFp(r.device_id) + "…") : ""),
        row("User agent", r.user_agent ? h("span", { class: "mono sec-break" }, r.user_agent) : "")),
      h("div", { class: "sec-btns" },
        r.ip_address ? h("button", { class: "btn small", type: "button", onclick: go({ ip: r.ip_address }) }, "Everything from this IP") : null,
        r.device_id ? h("button", { class: "btn small", type: "button", onclick: go({ device_id: r.device_id }) }, "Everything from this device") : null,
        r.user_id ? h("button", { class: "btn small", type: "button", onclick: go({ user_id: r.user_id, actor_type: r.actor_type }) }, "Everything for this account") : null)),
    [], { sub: `${r.event_type} · ${fmtTime(r.created_at)}`, status: ok });
  }
}

async function pageAcctDevices(root) {
  const scope = secScope("acct-devices", ["user_id"]);
  if (scope.params.user_id && hashParam("actor_type")) scope.params.actor_type = hashParam("actor_type");
  secHead([["info", "Admin only"], ["warn", "Logging out takes effect immediately"], scope.badge].filter(Boolean),
    "Every staff, customer, reseller and app session the registry knows about. A logged-out session is refused on its next request. Ended rows are kept, so the record of who ended what survives.");
  await secDevices(root, { params: scope.params,
    head: [scope.button, h("a", { class: "btn ghost", href: "#/acct-security" }, icon("l-back"), "Security dashboard")] });
}

/* secDevices: the sessions list (kit listPage): status filter, search, Logout / All per row, Rows pager.
   o: {params (account scope, or status for the overview card), fixedStatus (no status filter), head (head buttons; only when el is the page)}.
   On the page, a link's ?status= preselects the kit filter (the kit reads the hash). */
async function secDevices(el, o = {}) {
  const editable = can("security", "edit");
  let load = () => {};
  const logout = async (r) => {
    if (!await confirmBox("Logout this device?", `${r.username} is signed out of this session on its next request.`, "Logout", true, {
      impact: [`${r.role}: ${r.username}`, `${r.browser || "Unknown browser"}${r.os ? " on " + r.os : ""} · ${r.last_ip || r.ip_address || "no address"}`, "Their other sessions stay signed in"] })) return;
    if (await run(() => api("POST", `security/sessions/${r.id}/revoke`, {}), "Session ended.").catch(() => SEC_REFUSED) === SEC_REFUSED) return;
    load();
  };
  const logoutAll = async (r) => {
    if (!await confirmBox("Log out all devices?", `Every signed-in device of ${r.username} is refused on its next request. Your own session stays.`, "Log out all", true, {
      impact: [`${r.role}: ${r.username}`, "Every active session of this account ends", "They sign in again to continue"] })) return;
    const x = await run(() => api("POST", "security/sessions/revoke-all", { actor_type: r.actor_type, user_id: r.user_id })).catch(() => SEC_REFUSED);
    if (x === SEC_REFUSED) return;
    toast(`${secPlural(x.ended, "session")} ended.`); load();
  };
  load = await listPage(el, {
    path: "security/sessions", screen: "security", columnsKey: "sec-devices",
    searchHint: "User, email, IP, browser…",
    params: o.params || {},
    filters: o.fixedStatus ? null : [{ name: "status", label: "Any status", options: [["active", "Active"], ["revoked", "Revoked"], ["expired", "Expired"]] }],
    extraButtons: o.head ? () => o.head : null,
    columns: [
      { key: "user", label: "User", plain: true, render: (r) => h("div", {}, h("a", { href: secActHref({ user_id: r.user_id, actor_type: r.actor_type }), title: "This account's activity" }, r.username || `#${r.user_id}`),
        h("small", { class: "sec-sub" }, r.role, r.current ? " · this session" : "")) },
      { key: "device", label: "Device", render: (r) => h("div", { title: "Derived from the browser. It authenticates nothing." }, h("span", { class: "mono" }, secFp(r.device_id)), h("small", { class: "sec-sub" }, r.device_type || "")) },
      { key: "browser", label: "Browser", render: (r) => r.browser || secDash() },
      { key: "os", label: "OS", render: (r) => r.os || secDash() },
      { key: "ip", label: "IP", cls: "mono", render: (r) => h("span", { title: r.last_ip && r.last_ip !== r.ip_address ? `Signed in from ${r.ip_address}; last seen from ${r.last_ip}` : null }, r.last_ip || r.ip_address || "—") },
      { key: "location", label: "Location", hideBelow: "xl", render: () => secDash() },
      { key: "created_at", label: "First seen", render: (r) => fmtTime(r.created_at) },
      { key: "last_seen_at", label: "Last active", render: (r) => fmtTime(r.last_seen_at) },
      { key: "status", label: "Status", render: (r) => h("span", { class: "badge " + (r.status === "active" ? "ok" : r.status === "revoked" ? "err" : ""),
        title: r.status === "revoked" ? `Ended ${fmtTime(r.revoked_at)}${r.revoked_by_username ? " by " + r.revoked_by_username : ""}${r.revoked_reason ? " (" + r.revoked_reason + ")" : ""}`
          : r.status === "expired" ? "Signed out or idle past its expiry" : "Allowed to act on its next request" },
        r.status === "active" ? "Active" : r.status === "revoked" ? "Revoked" : "Expired") },
    ],
    actions: editable ? (r) => [
      { label: "Logout", icon: "l-power", tone: "crit", disabled: r.status !== "active" || r.current,
        title: r.current ? "This is your own session" : r.status === "active" ? "End this session" : "This session has already ended", run: (x) => logout(x) },
      { label: "All", icon: "l-list", title: "End every session of this account", run: (x) => logoutAll(x) },
    ] : null,
    footNote: `Times shown in ${secTZ()}.`,
    emptyTitle: "No login sessions", emptyText: "Sessions appear here from the first login after the registry was installed.",
  });
}

/* ------------------------------------------------------------------ Reports: Failed Calls, Blocked Calls */

const SEC_CAUSE = { 1: "Unallocated number", 16: "Normal clearing", 17: "User busy", 18: "No user responding", 19: "No answer", 21: "Call rejected",
  27: "Destination out of order", 28: "Invalid number format", 31: "Normal, unspecified", 34: "No circuit available", 38: "Network out of order",
  41: "Temporary failure", 42: "Switching equipment congestion", 58: "Bearer capability not available", 88: "Incompatible destination", 102: "Recovery on timer expiry" };
const SEC_BLOCKED_BY = { callerid_blocklist: "Caller ID Blocklist", callerid_allowlist: "Caller ID Allowlist", calling_number_blocklist: "Calling Number Blocklist",
  npanxx_blocklist: "NPA-NXX Blocklist", npanxx_allowlist: "NPA-NXX Allowlist", callerid_pool_empty: "Caller ID pool empty",
  customer_number_rule: "Customer number rule", account_expired: "Account expired", number_suspended: "Number suspended",
  stir_attestation: "Caller ID not at A or B", stir_verification: "Signature check failed", other: "Other" };
const SEC_DISP = [["answered", "Answered"], ["busy", "Busy"], ["no_answer", "No answer"], ["failed", "Failed"], ["congestion", "Congestion"],
  ["cancel", "Cancelled"], ["no_route", "No route"], ["no_credit", "No credit"], ["blocked", "Blocked"]];
// Reports show the last 7 days until a date range is chosen (the server's default when none is sent).
const SEC_DATES = { from: "from", to: "to" };
/* secCSV: Export on the report pages asks the server for the whole filter as CSV (the kit passes the filter's params). */
const secCSV = (path, file) => async (p) => {
  p.delete("limit"); p.delete("offset"); p.set("format", "csv");
  const res = await fetch(`/api/${path}?${p}`, { credentials: "same-origin" });
  if (!res.ok) { toast("The export could not be made.", true); return; }
  downloadText(file, await res.text());
};

function secDir(v) { return h("span", { class: "badge " + (v === "in" ? "info" : "nodot") }, v === "in" ? "In" : "Out"); }
const secAttest = (r) => r.stir_attest ? h("span", { class: "badge ok", title: `Signed with attestation ${r.stir_attest}` }, `Signed · ${r.stir_attest}`) : h("span", { class: "badge nodot" }, "Unsigned");

async function pageCdrFailed(root) {
  secHead([["info", "Read-only"], ["nodot", "Rating status, not just billing status"]],
    "Every call in the filter with the outcome and hangup cause the switch recorded. Admin view: all customers.");
  const money = !hidePrices();
  const pct = (n, d) => (d ? `${((n / d) * 100).toFixed(1)}% of calls` : "no calls");
  await listPage(root, {
    path: "security/cdr-failed", screen: "security", columnsKey: "sec-cdr-failed",
    searchHint: "Number or SIP user",
    dateRange: SEC_DATES,
    onExport: secCSV("security/cdr-failed", "failed-calls.csv"),
    facets: [{ label: "Answered", group: "Result", params: { result: "answered" } }, { label: "Not answered", group: "Result", params: { result: "not_answered" } },
      { label: "Signed", group: "STIR/SHAKEN", params: { result: "signed" } }, { label: "Unsigned", group: "STIR/SHAKEN", params: { result: "unsigned" } }],
    filters: [{ name: "disposition", label: "Any outcome", options: SEC_DISP }],
    kpis: (res) => {
      const sm = res.summary;
      return [
        { label: "Calls", value: secInt(sm.calls), sub: "in this filter" },
        { label: "Answered", value: secInt(sm.answered), sub: pct(sm.answered, sm.calls), tone: "ok" },
        { label: "Not answered", value: secInt(sm.not_answered), sub: "busy, failed, no answer", tone: sm.not_answered > 0 ? "warn" : "" },
        { label: "Signed", value: secInt(sm.signed), sub: sm.calls ? `${((sm.signed / sm.calls) * 100).toFixed(1)}% STIR/SHAKEN` : "no calls" },
        { label: "Most frequent", value: sm.top_hits ? secInt(sm.top_hits) : "—", sub: sm.top_cause ? sm.top_cause.toLowerCase() : "no failures" },
      ];
    },
    columns: [
      { key: "started_at", label: "Start", render: (r) => fmtTime(r.started_at) },
      { key: "sip_user", label: "SIP user", cls: "mono", render: (r) => r.sip_user || secDash() },
      { key: "clid", label: "Caller ID", cls: "mono", render: (r) => r.clid || secDash() },
      { key: "dst", label: "Destination", cls: "mono", render: (r) => noPlus(r.dst) },
      { key: "direction", label: "Direction", render: (r) => secDir(r.direction) },
      { key: "duration", label: "Duration", num: true, cls: "mono", render: (r) => fmtDur(r.duration) },
      money ? { key: "trunk", label: "Trunk", hideBelow: "lg", render: (r) => r.trunk ? r.trunk + (r.attempts > 1 ? ` (${r.attempts} tries)` : "") : secDash() } : null,
      { key: "plan", label: "Plan", hideBelow: "lg", render: (r) => r.plan_name || secDash() },
      { key: "disposition", label: "Disposition", render: (r) => statusBadge(r.disposition) },
      { key: "stir", label: "STIR/SHAKEN", render: secAttest },
      { key: "cause", label: "Error / Cause", cls: "wrap", render: (r) => {
        const parts = [];
        if (r.sip_code) parts.push(h("span", { class: "badge warn", title: `SIP ${r.sip_code}: the response the far end returned` }, `SIP ${r.sip_code}`));
        if (r.hangup_cause) parts.push(h("span", { class: "badge nodot", title: `Q.850 cause ${r.hangup_cause}${SEC_CAUSE[r.hangup_cause] ? ": " + SEC_CAUSE[r.hangup_cause] : ""}` }, `${r.hangup_cause}${SEC_CAUSE[r.hangup_cause] ? " · " + SEC_CAUSE[r.hangup_cause] : ""}`));
        if (r.reason) parts.push(h("small", { class: "sec-sub", title: r.reason }, r.reason.length > 60 ? r.reason.slice(0, 60) + "…" : r.reason));
        return parts.length ? h("div", { class: "sec-cause" }, parts) : secDash();
      } },
    ],
    onRow: (r) => diagnose(r),
    footNote: `Figures above are computed over this filter, not over the page. Times shown in ${secTZ()}.`,
    emptyTitle: "No calls in this period", emptyText: "Widen the dates to see more.",
  });
}

async function pageCdrBlocked(root) {
  secHead([["info", "Read-only"], ["nodot", "Screening decisions"]],
    "Calls refused by a security rule before routing. The rule that refused each call is named. Admin view: all customers.");
  await listPage(root, {
    path: "security/cdr-blocked", screen: "security", columnsKey: "sec-cdr-blocked",
    searchHint: "Number or SIP user",
    dateRange: SEC_DATES,
    onExport: secCSV("security/cdr-blocked", "blocked-calls.csv"),
    facets: [{ label: "Outbound", params: { direction: "out" } }, { label: "Inbound", params: { direction: "in" } }],
    filters: [{ name: "blocked_by", label: "Any rule", options: Object.entries(SEC_BLOCKED_BY) }],
    kpis: (res) => {
      const sm = res.summary;
      return [
        { label: "Blocked calls", value: secInt(sm.blocked), sub: "in this filter", tone: sm.blocked > 0 ? "crit" : "" },
        { label: "Rules triggered", value: secInt(sm.rules), sub: "distinct" },
        { label: "Most frequent", value: sm.top_hits ? secInt(sm.top_hits) : "—", sub: sm.top_rule ? SEC_BLOCKED_BY[sm.top_rule] || sm.top_rule : "none" },
      ];
    },
    columns: [
      { key: "started_at", label: "Start", render: (r) => fmtTime(r.started_at) },
      { key: "sip_user", label: "SIP user", cls: "mono", render: (r) => r.sip_user || secDash() },
      { key: "clid", label: "Caller ID", cls: "mono", render: (r) => r.clid || secDash() },
      { key: "dst", label: "Destination", cls: "mono", render: (r) => noPlus(r.dst) },
      { key: "direction", label: "Direction", render: (r) => secDir(r.direction) },
      { key: "plan", label: "Plan", render: (r) => r.plan_name || secDash() },
      { key: "blocked_by", label: "Blocked by", render: (r) => r.blocked_by ? h("span", { class: "badge err", title: r.reason }, SEC_BLOCKED_BY[r.blocked_by] || r.blocked_by) : secDash() },
      { key: "reason", label: "Reason", cls: "wrap", hideBelow: "lg", render: (r) => r.reason ? h("small", { class: "muted", title: r.reason }, r.reason.length > 70 ? r.reason.slice(0, 70) + "…" : r.reason) : secDash() },
      { key: "cause", label: "Cause", num: true, cls: "mono", render: (r) => r.hangup_cause != null ? String(r.hangup_cause) : secDash() },
    ],
    onRow: (r) => diagnose(r),
    footNote: `Figures above are computed over this filter, not over the page. Times shown in ${secTZ()}.`,
    emptyTitle: "No blocked calls in this period", emptyText: "Nothing was refused by a security rule. Widen the dates to see more.",
  });
}
