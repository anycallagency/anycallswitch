/* Any Call Switch: the Web Dialer (a small SIP user agent over WebSocket, written here, no libraries)
   and the AI / campaign screens shared by the staff panel and the customer portal.
   Uses h(), table(), drawer(), form(), tabs(), toast(), run(), busy() from core.js. Owned by the dialer module. */
"use strict";

// ------------------------------------------------------------------ MD5 (SIP digest needs it; WebCrypto has no MD5)
const dlMD5 = (() => {
  const K = new Uint32Array(64), S = [7, 12, 17, 22, 5, 9, 14, 20, 4, 11, 16, 23, 6, 10, 15, 21];
  for (let i = 0; i < 64; i++) K[i] = Math.floor(Math.abs(Math.sin(i + 1)) * 2 ** 32) >>> 0;
  return (str) => {
    const msg = new TextEncoder().encode(String(str));
    const n = ((msg.length + 8) >>> 6) + 1;
    const words = new Uint32Array(n * 16);
    for (let i = 0; i < msg.length; i++) words[i >> 2] |= msg[i] << ((i % 4) * 8);
    words[msg.length >> 2] |= 0x80 << ((msg.length % 4) * 8);
    words[n * 16 - 2] = (msg.length * 8) >>> 0;
    words[n * 16 - 1] = Math.floor(msg.length / 0x20000000);
    let a0 = 0x67452301, b0 = 0xefcdab89, c0 = 0x98badcfe, d0 = 0x10325476;
    for (let blk = 0; blk < n * 16; blk += 16) {
      let a = a0, b = b0, c = c0, d = d0;
      for (let i = 0; i < 64; i++) {
        let f, g;
        if (i < 16) { f = (b & c) | (~b & d); g = i; }
        else if (i < 32) { f = (d & b) | (~d & c); g = (5 * i + 1) % 16; }
        else if (i < 48) { f = b ^ c ^ d; g = (3 * i + 5) % 16; }
        else { f = c ^ (b | ~d); g = (7 * i) % 16; }
        const s = S[(i >> 4) * 4 + (i % 4)];
        const t = d; d = c; c = b;
        const x = (a + f + K[i] + words[blk + g]) >>> 0;
        b = (b + ((x << s) | (x >>> (32 - s)))) >>> 0;
        a = t;
      }
      a0 = (a0 + a) >>> 0; b0 = (b0 + b) >>> 0; c0 = (c0 + c) >>> 0; d0 = (d0 + d) >>> 0;
    }
    return [a0, b0, c0, d0].map((v) => [0, 8, 16, 24].map((sh) => ((v >>> sh) & 255).toString(16).padStart(2, "0")).join("")).join("");
  };
})();

// ------------------------------------------------------------------ SIP messages
const DL_COMPACT = { v: "via", f: "from", t: "to", i: "call-id", m: "contact", l: "content-length", c: "content-type", k: "supported", e: "content-encoding" };
const dlRand = (n = 10) => Array.from(crypto.getRandomValues(new Uint8Array(n)), (b) => "abcdefghijklmnopqrstuvwxyz0123456789"[b % 36]).join("");

/* dlParse reads one SIP message: {request, method, uri, status, reason, headers{name:[values]}, body, h(name)}. */
function dlParse(text) {
  const cut = text.indexOf("\r\n\r\n");
  const head = cut < 0 ? text : text.slice(0, cut);
  const body = cut < 0 ? "" : text.slice(cut + 4);
  const lines = head.split("\r\n").reduce((out, l) => { if (/^[ \t]/.test(l) && out.length) out[out.length - 1] += " " + l.trim(); else out.push(l); return out; }, []);
  const first = lines.shift() || "";
  const m = { headers: {}, body };
  let r;
  if ((r = /^SIP\/2\.0 (\d{3}) ?(.*)$/.exec(first))) { m.request = false; m.status = Number(r[1]); m.reason = r[2]; }
  else if ((r = /^([A-Z]+) (\S+) SIP\/2\.0$/.exec(first))) { m.request = true; m.method = r[1]; m.uri = r[2]; }
  else return null;
  for (const l of lines) {
    const i = l.indexOf(":");
    if (i < 1) continue;
    let name = l.slice(0, i).trim().toLowerCase();
    name = DL_COMPACT[name] || name;
    const val = l.slice(i + 1).trim();
    // Via and Route headers may carry several values on one line; the rest stay whole
    const vals = name === "via" || name === "record-route" || name === "route" ? dlSplitComma(val) : [val];
    (m.headers[name] = m.headers[name] || []).push(...vals);
  }
  m.h = (name) => (m.headers[name] || [])[0] || "";
  return m;
}
function dlSplitComma(v) {
  const out = []; let cur = "", q = false, ang = 0;
  for (const ch of v) {
    if (ch === '"') q = !q;
    if (!q && ch === "<") ang++;
    if (!q && ch === ">") ang--;
    if (ch === "," && !q && ang === 0) { out.push(cur.trim()); cur = ""; } else cur += ch;
  }
  if (cur.trim()) out.push(cur.trim());
  return out;
}
const dlParam = (hv, name) => { const r = new RegExp(";\\s*" + name + "=([^;>\\s,]+)", "i").exec(hv); return r ? r[1].replace(/^"|"$/g, "") : ""; };
const dlURI = (hv) => { const r = /<([^>]+)>/.exec(hv); return r ? r[1] : hv.split(";")[0].trim(); };

/* dlDigest answers a WWW-Authenticate / Proxy-Authenticate challenge (RFC 2617, MD5, qop=auth or none). */
function dlDigest(challenge, method, uri, user, pass, nc = 1, cnonce = dlRand(12)) {
  const p = {};
  challenge.replace(/^Digest\s+/i, "").replace(/(\w+)=("([^"]*)"|[^,\s]+)/g, (_, k, raw, quoted) => { p[k.toLowerCase()] = quoted !== undefined ? quoted : raw; return ""; });
  if (p.algorithm && !/^md5$/i.test(p.algorithm)) throw new Error("The phone system asked for " + p.algorithm + ", which this dialer cannot do.");
  const ha1 = dlMD5(`${user}:${p.realm}:${pass}`);
  const ha2 = dlMD5(`${method}:${uri}`);
  const qop = p.qop && p.qop.split(",").map((x) => x.trim()).includes("auth") ? "auth" : "";
  const ncs = nc.toString(16).padStart(8, "0");
  const response = qop ? dlMD5(`${ha1}:${p.nonce}:${ncs}:${cnonce}:${qop}:${ha2}`) : dlMD5(`${ha1}:${p.nonce}:${ha2}`);
  let out = `Digest username="${user}", realm="${p.realm}", nonce="${p.nonce}", uri="${uri}", response="${response}", algorithm=MD5`;
  if (qop) out += `, qop=${qop}, nc=${ncs}, cnonce="${cnonce}"`;
  if (p.opaque) out += `, opaque="${p.opaque}"`;
  return out;
}

// ------------------------------------------------------------------ the user agent
/* DlSip: REGISTER, INVITE / ACK / BYE / CANCEL, digest auth, re-INVITE for hold, DTMF (RFC 4733 through
   the browser, SIP INFO as fallback), incoming calls. cfg: {ws_url, domain, user, password, display, ice_servers}.
   on: {reg(state, why), call(state, info)} — reg states: connecting, registered, failed, offline;
   call states: calling, ringing, active, incoming, ended. */
class DlSip {
  constructor(cfg, on) {
    this.cfg = cfg; this.on = on;
    this.host = dlRand(12) + ".invalid";
    this.transport = /^wss:/i.test(cfg.ws_url) ? "WSS" : "WS";
    this.regCallId = dlRand(20); this.regTag = dlRand(8); this.regCseq = 1;
    this.pending = new Map(); // branch -> {method, onProvisional, done}
    this.call = null; this.closed = false; this.retry = 0;
    this.audio = typeof document !== "undefined" ? document.createElement("audio") : {};
    this.audio.autoplay = true;
  }
  get aor() { return `sip:${this.cfg.user}@${this.cfg.domain}`; }
  get contact() { return `<sip:${this.cfg.user}@${this.host};transport=ws>`; }
  connect() {
    this.closed = false;
    this.on.reg("connecting");
    let ws;
    try { ws = new WebSocket(this.cfg.ws_url, "sip"); } catch (e) { this.on.reg("failed", e.message); return; }
    this.ws = ws;
    ws.onopen = () => { this.retry = 0; this.register(); };
    ws.onmessage = (e) => { if (typeof e.data === "string") this.receive(e.data); };
    ws.onclose = () => {
      clearTimeout(this.regTimer);
      if (this.ws !== ws) return;
      this.ws = null;
      if (this.call) this.endCall("The connection to the phone system closed.");
      this.on.reg("offline", this.closed ? "" : "The connection to the phone system closed.");
      if (!this.closed) { this.retry = Math.min(this.retry + 1, 6); this.reconnect = setTimeout(() => this.connect(), 1000 * 2 ** this.retry); }
    };
  }
  close() {
    this.closed = true;
    clearTimeout(this.reconnect); clearTimeout(this.regTimer);
    if (this.call) this.hangup();
    const ws = this.ws;
    if (ws && ws.readyState === 1) { this.register(0).catch(() => {}); setTimeout(() => ws.close(), 300); } else if (ws) ws.close();
    this.ws = null;
  }
  send(text) { if (this.ws && this.ws.readyState === 1) this.ws.send(text); }
  build(method, uri, h, body = "", ctype = "application/sdp") {
    const lines = [`${method} ${uri} SIP/2.0`];
    for (const [k, v] of h) if (v !== undefined && v !== null && v !== "") lines.push(`${k}: ${v}`);
    lines.push("Max-Forwards: 70", "User-Agent: AnyCallSwitch-WebDialer");
    if (method === "INVITE" || method === "REGISTER") lines.push("Allow: INVITE, ACK, CANCEL, BYE, OPTIONS, INFO, NOTIFY, REFER");
    if (body) lines.push("Content-Type: " + ctype);
    lines.push("Content-Length: " + new TextEncoder().encode(body).length, "", body);
    return lines.join("\r\n");
  }
  via(branch) { return `SIP/2.0/${this.transport} ${this.host};branch=${branch};rport`; }
  /* request sends a request and resolves with its final response (provisional ones go to onProvisional). */
  request(method, uri, headers, body = "", onProvisional = null, branch = "z9hG4bK" + dlRand(12), ctype) {
    const text = this.build(method, uri, [["Via", this.via(branch)], ...headers], body, ctype);
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => { this.pending.delete(branch); reject(new Error("The phone system did not answer.")); }, method === "INVITE" ? 180000 : 32000);
      this.pending.set(branch, { method, onProvisional, done: (res) => { clearTimeout(timer); this.pending.delete(branch); resolve(res); } });
      this.send(text);
    });
  }
  challenge(res) { return res.h(res.status === 401 ? "www-authenticate" : "proxy-authenticate"); }
  authHeader(res) { return res.status === 401 ? "Authorization" : "Proxy-Authorization"; }
  // ---------------------------------------------------------------- REGISTER
  async register(expires = 300) {
    let auth = null;
    for (let tries = 0; tries < 3; tries++) {
      const h = [["From", `"${this.cfg.display}" <${this.aor}>;tag=${this.regTag}`], ["To", `<${this.aor}>`], ["Call-ID", this.regCallId],
        ["CSeq", `${this.regCseq++} REGISTER`], ["Contact", this.contact + (expires ? "" : ";expires=0")], ["Expires", String(expires)]];
      if (auth) h.push(auth);
      const res = await this.request("REGISTER", `sip:${this.cfg.domain}`, h).catch((e) => ({ status: 0, reason: e.message }));
      if (res.status === 401 || res.status === 407) {
        if (auth) break; // the password was refused
        try { auth = [this.authHeader(res), dlDigest(this.challenge(res), "REGISTER", `sip:${this.cfg.domain}`, this.cfg.user, this.cfg.password)]; }
        catch (e) { this.on.reg("failed", e.message); return; }
        continue;
      }
      if (!expires) return;
      if (res.status >= 200 && res.status < 300) {
        const granted = Number(dlParam(res.h("contact"), "expires")) || Number(res.h("expires")) || expires;
        clearTimeout(this.regTimer);
        this.regTimer = setTimeout(() => this.register(expires).catch(() => {}), Math.max(20, granted - 30) * 1000);
        this.on.reg("registered");
        return;
      }
      this.on.reg("failed", res.status ? `${res.status} ${res.reason}` : res.reason);
      return;
    }
    if (expires) this.on.reg("failed", "The phone system refused the line's password.");
  }
  // ---------------------------------------------------------------- incoming messages
  receive(text) {
    const m = dlParse(text);
    if (!m) return;
    if (!m.request) {
      // a CANCEL shares its INVITE's branch: match the method in CSeq too
      const p = this.pending.get(dlParam(m.h("via"), "branch"));
      if (!p || m.h("cseq").split(/\s+/)[1] !== p.method) return;
      if (m.status < 200) { if (p.onProvisional) p.onProvisional(m); return; }
      p.done(m);
      return;
    }
    const c = this.call;
    const inDialog = !!c && m.h("call-id") === c.callId;
    switch (m.method) {
      case "INVITE":
        if (inDialog && c.state === "active") return this.reinvite(m);
        if (c) return this.respond(m, 486, "Busy Here");
        return this.incoming(m);
      case "ACK":
        if (inDialog && c.state === "answering") this.setActive();
        return;
      case "BYE":
        this.respond(m, inDialog ? 200 : 481, inDialog ? "OK" : "Call Does Not Exist");
        if (inDialog) this.endCall("The other side hung up.");
        return;
      case "CANCEL":
        this.respond(m, inDialog ? 200 : 481, inDialog ? "OK" : "Call Does Not Exist");
        if (inDialog && c.state === "incoming") { this.respond(c.invite, 487, "Request Terminated"); this.endCall("The caller hung up."); }
        return;
      case "INFO": { // the far end pressed a key (application/dtmf-relay)
        this.respond(m, 200, "OK");
        const k = inDialog && /dtmf/i.test(m.h("content-type")) ? /Signal\s*=\s*([0-9*#A-D])/i.exec(m.body || "") : null;
        if (k && this.on.dtmf) this.on.dtmf(k[1].toUpperCase());
        return;
      }
      case "NOTIFY": { // progress of a transfer we asked for (message/sipfrag)
        this.respond(m, 200, "OK");
        const st = inDialog && /refer/i.test(m.h("event")) ? /SIP\/2\.0\s+(\d{3})/.exec(m.body || "") : null;
        if (st && this.on.transfer) this.on.transfer(Number(st[1]));
        return;
      }
      default: // OPTIONS, MESSAGE
        return this.respond(m, 200, "OK");
    }
  }
  respond(req, status, reason, body = "", extra = []) {
    const lines = [`SIP/2.0 ${status} ${reason}`];
    for (const v of req.headers.via || []) lines.push("Via: " + v);
    let to = req.h("to");
    if (status > 100 && !dlParam(to, "tag")) to += ";tag=" + (this.call && this.call.callId === req.h("call-id") ? this.call.localTag : dlRand(8));
    lines.push("From: " + req.h("from"), "To: " + to, "Call-ID: " + req.h("call-id"), "CSeq: " + req.h("cseq"));
    for (const rr of req.headers["record-route"] || []) lines.push("Record-Route: " + rr);
    for (const [k, v] of extra) lines.push(`${k}: ${v}`);
    lines.push("User-Agent: AnyCallSwitch-WebDialer");
    if (body) lines.push("Content-Type: application/sdp");
    lines.push("Content-Length: " + new TextEncoder().encode(body).length, "", body);
    this.send(lines.join("\r\n"));
  }
  // ---------------------------------------------------------------- media
  async media(remoteOffer) {
    const c = this.call;
    const pc = new RTCPeerConnection({ iceServers: (this.cfg.ice_servers || []).map((u) => ({ urls: u })), bundlePolicy: "max-bundle", rtcpMuxPolicy: "require" });
    c.pc = pc;
    pc.ontrack = (e) => { this.audio.srcObject = e.streams[0] || new MediaStream([e.track]); if (this.audio.play) this.audio.play().catch(() => {}); };
    const stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true }, video: false });
    if (this.call !== c) { stream.getTracks().forEach((t) => t.stop()); throw new Error("The call ended."); }
    c.stream = stream;
    stream.getTracks().forEach((t) => pc.addTrack(t, stream));
    if (remoteOffer) {
      await pc.setRemoteDescription({ type: "offer", sdp: remoteOffer });
      await pc.setLocalDescription(await pc.createAnswer());
    } else {
      await pc.setLocalDescription(await pc.createOffer());
    }
    await this.gathered(pc);
    return pc.localDescription.sdp;
  }
  /* gathered waits for ICE candidates, but never long: host candidates are enough to start. */
  gathered(pc) {
    if (pc.iceGatheringState === "complete") return Promise.resolve();
    return new Promise((res) => {
      const t = setTimeout(res, (this.cfg.ice_servers || []).length ? 2500 : 1200);
      pc.addEventListener("icegatheringstatechange", () => { if (pc.iceGatheringState === "complete") { clearTimeout(t); res(); } });
    });
  }
  dialogHeaders(method, c = this.call) {
    const h = [["From", `"${this.cfg.display}" <${c.localUri}>;tag=${c.localTag}`], ["To", `<${c.remoteUri}>` + (c.remoteTag ? `;tag=${c.remoteTag}` : "")],
      ["Call-ID", c.callId], ["CSeq", `${++c.cseq} ${method}`]];
    for (const r of c.routeSet || []) h.push(["Route", r]);
    return h;
  }
  // ---------------------------------------------------------------- outgoing call
  async dial(number) {
    if (this.call) throw new Error("A call is already in progress.");
    const target = `sip:${number}@${this.cfg.domain}`;
    const c = this.call = { state: "calling", out: true, callId: dlRand(24), localTag: dlRand(8), localUri: this.aor, remoteUri: target, cseq: 0, number };
    this.on.call("calling", { number });
    let sdp;
    try { sdp = await this.media(); } catch (e) { this.endCall(e.message); throw e; }
    if (this.call !== c) return;
    let auth = null;
    for (let tries = 0; tries < 3 && this.call === c; tries++) {
      c.branch = "z9hG4bK" + dlRand(12);
      const h = [["From", `"${this.cfg.display}" <${this.aor}>;tag=${c.localTag}`], ["To", `<${target}>`], ["Call-ID", c.callId],
        ["CSeq", `${++c.cseq} INVITE`], ["Contact", this.contact], ["Supported", "replaces, outbound"]];
      if (this.hideCli) h.push(["X-ACS-Hide", "1"]); // the switch withholds the caller ID
      if (auth) h.push(auth);
      c.inviteCseq = c.cseq;
      const res = await this.request("INVITE", target, h, sdp, (p) => this.provisional(c, p), c.branch).catch((e) => ({ status: 0, reason: e.message }));
      if (this.call !== c) { if (res.status >= 200 && res.status < 300) this.ackAndBye(c, res); return; }
      if (res.status === 401 || res.status === 407) {
        this.ackError(c, res, target);
        if (auth) { this.endCall("The phone system refused the line's password."); return; }
        auth = [this.authHeader(res), dlDigest(this.challenge(res), "INVITE", target, this.cfg.user, this.cfg.password)];
        continue;
      }
      if (res.status >= 200 && res.status < 300) { await this.answered(c, res); return; }
      if (res.status >= 300) this.ackError(c, res, target);
      if (c.cancelled && res.status === 487) { this.endCall("Call cancelled."); return; }
      this.endCall(res.status ? dlReason(res.status, res.reason) : res.reason);
      return;
    }
  }
  provisional(c, p) {
    if (this.call !== c || p.status === 100) return;
    c.provisional = true;
    if (c.cancelPending) { c.cancelPending = false; this.sendCancel(c); }
    if (p.body && !c.remoteSet && c.pc) { c.remoteSet = true; c.pc.setRemoteDescription({ type: "answer", sdp: p.body }).catch(() => { c.remoteSet = false; }); }
    if (c.state !== "ringing") { c.state = "ringing"; this.on.call("ringing", { number: c.number, early: !!p.body }); }
  }
  dialogFrom(c, res) {
    c.remoteTag = dlParam(res.h("to"), "tag");
    c.remoteTarget = dlURI(res.h("contact")) || c.remoteUri;
    c.routeSet = (res.headers["record-route"] || []).slice().reverse();
  }
  async answered(c, res) {
    this.dialogFrom(c, res);
    this.sendAck(c);
    if (!c.remoteSet && res.body) { c.remoteSet = true; await c.pc.setRemoteDescription({ type: "answer", sdp: res.body }).catch(() => {}); }
    this.setActive();
  }
  sendAck(c, cseq = c.inviteCseq) {
    const h = [["Via", this.via("z9hG4bK" + dlRand(12))], ["From", `"${this.cfg.display}" <${c.localUri}>;tag=${c.localTag}`],
      ["To", `<${c.remoteUri}>;tag=${c.remoteTag}`], ["Call-ID", c.callId], ["CSeq", `${cseq} ACK`]];
    for (const r of c.routeSet || []) h.push(["Route", r]);
    this.send(this.build("ACK", c.remoteTarget, h));
  }
  /* ACK for a failed INVITE: same branch, To from the response (RFC 3261 17.1.1.3). */
  ackError(c, res, target) {
    this.send(this.build("ACK", target, [["Via", this.via(c.branch)], ["From", `"${this.cfg.display}" <${this.aor}>;tag=${c.localTag}`],
      ["To", res.h("to")], ["Call-ID", c.callId], ["CSeq", `${c.inviteCseq} ACK`]]));
  }
  /* a 200 that arrived after the user gave up: accept it, then hang up at once */
  ackAndBye(c, res) {
    this.dialogFrom(c, res);
    this.sendAck(c);
    this.request("BYE", c.remoteTarget, this.dialogHeaders("BYE", c)).catch(() => {});
  }
  sendCancel(c) {
    this.send(this.build("CANCEL", c.remoteUri, [["Via", this.via(c.branch)], ["From", `"${this.cfg.display}" <${this.aor}>;tag=${c.localTag}`],
      ["To", `<${c.remoteUri}>`], ["Call-ID", c.callId], ["CSeq", `${c.inviteCseq} CANCEL`]]));
  }
  // ---------------------------------------------------------------- incoming call
  incoming(m) {
    const from = m.h("from");
    const c = this.call = { state: "incoming", out: false, callId: m.h("call-id"), localTag: dlRand(8), remoteTag: dlParam(from, "tag"),
      localUri: dlURI(m.h("to")), remoteUri: dlURI(from), remoteTarget: dlURI(m.h("contact")), routeSet: m.headers["record-route"] || [],
      cseq: Math.floor(Math.random() * 1000), invite: m, offer: m.body };
    const name = ((/^"?([^"<]*)"?\s*</.exec(from) || [])[1] || "").trim();
    c.number = (/sip:([^@;>]+)/.exec(c.remoteUri) || [])[1] || "unknown";
    this.respond(m, 180, "Ringing", "", [["Contact", this.contact]]);
    this.on.call("incoming", { number: c.number, name });
  }
  async answer() {
    const c = this.call;
    if (!c || c.state !== "incoming") return;
    c.state = "answering";
    let sdp;
    try { sdp = await this.media(c.offer || null); } catch (e) { this.respond(c.invite, 488, "Not Acceptable Here"); this.endCall(e.message); return; }
    if (this.call !== c) return;
    this.respond(c.invite, 200, "OK", sdp, [["Contact", this.contact]]);
    c.answerTimer = setTimeout(() => { if (this.call === c && c.state === "answering") this.setActive(); }, 4000);
  }
  decline() { const c = this.call; if (c && c.state === "incoming") { this.respond(c.invite, 486, "Busy Here"); this.endCall("Declined."); } }
  async reinvite(m) {
    const c = this.call;
    try {
      if (m.body) {
        await c.pc.setRemoteDescription({ type: "offer", sdp: m.body });
        await c.pc.setLocalDescription(await c.pc.createAnswer());
      }
      this.respond(m, 200, "OK", c.pc.localDescription.sdp, [["Contact", this.contact]]);
    } catch { this.respond(m, 488, "Not Acceptable Here"); }
  }
  // ---------------------------------------------------------------- in call
  setActive() {
    const c = this.call;
    if (!c) return;
    clearTimeout(c.answerTimer);
    c.state = "active"; c.started = Date.now();
    this.on.call("active", { number: c.number });
  }
  hangup() {
    const c = this.call;
    if (!c) return;
    if (c.state === "active" || (c.state === "answering" && c.remoteTag)) {
      this.request("BYE", c.remoteTarget, this.dialogHeaders("BYE")).catch(() => {});
      this.endCall("Call ended.");
    } else if (c.state === "incoming") this.decline();
    else if (c.out) {
      c.cancelled = true;
      if (!c.branch) { this.endCall("Call cancelled."); return; }
      if (c.provisional) this.sendCancel(c); else c.cancelPending = true;
      setTimeout(() => { if (this.call === c) this.endCall("Call cancelled."); }, 6000);
    }
  }
  endCall(why) {
    const c = this.call;
    if (!c) return;
    this.call = null;
    clearTimeout(c.answerTimer);
    if (c.stream) c.stream.getTracks().forEach((t) => t.stop());
    try { if (c.pc) c.pc.close(); } catch { /* closed already */ }
    this.audio.srcObject = null;
    this.on.call("ended", { number: c.number, why, seconds: c.started ? Math.round((Date.now() - c.started) / 1000) : 0 });
  }
  mute(on) { const c = this.call; if (c && c.stream) c.stream.getAudioTracks().forEach((t) => { t.enabled = !on; }); }
  dtmf(key) {
    const c = this.call;
    if (!c || c.state !== "active") return;
    const sender = c.pc && c.pc.getSenders().find((s) => s.track && s.track.kind === "audio");
    if (sender && sender.dtmf && sender.dtmf.canInsertDTMF) { sender.dtmf.insertDTMF(key, 120, 70); return; }
    this.request("INFO", c.remoteTarget, this.dialogHeaders("INFO"), `Signal=${key}\r\nDuration=160\r\n`, null, undefined, "application/dtmf-relay").catch(() => {});
  }
  /* transfer: a blind transfer (REFER) of the far party to target. Resolves {ok, why}; the final word comes
     later as on.transfer(code) from the NOTIFY, and the switch then hangs up this leg. */
  async transfer(target) {
    const c = this.call;
    if (!c || c.state !== "active") return { ok: false, why: "Transfer works once the call is answered." };
    const uri = `sip:${target}@${this.cfg.domain}`;
    let auth = null;
    for (let tries = 0; tries < 2; tries++) {
      const h = this.dialogHeaders("REFER");
      h.push(["Refer-To", `<${uri}>`], ["Referred-By", `<${this.aor}>`], ["Contact", this.contact]);
      if (auth) h.push(auth);
      const res = await this.request("REFER", c.remoteTarget, h).catch((e) => ({ status: 0, reason: e.message }));
      if ((res.status === 401 || res.status === 407) && !auth) {
        auth = [this.authHeader(res), dlDigest(this.challenge(res), "REFER", c.remoteTarget, this.cfg.user, this.cfg.password)];
        continue;
      }
      if (res.status >= 200 && res.status < 300) return { ok: true };
      return { ok: false, why: res.status ? dlReason(res.status, res.reason) : res.reason };
    }
    return { ok: false, why: "The phone system refused the line's password." };
  }
  /* hold sends a re-INVITE with the audio direction changed. Resolves true when the far side agreed. */
  async hold(on) {
    const c = this.call;
    if (!c || c.state !== "active" || c.busy) return false;
    c.busy = true;
    const tr = c.pc.getTransceivers().find((t) => t.sender.track && t.sender.track.kind === "audio") || c.pc.getTransceivers()[0];
    try {
      tr.direction = on ? "sendonly" : "sendrecv";
      await c.pc.setLocalDescription(await c.pc.createOffer());
      let auth = null;
      for (let tries = 0; tries < 2; tries++) {
        const h = this.dialogHeaders("INVITE");
        h.push(["Contact", this.contact]);
        if (auth) h.push(auth);
        c.inviteCseq = c.cseq;
        const res = await this.request("INVITE", c.remoteTarget, h, c.pc.localDescription.sdp);
        this.sendAck(c, c.inviteCseq);
        if ((res.status === 401 || res.status === 407) && !auth) {
          auth = [this.authHeader(res), dlDigest(this.challenge(res), "INVITE", c.remoteTarget, this.cfg.user, this.cfg.password)];
          continue;
        }
        if (res.status >= 200 && res.status < 300 && res.body) { await c.pc.setRemoteDescription({ type: "answer", sdp: res.body }); return true; }
        break;
      }
      await c.pc.setLocalDescription({ type: "rollback" }).catch(() => {});
      tr.direction = on ? "sendrecv" : "sendonly";
      return false;
    } catch { return false; } finally { c.busy = false; }
  }
}

