// Stackwatch company check: fetches a company's public job board from the
// ATS API (they allow cross-origin reads) and hands it to the Go checker in
// a worker. Nothing is stored or sent anywhere else.
"use strict";
{
  const API = {
    greenhouse: (b) => `https://boards-api.greenhouse.io/v1/boards/${b}/jobs?content=true`,
    lever: (b) => `https://api.lever.co/v0/postings/${b}?mode=json`,
    ashby: (b) => `https://api.ashbyhq.com/posting-api/job-board/${b}`,
    "lever-eu": (b) => `https://api.eu.lever.co/v0/postings/${b}?mode=json`,
  };
  // Providers tried when the board's host is not known. EU Lever boards are
  // reached only from a jobs.eu.lever.co link.
  const DETECT = ["greenhouse", "lever", "ashby"];
  // What each provider's response is parsed as.
  const FORMAT = { greenhouse: "greenhouse", lever: "lever", ashby: "ashby", "lever-eu": "lever" };
  const PAGE = {
    greenhouse: (b) => `https://job-boards.greenhouse.io/${b}`,
    lever: (b) => `https://jobs.lever.co/${b}`,
    ashby: (b) => `https://jobs.ashbyhq.com/${b}`,
    "lever-eu": (b) => `https://jobs.eu.lever.co/${b}`,
  };
  const NICE = { greenhouse: "Greenhouse", lever: "Lever", ashby: "Ashby", "lever-eu": "Lever (EU)" };
  const SLD = new Set(["co", "com", "ac", "org", "net", "gov", "edu", "ltd", "plc"]);
  const CATS = {
    crm: "CRM", "sales-tool": "Sales tools", marketing: "Marketing", support: "Support", data: "Data",
    bi: "BI", cloud: "Cloud", devops: "DevOps", database: "Databases", language: "Languages",
    frontend: "Frontend", ai: "AI", security: "Security", finance: "Finance", hr: "HR", product: "Product",
  };
  const DEFAULT = "ramp";
  const $ = (id) => document.getElementById(id);

  // ---------- worker ----------
  const worker = new Worker("worker.js");
  let seq = 0;
  const waiting = new Map();
  worker.onerror = (e) => {
    e.preventDefault();
    for (const [id, w] of waiting) { waiting.delete(id); w({ error: "the checker failed to start" }); }
  };
  worker.onmessage = ({ data }) => {
    if (data.techs) $("tech-count").textContent = data.techs;
    const w = waiting.get(data.id);
    if (w) { waiting.delete(data.id); w(data); }
  };
  const ask = (msg) => new Promise((resolve) => { const id = ++seq; waiting.set(id, resolve); worker.postMessage({ id, ...msg }); });
  ask({ warm: true });

  // ---------- input ----------
  // parse turns what people type into {ats, board}; ats is null when it must
  // be detected. Accepts a slug, a company domain or a careers page URL.
  function parse(raw) {
    let s = (raw || "").trim();
    if (!s) return null;
    let m = s.match(/(?:job-)?boards(?:\.eu)?\.greenhouse\.io\/(?:embed\/job_board\?for=)?([\w.-]+)/i)
      || s.match(/boards-api\.greenhouse\.io\/v1\/boards\/([\w.-]+)/i);
    if (m) return { ats: "greenhouse", board: m[1] };
    if ((m = s.match(/jobs\.eu\.lever\.co\/([\w.-]+)/i))) return { ats: "lever-eu", board: m[1] };
    if ((m = s.match(/jobs\.lever\.co\/([\w.-]+)/i))) return { ats: "lever", board: m[1] };
    if ((m = s.match(/jobs\.ashbyhq\.com\/([^/?#]+)/i))) return { ats: "ashby", board: decode(m[1]) };
    if ((m = s.match(/^(greenhouse|lever|ashby|lever-eu):(.+)$/i))) return { ats: m[1].toLowerCase(), board: m[2] };
    s = s.replace(/^[a-z]+:\/\//i, "").replace(/^www\./i, "").split(/[/?#]/)[0];
    if (s.includes(".")) {
      const parts = s.split(".").slice(0, -1); // drop the top-level domain
      if (parts.length > 1 && SLD.has(parts.at(-1))) parts.pop(); // monzo.co.uk
      s = parts.pop() || s;
    }
    s = s.toLowerCase().replace(/[^a-z0-9._-]/g, "");
    return s ? { ats: null, board: s } : null;
  }
  function decode(x) { try { return decodeURIComponent(x); } catch { return x; } }
  const pretty = (b) => b.replace(/[-_.]+/g, " ").replace(/\b\w/g, (c) => c.toUpperCase());

  // ---------- fetching, with bytes received shown ----------
  // Every status write checks it still belongs to the latest run.
  let running = 0;
  const say = (mine, text) => {
    if (mine !== running) return;
    $("status").className = "status";
    $("status").textContent = text;
  };
  async function fetchBoard(ats, board, progress) {
    const res = await fetch(API[ats](encodeURIComponent(board)), { headers: { Accept: "application/json" } });
    if (res.status === 404) return null;
    if (!res.ok) throw new Error(`${NICE[ats]} answered ${res.status}`);
    const reader = res.body.getReader();
    const dec = new TextDecoder();
    let text = "";
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      text += dec.decode(value, { stream: true });
      progress(value.length);
    }
    return text + dec.decode();
  }

  // check reads the named board, or all three providers, keeping the board
  // with the most open roles (companies that switch ATS leave stale ones).
  async function check(input, mine) {
    const want = input.ats ? [input.ats] : DETECT;
    const who = input.ats ? `${pretty(input.board)} on ${NICE[input.ats]}` : `${pretty(input.board)} on Greenhouse, Lever and Ashby`;
    let received = 0;
    const progress = (n) => { received += n; say(mine, `Reading ${who}… ${(received / 1048576).toFixed(1)} MB received`); };
    progress(0);
    const bodies = await Promise.allSettled(want.map((a) => fetchBoard(a, input.board, progress)));
    let best = null, lastErr = null;
    for (let i = 0; i < want.length; i++) {
      const r = bodies[i];
      if (r.status === "rejected") { lastErr = r.reason; continue; }
      if (r.value === null) continue;
      say(mine, `Reading ${who}… finding signals`);
      const out = await ask({ ats: FORMAT[want[i]], board: input.board, company: pretty(input.board), body: r.value });
      if (out.error) { lastErr = new Error(out.error); continue; }
      out.report.ats = want[i];
      if (!best || out.report.open_jobs > best.open_jobs) best = out.report;
    }
    if (best) return best;
    if (lastErr) throw new Error("Could not read the job board: " + lastErr.message);
    throw new Error(`No Greenhouse, Lever or Ashby board is called "${input.board}". Paste the company's careers page link instead.`);
  }

  // ---------- rendering: text only, everything here came off the web ----------
  function el(tag, cls, text) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
  }
  function link(href, text) {
    const a = el("a", null, text);
    if (/^https?:\/\//.test(href || "")) { a.href = href; a.target = "_blank"; a.rel = "noopener"; }
    return a;
  }
  const list = (xs) => xs.length < 2 ? xs.join("") : xs.slice(0, -1).join(", ") + " and " + xs.at(-1);
  const plural = (n, w) => `${n.toLocaleString()} ${w}${n === 1 ? "" : "s"}`;
  function ago(iso) {
    const d = Math.floor((Date.now() - Date.parse(iso)) / 864e5);
    return d <= 0 ? "today" : d === 1 ? "yesterday" : `${d} days ago`;
  }

  function finding(r, growing, hires) {
    const c = r.company;
    if (growing.length === 1) return `${c} is growing its ${growing[0].name} team.`;
    if (growing.length) return `${c} is growing ${growing.length} teams at once, led by ${growing[0].name}.`;
    if (hires.length) return `${c} is hiring for ${list(hires.slice(0, 2).map((h) => h.label.replace(/ \/ .*/, "")))}.`;
    if (r.recent_jobs) return `${c} posted ${plural(r.recent_jobs, "role")} in the last two weeks.`;
    return `${c} has ${plural(r.open_jobs, "open role")} and nothing new this fortnight.`;
  }

  function render(r, example) {
    const growing = r.departments.filter((d) => d.growing).sort((a, b) => b.recent - a.recent);
    const groups = new Map();
    for (const h of r.hiring) {
      if (!groups.has(h.key)) groups.set(h.key, { label: h.label, roles: [] });
      groups.get(h.key).roles.push(h);
    }
    const hires = [...groups.values()].sort((a, b) => b.roles.length - a.roles.length);

    $("r-kicker").textContent = example
      ? `Live example · ${NICE[r.ats]} board`
      : `Live · ${NICE[r.ats]} board`;
    $("r-finding").textContent = finding(r, growing, hires);
    const top = r.stack.slice(0, 3).map((t) => t.label);
    $("r-sub").textContent = (top.length ? `Its job posts mention ${list(top)} most. ` : "") +
      `${r.recent_jobs.toLocaleString()} of its ${plural(r.open_jobs, "open role")} ${r.recent_jobs === 1 ? "was" : "were"} posted in the last 14 days.`;
    $("r-open").textContent = r.open_jobs.toLocaleString();
    $("r-recent").textContent = r.recent_jobs.toLocaleString();
    $("r-techs").textContent = r.stack.length;
    $("r-growing").textContent = growing.length;
    $("r-growing").parentElement.classList.toggle("tile--hot", growing.length > 0);

    const sig = $("r-signals");
    sig.replaceChildren();
    for (const d of growing) {
      const li = el("li", "sig-growth");
      const meter = el("div", "meter");
      const fill = el("span");
      fill.style.width = (d.recent / d.open * 100).toFixed(0) + "%";
      meter.append(fill);
      li.append(el("span", "kind", "Growing team"), el("span", "what", `${d.name} is growing`),
        el("span", "detail", `${d.recent} of its ${d.open} open roles were posted in the last 14 days`), meter);
      sig.append(li);
    }
    for (const g of hires) {
      const li = el("li", "sig-hire");
      const detail = el("span", "detail");
      g.roles.slice(0, 3).forEach((h, i) => {
        if (i) detail.append("; ");
        detail.append(link(h.url, h.title), ` (${ago(h.posted_at)})`);
      });
      if (g.roles.length > 3) detail.append(`; and ${g.roles.length - 3} more`);
      li.append(el("span", "kind", "Hiring"), el("span", "what", g.roles.length > 1 ? `${g.label}: ${g.roles.length} roles` : g.label), detail);
      sig.append(li);
    }
    if (!sig.children.length) {
      sig.append(el("li", "empty", r.recent_jobs
        ? "No sales, data, security or leadership roles and no team spikes in the last 14 days."
        : "Nothing was posted in the last 14 days, or this board does not date its roles."));
    }

    const stack = $("r-stack");
    stack.replaceChildren();
    const order = Object.keys(CATS);
    const byCat = new Map();
    for (const t of r.stack) {
      if (!byCat.has(t.category)) byCat.set(t.category, []);
      byCat.get(t.category).push(t);
    }
    for (const cat of [...byCat.keys()].sort((a, b) => order.indexOf(a) - order.indexOf(b))) {
      const row = el("div", "cat");
      const tools = el("div", "tools");
      for (const t of byCat.get(cat)) {
        const d = el("details", "tool");
        const s = el("summary");
        s.append(el("b", null, t.label), el("i", null, String(t.jobs)));
        const q = el("blockquote");
        quote(q, t.evidence, t.term || t.label);
        const from = el("p", "from");
        from.append("From ", link(t.job_url, t.job_title), t.jobs > 1 ? `, one of ${t.jobs} roles that mention it` : "");
        d.append(s, q, from);
        tools.append(d);
      }
      row.append(el("span", null, CATS[cat] || cat), tools);
      stack.append(row);
    }
    if (!r.stack.length) stack.append(el("p", "hint", "None of the tools Stackwatch knows appear in these job posts."));

    const depts = $("r-depts");
    depts.replaceChildren();
    const max = Math.max(1, ...r.departments.map((d) => d.open));
    const TEAMS = 8;
    for (const d of r.departments.slice(0, TEAMS)) {
      const li = el("li", d.growing ? "grow" : "");
      const row = el("div", "row");
      row.append(el("span", null, d.name), el("span", null, d.recent ? `${d.open} · ${d.recent} new` : String(d.open)));
      const bar = el("div", "bar");
      const nw = el("i"), old = el("b");
      nw.style.width = (d.recent / max * 100) + "%";
      old.style.width = ((d.open - d.recent) / max * 100) + "%";
      bar.append(nw, old);
      li.append(row, bar);
      depts.append(li);
    }
    if (r.departments.length > TEAMS) depts.append(el("li", "hint", `and ${plural(r.departments.length - TEAMS, "more team")}`));
    if (!r.departments.length) depts.append(el("li", "hint", "This board does not group roles by team."));
    const src = $("r-source");
    src.replaceChildren("Source: ", link(PAGE[r.ats](encodeURIComponent(r.board)), `${NICE[r.ats]} job board "${r.board}"`),
      `, read ${new Date(r.generated_at).toLocaleString()}.`);
  }

  // quote puts the evidence in q with the matched words marked.
  function quote(q, text, term) {
    const i = term ? text.toLowerCase().indexOf(term.toLowerCase()) : -1;
    if (i < 0) { q.textContent = text; return; }
    q.append(text.slice(0, i), el("mark", null, text.slice(i, i + term.length)), text.slice(i + term.length));
  }

  // ---------- wiring ----------
  let lastKey = null;
  async function run(q, { push = false, example = false } = {}) {
    const input = parse(q);
    if (!input) return;
    lastKey = input.ats ? `${input.ats}:${input.board}` : input.board;
    const mine = ++running;
    $("go").disabled = true;
    $("r-kicker").textContent = `Reading ${pretty(input.board)}'s job board…`;
    $("result").setAttribute("aria-busy", "true");
    try {
      const r = await check(input, mine);
      if (mine !== running) return;
      render(r, example);
      $("status").textContent = "";
      if (!example) {
        const url = new URL(location.href);
        url.search = "?c=" + encodeURIComponent(lastKey);
        url.hash = "";
        history[push ? "pushState" : "replaceState"](null, "", url);
        document.title = `${r.company} on Stackwatch`;
        $("result").scrollIntoView({ behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
      }
    } catch (e) {
      if (mine !== running) return;
      $("status").className = "status err";
      $("status").textContent = e.message;
    } finally {
      if (mine === running) { $("go").disabled = false; $("result").setAttribute("aria-busy", "false"); }
    }
  }

  // fromURL runs the check named in ?c=, or the example. A pop that only
  // changes the #fragment (the nav links) does not run it again.
  function fromURL() {
    const c = new URLSearchParams(location.search).get("c");
    if ((c || DEFAULT) === lastKey) return;
    if (c) { $("q").value = c.replace(/^(greenhouse|lever|ashby|lever-eu):/, ""); run(c); }
    else run(DEFAULT, { example: true });
  }

  $("check").addEventListener("submit", (e) => { e.preventDefault(); run($("q").value, { push: true }); });
  for (const a of document.querySelectorAll("[data-q]")) {
    a.addEventListener("click", (e) => { e.preventDefault(); $("q").value = a.dataset.q; run(a.dataset.q, { push: true }); });
  }
  window.addEventListener("popstate", fromURL);
  fromURL();
}
