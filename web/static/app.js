"use strict";

const $ = (s) => document.querySelector(s);
const state = { company: null, kind: "", lastId: 0, companies: [] };
const LABEL = { new_tech: "new tech", role: "key hire", growth: "growth" };

function key() { return localStorage.getItem("stackwatch_key") || ""; }

async function api(path, opts = {}) {
  const headers = Object.assign({ "Content-Type": "application/json" }, opts.headers || {});
  if (key()) headers.Authorization = "Bearer " + key();
  const res = await fetch(path, Object.assign({}, opts, { headers }));
  if (res.status === 401) {
    $("#settings").showModal();
    throw new Error("This server needs an API key. Add it under Alerts → API key.");
  }
  if (res.status === 204) return null;
  const body = res.headers.get("Content-Type")?.includes("json") ? await res.json() : await res.text();
  if (!res.ok) throw new Error(body?.error || res.statusText);
  return body;
}

// Build DOM with text only, never innerHTML, since everything here came off the web.
function el(tag, attrs = {}, ...kids) {
  const n = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (k === "class") n.className = v;
    else if (k.startsWith("on")) n.addEventListener(k.slice(2), v);
    else n.setAttribute(k, v);
  }
  for (const k of kids) if (k != null) n.append(k);
  return n;
}

function ago(iso) {
  if (!iso) return "never";
  const s = (Date.now() - new Date(iso)) / 1000;
  if (s < 90) return "just now";
  if (s < 5400) return Math.round(s / 60) + " min ago";
  if (s < 129600) return Math.round(s / 3600) + " h ago";
  return Math.round(s / 86400) + " d ago";
}

async function loadStats() {
  const s = await api("/api/stats");
  $("#st-companies").textContent = s.companies;
  $("#st-jobs").textContent = s.open_jobs.toLocaleString();
  $("#st-7d").textContent = s.signals_7d;
  $("#st-30d").textContent = s.signals_30d;
}

async function loadCompanies() {
  state.companies = await api("/api/companies");
  const ul = $("#companies");
  ul.replaceChildren();
  if (!state.companies.length) {
    ul.append(el("li", { class: "empty" }, "No companies yet. Add one above, try stripe, ramp or palantir."));
    return;
  }
  for (const c of state.companies) {
    const meta = el("div", { class: "c-meta" },
      `${c.ats} · ${c.open_jobs} open roles · ${c.techs} tools · polled ${ago(c.last_polled_at)}`);
    if (c.last_error) meta.append(el("div", { class: "err" }, "last poll failed: " + c.last_error));
    const li = el("li", { class: state.company === c.id ? "is-active" : "", tabindex: "0", onclick: () => select(c.id),
      onkeydown: (e) => { if (e.key === "Enter") select(c.id); } },
      el("div", { class: "c-main" }, el("div", { class: "c-name" }, c.name), meta),
      el("span", { class: "c-count", title: "signals in the last 30 days" }, String(c.signals_30d)),
      el("button", { class: "c-del", title: "Stop watching " + c.name, "aria-label": "Stop watching " + c.name,
        onclick: (e) => { e.stopPropagation(); remove(c); } }, "✕"));
    ul.append(li);
  }
}

async function select(id) {
  state.company = state.company === id ? null : id;
  await Promise.all([loadCompanies(), loadSignals(true), loadStack()]);
}

async function remove(c) {
  if (!confirm(`Stop watching ${c.name}? Its signals will be deleted.`)) return;
  await api(`/api/companies/${c.id}`, { method: "DELETE" });
  if (state.company === c.id) state.company = null;
  refresh();
}

async function loadStack() {
  const box = $("#stack");
  const c = state.companies.find((x) => x.id === state.company);
  $("#filter-label").textContent = c ? "· " + c.name : "";
  if (!c) { box.hidden = true; return; }
  const items = await api(`/api/companies/${c.id}/stack`);
  box.replaceChildren(el("span", { class: "muted" }, "Stack from job posts:"));
  for (const t of items.slice(0, 40)) box.append(el("span", { class: "chip", title: t.category }, t.label, el("i", {}, String(t.mentions))));
  if (!items.length) box.append(el("span", { class: "muted" }, " nothing found yet"));
  box.hidden = false;
}