function dlReason(status, reason) {
  const plain = { 402: "Not enough balance.", 403: "The phone system refused the call.", 404: "That number was not found.", 480: "Nobody answered.",
    486: "The line is busy.", 487: "Call cancelled.", 488: "The phone system could not agree on audio with this browser.",
    503: "No route to that number right now.", 603: "The call was declined." };
  return plain[status] || `${status} ${reason}`;
}
// ------------------------------------------------------------------ small shared pieces
const DL_ICONS = {
  mic: "M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3zM19 10v2a7 7 0 0 1-14 0v-2M12 19v3",
  micoff: "M2 2l20 20M9 9v3a3 3 0 0 0 5.1 2.1M15 9.3V5a3 3 0 0 0-5.9-.6M17 16.9A7 7 0 0 1 5 12v-2M19 10v2a7 7 0 0 1-.4 2.3M12 19v3",
  pause: "M8 5v14M16 5v14", play: "M7 4l13 8-13 8z", stop: "M6 6h12v12H6z",
  xfer: "M17 3l4 4-4 4M21 7H8M7 21l-4-4 4-4M3 17h13",
  out: "M7 17 17 7M9 7h8v8", in: "M17 7 7 17M15 17H7V9", missed: "M17 7 7 17M15 17H7V9M14 4l6 6M20 4l-6 6",
  back: "M21 4H8l-7 8 7 8h13a2 2 0 0 0 2-2V6a2 2 0 0 0-2-2zM18 9l-6 6M12 9l6 6",
  play2: "M5 3l14 9-14 9z", rec: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6z",
  check: "M5 12l5 5L20 7",
};
// the dialer's own line icons join the shared map as "l-dl-<name>", so row buttons can name them too
if (typeof icons !== "undefined") for (const [k, d] of Object.entries(DL_ICONS)) if (!icons["l-dl-" + k]) icons["l-dl-" + k] = d;
const dlIcon = (n) => icon(icons[n] ? n : "l-dl-" + n);
const dlStore = (k, v) => {
  try { if (v === undefined) return localStorage.getItem(k); localStorage.setItem(k, String(v)); } catch { /* private mode */ }
  return null;
};
/* dlTile: one KPI tile in the kit's look (ktile in the staff panel; the same markup elsewhere). */
function dlTile(label, value, o = {}) {
  if (typeof ktile === "function") return ktile(label, value, o);
  return h("div", { class: "ktile" }, h("div", { class: "k-top" }, h("span", { class: "k-label" }, label)),
    h("div", { class: "k-val" }, h("b", { class: o.tone || "" }, value), o.unit ? h("small", {}, o.unit) : null, o.sub ? h("small", { class: "k-sub" }, o.sub) : null),
    o.caption ? h("span", { class: "k-cap" }, o.caption) : null);
}
const dlStrip = (...tiles) => h("div", { class: "kgrid kstrip" }, tiles.filter(Boolean));
/* dlHead: the page's title row (staff shell or portal page head); every call is optional. */
const dlHead = (ctx) => ctx.head || { title() {}, sub() {}, badges() {}, right() {} };
const dlCard = (title, sub, right, ...body) => h("div", { class: "card dl-card" },
  h("div", { class: "card-head" }, h("div", {}, h("h2", {}, title), sub ? h("div", { class: "sub" }, sub) : null), h("div", { class: "spacer" }), right || null), ...body);

// ------------------------------------------------------------------ dialer widget
/* dialerWidget(root, opts): the Web Dialer, laid out as Any Call's: three cards (SIP account, plan, caller ID), then one
   card with the number and keypad on the left and the call and recent calls on the right.
   opts.api(method, path, body) calls the switch (panel api or portal papi). Paths: dialer/accounts, dialer/line/{id}[/reset],
   dialer/recent, dialer/line/{id}/callerid. opts.plans: "staff" (any plan, POST dialer/line/{id}/plan), "portal" (the
   customer's own plan rules, plan + plan/change) or "none". opts.showOwner adds the customer to each account.
   opts.compact draws the small popover version (no plan card, no recent list). */
