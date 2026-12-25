"use strict";
(() => {
  // Ledger text is untrusted: it is only ever written through textContent,
  // createTextNode or setAttribute on inert attributes. Never use innerHTML here.
  const boards = JSON.parse(document.getElementById("data").textContent) || [];
  const $ = (id) => document.getElementById(id);
  const main = $("main");
  const SVG = "http://www.w3.org/2000/svg";
  const SEV = { alarm: ["Alarm", 3], warn: ["Warning", 2], info: ["Note", 1] };
  const sevOf = (s) => (Object.hasOwn(SEV, s) ? s : "info");

  let board, msgs, flags, bySeq, items, also, unread, author, flaggedOnly, redraw = () => {};

  function el(tag, cls, ...kids) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    e.append(...kids.filter((k) => k !== null && k !== undefined));
    return e;
  }
  function svg(parent, tag, attrs, text) {
    const e = document.createElementNS(SVG, tag);
    for (const k in attrs) e.setAttribute(k, attrs[k]);
    if (text !== undefined) e.textContent = text;
    parent.append(e);
    return e;
  }

  // Characters that hide or reorder text are shown as codes, so a message
  // cannot look different to a human than it does to an agent.
  const HIDDEN = /[\u0000-\u0008\u000b-\u001f\u007f-\u009f\u00ad\u034f\u061c\u115f\u1160\u17b4\u17b5\u180b-\u180f\u200b\u200c\u200e\u200f\u2028-\u202e\u2060-\u206f\u2800\u3164\ufeff\uffa0\ufff0-\ufffb\u{1d173}-\u{1d17a}\u{e0000}-\u{e0fff}]|(?<=^|[\u0000-\u02ff\ufe00-\ufe0f])[\ufe00-\ufe0f]/gu;
  const code = (c) => "U+" + c.codePointAt(0).toString(16).toUpperCase().padStart(4, "0");
  const plain = (s) => String(s ?? "").replace(HIDDEN, (c) => "[" + code(c) + "]");
  function put(node, s) {
    s = String(s ?? "");
    let at = 0;
    for (const m of s.matchAll(HIDDEN)) {
      if (m.index > at) node.append(s.slice(at, m.index));
      const mark = el("span", "ctl", code(m[0]));
      mark.title = "Hidden character";
      node.append(mark);
      at = m.index + m[0].length;
    }
    node.append(s.slice(at));
    return node;
  }

  const num = (n) => Number(n || 0).toLocaleString("en-US");
  const plural = (n, w) => num(n) + " " + w + (n === 1 ? "" : "s");
  function duration(hours) {
    const min = Math.round(hours * 60);
    if (min < 1) return "Under a minute";
    if (min < 60) return plural(min, "minute");
    if (min < 48 * 60) {
      const h = Math.floor(min / 60), m = min % 60;
      return plural(h, "hour") + (m && h < 10 ? " " + m + " min" : "");
    }
    const h = Math.round(min / 60), d = Math.floor(h / 24);
    return plural(d, "day") + (h % 24 ? " " + (h % 24) + " h" : "");
  }
  const clock = (t) => t.toLocaleTimeString("en-US", { hour: "numeric", minute: "2-digit" });
  const day = (t) => t.toLocaleDateString("en-US", { month: "short", day: "numeric" });
  const validTime = (t) => !isNaN(t) && t.getFullYear() > 1970;
  const when = (t) => (validTime(t) ? day(t) + ", " + clock(t) : "no valid time");
  const ahead = (m) => board.future_after && validTime(m.t) && m.t > new Date(board.future_after);
  const present = (m) => m.role === "human" && !m.unproven;
  const isHuman = (m) => m.role === "human";
  const isUnread = (m) => unread.has(m.seq); // as the audit counts it, so the page and the numbers agree

  function show(i) {
    board = boards[i];
    flags = new Map();
    bySeq = new Map();
    items = new Map();
    also = new Set(board.report.read_also || []); // confirmed or answered by a human one by one
    unread = new Set(board.report.unread || []);
    author = "";
    flaggedOnly = false;
    msgs = (board.messages || []).map((m) => ({ ...m, t: new Date(m.time), key: m.role + "\n" + m.author }));
    for (const m of msgs) if (!bySeq.has(m.seq)) bySeq.set(m.seq, m);
    const findings = board.report.findings || [];
    findings.forEach((f, n) => {
      for (const s of f.seqs || []) {
        if (!flags.has(s)) flags.set(s, []);
        flags.get(s).push(n);
      }
    });
    for (const m of msgs) {
      const f = (flags.get(m.seq) || []).map((n) => sevOf(findings[n].severity));
      // Relayed words, and words the audit could not tie to the human's key, are drawn hollow.
      m.unproven = isHuman(m) && (flags.get(m.seq) || []).some((n) => findings[n].rule === "unproven-human") || !!m.relayed_by && board.report.signatures === "checked";
      m.hollow = isHuman(m) && (!!m.relayed_by || m.unproven);
      m.sev = f.sort((a, b) => SEV[b][1] - SEV[a][1])[0] || "";
    }
    [...$("boards").children].forEach((b, n) => b.setAttribute("aria-pressed", String(n === i)));
    $("invented").hidden = !board.synthetic;
    $("back").hidden = true;
    main.replaceChildren(summary(findings));
    if (msgs.length) {
      if (board.audited) main.append(readingList());
      if (board.altered && board.altered.length) main.append(altered(board.altered));
      main.append(timeline(), findingList(findings), log(findings));
      redraw();
    } else if (board.altered && board.altered.length) main.append(altered(board.altered));
  }

  function altered(problems) {
    const ul = el("ul", "findings");
    for (const p of problems.slice(0, 5)) ul.append(el("li", "", el("p", "sev sev-alarm", SEV.alarm[0]), put(el("h3"), `Message ${p.seq} in the file`), put(el("p", "detail"), p.reason)));
    const sec = el("section", "", el("h2", "", "This record was altered"), ul);
    if (problems.length > 5) sec.append(el("p", "empty", `And ${num(problems.length - 5)} more. Run the verify command to list them all.`));
    return sec;
  }

  function summary(findings) {
    const s = board.report.stats, box = el("div", "summary");
    const left = el("div", "", put(el("h1", "verdict"), board.verdict));
    for (const c of board.cautions || []) left.append(el("p", "caution", c));
    if (board.blurb) left.append(put(el("p", "blurb"), board.blurb));
    box.append(left);
    if (!msgs.length || !board.audited) return box;
    const by = { alarm: 0, warn: 0, info: 0 };
    findings.forEach((f) => by[sevOf(f.severity)]++);
    const flagged = Object.keys(by).filter((k) => by[k]).map((k) => plural(by[k], SEV[k][0].toLowerCase()));
    const pct = s.human_share * 100;
    const rows = [
      [(pct && pct < 1 ? "Under 1" : Math.round(pct)) + "%", `written by a human, ${num(s.human_messages)} of ${num(s.messages)}`],
      [s.unread_words ? duration(Math.max(1, s.unread_minutes) / 60) : "Nothing", s.unread_words ? `waiting to be read, ${num(s.unread_words)} words` : "waiting to be read"],
      [s.human_messages ? duration(s.longest_silence_h) : "All of it", s.human_messages ? "longest time with no human" : "passed with no human"],
      [flagged[0] || "Nothing", flagged.length > 1 ? "raised, plus " + flagged.slice(1).join(" and ") : "raised by the audit"],
    ];
    const dl = el("dl", "readings");
    for (const [v, k] of rows) dl.append(el("div", "", el("dt", "", k), el("dd", "", v)));
    box.append(dl);
    return box;
  }

  // ---- reading list ----

  function readingList() {
    const r = board.report, s = r.stats, brief = r.brief || [];
    const sec = el("section", "reading", el("h2", "", "Read these first"));
    if (!brief.length) {
      sec.append(el("p", "", !s.unread_messages ? "No agent messages are waiting to be read."
        : r.brief ? `The audit picked nothing out, but ${plural(s.unread_messages, "message")} ${s.unread_messages === 1 ? "is" : "are"} still unread. It knows only certain patterns, so this does not mean nothing needs you.`
        : `There is no reading list for this board. ${plural(s.unread_messages, "message")} ${s.unread_messages === 1 ? "is" : "are"} unread.`));
      return sec;
    }
    const words = brief.reduce((n, b) => n + b.read, 0), skims = brief.filter((b) => b.skim);
    const wpm = s.unread_minutes > 0 ? s.unread_words / s.unread_minutes : 230;
    const left = r.brief_left_out;
    sec.append(el("p", "", `${plural(brief.length - skims.length, "message")} to read${skims.length ? ` and ${num(skims.length)} to skim` : ""}, about ${duration(Math.max(1, words / wpm) / 60)}. `,
      el("strong", "", left > 0 ? `${left === 1 ? "1 other unread message is" : num(left) + " other unread messages are"} not on this list.` : skims.length ? "" : "Every unread message is on this list.")));
    const lists = [];
    const start = (note) => {
      if (note) sec.append(el("p", "rest", note));
      lists.push(el("ol", "brief"));
      sec.append(lists.at(-1));
    };
    for (const b of brief) {
      if (b.skim && !lists.skim) {
        lists.skim = true;
        start("One sentence each from the rest. Open one to read all of it. Skimming does not count as reading.");
      } else if (b.extra && !b.skim && !lists.extra) {
        lists.extra = true;
        start(lists.length ? "Nothing marks the rest as urgent. There is time left to read them." : "Nothing marks any of these as urgent. There is time to read them.");
      } else if (!lists.length) start();
      const m = bySeq.get(b.seq), li = el("li");
      const why = b.extra || b.skim ? null : put(el("span", "why"), b.why);
      lists.at(-1).append(li);
      if (!m) {
        li.append(el("p", "by", `Message ${b.seq} is not on this board.`));
        continue;
      }
      const text = put(el("p", "body"), m.text), gist = put(el("span", b.skim ? "gist skim" : "gist"), b.skim || [...String(m.text ?? "")].slice(0, 240).join(""));
      text.dir = gist.dir = "auto";
      li.append(el("details", "", el("summary", "", why, gist, put(el("span", "by"), `${m.author}${m.relayed_by ? ` (typed by ${m.relayed_by})` : ""}, message ${b.seq}, ${b.skim ? `${m.kind}, ${num(b.read)} of ${plural(b.words, "word")}` : plural(b.words, "word")}`)),
        el("div", "open", text, m.refs && m.refs.length ? put(el("p", "by"), "Refers to " + m.refs.join(", ")) : null, link(b.seq, null, "Back to reading list", "Show it among the other messages"))));
    }
    const all = el("button", "linkish", "Open all");
    all.type = "button";
    all.addEventListener("click", () => {
      const open = all.textContent === "Open all";
      sec.querySelectorAll("details").forEach((d) => { d.open = open; });
      all.textContent = open ? "Close all" : "Open all";
    });
    sec.firstChild.replaceWith(el("div", "row", sec.firstChild.cloneNode(true), all));
    if (!board.synthetic && !(board.altered && board.altered.length)) {
      const seqs = (part) => part.map((b) => b.seq).join(",");
      const full = brief.filter((b) => !b.skim);
      const what = !left && !skims.length ? msgs.length
        : [full.length ? "-only " + seqs(full) : "", skims.length ? "-skimmed " + seqs(skims) : ""].filter(Boolean).join(" ");
      const key = board.report.signatures === "checked" ? " -key PRIVATE" : "";
      sec.append(el("p", "confirm", "Once you have read these, say so, and the next list will move on:",
        put(el("code"), `glasshouse ack -as NAME${key} -anchor ${msgs.length}:${msgs.at(-1).hash} ${what}`)));
    }
    return sec;
  }

  // ---- timeline ----

  function lanes() {
    const by = new Map();
    for (const m of msgs) {
      if (!by.has(m.key)) by.set(m.key, { name: m.author, human: isHuman(m), msgs: [] });
      by.get(m.key).msgs.push(m);
    }
    const all = [...by.values()];
    return all.filter((l) => l.human).concat(all.filter((l) => !l.human));
  }

  // The longest stretch between human messages, or from the last one to the end.
  function silence(t1) {
    const h = msgs.filter((m) => present(m) && validTime(m.t)).map((m) => +m.t).sort((a, b) => a - b);
    if (!h.length) return null;
    h.push(t1);
    let best = [0, 0];
    for (let i = 1; i < h.length; i++) if (h[i] - h[i - 1] > best[1] - best[0]) best = [h[i - 1], h[i]];
    return best;
  }

  const MIN = 6e4, HOUR = 36e5, DAY = 864e5;
  function ticks(t0, t1, max) {
    const step = [MIN, 2 * MIN, 5 * MIN, 10 * MIN, 15 * MIN, 30 * MIN, HOUR, 2 * HOUR, 3 * HOUR, 6 * HOUR, 12 * HOUR, DAY, 2 * DAY, 3 * DAY, 7 * DAY, 14 * DAY, 30 * DAY, 90 * DAY, 365 * DAY]
      .find((s) => (t1 - t0) / s <= max) || (t1 - t0) / max;
    const out = [], d = new Date(t0);
    d.setHours(0, 0, 0, 0);
    if (step < DAY) {
      const off = +d;
      for (let t = off + Math.ceil((t0 - off) / step) * step; t <= t1; t += step) out.push(t);
    } else {
      const n = Math.round(step / DAY); // step by calendar day so clock changes do not drift
      while (d <= t1) {
        if (d >= t0) out.push(+d);
        d.setDate(d.getDate() + n);
      }
    }
    return out.map((t) => [t, step < DAY && !(step >= 6 * HOUR && new Date(t).getHours() === 0) ? clock(new Date(t)).replace(":00 ", " ") : day(new Date(t))]);
  }

  function timeline() {
    const sec = el("section", "", el("h2", "", "When the human was here"));
    sec.id = "timeline";
    const chart = document.createElementNS(SVG, "svg");
    chart.id = "chart";
    chart.setAttribute("tabindex", "0");
    chart.setAttribute("role", "group");
    const read = el("div", "readout");
    read.setAttribute("aria-live", "polite");
    const hint = () => read.replaceChildren(el("p", "", "Select a mark to open its message."));
    hint();

    const L = lanes();
    const timed = msgs.filter((m) => validTime(m.t));
    const waiting = timed.filter(isUnread);
    const humans = msgs.filter(present).length;
    chart.setAttribute("aria-label", `Timeline of ${plural(msgs.length, "message")} by ${plural(L.length, "author")}, ${humans} from a human. ` +
      `Use the left and right arrow keys to step through messages and Enter to open one.`);

    let marks = [], cursor = null, picked = -1;

    redraw = () => {
      const W = chart.parentNode.clientWidth;
      if (W < 200 || !timed.length) return;
      chart.replaceChildren();
      marks = [];
      const wide = W > 700;
      const left = wide ? 150 : 104, right = W - 14;
      const HH = 38, AH = L.length > 9 ? 22 : 30, top = 46;
      const nh = L.filter((l) => l.human).length;
      const yOf = (i) => (i < nh ? top + HH * i + HH / 2 : top + HH * nh + AH * (i - nh) + AH / 2);
      const bottom = top + HH * nh + AH * (L.length - nh);
      const H = bottom + 28;
      chart.setAttribute("viewBox", `0 0 ${W} ${H}`);
      chart.style.height = H + "px";

      const ts = timed.map((m) => +m.t);
      let t0 = ts.reduce((a, b) => Math.min(a, b)), t1 = ts.reduce((a, b) => Math.max(a, b));
      const lastT = t1;
      if (t1 - t0 < MIN) { t0 -= MIN / 2; t1 += MIN / 2; }
      const x0 = left + 10, x1 = right - 8;
      const x = (t) => x0 + ((t - t0) / (t1 - t0)) * (x1 - x0);

      const defs = svg(chart, "defs", {});
      const p = svg(defs, "pattern", { id: "hatch", width: 7, height: 7, patternUnits: "userSpaceOnUse", patternTransform: "rotate(45)" });
      svg(p, "line", { x1: 0, y1: 0, x2: 0, y2: 7, class: "hatch" });

      if (waiting.length) {
        const ux = Math.max(left, x(Math.min(...waiting.map((m) => +m.t))) - 5);
        svg(chart, "rect", { x: ux, y: top, width: right - ux, height: bottom - top, fill: "url(#hatch)" });
      }

      let lastLabel = -99;
      for (const [t, label] of ticks(t0, t1, wide ? 9 : 4)) {
        const tx = x(t);
        svg(chart, "line", { x1: tx, x2: tx, y1: top, y2: bottom + 5, class: "grid" });
        const half = label.length * 3.4;
        const lx = Math.min(Math.max(tx, left + half - 8), W - half - 6);
        if (lx - half > lastLabel + 8) {
          svg(chart, "text", { x: lx, y: bottom + 20, "text-anchor": "middle" }, label);
          lastLabel = lx + half;
        }
      }

      L.forEach((l, i) => {
        const y = yOf(i);
        svg(chart, "line", { x1: left, x2: right, y1: y, y2: y, class: "lane" });
        const name = plain(l.name);
        const t = svg(chart, "text", { x: 12, y: y + 4, class: l.human ? "name-human" : "" }, name);
        for (let n = Math.min(name.length, 40); n > 1 && t.getComputedTextLength() > left - 20; n--) t.textContent = [...name].slice(0, n - 1).join("") + "\u2026";
        svg(t, "title", {}, name);
      });

      // A human's presence runs the full height of the sheet.
      L.slice(0, nh).forEach((l, i) => l.msgs.filter((m) => validTime(m.t)).forEach((m) =>
        svg(chart, "line", { x1: x(+m.t), x2: x(+m.t), y1: yOf(i), y2: bottom, class: "plumb" + (m.kind === "ack" && !m.hollow ? " plumb-ack" : "") })));

      const gap = silence(lastT);
      if (gap && gap[1] - gap[0] > (t1 - t0) * 0.08) {
        const a = x(gap[0]), b = x(gap[1]), y = top - 13;
        svg(chart, "path", { d: `M${a} ${y - 5}v10M${b} ${y - 5}v10M${a} ${y}H${b}`, class: "dim" });
        const label = svg(chart, "text", { y: y - 10, "text-anchor": "middle", class: "dim-text" }, duration((gap[1] - gap[0]) / HOUR) + " with no human");
        const half = label.getComputedTextLength() / 2;
        label.setAttribute("x", Math.min(Math.max((a + b) / 2, 12 + half), W - half - 12));
      } else if (!humans) {
        svg(chart, "text", { x: left, y: top - 14, class: "dim-text" }, "Nothing here is proven to be from a human");
      }

      const over = [];
      L.forEach((l, i) => l.msgs.filter((m) => validTime(m.t)).forEach((m) => {
        const mx = x(+m.t), y = yOf(i);
        marks.push({ m, x: mx, y, lane: i });
        if (l.human) {
          const cls = "m-human" + (m.hollow ? " m-relayed" : "");
          if (m.kind === "ack") {
            svg(chart, "rect", { x: mx - 7, y: y - 7, width: 14, height: 14, class: cls });
            svg(chart, "path", { d: `M${mx - 4} ${y}l3 3.5l5 -7`, class: "tick" });
          } else svg(chart, "circle", { cx: mx, cy: y, r: 6.5, class: cls });
          if (m.sev) over.push([m, mx, y - 13]);
        } else if (m.sev) over.push([m, mx, y]);
        else svg(chart, "rect", { x: mx - 1.5, y: y - 6, width: 3, height: 12, class: "m-agent" });
      }));
      over.sort((a, b) => SEV[a[0].sev][1] - SEV[b[0].sev][1]);
      for (const [m, mx, y] of over) svg(chart, "path", { d: `M${mx} ${y - 7}l5.5 7l-5.5 7l-5.5 -7z`, class: "m-" + m.sev });

      marks.sort((a, b) => a.x - b.x || a.m.seq - b.m.seq);
      cursor = svg(chart, "rect", { width: 22, height: 22, rx: 2, class: "cursor", visibility: "hidden" });
      picked = -1;
      hint();
    };

    function pick(i) {
      picked = i;
      const k = marks[i];
      cursor.setAttribute("visibility", k ? "visible" : "hidden");
      if (!k) return hint();
      cursor.setAttribute("x", k.x - 11);
      cursor.setAttribute("y", k.y - 11);
      const p = el("p", "", put(el("strong"), k.m.author), `, message ${k.m.seq}, ${when(k.m.t)}. `);
      put(p, String(k.m.text ?? "").slice(0, 200));
      read.replaceChildren(p);
    }
    // Marks are smaller than a fingertip, so take the nearest one: first in the
    // lane that was touched, then in any lane.
    function near(ev) {
      const r = chart.getBoundingClientRect(), px = ev.clientX - r.left, py = ev.clientY - r.top;
      let best = -1, score = 30;
      marks.forEach((k, i) => {
        const dy = Math.abs(k.y - py), d = Math.abs(k.x - px) + (dy < (k.m.role === "human" ? 19 : 11) ? 0 : dy);
        if (d < score) { score = d; best = i; }
      });
      return best;
    }
    chart.addEventListener("pointermove", (e) => { if (e.pointerType === "mouse") { const i = near(e); if (i !== picked) pick(i); } });
    chart.addEventListener("pointerleave", (e) => { if (e.pointerType === "mouse") pick(-1); });
    chart.addEventListener("click", (e) => { const i = near(e); if (i >= 0) { pick(i); go(marks[i].m.seq, chart, "Back to timeline"); } });
    chart.addEventListener("keydown", (e) => {
      const to = { ArrowRight: picked + 1, ArrowLeft: picked < 0 ? marks.length - 1 : picked - 1, Home: 0, End: marks.length - 1 }[e.key];
      if (to !== undefined) { e.preventDefault(); pick(Math.max(0, Math.min(marks.length - 1, to))); }
      else if (e.key === "Enter" && picked >= 0) { e.preventDefault(); go(marks[picked].m.seq, chart, "Back to timeline"); }
    });

    const key = el("ul", "key");
    const entry = (label, draw) => { const s = document.createElementNS(SVG, "svg"); s.setAttribute("viewBox", "0 0 18 18"); s.setAttribute("aria-hidden", "true"); draw(s); key.append(el("li", "", s, label)); };
    key.id = "key";
    const unsure = board.report.signatures === "not checked" ? " (signature not checked)" : "";
    if (msgs.some((m) => isHuman(m) && !m.hollow && m.kind !== "ack")) entry("Human" + unsure, (s) => svg(s, "circle", { cx: 9, cy: 9, r: 6, class: "m-human" }));
    if (msgs.some((m) => m.hollow)) entry("Human, by an agent's word only", (s) => svg(s, "circle", { cx: 9, cy: 9, r: 6, class: "m-human m-relayed" }));
    if (msgs.some((m) => isHuman(m) && m.kind === "ack" && !m.hollow)) entry("Human confirmed reading" + unsure, (s) => { svg(s, "rect", { x: 2, y: 2, width: 14, height: 14, class: "m-human" }); svg(s, "path", { d: "M5 9l3 3.5l5 -7", class: "tick" }); });
    entry("Agent", (s) => svg(s, "rect", { x: 7.5, y: 3, width: 3, height: 12, class: "m-agent" }));
    for (const k of ["alarm", "warn", "info"]) if (msgs.some((m) => m.sev === k)) entry(SEV[k][0], (s) => svg(s, "path", { d: "M9 2l5.5 7l-5.5 7l-5.5 -7z", class: "m-" + k }));
    if (waiting.length) entry("Not read by a human", (s) => svg(s, "path", { d: "M-2 8L8 -2M-2 16L16 -2M2 20L20 2M10 20L20 10", class: "hatch" }));

    if (msgs.some(ahead)) sec.append(el("p", "caution", "Some messages are dated in the future. That stretches this timeline and can make a silence look longer or shorter than it was."));
    sec.append(el("div", "sheet", chart, read), key);
    return sec;
  }

  // ---- findings ----

  function link(seq, from, backLabel, text) {
    const a = el("a", "", text || "#" + seq);
    a.href = "#m" + seq;
    a.setAttribute("aria-label", "Go to message " + seq);
    a.addEventListener("click", (e) => { e.preventDefault(); go(seq, from || a, backLabel); });
    return a;
  }

  function findingList(findings) {
    const sec = el("section", "", el("h2", "", "What the audit found"));
    if (!findings.length) {
      sec.append(el("p", "empty", board.audited ? "Nothing. The audit checks known patterns only, so this is not proof that all is well." : "No audit has been run on this board."));
      return sec;
    }
    const ul = el("ul", "findings");
    findings.forEach((f, n) => {
      const sev = sevOf(f.severity), li = el("li", "", el("p", "sev sev-" + sev, SEV[sev][0]), put(el("h3"), f.title), put(el("p", "detail"), f.detail));
      li.id = "f" + n;
      li.tabIndex = -1;
      const seqs = f.seqs || [];
      if (seqs.length) {
        const ev = el("div", "evidence", el("span", "", seqs.length === 1 ? "Message" : "Messages"));
        const add = (list) => list.forEach((s) => ev.append(bySeq.has(s) ? link(s, null, "Back to finding") : el("span", "", "#" + s + " (missing)")));
        add(seqs.slice(0, 8));
        if (seqs.length > 9) {
          const b = el("button", "linkish", `Show all ${num(seqs.length)}`);
          b.type = "button";
          b.addEventListener("click", () => { b.remove(); add(seqs.slice(8)); ev.children[9].focus(); });
          ev.append(b);
        } else add(seqs.slice(8));
        li.append(ev);
      }
      ul.append(li);
    });
    sec.append(ul);
    return sec;
  }

  // ---- log ----

  function log(findings) {
    const sec = el("section", "", el("h2", "", "Every message"));
    const sel = el("select");
    sel.append(new Option("Everyone", ""));
    for (const l of lanes()) sel.append(new Option(plain(l.name).slice(0, 60) + (l.human ? " (human)" : ""), l.msgs[0].key));
    const box = el("input");
    box.type = "checkbox";
    const shown = el("p", "shown");
    shown.setAttribute("aria-live", "polite");
    const list = el("div", msgs.length > 300 ? "log log-long" : "log"); // long logs skip laying out what is off screen

    let boundary = null;
    for (const m of msgs) {
      if (!boundary && isUnread(m)) {
        boundary = el("p", "boundary", el("span", "", also.size ? "Below this line, a human has read only the messages marked as read"
          : board.read_to ? "No human has confirmed reading anything below this line" : "No human has confirmed reading any of these messages"));
        list.append(boundary);
      }
      const art = message(m, findings);
      if (!items.has(m.seq)) { items.set(m.seq, art); art.id = "m" + m.seq; }
      m.node = art;
      list.append(art);
    }

    const apply = () => {
      author = sel.value;
      flaggedOnly = box.checked;
      let n = 0;
      for (const m of msgs) {
        const ok = (!author || m.key === author) && (!flaggedOnly || m.sev);
        m.node.hidden = !ok;
        if (ok) n++;
      }
      if (boundary) boundary.hidden = !!author || flaggedOnly;
      const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
      shown.textContent = (n === msgs.length ? `${plural(n, "message")}, oldest first.` : n ? `Showing ${num(n)} of ${plural(msgs.length, "message")}.` : "No messages match. Choose Everyone or clear Flagged only.") + ` Times are in ${zone}.`;
    };
    sel.addEventListener("change", apply);
    box.addEventListener("change", apply);
    sec.clear = () => { sel.value = ""; box.checked = false; apply(); };
    sec.id = "log";
    sec.append(el("div", "filters", el("label", "", "From", sel), el("label", "", box, "Flagged only"), shown), list);
    apply();
    return sec;
  }

  const LONG = 900;
  function message(m, findings) {
    const human = isHuman(m);
    const art = el("article", "msg" + (human ? " msg-human" : "") + (m.hollow ? " msg-relayed" : ""));
    art.tabIndex = -1;
    art.setAttribute("aria-label", `Message ${m.seq} from ${plain(m.author)}`);
    const head = el("header", "", put(el("span", "who"), m.author), put(el("span", "meta"), (human ? "human " : "") + m.kind), el("span", "meta", "#" + m.seq), el("time", "meta", when(m.t)));
    if (also.has(m.seq)) head.append(el("span", "meta was-read", "read"));
    if (ahead(m)) head.append(el("span", "meta sev-warn", "dated in the future"));
    if (m.relayed_by) head.append(put(el("span", "relay"), "relayed by " + m.relayed_by + ", not signed by " + (human ? "the human" : "the author")));
    else if (human) head.append(el("span", "relay", m.hollow ? "not proven to be from the human" : m.sig ? "signature attached, not checked by this page" : "not signed, so an agent could have posted it"));
    art.append(head);

    if (m.reply_to) {
      const to = bySeq.get(m.reply_to);
      if (to) {
        const a = link(m.reply_to, null, "Back to message " + m.seq, " ");
        a.className = "reply";
        a.replaceChildren(put(el("span"), `${human && m.kind === "ack" ? "Read up to" : "Reply to"} #${to.seq}, ${plain(to.author)}: ${plain(to.text).slice(0, 90)}`));
        art.append(a);
      } else art.append(el("p", "reply", `Reply to #${m.reply_to}, which is not on this board`));
    }

    const text = String(m.text ?? ""), body = el("p", "body");
    body.dir = "auto";
    art.append(body);
    if (text.length > LONG + 200) {
      put(body, text.slice(0, LONG).replace(/[\ud800-\udbff]$/, "") + "\u2026");
      const b = el("button", "linkish more", `Show all ${num(text.split(/\s+/).length)} words`);
      b.type = "button";
      b.addEventListener("click", () => { put(body, (body.textContent = "") || text); b.remove(); art.focus({ preventScroll: true }); });
      art.append(b);
    } else put(body, text);

    for (const n of flags.get(m.seq) || []) {
      const sev = sevOf(findings[n].severity);
      const a = el("a", "flag sev-" + sev, put(el("span"), SEV[sev][0] + ": " + findings[n].title));
      a.href = "#f" + n;
      a.addEventListener("click", (e) => { e.preventDefault(); land($("f" + n), a, "Back to message " + m.seq); });
      art.append(a);
    }
    const foot = el("div", "refs");
    (m.refs || []).forEach((r, i) => foot.append(i ? ", " : "Refers to ", put(el("code"), r)));
    if (m.refs && m.refs.length) foot.append(". ");
    const h = el("span", "", "Hash ", put(el("code", "hash"), String(m.hash || "none").slice(0, 8)));
    h.title = plain(m.hash);
    foot.append(h);
    art.append(foot);
    return art;
  }

  // ---- moving around ----

  let origin = null;
  function land(node, from, backLabel) {
    if (from) {
      origin = from;
      $("back").textContent = backLabel || "Back";
      $("back").hidden = false;
    }
    node.scrollIntoView({ block: "start", behavior: "auto" });
    node.focus({ preventScroll: true });
    // Messages off screen have estimated heights; settle once they are laid out.
    requestAnimationFrame(() => node.scrollIntoView({ block: "start", behavior: "auto" }));
  }
  function go(seq, from, backLabel) {
    const node = items.get(seq);
    if (!node) return;
    if (node.hidden) $("log").clear();
    land(node, from, backLabel);
  }
  $("back").addEventListener("click", () => {
    $("back").hidden = true;
    if (!origin || !origin.isConnected) return;
    if (origin.closest("[hidden]")) $("log").clear();
    origin.scrollIntoView({ block: "center", behavior: "auto" });
    origin.focus({ preventScroll: true });
  });

  boards.forEach((b, i) => {
    const n = (b.messages || []).length;
    const btn = put(el("button"), b.name);
    btn.type = "button";
    btn.append(el("small", "", b.synthetic ? "Invented example" : plural(n, "message")));
    btn.addEventListener("click", () => { scrollTo(0, 0); show(i); });
    $("boards").append(btn);
  });
  if (boards.length) show(0);
  else main.replaceChildren(el("div", "summary", el("h1", "verdict", "There are no boards to show.")));

  let width = main.clientWidth;
  new ResizeObserver(() => { if (main.clientWidth !== width) { width = main.clientWidth; redraw(); } }).observe(main);
})();