async function loadSignals(reset) {
  if (reset) state.lastId = 0;
  const q = new URLSearchParams({ limit: "50" });
  if (state.company) q.set("company", state.company);
  if (state.kind) q.set("kind", state.kind);
  if (state.lastId) q.set("before", state.lastId);
  const list = await api("/api/signals?" + q);
  const ol = $("#signals");
  if (reset) ol.replaceChildren();
  if (reset && !list.length) {
    ol.append(el("li", { class: "empty" }, state.companies.length
      ? "No signals yet. New ones appear as companies post roles."
      : "Watch a few companies to start collecting signals."));
  }
  for (const g of list) {
    const body = el("div", {},
      el("div", { class: "s-title" }, `${g.company}: ${g.summary}`, el("span", {}, ago(g.created_at))),
      g.evidence && g.kind === "new_tech" ? el("div", { class: "s-evidence" }, g.evidence) : null,
      /^https?:\/\//i.test(g.job_url || "") ? el("a", { class: "s-job", href: g.job_url, target: "_blank", rel: "noopener noreferrer" }, g.job_title + " ↗") : null);
    ol.append(el("li", {}, el("span", { class: "tag tag--" + g.kind }, LABEL[g.kind] || g.kind), body));
  }
  if (list.length) state.lastId = list[list.length - 1].id;
  $("#more").hidden = list.length < 50;
}

async function loadHooks() {
  const hooks = await api("/api/webhooks");
  const ul = $("#hooks");
  ul.replaceChildren();
  for (const h of hooks) {
    ul.append(el("li", {}, `${h.format} · ${h.url}`,
      el("button", { class: "btn btn--ghost", onclick: async () => { await api(`/api/webhooks/${h.id}`, { method: "DELETE" }); loadHooks(); } }, "Remove")));
  }
}

async function refresh() {
  try {
    await Promise.all([loadStats(), loadCompanies()]);
    await Promise.all([loadSignals(true), loadStack()]);
  } catch (e) { msg(e.message, true); }
}

function msg(text, err) {
  const m = $("#add-msg");
  m.textContent = text;
  m.className = "msg " + (err ? "err" : "ok");
}

$("#add").addEventListener("submit", async (e) => {
  e.preventDefault();
  const f = new FormData(e.target);
  const btn = e.target.querySelector("button");
  btn.disabled = true;
  msg("Checking the job board…");
  try {
    const c = await api("/api/companies", { method: "POST",
      body: JSON.stringify({ board: f.get("board").trim(), name: f.get("name").trim(), ats: f.get("ats") }) });
    msg(`Watching ${c.name} on ${c.ats}. Importing open roles…`);
    e.target.reset();
    await refresh();
    setTimeout(refresh, 4000);
    setTimeout(refresh, 12000);
  } catch (err) { msg(err.message, true); }
  finally { btn.disabled = false; }
});

$("#kind").addEventListener("change", (e) => { state.kind = e.target.value; loadSignals(true); });
$("#more").addEventListener("click", () => loadSignals(false));
$("#poll").addEventListener("click", async (e) => {
  e.target.disabled = true;
  try { await api("/api/poll", { method: "POST" }); msg("Polling every board…"); setTimeout(refresh, 5000); }
  catch (err) { msg(err.message, true); }
  finally { setTimeout(() => (e.target.disabled = false), 5000); }
});
$("#csv").addEventListener("click", async () => {
  const q = new URLSearchParams();
  if (state.company) q.set("company", state.company);
  if (state.kind) q.set("kind", state.kind);
  const headers = key() ? { Authorization: "Bearer " + key() } : {};
  const res = await fetch("/api/signals.csv?" + q, { headers });
  if (!res.ok) return msg("Export failed", true);
  const a = el("a", { href: URL.createObjectURL(await res.blob()), download: "stackwatch-signals.csv" });
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 10000);
});
$("#settings-open").addEventListener("click", () => { $("#settings").showModal(); loadHooks().catch(() => {}); });
$("#hook").addEventListener("submit", async (e) => {
  e.preventDefault();
  try { await api("/api/webhooks", { method: "POST", body: JSON.stringify({ url: new FormData(e.target).get("url").trim() }) }); e.target.reset(); loadHooks(); }
  catch (err) { alert(err.message); }
});
$("#keyform").addEventListener("submit", (e) => {
  e.preventDefault();
  localStorage.setItem("stackwatch_key", new FormData(e.target).get("key"));
  $("#settings").close();
  refresh();
});

refresh();
setInterval(() => { if (!document.hidden) refresh(); }, 60000);