function dialerWidget(root, opts = {}) {
  const api = opts.api;
  const st = { accounts: [], idx: -1, ua: null, reg: "offline", regWhy: "", call: "none", number: "", muted: false, held: false, timer: null, started: 0,
    dtmf: "", far: "", recentLimit: 20, xfer: "", recentN: 0, tab: "keypad", plans: null, planMode: null };
  const regDot = h("span", { class: "wd-dot" });
  const regText = h("span", { class: "wd-regt" }, "Offline");
  // account picker: a button that opens a searchable list (Any Call's "Search SIP users…")
  const acctLabel = h("span", { class: "wd-acct-t" }, "Choose an account");
  const acctBtn = h("button", { type: "button", class: "wd-acct", "aria-haspopup": "listbox", "aria-expanded": "false", "aria-label": "SIP account", onclick: () => openPicker() },
    acctLabel, icon("l-chev"));
  const resetBtn = h("button", { type: "button", class: "btn xs ghost wd-reset", title: "Give this browser line a new password and sign in again", "aria-label": "Reconnect",
    onclick: busy(async () => { if (st.idx >= 0) await pick(st.idx, true); }) }, icon("l-refresh"), opts.compact ? null : "Reconnect");
  // plan card
  const planBox = h("div", { class: "wd-planv" }, "—");
  const planNote = h("small", { class: "wd-cnote muted" });
  // caller ID card
  const cidIn = h("input", { type: "tel", class: "wd-cid mono", inputmode: "tel", autocomplete: "off", placeholder: "e.g. 12125550100", "aria-label": "Caller ID",
    oninput: () => { cidIn.value = cidIn.value.replace(/[^0-9+]/g, ""); paintCid(); }, onkeydown: (e) => { if (e.key === "Enter") saveCid(); } });
  const cidSave = h("button", { type: "button", class: "btn xs", hidden: true, onclick: () => saveCid() }, "Save");
  const cidOk = h("span", { class: "wd-ok", hidden: true, title: "Saved" }, dlIcon("check"));
  const hide = h("input", { type: "checkbox", class: "wd-sw", "aria-label": "Hide caller ID", onchange: () => {
    const acc = st.accounts[st.idx];
    if (acc) dlStore("acs-dialer-hide-" + acc.id, hide.checked ? "1" : "");
    if (st.ua) st.ua.hideCli = hide.checked;
    paintCid();
  } });
  const cidNote = h("small", { class: "wd-cnote muted" });
  // number, keypad, call controls
  const num = h("input", { class: "wd-num mono", inputmode: "tel", autocomplete: "off", placeholder: "Enter number", "aria-label": "Number to dial",
    oninput: () => { num.value = num.value.replace(/[^0-9*#+]/g, ""); st.number = num.value; paint(); },
    onkeydown: (e) => { if (e.key === "Enter") dial(); } });
  const typeHint = h("span", { class: "wd-type muted" }, "Type or paste");
  const back = h("button", { type: "button", class: "wd-bs", "aria-label": "Delete digit", hidden: true, onclick: () => { num.value = num.value.slice(0, -1); st.number = num.value; paint(); } }, dlIcon("back"));
  const dtmfLine = h("div", { class: "wd-dtmf mono" });
  const micBox = h("div", { class: "wd-mic banner", hidden: true });
  const keys = h("div", { class: "wd-keys" }, [["1", ""], ["2", "ABC"], ["3", "DEF"], ["4", "GHI"], ["5", "JKL"], ["6", "MNO"], ["7", "PQRS"], ["8", "TUV"], ["9", "WXYZ"], ["*", ""], ["0", "+"], ["#", ""]]
    .map(([k, sub]) => h("button", { type: "button", class: "wd-key", "aria-label": k, onclick: () => press(k) }, h("b", {}, k), h("small", {}, sub || " "))));
  const callBtn = h("button", { type: "button", class: "btn wd-call", onclick: () => dial() }, icon("l-call"), "Call");
  const endBtn = h("button", { type: "button", class: "btn wd-end", onclick: () => st.ua && st.ua.hangup() }, icon("l-call"), "End call");
  const answerBtn = h("button", { type: "button", class: "btn wd-call", onclick: () => st.ua && st.ua.answer() }, icon("l-call"), "Answer");
  const declineBtn = h("button", { type: "button", class: "btn wd-end", onclick: () => st.ua && st.ua.decline() }, "Decline");
  const tool = (ic, label, fn) => h("button", { type: "button", class: "wd-tool", disabled: true, onclick: fn }, dlIcon(ic), h("span", {}, label));
  const muteBtn = tool("mic", "Mute", () => { st.muted = !st.muted; st.ua.mute(st.muted); paint(); });
  const holdBtn = tool("pause", "Hold", async (e) => {
    e.currentTarget.disabled = true;
    const agreed = await st.ua.hold(!st.held);
    if (agreed) st.held = !st.held; else toast(st.held ? "Could not resume. Try again." : "Could not hold. Try again.", true);
    paint();
  });
  const xferBtn = tool("xfer", "Transfer", () => { xferBox.hidden = !xferBox.hidden; if (!xferBox.hidden) xferIn.focus(); });
  const xferIn = h("input", { type: "tel", class: "mono", inputmode: "tel", autocomplete: "off", placeholder: "Transfer to number or extension", "aria-label": "Transfer to number or extension",
    onkeydown: (e) => { if (e.key === "Enter") doTransfer(); } });
  const xferGo = h("button", { type: "button", class: "btn small", onclick: () => doTransfer() }, "Transfer call");
  const xferNote = h("small", { class: "muted" });
  const xferBox = h("div", { class: "wd-xfer", hidden: true }, h("div", { class: "with-btn" }, xferIn, xferGo), xferNote);
  const hint = h("p", { class: "muted small wd-hint" }, "Hold and Transfer work once the call is answered.");
  // right side: the call, then recent calls
  const liveBox = h("div", { class: "wd-live", role: "status" });
  const recentN = h("span", { class: "mono" }, "0");
  const recent = h("div", { class: "wd-recent" });
  const tabKey = h("button", { type: "button", role: "tab", class: "wd-tab", onclick: () => { st.tab = "keypad"; paint(); } }, "Keypad");
  const tabRec = h("button", { type: "button", role: "tab", class: "wd-tab", onclick: () => { st.tab = "recent"; paint(); } }, "Recent");

  const card = (label, right, ...body) => h("div", { class: "card wd-c" }, h("div", { class: "wd-ch" }, h("span", { class: "wd-lbl" }, label), h("span", { class: "spacer" }), right || null), ...body);
  const acctCard = card("SIP account", h("span", { class: "wd-reg" }, regDot, regText, resetBtn), acctBtn);
  const planCard = opts.compact || opts.plans === "none" ? null : card("Plan", null, planBox, planNote);
  const cidCard = card("Caller ID", h("label", { class: "wd-hide" }, h("span", {}, "Hide"), hide), h("div", { class: "wd-cidrow" }, cidIn, cidSave, cidOk), cidNote);
  const left = h("div", { class: "wd-left" },
    h("div", { class: "wd-numrow" }, num, typeHint, back), dtmfLine, keys,
    h("div", { class: "wd-actions" }, callBtn, answerBtn, declineBtn, endBtn),
    h("div", { class: "wd-tools" }, muteBtn, holdBtn, xferBtn), xferBox, hint);
  const right = opts.compact ? null : h("div", { class: "wd-right" }, liveBox,
    h("div", { class: "wd-rhead" }, h("span", { class: "wd-lbl" }, "Recent calls"), h("span", { class: "spacer" }), recentN), recent);
  const shell = h("div", { class: "wd" + (opts.compact ? " wd-compact" : "") },
    h("div", { class: "wd-top" }, acctCard, planCard, cidCard), micBox,
    opts.compact ? null : h("div", { class: "wd-tabs", role: "tablist", "aria-label": "Dialer" }, tabKey, tabRec),
    h("div", { class: "card wd-main" }, left, opts.compact ? liveBox : right));
  root.replaceChildren(shell);

  function openPicker() {
    if (acctBtn.getAttribute("aria-expanded") === "true") { document.querySelector(".rmenu")?.close?.(); return; }
    const q = h("input", { type: "search", placeholder: "Search SIP users…", "aria-label": "Search SIP users", autocomplete: "off" });
    const list = h("div", { class: "wd-plist", role: "listbox" });
    const paintList = (rows) => list.replaceChildren(...(rows.length ? rows.map((a) => h("button", { type: "button", role: "option", class: "rmenu-item wd-pi" + (st.accounts[st.idx] && st.accounts[st.idx].id === a.id ? " on" : ""),
      onclick: () => { menu.close(); choose(a); } }, h("b", { class: "mono" }, a.username), opts.showOwner ? h("small", { class: "muted" }, a.customer) : null))
      : [h("div", { class: "rmenu-h" }, "No accounts found")]));
    paintList(st.accounts);
    q.oninput = debounce(async () => {
      try { const res = await api("GET", "dialer/accounts" + (q.value ? "?q=" + encodeURIComponent(q.value) : "")); paintList(usable(res.rows)); } catch (e) { list.replaceChildren(h("div", { class: "rmenu-h" }, e.message)); }
    }, 250);
    const menu = h("div", { class: "rmenu wd-pop", role: "dialog", "aria-label": "Choose an account" }, h("div", { class: "wd-psearch" }, q), list);
    const close = openPop(acctBtn, menu, Math.max(260, acctBtn.offsetWidth));
    menu.close = close;
    acctBtn.setAttribute("aria-expanded", "true");
    q.focus();
  }
  const usable = (rows) => rows.filter((r) => r.status === "active" && r.customer_status === "active");
  function choose(a) {
    if (st.call !== "none") { toast("Finish the call first.", true); return; }
    let j = st.accounts.findIndex((x) => x.id === a.id);
    if (j < 0) { st.accounts.unshift(a); j = 0; if (st.idx >= 0) st.idx++; }
    pick(j);
  }
  function press(k) {
    if (st.call === "active") { st.ua.dtmf(k); st.dtmf += k; paint(); return; }
    if (st.call !== "none") return;
    num.value += k; st.number = num.value; num.focus(); paint();
  }
  function dial() {
    const target = (num.value || "").replace(/[^0-9*#+]/g, "");
    if (!target || st.reg !== "registered" || st.call !== "none") return;
    st.number = target;
    st.ua.dial(target).catch(() => {});
  }
  async function doTransfer() {
    const t = xferIn.value.replace(/[^0-9*#+]/g, "");
    if (!t || !st.ua) { xferNote.textContent = "Enter a number or extension."; return; }
    xferGo.disabled = true; st.xfer = "Transferring…"; paint();
    const r = await st.ua.transfer(t);
    xferGo.disabled = false;
    st.xfer = r.ok ? "Transfer accepted. Connecting…" : `Transfer refused: ${r.why}`;
    paint();
  }
  function paintCid() {
    const acc = st.accounts[st.idx];
    const saved = (acc && acc.callerid) || "";
    cidSave.hidden = !acc || cidIn.value === saved;
    if (!cidSave.hidden) cidOk.hidden = true;
    cidIn.disabled = !acc || !!opts.readonlyCallerId;
    cidNote.textContent = hide.checked ? "Hidden on outgoing calls" : saved ? "" : "Empty: the account's default caller ID";
  }
  async function saveCid() {
    const acc = st.accounts[st.idx];
    if (!acc || cidSave.hidden) return;
    cidSave.disabled = true;
    try {
      const r = await run(() => api("POST", `dialer/line/${acc.id}/callerid`, { callerid: cidIn.value.trim() }), "Caller ID saved.");
      acc.callerid = r.callerid; cidOk.hidden = false;
    } catch { /* shown */ } finally { cidSave.disabled = false; paintCid(); }
  }
  async function paintPlan() {
    if (!planCard) return;
    const acc = st.accounts[st.idx];
    planNote.textContent = "";
    if (!acc) { planBox.replaceChildren("—"); return; }
    const mode = opts.plans || "none";
    const live = st.call !== "none";
    if (mode === "staff") {
      if (!st.plans) { try { st.plans = opts.planList || (await api("GET", "lookups")).rate_plans || []; } catch { st.plans = []; } }
      if (st.accounts[st.idx] !== acc) return;
      if (!st.plans.length) { planBox.replaceChildren(acc.plan || "—"); planNote.textContent = "No plans available"; return; }
      const sel = h("select", { class: "wd-plan", "aria-label": "Plan", disabled: live, title: live ? "Finish the call to change the plan" : "",
        onchange: busy(async () => {
          const r = await run(() => api("POST", `dialer/line/${acc.id}/plan`, { plan_id: Number(sel.value) }), "Plan changed.");
          acc.plan = r.plan; acc.plan_id = r.plan_id;
        }) },
      acc.plan_id ? null : h("option", { value: "" }, "—"), st.plans.map((p) => h("option", { value: String(p.id), selected: p.id === acc.plan_id }, p.name)));
      planBox.replaceChildren(sel);
      planNote.textContent = live ? "Finish the call to change the plan" : `Applies to every SIP account of ${acc.customer}.`;
      return;
    }
    if (mode === "portal") {
      let d;
      try { d = st.planMode || (st.planMode = await api("GET", "plan")); } catch { planBox.replaceChildren(acc.plan || "—"); return; }
      const mine = (d.plans || []).find((p) => p.current) || null;
      const open = (d.plans || []).filter((p) => !p.current);
      if (d.change_mode === "off" || !open.length) {
        planBox.replaceChildren(acc.plan || (mine && mine.name) || "—");
        planNote.textContent = d.change_mode === "off" ? "Contact your account manager to change your plan." : "No plans available";
        return;
      }
      const sel = h("select", { class: "wd-plan", "aria-label": "Plan", disabled: live || !!d.pending, title: live ? "Finish the call to change the plan" : "",
        onchange: busy(async () => {
          const r = await run(() => api("POST", "plan/change", { plan_id: Number(sel.value) }));
          st.planMode = null;
          toast(r.applied ? `Plan changed to ${r.plan}.` : `Plan change to ${r.plan} requested. Your administrator approves it.`);
          if (r.applied) acc.plan = r.plan;
          paintPlan();
        }) },
      h("option", { value: "", selected: true }, acc.plan || (mine && mine.name) || "—"), open.map((p) => h("option", { value: String(p.id) }, p.name)));
      planBox.replaceChildren(sel);
      planNote.textContent = d.pending ? `Waiting for approval: ${d.pending.plan_name || "plan change"}` : d.change_mode === "request" ? "A change is sent to your administrator." : "";
      return;
    }
    planBox.replaceChildren(acc.plan || "—");
  }
  function paint() {
    const acc = st.accounts[st.idx];
    regDot.className = "wd-dot " + ({ registered: "ok", connecting: "warn", failed: "err" }[st.reg] || "");
    regText.textContent = acc ? { registered: "Registered", connecting: "Connecting…", failed: "Not registered", offline: "Offline" }[st.reg] : "";
    regText.title = st.regWhy && st.reg !== "registered" ? st.regWhy : "";
    resetBtn.hidden = !acc;
    acctLabel.textContent = acc ? (opts.showOwner ? `${acc.username} — ${acc.customer}` : acc.username) : st.accounts.length ? "Choose an account" : "No active SIP account";
    acctLabel.classList.toggle("muted", !acc);
    const live = st.call === "active", ringing = st.call === "calling" || st.call === "ringing";
    callBtn.hidden = st.call !== "none";
    callBtn.disabled = !(num.value && st.reg === "registered");
    callBtn.title = !acc ? "Choose a SIP account first" : st.reg !== "registered" ? "Waiting for the line to register" : !num.value ? "Enter a number" : "";
    endBtn.hidden = !(live || ringing);
    endBtn.lastChild.textContent = ringing ? "Cancel" : "End call";
    answerBtn.hidden = declineBtn.hidden = st.call !== "incoming";
    for (const b of [muteBtn, holdBtn, xferBtn]) b.disabled = !live;
    muteBtn.replaceChildren(dlIcon(st.muted ? "micoff" : "mic"), h("span", {}, st.muted ? "Unmute" : "Mute"));
    holdBtn.replaceChildren(dlIcon(st.held ? "play" : "pause"), h("span", {}, st.held ? "Resume" : "Hold"));
    muteBtn.setAttribute("aria-pressed", String(st.muted)); holdBtn.setAttribute("aria-pressed", String(st.held));
    if (!live) xferBox.hidden = true;
    xferNote.textContent = st.xfer;
    hint.hidden = !ringing;
    num.disabled = st.call !== "none";
    back.hidden = !num.value || st.call !== "none";
    typeHint.hidden = !!num.value;
    dtmfLine.textContent = live && st.dtmf ? "Sent: " + st.dtmf : "";
    // the call panel
    let state = "", cls = "";
    if (st.call === "calling") { state = "Calling…"; cls = "warn"; }
    if (st.call === "ringing") { state = "Ringing…"; cls = "warn"; }
    if (st.call === "incoming") { state = "Incoming call"; cls = "info"; }
    if (live) { state = st.held ? "On hold" : "Connected"; cls = st.held ? "warn" : "ok"; }
    liveBox.className = "wd-live " + cls;
    liveBox.replaceChildren(...(st.call === "none" ? [h("span", { class: "wd-idle" }, st.reg === "registered" ? "No call in progress" : acc ? "No call in progress" : "Choose a SIP account to start")]
      : [h("div", { class: "wd-lnum mono" }, st.number), h("div", { class: "wd-lstate" }, h("span", { class: "wd-dot " + cls }), state),
        live ? h("div", { class: "wd-timer mono" }, fmtDur(Math.round((Date.now() - st.started) / 1000))) : null,
        live && st.far ? h("div", { class: "wd-far" }, "They pressed ", h("b", { class: "mono" }, st.far)) : null]));
    // phone layout: Keypad / Recent tabs
    shell.dataset.tab = st.tab;
    tabKey.setAttribute("aria-selected", String(st.tab === "keypad")); tabRec.setAttribute("aria-selected", String(st.tab === "recent"));
    tabRec.textContent = `Recent (${st.recentN})`;
    recentN.textContent = String(st.recentN);
  }
  const onReg = (s, why = "") => { st.reg = s; st.regWhy = why; paint(); };
  const onCall = (s, info = {}) => {
    if (s === "ended") {
      const was = st.call;
      st.call = "none"; st.muted = st.held = false; st.dtmf = ""; st.far = ""; st.xfer = "";
      clearInterval(st.timer);
      if (info.why && info.why !== "Call ended.") toast(info.why, !/ended|cancelled|hung up|declined|transfer/i.test(info.why));
      if (was !== "none") paintPlan();
      setTimeout(() => loadRecent().catch(() => {}), 2500);
    } else {
      const first = st.call === "none";
      st.call = s;
      if (info.number) st.number = info.number;
      if (first) paintPlan();
      if (s === "active") { st.started = Date.now(); clearInterval(st.timer); st.timer = setInterval(() => { if (!root.isConnected) clearInterval(st.timer); else paint(); }, 1000); }
    }
    paint();
  };
  const onDtmf = (k) => { st.far = (st.far + k).slice(-16); paint(); };
  const onTransfer = (code) => {
    st.xfer = code >= 200 && code < 300 ? "Transfer accepted." : code >= 300 ? `Transfer failed (${dlReason(code, "")}).` : "Transferring…";
    paint();
  };
  async function pick(i, reset) {
    if (st.call !== "none") { toast("Finish the call first.", true); return; }
    if (st.ua) st.ua.close();
    st.ua = null;
    st.idx = i;
    const acc = st.accounts[i];
    dlStore("acs-dialer-account", acc ? acc.id : "");
    cidIn.value = (acc && acc.callerid) || "";
    hide.checked = !!(acc && dlStore("acs-dialer-hide-" + acc.id));
    cidOk.hidden = true;
    paintCid(); paintPlan();
    onReg("offline");
    if (!acc) return;
    let cfg;
    try { cfg = await api(reset ? "POST" : "GET", `dialer/line/${acc.id}${reset ? "/reset" : ""}`); } catch (e) { onReg("failed", e.message); return; }
    if (cfg.plan) acc.plan = cfg.plan;
    if (st.idx !== i) return;
    st.ua = new DlSip(cfg, { reg: onReg, call: onCall, dtmf: onDtmf, transfer: onTransfer });
    st.ua.hideCli = hide.checked;
    st.ua.connect();
    loadRecent().catch(() => {});
  }
  async function loadAccounts() {
    const res = await api("GET", "dialer/accounts");
    st.accounts = usable(res.rows);
    if (!st.accounts.length) {
      st.idx = -1; paint();
      recent.replaceChildren(h("div", { class: "wd-empty" }, h("b", {}, "No active SIP account"), "Add a SIP account first, then call from here."));
      return;
    }
    const saved = Number(dlStore("acs-dialer-account"));
    const j = st.accounts.findIndex((a) => a.id === saved);
    // Any Call starts on "Choose an account"; we come back to the last one used
    if (j >= 0 || st.accounts.length === 1 || opts.autoPick) await pick(Math.max(j, 0));
    else { paint(); recent.replaceChildren(h("div", { class: "wd-empty" }, "Choose a SIP account to see its calls.")); }
  }
  async function loadRecent() {
    if (opts.compact) return;
    const acc = st.accounts[st.idx];
    if (!acc) { recent.replaceChildren(h("div", { class: "wd-empty" }, "Choose a SIP account to see its calls.")); return; }
    let res;
    try { res = await api("GET", `dialer/recent?sip_id=${acc.id}&limit=${st.recentLimit}`); } catch (e) { recent.replaceChildren(h("div", { class: "wd-empty" }, e.message)); return; }
    st.recentN = res.rows.length; paint();
    if (!res.rows.length) { recent.replaceChildren(h("div", { class: "wd-empty" }, h("b", {}, "No calls from this account yet."), "Calls you place show here.")); return; }
    const groups = [];
    for (const r of res.rows) {
      const day = String(r.started_at).slice(0, 10);
      const g = groups[groups.length - 1];
      if (g && g.day === day) g.rows.push(r); else groups.push({ day, rows: [r] });
    }
    const yday = new Date(new Date(res.server_today + "T00:00:00Z").getTime() - 86400000).toISOString().slice(0, 10);
    const result = (d) => ({ ANSWERED: "", BUSY: "Busy", "NO ANSWER": "No answer", CANCEL: "Cancelled", FAILED: "Failed", CONGESTION: "Failed", "NO CREDIT": "No credit", "NO ROUTE": "No route", BLOCKED: "Blocked", "ON-NET": "" }[d] ?? String(d || "").toLowerCase());
    recent.replaceChildren(...groups.map((g) => h("div", { class: "wd-grp" },
      h("div", { class: "wd-rh" }, g.day === res.server_today ? "Today" : g.day === yday ? "Yesterday" : fmtDate(g.day)),
      g.rows.map((r) => {
        const inbound = r.direction === "in", ok = r.disposition === "ANSWERED" || r.disposition === "ON-NET";
        const who = inbound ? r.src : r.dst;
        return h("button", { type: "button", class: "wd-rc" + (ok ? "" : " miss"), title: "Put this number in the dialer", onclick: () => { if (st.call === "none") { num.value = who; st.number = who; st.tab = "keypad"; paint(); } } },
          h("span", { class: "wd-ri" }, dlIcon(!ok && inbound ? "missed" : inbound ? "in" : "out")),
          h("span", { class: "wd-rm" }, h("b", { class: "mono" }, who), h("small", { class: "muted" }, `${inbound ? (ok ? "incoming" : "missed") : "outgoing"} · ${String(fmtTime(r.started_at)).slice(11, 16)}`)),
          h("span", { class: "wd-rd mono" + (ok ? "" : " bad") }, ok ? fmtDur(r.billsec) : result(r.disposition)));
      }))),
    res.has_more ? h("div", { class: "wd-more" }, h("button", { type: "button", class: "btn small", onclick: () => { st.recentLimit += 20; loadRecent(); } }, "Load more")) : null);
  }
  async function micCheck() {
    if (!window.isSecureContext) { micBox.hidden = false; micBox.replaceChildren(h("b", {}, "Secure connection required. "), "The microphone only works when this page is opened over https."); return; }
    if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) { micBox.hidden = false; micBox.replaceChildren(h("b", {}, "No microphone available. "), "This browser cannot use a microphone."); return; }
    let state = "prompt";
    try { state = (await navigator.permissions.query({ name: "microphone" })).state; } catch { /* not supported */ }
    if (state === "granted") { micBox.hidden = true; return; }
    micBox.hidden = false;
    micBox.replaceChildren(h("b", {}, state === "denied" ? "Microphone blocked. " : "Microphone access required. "),
      state === "denied" ? "Allow the microphone in the browser's site settings, then try again. " : "Allow microphone access to make calls. ",
      h("button", { type: "button", class: "btn small", onclick: async () => {
        try { const s2 = await navigator.mediaDevices.getUserMedia({ audio: true }); s2.getTracks().forEach((t) => t.stop()); } catch (e) { toast("The microphone was not allowed: " + e.message, true); }
        micCheck();
      } }, state === "denied" ? "Try again" : "Allow microphone"));
  }
  // the socket closes when the page goes away
  const watch = setInterval(() => { if (!root.isConnected && !opts.keepAlive) { clearInterval(watch); if (st.ua) st.ua.close(); } }, 1500);
  window.addEventListener("beforeunload", () => st.ua && st.ua.close(), { once: true });
  paint(); micCheck();
  loadAccounts().catch((e) => { onReg("failed", e.message); recent.replaceChildren(h("div", { class: "wd-empty" }, e.message)); });
  return { close: () => { clearInterval(watch); if (st.ua) st.ua.close(); }, state: st };
}

/* dlDialerPopover(anchor, api): the floating phone button's small dialer. It lives on document.body, so a call goes on
   while you move between pages; the button hides and shows it. */
function dlDialerPopover(anchor, apiFn) {
  let pop = document.getElementById("dl-pop");
  if (pop) {
    pop.hidden = !pop.hidden;
    if (!pop.hidden) dlPlacePop(pop, anchor);
    return pop;
  }
  const body = h("div", { class: "dl-pop-body" });
  const close = h("button", { type: "button", class: "sh-x", "aria-label": "Close the dialer", onclick: () => { pop.hidden = true; } }, "×");
  pop = h("div", { id: "dl-pop", class: "dl-pop", role: "dialog", "aria-label": "Web Dialer" },
    h("div", { class: "dl-pop-head" }, h("b", {}, "Web Dialer"), h("span", { class: "spacer" }), h("a", { class: "btn xs ghost", href: "#/dialer", onclick: () => { if (w.state.call === "none") { w.close(); pop.remove(); } else pop.hidden = true; } }, icon("l-external"), "Open full dialer"), close),
    body);
  document.body.append(pop);
  const w = dialerWidget(body, { api: apiFn, compact: true, plans: "none", keepAlive: true, autoPick: true, showOwner: true });
  pop.widget = w;
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && !pop.hidden && !document.querySelector(".scrim,.dialog,.rmenu")) pop.hidden = true; });
  dlPlacePop(pop, anchor);
  return pop;
}
function dlPlacePop(pop, anchor) {
  const r = anchor && anchor.getBoundingClientRect ? anchor.getBoundingClientRect() : null;
  pop.classList.toggle("dl-pop-left", !!(r && r.left < window.innerWidth / 2));
  // sit just above the button that opened it (CSSOM, not an inline style attribute, so CSP 'self' holds)
  if (r && r.top > 200) { pop.style.setProperty("bottom", Math.round(window.innerHeight - r.top + 12) + "px"); pop.style.setProperty("max-height", Math.round(r.top - 24) + "px"); }
}

// ------------------------------------------------------------------ shared screens: AI agents, campaigns, lists, AI calls, AI plans
/* ctx: {api(method, path, body), portal: bool, edit: bool, customers: [{id,name}], timer(fn, ms), hideCost: bool, base: "/api/",
   head: the page title row {title(t), sub(t), badges(...n), right(...n)}} */
const DL_STATUS = { draft: "", running: "ok", paused: "warn", stopped: "", done: "ok", enabled: "ok", disabled: "",
  pending: "", dialing: "warn", answered: "ok", pressed: "ok", optout: "warn", noanswer: "", busy: "", failed: "err", dnc: "", cancelled: "",
  "in-progress": "warn", initiated: "warn", processing: "warn", active: "ok", suspended: "warn" };
const DL_LABEL = { noanswer: "No answer", optout: "Opted out (9)", dnc: "Do not call", pressed: "Pressed 1", ivr: "IVR message", ai: "AI agent",
  tts: "Text to speech", audio: "Recording", number: "Phone number", sip: "SIP account", none: "Nothing (hang up)",
  draft: "Draft", running: "Running", paused: "Paused", stopped: "Stopped", done: "Done", pending: "Pending", dialing: "Dialing", answered: "Answered",
  busy: "Busy", failed: "Failed", cancelled: "Cancelled", enabled: "Enabled", disabled: "Disabled", "in-progress": "In progress", initiated: "Starting",
  processing: "Processing", active: "Active", suspended: "Suspended" };
const dlBadge = (st, title) => h("span", { class: "badge " + (DL_STATUS[st] ?? ""), title: title || null }, DL_LABEL[st] || st);
const dlPlus = (n) => (n && /^\d+$/.test(n) ? "+" + n : n || "");
const dlNoCost = (ctx) => ctx.portal || ctx.hideCost;
const dlMuted = (t) => h("span", { class: "muted" }, t);
const dlMin = (secs) => `${(Math.max(0, Number(secs) || 0) / 60).toFixed(1)}m`;
const dlConc = (n) => (Number(n) > 0 ? h("span", { class: "badge info" }, `${fmtInt(n)} at once`) : dlMuted("Unlimited"));

/* dlList: one table card in the kit's look — search, chips with counts and filters on the left; Refresh, Columns and
   Export on the right; inline row buttons with ⋯ for the rest; "1–50 of N" and the Rows pager in the footer. Returns load(). */
async function dlList(el, ctx, cfg) {
  // facets: several can be ticked (round 3); ticked facets on the same parameter join into one comma list
  // (status=running,paused = either), different parameters narrow together. cfg.facetsMulti:false keeps one ("All" + radio).
  let offset = 0, q = "", fset = new Set(), counts = null, lastRows = [], last = null, loadSeq = 0;
  const fMulti = cfg.facetsMulti !== false;
  const sizeKey = "acs-dl-rows-" + cfg.path.split("?")[0].replace(/\W+/g, "-");
  let size = cfg.pageSize || Number(dlStore(sizeKey)) || cfg.size || 50;
  // Filters are declared here and drawn by the kit's Filters panel: selects go under "More filters", cfg.dateRange
  // (true | {from, to}: parameter names) becomes its Date range section; the toolbar shows "Filters (n)" and the pills.
  const filters = (cfg.filters || []).filter(Boolean).map((f) => {
    const sel = h("select", { "aria-label": f.label, "data-flabel": f.flabel || null, onchange: () => { offset = 0; load(); } },
      h("option", { value: "" }, f.label), f.options.map(([v, l]) => h("option", { value: String(v) }, l)));
    sel.dataset.name = f.name;
    if (f.multi === false) sel.dataset.multi = "0"; // a toggle that stays single-choice in the Filters panel
    if (f.value) { if (typeof filterDefault === "function") filterDefault(sel, ""); if (typeof filterSet === "function") filterSet(sel, String(f.value)); else sel.value = String(f.value); }
    return sel;
  });
  if (cfg.dateRange) {
    const dr = cfg.dateRange === true ? {} : cfg.dateRange;
    for (const [name, label] of [[dr.from || "from", "From"], [dr.to || "to", "To"]]) {
      const d = h("input", { type: "date", "aria-label": label, "data-flabel": label, onchange: () => { offset = 0; load(); } });
      d.dataset.name = name; filters.push(d);
    }
  }
  const values = () => Object.fromEntries(filters.map((f) => [f.dataset.name, f.value]));
  const kpiSlot = cfg.kpis ? dlStrip() : null;
  const slot = h("div");
  el.replaceChildren(...[cfg.above || null, kpiSlot, slot].filter(Boolean));
  const params = (extra) => {
    const p = new URLSearchParams(cfg.params ? cfg.params() : {});
    if (q) p.set("q", q);
    for (const f of filters) if (f.value) p.set(f.dataset.name, f.value);
    for (const [k, v] of Object.entries(extra || {})) p.set(k, v);
    return p;
  };
  const url = (p) => `${cfg.path}${cfg.path.includes("?") ? "&" : "?"}${p}`;
  const facetParams = () => {
    const out = {};
    for (const i of [...fset].sort((a, b) => a - b)) for (const [k, v] of Object.entries(((cfg.facets || [])[i - 1] || {}).params || {})) out[k] = out[k] ? `${out[k]},${v}` : String(v);
    return out;
  };
  const countFacets = () => (cfg.facets && cfg.facetCounts !== false
    ? Promise.all([{}, ...cfg.facets.map((f) => f.params)].map((x) => ctx.api("GET", url(params({ ...x, limit: 1 }))).then((r) => r.total).catch(() => null)))
    : Promise.resolve(null));
  const text = (c, r) => { const v = c.csv ? c.csv(r) : c.render ? c.render(r) : r[c.key]; return v instanceof Node ? v.textContent : (v ?? ""); };
  const doExport = cfg.onExport ? () => cfg.onExport(params(facetParams())) : cfg.noExport ? null : () => {
    const cols = cfg.columns.filter((c) => c && c.label);
    downloadText(`${(cfg.exportName || cfg.path).replace(/\W+/g, "-")}-${today()}.csv`,
      [cols.map((c) => csvCell(c.label)).join(","), ...lastRows.map((r) => cols.map((c) => csvCell(text(c, r))).join(","))].join("\n"));
  };
  const filtered = () => !!(q || fset.size || filters.some((f) => f.value));
  function paint(res, error) {
    const chips = !cfg.facets ? null : fMulti
      ? cfg.facets.map((f, i) => ({ label: f.label, count: counts ? counts[i + 1] : null, on: fset.has(i + 1) }))
      : [{ label: cfg.allLabel || "All" }, ...cfg.facets].map((f, i) => ({ label: f.label, count: counts ? counts[i] : null, on: i === 0 ? !fset.size : fset.has(i),
        onClick: () => { fset = i ? new Set([i]) : new Set(); offset = 0; load(); } }));
    const onChips = cfg.facets && fMulti ? (idx) => { fset = new Set(idx.map((i) => i + 1)); offset = 0; load(); } : null;
    const f = filtered();
    const ckey = cfg.columnsKey === false ? null : (cfg.columnsKey || "dl-" + cfg.path.split("?")[0].replace(/\W+/g, "-"));
    // columns hidden until the user picks them in Columns (kept once they change the set)
    if (ckey && cfg.hideCols && localStorage.getItem("acs-cols:" + ckey) === null) colStore.set(ckey, new Set(cfg.hideCols));
    slot.replaceChildren(table(cfg.columns.filter(Boolean), res ? res.rows : null, {
      card: true, error, onRetry: () => load(),
      toolbar: cfg.toolbar === false ? null : {
        search: cfg.search === false ? null : { value: q, placeholder: cfg.search || "Search", onInput: (v) => { q = v; offset = 0; load(true); } },
        filters: filters.length ? filters : null, chips, onChips, chipsAll: counts ? counts[0] : null, filterLabel: cfg.facetsLabel || null, right: cfg.right ? cfg.right(load) : null,
        onRefresh: cfg.noRefresh ? null : () => load(), onExport: doExport },
      columnsKey: ckey,
      footNote: cfg.footNote, actions: cfg.actions ? (r) => cfg.actions(r, load) : null, inlineMax: cfg.inlineMax,
      rowMenu: cfg.rowMenu ? (r) => cfg.rowMenu(r, load) : null, onRow: cfg.onRow ? (r) => cfg.onRow(r, load) : null,
      emptyTitle: f ? "Nothing matches those filters" : cfg.empty && cfg.empty[0],
      emptyText: f ? "Clear the search or filters to see everything." : cfg.empty && cfg.empty[1],
      emptyAction: f ? h("button", { class: "btn", type: "button", onclick: () => { q = ""; fset = new Set(); offset = 0; filters.forEach((x) => { const v = typeof FDEF !== "undefined" && FDEF.has(x) ? FDEF.get(x) : ""; if (typeof filterSet === "function") filterSet(x, v); else x.value = v; }); load(); } }, "Clear filters") : (cfg.emptyAction || null),
      pager: res ? { offset, size, total: res.total, sizes: cfg.sizes, onPage: (o) => { offset = o; load(); },
        onSize: cfg.pageSize ? null : (n) => { size = n; offset = 0; dlStore(sizeKey, n); load(); } } : null,
      fit: cfg.fit,
    }));
    const inp = slot.querySelector(".tsearch input");
    if (inp && last === "search") { inp.focus(); inp.setSelectionRange(inp.value.length, inp.value.length); }
  }
  async function load(fromSearch) {
    last = fromSearch ? "search" : null;
    const p = params({ ...facetParams(), limit: size, offset });
    let res, c;
    const seq = ++loadSeq; // the Filters panel's Apply can fire several changes at once: only the newest answer is drawn
    try { [res, c] = await Promise.all([ctx.api("GET", url(p)), countFacets()]); } catch (e) { if (seq === loadSeq) paint(null, e); return null; }
    if (seq !== loadSeq) return res;
    counts = c;
    lastRows = res.rows || [];
    if (cfg.onData) cfg.onData(res, values());
    if (kpiSlot) kpiSlot.replaceChildren(...(cfg.kpis(res) || []).filter(Boolean).map((k) => dlTile(k.label, k.value, k)));
    paint(res);
    return res;
  }
  paint(null);
  await load();
  return load;
}

/* dlField: one labelled control, in form()'s look. */
const dlField = (label, control, help, wide, req) => h("label", { class: "field" + (wide ? " wide" : "") }, h("span", {}, label, req ? h("em", { class: "req" }, " *") : null), control, help ? h("small", {}, help) : null);
// dlPick: the kit's searchable picker for a select built by hand (owner, SIP account, agent, voice, list); the select
// stays the value, so .value, change events and replaceChildren(options) keep working
const dlPick = (sel, label) => (typeof picker === "function" ? picker(sel, { label }) : sel);
const dlShow = (el, on) => { const f = el.closest(".field") || el; f.hidden = !on; };
const dlSec = (label, help) => h("div", { class: "fsec" }, h("span", {}, label), h("i"), help ? h("small", { class: "fsec-help" }, help) : null);

async function dlVoices(ctx, prov) {
  try { return (await ctx.api("GET", "ai/voices" + (prov ? "?provider=" + prov : ""))).voices; } catch { return []; }
}
// who runs an agent: Any Call (the Any Call API key) or ElevenLabs
const dlProvName = (p) => (p === "anycall" ? "Any Call" : "ElevenLabs");
const dlRemote = (r) => (r.provider === "anycall" ? (r.remote_id ? `Any Call agent ${String(r.remote_id).replace(/^ac:/, "")} · dial ${r.sip_uri || "—"}` : "Not at Any Call yet")
  : r.remote_id || "Not at ElevenLabs yet");

// ---------------------------------------------------------------- live AI calls (polled every 3 s)
function dlLiveCalls(ctx) {
  const n = h("span", { class: "mono" }, "0");
  const body = h("div", { class: "dl-live-b" }, dlMuted("No AI call in progress."));
  const card = h("div", { class: "card dl-livecard" }, h("div", { class: "card-head" }, h("h2", {}, "Live AI calls · ", n), h("span", { class: "spacer" }), h("small", { class: "muted" }, "updates every 3 s")), body);
  const tick = async () => {
    if (!card.isConnected) return false;
    let res;
    try { res = await ctx.api("GET", "ai-calls?status=live&limit=20"); } catch { return true; }
    n.textContent = fmtInt(res.total);
    body.replaceChildren(res.rows.length ? table([
      { label: "Agent", key: "agent" }, ctx.portal ? null : { label: "Customer", render: (r) => r.customer || "House" },
      { label: "Dir", render: (r) => h("span", { class: "badge nodot" }, r.direction === "in" ? "In" : "Out") },
      { label: "Caller / DID", render: (r) => h("span", { class: "mono" }, `${dlPlus(r.caller) || "—"} → ${dlPlus(r.called) || "—"}`) },
      { label: "Started", render: (r) => fmtTime(r.started_at) }, { label: "Status", render: (r) => dlBadge(r.status) }].filter(Boolean), res.rows, { plain: true })
      : dlMuted("No AI call in progress."));
    return true;
  };
  tick();
  const t = setInterval(async () => { if (!(await tick())) clearInterval(t); }, 3000);
  return card;
}

// ---------------------------------------------------------------- AI agents
const DL_MODELS = ["gpt-4o-mini", "gpt-4o", "gpt-4.1-mini", "gpt-4.1", "gemini-2.0-flash", "gemini-2.5-flash", "claude-3-5-sonnet", "claude-sonnet-4"];
const DL_LANG = { en: "English", es: "Spanish", fr: "French", de: "German", it: "Italian", pt: "Portuguese", hi: "Hindi", ar: "Arabic", nl: "Dutch", pl: "Polish", ja: "Japanese", zh: "Chinese" };
const DL_EXAMPLES = [
  ["Receptionist", "You are the friendly receptionist of our company. Greet the caller, find out what they need, answer simple questions about opening hours and services, and offer to pass them to a person when they ask."],
  ["Appointment booking", "You book appointments. Ask for the caller's name, the service they want, and a day and time that suits them. Repeat the details back and confirm before you end the call."],
  ["Lead qualification", "You qualify sales leads. Ask what the caller is looking for, their budget, their timeline and the best way to reach them. Keep it short and polite."],
  ["Support triage", "You are first-line support. Find out the product, what went wrong and how urgent it is. Give simple fixes when you know them; otherwise collect the details for a technician."],
  ["Order status", "You answer questions about orders. Ask for the order number, then explain the usual delivery times and how to reach a person for anything else."],
];

async function dlAgentsPage(root, ctx) {
  const info = await ctx.api("GET", "ai/info");
  const hd = dlHead(ctx);
  hd.title(ctx.portal ? "My AI agents" : "AI voice agents");
  hd.sub(ctx.portal ? "Create a voice agent, then use it in a campaign. You're billed per minute of AI conversation."
    : "AI agents a number can forward to — they answer the call and the owner is billed per minute.");
  const count = h("span", { class: "badge nodot" }, "…");
  hd.badges(count, !info.has_key ? h("span", { class: "badge err" }, "No AI provider configured") : null);
  let reload = null;
  const newBtn = ctx.edit ? h("button", { class: "btn", type: "button", disabled: !info.has_key, title: info.has_key ? "" : (info.provider === "anycall" ? "Connect the Any Call API key in Settings → Default provider first" : "Add the ElevenLabs API key on AI Setup first"),
    onclick: () => dlAgentForm(ctx, null, reload, info) }, icon("plus"), "New agent") : null;
  hd.right(newBtn);
  const above = h("div", { class: "dl-stack" },
    !info.has_key ? h("div", { class: "banner" }, h("b", {}, "No AI provider configured. "),
      ctx.portal ? "Ask support to connect the AI provider." : info.provider === "anycall"
        ? h("span", {}, "AI provider is Any Call: connect the Any Call API key in ", h("a", { href: "#/settings?tab=anycall" }, "Settings → Default provider"), ".")
        : h("span", {}, "Add the ElevenLabs API key on ", h("a", { href: "#/ai-setup" }, "AI Setup"), ".")) : null,
    ctx.portal ? await dlPlanBox(ctx) : null,
    dlLiveCalls(ctx));
  reload = await dlList(root, ctx, {
    path: "ai-agents", search: "Agent name", above,
    facets: [{ label: "Enabled", params: { status: "enabled" } }, { label: "Disabled", params: { status: "disabled" } }],
    filters: [ctx.portal ? null : { name: "customer_id", label: "All owners", options: (ctx.customers || []).map((c) => [c.id, c.name]) }],
    empty: ["No AI agents yet", ctx.portal ? "Create one, then use it in a campaign." : "Create one, then point a campaign at it."],
    emptyAction: newBtn ? h("button", { class: "btn", type: "button", disabled: !info.has_key, onclick: () => dlAgentForm(ctx, null, reload, info) }, icon("plus"), "New agent") : null,
    onData: (res) => { count.textContent = `${fmtInt(res.total)} agent${res.total === 1 ? "" : "s"}`; },
    onRow: ctx.edit ? (r, rl) => dlAgentForm(ctx, r, rl, info) : null,
    actions: ctx.edit ? (r, rl) => [
      { label: "Edit", icon: "l-edit", run: () => dlAgentForm(ctx, r, rl, info) },
      { label: "Delete", icon: "l-trash", tone: "crit", run: () => dlAgentDelete(ctx, r, rl) },
      { label: `Send to ${dlProvName(r.provider)} again`, icon: "l-refresh", run: () => run(() => ctx.api("POST", `ai-agents/${r.id}/sync`), `Sent to ${dlProvName(r.provider)}.`).then(rl).catch(() => {}) },
      { label: "View calls", icon: "l-list", run: () => { location.hash = `#/${ctx.portal ? "ai-cdr" : "ai-calls"}?agent_id=${r.id}`; } },
    ] : null,
    inlineMax: 2,
    columns: [
      { label: "Agent", key: "name", render: (r) => h("div", {}, h("b", {}, r.name), h("div", { class: "muted small mono" }, dlRemote(r))), csv: (r) => r.name },
      ctx.portal ? null : { label: "Owner", key: "owner", render: (r) => r.owner || dlMuted("House") },
      { label: "Voice", key: "voice", render: (r) => r.voice_name || r.voice_id || dlMuted("Default voice") },
      ctx.portal ? { label: "Model", key: "llm", render: (r) => r.llm || dlMuted("Default") } : null,
      { label: "Language", key: "language", render: (r) => DL_LANG[r.language] || r.language },
      ctx.portal ? null : { label: "Sell/min", key: "sell", render: (r) => fmtRate(r.sell_per_min) },
      dlNoCost(ctx) ? null : { label: "Cost/min", key: "cost", render: (r) => fmtRate(r.cost_per_min) },
      { label: "Campaigns", key: "campaigns", num: true, render: (r) => h("span", { class: "badge nodot" }, fmtInt(r.campaigns)) },
      { label: "Calls", key: "calls", num: true, render: (r) => fmtInt(r.calls) },
      { label: "Status", key: "status", render: (r) => h("span", { class: "dl-badges" }, dlBadge(r.status), r.sync_error ? h("span", { class: "badge err", title: r.sync_error }, "Sync error") : null) },
    ],
  });
}

async function dlAgentDelete(ctx, r, reload) {
  const impact = [`${fmtInt(r.calls)} call${Number(r.calls) === 1 ? "" : "s"} stay in the AI call log`];
  if (Number(r.campaigns)) impact.unshift(`${fmtInt(r.campaigns)} campaign${Number(r.campaigns) === 1 ? "" : "s"} use this agent — a running one must be stopped first`);
  if (r.remote_id) impact.push(`The agent is also removed at ${dlProvName(r.provider)}`);
  if (!await confirmBox("Delete AI agent?", `"${r.name}" will be removed.`, "Delete agent", true, { impact, phrase: r.name })) return false;
  await run(() => ctx.api("DELETE", `ai-agents/${r.id}`), "Agent deleted.").catch(() => null);
  reload();
  return true;
}

async function dlAgentForm(ctx, row, reload, info) {
  const prov = row ? row.provider || "elevenlabs" : info.provider === "anycall" ? "anycall" : "elevenlabs", acAgent = prov === "anycall";
  const voices = await dlVoices(ctx, prov);
  const r = row || { language: "en", max_seconds: 600, status: "enabled", first_message: "Hi! Thanks for calling. How can I help you today?", voice_id: info.default_voice || "", sell_per_min: info.sell_per_min };
  const voiceOpts = [["", "Default voice"], ...voices.map((v) => [v.id, `${v.name}${v.category ? " · " + v.category : ""}`])];
  if (r.voice_id && !voices.some((v) => v.id === r.voice_id)) voiceOpts.push([r.voice_id, r.voice_name || r.voice_id]);
  const langs = (info.languages || ["en"]).map((l) => [l, DL_LANG[l] ? `${DL_LANG[l]} (${l})` : l]);
  const models = [["", `Default (${info.llm || "AI Setup"})`], ...DL_MODELS.map((m) => [m, m])];
  if (r.llm && !DL_MODELS.includes(r.llm)) models.push([r.llm, r.llm]);
  const f = form([
    { type: "heading", label: "General" },
    { name: "name", label: "Agent name", required: true, placeholder: "Reception bot", help: "Shown in campaigns and the AI call log." },
    ctx.portal ? null : { name: "customer_id", label: "Owner (billed account)", type: "select", int: true, required: true, search: true,
      options: [["", "House (not billed)"], ...(ctx.customers || []).map((c) => [c.id, c.name])], help: "Calls this agent takes are charged to this account per minute." },
    { name: "enabled", label: "Enabled", type: "bool", help: "A disabled agent keeps its settings but takes no calls." },
    { type: "heading", label: "Voice & language" },
    { name: "voice_id", label: "Voice", type: "select", search: true, options: voiceOpts, help: "Preview plays a short sample of the voice." },
    { name: "language", label: "Language", type: "select", search: true, options: langs, help: "The language the agent listens and speaks in." },
    acAgent ? null : { name: "llm", label: "AI model", type: "select", search: true, options: models, help: "The model ElevenLabs runs the conversation on." },
    { type: "heading", label: "Conversation" },
    { name: "first_message", label: "First message (greeting)", type: "textarea", placeholder: "Hi! Thanks for calling…", help: "The first thing the agent says when it picks up." },
    { name: "prompt", label: ctx.portal ? "Instructions" : "System prompt (instructions)", type: "textarea", required: true, placeholder: "You are the friendly receptionist of …",
      help: "Who the agent is, what it should do and what it must never say." },
    { name: "transfer_number", label: "Transfer number (optional)", placeholder: "15551234567", help: "The agent passes the caller here when they ask for a person." },
    { type: "heading", label: "Limits" },
    { name: "max_seconds", label: "Max call length (seconds)", type: "number", help: acAgent ? "From 30 to 3600 at Any Call. The agent ends the call at this length." : "From 15 to 7200. The agent ends the call at this length." },
    acAgent ? null : { name: "sip_uri", label: "AI SIP address", placeholder: "+15551234567", help: "The agent's phone number in ElevenLabs. Campaigns connect calls to it." },
    ctx.portal ? null : { type: "heading", label: "Billing" },
    ctx.portal ? null : { name: "sell_per_min", label: "Sell price / min ($)", type: "money", help: "Charged to the owner per started minute, unless an AI plan sets the price." },
    dlNoCost(ctx) ? null : { name: "cost_per_min", label: "Your cost / min ($)", type: "money", help: "Provider cost, for margin reports." },
  ], { ...r, customer_id: r.customer_id ?? "", enabled: r.status !== "disabled" });
  // voice preview and example instructions
  const prev = h("audio", { controls: true, preload: "none", class: "dl-prev", hidden: true });
  const prevBtn = h("button", { type: "button", class: "btn xs", title: "Hear this voice", onclick: () => {
    const v = f.inputs.voice_id.value;
    prev.src = `${ctx.base || "/api/"}ai/voices/${encodeURIComponent(v || "default")}/preview${acAgent ? "?provider=anycall" : ""}`;
    prev.hidden = false; prev.play().catch(() => {});
  } }, dlIcon("play2"), "Preview");
  f.inputs.voice_id.closest(".field").append(h("div", { class: "dl-prevrow" }, prevBtn, prev));
  if (ctx.portal || !row) {
    const chips = h("div", { class: "dl-examples" }, h("small", { class: "muted" }, "Example instructions:"), DL_EXAMPLES.map(([label, text]) =>
      h("button", { type: "button", class: "kchip", onclick: () => { f.inputs.prompt.value = text; f.inputs.prompt.dispatchEvent(new Event("input")); } }, label)));
    f.inputs.prompt.closest(".field").insertBefore(chips, f.inputs.prompt);
  }
  const save = h("button", { class: "btn primary", onclick: busy(async () => {
    const v = f.read();
    v.status = v.enabled ? "enabled" : "disabled"; delete v.enabled;
    v.voice_name = (voices.find((x) => x.id === v.voice_id) || {}).name || (v.voice_id === r.voice_id ? r.voice_name || "" : "");
    if (!ctx.portal && v.customer_id == null) v.customer_id = 0;
    await run(() => ctx.api(row ? "PUT" : "POST", row ? `ai-agents/${row.id}` : "ai-agents", v), row ? "Agent updated." : "Agent created.");
    close(); reload();
  }) }, row ? "Save agent" : "Create agent");
  const close = drawer(row ? "Edit AI agent" : "New AI agent", h("div", {},
    row && row.sync_error ? h("div", { class: "banner" }, h("b", {}, "Last sync failed: "), row.sync_error) : null,
    h("p", { class: "muted sheet-note" }, acAgent
      ? "This agent is kept in your Any Call account and answers with Any Call AI. Campaign calls reach it over the Any Call trunk; Any Call bills the AI minutes under your Any Call AI plan."
      : "Changes are applied at ElevenLabs when you save."), f.el), [save], { sub: row ? dlRemote(row) : acAgent ? "Any Call AI" : null });
}

// ---------------------------------------------------------------- contact lists
async function dlListsPage(root, ctx, inTab) {
  const hd = inTab ? dlHead({}) : dlHead(ctx);
  hd.title("Contact lists");
  hd.sub("Reusable lists of contacts for outbound campaigns. Create a list, paste contacts, then pick it on a campaign.");
  const count = h("span", { class: "badge nodot" }, "…");
  hd.badges(count);
  let reload = null;
  const newBtn = () => (ctx.edit ? h("button", { class: inTab ? "btn" : "btn primary", type: "button", onclick: () => dlListForm(ctx, null, reload) }, icon("plus"), "New list") : null);
  if (!inTab) hd.right(newBtn());
  reload = await dlList(root, ctx, {
    path: "contact-lists", search: "List name", right: inTab ? () => newBtn() : null,
    filters: ctx.portal ? [] : [{ name: "customer_id", label: "All owners", options: (ctx.customers || []).map((c) => [c.id, c.name]) }],
    empty: ["No contact lists yet", "Create one, add contacts, then point a campaign at it."],
    onData: (res) => { count.textContent = `${fmtInt(res.total)} list${res.total === 1 ? "" : "s"}`; },
    onRow: (r, rl) => dlListView(ctx, r, rl),
    actions: (r, rl) => [
      { label: "Open", icon: "l-list", run: () => dlListView(ctx, r, rl) },
      ctx.edit ? { label: "Rename", icon: "l-edit", run: () => dlListForm(ctx, r, rl) } : null,
      ctx.edit ? { label: "Delete", icon: "l-trash", tone: "crit", run: () => dlListDelete(ctx, r, rl) } : null,
    ],
    columns: [
      { label: "List", key: "name", render: (r) => h("div", {}, h("b", {}, r.name), r.description ? h("div", { class: "muted small" }, r.description) : null), csv: (r) => r.name },
      ctx.portal ? null : { label: "Owner", key: "owner", render: (r) => r.owner || dlMuted("House") },
      { label: "Contacts", key: "contacts", num: true, render: (r) => h("span", { class: "badge nodot" }, fmtInt(r.contacts)), csv: (r) => r.contacts },
      { label: "Campaigns", key: "campaigns", num: true, render: (r) => fmtInt(r.campaigns) },
      { label: "Created", key: "created", render: (r) => fmtTime(r.created_at) },
    ],
  });
}

async function dlListDelete(ctx, r, reload, after) {
  const impact = [`${fmtInt(r.contacts)} contact${Number(r.contacts) === 1 ? "" : "s"} are removed`];
  if (Number(r.campaigns)) impact.push(`${fmtInt(r.campaigns)} campaign${Number(r.campaigns) === 1 ? "" : "s"} keep the numbers they already have`);
  if (!await confirmBox("Delete contact list?", `"${r.name}" and its ${fmtInt(r.contacts)} contact(s) will be removed.`, "Delete list", true, { impact, phrase: r.name })) return;
  await run(() => ctx.api("DELETE", `contact-lists/${r.id}`), "List deleted.").catch(() => null);
  if (after) after();
  reload();
}

function dlPasteBox(placeholder) {
  const ta = h("textarea", { class: "mono dl-paste", "aria-label": "Numbers", placeholder: placeholder || "One contact per line: number, name, company, email\n15551230001, Alice, Acme, alice@example.com\n15551230002, Bob" });
  const file = h("input", { type: "file", accept: ".csv,.txt,text/csv,text/plain", hidden: true, "aria-label": "CSV file", onchange: async () => { const fl = file.files[0]; if (fl) ta.value = (ta.value ? ta.value + "\n" : "") + await fl.text(); file.value = ""; } });
  return { ta, file, el: h("div", { class: "dl-pastebox" }, ta, h("div", { class: "dl-file" }, h("button", { type: "button", class: "btn xs", onclick: () => file.click() }, icon("l-upload"), "Load CSV file"),
    h("small", { class: "muted" }, "Columns: number, name, then any other fields."), file)) };
}
function dlAddReport(r) {
  if (!r || r.added == null) return;
  toast(`${fmtInt(r.added)} numbers added${r.skipped ? `, ${fmtInt(r.skipped)} skipped (duplicates or not numbers)` : ""}.`);
}

function dlListForm(ctx, row, reload) {
  const f = form([
    { type: "heading", label: "List" },
    { name: "name", label: "List name", required: true, placeholder: "January leads", help: "Pick it when you set up a campaign." },
    ctx.portal ? null : { name: "customer_id", label: "Owner (customer)", type: "select", int: true, required: true, search: true, options: [["", "House"], ...(ctx.customers || []).map((c) => [c.id, c.name])],
      help: "Only this customer's campaigns can use the list." },
    { name: "description", label: "Description (optional)", help: "For you only." },
  ], row ? { ...row, customer_id: row.customer_id ?? "" } : {});
  const paste = row ? null : dlPasteBox();
  const close = drawer(row ? "Rename list" : "New contact list", h("div", {}, f.el, paste ? h("div", { class: "form dl-gap" }, dlSec("Contacts"), dlField("Contacts (optional)", paste.el, "You can add more later.", true)) : null), [
    h("button", { class: "btn primary", onclick: busy(async () => {
      const v = f.read();
      if (!ctx.portal && v.customer_id == null) v.customer_id = 0;
      if (paste) v.text = paste.ta.value;
      const res = await run(() => ctx.api(row ? "PUT" : "POST", row ? `contact-lists/${row.id}` : "contact-lists", v), row ? "List saved." : "List created.");
      dlAddReport(res); close(); reload();
    }) }, row ? "Save" : "Create list")]);
}

function dlListView(ctx, list, reload) {
  const el = h("div");
  const paste = dlPasteBox();
  let loadContacts = null;
  const body = h("div", {},
    ctx.edit ? h("div", { class: "form" }, dlSec("Add contacts"), dlField("Contacts", paste.el, null, true),
      h("div", { class: "dl-row wide" },
        h("button", { class: "btn small primary", onclick: busy(async () => {
          const res = await run(() => ctx.api("POST", `contact-lists/${list.id}/contacts`, { text: paste.ta.value }));
          dlAddReport(res); paste.ta.value = ""; if (loadContacts) loadContacts(); reload();
        }) }, "Add contacts"),
        h("button", { class: "btn small danger", onclick: busy(async () => {
          if (!await confirmBox("Remove every contact?", `"${list.name}" stays, empty.`, "Remove contacts", true, { impact: [`${fmtInt(list.contacts)} contact(s) are removed`] })) return;
          await run(() => ctx.api("DELETE", `contact-lists/${list.id}/contacts`), "Contacts removed."); if (loadContacts) loadContacts(); reload();
        }) }, "Clear all"))) : null,
    dlSec("Contacts"), el);
  const actions = ctx.edit ? [
    h("button", { class: "btn danger", onclick: () => dlListDelete(ctx, list, reload, () => close()) }, "Delete list"),
    h("button", { class: "btn", onclick: () => { close(); dlListForm(ctx, list, reload); } }, "Rename list")] : [];
  const close = drawer(list.name, body, actions, { wide: true, sub: [list.owner ? `Owner: ${list.owner}` : "", list.description, `${fmtInt(list.contacts)} contacts`].filter(Boolean).join(" · ") });
  dlList(el, ctx, {
    path: `contact-lists/${list.id}/contacts`, search: "Number or name", size: 100, fit: false, columnsKey: false, exportName: list.name,
    empty: ["No contacts yet", ctx.edit ? "Paste some above to fill this list." : ""],
    columns: [{ label: "Number", key: "number", render: (r) => dlPlus(r.number) }, { label: "Name", key: "name" }, { label: "Other fields", key: "extra", cls: "wrap" }],
  }).then((l) => { loadContacts = l; }).catch((e) => el.replaceChildren(h("div", { class: "empty" }, e.message)));
}

// ---------------------------------------------------------------- campaigns
async function dlCampaignsPage(root, ctx) {
  const info = await ctx.api("GET", "ai/info");
  const hd = dlHead(ctx);
  hd.title(ctx.portal ? "My campaigns" : "Campaigns");
  hd.sub(ctx.portal ? "Your outbound campaigns: dial a list, play a press-1 message or connect an AI agent. Export answered or failed contacts to CSV."
    : "Outbound dialer — dial a list, connect answered calls to an AI agent or a press-1 message. Billed through the owner's plan; concurrency-capped.");
  const count = h("span", { class: "badge ok" }, "…");
  hd.badges(count);
  let reloadList = null;
  hd.right(ctx.edit ? h("button", { class: "btn primary", type: "button", onclick: () => dlCampaignForm(ctx, null, () => reloadList && reloadList(), info) }, icon("plus"), "New campaign") : null);
  const t = tabs([
    { key: "list", label: "Campaigns", load: async (el) => { reloadList = await dlCampaignList(el, ctx, info, count); } },
    ctx.portal ? { key: "lists", label: "Contact lists", load: (el) => dlListsPage(el, ctx, true) } : null,
    { key: "dnc", label: "Do-not-call list", load: (el) => dlDncList(el, ctx) },
  ].filter(Boolean));
  root.replaceChildren(t.el);
}

const dlProgressText = (r) => {
  const ok = Number(r.answered) || 0, bad = Number(r.failed) || 0, live = Number(r.active) || 0, left = Number(r.pending) || 0;
  return h("span", { class: "mono dl-prog", title: `${ok} answered · ${bad} not reached · ${live} dialing now · ${left} left` },
    h("span", { class: "good" }, `${fmtInt(ok)}✓`), " ", h("span", { class: "bad" }, `${fmtInt(bad)}✗`), ` · ${fmtInt(live)}▶ · ${fmtInt(left)} left`);
};

async function dlCampaignList(el, ctx, info, count) {
  const control = (r, action, reload) => run(() => ctx.api("POST", `campaigns/${r.id}/${action}`)).then((res) => { toast(res.message || "Done."); reload(); }).catch(() => {});
  const fee = Number(info.fee_per_1k) || 0;
  const reload = await dlList(el, ctx, {
    path: "campaigns", search: "Campaign name",
    footNote: fee > 0 ? `Each number dialled costs ${fmtRate(info.fee_per_call)} (${fmtMoney(fee)} per 1,000), plus the call minutes at the plan's rates.`
      : "Calls are routed and billed as the campaign's SIP account, at its plan's rates.",
    facets: [{ label: "Running", params: { status: "running" } }, { label: "Paused", params: { status: "paused" } }, { label: "Draft", params: { status: "draft" } }, { label: "Done", params: { status: "done" } }],
    filters: [ctx.portal ? null : { name: "customer_id", label: "All owners", options: (ctx.customers || []).map((c) => [c.id, c.name]) }],
    empty: ["No campaigns yet", ctx.portal ? "Your outbound campaigns and their results will appear here." : "Create one, add contacts, then press ▶ to start dialing."],
    onData: (res) => { if (count) count.textContent = fmtInt(res.total); },
    onRow: (r, rl) => dlCampaignView(ctx, r.id, rl, info),
    inlineMax: 8,
    actions: (r, rl) => {
      const running = r.status === "running", left = Number(r.pending) || 0;
      const why = left ? "" : "No contacts to dial — add a contact list, or re-queue finished ones";
      return ctx.edit ? [
        { label: "", title: "Add contacts", icon: "l-upload", run: () => dlAddContacts(ctx, r, rl) },
        { label: "", title: "Call again (re-queue finished numbers)", icon: "l-refresh", show: () => !running, run: () => control(r, "requeue", rl) },
        { label: "", title: "Call log", icon: "l-list", run: () => dlCampaignView(ctx, r.id, rl, info) },
        running ? { label: "", title: "Pause", icon: "l-dl-pause", run: () => control(r, "pause", rl) }
          : { label: "", title: why || (r.status === "paused" ? "Resume" : "Start dialing"), icon: "l-dl-play", disabled: !left, run: () => control(r, "start", rl) },
        { label: "", title: "Stop", icon: "l-dl-stop", show: () => running || r.status === "paused", run: () => dlCampaignStop(ctx, r, rl) },
        { label: "Edit", icon: "l-edit", show: () => !running, run: () => dlCampaignForm(ctx, r, rl, info) },
        { label: "Del", icon: "l-trash", tone: "crit", show: () => !running, run: () => dlCampaignDelete(ctx, r, rl) },
      ] : [{ label: "", title: "Call log", icon: "l-list", run: () => dlCampaignView(ctx, r.id, rl, info) }];
    },
    columns: [
      { label: "Campaign", key: "name", render: (r) => h("div", {}, h("b", {}, r.name), h("div", { class: "muted small mono" }, `as ${r.sip_username || "—"}`)), csv: (r) => r.name },
      ctx.portal ? null : { label: "Owner", key: "owner" },
      { label: "Answers with", key: "answer", render: (r) => (r.answer_with === "ai" ? `AI: ${r.agent || "—"}` : "IVR: press 1") },
      { label: "Progress", key: "progress", render: (r) => dlProgressText(r), csv: (r) => `${r.answered} answered, ${r.failed} failed, ${r.active} dialing, ${r.pending} left` },
      { label: "Conc.", key: "conc", num: true, render: (r) => `${fmtInt(r.active)}/${fmtInt(r.max_concurrent)}` },
      { label: "Status", key: "status", render: (r) => dlBadge(r.status, r.status_note || null), csv: (r) => r.status },
    ],
  });
  if (ctx.timer) ctx.timer(() => { if (el.isConnected && !el.hidden && !document.querySelector(".scrim,.dialog,.rmenu")) reload().catch(() => {}); }, 5000);
  return reload;
}

async function dlCampaignStop(ctx, r, reload) {
  if (!await confirmBox("Stop campaign?", `"${r.name}" stops dialing now.`, "Stop campaign", true,
    { impact: [`${fmtInt(r.active)} call(s) in progress finish normally`, `${fmtInt(r.pending)} number(s) not called yet stay waiting; Start dials them again`] })) return;
  await run(() => ctx.api("POST", `campaigns/${r.id}/stop`), "Campaign stopped.").catch(() => {});
  reload();
}
async function dlCampaignDelete(ctx, r, reload, after) {
  const total = Number(r.numbers) || 0;
  if (!await confirmBox("Delete campaign?", `"${r.name}" and its ${fmtInt(total)} contact(s) will be removed.`, "Delete campaign", true,
    { impact: [`${fmtInt(total)} contact(s) and their call results are removed`, "Charges already made stay on the wallet"], phrase: r.name })) return;
  await run(() => ctx.api("DELETE", `campaigns/${r.id}`), "Campaign deleted.").catch(() => {});
  if (after) after();
  reload();
}
function dlAddContacts(ctx, r, reload) {
  const p = dlPasteBox();
  const close = drawer(`Add contacts — ${r.name}`, h("div", { class: "form" },
    h("p", { class: "muted sheet-note wide" }, "Numbers already in the campaign, or on the do-not-call list, are skipped."),
    dlField("Numbers", p.el, "One per line, with an optional name after a comma.", true, true)), [
    h("button", { class: "btn primary", onclick: busy(async () => {
      const res = await run(() => ctx.api("POST", `campaigns/${r.id}/numbers`, { text: p.ta.value }));
      dlAddReport(res); close(); reload();
    }) }, "Add contacts")]);
}

async function dlCampaignForm(ctx, row, reload, info) {
  const [accounts, agents, lists, voices] = await Promise.all([
    ctx.api("GET", "dialer/accounts").then((x) => x.rows).catch(() => []),
    ctx.api("GET", "ai-agents?limit=500").then((x) => x.rows).catch(() => []),
    ctx.api("GET", "contact-lists?limit=500").then((x) => x.rows).catch(() => []),
    info.has_key ? dlVoices(ctx) : [],
  ]);
  const r = row || { answer_with: "ivr", message_type: info.has_key ? "tts" : "audio", press1_action: "number", cps: 1, max_concurrent: 2, attempts: 1, retry_minutes: 30, voice_id: info.default_voice || "" };
  const opt = (v, l, cur) => h("option", { value: String(v ?? ""), selected: String(cur ?? "") === String(v ?? "") }, l);
  const sel = (name, options, value) => h("select", { name }, options.map(([v, l]) => opt(v, l, value)));
  const inp = (name, value, attrs = {}) => h("input", { name, value: value ?? "", autocomplete: "off", ...attrs });
  const owner = ctx.portal ? null : sel("customer_id", [["", "Pick the owner"], ...(ctx.customers || []).map((c) => [c.id, c.name])], r.customer_id);
  const sip = h("select", { name: "sip_account_id" });
  const list = h("select", { name: "list_id" });
  const agent = h("select", { name: "agent_id" });
  const p1agent = h("select", { name: "press1_agent_id" });
  const p1sip = h("select", { name: "press1_sip" });
  const fill = () => {
    const c = ctx.portal ? null : Number(owner.value) || null;
    const picked = ctx.portal || c;
    const accts = accounts.filter((a) => a.status === "active" && (ctx.portal || a.customer_id === c));
    sip.replaceChildren(opt("", !picked ? "Pick an owner first" : accts.length ? "Pick a SIP account" : "No active SIP account for this owner", r.sip_account_id), ...accts.map((a) => opt(a.id, a.username, r.sip_account_id)));
    p1sip.replaceChildren(...accts.map((a) => opt(a.username, a.username, r.press1_target)));
    const mine = lists.filter((l) => ctx.portal || l.customer_id === c);
    list.replaceChildren(opt("", "— none (add numbers manually) —", r.list_id), ...mine.map((l) => opt(l.id, `${l.name} · ${fmtInt(l.contacts)} contacts`, r.list_id)));
    const ags = agents.filter((g) => g.status === "enabled" && (ctx.portal || g.customer_id === c || g.customer_id == null));
    for (const [s2, cur] of [[agent, r.agent_id], [p1agent, r.press1_agent_id]]) {
      s2.replaceChildren(opt("", !picked ? "Pick an owner first" : ags.length ? "Pick an AI agent" : "No AI agent yet", cur), ...ags.map((g) => opt(g.id, g.name + (g.customer_id == null ? " (house)" : ""), cur)));
    }
  };
  if (owner) owner.onchange = fill;
  fill();
  const answer = sel("answer_with", [["ivr", "IVR message (press 1)"], ["ai", "AI agent"]], r.answer_with);
  const mtype = sel("message_type", [["tts", "Text to speech (ElevenLabs)"], ["audio", "Upload a recording (WAV)"]], r.message_type);
  const mtext = h("textarea", { name: "message_text", placeholder: "Hello! This is … Press 1 to speak to an agent, or 9 to stop these calls." });
  mtext.value = r.message_text || "";
  const voice = sel("voice_id", [["", "Default voice"], ...voices.map((v) => [v.id, v.name])], r.voice_id);
  const audio = h("input", { type: "file", accept: ".wav,audio/wav,audio/x-wav" });
  const p1 = sel("press1_action", [["number", "Transfer to a phone number"], ["sip", "Ring one of the owner's SIP accounts"], ["ai", "Connect to an AI agent"], ["none", "Nothing (thank and hang up)"]], r.press1_action);
  const p1num = inp("press1_target", r.press1_action === "number" ? r.press1_target : "", { placeholder: "15551234567", inputmode: "tel" });
  const callerId = inp("caller_id", r.caller_id, { placeholder: "15551234567", inputmode: "tel" });
  const cps = inp("cps", r.cps, { type: "number", step: "0.1", min: "0.1" });
  const conc = inp("max_concurrent", r.max_concurrent, { type: "number", min: "1", max: "20" });
  const attempts = inp("attempts", r.attempts, { type: "number", min: "1", max: "5" });
  const retry = inp("retry_minutes", r.retry_minutes, { type: "number", min: "1" });
  const localISO = (v) => { if (!v) return ""; const d = new Date(v); return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16); };
  const startAt = inp("start_at", localISO(r.start_at), { type: "datetime-local" });
  const hFrom = inp("hours_from", (r.hours_from || "").slice(0, 5), { type: "time" });
  const hTo = inp("hours_to", (r.hours_to || "").slice(0, 5), { type: "time" });
  const fee = ctx.portal ? null : inp("fee_per_call", r.fee_per_call ?? (Number(info.fee_per_call) ? info.fee_per_call : ""), { inputmode: "decimal", placeholder: "0.0002" });
  const numbers = row ? null : dlPasteBox("Numbers to call (optional when you pick a contact list)\n15551230001, Alice");
  const name = inp("name", r.name, { placeholder: "January promo" });
  const p1head = dlSec("When they press 1");
  const p9note = h("p", { class: "muted small wide" }, "Pressing 9 puts the number on the do-not-call list and hangs up.");
  const box = h("div", { class: "form" },
    row ? null : h("p", { class: "muted sheet-note wide" }, "Created as a draft. Add contacts, then press ▶ to start dialing."),
    dlSec("General"),
    dlField("Campaign name", name, null, false, true),
    owner ? dlField("Owner (billed)", dlPick(owner, "Owner"), "Calls, minutes and fees are charged to this account.", false, true) : null,
    dlSec("Target"),
    dlField("Answer with", answer, "What the person hears when they pick up."),
    dlField("AI agent", dlPick(agent, "AI agent"), "The agent talks to the person as soon as they answer.", false, true),
    dlField("Message", mtype, info.has_key ? null : "Text to speech needs the ElevenLabs API key on AI Setup. Until then, upload a recording."),
    dlField("Voice", dlPick(voice, "Voice")),
    dlField("Message text", mtext, "Played when the person answers. Say what 1 and 9 do.", true),
    dlField("Recording (WAV)", audio, row && Number(row.has_audio) && row.message_type === "audio" ? `Now: ${row.audio_name} (${row.audio_seconds}s). Pick a file to replace it.` : "Any WAV file; it is converted to 8 kHz for the phone line.", true),
    p1head,
    dlField("Then", p1),
    dlField("Number", p1num),
    dlField("SIP account", dlPick(p1sip, "SIP account")),
    dlField("AI agent to connect", dlPick(p1agent, "AI agent to connect")),
    p9note,
    dlSec("Contacts"),
    dlField("Contact list", dlPick(list, "Contact list"), "Every number on the list is queued when you save.", true),
    numbers ? dlField("Add numbers", numbers.el, null, true) : null,
    dlSec("Dialing"),
    dlField("Dial as (SIP account)", dlPick(sip, "Dial as (SIP account)"), "Calls are routed and billed as this account, at its plan's rates.", false, true),
    dlField("Caller ID (optional)", callerId, "Empty uses the account's caller ID."),
    dlField("Calls per second", cps, "The platform limit applies on top."),
    dlField("Max simultaneous calls", conc, "From 1 to 20. An AI plan's limit applies on top."),
    dlField("Attempts per number", attempts, "From 1 to 5."),
    dlField("Minutes between attempts", retry),
    dlField("Start at (optional)", startAt, "Leave empty to start when you press ▶."),
    dlField("Calling hours from", hFrom, "Server time. Leave both empty to call at any hour."),
    dlField("Calling hours to", hTo),
    fee ? dlSec("Billing") : null,
    fee ? dlField("Fee per number dialled ($)", fee, "Charged once per number, on its first attempt. Call minutes are billed by the plan.") : null);
  const sync = () => {
    const ai = answer.value === "ai";
    dlShow(agent, ai);
    for (const x of [mtype, voice, mtext, audio, p1, p1num, p1sip, p1agent]) dlShow(x, !ai);
    p1head.hidden = p9note.hidden = ai;
    if (!ai) {
      dlShow(voice, mtype.value === "tts"); dlShow(mtext, mtype.value === "tts"); dlShow(audio, mtype.value === "audio");
      dlShow(p1num, p1.value === "number"); dlShow(p1sip, p1.value === "sip"); dlShow(p1agent, p1.value === "ai");
    }
  };
  answer.onchange = mtype.onchange = p1.onchange = sync;
  sync();
  const mark = (ctl, msg) => { ctl.setAttribute("aria-invalid", "true"); return msg; };
  const save = h("button", { class: "btn primary", onclick: busy(async () => {
    box.querySelectorAll("[aria-invalid]").forEach((x) => x.removeAttribute("aria-invalid"));
    const missing = [!name.value.trim() && mark(name, "Campaign name"), owner && !owner.value && mark(owner, "Owner"), !sip.value && mark(sip, "Dial as"),
      answer.value === "ai" && !agent.value && mark(agent, "AI agent")].filter(Boolean);
    if (missing.length) { close.error(`Fill in: ${missing.join(", ")}.`); return; }
    const v = {
      name: name.value.trim(), sip_account_id: Number(sip.value) || 0, list_id: Number(list.value) || 0, answer_with: answer.value,
      agent_id: Number(agent.value) || 0, message_type: mtype.value, message_text: mtext.value, voice_id: voice.value, press1_action: p1.value,
      press1_target: p1.value === "number" ? p1num.value : p1.value === "sip" ? p1sip.value : "", press1_agent_id: Number(p1agent.value) || 0,
      caller_id: callerId.value, cps: Number(cps.value) || 1, max_concurrent: Number(conc.value) || 1, attempts: Number(attempts.value) || 1,
      retry_minutes: Number(retry.value) || 30, start_at: startAt.value ? new Date(startAt.value).toISOString() : "", hours_from: hFrom.value, hours_to: hTo.value,
    };
    if (owner) v.customer_id = Number(owner.value) || 0;
    if (fee) v.fee_per_call = fee.value || "0";
    if (numbers) v.numbers = numbers.ta.value;
    if (v.answer_with === "ivr" && v.message_type === "audio" && !audio.files[0] && !(row && Number(row.has_audio) && row.message_type === "audio")) { close.error("Pick the WAV recording."); return; }
    const res = await run(() => ctx.api(row ? "PUT" : "POST", row ? `campaigns/${row.id}` : "campaigns", v), row ? "Campaign saved." : "Created as a draft. Add contacts, then press ▶ to start dialing.");
    dlAddReport(res);
    if (v.answer_with === "ivr" && v.message_type === "audio" && audio.files[0]) await dlUpload(ctx, res.id, audio.files[0]).catch(() => {});
    close(); reload();
  }) }, row ? "Save campaign" : "Create campaign");
  const close = drawer(row ? "Edit campaign" : "New campaign", box, [save], { sub: row ? `as ${row.sip_username || "—"}` : null });
}

async function dlUpload(ctx, id, file) {
  if (file.size > 8 * 1024 * 1024) { toast("The file is too large (8 MB at most).", true); throw new Error("too large"); }
  const data = await new Promise((res, rej) => { const fr = new FileReader(); fr.onload = () => res(fr.result); fr.onerror = () => rej(fr.error); fr.readAsDataURL(file); });
  return run(() => ctx.api("POST", `campaigns/${id}/audio`, { name: file.name, data }), "Recording saved.");
}

async function dlCampaignView(ctx, id, reloadList, info) {
  const head = h("div"), calls = h("div");
  let reloadCalls = null, closed = false;
  const base = ctx.base || "/api/";
  const close = drawer("Campaign", h("div", {}, head, dlSec("Call log", "Per-contact results."), calls), [], { wide: true, onClose: () => { closed = true; reloadList().catch(() => {}); } });
  const title = head.closest(".drawer").querySelector(".drawer-head h2");
  async function paint() {
    const d = await ctx.api("GET", `campaigns/${id}`);
    const c = d.campaign, n = d.counts;
    const sum = (...k) => k.reduce((s2, x) => s2 + Number(n[x] || 0), 0);
    const total = sum("pending", "dialing", "answered", "pressed", "optout", "noanswer", "busy", "failed", "dnc", "cancelled");
    const row = { ...c, numbers: total, pending: n.pending || 0, active: d.active };
    const ctl = (action, label, cls = "", ic) => h("button", { class: "btn small " + cls, onclick: busy(async () => {
      const res = await run(() => ctx.api("POST", `campaigns/${id}/${action}`)); toast(res.message || "Done."); paint(); if (reloadCalls) reloadCalls();
    }) }, ic ? dlIcon(ic) : null, label);
    title.textContent = c.name;
    head.replaceChildren(
      h("div", { class: "dl-camp-head" }, dlBadge(c.status), c.status_note ? h("span", { class: "muted" }, c.status_note) : null, h("span", { class: "spacer" }),
        ctx.edit ? [
          c.status !== "running" ? ctl("start", c.status === "paused" ? "Resume" : "Start", "primary", "play") : null,
          c.status === "running" ? ctl("pause", "Pause", "", "pause") : null,
          c.status === "running" || c.status === "paused" ? h("button", { class: "btn small danger", onclick: () => dlCampaignStop(ctx, { ...row, name: c.name }, () => paint()) }, dlIcon("stop"), "Stop") : null,
          c.status !== "running" ? ctl("requeue", "Call again", "", "l-refresh") : null,
          h("button", { class: "btn small", onclick: () => dlAddContacts(ctx, c, () => { paint(); if (reloadCalls) reloadCalls(); }) }, icon("l-upload"), "Add contacts"),
          c.status !== "running" ? h("button", { class: "btn small", onclick: () => dlCampaignForm(ctx, c, () => paint(), info) }, icon("l-edit"), "Edit") : null,
          c.status !== "running" ? h("button", { class: "btn small danger", onclick: () => dlCampaignDelete(ctx, row, () => {}, () => close()) }, icon("l-trash"), "Delete") : null] : null),
      dlStrip(
        dlTile("Numbers", fmtInt(total), { caption: `${fmtInt(total - sum("pending") - Number(d.active))} finished` }),
        dlTile("Dialing now", fmtInt(d.active), { sub: `of ${fmtInt(c.max_concurrent)}` }),
        dlTile("Answered", fmtInt(sum("answered", "pressed", "optout")), { tone: "ok", caption: `${fmtInt(n.pressed || 0)} pressed 1 · ${fmtInt(n.optout || 0)} pressed 9` }),
        dlTile("Not reached", fmtInt(sum("noanswer", "busy", "failed")), { caption: `${fmtInt(n.dnc || 0)} on do-not-call` }),
        dlTile("Waiting", fmtInt(n.pending || 0), { caption: `${fmtInt(d.attempts)} attempts so far` }),
        dlTile("Charged", fmtMoney(Number(d.fees) + Number(d.call_charges)), { caption: `fees ${fmtMoney(d.fees)} · calls ${fmtMoney(d.call_charges)}` })),
      h("div", { class: "dl-facts" },
        h("div", {}, h("span", {}, "Dial as"), h("b", { class: "mono" }, c.sip_username || "—")),
        ctx.portal ? null : h("div", {}, h("span", {}, "Owner"), h("b", {}, c.owner || "—")),
        h("div", {}, h("span", {}, "Answer with"), h("b", {}, c.answer_with === "ai" ? `AI agent: ${c.agent || "—"}` : `${DL_LABEL[c.message_type]} message`)),
        c.answer_with === "ivr" ? h("div", {}, h("span", {}, "Press 1"), h("b", {}, c.press1_action === "ai" ? `AI agent: ${c.press1_agent || "—"}` : c.press1_action === "none" ? "Hang up" : `${DL_LABEL[c.press1_action]}: ${c.press1_target}`)) : null,
        h("div", {}, h("span", {}, "Pacing"), h("b", {}, `${Number(c.cps)} calls/s · ${c.max_concurrent} at once · ${c.attempts} attempt${Number(c.attempts) > 1 ? "s" : ""}`)),
        h("div", {}, h("span", {}, "Calling hours"), h("b", {}, c.hours_from ? `${String(c.hours_from).slice(0, 5)}–${String(c.hours_to).slice(0, 5)} server time (now ${d.server_time})` : "Any time")),
        c.list_name ? h("div", {}, h("span", {}, "Contact list"), h("b", {}, c.list_name)) : null),
      c.answer_with === "ivr" ? h("div", { class: "dl-audio" },
        Number(c.has_audio) ? h("audio", { controls: true, preload: "none", src: `${base}campaigns/${id}/audio.wav?v=${encodeURIComponent(c.audio_name || "")}` })
          : h("span", { class: "muted" }, c.message_type === "tts" ? "The voice message is made when the campaign starts." : "No recording yet."),
        ctx.edit && c.message_type === "tts" && c.status !== "running" ? h("button", { class: "btn small", onclick: busy(async () => { await run(() => ctx.api("POST", `campaigns/${id}/tts`), "Voice message made."); paint(); }) }, Number(c.has_audio) ? "Make the voice again" : "Preview voice") : null) : null);
  }
  const exportBtn = (what, label) => h("a", { class: "btn xs", href: `${base}campaigns/${id}/calls.csv?status=${what}`, download: "" }, icon("l-download"), label);
  await paint();
  reloadCalls = await dlList(calls, ctx, {
    path: `campaigns/${id}/calls`, search: "Number or name", size: 50, fit: false, columnsKey: false, noExport: true,
    facets: [{ label: "Answered", params: { status: "answered" } }, { label: "Pressed 1", params: { status: "pressed" } }, { label: "Failed", params: { status: "failed" } }, { label: "Waiting", params: { status: "pending" } }],
    right: () => [exportBtn("all", "Export all (CSV)"), exportBtn("answered", "Export answered"), exportBtn("failed", "Export failed")],
    empty: ["No calls here yet", ""],
    columns: [
      { label: "Number", key: "number", render: (r) => dlPlus(r.number) },
      { label: "Name", key: "name" },
      { label: "Result", key: "status", render: (r) => h("div", {}, dlBadge(r.status), r.note ? h("div", { class: "muted small" }, r.note) : null) },
      { label: "Key", key: "dtmf", render: (r) => h("span", { class: "mono" }, r.dtmf || "") },
      { label: "Attempts", key: "attempts", num: true, render: (r) => fmtInt(r.attempts) },
      { label: "Last dialed", key: "dialed", render: (r) => fmtTime(r.dialed_at) },
      { label: "Talk", key: "talk", num: true, render: (r) => (Number(r.billsec) ? fmtDur(r.billsec) : "") },
      { label: "Fee", key: "fee", num: true, render: (r) => (Number(r.fee) ? fmtRate(r.fee) : "") },
    ],
  });
  const tick = setInterval(() => {
    if (closed || !head.isConnected) { clearInterval(tick); return; }
    if (document.querySelectorAll(".scrim").length > 1 || document.querySelector(".dialog,.rmenu") || (calls.contains(document.activeElement) && document.activeElement.tagName === "INPUT")) return;
    paint().catch(() => {}); reloadCalls().catch(() => {});
  }, 3000);
}

async function dlDncList(el, ctx) {
  let reload = null;
  const addBtn = ctx.edit ? h("button", { class: "btn", type: "button", onclick: () => {
    const p = dlPasteBox("One number per line");
    const who = ctx.portal ? null : h("select", { "aria-label": "For" }, h("option", { value: "0" }, "Every customer"), (ctx.customers || []).map((c) => h("option", { value: String(c.id) }, c.name)));
    const close = drawer("Add to the do-not-call list", h("div", { class: "form" }, who ? dlField("For", who, "One customer's campaigns, or every customer's.", true) : null, dlField("Numbers", p.el, null, true, true)), [h("button", { class: "btn primary", onclick: busy(async () => {
      const res = await run(() => ctx.api("POST", "dnc", { text: p.ta.value, customer_id: who ? Number(who.value) : 0 })); dlAddReport(res); close(); reload();
    }) }, "Add numbers")]);
  } }, icon("plus"), "Add numbers") : null;
  reload = await dlList(el, ctx, {
    path: "dnc", search: "Number", right: () => addBtn,
    footNote: "Numbers here are never called by a campaign. People who press 9 are added automatically.",
    empty: ["Nobody is on the list", ""],
    actions: ctx.edit ? (r, rl) => [{ label: "Remove", icon: "l-trash", tone: "crit", show: () => !(ctx.portal && !Number(r.customer_id)),
      run: async () => {
        if (!await confirmBox("Remove from the do-not-call list?", `${dlPlus(r.number)} can be called by campaigns again.`, "Remove", true)) return;
        await run(() => ctx.api("DELETE", `dnc/${encodeURIComponent(r.number)}?customer_id=${r.customer_id}`), "Removed.").catch(() => {}); rl();
      } }] : null,
    columns: [
      { label: "Number", key: "number", render: (r) => dlPlus(r.number) },
      ctx.portal ? null : { label: "For", key: "for", render: (r) => (Number(r.customer_id) ? r.customer : dlMuted("Every customer")) },
      { label: "How", key: "source", render: (r) => ({ press9: "Pressed 9", manual: "Added by hand" }[r.source] || r.source) },
      { label: "Added", key: "added", render: (r) => fmtTime(r.created_at) },
    ],
  });
}

// ---------------------------------------------------------------- AI call log
async function dlAiCallsPage(root, ctx) {
  const hd = dlHead(ctx);
  hd.title(ctx.portal ? "AI Call History" : "AI Call Log");
  hd.sub(ctx.portal ? "Calls answered or placed by your AI agents. Click a call for its transcript and charges."
    : "AI agent calls across all customers. Click a call for its transcript, recording and full breakdown.");
  const range = h("span", { class: "badge nodot" }, "All time");
  hd.badges(range);
  let reload = null;
  hd.right(ctx.portal || !ctx.edit ? null : h("button", { class: "btn", type: "button", onclick: busy(async () => {
    const res = await run(() => ctx.api("POST", "ai-calls/sync")); toast(`${fmtInt(res.added)} new calls from ElevenLabs.`); if (reload) reload();
  }) }, icon("l-refresh"), "Fetch from ElevenLabs now"));
  const agents = await ctx.api("GET", "ai-agents?limit=500").then((x) => x.rows).catch(() => []);
  const want = (k) => { try { return new URLSearchParams(location.hash.split("?")[1] || "").get(k) || ""; } catch { return ""; } };
  const noCost = dlNoCost(ctx);
  reload = await dlList(root, ctx, {
    path: "ai-calls", search: "Number or conversation id", sizes: [50, 100, 200], size: 200, exportName: "ai-calls", hideCols: ["rate", "total"],
    facets: [{ label: "Inbound", params: { direction: "in" } }, { label: "Outbound", params: { direction: "out" } }],
    filters: [
      { name: "agent_id", label: "All AI agents", options: agents.map((g) => [g.id, g.name]), value: want("agent_id") },
      ctx.portal ? null : { name: "customer_id", label: "All customers", options: (ctx.customers || []).map((c) => [c.id, c.name]) }],
    dateRange: true, facetsLabel: "Direction", facetsMulti: false,
    kpis: (res) => [
      { label: "AI calls", value: fmtInt(res.sum.calls) }, { label: "AI minutes", value: fmtInt(res.sum.minutes), unit: "min" },
      { label: ctx.portal ? "Charged" : "Billed", value: fmtMoney(res.sum.billed) },
      noCost ? null : { label: "Provider cost", value: fmtMoney(res.sum.cost) },
      noCost ? null : { label: "Margin", value: fmtMoney(res.sum.margin), tone: Number(res.sum.margin) < 0 ? "crit" : "ok" }],
    onData: (res, v) => { range.textContent = v.from || v.to ? `${v.from || "start"} → ${v.to || "today"}` : "All time"; },
    empty: ["No AI calls in this window", "Calls show here a few minutes after they end."],
    onRow: (r) => dlAiCallView(ctx, r.id).catch(() => {}),
    columns: [
      { label: "Started", key: "started", render: (r) => fmtTime(r.started_at) },
      ctx.portal ? null : { label: "Customer", key: "customer", render: (r) => r.customer || dlMuted("House") },
      { label: "AI agent", key: "agent" },
      { label: "Campaign", key: "campaign", render: (r) => r.campaign || "" },
      { label: "Dir", key: "dir", render: (r) => h("span", { class: "badge nodot" }, r.direction === "in" ? "In" : "Out"), csv: (r) => r.direction },
      { label: "DID / dialed", key: "called", render: (r) => dlPlus(r.called) },
      { label: "Caller", key: "caller", render: (r) => dlPlus(r.caller) },
      { label: "Talk", key: "talk", num: true, render: (r) => fmtDur(r.duration) },
      { label: "AI /min", key: "rate", num: true, render: (r) => (Number(r.charged) ? fmtRate(r.rate) : "") },
      { label: "Status", key: "status", render: (r) => dlBadge(r.status) },
      { label: "AI", key: "ai", num: true, render: (r) => (Number(r.included_min) > 0 && !Number(r.billed) ? h("span", { class: "badge info" }, "Included") : Number(r.charged) ? fmtMoney(r.billed, 4) : ""),
        csv: (r) => r.billed },
      { label: "Total", key: "total", num: true, render: (r) => (Number(r.charged) ? fmtMoney(r.billed, 4) : "") },
      noCost ? null : { label: "Cost", key: "cost", num: true, render: (r) => fmtMoney(r.cost, 4) },
      noCost ? null : { label: "Margin", key: "margin", num: true, render: (r) => { const m = Number(r.billed) - Number(r.cost); return h("span", { class: m < 0 ? "bad" : "good" }, fmtMoney(m, 4)); }, csv: (r) => (Number(r.billed) - Number(r.cost)).toFixed(4) },
      { label: "Billed", key: "billed", render: (r) => (Number(r.charged) ? dlBadge("done") : h("span", { class: "muted", title: "Not billed yet" }, "unbilled")), csv: (r) => (Number(r.charged) ? "yes" : "no") },
      { label: "", key: "icons", plain: true, render: (r) => h("span", { class: "dl-icons" },
        Number(r.has_transcript) || r.summary ? h("span", { title: "Transcript" }, icon("l-msg")) : null, r.conversation_id ? h("span", { title: "Recording" }, dlIcon("rec")) : null), csv: () => "" },
    ],
  });
}

async function dlAiCallView(ctx, id) {
  const d = await run(() => ctx.api("GET", `ai-calls/${id}`));
  const c = d.call;
  const noCost = dlNoCost(ctx);
  const fact = (label, value, mono) => h("div", {}, h("span", {}, label), h("b", { class: mono ? "mono" : "" }, value || "—"));
  const ended = c.started_at && Number(c.duration) ? fmtTime(new Date(new Date(c.started_at).getTime() + Number(c.duration) * 1000)) : "";
  const mins = Math.ceil(Number(c.duration || 0) / 60);
  drawer("AI call", h("div", {},
    dlSec("Call"),
    h("div", { class: "dl-facts" },
      ctx.portal ? null : fact("Customer", c.customer || "House"),
      fact("AI agent", c.agent), fact("Caller", dlPlus(c.caller), true), fact("Dialed number", dlPlus(c.called), true),
      c.campaign ? fact("Campaign", c.campaign) : null,
      fact("Started", fmtTime(c.started_at), true), fact("Ended", ended, true), fact("Talk time", fmtDur(c.duration), true),
      fact("Status", DL_LABEL[c.status] || c.status), c.end_reason ? fact("End reason", c.end_reason) : null,
      fact("Conversation", c.conversation_id, true)),
    dlSec("Charges"),
    h("div", { class: "dl-facts" },
      fact("Priced on", c.plan ? `AI plan ${c.plan}` : "Pay-as-you-go"),
      fact("Rate", Number(c.charged) ? `${fmtRate(c.rate)} / min` : "—"),
      fact("Minutes", `${fmtInt(mins)} min${Number(c.included_min) ? ` (${fmtInt(c.included_min)} included)` : ""}`),
      fact("Total", Number(c.charged) ? fmtMoney(c.billed, 4) : "Not billed yet")),
    noCost ? null : dlSec("Cost & margin"),
    noCost ? null : h("div", { class: "dl-facts" }, fact("Provider cost", fmtMoney(c.cost, 4)),
      fact("Margin", fmtMoney(Number(c.billed) - Number(c.cost), 4))),
    c.summary ? h("div", { class: "note" }, h("b", {}, "Summary: "), c.summary) : null,
    d.note ? h("div", { class: "banner" }, d.note) : null,
    dlSec("Recording"),
    c.conversation_id ? h("audio", { controls: true, preload: "none", class: "dl-rec", src: `${ctx.base || "/api/"}ai-calls/${c.id}/audio` }) : dlMuted("No recording for this call."),
    dlSec("Transcript"),
    d.transcript && d.transcript.length ? h("div", { class: "dl-transcript" }, d.transcript.map((t) => h("div", { class: "dl-turn " + (t.role === "agent" ? "agent" : "user") },
      h("small", {}, `${t.role === "agent" ? "Agent" : "Caller"} · ${fmtDur(t.time_in_call_secs || 0)}`), h("p", {}, t.message || ""))))
      : h("div", { class: "empty" }, "No transcript for this call.")), [], { wide: true, status: dlBadge(c.status), sub: fmtTime(c.started_at) });
}

// ---------------------------------------------------------------- AI plans (staff)
async function dlAiPlansPage(root, ctx) {
  const hd = dlHead(ctx);
  hd.title("AI plans");
  hd.sub("Monthly AI subscriptions billed per customer — a monthly fee plus per-minute usage (the included bundle first).");
  const count = h("span", { class: "badge nodot" }, "…");
  hd.badges(count);
  let reloadPlans = null, reloadSubs = null;
  const both = () => { if (reloadPlans) reloadPlans(); if (reloadSubs) reloadSubs(); };
  hd.right(ctx.edit ? h("button", { class: "btn", type: "button", onclick: () => dlAssignPlan(ctx, null, null, both) }, icon("plus"), "Assign customer") : null,
    ctx.edit ? h("button", { class: "btn primary", type: "button", onclick: () => dlPlanForm(ctx, null, both) }, icon("plus"), "New plan") : null);
  const plansEl = h("div"), subsEl = h("div");
  root.replaceChildren(h("div", { class: "dl-stack" }, plansEl, h("h3", { class: "dl-h3" }, "Customer subscriptions"), subsEl));
  reloadPlans = await dlList(plansEl, ctx, {
    path: "ai-plans", search: "Plan name", fit: false,
    facets: [{ label: "Enabled", params: { status: "enabled" } }, { label: "Disabled", params: { status: "disabled" } }],
    empty: ["No plans yet", "Create one, then assign customers."],
    onData: (res) => { count.textContent = `${fmtInt(res.total)} plan${res.total === 1 ? "" : "s"}`; },
    onRow: ctx.edit ? (r) => dlPlanForm(ctx, r, both) : null,
    actions: ctx.edit ? (r) => [
      { label: "Edit", icon: "l-edit", run: () => dlPlanForm(ctx, r, both) },
      { label: "Assign", icon: "l-user", show: () => r.status === "enabled", run: () => dlAssignPlan(ctx, null, r, both) },
      { label: "Delete", icon: "l-trash", tone: "crit", run: async () => {
        if (!await confirmBox("Delete plan?", `"${r.name}" will be removed.`, "Delete plan", true,
          { impact: [`${fmtInt(r.subscribers)} active subscriber(s) — a plan in use cannot be deleted`, "Past charges stay on the customers' wallets"], phrase: r.name })) return;
        await run(() => ctx.api("DELETE", `ai-plans/${r.id}`), "Plan deleted.").catch(() => {}); both();
      } },
    ] : null,
    columns: [
      { label: "Plan", key: "name", render: (r) => h("div", {}, h("b", {}, r.name), r.description ? h("div", { class: "muted small" }, r.description) : null), csv: (r) => r.name },
      { label: "Monthly", key: "monthly", render: (r) => fmtMoney(r.monthly_fee) },
      { label: "Per-min", key: "permin", render: (r) => fmtRate(r.per_min_rate) },
      { label: "Included", key: "included", num: true, render: (r) => `${fmtInt(r.included_minutes)}m` },
      { label: "Concurrent", key: "conc", render: (r) => dlConc(r.max_concurrent), csv: (r) => r.max_concurrent },
      { label: "Self-service", key: "self", render: (r) => (Number(r.self_service) ? "Customers subscribe" : dlMuted("Staff assign")) },
      { label: "Subscribers", key: "subs", num: true, render: (r) => fmtInt(r.subscribers) },
      { label: "AI calls now", key: "now", num: true, render: (r) => fmtInt(r.active_calls) },
      { label: "Status", key: "status", render: (r) => dlBadge(r.status) },
    ],
  });
  reloadSubs = await dlList(subsEl, ctx, {
    path: "ai-subscriptions", search: "Customer or plan", fit: false, allLabel: "All current",
    facets: [{ label: "Active", params: { status: "active" } }, { label: "Suspended", params: { status: "suspended" } }, { label: "Cancelled", params: { status: "cancelled" } }],
    empty: ["No customers on a plan yet", "Assign one with “Assign customer”."],
    actions: ctx.edit ? (r) => [
      { label: "Change plan", icon: "l-edit", show: () => r.status !== "cancelled", run: () => dlAssignPlan(ctx, r, null, both) },
      { label: "Cancel", icon: "l-x", tone: "crit", show: () => r.status !== "cancelled", run: async () => {
        if (!await confirmBox("Cancel subscription?", `${r.customer} leaves ${r.plan} now. There is no refund for the current month.`, "Cancel subscription", true,
          { impact: ["AI calls go back to the agents' own per-minute price", "Included minutes left this month are lost"] })) return;
        await run(() => ctx.api("POST", `ai-subscriptions/${r.id}/cancel`), "Subscription cancelled.").catch(() => {}); both();
      } }] : null,
    columns: [
      { label: "Customer", key: "customer" },
      { label: "Plan", key: "plan" },
      { label: "Status", key: "status", render: (r) => dlBadge(r.status, r.note || null) },
      { label: "This period", key: "period", render: (r) => `${fmtInt(r.minutes_used)} of ${fmtInt(r.included_minutes)} min` },
      { label: "Monthly", key: "fee", render: (r) => fmtMoney(r.monthly_fee) },
      { label: "Next bill", key: "next", render: (r) => (r.status === "cancelled" ? "" : fmtTime(r.next_bill_at)) },
      { label: "Since", key: "since", render: (r) => fmtTime(r.created_at) },
    ],
  });
}

function dlPlanForm(ctx, row, reload) {
  const r = row || { status: "enabled", self_service: 1, monthly_fee: "", per_min_rate: "", included_minutes: 0, max_concurrent: 0 };
  const f = form([
    { type: "heading", label: "Plan" },
    { name: "name", label: "Plan name", required: true, placeholder: "AI Starter" },
    { name: "description", label: "Description", placeholder: "Shown to customers on the AI plans page.", help: "One line about who the plan is for." },
    { type: "heading", label: "Price" },
    { name: "monthly_fee", label: "Monthly fee ($)", type: "money", help: "Charged on assignment, then every month." },
    { name: "per_min_rate", label: "Per-minute rate ($)", type: "money", help: "Sell price once the included minutes are used up." },
    { name: "included_minutes", label: "Included minutes / month", type: "number", help: "0 = none; minutes beyond this bill at the per-minute rate." },
    { type: "heading", label: "Limits" },
    { name: "max_concurrent", label: "Concurrent AI calls", type: "number",
      help: "How many AI calls one subscriber may have up at once. 0 = unlimited. Campaigns never dial past it. Applies to the next call." },
    { type: "heading", label: "Availability" },
    { name: "self_service", label: "Customers may subscribe themselves", type: "bool", help: "No: only staff can assign it." },
    { name: "enabled", label: "Enabled", type: "bool", help: "A disabled plan keeps its subscribers but takes no new ones." },
  ], { ...r, self_service: Number(r.self_service) === 1, enabled: r.status !== "disabled" });
  const close = drawer(row ? "Edit AI plan" : "New AI plan", h("div", {}, h("p", { class: "muted sheet-note" }, "Monthly fee + per-minute rate + an included-minute bundle."), f.el), [
    h("button", { class: "btn primary", onclick: busy(async () => {
      const v = f.read();
      v.status = v.enabled ? "enabled" : "disabled"; delete v.enabled;
      await run(() => ctx.api(row ? "PUT" : "POST", row ? `ai-plans/${row.id}` : "ai-plans", v), row ? "Plan updated." : "Plan created.");
      close(); reload();
    }) }, row ? "Save plan" : "Create plan")]);
}

async function dlAssignPlan(ctx, sub, plan, reload) {
  const plans = await ctx.api("GET", "ai-plans?limit=500&status=enabled").then((x) => x.rows).catch(() => []);
  const f = form([
    { type: "heading", label: "Subscription" },
    { name: "customer_id", label: "Customer", type: "select", int: true, required: true, readonly: !!sub, search: true, help: "The account the monthly fee is taken from.",
      options: [["", "Select a customer…"], ...(ctx.customers || []).map((c) => [c.id, c.name])] },
    { name: "plan_id", label: "Plan", type: "select", int: true, required: true, search: true, options: [["", "Select a plan…"], ...plans.map((p) => [p.id, `${p.name} · ${fmtMoney(p.monthly_fee)}/month`])],
      help: "The first month is charged immediately on assignment." },
  ], { customer_id: sub ? sub.customer_id : "", plan_id: plan ? plan.id : sub ? sub.plan_id : "" });
  const close = drawer(sub ? `Change plan — ${sub.customer}` : "Assign a customer to a plan", h("div", {},
    h("p", { class: "muted sheet-note" }, sub ? "The current plan ends now (no refund) and the new one starts today." : "A customer already on a plan is moved to this one."), f.el), [
    h("button", { class: "btn primary", onclick: busy(async () => {
      const v = f.read();
      if (sub) v.customer_id = sub.customer_id;
      await run(() => ctx.api("POST", "ai-subscriptions", v), "Plan assigned.");
      close(); reload();
    }) }, "Assign plan")]);
}

// ---------------------------------------------------------------- AI plans (customer)
/* dlPlanBox: the "My AI agents" plan line: the current plan, or pay-as-you-go, with a way to the plans. */
async function dlPlanBox(ctx) {
  let d;
  try { d = await ctx.api("GET", "ai-plans"); } catch { return null; }
  const c = d.current;
  const open = () => dlPlansSheet(ctx, async () => { const nb = await dlPlanBox(ctx); if (nb) box.replaceWith(nb); });
  const box = h("div", { class: "card dl-planbox" },
    h("div", { class: "dl-pb-main" },
      h("span", { class: "wd-lbl" }, "AI plan"),
      c ? h("b", {}, c.plan, " ", dlBadge(c.status)) : h("b", {}, "Pay-as-you-go"),
      h("small", { class: "muted" }, c ? (c.status === "suspended" ? "Paused — add balance to reactivate." :
        `${fmtInt(c.minutes_used)} of ${fmtInt(c.included_minutes)} included minutes used · next bill ${fmtDate(c.next_bill_at)}`) +
        (c && !c.self_assigned ? " · Assigned by your administrator." : "")
        : "AI minutes are charged at the agent's price per minute.")),
    h("span", { class: "spacer" }),
    d.rows.length ? h("button", { class: "btn small", type: "button", onclick: open }, c ? "Change plan" : "See AI plans") : null);
  return box;
}

function dlPlansSheet(ctx, after) {
  const body = h("div");
  const close = drawer("AI plans", body, [], { wide: true, sub: "Subscribe to answer calls with AI voice agents and run outbound AI campaigns." });
  dlPortalPlans(body, ctx, () => { close(); if (after) after(); }).catch((e) => body.replaceChildren(h("div", { class: "empty" }, e.message)));
}

async function dlPortalPlans(root, ctx, after) {
  const d = await ctx.api("GET", "ai-plans");
  const c = d.current;
  const bal = Number(d.balance) || 0;
  const subscribe = async (p) => {
    const fee = Number(p.monthly_fee) || 0;
    const replace = c ? ", and this replaces your current plan (no refund for the remainder of it)" : "";
    if (!await confirmBox(`Subscribe to ${p.name}?`, `${fmtMoney(fee)} is charged now and again each month from your wallet balance${replace}. It renews monthly; you can cancel anytime.`,
      c ? "Switch plan" : "Subscribe", false, { impact: [`Balance before: ${fmtMoney(bal)}`, `Balance after: ${fmtMoney(bal - fee)}`] })) return;
    await run(() => ctx.api("POST", `ai-plans/${p.id}/subscribe`), c ? "AI plan switched." : "Subscribed.").catch(() => null);
    if (after) after(); else dlPortalPlans(root, ctx);
  };
  const cards = d.rows.map((p) => {
    const cur = c && c.plan_id === p.id;
    const fee = Number(p.monthly_fee) || 0;
    return h("div", { class: "card dl-plan" + (cur ? " on" : "") },
      h("div", { class: "dl-plan-h" }, h("b", {}, p.name), cur ? dlBadge(c.status) : null),
      h("div", { class: "dl-plan-fee" }, h("b", { class: "mono" }, fmtMoney(fee)), h("small", { class: "muted" }, " / month")),
      p.description ? h("p", { class: "muted small" }, p.description) : null,
      h("ul", { class: "dl-plan-l" },
        h("li", {}, h("b", {}, `${fmtInt(p.included_minutes)} min`), " included every month"),
        h("li", {}, h("b", { class: "mono" }, fmtRate(p.per_min_rate)), " per minute after that"),
        h("li", {}, Number(p.max_concurrent) ? [h("b", {}, fmtInt(p.max_concurrent)), " concurrent AI calls"] : "Unlimited concurrent calls"),
        h("li", {}, "AI voice agents answer your calls"), h("li", {}, "Outbound AI calling campaigns")),
      cur ? h("button", { class: "btn", type: "button", disabled: true }, "Current plan")
        : Number(p.self_service) ? h("button", { class: "btn primary", type: "button", disabled: fee > bal, title: fee > bal ? "Add balance first" : "", onclick: busy(() => subscribe(p)) }, c ? "Switch to this plan" : "Subscribe")
          : h("small", { class: "muted" }, "Assigned by your administrator"));
  });
  root.replaceChildren(h("div", { class: "dl-stack" },
    c ? h("div", { class: "card dl-planbox" }, h("div", { class: "dl-pb-main" }, h("span", { class: "wd-lbl" }, "Current plan"), h("b", {}, c.plan, " ", dlBadge(c.status)),
      h("small", { class: "muted" }, `${fmtInt(c.minutes_used)} of ${fmtInt(c.included_minutes)} included minutes used this period · next bill ${fmtDate(c.next_bill_at)}`)))
      : h("div", { class: "banner" }, h("b", {}, "No AI plan. "), "You pay as you go: AI minutes are charged at the agent's price per minute."),
    cards.length ? h("div", { class: "dl-plans" }, cards) : h("div", { class: "empty" }, "No AI plans are available right now."),
    h("div", { class: "card dl-how" }, h("b", {}, "How AI billing works"),
      h("p", { class: "muted small" }, "The monthly fee is charged now and again each month from your wallet balance. Included minutes are used first each month, before per-minute billing starts. AI conversation time beyond the bundle is billed per started minute. If the wallet cannot cover a renewal, the plan pauses until you add balance."))));
}

async function dlPortalSubscription(root, ctx) {
  const hd = dlHead(ctx);
  hd.title("AI Subscription");
  hd.sub("Your AI plan, what it includes and what it has cost.");
  const d = await ctx.api("GET", "ai-subscription?limit=1");
  const c = d.current;
  hd.badges(c ? dlBadge(c.status) : h("span", { class: "badge nodot" }, "no plan"));
  hd.right(c ? h("button", { class: "btn danger", type: "button", onclick: busy(async () => {
    if (!await confirmBox("Cancel your AI plan?", "AI stops being billed on the plan immediately; there is no refund for the current month.", "Cancel plan", true,
      { impact: ["AI calls go back to the agent's price per minute", `${fmtInt(Math.max(0, c.included_minutes - c.minutes_used))} included minutes left this month are lost`] })) return;
    await run(() => ctx.api("POST", "ai-subscription/cancel"), "AI plan cancelled.");
    dlPortalSubscription(root, ctx);
  }) }, "Cancel plan") : h("button", { class: "btn primary", type: "button", onclick: () => dlPlansSheet(ctx, () => dlPortalSubscription(root, ctx)) }, "See AI plans"));
  const top = c ? dlStrip(
    dlTile("Plan", c.plan, { caption: `${fmtMoney(c.monthly_fee)} / month` }),
    dlTile("Used this period", fmtInt(c.minutes_used), { unit: "min", sub: `of ${fmtInt(c.included_minutes)}`, caption: "Included minutes are used first" }),
    dlTile("Per-minute rate", fmtRate(c.per_min_rate), { caption: "after the included minutes" }),
    dlTile("Concurrent AI calls", Number(c.max_concurrent) ? fmtInt(c.max_concurrent) : "Unlimited", { caption: `${fmtInt(c.active_calls)} up now` }),
    dlTile("Next bill", fmtDate(c.next_bill_at), { caption: c.status === "suspended" ? "Paused — add balance to reactivate." : "renews monthly" }))
    : h("div", { class: "banner" }, h("b", {}, "No AI plan. "), "Subscribe to an AI plan to answer calls with AI voice agents and run outbound AI campaigns, or keep paying as you go.");
  const list = h("div");
  root.replaceChildren(h("div", { class: "dl-stack" }, top, h("h3", { class: "dl-h3" }, "Subscription charges"), list));
  await dlList(list, ctx, {
    path: "ai-subscription", search: false, fit: false, columnsKey: false,
    empty: ["No subscription charges yet", ""],
    columns: [
      { label: "Date", key: "date", render: (r) => fmtTime(r.created_at) },
      { label: "Plan", key: "plan" },
      { label: "Kind", key: "kind", render: (r) => (r.kind === "first" ? "First month" : "Monthly renewal") },
      { label: "Charged", key: "amount", render: (r) => fmtMoney(r.amount) },
      { label: "Balance before", key: "before", render: (r) => fmtMoney(r.balance_before) },
      { label: "Balance after", key: "after", render: (r) => fmtMoney(r.balance_after) },
    ],
  });
}

// exports for the Node unit checks (no effect in the browser)
if (typeof module !== "undefined") module.exports = { dlMD5, dlParse, dlDigest, dlSplitComma, dlParam, dlURI, DlSip, dlReason };
