/* Any Call Switch: IVR, the voice menus of incoming numbers. The list, the builder with its test call, the
   recordings and the voicemail page, shared by the staff panel (numbers.js) and the customer portal
   (portal-numbers.js). Loaded after core.js and dialer-widget.js (dlList). A flow is what internal/ivr calls a
   Flow: steps with links to each other. The server checks and keeps it; the test call is walked by the server. */
"use strict";
const acsIvr = (() => {
  Object.assign(icons, {
    "l-iv-announce": "M11 5 6 9H2v6h4l5 4zM15.5 8.5a5 5 0 0 1 0 7M18.5 5.5a9 9 0 0 1 0 13",
    "l-iv-hours": "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zM12 6v6l4 2",
    "l-iv-digits": "M4 9h16M4 15h16M10 3 8 21M16 3l-2 18",
    "l-iv-queue": "M5 22h14M5 2h14M17 22v-4.2a2 2 0 0 0-.6-1.4L12 12l-4.4 4.4a2 2 0 0 0-.6 1.4V22M7 2v4.2a2 2 0 0 0 .6 1.4L12 12l4.4-4.4a2 2 0 0 0 .6-1.4V2",
    "l-iv-forward": "M22 16.9v3a2 2 0 0 1-2.2 2 19.8 19.8 0 0 1-8.6-3.1 19.5 19.5 0 0 1-6-6A19.8 19.8 0 0 1 2.1 4.2 2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.7c.1.9.4 1.8.7 2.7a2 2 0 0 1-.5 2.1L8 9.8a16 16 0 0 0 6 6l1.3-1.3a2 2 0 0 1 2.1-.4c.9.3 1.8.6 2.7.7a2 2 0 0 1 1.7 2zM18 2l4 4-4 4M14 6h8",
    "l-iv-voicemail": "M6 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM18 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM6 16h12",
    "l-iv-menu": "M4 5h6v6H4zM14 13h6v6h-6zM10 8h4a3 3 0 0 1 3 3v2",
    "l-iv-hangup": "M10.7 13.3a16 16 0 0 0 3.4 2.6l1.3-1.3a2 2 0 0 1 2.1-.4c.9.3 1.8.6 2.7.7a2 2 0 0 1 1.7 2v3a2 2 0 0 1-2.2 2 19.8 19.8 0 0 1-8.6-3.1M5.2 13a19.8 19.8 0 0 1-3.1-8.8A2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.7c.1.9.4 1.8.7 2.7a2 2 0 0 1-.5 2.1L8 9.8M22 2 2 22",
    "l-iv-undo": "M9 14 4 9l5-5M4 9h10.5a5.5 5.5 0 0 1 0 11H11",
    "l-iv-redo": "M15 14l5-5-5-5M20 9H9.5a5.5 5.5 0 0 0 0 11H13",
    "l-iv-tidy": "M3 9h6v6H3zM15 3h6v6h-6zM15 15h6v6h-6zM9 12h3M15 6h-3v12h3",
    "l-iv-fit": "M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5",
    "l-iv-minus": "M5 12h14",
    "l-iv-go": "M5 12h14M13 6l6 6-6 6",
  });

  // ------------------------------------------------------------------ the flow
  /* One entry per step type. tone colours the icon only; outs are the lines a step has besides a menu's keys. */
  const TYPES = {
    announce: { name: "Announcement", icon: "l-iv-announce", tone: "info", about: "Play a message, then go on", outs: [["next", "Then"]] },
    digits: { name: "Menu keys", icon: "l-iv-digits", tone: "acc", about: "Callers press a key to choose" },
    hours: { name: "Office hours", icon: "l-iv-hours", tone: "acc", about: "One way when open, another when closed", outs: [["open", "Open"], ["closed", "Closed"]] },
    sip: { name: "SIP account", icon: "l-phone", tone: "ok", about: "Ring one phone", outs: [["next", "Nobody answered"]] },
    ring_group: { name: "Ring group", icon: "l-users", tone: "ok", about: "Ring several phones together", outs: [["next", "Nobody answered"]] },
    queue: { name: "Queue", icon: "l-iv-queue", tone: "ok", about: "Wait with music until somebody is free", outs: [["next", "Nobody answered"]] },
    forward: { name: "Forward", icon: "l-iv-forward", tone: "ok", about: "Call an outside phone number", outs: [["next", "Nobody answered"]] },
    voicemail: { name: "Voicemail", icon: "l-iv-voicemail", tone: "info", about: "Take a message, then end the call" },
    menu: { name: "Other IVR", icon: "l-iv-menu", tone: "", about: "Go on in another of your IVRs" },
    hangup: { name: "Hang up", icon: "l-iv-hangup", tone: "crit", about: "End the call, with a last message if you like" },
  };
  const KEYS = ["1", "2", "3", "4", "5", "6", "7", "8", "9", "0", "*", "#"];
  const DAYS = [["mon", "Monday"], ["tue", "Tuesday"], ["wed", "Wednesday"], ["thu", "Thursday"], ["fri", "Friday"], ["sat", "Saturday"], ["sun", "Sunday"]];
  const MAX_STEPS = 60, MAX_TEXT = 1000, MAX_MB = 8;
  const typeOf = (st) => TYPES[st.type] || { name: "Step", icon: "l-alert", tone: "", about: "" };
  const nameOf = (st) => (st.label || "").trim() || typeOf(st).name;
  const stepIn = (f, id) => (id ? f.steps.find((x) => x.id === id) : null) || null;
  const outLabel = (name) => ({ next: "Then", open: "Open", closed: "Closed", any: "Any other key", timeout: "No key", invalid: "Wrong key" }[name] || `Key ${name}`);
  /* outsOf: the lines of a step in the order they are drawn: [name, label]. A key without a target is a key the
     person has just added; the server drops it on save, so it counts as a problem until it leads somewhere. */
  function outsOf(st) {
    if (st.type !== "digits") return typeOf(st).outs || [];
    const L = st.links || {};
    return [...KEYS.filter((k) => k in L), "any" in L ? "any" : null, "timeout", !("any" in L) || L.invalid ? "invalid" : null].filter(Boolean).map((k) => [k, outLabel(k)]);
  }
  const freeKey = (st) => KEYS.find((k) => !(k in (st.links || {})));
  const newId = (f) => {
    for (;;) {
      const id = "s" + Array.from(crypto.getRandomValues(new Uint8Array(5)), (b) => (b % 36).toString(36)).join("");
      if (!stepIn(f, id)) return id;
    }
  };
  const myZone = () => { if (ZONE) return ZONE; try { return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC"; } catch { return "UTC"; } };
  function newStep(f, type) {
    const st = { id: newId(f), type, x: 0, y: 0, links: {}, prompt: {} };
    if (type === "digits") Object.assign(st, { wait_secs: 5, tries: 3 });
    if (type === "sip" || type === "ring_group") Object.assign(st, { members: [], ring_secs: 30 });
    if (type === "queue") Object.assign(st, { members: [], ring_secs: 20, wait_secs: 300, max_calls: 10 });
    if (type === "forward") Object.assign(st, { number: "", ring_secs: 60 });
    if (type === "voicemail") Object.assign(st, { max_secs: 120, email: "" });
    if (type === "hours") Object.assign(st, { tz: myZone(), week: Object.fromEntries(DAYS.slice(0, 5).map(([d]) => [d, [["09:00", "17:00"]]])), holidays: [] });
    return st;
  }
  const noPrompt = (p) => !p || (!p.audio_id && !(p.text || "").trim());
  const cut = (text, n) => [...text].slice(0, n).join("");
  const cleanNumber = (v) => String(v || "").replace(/[\s+\-().]/g, "");

  /* check: what a caller would run into, live while the drawing changes. The rules and words are those of
     Flow.Problems in internal/ivr; the server has the last word on save. Extra here: things that were deleted, and
     values the server would refuse. */
  function check(f, d) {
    const out = [], add = (st, text) => out.push({ step: st.id, text });
    if (!stepIn(f, f.entry)) return [{ step: "", text: "Choose the first step of the call." }];
    const reach = new Set(), todo = [f.entry];
    while (todo.length) {
      const st = stepIn(f, todo.pop());
      if (!st || reach.has(st.id)) continue;
      reach.add(st.id);
      todo.push(...Object.values(st.links || {}));
    }
    for (const st of f.steps) {
      if (!reach.has(st.id)) { add(st, "no line leads here, so callers never reach it."); continue; }
      const L = st.links || {};
      if (st.type === "announce" && noPrompt(st.prompt)) add(st, "choose a recording or write a text.");
      if (st.type === "digits") {
        if (![...KEYS, "any"].some((k) => L[k])) add(st, "connect at least one key.");
        const loose = KEYS.concat("any").filter((k) => k in L && !L[k]);
        if (loose.length) add(st, `${outLabel(loose[0]).replace(/^A/, "a").replace(/^K/, "k")} leads nowhere: choose a step or remove the key.`);
        if (noPrompt(st.prompt)) add(st, "choose a recording or write a text, or callers hear nothing.");
      }
      if (["sip", "ring_group", "queue"].includes(st.type)) {
        if (!(st.members || []).length) add(st, "choose a SIP account.");
        else if (d && st.members.some((m) => !d.choices.sip.some((x) => x.id === m))) add(st, "a SIP account it rings does not exist any more.");
      }
      if (st.type === "forward") {
        if (!cleanNumber(st.number)) add(st, "give the phone number.");
        else if (!/^\d{5,20}$/.test(cleanNumber(st.number))) add(st, "give a full phone number with country code, like 14155550100.");
      }
      if (st.type === "voicemail" && st.email && !/^[^@\s<>",;]+@[^@\s<>",;]+\.[^@\s<>",;]+$/.test(st.email.trim())) add(st, "this is not an email address.");
      if (st.type === "menu") {
        const to = d && d.choices.ivrs.find((x) => x.id === st.menu_id);
        if (!st.menu_id) add(st, "choose the IVR to go to.");
        else if (d && !to && st.menu_id !== d.ivr.id) add(st, "the IVR it goes to does not exist any more.");
      }
      if (st.type === "hours") {
        const all = Object.values(st.week || {}).flat();
        if (!all.length) add(st, "set opening hours; now it is always closed.");
        if (all.some(([a, b]) => a === b)) add(st, "opening and closing time are the same.");
        if (!L.open) add(st, "connect what happens when you are open.");
      }
      if (d && st.prompt && st.prompt.audio_id && !d.choices.audio.some((a) => a.id === st.prompt.audio_id)) add(st, "its recording does not exist any more. Choose another one.");
    }
    // a circle of announcements and office hours would run for ever
    const seen = {};
    const loops = (id) => {
      const st = stepIn(f, id);
      if (!st || !["announce", "hours"].includes(st.type) || seen[id] === 2) return null;
      if (seen[id] === 1) return st;
      seen[id] = 1;
      for (const to of Object.values(st.links || {})) { const bad = loops(to); if (bad) return bad; }
      seen[id] = 2;
      return null;
    };
    for (const st of f.steps) { const bad = loops(st.id); if (bad) { add(bad, "these steps go round in a circle without waiting for a key."); break; } }
    return out;
  }

  // ------------------------------------------------------------------ words for a step
  const hhmm = (v) => (v === "24:00" ? "00:00" : v);
  /* weekText: "Mon to Fri 09:00-17:00, Sat 10:00-14:00" */
  function weekText(week) {
    const parts = [];
    for (let i = 0; i < 7;) {
      const t = ((week || {})[DAYS[i][0]] || []).map(([a, b]) => (a === "00:00" && b === "24:00" ? "all day" : `${a}-${hhmm(b)}`)).join(" and ");
      let j = i;
      while (j < 6 && ((week || {})[DAYS[j + 1][0]] || []).map(([a, b]) => (a === "00:00" && b === "24:00" ? "all day" : `${a}-${hhmm(b)}`)).join(" and ") === t) j++;
      const d = (k) => DAYS[k][1].slice(0, 3);
      if (t) parts.push(`${j === i ? d(i) : j === i + 1 ? `${d(i)}, ${d(j)}` : `${d(i)} to ${d(j)}`} ${t}`);
      i = j + 1;
    }
    return parts.join(", ");
  }
  const sipName = (d, id) => { const x = d.choices.sip.find((y) => y.id === id); return x ? x.username : `deleted account ${id}`; };
  function promptText(d, p) {
    if (noPrompt(p)) return "";
    if (p.audio_id) { const a = d.choices.audio.find((x) => x.id === p.audio_id); return a ? a.name : "Deleted recording"; }
    return `“${p.text.trim()}”`;
  }
  /* summary: the second line of a step's box: [text, true when it is still missing] */
  function summary(d, st) {
    const p = promptText(d, st.prompt);
    switch (st.type) {
      case "announce": case "digits": return p ? [p] : ["No message yet", true];
      case "hours": { const t = weekText(st.week); return t ? [`${t} (${(st.tz || "UTC").split("/").pop().replace(/_/g, " ")})`] : ["Always closed", true]; }
      case "sip": return (st.members || []).length ? [sipName(d, st.members[0])] : ["No SIP account yet", true];
      case "ring_group": case "queue": {
        const m = st.members || [];
        return m.length ? [m.slice(0, 2).map((x) => sipName(d, x)).join(", ") + (m.length > 2 ? ` and ${m.length - 2} more` : "")] : ["No SIP accounts yet", true];
      }
      case "forward": return st.number ? [phoneNum(st.number)] : ["No number yet", true];
      case "voicemail": return [p || (st.email ? `Mailed to ${st.email}` : "Beep, then record")];
      case "menu": { const to = st.menu_id === d.ivr.id ? { name: "This IVR, from the start" } : d.choices.ivrs.find((x) => x.id === st.menu_id); return to ? [to.name] : [st.menu_id ? "Deleted IVR" : "No IVR yet", true]; }
      case "hangup": return [p || "No message"];
      default: return [""];
    }
  }

  // ------------------------------------------------------------------ where the boxes stand
  // Fixed sizes, so lines and the automatic layout need no measuring. The CSS uses the same figures.
  const BOX = { w: 232, head: 50, row: 24, pad: 6, gapX: 68, gapY: 30, grid: 10 };
  const rowsOf = (st) => outsOf(st).length + (st.type === "digits" && freeKey(st) ? 1 : 0);
  const boxH = (st) => BOX.head + (rowsOf(st) ? rowsOf(st) * BOX.row + BOX.pad * 2 : 0);
  const snap = (v) => Math.round(v / BOX.grid) * BOX.grid;
  /* arrange: columns from left to right in the order of the call; what follows a line starts beside it. A step stands
     one column after the last step that leads to it, and every branch has its own rows, so nothing overlaps. */
  function arrange(f) {
    const state = {}, post = [], next = (st) => outsOf(st).map(([n]) => (st.links || {})[n]).filter((id) => stepIn(f, id));
    const visit = (id, top) => { // state: the first step whose branch reaches this one
      state[id] = top;
      for (const to of next(stepIn(f, id))) if (!state[to]) visit(to, top);
      post.push(id);
    };
    const into = new Set(f.steps.flatMap(next));
    const roots = [f.entry, ...f.steps.filter((st) => !into.has(st.id)).map((st) => st.id), ...f.steps.map((st) => st.id)].filter((id, i, a) => stepIn(f, id) && a.indexOf(id) === i);
    const tops = [];
    for (const id of roots) if (!state[id]) { tops.push(id); visit(id, id); }
    const order = post.reverse(), at = new Map(order.map((id, i) => [id, i])), col = {}, parent = {};
    for (const id of order) {
      col[id] ??= 0;
      for (const to of next(stepIn(f, id))) if (state[to] === state[id] && at.get(to) > at.get(id) && (col[to] ?? -1) < col[id] + 1) { col[to] = col[id] + 1; parent[to] = id; }
    }
    const place = (id, y) => {
      const st = stepIn(f, id);
      st.x = col[id] * (BOX.w + BOX.gapX); st.y = y;
      let below = y;
      for (const kid of new Set(next(st))) if (parent[kid] === id) { parent[kid] = null; below = place(kid, below); }
      return Math.max(below, snap(y + boxH(st) + BOX.gapY));
    };
    let y = 0;
    for (const id of tops) y = place(id, y);
  }
  // a flow made without a drawing (a template, the API) has all its boxes on one spot
  const unplaced = (f) => f.steps.length > 1 && f.steps.every((st) => st.x === f.steps[0].x && st.y === f.steps[0].y);
  const hits = (a, b, pad = 0) => a.x < b.x + BOX.w + pad && a.x + BOX.w + pad > b.x && a.y < b.y + boxH(b) + pad && a.y + boxH(a) + pad > b.y;
  function freeSpot(f, st, x, y) {
    st.x = snap(x); st.y = snap(y);
    for (let i = 0; i < 400 && f.steps.some((o) => o !== st && hits(st, o, 10)); i++) st.y += BOX.grid * 2;
  }
  /* callOrder: the steps as a caller meets them, then the ones nothing leads to. */
  function callOrder(f) {
    const seen = new Set(), go = (id) => {
      const st = stepIn(f, id);
      if (!st || seen.has(st)) return;
      seen.add(st);
      outsOf(st).forEach(([n]) => go((st.links || {})[n]));
    };
    go(f.entry);
    return [[...seen], f.steps.filter((st) => !seen.has(st))];
  }

  // ------------------------------------------------------------------ small parts
  const own = (text, cls) => h("span", { class: cls || null, "data-notranslate": "1" }, text); // words a person wrote: never translated
  const chip = (type) => h("i", { class: "iv-chip " + ((TYPES[type] || {}).tone || "") }, icon((TYPES[type] || {}).icon || "l-alert"));
  const field = (label, control, help) => h("label", { class: "field" }, h("span", {}, label), control, help ? h("small", {}, help) : null);
  const block = (label, control, help) => h("div", { class: "field iv-field" }, h("span", {}, label), control, help ? h("small", {}, help) : null);
  const sect = (label) => h("div", { class: "fsec" }, h("span", {}, label), h("i"));
  const player = (src) => h("audio", { controls: true, preload: "none", src, class: "iv-audio" });
  const numbersText = (list) => (list.length > 2 ? `${list.slice(0, 2).map(phoneNum).join(", ")} and ${list.length - 2} more` : list.map(phoneNum).join(", "));
  /* typeMenu: the "add a step" menu under an anchor */
  function typeMenu(anchor, title, pick) {
    let close = () => {};
    const items = Object.entries(TYPES).map(([t, d]) => h("button", { class: "rmenu-item iv-type", type: "button", role: "menuitem", onclick: () => { close(); pick(t); } },
      chip(t), h("span", {}, h("b", {}, d.name), h("small", {}, d.about))));
    const menu = h("div", { class: "rmenu iv-types", role: "menu", "aria-label": title, onkeydown: (e) => {
      const at = items.indexOf(document.activeElement);
      if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); items[(at + (e.key === "ArrowDown" ? 1 : items.length - 1)) % items.length].focus(); }
    } }, h("div", { class: "rmenu-h" }, title), items);
    close = openPop(anchor, menu, 270);
    items[0].focus();
  }
  async function uploadAudio(ctx, file, customerId, name) {
    if (file.size > MAX_MB * 1024 * 1024) throw new Error(`The file is too large (${MAX_MB} MB at most).`);
    const data = await new Promise((ok, bad) => { const fr = new FileReader(); fr.onload = () => ok(fr.result); fr.onerror = () => bad(new Error("The file could not be read.")); fr.readAsDataURL(file); });
    const body = { name: name || file.name.replace(/\.wav$/i, "").slice(0, 80), data };
    if (!ctx.portal) body.customer_id = customerId;
    return ctx.api("POST", "ivr-audio", body);
  }
  /* uploadButton: picks a WAV file and hands the saved recording to done(row) */
  function uploadButton(ctx, label, cls, customer, done) {
    const file = h("input", { type: "file", accept: ".wav,audio/wav,audio/x-wav", hidden: true });
    const btn = h("button", { class: cls, type: "button", onclick: () => file.click() }, icon("l-upload"), h("span", {}, label));
    file.onchange = async () => {
      const f = file.files[0]; file.value = "";
      if (!f) return;
      const text = btn.querySelector("span");
      btn.disabled = true; text.textContent = "Uploading…";
      try { const row = await run(() => uploadAudio(ctx, f, customer()), "Recording uploaded."); done(row, f); } catch { /* shown by run() */ }
      finally { btn.disabled = false; text.textContent = label; }
    };
    return [btn, file];
  }

  // ------------------------------------------------------------------ the builder
  let openBuilder = null; // {dirty(), leave(), close()} of the builder on screen
  /* Leaving the page with unsaved changes: this listener was added before the shells' own, so it can hold them back. */
  window.addEventListener("hashchange", async (e) => {
    const b = openBuilder;
    if (!b) return;
    if (!b.dirty()) { b.close(); return; }
    e.stopImmediatePropagation();
    const target = location.hash;
    history.pushState(null, "", e.oldURL);
    document.querySelectorAll(".rmenu").forEach((m) => m.close?.());
    if (document.querySelector(".dialog")) return;
    if (!await confirmBox("Leave without saving?", "Your changes to this IVR are not saved yet.", "Leave without saving", true)) return;
    b.leave();
    if (location.hash === target) window.dispatchEvent(new HashChangeEvent("hashchange")); else location.hash = target;
  });
  window.addEventListener("beforeunload", (e) => { if (openBuilder && openBuilder.dirty()) { e.preventDefault(); e.returnValue = ""; } });

  async function builder(root, ctx, id) {
    openBuilder?.close();
    root.replaceChildren(stateLoading(6, 4));
    if (ctx.shell) ctx.shell.hidden = true; // the builder has its own title
    let d;
    try { d = await ctx.api("GET", `ivrs/${id}`); }
    catch (e) {
      root.replaceChildren(h("div", { class: "detail" }, h("a", { class: "back", href: "#/ivr" }, icon("l-back"), "All IVRs"),
        h("div", { class: "card" }, e.status === 404 ? stateEmpty("This IVR does not exist", "It may have been deleted.") : stateFailed(e, () => builder(root, ctx, id)))));
      return;
    }
    if (!root.isConnected) return;
    const edit = ctx.edit, stop = new AbortController(), on = { signal: stop.signal };
    const narrow = () => window.innerWidth <= 760;
    const draftKey = `acs-ivr-draft:${ctx.base}${id}`;

    // --- the drawing in work, what the server holds, and the way back
    let doc = null, saved = "", extras = [], past = [], future = [], lastKey = "", lastAt = 0;
    let sel = null, line = null; // the selected step's id, or the selected line {from, out}
    let saving = false, note = null; // a message above the drawing: {tone, text, acts}
    let view = "", tab = "step";
    const text = () => JSON.stringify(doc);
    const dirty = () => edit && text() !== saved;
    const flow = () => doc.flow;
    const step = (sid) => stepIn(doc.flow, sid);
    const takeServer = (res) => {
      d = res;
      d.choices = { sip: [], ivrs: [], audio: [], ...(res.choices || {}) };
      d.choices.ivrs = d.choices.ivrs || []; d.choices.sip = d.choices.sip || []; d.choices.audio = d.choices.audio || [];
      const f = res.ivr.flow && typeof res.ivr.flow === "object" ? res.ivr.flow : { entry: "", steps: [] };
      f.steps = (f.steps || []).map((st) => ({ ...st, x: st.x || 0, y: st.y || 0, links: st.links || {}, prompt: st.prompt || {} }));
      if (unplaced(f)) arrange(f);
      return { name: res.ivr.name, flow: { entry: f.entry || "", steps: f.steps } };
    };
    /* Problems only the server knows (a voice that could not be made) stay on a step until that step changes. */
    // (a circle may be named at any of its steps)
    const keepExtras = (server, found = d.ivr.problems) => {
      const mine = check(server.flow, d), bare = (p) => { const st = stepIn(server.flow, p.step); return st && p.text.startsWith(nameOf(st) + ": ") ? p.text.slice(nameOf(st).length + 2) : p.text; };
      extras = (found || []).map((p) => ({ step: p.step, text: bare(p) })).filter((p) => !mine.some((q) => q.text === p.text && (q.step === p.step || /in a circle/.test(p.text))))
        .map((p) => ({ ...p, was: JSON.stringify(stepIn(server.flow, p.step)) }));
    };
    const problems = () => {
      const list = check(flow(), d);
      for (const p of extras) if (p.step ? JSON.stringify(step(p.step)) === p.was : !dirty()) list.push(p);
      if (d.tts && !d.tts.available) for (const st of flow().steps) {
        const t = (st.prompt || {}).text, old = stepIn(JSON.parse(saved).flow, st.id);
        if (t && t.trim() && !st.prompt.audio_id && (!old || (old.prompt || {}).text !== t) && !list.some((p) => p.step === st.id)) list.push({ step: st.id, text: "this text cannot be read out now. Use a recording instead." });
      }
      return list;
    };
    // a voice that was not ready at the last save: saving again gets it, also when nothing else changed
    const voiceDue = () => edit && !!d.tts && d.tts.available && extras.some((p) => /has no voice yet/.test(p.text));
    const canSave = () => dirty() || voiceDue();
    const titled = (p) => { const st = step(p.step); return st ? `${nameOf(st)}: ${p.text}` : p.text; };

    // an unsaved drawing survives a reload, a lost session and a crash of the page, in this browser tab only
    const storeDraft = debounce(() => {
      if (stop.signal.aborted) return;
      try { dirty() ? sessionStorage.setItem(draftKey, JSON.stringify({ rev: d.ivr.rev, doc })) : sessionStorage.removeItem(draftKey); } catch { /* private mode */ }
    }, 300);
    const dropDraft = () => { try { sessionStorage.removeItem(draftKey); } catch { /* private mode */ } };

    /* change(fn, key, quiet): one undoable change. Changes with the same key shortly after each other (typing) are one
       undo step. quiet leaves the form alone, because the person is typing in it. */
    function change(fn, key = "", quiet = false) {
      if (!edit) return;
      const before = text();
      fn(doc.flow, doc);
      if (text() === before) return;
      const now = Date.now();
      if (!(key && key === lastKey && now - lastAt < 1500)) { past.push(before); if (past.length > 200) past.shift(); }
      lastKey = key; lastAt = now; future = [];
      changed(quiet);
    }
    function changed(quiet) {
      if (sel && !step(sel)) sel = null;
      if (line && !(step(line.from) && (step(line.from).links || {})[line.out])) line = null;
      storeDraft();
      paint(quiet);
    }
    function travel(from, to) {
      if (!from.length || !edit) return;
      to.push(text());
      doc = JSON.parse(from.pop()); lastKey = "";
      changed(false);
    }
    const undo = () => travel(past, future), redo = () => travel(future, past);

    // --- actions on steps
    function addStep(type, from, at) {
      if (flow().steps.length >= MAX_STEPS) { toast(`An IVR can have up to ${MAX_STEPS} steps.`, true); return null; }
      const st = newStep(flow(), type);
      change((f) => {
        f.steps.push(st);
        if (!stepIn(f, f.entry)) f.entry = st.id;
        const src = from && stepIn(f, from.step);
        if (src) { src.links = { ...src.links, [from.out]: st.id }; }
        const near = src || stepIn(f, sel);
        if (at) freeSpot(f, st, at.x, at.y);
        else if (near) freeSpot(f, st, near.x + BOX.w + BOX.gapX, near.y);
        else { const c = canvas.centre(); freeSpot(f, st, f.steps.length === 1 ? 0 : c.x - BOX.w / 2, f.steps.length === 1 ? 0 : c.y - 40); }
      });
      return st;
    }
    const addAndOpen = (type, from, at) => { const st = addStep(type, from, at); if (st) { select(st.id, true); canvas.show(st.id); } };
    function removeStep(sid) {
      const st = step(sid);
      if (!st) return;
      const nm = nameOf(st);
      change((f) => {
        f.steps = f.steps.filter((x) => x.id !== sid);
        for (const o of f.steps) for (const [k, to] of Object.entries(o.links || {})) if (to === sid) { if (o.type === "digits" && KEYS.concat("any").includes(k)) o.links[k] = ""; else delete o.links[k]; }
        if (f.entry === sid) f.entry = Object.values(st.links || {}).find((to) => stepIn(f, to)) || "";
      });
      toast(`${nm} deleted. Undo brings it back.`);
    }
    function copyStep(sid) {
      const st = step(sid);
      if (!st) return;
      if (flow().steps.length >= MAX_STEPS) { toast(`An IVR can have up to ${MAX_STEPS} steps.`, true); return; }
      const twin = { ...JSON.parse(JSON.stringify(st)), id: newId(flow()), label: st.label ? cut(`${st.label} copy`, 60) : "" };
      change((f) => { f.steps.push(twin); freeSpot(f, twin, st.x + 20, st.y + boxH(st) + 20); });
      select(twin.id, true); canvas.show(twin.id);
    }
    const setLink = (sid, out, to) => change((f) => {
      const st = stepIn(f, sid);
      st.links = { ...(st.links || {}) };
      if (to || (st.type === "digits" && KEYS.concat("any").includes(out))) st.links[out] = to; else delete st.links[out];
    });
    const cutLine = () => { if (!line) return; const l = line; line = null; setLink(l.from, l.out, ""); };
    function select(sid, focusForm) {
      line = null;
      if (sid) tab = "step";
      sel = sid;
      if (narrow()) { paint(true); if (sid) openSheet(sid); return; }
      paint();
      if (focusForm) panelBox.querySelector("input:not([type=file]),select,textarea")?.focus({ preventScroll: true });
    }

    // --- saving
    async function save(turn) {
      if (!edit || saving) return false;
      saving = true; note = null; paintHead();
      const sent = text(), enabled = turn ?? !!d.ivr.enabled;
      try {
        const res = await ctx.api("PUT", `ivrs/${id}`, { name: doc.name.trim(), enabled, rev: d.ivr.rev, flow: doc.flow });
        const moved = text() !== sent; // drawn on while the save was under way
        const server = takeServer(res);
        saved = JSON.stringify(server); keepExtras(server);
        if (!moved) { doc = server; dropDraft(); }
        const warn = (res.warnings || []).filter(Boolean);
        if (warn.length) note = { tone: "warn", text: warn.join(" ") };
        else toast(turn == null ? "IVR saved." : turn ? "Saved and switched on." : "Saved and switched off.");
        ctx.tabLabel?.(id, d.ivr.name);
        return true;
      } catch (e) {
        await saveFailed(e, turn);
        return false;
      } finally {
        saving = false;
        // the server may have tidied the step in the form; a field the person is typing in is left alone
        if (root.isConnected) paint(!!document.activeElement?.matches("input,textarea") && host().contains(document.activeElement));
      }
    }
    async function saveFailed(e, turn) {
      storeDraft();
      if (e.status === 409) {
        // two reasons share this answer: somebody else saved in between, or a live number would get a broken flow
        const now = await ctx.api("GET", `ivrs/${id}`).catch(() => null);
        if (now && now.ivr.rev !== d.ivr.rev) {
          note = { tone: "bad", text: "Somebody else saved this IVR while you were working on it. Nothing of yours is lost: choose which version to keep.", acts: [
            ["Show their version", () => { past.push(text()); future = []; const s2 = takeServer(now); doc = s2; saved = JSON.stringify(s2); keepExtras(s2); note = { tone: "", text: "This is their version. Undo brings yours back." }; changed(false); canvas.fit(); }],
            ["Save mine over it", () => { d.ivr.rev = now.ivr.rev; save(turn); }]] };
          return;
        }
      }
      if (e.data && e.data.problems) keepExtras(doc, e.data.problems); // the badge and the steps show what is wrong
      if (!e.status) note = e.message === "Please sign in." ? null : { tone: "bad", text: "Not saved: the server did not answer. Your changes are still here.", acts: [["Try again", () => save(turn)]] };
      else note = { tone: "bad", text: /^Not saved/.test(e.message) ? e.message : `Not saved. ${e.message}`, acts: e.status >= 500 ? [["Try again", () => save(turn)]] : null };
    }

    // --- the page
    const title = h("h1", { "data-notranslate": "1" }), badges = h("span", { class: "pt-badges" }), facts = h("div", { class: "metas" });
    const saveBtn = h("button", { class: "btn primary", type: "button", onclick: () => save() });
    const power = h("button", { class: "switch", type: "button", role: "switch", "aria-label": "IVR switched on", onclick: () => {
      const to = !d.ivr.enabled;
      if (to && check(flow(), d).length) { toast("Solve the problems first, then switch it on.", true); select(null); return; }
      save(to);
    } }, h("i"));
    const powerText = h("span", { class: "sv-on" });
    const noteBox = h("div", { class: "iv-notes" });
    const undoBtn = h("button", { class: "btn xs", type: "button", title: "Undo (Ctrl+Z)", "aria-label": "Undo", onclick: undo }, icon("l-iv-undo"));
    const redoBtn = h("button", { class: "btn xs", type: "button", title: "Redo (Ctrl+Y)", "aria-label": "Redo", onclick: redo }, icon("l-iv-redo"));
    const addBtn = h("button", { class: "btn xs", type: "button", "aria-haspopup": "menu", "aria-expanded": "false", onclick: () => typeMenu(addBtn, "Add a step", (t) => addAndOpen(t)) }, icon("l-plus"), "Add step", icon("l-chev"));
    const tidyBtn = h("button", { class: "btn xs", type: "button", title: "Put the steps in order. Undo brings your own order back.", onclick: () => { change((f) => arrange(f)); canvas.fit(); } }, icon("l-iv-tidy"), h("span", {}, "Tidy up"));
    const viewBtn = (k, label) => h("button", { type: "button", class: "kchip", "data-view": k, onclick: () => { view = k; try { localStorage.setItem("acs-ivr-view", k); } catch { /* private mode */ } paint(); if (k === "draw") canvas.fit(true); } }, label);
    const views = h("div", { class: "kchips iv-views", role: "group", "aria-label": "Show the steps as" }, viewBtn("draw", "Drawing"), viewBtn("list", "List"));
    const probBtn = h("button", { class: "btn xs iv-prob-btn", type: "button", onclick: (e) => openProblems(e.currentTarget) });
    const testBtn = h("button", { class: "btn xs", type: "button", onclick: () => openTest() }, icon("l-call"), "Test call");
    const bar = h("div", { class: "iv-bar" }, edit ? [addBtn, h("span", { class: "iv-pair" }, undoBtn, redoBtn), tidyBtn] : null, views, h("span", { class: "flex" }), probBtn, testBtn);
    const listBox = h("div", { class: "iv-list" });
    const panelBox = h("div", { class: "iv-panel-body" });
    const panelTabs = h("div", { class: "tabs iv-ptabs", role: "tablist" });
    const panel = h("aside", { class: "iv-panel", "aria-label": "Step settings" }, panelTabs, panelBox);
    const canvas = makeCanvas();
    const work = h("div", { class: "iv-work" }, canvas.el, listBox, panel);
    const card = h("div", { class: "card iv-card" }, bar, noteBox, work);
    const page = h("div", { class: "detail iv" }, h("a", { class: "back", href: "#/ivr" }, icon("l-back"), "All IVRs"),
      h("div", { class: "d-head" }, h("div", { class: "d-main" }, h("div", { class: "pt-title" }, title, badges), facts),
        h("div", { class: "d-actions" }, h("label", { class: "iv-power" }, powerText, power), edit ? saveBtn : null)),
      card);
    let sheetHost = null; // on a phone the step form and the test call open in the kit's sheet

    function paintHead() {
      const probs = problems(), changedNow = dirty();
      title.textContent = doc.name || "IVR";
      badges.replaceChildren(changedNow ? h("span", { class: "badge warn" }, "Not saved") : null, edit ? null : h("span", { class: "badge nodot" }, "View only"));
      powerText.textContent = d.ivr.enabled ? "On" : "Off";
      power.setAttribute("aria-checked", String(!!d.ivr.enabled)); power.disabled = !edit || saving;
      saveBtn.disabled = saving || !canSave(); saveBtn.textContent = saving ? "Saving…" : changedNow ? "Save" : voiceDue() ? "Save again" : "Saved";
      const nums = d.ivr.numbers || [];
      facts.replaceChildren(ctx.portal ? null : h("span", { class: "meta" }, h("span", {}, "Customer"), h("b", {}, d.ivr.customer || `#${d.ivr.customer_id}`)),
        h("span", { class: "meta" }, h("span", {}, "Numbers"), h("b", {}, nums.length ? numbersText(nums) : "none yet")),
        h("span", { class: "meta" }, h("span", {}, "Steps"), h("b", {}, fmtInt(flow().steps.length))));
      undoBtn.disabled = !past.length; redoBtn.disabled = !future.length; tidyBtn.disabled = flow().steps.length < 2;
      probBtn.className = "btn xs iv-prob-btn" + (probs.length ? " bad" : "");
      probBtn.replaceChildren(icon(probs.length ? "l-alert" : "l-badge"), probs.length ? `${probs.length} ${probs.length === 1 ? "problem" : "problems"}` : "No problems");
      noteBox.replaceChildren(note ? h("div", { class: "iv-note " + (note.tone || ""), role: note.tone === "bad" ? "alert" : "status" }, h("span", {}, note.text),
        h("span", { class: "iv-note-acts" }, (note.acts || []).map(([l, fn]) => h("button", { class: "btn xs", type: "button", onclick: () => { note = null; fn(); paintHead(); } }, l)),
          h("button", { class: "btn xs ghost", type: "button", "aria-label": "Close this message", onclick: () => { note = null; paintHead(); size(); } }, icon("l-x")))) : null);
      return probs;
    }
    function paint(quiet) {
      const probs = paintHead();
      const mode = narrow() ? "list" : view || "draw";
      card.dataset.view = mode;
      views.querySelectorAll("button").forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.view === mode)));
      if (mode === "draw") canvas.paint(probs); else paintList(probs);
      size();
      if (!quiet) paintPanel(probs); else livePanel(probs);
    }
    function openProblems(anchor) {
      const probs = problems();
      let close = () => {};
      const menu = h("div", { class: "rmenu iv-probs", role: "menu", "aria-label": "Problems" }, h("div", { class: "rmenu-h" }, probs.length ? "To solve before it can take calls" : "Problems"),
        probs.length ? probs.map((p) => h("button", { class: "rmenu-item", type: "button", role: "menuitem", onclick: () => { close(); if (p.step) { select(p.step, true); canvas.show(p.step); } } }, icon("l-alert"), own(titled(p))))
          : h("p", { class: "iv-allgood" }, "Every caller gets somewhere. Try it with a test call."));
      close = openPop(anchor, menu, 320);
      menu.querySelector("button")?.focus();
    }

    // --- the steps as a list: on phones, and for who prefers it
    function paintList(probs) {
      const [main, loose] = callOrder(flow());
      const focus = document.activeElement?.closest?.(".iv-li")?.dataset.id;
      const row = (st) => {
        const bad = probs.filter((p) => p.step === st.id), [sum, missing] = summary(d, st);
        return h("button", { class: "iv-li" + (sel === st.id ? " on" : ""), type: "button", "data-id": st.id, "aria-current": sel === st.id ? "true" : null, onclick: () => select(st.id, true) },
          chip(st.type), h("span", { class: "iv-li-m" }, h("b", {}, st.label ? own(st.label) : typeOf(st).name, flow().entry === st.id ? h("span", { class: "badge nodot info" }, "Call starts here") : null), own(sum, "iv-sum" + (missing ? " bad" : "")),
            outsOf(st).filter(([n, l], i) => (st.links || {})[n] || i === 0 || KEYS.includes(n)).map(([n, l]) => { const to = step((st.links || {})[n]); return h("span", { class: "iv-li-o" }, h("em", {}, l), icon("l-iv-go"), to ? own(nameOf(to)) : h("span", { class: "faint" }, st.type === "digits" && n in (st.links || {}) ? "no step yet" : "call ends")); }),
            bad.map((p) => h("span", { class: "iv-li-p" }, icon("l-alert"), h("span", {}, p.text[0].toUpperCase() + p.text.slice(1))))));
      };
      listBox.replaceChildren(...(flow().steps.length ? [h("div", { class: "iv-lis" }, main.map(row)), loose.length ? h("div", { class: "iv-lis" }, h("div", { class: "fsec" }, h("span", {}, "Nothing leads here"), h("i")), loose.map(row)) : null]
        : [firstStep()]));
      if (focus) listBox.querySelector(`[data-id="${focus}"]`)?.focus();
    }
    const firstStep = () => stateEmpty("How does the call begin?", edit ? "Pick the first step. You can change everything later." : "This IVR has no steps yet.",
      edit ? h("div", { class: "iv-first" }, ["announce", "digits", "hours", "sip"].map((t) => h("button", { class: "btn", type: "button", onclick: () => addAndOpen(t) }, chip(t), typeOf({ type: t }).name))) : null);

    // --- the side panel: the chosen step, the IVR itself, or a test call
    function paintPanel(probs = problems()) {
      if (narrow() && !sheetHost) return;
      const host = sheetHost || panelBox;
      if (!sheetHost) panelTabs.replaceChildren(...[["step", sel ? "Step" : "IVR"], ["test", "Test call"]].map(([k, l]) => h("button", { role: "tab", type: "button", "aria-selected": String(tab === k), onclick: () => { tab = k; paintPanel(); canvas.paintPath(); } }, l)));
      const top = host.scrollTop, same = host.dataset.of === (tab === "test" ? "test" : sel || "ivr");
      const active = host.contains(document.activeElement) ? document.activeElement.dataset.k : null;
      host.dataset.of = tab === "test" ? "test" : sel || "ivr";
      if (tab === "test") { test.paint(host); return; }
      host.replaceChildren(sel ? stepForm(step(sel)) : ivrForm(probs));
      livePanel(probs);
      if (same) { host.scrollTop = top; if (active) host.querySelector(`[data-k="${CSS.escape(active)}"]`)?.focus({ preventScroll: true }); }
    }
    /* livePanel: what may change while the person types in the form without drawing the form again */
    function livePanel(probs) {
      const host = sheetHost || panelBox, box = host.querySelector(".iv-stepprobs");
      if (tab === "test") { test.flowChanged(); return; }
      if (!box) return;
      const list = sel ? probs.filter((p) => p.step === sel) : probs;
      box.replaceChildren(...list.map((p) => (sel ? h("div", {}, icon("l-alert"), h("span", {}, p.text[0].toUpperCase() + p.text.slice(1)))
        : h("button", { type: "button", onclick: () => { if (p.step) { select(p.step, true); canvas.show(p.step); } } }, icon("l-alert"), own(titled(p))))));
      box.hidden = !list.length;
    }
    function openSheet(what) {
      const body = h("div", { class: "iv-sheet" });
      const st = what === "test" ? null : step(what);
      tab = what === "test" ? "test" : "step";
      // the page's form sits in the side panel on wide screens and in this sheet on a phone, never in both
      panelBox.replaceChildren(); sheetHost = body;
      const acts = edit && st ? [h("button", { class: "btn ghost", type: "button", onclick: () => close() }, "Close"), h("button", { class: "btn primary", type: "button", onclick: () => { close(); if (canSave()) save(); } }, "Save")] : [];
      const close = drawer(what === "test" ? "Test call" : nameOf(st), body, acts, { onClose: () => { if (sheetHost !== body) return; sheetHost = null; sel = null; tab = "step"; if (root.isConnected && !stop.signal.aborted) paint(true); } });
      body.closeSheet = () => { sheetHost = null; close(); };
      paintPanel();
    }
    function openTest() {
      if (narrow()) { openSheet("test"); return; }
      tab = "test"; paintPanel(); canvas.paintPath();
      panelBox.querySelector("button")?.focus({ preventScroll: true });
    }
    const jump = (sid) => { sheetHost?.closeSheet(); select(sid, true); canvas.show(sid); };

    function ivrForm() {
      const nums = d.ivr.numbers || [], [main, loose] = callOrder(flow());
      const name = h("input", { type: "text", value: doc.name, maxlength: 80, "data-k": "name", oninput: () => { if (name.value.trim()) change((f, all) => { all.name = name.value; }, "name", true); } });
      const start = h("select", { "data-k": "entry", onchange: () => change((f) => { f.entry = start.value; }) }, stepIn(flow(), flow().entry) ? null : h("option", { value: "" }, "Choose a step"),
        [...main, ...loose].map((st) => h("option", { value: st.id, selected: st.id === flow().entry || null }, optName(st))));
      return h("fieldset", { class: "form iv-form", disabled: !edit || null },
        h("div", { class: "iv-stepprobs", hidden: true }),
        field("Name", name, "Only you see it. Use the numbers list to send calls here."),
        flow().steps.length ? field("The call starts with", start) : null,
        sect("Numbers"),
        h("p", { class: "iv-p" }, nums.length ? [h("span", { class: "mono" }, nums.map(phoneNum).join(", ")), nums.length === 1 ? " sends its calls here." : " send their calls here."]
          : "No number sends its calls here yet. Save the IVR, switch it on, then choose it as the number's destination."),
        h("div", {}, h("a", { class: "btn xs", href: "#/numbers" }, ctx.portal ? "My numbers" : "Number inventory")),
        edit ? [sect("Good to know"), h("ul", { class: "iv-tips" },
          h("li", {}, "Click the dot of a line to add the next step, or drag it to a step that is already there."),
          h("li", {}, "A line that leads nowhere ends the call."),
          h("li", {}, "Keyboard: Tab goes through the steps, Enter opens one, the arrow keys move it, Delete removes it."))] : null);
    }
    const optName = (st) => { const same = flow().steps.filter((x) => nameOf(x) === nameOf(st)); return same.length > 1 ? `${nameOf(st)} (${same.indexOf(st) + 1})` : nameOf(st); };

    /* goSelect: where a line goes: any step, a new step, or nowhere. The way to connect without dragging. */
    function goSelect(st, out, label) {
      const cur = (st.links || {})[out] || "", isKey = st.type === "digits" && KEYS.concat("any").includes(out);
      const sel2 = h("select", { "aria-label": `${label} goes to`, "data-k": "go-" + out, class: isKey && !cur ? "bad" : null, onchange: () => {
        const v = sel2.value;
        if (!v.startsWith("+")) { setLink(st.id, out, v); return; }
        const made = addStep(v.slice(1), { step: st.id, out });
        if (made) { canvas.show(made.id); toast(`${typeOf(made).name} added. Open it to fill it in.`); } else sel2.value = cur;
      } }, h("option", { value: "" }, isKey ? "Choose a step" : "End the call"),
        h("optgroup", { label: "Go to" }, flow().steps.map((x) => h("option", { value: x.id, selected: x.id === cur || null }, x === st ? "This step again" : optName(x)))),
        edit ? h("optgroup", { label: "Add a new step" }, Object.entries(TYPES).map(([t, x]) => h("option", { value: "+" + t }, x.name))) : null);
      return h("div", { class: "iv-go" }, sel2, h("button", { class: "btn xs", type: "button", disabled: !cur, title: "Open that step", "aria-label": `Open the step ${label} goes to`, onclick: () => jump(cur) }, icon("l-iv-go")));
    }
    const setter = (st, k, quiet = true) => (v) => change((f) => { stepIn(f, st.id)[k] = v; }, `${st.id}.${k}`, quiet);
    function numField(st, k, label, lo, hi, help) {
      const set = setter(st, k);
      const inp = h("input", { type: "number", min: lo, max: hi, step: 1, inputmode: "numeric", value: st[k], "data-k": k, oninput: () => { const v = Number(inp.value); if (Number.isInteger(v) && v >= lo && v <= hi) set(v); },
        onchange: () => { const v = Math.round(Number(inp.value)); const ok = inp.value !== "" && Number.isFinite(v) ? Math.max(lo, Math.min(hi, v)) : (step(st.id) || st)[k]; inp.value = ok; set(ok); } });
      return field(label, inp, help || `From ${lo} to ${hi}.`);
    }
    function membersField(st) {
      const many = st.type !== "sip", have = st.members || [];
      const list = [...d.choices.sip, ...have.filter((m) => !d.choices.sip.some((x) => x.id === m)).map((m) => ({ id: m, username: `Deleted account ${m}` }))];
      const words = (x) => x.username + (x.name && x.name !== x.username ? ` · ${x.name}` : "") + (x.status && x.status !== "active" ? " (switched off)" : "");
      const sel2 = h("select", { multiple: many || null, disabled: !edit || null, onchange: () => { const v = [...sel2.selectedOptions].map((o) => Number(o.value)).filter(Boolean); if (many && v.length > 20) toast("Up to 20 SIP accounts.", true); setter(st, "members")(v.slice(0, 20)); } },
        many ? null : h("option", { value: "" }, "Choose a SIP account"), list.map((x) => h("option", { value: String(x.id), selected: have.includes(x.id) || null }, words(x))));
      const label = many ? "SIP accounts" : "SIP account";
      return block(label, picker(sel2, { multi: many, label, placeholder: many ? "Choose SIP accounts" : "Choose a SIP account" }), d.choices.sip.length ? null : "There is no SIP account yet. Create one first.");
    }
    /* promptField: what the caller hears: a text read by a voice, or a recording */
    function promptField(st, optional, help) {
      const voice = !!(d.tts && d.tts.available), now = () => (step(st.id) || st).prompt || {};
      const set = (v, key, quiet) => change((f) => { stepIn(f, st.id).prompt = v; }, key, quiet);
      const draw = (mode) => {
        const p = now(), hasText = !!(p.text || "").trim();
        const out = h("div", { class: "iv-prompt" }, h("div", { class: "kchips", role: "group", "aria-label": "What the caller hears" },
          [["text", "Read a text"], ["audio", "Play a recording"]].map(([k, l]) => h("button", { type: "button", class: "kchip", "aria-pressed": String(k === mode), "data-k": "pm-" + k,
            onclick: () => { if (k === mode) return; const o = draw(k); out.replaceWith(o); o.querySelector(`[data-k="pm-${k}"]`).focus(); } }, l))));
        if (mode === "text") {
          const count = h("small", {});
          const ta = h("textarea", { class: "plain", rows: 4, maxlength: MAX_TEXT, "data-k": "text", "aria-label": "Text to read",
            placeholder: { digits: "For sales press 1, for support press 2.", voicemail: "Please leave a message after the tone.", hangup: "Thank you for calling. Goodbye.", queue: "Please hold, somebody will be with you soon." }[st.type] || "Thank you for calling." });
          const tell = () => {
            count.textContent = voice ? `${[...ta.value].length} of ${MAX_TEXT} characters. The voice is made when you save.` : (d.tts && d.tts.reason) || "No voice is set up, so a text cannot be read. Use a recording.";
            count.className = voice ? "" : "ferr";
          };
          ta.value = p.text || ""; tell();
          ta.oninput = () => { set(ta.value ? { text: ta.value } : {}, `${st.id}.text`, true); tell(); };
          out.append(ta, count);
          return out;
        }
        const list = d.choices.audio, cur = list.find((a) => a.id === p.audio_id);
        const sel2 = h("select", { "data-k": "audio", "aria-label": "Recording", onchange: () => set(sel2.value ? { audio_id: Number(sel2.value) } : {}, "", false) },
          h("option", { value: "" }, !list.length ? "No recordings yet" : optional ? "No recording" : "Choose a recording"),
          p.audio_id && !cur ? h("option", { value: p.audio_id, selected: true }, "Deleted recording") : null,
          list.map((a) => h("option", { value: a.id, selected: a === cur || null }, `${a.name} (${fmtDur(a.seconds)})`)));
        out.append(sel2);
        if (hasText && !p.audio_id) out.append(h("small", {}, "The text is still used until you choose a recording."));
        if (cur) out.append(player(audioURL(ctx, cur)));
        if (edit) out.append(h("div", { class: "iv-up" }, uploadButton(ctx, "Upload a WAV file", "btn xs", () => d.ivr.customer_id, (row) => {
          if (!row || !row.id) return;
          d.choices.audio.push({ name: "New recording", seconds: 0, ...row });
          set({ audio_id: row.id }, "", false);
        })));
        return out;
      };
      const p = now();
      return h("div", { class: "field iv-field" }, h("span", {}, optional ? "What the caller hears (optional)" : "What the caller hears"),
        draw(p.audio_id ? "audio" : (p.text || "").trim() || voice ? "text" : "audio"), help ? h("small", {}, help) : null);
    }
    /* keysField: which key leads where */
    function keysField(st) {
      const L = st.links || {}, free = freeKey(st);
      const move = (from, to) => change((f) => { const x = stepIn(f, st.id); x.links = Object.fromEntries(Object.entries(x.links).map(([k, v]) => [k === from ? to : k, v])); });
      const drop = (k) => change((f) => { const x = stepIn(f, st.id); x.links = { ...x.links }; delete x.links[k]; });
      const x = (k, label) => h("button", { class: "btn xs ghost iv-x", type: "button", "aria-label": `Remove ${label}`, title: "Remove", onclick: () => drop(k) }, icon("l-x"));
      const rows = KEYS.filter((k) => k in L).map((k) => {
        const pick = h("select", { class: "mono", "aria-label": "Key", "data-k": "key-" + k, onchange: () => move(k, pick.value) }, KEYS.filter((o) => o === k || !(o in L)).map((o) => h("option", { value: o, selected: o === k || null }, o)));
        return h("div", { class: "iv-key" }, pick, goSelect(st, k, `Key ${k}`), x(k, `key ${k}`));
      });
      if ("any" in L) rows.push(h("div", { class: "iv-key any" }, h("span", {}, "Any other"), goSelect(st, "any", "Any other key"), x("any", "any other key")));
      return h("div", { class: "field iv-field" }, h("span", {}, "Keys"),
        rows.length ? h("div", { class: "iv-keys" }, rows) : h("small", {}, "No keys yet. Add the first one."),
        edit ? h("div", { class: "iv-keyadd" },
          free ? h("button", { class: "btn xs", type: "button", "data-k": "addkey", onclick: () => { setLink(st.id, free, ""); host().querySelector(`[data-k="go-${free}"]`)?.focus(); } }, icon("l-plus"), `Add key ${free}`) : null,
          "any" in L ? null : h("button", { class: "btn xs", type: "button", "data-k": "addany", onclick: () => { setLink(st.id, "any", ""); host().querySelector('[data-k="go-any"]')?.focus(); } }, icon("l-plus"), "Any other key")) : null);
    }
    const host = () => sheetHost || panelBox;

    /* hoursField: the week. One line a day; a day can have several times; one day's times can be used for others. */
    function hoursField(st) {
      const week = () => (step(st.id) || st).week || {};
      const setWeek = (fn, quiet, key) => change((f) => { const x = stepIn(f, st.id), w = JSON.parse(JSON.stringify(x.week || {})); fn(w); x.week = Object.fromEntries(Object.entries(w).filter(([, v]) => v.length)); }, key || "", quiet);
      const full = ([a, b]) => a === "00:00" && b === "24:00";
      const use = (from, days) => setWeek((w) => { for (const day of days) w[day] = JSON.parse(JSON.stringify(w[from] || [])); });
      const line2 = ([day, label]) => {
        const times = week()[day] || [];
        const time = (i, j) => {
          const inp = h("input", { type: "time", value: hhmm(times[i][j]), required: true, disabled: !edit || null, "data-k": `${day}-${i}-${j}`, "aria-label": `${label}, ${j ? "until" : "from"}`,
            onchange: () => {
              if (!inp.value) { inp.value = hhmm(((week()[day] || [])[i] || times[i])[j]); return; }
              setWeek((w) => { w[day][i][j] = inp.value; }, true, `${st.id}.${day}.${i}.${j}`); mark();
            } });
          return inp;
        };
        const mark = () => ranges.forEach((r, i) => { const t = (week()[day] || [])[i]; r.classList.toggle("bad", !!t && t[0] === t[1]); r.querySelector(".iv-next")?.remove(); if (t && t[1] < t[0] && t[1] !== "00:00") r.append(h("small", { class: "iv-next" }, "until the next day")); });
        const ranges = times.map((t, i) => h("div", { class: "iv-range" }, full(t) ? h("span", { class: "iv-allday" }, "All day") : [time(i, 0), h("span", {}, "to"), time(i, 1)],
          edit ? h("button", { class: "btn xs ghost iv-x", type: "button", title: "Remove", "aria-label": `Remove this time on ${label}`, onclick: () => setWeek((w) => { w[day].splice(i, 1); }) }, icon("l-x")) : null));
        const open = times.length > 0;
        const sw = h("button", { class: "switch", type: "button", role: "switch", "aria-checked": String(open), "aria-label": `Open on ${label}`, "data-k": "day-" + day,
          onclick: () => setWeek((w) => { w[day] = open ? [] : JSON.parse(JSON.stringify(DAYS.map(([x]) => w[x]).find((x) => x && x.length) || [["09:00", "17:00"]])); }) }, h("i"));
        mark();
        return h("div", { class: "iv-day" + (open ? "" : " off") }, sw, h("b", {}, label), h("div", { class: "iv-ranges" }, open ? ranges : h("span", { class: "faint" }, "Closed")),
          edit ? rowMenu([
            { label: open ? "Add another time" : "Open this day", onSelect: () => setWeek((w) => { const have = w[day] || []; w[day] = [...have.filter((r) => !full(r)), have.length ? ["18:00", "20:00"] : ["09:00", "17:00"]]; }), disabled: times.length >= 6 },
            { label: "Open all day", onSelect: () => setWeek((w) => { w[day] = [["00:00", "24:00"]]; }) },
            { label: "Copy to Monday to Friday", onSelect: () => use(day, DAYS.slice(0, 5).map(([x]) => x)) },
            { label: "Copy to every day", onSelect: () => use(day, DAYS.map(([x]) => x)) }], `More for ${label}`) : null);
      };
      const zones = (() => { try { return Intl.supportedValuesOf("timeZone"); } catch { return []; } })();
      const tz = h("select", { disabled: !edit || null, onchange: () => setter(st, "tz")(tz.value) }, [...new Set(["UTC", st.tz || "UTC", myZone(), ...zones])].map((z) => h("option", { value: z, selected: z === (st.tz || "UTC") || null }, z.replace(/_/g, " "))));
      const days = st.holidays || [];
      const addDay = h("input", { type: "date", "aria-label": "Closed date", "data-k": "holiday" });
      const putDay = () => { if (addDay.value && !days.includes(addDay.value)) setter(st, "holidays", false)([...days, addDay.value].sort()); };
      addDay.onkeydown = (e) => { if (e.key === "Enter") { e.preventDefault(); putDay(); } };
      return [block("Time zone", picker(tz, { label: "Time zone" }), "The clock the hours go by."),
        h("div", { class: "field iv-field" }, h("span", {}, "Opening hours"), edit ? h("div", { class: "iv-keyadd" }, h("button", { class: "btn xs", type: "button", "data-k": "wk", onclick: () => use("mon", DAYS.slice(0, 5).map(([x]) => x)) }, "Monday's hours on weekdays"),
            h("button", { class: "btn xs", type: "button", "data-k": "all", onclick: () => use("mon", DAYS.map(([x]) => x)) }, "Monday's hours every day")) : null,
          h("div", { class: "iv-week" }, DAYS.map(line2))),
        h("div", { class: "field iv-field" }, h("span", {}, "Closed on these dates"),
          days.length ? h("div", { class: "iv-dates" }, days.map((x) => h("span", { class: "iv-date" }, h("span", { class: "mono" }, x), edit ? h("button", { type: "button", "aria-label": `Remove ${x}`, onclick: () => setter(st, "holidays", false)(days.filter((y) => y !== x)) }, icon("l-x")) : null))) : null,
          edit ? h("div", { class: "iv-dateadd" }, addDay, h("button", { class: "btn xs", type: "button", onclick: putDay }, "Add date")) : null,
          h("small", {}, "Holidays: the whole day counts as closed."))];
    }

    function stepForm(st) {
      const label = h("input", { type: "text", value: st.label || "", maxlength: 60, placeholder: typeOf(st).name, "data-k": "label", oninput: () => setter(st, "label")(label.value) });
      const outs = (list) => list.map(([n, l]) => block(l, goSelect(st, n, l)));
      const waits = "Then the caller goes on at “Nobody answered”.";
      const body = {
        announce: () => [promptField(st), sect("Then"), outs([["next", "Go on to"]])],
        digits: () => [promptField(st, false, "Callers can press a key while it still plays."), keysField(st),
          h("div", { class: "iv-two" }, numField(st, "wait_secs", "Wait for a key (seconds)", 1, 30), numField(st, "tries", "Play it at most (times)", 1, 10)),
          sect("After the last try"), outs([["timeout", "No key pressed"], ["invalid", "A wrong key"]])],
        hours: () => [hoursField(st), sect("Then"), outs([["open", "When open"], ["closed", "When closed"]])],
        sip: () => [membersField(st), numField(st, "ring_secs", "Ring for (seconds)", 5, 120), sect("Then"), outs([["next", "Nobody answered"]])],
        ring_group: () => [membersField(st), numField(st, "ring_secs", "Ring for (seconds)", 5, 120, `All phones ring together, 5 to 120 seconds. ${waits}`), sect("Then"), outs([["next", "Nobody answered"]])],
        queue: () => [membersField(st), promptField(st, true, "Said once, before the music."),
          numField(st, "wait_secs", "Longest wait (seconds)", 10, 3600, `From 10 to 3600. ${waits}`), h("div", { class: "iv-two" }, numField(st, "ring_secs", "Ring each time (seconds)", 5, 60), numField(st, "max_calls", "Callers waiting at most", 1, 100)),
          sect("Then"), outs([["next", "Nobody answered, or the queue is full"]])],
        forward: () => {
          const n = h("input", { type: "text", inputmode: "tel", autocomplete: "off", value: phoneNum(st.number || ""), placeholder: "14155550100", "data-k": "number", oninput: () => setter(st, "number")(phoneNum(n.value)), onchange: () => { n.value = phoneNum(n.value); } });
          return [field("Phone number", n, ctx.portal ? "With country code. Billed as a normal outgoing call at your price." : "With country code. Billed as a normal outgoing call at the customer's price."), numField(st, "ring_secs", "Ring for (seconds)", 5, 120), sect("Then"), outs([["next", "Nobody answered"]])];
        },
        voicemail: () => {
          const m = h("input", { type: "email", autocomplete: "off", value: st.email || "", placeholder: "office@example.com", "data-k": "email", oninput: () => setter(st, "email")(m.value.trim()) });
          return [promptField(st, true, "A beep follows, then the caller speaks. The # key ends the message."), numField(st, "max_secs", "Longest message (seconds)", 5, 300),
            field("Mail new messages to", m, ctx.portal ? "Optional. Messages are always under Numbers, Voicemail." : "Optional. Messages are always under Voicemail.")];
        },
        menu: () => {
          const list = d.choices.ivrs.filter((x) => x.id !== d.ivr.id);
          if (st.menu_id === d.ivr.id) list.unshift({ id: d.ivr.id, name: "This IVR, from the start", enabled: true });
          const m = h("select", { "data-k": "menu", onchange: () => setter(st, "menu_id", false)(Number(m.value) || 0) }, h("option", { value: "" }, list.length ? "Choose an IVR" : "There is no other IVR yet"),
            st.menu_id && !list.some((x) => x.id === st.menu_id) ? h("option", { value: st.menu_id, selected: true }, "Deleted IVR") : null,
            list.map((x) => h("option", { value: x.id, selected: x.id === st.menu_id || null }, x.name + (x.enabled ? "" : " (switched off)"))));
          const to = list.find((x) => x.id === st.menu_id);
          return [field("Go on in", m, to && !to.enabled ? "That IVR is switched off. Switch it on first." : "The caller starts at its first step.")];
        },
        hangup: () => [promptField(st, true, "Played before the call ends.")],
      }[st.type];
      return h("div", {},
        h("div", { class: "iv-fh" }, chip(st.type), h("div", {}, h("b", {}, typeOf(st).name), h("small", {}, flow().entry === st.id ? "The call starts here" : typeOf(st).about)),
          edit ? rowMenu([flow().entry === st.id ? null : { label: "Start the call here", icon: "l-power", onSelect: () => change((f) => { f.entry = st.id; }) },
            { label: "Copy this step", icon: "l-copy", onSelect: () => copyStep(st.id) },
            { label: "Delete this step", icon: "l-trash", destructive: true, onSelect: () => { sheetHost?.closeSheet(); removeStep(st.id); } }], "More for this step") : null),
        h("div", { class: "iv-stepprobs", hidden: true }),
        h("fieldset", { class: "form iv-form", disabled: !edit || null }, body ? body() : null, sect("Name"), field("Name of this step", label, "Optional. Shown in the drawing, in Live Calls and in call records.")));
    }

    // --- the test call: the server walks the drawing as it is now; nothing is saved and nobody is called
    const test = (() => {
      let acts = [], res = null, err = null, at = "", running = false, busyNow = false, seq = 0, asked = "", where = null;
      const zone = () => (flow().steps.find((st) => st.type === "hours") || {}).tz || "UTC"; // the clock the server reads "at" on
      // how each ring ended, in order, by "<ivr id>:<step id>": another IVR can have equal step ids, a step can ring twice
      const ringKey = (ev) => `${ev.ivr_id || Number(id)}:${ev.step}`;
      const outcomes = () => { const out = {}; for (const a of acts) if (a.ring) out[a.ring] = out[a.ring] ? `${out[a.ring]},${a.is}` : a.is; return out; };
      async function run2() {
        const my = ++seq; busyNow = true; err = null; asked = JSON.stringify(flow()); paint(where);
        const body = { ivr_id: Number(id), flow: flow(), keys: acts.filter((a) => a.key != null).map((a) => a.key), outcomes: outcomes() };
        if (!ctx.portal) body.customer_id = d.ivr.customer_id;
        if (at) body.at = at;
        try { const r = await ctx.api("POST", "ivrs/simulate", body); if (my !== seq) return; res = r; }
        catch (e) { if (my !== seq) return; err = e; }
        busyNow = false; paint(where); canvas.paintPath();
      }
      /* The server walks on by itself after phones ring ("nobody answered"). The screen stops there until the person
         says whether somebody answers: what comes after that moment is held back. */
      function seen() {
        const all = (res && res.events) || [], left = {};
        for (const a of acts) if (a.ring) left[a.ring] = (left[a.ring] || 0) + 1;
        const i = all.findIndex((ev) => ev.kind === "ring" && !(left[ringKey(ev)]-- > 0));
        return i < 0 ? { events: all, ringing: null } : { events: all.slice(0, i + 1), ringing: all[i] };
      }
      const act = (a) => { acts.push(a); run2(); };
      const start = () => { acts = []; res = null; running = true; run2(); };
      const stopCall = () => { seq++; running = false; busyNow = false; res = null; err = null; acts = []; paint(where); canvas.paintPath(); };
      const ICON = { play: "l-iv-announce", ring: "l-phone", talked: "l-phone", noanswer: "l-iv-hangup", voicemail: "l-iv-voicemail", menu: "l-iv-menu" };
      const mine = (ev) => (ev.ivr_id ? null : step(ev.step)); // a step of the drawing, not of another IVR the call went on in
      const lineOf = (ev) => {
        const st = mine(ev), says = st && ev.text.startsWith(nameOf(st) + ": ") ? ev.text.slice(nameOf(st).length + 2) : ev.text;
        return h("li", { class: "k-" + ev.kind }, h("i", { class: "iv-chip" + (ev.kind === "ring" || ev.kind === "talked" ? " ok" : "") }, icon(ICON[ev.kind] || (st ? typeOf(st).icon : "l-iv-go"))),
          h("div", {}, st ? h("button", { type: "button", class: "iv-log-s", title: "Show this step", onclick: () => canvas.show(ev.step, true) }, own(nameOf(st))) : null, own(says ? says[0].toUpperCase() + says.slice(1) : "")));
      };
      function paint(el) {
        if (!el || tab !== "test") return;
        where = el;
        const focus = el.contains(document.activeElement) ? document.activeElement.dataset.k : null;
        const { events, ringing } = seen(), wait = !ringing && res && res.waiting, over = running && res && !ringing && !wait;
        const when = h("input", { type: "datetime-local", value: at, "data-k": "at", "aria-label": "Time of the call", onchange: () => { at = when.value; if (running) run2(); else paint(el); } });
        const canKey = running && !!wait && !busyNow;
        const press = (k) => h("button", { type: "button", class: "iv-k mono", disabled: !canKey, "data-k": "k" + k, onclick: () => act({ key: k }) }, k);
        const status = !running ? "" : err ? "" : ringing ? "Ringing" : wait ? `Waiting for a key, ${wait.secs} s` : over ? "Call over" : "Calling…";
        el.replaceChildren(h("div", { class: "iv-test", onkeydown: (e) => {
          if (e.target.closest("input,select") || e.ctrlKey || e.metaKey || e.altKey || !KEYS.includes(e.key) || !canKey) return;
          e.preventDefault(); act({ key: e.key });
        } },
          h("div", { class: "form iv-form" }, field("Time of the call", h("div", { class: "iv-when" }, when, at ? h("button", { class: "btn xs", type: "button", onclick: () => { at = ""; if (running) run2(); else paint(el); } }, "Now") : null),
            at ? `The clock in ${zone().replace(/_/g, " ")}.` : "Now. Choose another time to try your office hours.")),
          !running ? h("div", { class: "iv-ready" }, h("p", { class: "iv-p" }, "Walk through the IVR as a caller. It uses the drawing as it is now, saved or not. No real call is made and nothing is charged."),
            h("button", { class: "btn primary", type: "button", "data-k": "start", disabled: !flow().steps.length || null, onclick: start }, icon("l-phone"), "Start the test call")) : [
            h("div", { class: "iv-line" + (over ? " over" : "") }, h("i"), h("b", { role: "status" }, status), h("span", { class: "flex" }),
              acts.length ? h("button", { class: "btn xs ghost", type: "button", "data-k": "back", onclick: () => { acts.pop(); run2(); } }, "One step back") : null),
            h("ol", { class: "iv-log", "aria-live": "polite" }, events.map(lineOf),
              over && !err ? h("li", { class: "end" }, h("i", { class: "iv-chip crit" }, icon("l-iv-hangup")), h("div", {}, own((res && res.ended) || "The call ended."))) : null),
            err ? h("div", { class: "iv-note bad", role: "alert" }, h("span", {}, err.status ? err.message : "The server did not answer."), h("button", { class: "btn xs", type: "button", "data-k": "again", onclick: run2 }, "Try again")) : null,
            ringing ? h("div", { class: "iv-acts" }, h("button", { class: "btn", type: "button", "data-k": "yes", disabled: busyNow, onclick: () => act({ ring: ringKey(ringing), is: "talked" }) }, "Somebody answers"),
              h("button", { class: "btn", type: "button", "data-k": "no", disabled: busyNow, onclick: () => act({ ring: ringKey(ringing), is: "noanswer" }) }, "Nobody answers")) : null,
            over || ringing ? null : h("div", { class: "iv-pad", role: "group", "aria-label": "Phone keys" }, KEYS.slice(0, 9).map(press), press("*"), press("0"), press("#")),
            h("div", { class: "iv-acts" }, canKey ? h("button", { class: "btn", type: "button", "data-k": "nokey", onclick: () => act({ key: "" }) }, "Press nothing") : null,
              over ? h("button", { class: "btn primary", type: "button", "data-k": "start", onclick: start }, "Call again") : null,
              h("button", { class: "btn" + (over ? "" : " danger"), type: "button", "data-k": "hang", onclick: stopCall }, over ? "Close" : "Hang up"))]));
        const log = el.querySelector(".iv-log"); if (log) log.scrollTop = log.scrollHeight;
        const keep = focus && el.querySelector(`[data-k="${CSS.escape(focus)}"]:not(:disabled)`);
        if (keep) keep.focus({ preventScroll: true });
        else if (focus && !busyNow) el.querySelector('[data-k="yes"],[data-k="nokey"],[data-k="start"]')?.focus({ preventScroll: true });
      }
      const again = debounce(() => { if (running && tab === "test" && JSON.stringify(flow()) !== asked) run2(); }, 300);
      return {
        paint: (el) => { where = el; paint(el); again(); }, flowChanged: again,
        path: () => { if (!running || tab !== "test" || !res) return null; const { events } = seen(); const ids = events.filter(mine).map((e) => e.step); return { ids: new Set(ids), now: ids[ids.length - 1] }; },
      };
    })();

    // --- the drawing
    function makeCanvas() {
      const lines = s("svg", { class: "iv-lines", "aria-hidden": "true" }), boxes = h("div"), over = h("div");
      const world = h("div", { class: "iv-world" }, lines, boxes, over);
      const zoomBtn = (label, ic, fn) => h("button", { class: "btn xs", type: "button", title: label, "aria-label": label, onclick: fn }, icon(ic));
      const pct = h("button", { class: "btn xs mono", type: "button", title: "Show in full size", onclick: () => zoomTo(1) }, "100%");
      const tools = h("div", { class: "iv-zoom", role: "group", "aria-label": "Zoom" }, zoomBtn("Zoom out (-)", "l-iv-minus", () => zoomTo(z / 1.25)), pct, zoomBtn("Zoom in (+)", "l-plus", () => zoomTo(z * 1.25)), zoomBtn("Show the whole drawing (0)", "l-iv-fit", () => fit()));
      const spot = h("span", { class: "iv-spot", tabindex: "-1" }); // where a line was dropped: the menu opens here
      const empty = h("div", { class: "iv-empty" });
      const el = h("div", { class: "iv-canvas", role: "group", "aria-label": "Drawing of the call", tabindex: "-1" }, world, empty, tools, spot);
      let px = 30, py = 30, z = 1, fitted = false;
      let act = null;           // what the pointer does now: {mode: "pan"|"box"|"wire"|"pinch", ...}
      const fingers = new Map(); // pointers that are down, for the pinch
      let raf = 0;

      const look = () => {
        world.style.setProperty("transform", `translate(${px}px,${py}px) scale(${z})`);
        el.style.setProperty("background-position", `${px}px ${py}px`);
        el.style.setProperty("background-size", `${20 * z}px ${20 * z}px`);
        pct.textContent = Math.round(z * 100) + "%";
      };
      const rect = () => el.getBoundingClientRect();
      const toWorld = (cx, cy) => { const r = rect(); return { x: (cx - r.left - px) / z, y: (cy - r.top - py) / z }; };
      /* zoomTo keeps the point under the pointer (or the middle) where it is */
      function zoomTo(to, cx, cy) {
        const r = rect(), nz = Math.max(.25, Math.min(1.75, to)), x = cx == null ? r.width / 2 : cx - r.left, y = cy == null ? r.height / 2 : cy - r.top;
        px = x - (x - px) * nz / z; py = y - (y - py) * nz / z; z = nz; look();
      }
      /* fit shows the whole drawing. open keeps it readable: a big one starts at its first step instead of shrinking. */
      function fit(open) {
        const r = rect(), list = flow().steps, entry = step(flow().entry);
        if (!r.width) return;
        fitted = true;
        if (!list.length) { px = py = 30; z = 1; look(); return; }
        const x0 = Math.min(...list.map((q) => q.x)), y0 = Math.min(...list.map((q) => q.y)), x1 = Math.max(...list.map((q) => q.x + BOX.w)), y1 = Math.max(...list.map((q) => q.y + boxH(q)));
        z = Math.max(.25, Math.min(1, (r.width - 70) / (x1 - x0), (r.height - 90) / (y1 - y0)));
        if (open && z < .8 && entry) { z = .8; px = 34 - entry.x * z; py = Math.max(30 - y0 * z, r.height * .38 - (entry.y + BOX.head) * z); look(); return; }
        px = (r.width - (x1 - x0) * z) / 2 - x0 * z; py = Math.max(24, (r.height - 40 - (y1 - y0) * z) / 2) - y0 * z; look();
      }
      new ResizeObserver(() => { if (!fitted) fit(true); }).observe(el);

      const at = (st) => (act && act.mode === "box" && act.id === st.id && act.moved ? { x: act.x, y: act.y } : st);
      const dotOf = (st, out) => { const p = at(st), i = outsOf(st).findIndex(([n]) => n === out); return { x: p.x + BOX.w, y: p.y + BOX.head + BOX.pad + (i + .5) * BOX.row, i }; };
      /* road: the way of a line: a curve to a box on the right; for a box behind, round the outside with soft corners */
      function road(st, out, to) {
        const a = dotOf(st, out), p = at(to), x2 = p.x - 3, y2 = p.y + BOX.head / 2, tip = `M${x2 - 7} ${y2 - 4.5}L${x2} ${y2}L${x2 - 7} ${y2 + 4.5}`;
        if (x2 >= a.x + 26) {
          const dx = Math.max(26, Math.min(130, (x2 - a.x) / 2));
          return { d: `M${a.x} ${a.y}C${a.x + dx} ${a.y} ${x2 - dx} ${y2} ${x2} ${y2}${tip}`, x: (a.x + x2) / 2, y: (a.y + y2) / 2 };
        }
        const me = at(st), low = me.y + boxH(st), toLow = p.y + boxH(to), off = 18 + (a.i % 5) * 6;
        const mid = p.y > low + 16 ? (low + p.y) / 2 : me.y > toLow + 16 ? (toLow + me.y) / 2 : Math.max(low, toLow) + off;
        const pts = [[a.x, a.y], [a.x + off, a.y], [a.x + off, mid], [x2 - off, mid], [x2 - off, y2], [x2, y2]];
        let d = `M${pts[0]}`;
        for (let i = 1; i < pts.length - 1; i++) {
          const [q, c, n] = [pts[i - 1], pts[i], pts[i + 1]], r = Math.min(10, Math.hypot(c[0] - q[0], c[1] - q[1]) / 2, Math.hypot(n[0] - c[0], n[1] - c[1]) / 2);
          const toward = (o) => { const l = Math.hypot(o[0] - c[0], o[1] - c[1]) || 1; return `${c[0] + (o[0] - c[0]) * r / l} ${c[1] + (o[1] - c[1]) * r / l}`; };
          d += `L${toward(q)}Q${c[0]} ${c[1]} ${toward(n)}`;
        }
        return { d: `${d}L${x2} ${y2}${tip}`, x: (a.x + x2) / 2, y: mid };
      }
      function drawLines() {
        const out = [], top = [];
        let pill = null;
        for (const st of flow().steps) for (const [n, label] of outsOf(st)) {
          const to = step((st.links || {})[n]);
          if (!to) continue;
          const on = line && line.from === st.id && line.out === n, near = on || (sel && (sel === st.id || sel === to.id)), way = road(st, n, to);
          (near ? top : out).push(s("g", { class: "iv-line-g" + (on ? " on" : near ? " near" : ""), "data-from": st.id, "data-out": n }, s("path", { class: "hit", d: way.d }), s("path", { class: "ln", d: way.d }), s("title", {}, `${nameOf(st)}, ${label}: ${nameOf(to)}`)));
          if (on) pill = h("div", { class: "iv-pill" }, h("span", {}, label), edit ? h("button", { type: "button", title: "Remove this line (Delete)", "aria-label": "Remove this line", onclick: cutLine }, icon("l-x")) : null);
          if (on) { pill.style.setProperty("left", way.x + "px"); pill.style.setProperty("top", way.y + "px"); }
        }
        if (act && act.mode === "wire" && act.moved) {
          const a = dotOf(step(act.id), act.out), dx = Math.max(26, Math.abs(act.wx - a.x) / 2);
          top.push(s("path", { class: "iv-wire", d: `M${a.x} ${a.y}C${a.x + dx} ${a.y} ${act.wx - dx} ${act.wy} ${act.wx} ${act.wy}` }));
        }
        lines.replaceChildren(...out, ...top);
        over.replaceChildren(...(pill ? [pill] : []));
      }
      function boxOf(st, probs) {
        const bad = probs.filter((p) => p.step === st.id), [sum, missing] = summary(d, st), L = st.links || {}, first = flow().entry === st.id;
        const name = `${nameOf(st)}. ${st.label ? typeOf(st).name + ". " : ""}${sum}.${first ? " The call starts here." : ""}${bad.length ? " Problem: " + bad.map((p) => p.text).join(" ") : ""}`;
        const el2 = h("div", { class: "iv-box" + (sel === st.id ? " on" : "") + (bad.length ? " wrong" : ""), "data-id": st.id, tabindex: "0", role: "button", "aria-label": name, "aria-pressed": String(sel === st.id) },
          first ? h("span", { class: "iv-start" }, "Call starts here") : null, h("i", { class: "iv-in" }),
          h("div", { class: "iv-bh" }, chip(st.type), h("div", { class: "iv-bt" }, h("b", {}, st.label ? own(st.label) : typeOf(st).name), own(sum, "iv-sum" + (missing ? " bad" : ""))),
            bad.length ? h("span", { class: "iv-warn", title: bad.map((p) => p.text[0].toUpperCase() + p.text.slice(1)).join("\n") }, icon("l-alert")) : null),
          rowsOf(st) ? h("div", { class: "iv-outs" }, outsOf(st).map(([n, l]) => {
            const lost = n in L && !L[n];
            return h("div", { class: "iv-out" + (L[n] ? " to" : "") + (lost ? " bad" : ""), "data-out": n, title: edit ? (L[n] ? "Drag to another step" : "Click to add a step, or drag to a step") : null }, h("span", {}, l), L[n] ? null : h("em", {}, lost ? "no step yet" : "call ends"), h("i", { class: "iv-dot" }));
          }), st.type === "digits" && freeKey(st) && edit ? h("button", { class: "iv-addkey", type: "button", tabindex: "-1", onclick: (e) => { e.stopPropagation(); setLink(st.id, freeKey(st), ""); } }, icon("l-plus"), `Key ${freeKey(st)}`) : null) : null);
        el2.style.setProperty("left", at(st).x + "px"); el2.style.setProperty("top", at(st).y + "px"); el2.style.setProperty("height", boxH(st) + "px");
        return el2;
      }
      const boxEl = (id2) => boxes.querySelector(`[data-id="${CSS.escape(id2)}"]`);
      function paintBoxes(probs) {
        const focus = document.activeElement && boxes.contains(document.activeElement) ? document.activeElement.closest(".iv-box")?.dataset.id : null;
        const [main, loose] = callOrder(flow());
        boxes.replaceChildren(...[...main, ...loose].map((st) => boxOf(st, probs)));
        empty.replaceChildren(...(flow().steps.length ? [] : [firstStep()])); empty.hidden = !!flow().steps.length;
        drawLines(); paintPath(); look();
        if (focus) (boxEl(focus) || el).focus({ preventScroll: true });
      }
      function paintPath() {
        const p = test.path();
        el.classList.toggle("testing", !!p);
        for (const b of boxes.children) { b.classList.toggle("been", !!p && p.ids.has(b.dataset.id)); b.classList.toggle("now", !!p && p.now === b.dataset.id); }
        if (p && p.now) show(p.now);
      }
      function show(id2, flash) {
        const st = step(id2), r = rect(), b = boxEl(id2);
        if (!st || !r.width) return;
        const x = px + st.x * z, y = py + st.y * z, w = BOX.w * z, ht = boxH(st) * z;
        if (x < 12 || y < 24 || x + w > r.width - 12 || y + ht > r.height - 12) { px += r.width / 2 - (x + w / 2); py += Math.max(24, r.height / 2 - ht / 2) - y; look(); }
        if (flash && b) { b.classList.remove("flash"); void b.offsetWidth; b.classList.add("flash"); }
      }

      // pointer: drag a box, draw a line from a dot, pan on the empty drawing, two fingers zoom
      const lineAt = (t) => t.closest(".iv-line-g");
      el.addEventListener("pointerdown", (e) => {
        if (e.target.closest(".iv-zoom,.iv-empty button,.iv-addkey,.iv-pill") || (e.pointerType === "mouse" && e.button > 1)) return;
        fingers.set(e.pointerId, { x: e.clientX, y: e.clientY });
        el.setPointerCapture(e.pointerId);
        if (fingers.size === 2) {
          const [a, b] = [...fingers.values()], had = act;
          act = { mode: "pinch", dist: Math.hypot(a.x - b.x, a.y - b.y) || 1, z, mx: (a.x + b.x) / 2, my: (a.y + b.y) / 2 };
          if (had && had.moved) paintBoxes(problems());
          return;
        }
        if (fingers.size > 2) return;
        const box = e.target.closest(".iv-box"), out = e.target.closest(".iv-out"), g = lineAt(e.target);
        act = { mode: "pan", x0: e.clientX, y0: e.clientY, cx: e.clientX, cy: e.clientY, px, py, moved: false, line: g ? { from: g.dataset.from, out: g.dataset.out } : null };
        if (e.button === 1) return;
        if (out && edit) Object.assign(act, { mode: "wire", id: box.dataset.id, out: out.dataset.out, wx: 0, wy: 0 });
        else if (box) { const st = step(box.dataset.id); Object.assign(act, { mode: edit ? "box" : "look", id: st.id, sx: st.x, sy: st.y, x: st.x, y: st.y }); }
      });
      const follow = () => {
        const p = toWorld(act.cx, act.cy);
        if (act.mode === "box") {
          const from = act.grab || (act.grab = { x: (act.x0 - rect().left - act.px) / z - act.sx, y: (act.y0 - rect().top - act.py) / z - act.sy });
          const near = act.free ? Math.round : snap;
          act.x = near(p.x - from.x); act.y = near(p.y - from.y);
          const b = boxEl(act.id);
          if (b) { b.style.setProperty("left", act.x + "px"); b.style.setProperty("top", act.y + "px"); b.classList.add("drag"); }
        } else {
          act.wx = p.x; act.wy = p.y;
          const hit = document.elementsFromPoint(act.cx, act.cy).map((n) => n.closest?.(".iv-box")).find(Boolean);
          act.over = hit && boxes.contains(hit) ? hit.dataset.id : null;
          for (const b of boxes.children) b.classList.toggle("drop", b.dataset.id === act.over);
        }
        drawLines();
      };
      /* near the edge the drawing moves along, so a line reaches a step that is out of sight */
      const edge = () => {
        raf = 0;
        if (!act || !act.moved || !["box", "wire"].includes(act.mode)) return;
        const r = rect(), by = (v, lo, hi) => (v < lo + 30 ? Math.min(12, (lo + 30 - v) / 3) : v > hi - 30 ? -Math.min(12, (v - hi + 30) / 3) : 0);
        const dx = by(act.cx, r.left, r.right), dy = by(act.cy, r.top, r.bottom);
        if (dx || dy) { px += dx; py += dy; look(); follow(); }
        raf = requestAnimationFrame(edge);
      };
      el.addEventListener("pointermove", (e) => {
        if (!fingers.has(e.pointerId) || !act) return;
        fingers.set(e.pointerId, { x: e.clientX, y: e.clientY });
        if (act.mode === "pinch") {
          if (fingers.size < 2) return;
          const [a, b] = [...fingers.values()], mx = (a.x + b.x) / 2, my = (a.y + b.y) / 2;
          px += mx - act.mx; py += my - act.my; act.mx = mx; act.my = my;
          zoomTo(act.z * Math.hypot(a.x - b.x, a.y - b.y) / act.dist, mx, my);
          return;
        }
        act.cx = e.clientX; act.cy = e.clientY; act.free = e.altKey;
        if (!act.moved) {
          if (Math.hypot(act.cx - act.x0, act.cy - act.y0) < (e.pointerType === "touch" ? 8 : 4)) return;
          act.moved = true; el.classList.add("busy");
        }
        if (act.mode === "pan" || act.mode === "look") { px = act.px + act.cx - act.x0; py = act.py + act.cy - act.y0; look(); return; }
        follow();
        if (!raf) raf = requestAnimationFrame(edge);
      });
      function release(e, dropped) {
        if (!fingers.delete(e.pointerId) || !act) return;
        const a = act;
        if (a.mode === "pinch") { if (!fingers.size) act = null; return; }
        act = null; el.classList.remove("busy");
        for (const b of boxes.children) b.classList.remove("drop", "drag");
        if (!dropped) { paintBoxes(problems()); return; }
        if (a.mode === "box" && a.moved) { change((f) => { const st = stepIn(f, a.id); st.x = a.x; st.y = a.y; }, "", true); drawLines(); return; }
        if ((a.mode === "box" || a.mode === "look") && !a.moved) { select(a.id); return; }
        if (a.mode === "wire") {
          const linked = step((step(a.id).links || {})[a.out]);
          if (!a.moved && linked) { sel = null; line = { from: a.id, out: a.out }; paint(); el.focus({ preventScroll: true }); return; }
          if (a.moved && a.over) { setLink(a.id, a.out, a.over); return; }
          const w = a.moved ? { x: a.wx, y: a.wy - BOX.head / 2 } : null, r = rect(), anchor = a.moved ? spot : boxEl(a.id).querySelector(`[data-out="${CSS.escape(a.out)}"] .iv-dot`);
          if (a.moved) { spot.style.setProperty("left", a.cx - r.left + "px"); spot.style.setProperty("top", a.cy - r.top + "px"); }
          drawLines();
          typeMenu(anchor, `${outLabel(a.out)}: add a step`, (t) => addAndOpen(t, { step: a.id, out: a.out }, w));
          return;
        }
        if (a.mode === "pan" && !a.moved) {
          if (a.line) { sel = null; line = a.line; paint(); el.focus({ preventScroll: true }); } else if (sel || line) { line = null; select(null); }
        }
      }
      el.addEventListener("pointerup", (e) => release(e, true));
      el.addEventListener("pointercancel", (e) => release(e, false));
      el.addEventListener("wheel", (e) => {
        e.preventDefault();
        const k = e.deltaMode === 1 ? 16 : 1;
        if (e.ctrlKey || e.metaKey) zoomTo(z * Math.exp(-Math.max(-60, Math.min(60, e.deltaY * k)) / 150), e.clientX, e.clientY);
        else { px -= (e.shiftKey && !e.deltaX ? e.deltaY : e.deltaX) * k; py -= (e.shiftKey && !e.deltaX ? 0 : e.deltaY) * k; look(); }
      }, { passive: false });
      el.addEventListener("focusin", (e) => { if (!act && e.target.matches(".iv-box:focus-visible")) show(e.target.dataset.id); }); // Tab may reach a box that is out of sight
      el.addEventListener("keydown", (e) => {
        if (e.target.closest(".iv-zoom,.iv-empty,.iv-pill,.rmenu")) return;
        const id2 = e.target.closest(".iv-box")?.dataset.id, by = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key];
        const did = () => { e.preventDefault(); e.stopPropagation(); };
        if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "d" && id2) { did(); copyStep(id2); return; }
        if (e.ctrlKey || e.metaKey || e.altKey) return;
        if (id2 && (e.key === "Enter" || e.key === " ")) { did(); select(id2, true); }
        else if (id2 && by) { did(); change((f) => { const st = stepIn(f, id2); st.x += by[0] * 20; st.y += by[1] * 20; }, "move-" + id2, true); show(id2); }
        else if (e.key === "Delete" || e.key === "Backspace") { if (line) { did(); cutLine(); } else if (id2) { did(); removeStep(id2); el.focus({ preventScroll: true }); } }
        else if (e.key === "Escape" && (sel || line)) { did(); line = null; select(null); }
        else if (e.key === "+" || e.key === "=") { did(); zoomTo(z * 1.25); }
        else if (e.key === "-") { did(); zoomTo(z / 1.25); }
        else if (e.key === "0") { did(); fit(); }
      });
      return { el, paint: paintBoxes, paintPath, fit, show, centre: () => { const r = rect(); return toWorld(r.left + r.width / 2, r.top + r.height / 2); } };
    }

    // --- the page around it
    /* size: the drawing takes the height that is left in the window; on a phone the list has its own height */
    function size() {
      if (narrow()) { work.style.removeProperty("height"); return; }
      const top = work.getBoundingClientRect().top + window.scrollY;
      work.style.setProperty("height", Math.max(440, window.innerHeight - top - 58) + "px");
    }
    let wasNarrow = narrow();
    window.addEventListener("resize", () => {
      size();
      if (wasNarrow === narrow()) return;
      wasNarrow = narrow(); sheetHost?.closeSheet(); paint();
    }, on);
    document.addEventListener("keydown", (e) => {
      if (!root.isConnected || !(e.ctrlKey || e.metaKey) || e.altKey || document.querySelector(".dialog")) return;
      const k = e.key.toLowerCase(), typing = e.target.matches?.("input:not([type=checkbox]),textarea");
      if (k === "s") { e.preventDefault(); if (canSave()) save(); }
      else if (!typing && edit && (k === "z" || k === "y")) { e.preventDefault(); if (k === "y" || e.shiftKey) redo(); else undo(); }
    }, on);

    const first = takeServer(d);
    doc = first; saved = JSON.stringify(first); keepExtras(first);
    try { view = localStorage.getItem("acs-ivr-view") || ""; } catch { /* private mode */ }
    let draft = null;
    try { draft = JSON.parse(sessionStorage.getItem(draftKey)); } catch { /* none, or private mode */ }
    if (edit && draft && draft.doc && JSON.stringify(draft.doc) !== saved) {
      const bring = () => { past.push(text()); doc = draft.doc; changed(false); canvas.fit(true); };
      if (draft.rev === d.ivr.rev) { past.push(saved); doc = draft.doc; note = { tone: "", text: "Your unsaved changes from before are back.", acts: [["Discard them", () => { past.push(text()); doc = JSON.parse(saved); changed(false); canvas.fit(); }]] }; }
      else note = { tone: "warn", text: "You have unsaved changes from before, but this IVR was saved again since then.", acts: [["Bring mine back", bring], ["Discard them", dropDraft]] };
    } else dropDraft();
    const close = () => {
      if (dirty()) { try { sessionStorage.setItem(draftKey, JSON.stringify({ rev: d.ivr.rev, doc })); } catch { /* private mode */ } }
      stop.abort(); if (openBuilder === me) openBuilder = null;
    };
    const me = { dirty: () => root.isConnected && dirty(), leave: () => { saved = text(); dropDraft(); close(); }, close };
    openBuilder = me;
    ctx.tabLabel?.(id, d.ivr.name);
    root.replaceChildren(page);
    paint();
    canvas.fit(true);
  }

  // ------------------------------------------------------------------ the IVRs and their recordings
  const param = (k) => new URLSearchParams(location.hash.split("?")[1] || "").get(k);
  const audioURL = (ctx, a) => a.url || `${ctx.base}ivr-audio/${a.id}/play`;
  const owners = (ctx) => (ctx.portal ? [] : [{ name: "customer_id", label: "All customers", options: (ctx.customers || []).map((c) => [c.id, c.name]) }]);
  const ownerField = (ctx) => (ctx.portal ? null : { name: "customer_id", label: "Customer", type: "select", int: true, required: true, search: true, placeholder: "Choose a customer",
    options: [["", "Choose a customer"], ...(ctx.customers || []).map((c) => [c.id, c.name])] });
  const stateBadge = (r) => (r.problems ? h("span", { class: "badge " + (r.enabled ? "err" : "warn"), title: "Open it to see what is missing" }, `${r.problems} ${r.problems === 1 ? "problem" : "problems"}`)
    : h("span", { class: "badge " + (r.enabled ? "ok" : "") }, r.enabled ? "On" : "Off"));
  const STARTS = [["menu", "l-iv-digits", "Menu", "Press 1 to talk to us, 2 to leave a message."], ["hours", "l-iv-hours", "Office hours", "Rings a phone when you are open, takes a message when closed."],
    ["empty", "l-plus", "Empty", "Start with a blank drawing."]];

  function createForm(ctx) {
    const f = form([ownerField(ctx), { name: "name", label: "Name", required: true, placeholder: "Main line" }], {});
    f.inputs.name.maxLength = 80;
    let start = "menu";
    const cards = h("div", { class: "iv-starts", role: "radiogroup", "aria-label": "Start with" });
    const draw = () => cards.replaceChildren(...STARTS.map(([k, ic, l, about]) => h("button", { type: "button", role: "radio", class: "iv-startcard", "aria-checked": String(k === start), tabindex: k === start ? "0" : "-1",
      onclick: () => { start = k; draw(); cards.querySelector('[aria-checked="true"]').focus(); },
      onkeydown: (e) => { const by = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[e.key]; if (!by) return; e.preventDefault(); start = STARTS[(STARTS.findIndex(([x]) => x === start) + by + STARTS.length) % STARTS.length][0]; draw(); cards.querySelector('[aria-checked="true"]').focus(); } },
      h("i", { class: "iv-chip acc" }, icon(ic)), h("span", {}, h("b", {}, l), h("small", {}, about)))));
    draw();
    const go = busy(async () => {
      const r = await run(() => ctx.api("POST", "ivrs", { ...f.read(), template: start, tz: myZone() }), "IVR created.");
      close(); location.hash = `#/ivr?id=${r.id}`;
    });
    f.inputs.name.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); go(); } });
    const close = drawer("New IVR", h("div", {}, f.el, h("div", { class: "form" }, h("div", { class: "field iv-field wide" }, h("span", {}, "Start with"), cards, h("small", {}, "You can change every step afterwards.")))),
      [h("button", { class: "btn primary", type: "button", onclick: go }, "Create")]);
  }

  function uploadForm(ctx, reload) {
    const f = form([ownerField(ctx), { name: "name", label: "Name", placeholder: "The file's name when empty" }], {});
    const file = h("input", { type: "file", accept: ".wav,audio/wav,audio/x-wav", "aria-label": "WAV file" });
    const close = drawer("Upload a recording", h("div", {}, f.el, h("div", { class: "form" }, h("label", { class: "field wide" }, h("span", {}, "WAV file", h("em", { class: "req" }, " *")), file, h("small", {}, `Up to ${MAX_MB} MB. It is made ready for phone calls.`)))),
      [h("button", { class: "btn primary", type: "button", onclick: busy(async () => {
        const v = f.read(), pick = file.files[0];
        if (!pick) { close.error("Choose a WAV file."); return; }
        await run(() => uploadAudio(ctx, pick, v.customer_id, v.name), "Recording uploaded."); close(); reload();
      }) }, "Upload")]);
  }

  const listIvrs = (el, ctx) => dlList(el, ctx, {
    path: "ivrs", search: ctx.portal ? "Name or number" : "Name, customer or number", filters: owners(ctx), exportName: "ivrs",
    empty: ["No IVRs yet", "An IVR answers the calls of a number: it greets callers, lets them choose with keys and sends them on."],
    emptyAction: ctx.edit ? h("button", { class: "btn primary", type: "button", onclick: () => createForm(ctx) }, icon("plus"), "New IVR") : null,
    onRow: (r) => { location.hash = `#/ivr?id=${r.id}`; },
    actions: (r, load) => [
      { label: ctx.edit ? "Edit" : "Open", icon: ctx.edit ? "l-edit" : "l-external", run: () => { location.hash = `#/ivr?id=${r.id}`; } },
      ctx.edit ? { label: "Duplicate", icon: "l-copy", run: busy(async () => { await run(() => ctx.api("POST", `ivrs/${r.id}/duplicate`), "Copied. The copy is switched off."); load(); }) } : null,
      ctx.edit ? { label: "Delete", icon: "l-trash", tone: "crit", run: busy(async () => {
        if (!await confirmBox("Delete this IVR?", `“${r.name}” and its drawing are removed. This cannot be undone.`, "Delete", true)) return;
        await run(() => ctx.api("DELETE", `ivrs/${r.id}`), "IVR deleted."); load();
      }) } : null].filter(Boolean),
    columns: [
      { label: "Name", key: "name", render: (r) => h("b", { "data-notranslate": "1" }, r.name), csv: (r) => r.name },
      ctx.portal ? null : { label: "Customer", key: "customer", render: (r) => own(r.customer || `#${r.customer_id}`) },
      { label: "Status", key: "status", render: stateBadge, csv: (r) => (r.enabled ? "on" : "off") },
      { label: "Numbers", key: "numbers", render: (r) => ((r.numbers || []).length ? h("span", { class: "mono" }, numbersText(r.numbers)) : h("span", { class: "muted" }, "none")), csv: (r) => (r.numbers || []).map(phoneNum).join(" ") },
      { label: "Steps", key: "steps", num: true, hideBelow: "lg", render: (r) => fmtInt(r.steps) },
      { label: "Changed", key: "updated_at", hideBelow: "lg", render: (r) => fmtTime(r.updated_at) },
    ],
  });

  const listAudio = (el, ctx) => dlList(el, ctx, {
    path: "ivr-audio", search: ctx.portal ? "Name" : "Name or customer", filters: owners(ctx), exportName: "ivr-recordings",
    right: (load) => (ctx.edit ? h("button", { class: "btn xs", type: "button", onclick: () => uploadForm(ctx, load) }, icon("l-upload"), "Upload") : null),
    empty: ["No recordings yet", "Upload WAV files and choose them in the steps of an IVR. Texts that a voice reads are not listed here."],
    actions: ctx.edit ? (r, load) => [
      { label: "Rename", icon: "l-edit", run: () => {
        const f = form([{ name: "name", label: "Name", required: true }], r);
        const close = drawer("Rename recording", f.el, [h("button", { class: "btn primary", type: "button", onclick: busy(async () => { await run(() => ctx.api("PUT", `ivr-audio/${r.id}`, f.read()), "Saved."); close(); load(); }) }, "Save")]);
      } },
      { label: "Delete", icon: "l-trash", tone: "crit", run: busy(async () => {
        if (!await confirmBox("Delete this recording?", `“${r.name}” is removed. This cannot be undone.`, "Delete", true)) return;
        await run(() => ctx.api("DELETE", `ivr-audio/${r.id}`), "Recording deleted."); load();
      }) }] : null,
    columns: [
      { label: "Name", key: "name", render: (r) => h("b", { "data-notranslate": "1" }, r.name), csv: (r) => r.name },
      ctx.portal ? null : { label: "Customer", key: "customer", render: (r) => own(r.customer || `#${r.customer_id}`) },
      { label: "Length", key: "seconds", num: true, render: (r) => fmtDur(r.seconds) },
      { label: "Used by", key: "used", cls: "wrap", render: (r) => ((r.used || []).length ? own(r.used.join(", ")) : h("span", { class: "muted" }, "no IVR")) },
      { label: "Uploaded", key: "created_at", hideBelow: "lg", render: (r) => fmtTime(r.created_at) },
      { label: "Listen", key: "listen", render: (r) => player(audioURL(ctx, r)), csv: () => "" },
    ],
  });

  async function page(root, ctx) {
    const id = Number(param("id"));
    if (id) { await builder(root, ctx, id); return; }
    ctx.head.title("IVR");
    ctx.head.sub("Voice menus for your incoming numbers. Draw what callers hear and where their calls go, then choose the IVR as the destination of a number.");
    if (ctx.edit) ctx.head.right(h("button", { class: "btn primary", type: "button", onclick: () => createForm(ctx) }, icon("plus"), "New IVR"));
    root.replaceChildren(tabs([{ key: "ivrs", label: "IVRs", load: (el) => listIvrs(el, ctx) }, { key: "recordings", label: "Recordings", load: (el) => listAudio(el, ctx) }], param("tab")).el);
  }

  // ------------------------------------------------------------------ voicemail
  async function voicemail(root, ctx) {
    ctx.head.title("Voicemail");
    ctx.head.sub(ctx.portal ? "Messages callers left in your IVRs." : `Messages callers left in the IVRs of your customers.${ctx.edit ? " Listening here leaves a message new for the customer." : ""}`);
    const picked = new Set(), badge = h("span", { class: "badge nodot" }, "…");
    let unheard = 0, reload = null, staff = !ctx.portal; // staff: also when they opened the customer's portal
    const count = () => { badge.className = "badge" + (unheard ? " info" : " nodot"); badge.textContent = unheard ? `${fmtInt(unheard)} new` : "Nothing new"; };
    ctx.head.badges(badge);
    const drop = h("button", { class: "btn xs danger", type: "button", hidden: true, onclick: busy(async () => {
      const n = picked.size;
      if (!await confirmBox(`Delete ${n} ${n === 1 ? "message" : "messages"}?`, "This cannot be undone.", "Delete", true)) return;
      await run(() => ctx.api("POST", "voicemails/delete", { ids: [...picked] }), n === 1 ? "Message deleted." : "Messages deleted."); reload();
    }) });
    const marked = () => { drop.hidden = !picked.size; drop.textContent = `Delete ${fmtInt(picked.size)}`; };
    const heardBadge = (r) => { const b = h("span", { class: "badge" + (r.heard_at ? " nodot" : " info") }, r.heard_at ? "Heard" : "New"); r.badge = b; return b; };
    /* the server marks a message heard when its customer plays it (not for staff); the row says so without drawing the list again,
       which would stop the sound */
    const nowHeard = (r) => { if (staff || r.heard_at) return; r.heard_at = new Date().toISOString(); r.badge.replaceWith(heardBadge(r)); unheard = Math.max(0, unheard - 1); count(); };
    reload = await dlList(root, ctx, {
      path: "voicemails", search: ctx.portal ? "Caller, number or IVR" : "Caller, number, IVR or customer", filters: owners(ctx), exportName: "voicemail",
      facets: [{ label: "New", params: { heard: "0" } }, { label: "Heard", params: { heard: "1" } }],
      right: () => (ctx.edit ? drop : null), select: ctx.edit ? picked : null, onSelect: marked,
      onData: (res) => { staff = !!res.staff; unheard = res.unheard || 0; count(); picked.clear(); marked(); },
      inlineMax: 1,
      empty: ["No messages yet", "Add a Voicemail step to an IVR. The messages callers leave there are listed here."],
      actions: (r, load) => [
        r.url ? { label: "Download", icon: "l-download", run: () => { const a = h("a", { href: `${r.url}?download=1`, download: "" }); document.body.append(a); a.click(); a.remove(); nowHeard(r); } } : null,
        ctx.edit ? { label: r.heard_at ? "Mark as new" : "Mark as heard", icon: "l-listchecks", run: busy(async () => { await run(() => ctx.api("PUT", `voicemails/${r.id}`, { heard: !r.heard_at }), "Saved."); load(); }) } : null,
        ctx.edit ? { label: "Delete", icon: "l-trash", tone: "crit", run: busy(async () => {
          if (!await confirmBox("Delete this message?", `From ${phoneNum(r.caller) || "an unknown caller"}, ${fmtTime(r.created_at)}. This cannot be undone.`, "Delete", true)) return;
          await run(() => ctx.api("DELETE", `voicemails/${r.id}`), "Message deleted."); load();
        }) } : null].filter(Boolean),
      columns: [
        { label: "Status", key: "status", render: heardBadge, csv: (r) => (r.heard_at ? "heard" : "new") },
        { label: "Caller", key: "caller", render: (r) => (r.caller ? h("b", { class: "mono" }, phoneNum(r.caller)) : h("span", { class: "muted" }, "Unknown")), csv: (r) => phoneNum(r.caller || "") },
        { label: "Number called", key: "number", render: (r) => h("span", { class: "mono" }, phoneNum(r.number)) },
        ctx.portal ? null : { label: "Customer", key: "customer", render: (r) => own(r.customer || `#${r.customer_id}`) },
        { label: "IVR", key: "ivr", hideBelow: "lg", render: (r) => (r.ivr ? own(r.ivr) : h("span", { class: "muted" }, "deleted")) },
        { label: "Received", key: "created_at", render: (r) => fmtTime(r.created_at) },
        { label: "Length", key: "seconds", num: true, hideBelow: "lg", render: (r) => fmtDur(r.seconds) },
        // the server gives an address only to who may listen
        ctx.edit || ctx.portal ? { label: "Listen", key: "listen", render: (r) => { if (!r.url) return h("span", { class: "muted" }, "Not for your role"); const p = player(r.url); p.addEventListener("play", () => nowHeard(r)); return p; }, csv: () => "" } : null,
      ],
    });
  }

  /* destField + destReady: the "IVR" choice in a number's destination form (staff and portal). list: {id, name, ready}. */
  const destField = (list) => ({ name: "ivr_id", label: "IVR", type: "select", int: true, search: true, help: "An IVR can take calls when it is switched on and has no problems.",
    options: [["", list.length ? "Choose an IVR" : "There is no IVR yet"], ...list.map((x) => [x.id, x.ready ? x.name : `${x.name} (not ready)`])] });
  const destReady = (select, list, current) => { for (const x of list) if (!x.ready && x.id !== current) { const o = [...select.options].find((y) => y.value === String(x.id)); if (o) o.disabled = true; } };

  return { page, voicemail, destField, destReady };
})();
