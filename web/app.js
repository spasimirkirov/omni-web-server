"use strict";
let S = null;            // last /api/state
let shown = "";          // the same as text, to skip drawing when nothing changed
let restart = null;      // continues the start-up after "Try again"
let offline = false;     // desktop window: the server is not running
let tab = "overview";
let busy = false;
const $ = (s, el = document) => el.querySelector(s);
const esc = v => String(v ?? "").replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const enc = encodeURIComponent;

// In the desktop window (desktop/src/main.rs) requests go through the program,
// which holds the key of the server. In a browser the key arrives after the #
// of the address that "ows open" opens and is kept for this tab only.
const native = window.__TAURI__ || null;
const invoke = native ? native.core.invoke : null;
let token = "";
if (!native) {
  const m = location.hash.match(/^#t=([0-9a-f]+)$/);
  try {
    if (m) { sessionStorage.setItem("omni-key", m[1]); history.replaceState(null, "", "/"); }
    token = sessionStorage.getItem("omni-key") || "";
  } catch (e) { token = m ? m[1] : ""; }
}

async function api(method, path, body) {
  if (native) {
    try { return await invoke("api", { method, path, body: body === undefined ? null : body }); }
    catch (e) { throw Object.assign(new Error(e.message || String(e)), { offline: !!e.offline }); }
  }
  const res = await fetch(path, {
    method, headers: { "X-Omni-Token": token, "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || res.statusText);
  return data;
}

function toast(msg, isErr) {
  const t = document.createElement("div");
  t.className = "toast" + (isErr ? " error" : "");
  t.textContent = msg;
  document.body.appendChild(t);
  setTimeout(() => t.remove(), isErr ? 7000 : 2500);
}

// act runs an API call, shows errors, then refreshes the state.
async function act(method, path, body, okMsg) {
  try {
    busy = true;
    document.body.style.cursor = "progress";
    const r = await api(method, path, body);
    if (okMsg) toast(okMsg);
    return r;
  } catch (e) {
    toast(e.message, true);
    throw e;
  } finally {
    busy = false;
    document.body.style.cursor = "";
    await refresh(true);
  }
}

function hostURL(host, plain) {
  if (S.settings.ssl && S.ssl.ca && !S.ssl.error && !plain) {
    const p = S.settings.https_port;
    return "https://" + host + (p === 443 ? "" : ":" + p) + "/";
  }
  const p = S.settings.http_port;
  return "http://" + host + (p === 80 ? "" : ":" + p) + "/";
}

// What "Update all" installs: everything except Omni Web Server itself.
const pendingUpdates = () => (S.updates || []).filter(u => u.component);
const updatingAll = () => (S.tasks || []).some(t => t.title === "Update all" && t.status === "running");
const updateAllButton = cls => {
  const n = pendingUpdates();
  return updatingAll() ? `<button class="btn ${cls}" disabled>Updating…</button>`
    : n.length > 1 ? `<button class="btn ${cls}" data-act="update-all" title="${esc(n.map(u => `${u.title} ${u.to}`).join(", "))}">Update all (${n.length})</button>` : "";
};

// ---------- rendering ----------
function renderGlobal() {
  const anyRunning = S.services.some(s => s.status.state === "running");
  $("#global-actions").innerHTML = `
    ${tab === "updates" ? "" : updateAllButton("")}
    <button class="btn primary" data-act="start-all">${anyRunning ? "Restart all" : "Start all"}</button>
    <button class="btn" data-act="stop-all">Stop all</button>`;
  renderFooter();
}

function renderFooter() {
  const u = !offline && S && S.update || {};
  const all = !offline && S ? S.services.filter(s => s.installed) : [];
  const on = all.filter(s => s.status.state === "running").length;
  const failed = all.some(s => s.status.state === "failed");
  const text = offline || !S ? "Omni Web Server is not running" : !all.length ? "No services installed" : on === all.length ? "All services are running" : on ? `${on} of ${all.length} services are running` : "All services are stopped";
  // The notice at the top has the update button until "Later" hides it.
  $("#footer").innerHTML = `<span class="dot ${failed ? "failed" : on ? "running" : ""}"></span><span>${text}</span><span class="spacer"></span>
    ${u.available && u.can_install && updateDismissed(u.version) ? `<button class="btn small primary" data-act="update-install">Update to ${esc(u.version)}</button>` : ""}
    <a href="https://ko-fi.com/skirov" target="_blank" rel="noopener" title="Opens ko-fi.com in your browser">Support on Ko-fi</a>
    <button class="link" data-report title="Opens a form on GitHub">Report a problem</button>`;
}

function updateDismissed(v) { try { return localStorage.getItem("omni-update-later") === v; } catch (e) { return false; } }

function renderNotices() {
  const u = S.update || {};
  const banner = u.available && !updateDismissed(u.version) ? `<div class="notice info">
      <span><strong>Omni Web Server ${esc(u.version)}</strong> is available (you have ${esc(S.version)}).</span><span class="spacer"></span>
      <a class="btn small ${u.can_install ? "" : "primary"}" href="${esc(u.url)}" target="_blank" rel="noopener">What's new${u.can_install ? "" : " &amp; download"}</a>
      ${u.can_install ? `<button class="btn small primary" data-act="update-install">Update now</button>` : ""}
      <button class="btn small" data-act="update-later">Later</button></div>` : "";
  $("#notices").innerHTML = banner + (S.warnings || []).map(w => `<div class="notice warn">${esc(w)}</div>`).join("");
  const tasks = S.tasks || [];
  const running = tasks.filter(t => t.status === "running").length;
  const count = $("#nav-activity-count");
  count.textContent = running;
  count.hidden = !running;
  const news = (S.updates || []).length, newsEl = $("#nav-updates-count");
  newsEl.textContent = news;
  newsEl.hidden = !news;
  $("#tasks").innerHTML = tasks.length ? `<h2>Activity</h2><div class="panel" style="margin-bottom:12px">${tasks.map(t => `
    <div class="task">
      <div class="row"><strong>${esc(t.title)}</strong>${t.steps ? `<button class="btn small" data-task-open="${t.id}" data-site="${esc((t.title.match(/^Create (.+) \(/) || [])[1] || "")}">Details</button>` : ""}<span class="muted small">${esc(t.status === "running" ? t.message : t.status === "done" ? (t.message || "Done") : "Failed")}</span></div>
      ${t.status === "running" ? `<div class="progress ${t.progress < 0 ? "indet" : ""}"><div style="width:${Math.max(0, t.progress) * 100}%"></div></div>` : ""}
      ${t.error ? `<div class="err">${esc(t.error)}</div><button class="btn small" data-report="${t.id}">Report a problem</button>` : ""}
    </div>`).join("")}</div>` : `<h2>Activity</h2><div class="empty">Nothing yet. Installs, updates, domain changes and new projects show their progress here.</div>`;
}

// One line of the services list: name and state, version, details, buttons.
function svcLine({ dot, name, state, version, update, info, title, buttons, notes }) {
  return `<div class="svc-line">
    <div class="who"><span class="dot ${esc(dot)}"></span><strong>${esc(name)}</strong><span class="state">${esc(state)}</span></div>
    <div class="ver">${esc(version)}${update || ""}</div>
    <div class="info" title="${esc(title || "")}">${esc(info)}</div>
    <div class="actions">${buttons}</div>
    ${notes || ""}
  </div>`;
}

function svcRow(s) {
  const st = s.status.state;
  const running = st === "running" || st === "starting" || st === "restarting";
  const notes = `${s.restart_needed ? `<div class="notice warn">Settings changed. Restart ${esc(s.title)} to apply them.</div>` : ""}${s.status.error ? `<div class="err">${esc(s.status.error)}</div>` : ""}`;
  if (!s.installed) {
    const install = {
      mysql: `<button class="btn small primary" data-install="mysql">Install MySQL 8.4</button><button class="btn small" data-install="mariadb">Install MariaDB 11.4</button>`,
      apache: `<button class="btn small primary" data-install="apache">Install Apache</button>`,
      mailpit: `<button class="btn small primary" data-install="mailpit">Install Mailpit</button>`,
      redis: `<button class="btn small primary" data-install="redis">Install Redis</button>`,
      postgres: `<button class="btn small primary" data-install="postgres">Install PostgreSQL 18</button>`,
    }[s.name];
    const blurb = { mailpit: "Catches every email your apps send, with a web inbox.", redis: "Cache, queues and sessions for Laravel.", postgres: "A second database server, next to MySQL." }[s.name] || "";
    const win = S.platform === "windows";
    return svcLine({
      dot: "", name: s.title, state: "not installed", version: "", notes,
      info: win ? blurb : "Install it with your package manager; Omni Web Server detects it on first run.",
      buttons: `${win ? install : ""}<button class="btn small" data-install-url="${s.name}">From URL…</button>`,
    });
  }
  const noRedis = s.name === "redis" && S.platform === "windows" ? (S.php || []).filter(p => !p.extensions.some(e => e.name === "redis" && !e.missing && (e.enabled || e.builtin))) : [];
  return svcLine({
    dot: st, name: s.title, state: st, version: s.version || "", notes,
    info: s.info || "port " + s.port,
    title: s.status.pid ? "PID " + s.status.pid : "",
    // Restart, Stop and Log come last, so they line up in every row.
    update: s.update ? `<button class="btn small primary" data-svc-update="${s.name}" data-to="${esc(s.update)}">Update to ${esc(s.update)}</button>` : "",
    buttons: `${noRedis.map(p => `<button class="btn small" data-install="phpext" data-version="${esc(p.minor)}:redis" title="Redis server is installed, but PHP ${esc(p.minor)} has no redis extension (Class &quot;Redis&quot; not found)">Add to PHP ${esc(p.minor)}</button>`).join("")}
      ${s.url && st === "running" ? `<a class="btn small" href="${esc(s.url)}" target="_blank" rel="noopener">Open inbox</a>` : ""}
      ${running ? `<button class="btn small" data-svc="${s.name}" data-a="restart">Restart</button><button class="btn small" data-svc="${s.name}" data-a="stop">Stop</button>`
                : `<button class="btn small primary" data-svc="${s.name}" data-a="start">Start</button>`}
      <button class="btn small" data-log="${{ mysql: "mysql_error", apache: "apache_error" }[s.name] || s.name}">Log</button>`,
  });
}

function phpRows() {
  const vs = S.php || [];
  const buttons = `<button class="btn small" data-goto="php">Manage PHP</button>`;
  if (!vs.length) return svcLine({ dot: "", name: "PHP", state: "not installed", version: "", info: "", buttons });
  return vs.map(p => svcLine({
    dot: p.running ? "running" : "", name: "PHP " + p.minor, state: p.running ? "running" : p.in_use ? "stopped" : "not in use", version: p.version, buttons,
    update: p.update ? `<button class="btn small primary" data-install="php" data-version="${esc(p.minor)}">Update to ${esc(p.update)}</button>` : "",
    info: [p.default ? "default" : "", p.in_use ? `port ${p.port} · ${p.running}/${p.workers} workers` : ""].filter(Boolean).join(" · "),
    title: p.in_use ? `${p.busy} busy, ${p.queued} waiting` : "",
  })).join("");
}

// Apache and PHP serve the pages together, so they stand together.
function servicesList() {
  const [first, ...rest] = S.services;
  return `<div class="services">${svcRow(first)}${phpRows()}${rest.map(svcRow).join("")}</div>`;
}

function phpOptions(selected) {
  const def = S.settings.default_php;
  return `<option value="" ${selected === "" ? "selected" : ""}>Default${def ? " (" + esc(def) + ")" : ""}</option>` +
    (S.php || []).map(p => `<option value="${esc(p.minor)}" ${selected === p.minor ? "selected" : ""}>PHP ${esc(p.minor)}</option>`).join("");
}

let siteFilter = "";
function filterSites() {
  const q = siteFilter.trim().toLowerCase();
  let shown = 0;
  const rows = document.querySelectorAll("#tab-overview tr[data-site]");
  for (const tr of rows) {
    const s = (S.sites || []).find(x => x.name === tr.dataset.site);
    tr.hidden = !!q && !(s && [s.name, s.host, s.framework, s.path].join(" ").toLowerCase().includes(q));
    if (!tr.hidden) shown++;
  }
  const none = $("#site-none");
  if (none) none.hidden = shown > 0 || !rows.length;
}

function renderOverview(force) {
  const el = $("#tab-overview");
  const typing = document.activeElement && document.activeElement.id === "site-search" ? document.activeElement.selectionStart : -1;
  if (!force && el.contains(document.activeElement) && (document.activeElement.tagName === "SELECT" || (npPanel && npPanel.contains(document.activeElement)))) return;
  const sites = S.sites || [];
  el.innerHTML = `
    ${servicesList()}
    ${urlFixNotice(sites)}
    <h2>Projects <span class="muted small" style="font-weight:400">${esc(S.settings.www_dir)}</span><span class="spacer"></span>
      ${sites.length ? `<input type="search" id="site-search" placeholder="Search projects (Ctrl+F)" aria-label="Search projects" value="${esc(siteFilter)}">` : ""}
      <button class="btn" data-act="rescan">Rescan</button>
      <button class="btn" data-act="add-site">Add vhost…</button>
      ${npOpen ? "" : `<button class="btn primary" data-act="new-project">New project</button>`}</h2>
    <div id="np-slot"></div>
    <div class="panel table-wrap">
      ${sites.length ? `<table class="sites${sites.some(hasNode) ? "" : " no-node"}">
        <thead><tr><th>Vhost</th><th>Project</th><th>URL</th><th>PHP</th><th class="node">Node.js</th><th class="buttons"></th></tr></thead>
        <tbody>${sites.map(siteRow).join("")}</tbody>
      </table><div class="empty" id="site-none" hidden>No project matches the search.</div>` : `<div class="empty">No projects yet. Create a folder in <code>${esc(S.settings.www_dir)}</code> and it appears here${S.settings.auto_vhost ? " with a vhost already enabled" : ""}.</div>`}
    </div>
    <p class="muted small">Every folder in www gets <code>&lt;folder&gt;.${esc(S.settings.tld)}</code>${S.settings.wildcard_dns ? ` and any subdomain of it (wildcard DNS)` : ""}. Laravel, Symfony and CodeIgniter projects are served from <code>public/</code> automatically. ${S.settings.auto_vhost ? "Auto vhost is on: new folders are enabled automatically." : "Auto vhost is off: new folders start disabled."}</p>`;
  if (npOpen && npPanel) $("#np-slot").appendChild(npPanel);
  filterSites();
  const box = $("#site-search");
  if (typing >= 0 && box) { box.focus(); box.setSelectionRange(typing, typing); }
}

// Projects whose .env (APP_URL and friends) points at another local address.
function urlFixNotice(sites) {
  const bad = sites.filter(s => s.url_mismatch && s.url_mismatch.length);
  if (!bad.length) return "";
  const keys = [...new Set(bad.flatMap(s => s.url_mismatch.map(u => u.key)))];
  const what = keys.length === 1 ? keys[0] : "the site URL";
  const inDB = bad.some(s => s.url_mismatch.some(u => u.file === "database"));
  const where = inDB ? "a site URL (WordPress: home in the database, others: .env)" : esc(what) + " in .env";
  return `<div class="notice warn urlfix">${warnIcon()}<span><b>${bad.length === 1 ? "1 project has" : bad.length + " projects have"}</b> ${where} pointing to another address: ${bad.map(s => esc(s.name)).join(", ")}.</span>
    <span class="spacer"></span><button class="btn small primary" data-act="fix-app-url">Fix ${esc(keys.length === 1 ? keys[0] : "APP_URL")}</button></div>`;
}

function urlWarnTitle(s) {
  const keys = s.url_mismatch.map(u => u.key).filter((k, i, a) => a.indexOf(k) === i).join(" / ");
  return `This site does not have a correct ${keys}:\n` +
    s.url_mismatch.map(u => `${u.file}: ${u.key}=${u.value}\n  should be ${u.want}`).join("\n") +
    `\n\nClick "Fix" above Projects to correct it.`;
}

function warnIcon() {
  return `<svg width="14" height="14" viewBox="0 0 16 16" style="flex:none;vertical-align:-2px" aria-hidden="true"><path fill="currentColor" d="M8.9 1.5a1 1 0 0 0-1.8 0L.6 13.5A1 1 0 0 0 1.5 15h13a1 1 0 0 0 .9-1.5L8.9 1.5zM7.25 6h1.5v4.5h-1.5V6zm0 5.75h1.5v1.5h-1.5v-1.5z"/></svg>`;
}

// Node.js of a project: the PC's, the one its .nvmrc names, or a chosen one.
let nodeMajors = ["26", "24", "22", "20", "18"];
const hasNode = s => s.has_node && !s.missing && S.platform === "windows";
function nodeSelect(s) {
  if (!hasNode(s)) return `<span class="muted none">–</span>`;
  const want = s.node_setting || s.node_file || "";
  const all = [...new Set([...nodeMajors, s.node_setting].filter(Boolean))].sort((a, b) => b - a);
  const title = want ? (s.node_version ? `Node.js ${s.node_version}, in the terminal of this project` : `Node.js ${want} is not installed`) : "The Node.js installed on this PC";
  return `<select class="small" data-site-node="${esc(s.name)}" aria-label="Node.js version for ${esc(s.name)}" title="${esc(title)}">
      <option value="" ${s.node_setting ? "" : "selected"}>${s.node_file ? `${esc(s.node_file)} (.nvmrc)` : "Default"}</option>
      ${all.map(m => `<option value="${esc(m)}" ${s.node_setting === m ? "selected" : ""}>Node ${esc(m)}</option>`).join("")}</select>
    ${want && !s.node_version ? `<button class="btn small primary" data-install="projectnode" data-version="${esc(want)}">Install Node ${esc(want)}</button>` : ""}`;
}

// The switches of a project, on a line of their own; errors of the queue and the
// scheduler stand below them.
function siteOptions(s) {
  const errors = [];
  const worker = (kind, label, title) => {
    const w = (S.workers && S.workers[s.name] || {})[kind];
    if (w && (w.state === "failed" || w.state === "restarting")) errors.push(`<div class="err">${label}: ${esc(w.error || w.state)}</div>`);
    return `<span><label title="${esc(title)}"><input type="checkbox" data-site-worker="${esc(s.name)}" data-kind="${kind}" ${s[kind] ? "checked" : ""}>${label}</label>${w ? `<button class="link" data-log="${esc(w.log)}">log</button>` : ""}</span>`;
  };
  const laravel = s.framework === "laravel" && !s.missing;
  const all = (laravel ? worker("queue", "Queue", "Runs php artisan queue:listen while the sites run; jobs use the newest code.")
      + worker("schedule", "Scheduler", "Runs php artisan schedule:work while the sites run.") : "")
    + (s.fast_rewrite_ok ? `<span><label title="Plus: Apache stops looking for .htaccess files on every request, which is faster. Minus: rules in this project's .htaccess are ignored (the framework's front controller still works)."><input type="checkbox" data-site-fast="${esc(s.name)}" ${s.fast_rewrite ? "checked" : ""}>Skip .htaccess</label></span>` : "");
  return all ? `<td class="options"><div class="site-opts">${all}</div>${errors.join("")}</td>` : "";
}

function siteRow(s) {
  const rel = s.docroot.startsWith(s.path) ? (s.docroot.slice(s.path.length).replace(/^[\\/]/, "") || ".") : s.docroot;
  const shared = S.shares && s.name in S.shares;
  return `<tr data-site="${esc(s.name)}">
    <td><label title="${s.enabled ? "Disable" : "Enable"} vhost"><input type="checkbox" aria-label="Vhost of ${esc(s.name)}" data-site-toggle="${esc(s.name)}" ${s.enabled ? "checked" : ""} ${s.missing ? "disabled" : ""}></label></td>
    <td><div class="site-name"><strong title="Document root: ${esc(s.docroot)}">${esc(s.name)}</strong>${s.framework ? `<span class="badge ${esc(s.framework)}">${esc(s.framework)}</span>` : ""}${s.external ? `<span class="badge" title="${esc(s.path)}">external</span>` : ""}</div>
      ${rel === "." ? "" : `<div class="site-sub mono" title="Document root: ${esc(s.docroot)}">${esc(rel)}${s.docroot_override ? " (custom)" : ""}</div>`}
      ${s.warning ? `<div class="err">${esc(s.warning)}</div>` : ""}</td>
    <td class="url">${s.enabled && !s.missing ? `<a href="${esc(hostURL(s.host))}" target="_blank" rel="noopener">${S.settings.ssl && S.ssl.ca && !S.ssl.error ? lockIcon() : ""}${esc(s.host)}</a>` : `<span class="muted">${esc(s.host)}</span>`}${s.url_mismatch && s.url_mismatch.length ? ` <span class="url-warn" tabindex="0" role="img" aria-label="${esc(urlWarnTitle(s))}" title="${esc(urlWarnTitle(s))}">${warnIcon()}</span>` : ""}
      ${shared ? (S.shares[s.name] ? `<div class="site-sub" title="${esc(S.shares[s.name])}">Public: <a href="${esc(S.shares[s.name])}" target="_blank" rel="noopener">${esc(S.shares[s.name].replace("https://", ""))}</a></div>` : `<div class="site-sub">Starting tunnel…</div>`) : ""}</td>
    <td class="run"><select class="small" data-site-php="${esc(s.name)}" aria-label="PHP version for ${esc(s.name)}">${phpOptions(s.php_setting)}</select></td>
    <td class="run node">${nodeSelect(s)}</td>
    <td class="buttons"><div>
      ${s.framework === "wordpress" && !s.missing ? `<button class="btn small" data-wp-open="${esc(s.name)}" title="Debug mode, site address, permalinks, admin password…">WordPress</button>` : ""}
      <button class="btn small" data-site-root="${esc(s.name)}" title="Change document root">Root</button>
      <button class="btn small" data-site-open="${esc(s.name)}" data-what="folder" title="Open folder">Folder</button>
      ${s.enabled && !s.missing ? (shared
        ? `<button class="btn small" data-share="${esc(s.name)}" data-on="0" title="Stop sharing">Stop share</button>`
        : `<button class="btn small" data-share="${esc(s.name)}" data-on="1" title="Public https URL through Cloudflare">Share</button>`) : ""}
      ${S.platform === "windows" ? `<button class="btn small" data-site-open="${esc(s.name)}" data-what="terminal" title="Terminal with PHP and the project's Node.js on PATH">Terminal</button>` : ""}
      ${s.external ? `<button class="btn small danger" data-site-remove="${esc(s.name)}">Remove</button>` : ""}
    </div></td>
    ${siteOptions(s)}
  </tr>`;
}

// inColumns groups each h2 with what follows it and puts the groups in two
// columns; the headings in right go to the second one.
function inColumns(el, right) {
  const cols = document.createElement("div"), a = document.createElement("div"), b = document.createElement("div");
  cols.className = "cols page";
  cols.append(a, b);
  let to = a;
  for (const n of [...el.children]) {
    if (n.tagName === "H2") to = right.includes(n.dataset.col || n.firstChild.textContent.trim()) ? b : a;
    to.appendChild(n);
  }
  el.appendChild(cols);
}

function lockIcon() {
  return `<svg width="11" height="11" viewBox="0 0 16 16" style="margin-right:4px;vertical-align:-1px" aria-label="HTTPS"><path fill="currentColor" d="M4 7V5a4 4 0 1 1 8 0v2h1a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1V8a1 1 0 0 1 1-1h1zm2 0h4V5a2 2 0 1 0-4 0v2z"/></svg>`;
}

let phpFilter = "";
function renderPHP(force) {
  const el = $("#tab-php");
  if (!force && el.contains(document.activeElement) && document.activeElement.tagName !== "BUTTON") return;
  const vs = S.php || [];
  el.innerHTML = `
    <h2>Installed versions<span class="spacer"></span>
      <button class="btn primary" data-act="php-install">Install version…</button>
      <button class="btn" data-act="php-add">Add existing folder…</button></h2>
    ${vs.length ? "" : `<div class="panel empty">No PHP installed yet.</div>`}
    ${vs.slice().reverse().map(phpVersionCard).join("")}
    ${vs.length ? `<p class="muted small"><code>php</code>, <code>php83</code>, … in any terminal use the same php.ini as the web server (see the Tools tab).</p>` : ""}`;
  const f = $("#ext-filter-" + CSS.escape(window._phpFilterFocus || ""), el);
  if (f) { f.focus(); f.setSelectionRange(f.value.length, f.value.length); }
}

// Builds known to exist on downloads.php.net per PHP minor, filled by "Check builds".
const peclAvail = {};

function peclSection(p) {
  const rows = (p.pecl || []).map(e => {
    const av = peclAvail[p.minor], noBuild = av && !av[e.name];
    const state = e.missing ? `<span class="badge">missing</span>` : e.enabled ? `<span class="badge">on</span>` : e.installed ? `<span class="badge">downloaded, off</span>` : "";
    const btn = e.enabled ? "" : noBuild ? `<span class="muted small">no build for PHP ${esc(p.minor)}</span>`
      : `<button class="btn small" data-install="phpext" data-version="${esc(p.minor)}:${esc(e.name)}">${e.missing ? "Download again" : e.installed ? "Enable" : "Download and enable"}</button>`
        + (e.installed || e.missing ? "" : `<button class="btn small" data-install="phpext" data-version="${esc(p.minor)}:${esc(e.name)}:download" title="Only save the DLL; switch it on yourself">Download only</button>`);
    return `<div class="row" style="gap:8px;align-items:center;margin-top:4px"><strong style="min-width:84px">${esc(e.name)}</strong>${state}<span class="muted small" style="flex:1">${esc(e.desc)}${av && av[e.name] ? " · build " + esc(av[e.name]) : ""}</span>${btn}</div>`;
  }).join("");
  return rows ? `<div class="section-title row">PECL extensions <button class="btn small" data-pecl-check="${esc(p.minor)}">Check builds</button></div>${rows}` : "";
}

function phpVersionCard(p) {
  const shown = p.extensions.filter(e => !phpFilter || e.name.includes(phpFilter));
  const toggles = shown.filter(e => !e.builtin), builtin = shown.filter(e => e.builtin);
  const ini = Object.entries(p.ini || {});
  return `<div class="panel php-card">
    <div class="php-head">
      <span class="v">PHP ${esc(p.minor)}</span><span class="muted">${esc(p.version)}</span>
      ${p.default ? `<span class="badge">default</span>` : `<button class="btn small" data-php-default="${esc(p.minor)}">Make default</button>`}
      ${p.update ? `<span class="badge" style="color:var(--accent)">update available: ${esc(p.update)}</span><button class="btn small primary" data-install="php" data-version="${esc(p.minor)}">Update to ${esc(p.update)}</button>` : ""}
      <span class="badge">${p.in_use ? `${p.running}/${p.workers} workers running` : "not in use"}</span>
      <span class="spacer" style="flex:1"></span>
      <label class="small muted" title="Recommended for this PC: ${S.settings.tuning.workers_recommended} (${S.settings.tuning.cpus} CPUs)">Workers <input type="number" min="1" max="32" value="${p.workers}" style="width:60px" data-php-workers="${esc(p.minor)}"></label>
      <button class="btn small" data-log="php${esc(p.minor.replace(".", ""))}_error">Error log</button>
      ${p.removable ? `<button class="btn small danger" data-php-remove="${esc(p.minor)}">Uninstall</button>` : ""}
    </div>
    <div class="pad">
      ${(p.warnings || []).map(w => `<div class="notice warn">${esc(w)}</div>`).join("")}
      <div class="muted small mono" style="word-break:break-all">${esc(p.path)}<br>php.ini: ${esc(p.ini_path)}</div>
      <div class="section-title row">Extensions <input type="text" placeholder="Filter…" value="${esc(phpFilter)}" id="ext-filter-${esc(p.minor)}" data-ext-filter="${esc(p.minor)}" style="width:160px;font-weight:400"></div>
      <div class="exts">${toggles.map(e => `
        ${e.missing ? `<span class="ext ext-missing" title="Switched on, but its DLL is not in this PHP build${(p.pecl || []).some(x => x.name === e.name) ? ". Download it again under PECL extensions below." : "."}"><span class="n">${esc(e.name)}</span><span class="badge">missing</span><button class="btn small" data-ext-off="${esc(e.name)}" data-minor="${esc(p.minor)}" title="Switch it off">Off</button></span>` : `<label class="ext"><input type="checkbox" data-ext="${esc(e.name)}" data-minor="${esc(p.minor)}" ${e.enabled ? "checked" : ""}><span class="n">${esc(e.name)}</span></label>`}`).join("") || `<span class="muted small">No matching extensions.</span>`}
      </div>
      ${builtin.length ? `<div class="hint" style="margin-top:8px">Built in: ${builtin.map(e => esc(e.name)).join(", ")}</div>` : ""}
      ${S.platform === "windows" ? peclSection(p) : ""}
      <div class="cols"><div>
      <div class="section-title">Workers and debugging</div>
      <div class="form-grid">
        <label>Workers</label><div><span class="small">${p.workers} (recommended for this PC: ${S.settings.tuning.workers_recommended})</span>
          <div class="hint">Each worker serves one request at a time. Plus: more pages load in parallel, and a page that calls its own site over HTTP does not wait for itself. Minus: every idle worker holds some memory. Change it in the header of this card (1 to 32). Existing installs keep their number.</div></div>
        <label>Requests per worker</label><div><input type="number" min="0" max="1000000" value="${p.max_requests}" style="width:110px" data-php-maxreq="${esc(p.minor)}">
          <div class="hint">A worker restarts after this many requests (0 = never). Plus: memory leaks in long-running workers are cleared. Minus: a restart costs a few ms every N requests. Default 1000.</div></div>
        ${p.xdebug_on ? `<label>Xdebug debug mode</label><div><select data-php-xdebug="${esc(p.minor)}">${["off", "debug", "develop", "debug,develop", "coverage"].map(m => `<option value="${m}" ${p.xdebug_mode === m ? "selected" : ""}>${m}</option>`).join("")}</select>
          <div class="hint">off (default): Xdebug is loaded but costs almost nothing; PHP runs at normal speed, also artisan and tests. debug: step debugging, starts with XDEBUG_TRIGGER (port 9003), slower. develop: nicer var_dump and stack traces, slower on every request. debug,develop: both. coverage: code coverage for PHPUnit, slower. Switch it on only while you need it. Save with the button below.</div></div>` : ""}
      </div>
      </div><div>
      <div class="section-title">php.ini settings</div>
      <div class="kv" data-ini="${esc(p.minor)}">
        ${ini.map(([k, v]) => iniRow(k, v)).join("")}
        ${iniRow("", "")}
      </div>
      <div class="row" style="margin-top:8px"><button class="btn small primary" data-ini-save="${esc(p.minor)}">Save settings</button>
        <span class="hint">Defaults: ${Object.entries(p.ini_defaults || {}).filter(([k]) => !(k in (p.ini || {}))).map(([k, v]) => `${esc(k)}=${esc(v)}`).join(", ")}</span></div>
      </div></div>
    </div>
  </div>`;
}

function iniRow(k, v) {
  return `<input type="text" placeholder="key (e.g. memory_limit)" value="${esc(k)}" class="ini-k"><input type="text" placeholder="value" value="${esc(v)}" class="ini-v"><button class="btn small" data-ini-del title="Remove">×</button>`;
}

let toolsCache = null, importCache = [];

// loadImports looks for Laragon/XAMPP installs; the Import tab is shown only
// when there is something to import.
async function loadImports(fresh) {
  try { importCache = S.platform === "windows" ? await api("GET", "/api/migrate" + (fresh ? "?fresh=1" : "")) : []; } catch (e) { importCache = []; }
  $("#nav-import").hidden = !importCache.length;
  if (!importCache.length && tab === "import") showTab("overview");
}

// The Import tab: one expandable section per Laragon/XAMPP install, with the
// projects and databases to pick right in the page.
const importOpen = {};
let importTask = null;

const sameName = (list, n) => (list || []).some(d => d.toLowerCase() === n.toLowerCase());

function importPicker(i, title, kind, items, done) {
  const rows = items.map(n => sameName(done, n)
    ? `<label class="pick-row done"><input type="checkbox" disabled><span>${esc(n)}</span><span class="badge">imported</span></label>`
    : `<label class="pick-row"><input type="checkbox" data-pick="${kind}" value="${esc(n)}" checked><span>${esc(n)}</span></label>`).join("");
  return `<div class="pick-col">
    <div class="pick-head"><strong>${esc(title)}</strong><span class="spacer"></span>
      <button class="link" data-pick-all="${kind}" data-src="${i}">All</button><button class="link" data-pick-none="${kind}" data-src="${i}">None</button></div>
    <div class="pick-list">${rows || '<div class="muted small">None found.</div>'}</div>
  </div>`;
}

async function renderImport(fresh) {
  if (fresh) await loadImports(true);
  if (importCache.length === 1 && importOpen[0] === undefined) importOpen[0] = true;
  $("#tab-import").innerHTML = `
    <h2>Import existing projects<span class="spacer"></span><button class="btn small" data-act="import-rescan">Look again</button></h2>
    <p class="muted small">Omni Web Server found these local servers on this PC. Pick what to bring over; projects and databases that are already here are skipped, and the old install is not deleted.</p>
    ${importCache.map((s, i) => {
      const toProjects = s.projects.filter(n => !sameName(s.imported_projects, n)).length;
      const toDBs = s.databases.filter(n => !sameName(s.imported_databases, n)).length;
      const open = !!importOpen[i];
      return `<div class="panel import-src ${open ? "open" : ""}" id="imp-${i}">
        <button class="import-head" data-import-toggle="${i}" aria-expanded="${open}">
          <span class="chev">${open ? "▾" : "▸"}</span>
          <span class="name">${esc(s.name)}</span>
          <span class="mono small muted">${esc(s.root)}</span>
          <span class="spacer"></span>
          <span class="small muted">${toProjects} of ${s.projects.length} projects · ${toDBs} of ${s.databases.length} databases to import${s.php ? " · PHP " + esc(s.php) : ""}</span>
        </button>
        ${open ? `<div class="import-body">
          <div class="pick-grid">
            ${importPicker(i, "Projects", "project", s.projects, s.imported_projects)}
            ${importPicker(i, "Databases", "database", s.databases, s.imported_databases)}
          </div>
          <div class="form-grid" style="max-width:none">
            <label for="imp-pw-${i}">${esc(s.name)} MySQL password</label>
            <div><input type="password" id="imp-pw-${i}" autocomplete="off" placeholder="${s.has_password ? "detected automatically" : "none"}" style="width:260px">
              <div class="hint">Leave empty to use the ${s.has_password ? "detected password" : "default (no password)"}.</div></div>
          </div>
          <details><summary class="small">What the import does</summary><ol class="steps">${s.steps.map(x => `<li>${esc(x)}</li>`).join("")}</ol></details>
          <div class="row">
            <span class="small muted" id="imp-count-${i}"></span><span class="spacer"></span>
            <button class="btn primary" data-import-run="${i}" ${importTask ? "disabled" : ""}>Import selected</button>
          </div>
        </div>` : ""}
      </div>`;
    }).join("")}`;
  Object.keys(importOpen).forEach(i => updateImportCount(+i));
}

function updateImportCount(i) {
  const box = $("#imp-" + i), out = $("#imp-count-" + i);
  if (!box || !out) return;
  const n = kind => box.querySelectorAll(`input[data-pick="${kind}"]:checked`).length;
  const p = n("project"), d = n("database");
  out.textContent = p || d ? `${p} project(s) and ${d} database(s) will be imported.` : "Nothing selected.";
  const btn = box.querySelector("[data-import-run]");
  if (btn) btn.disabled = !!importTask || !(p || d);
}

async function runImport(i) {
  const s = importCache[i], box = $("#imp-" + i);
  const picked = kind => [...box.querySelectorAll(`input[data-pick="${kind}"]:checked`)].map(c => c.value);
  const body = { kind: s.kind, root: s.root, projects: picked("project"), databases: picked("database") };
  const pw = $("#imp-pw-" + i).value;
  if (pw) body.password = pw;
  const task = await act("POST", "/api/migrate", body, "Import from " + s.name + " started");
  if (!task || !task.id) return;
  importTask = task.id;
  renderImport(false);
  // Progress shows at the top of the page; refresh the lists when it is done.
  const poll = setInterval(async () => {
    let t;
    try { t = await api("GET", "/api/tasks/" + importTask); } catch (e) { t = { status: "error" }; }
    if (t.status === "running") return;
    clearInterval(poll);
    importTask = null;
    if (tab === "import") renderImport(true); else loadImports(true);
  }, 2000);
}

let toolsAt = 0, toolsTimer = null;
async function renderTools(reload) {
  const el = $("#tab-tools");
  const T = S.tools, win = S.platform === "windows";
  if (reload || !toolsCache || Date.now() - toolsAt > 10000) { try { toolsCache = await api("GET", "/api/tools"); } catch (e) { toolsCache = []; } toolsAt = Date.now(); }
  // winget is asked in the background; look again while the versions are being read
  clearTimeout(toolsTimer);
  if (toolsCache.some(t => t.checking)) toolsTimer = setTimeout(() => { if (tab === "tools") renderTools(true); }, 3000);
  const cur = T.composer, latest = T.composer_latest;
  const cmpV = (a, b) => { const x = a.split("."), y = b.split("."); for (let i = 0; i < Math.max(x.length, y.length); i++) { const d = (parseInt(x[i]) || 0) - (parseInt(y[i]) || 0); if (d) return d; } return 0; };
  const composerNewer = cur && /^\d/.test(cur) && latest && cmpV(latest, cur) > 0;
  const composerCurrent = cur && /^\d/.test(cur) && latest && !composerNewer;
  const cats = {};
  for (const t of toolsCache) (cats[t.category] = cats[t.category] || []).push(t);
  el.innerHTML = `
    <h2>Bundled with Omni Web Server</h2>
    <div class="grid">
      <div class="panel svc">
        <div class="top"><span class="dot ${T.composer ? "running" : ""}"></span><span class="name">Composer</span><span class="state">${T.composer ? esc(T.composer) + (latest ? " (latest " + esc(latest) + ")" : "") : "not installed"}</span></div>
        <div class="meta">PHP package manager. <code>composer</code> runs with your default PHP and its php.ini.</div>
        <div class="actions">${!T.composer ? `<button class="btn primary" data-install="composer">Install Composer</button>`
          : composerNewer ? `<button class="btn primary" data-install="composer" title="Downloads the new composer.phar and replaces the old one. Plus: current Composer. Minus: a project may rely on behaviour of the old major version.">Update to ${esc(latest)}</button>`
          : composerCurrent ? `<span class="badge">Up to date</span><button class="btn small" data-install="composer-reinstall" title="Downloads composer.phar again although it is the latest. Plus: repairs a damaged file. Minus: a download for nothing otherwise.">Reinstall</button>`
          : `<button class="btn" data-install="composer" title="The latest version is not known right now. This checks again and downloads only when there is a newer one.">Update</button>`}</div>
      </div>
      ${T.node_default ? `<div class="panel svc">
        <div class="top"><span class="dot running"></span><span class="name">Node.js (bundled)</span><span class="state">v${esc(T.node_default)}</span></div>
        <div class="meta">Installed inside Omni Web Server by an older version. Projects use it until you install Node.js system-wide under <b>Languages</b> below; then the system one is used.</div>
      </div>` : ""}
      <div class="panel svc">
        <div class="top"><span class="dot"></span><span class="name">Xdebug</span><span class="state">per PHP version</span></div>
        <div class="meta">Step debugging for VS Code / PhpStorm (port 9003, start with <code>XDEBUG_TRIGGER</code> or the browser extension).</div>
        <div class="actions"><button class="btn" data-goto="php">Open the PHP tab</button></div>
      </div>
      ${(() => { const ad = (S.sites || []).find(s => s.name === "adminer"); return `
      <div class="panel svc">
        <div class="top"><span class="dot ${ad ? "running" : ""}"></span><span class="name">Adminer</span><span class="state">${ad ? esc(ad.host) : "not installed"}</span></div>
        <div class="meta">Database manager in one PHP file, served as a site. Optional: any MySQL client works too.</div>
        <div class="actions">${ad ? `<a class="btn" href="${esc(hostURL(ad.host))}" target="_blank" rel="noopener">Open Adminer</a><button class="btn" data-install="adminer">Update</button>` : `<button class="btn primary" data-install="adminer">Install Adminer</button>`}</div>
      </div>`; })()}
    </div>
    <h2>Terminal &amp; IDE access</h2>
    <div class="panel pad"><div class="form-grid">
      <label>Add to PATH</label><div><label><input type="checkbox" data-setting="add_to_path" ${S.settings.add_to_path ? "checked" : ""}></label>
        <div class="hint">Puts <code class="mono">${esc(S.shims_dir)}</code> on your user PATH, so terminals, PhpStorm and VS Code find:</div>
        <div class="mono small" style="margin-top:4px">${(T.shims || []).map(esc).join(" · ") || "nothing yet"}</div></div>
      ${win ? `<label>Registry</label><div class="small"><code>HKCU\\Software\\OmniWebServer</code> lists the install folder, www folder and the path of every PHP version, MySQL, Apache, Redis and Mailpit. <code>%OMNI_WEB_SERVER_HOME%</code> points to the install folder.</div>` : ""}
    </div></div>
    <div class="cols">${Object.entries(cats).map(([cat, list]) => `<div>
      <h2>${esc(cat)}</h2>
      <div class="panel table-wrap"><table><tbody>
        ${list.map(t => `<tr>
          <td style="width:34%"><strong>${esc(t.name)}</strong><div class="muted small">${esc(t.description)}</div></td>
          <td class="path mono" title="${esc(t.path || "")}">${t.installed ? `<span class="dot running" style="display:inline-block;margin-right:6px"></span>${esc(t.path)}${t.version ? `<div class="muted small">version ${esc(t.version)}${t.available ? ` · newer: ${esc(t.available)}` : ""}</div>` : t.checking ? `<div class="muted small">checking version…</div>` : ""}` : `<span class="muted">not installed</span>`}</td>
          <td style="text-align:right;white-space:nowrap">${t.installed ? (win && t.available ? `<button class="btn small primary" data-install="toolupdate" data-version="${esc(t.id)}" title="Runs winget upgrade silently. Plus: you get ${esc(t.available)}. Minus: the installer may close ${esc(t.name)} if it is running, so save your work first; Windows may ask for administrator rights.">Update to ${esc(t.available)}</button>` : "") : (win ? `<button class="btn small primary" data-install="tool" data-version="${esc(t.id)}" title="Installs it system-wide with winget. Plus: works without Omni Web Server. Minus: a download of tens to hundreds of MB; Windows may ask for administrator rights.">Install</button>` : "")}
            <a class="btn small" href="${esc(t.url)}" target="_blank" rel="noopener">Website</a></td>
        </tr>`).join("")}
      </tbody></table></div></div>`).join("")}</div>
    <p class="muted small">Windows apps are installed with winget (App Installer, built into Windows 11). <button class="btn small" data-act="tools-refresh">Check again</button></p>`;
}

let logName = "apache_error", logTimer = null, logText = "", logFilter = "";
async function renderLogs() {
  const el = $("#tab-logs");
  let names = [];
  try { names = await api("GET", "/api/logs"); } catch (e) {}
  if (!names.includes(logName) && names.length) logName = names[0];
  el.innerHTML = `
    <div class="row" style="margin:6px 0 12px">
      <select id="log-name">${names.map(n => `<option ${n === logName ? "selected" : ""}>${esc(n)}</option>`).join("")}</select>
      <input type="search" id="log-search" placeholder="Show lines with… (Ctrl+F)" aria-label="Filter log lines" value="${esc(logFilter)}">
      <button class="btn" data-act="log-refresh">Refresh</button>
      <label class="small muted"><input type="checkbox" id="log-follow" ${logTimer ? "checked" : ""}>Follow</label>
    </div>
    <div class="panel"><pre class="log" id="log-text">Loading…</pre></div>`;
  await loadLog();
}

async function loadLog() {
  const pre = $("#log-text");
  if (!pre) return;
  try {
    const r = await api("GET", "/api/logs/" + enc(logName) + "?lines=500");
    logText = r.text || "";
    showLog();
  } catch (e) { pre.textContent = e.message; }
}

function showLog() {
  const pre = $("#log-text");
  if (!pre) return;
  const atBottom = pre.scrollTop + pre.clientHeight >= pre.scrollHeight - 30;
  const q = logFilter.trim().toLowerCase();
  const text = q ? logText.split("\n").filter(l => l.toLowerCase().includes(q)).join("\n") : logText;
  pre.textContent = text || (logText ? "No line matches." : "(empty)");
  if (atBottom) pre.scrollTop = pre.scrollHeight;
}

function dnsStatusHTML() {
  const d = S.dns, tld = esc(S.settings.tld);
  if (!d.running) return `<span class="err">Not running: ${esc(d.error || "starting…")}</span>`;
  let html = `<span class="dot running" style="display:inline-block;margin-right:6px"></span>Answering <code>*.${tld}</code> on <code>${esc(d.address)}</code>`;
  if (d.active) html += `<div class="hint">Windows routes only <code>.${tld}</code> lookups here (NRPT rule); all other DNS is unchanged.</div>`;
  else if (d.resolver === "nrpt") html += `<div class="hint">The Windows resolver rule is not in place yet. <button class="btn small" data-act="hosts-sync">Apply DNS rule</button> (asks for administrator rights)</div>`;
  else html += `<div class="hint">Point your resolver at it, e.g. dnsmasq <code>server=/${tld}/127.0.0.1#${S.settings.dns_port}</code>.</div>`;
  return html;
}

function sslStatusHTML() {
  const x = S.ssl;
  if (!S.settings.ssl && !x.ca) return "";
  let html = "";
  if (S.settings.ssl && !x.available) html += `<label>Status</label><div class="err">Apache has no mod_ssl, so HTTPS is unavailable.</div>`;
  else if (x.error) html += `<label>Status</label><div class="err">${esc(x.error)}</div>`;
  if (x.ca) {
    html += `<label>Local CA</label><div>
      ${x.trusted ? `<span class="dot running" style="display:inline-block;margin-right:6px"></span>Trusted by this PC`
                  : `<span class="dot failed" style="display:inline-block;margin-right:6px"></span>Not trusted yet: browsers will warn until you trust it.`}
      <div class="row" style="margin-top:8px">
        ${x.trusted ? "" : `<button class="btn primary small" data-act="ssl-trust">Trust certificate</button>`}
        <button class="btn small" data-act="ca-save">Download CA</button>
      </div>
      <div class="hint">Expires ${esc(x.expires)}. ${S.platform === "windows" ? "Trusting adds it to your Windows user certificate store, which Chrome and Edge use (Firefox too when security.enterprise_roots.enabled is on). " : ""}To test on a phone or another browser, install the downloaded CA there. Never share the private key in etc/ssl.</div>
    </div>`;
  }
  return html;
}

function renderSettings() {
  const st = S.settings;
  const tn = st.tuning;
  const pg = S.services.find(s => s.name === "postgres");
  const swt = (key, label, hint) => `<label>${label}</label><div><label><input type="checkbox" data-setting="${key}" ${tn[key] ? "checked" : ""}></label><div class="hint">${hint}</div></div>`;
  const sw = (key, label, hint) => `<label>${label}</label><div><label><input type="checkbox" data-setting="${key}" ${st[key] ? "checked" : ""}></label>${hint ? `<div class="hint">${hint}</div>` : ""}</div>`;
  $("#tab-settings").innerHTML = `
    <h2>Virtual hosts</h2>
    <div class="panel pad"><div class="form-grid">
      ${sw("auto_vhost", "Auto vhost", "New folders in www get an enabled vhost automatically.")}
      ${sw("manage_hosts", "Manage hosts file", "Adds <code>127.0.0.1 project." + esc(st.tld) + "</code> lines to <code class=\"mono\">" + esc(S.hosts_file) + "</code>.")}
      ${sw("lan_access", "Other devices", "Lets phones and other PCs on your network open your sites" + (st.lan_address ? ", at <code>http://" + esc(st.lan_address) + (st.http_port === 80 ? "" : ":" + st.http_port) + "/</code>" : "") + ". Off: only this PC can. Everything Apache serves becomes reachable, Adminer too, so turn it on only in networks you trust. Windows Firewall may ask.")}
      ${sw("wildcard_dns", "Wildcard DNS", "Every <code>*." + esc(st.tld) + "</code> name (also <code>api.blog." + esc(st.tld) + "</code>) resolves to this PC through Omni Web Server's built-in DNS server" + (S.platform === "windows" ? ", so the hosts file no longer needs editing." : "."))}
      ${st.wildcard_dns ? `<label>DNS status</label><div>${dnsStatusHTML()}</div>` : ""}
      <label for="s-tld">Domain suffix</label><div><input type="text" id="s-tld" value="${esc(st.tld)}" style="width:120px"><div class="hint">Projects are served at name.${esc(st.tld)}. <code>.test</code> is reserved for testing and resolves fast. <code>.local</code> is used by mDNS on Windows and can be slow for names that are not in the hosts file. Avoid real suffixes such as .dev or .app (browsers force HTTPS on them). Saving a new suffix updates vhosts, the hosts file, certificates, wildcard DNS and Apache in one go. Bookmarks are not changed. Projects whose APP_URL still uses the old suffix get a warning on the Overview tab with a Fix APP_URL button.</div></div>
      <label for="s-www">Projects folder</label><div class="with-browse"><input type="text" class="wide mono" id="s-www" value="${esc(st.www_dir)}">${browseButton()}</div>
      <label></label><div class="row"><button class="btn primary" data-act="save-settings">Save</button><button class="btn" data-act="hosts-sync">Rewrite hosts file now</button></div>
    </div></div>
    <h2>Performance</h2>
    <div class="panel pad"><div class="form-grid">
      <label for="s-code">Code changes visible</label><div><select id="s-code" data-setting-val="code_visible">
        <option value="2" ${tn.code_visible === "2" ? "selected" : ""}>within 2 s (default)</option><option value="0" ${tn.code_visible === "0" ? "selected" : ""}>instantly (0)</option></select>
        <div class="hint">Within 2 s: much faster on big Laravel apps, but an edit can take up to 2 s to show (refresh twice). Instantly: always fresh, slower because PHP checks every file on every request. A value you set yourself in the PHP tab wins.</div></div>
      ${swt("opcache_cli", "OPcache for command line", "Plus: repeated artisan, composer and PHPUnit runs start faster (compiled files are kept in tmp\\opcache). Minus: the cache folder grows, and its deep folder names can hit the 260 character path limit on very deep vendor trees. Only the php and composer shims use it; the web workers are not affected.")}
      ${swt("log_static", "Log static files", "Off (default): css, js, images and fonts are left out of apache_access.log, so it stays small. On: every request is logged, which helps when debugging missing assets. The log is rotated at 10 MB (3 old files are kept).")}
      ${swt("http2", "HTTP/2 on HTTPS sites", "Plus: browsers load many assets over one connection, faster. Minus: HTTP/1.1 tools show slightly different timing. Used only when HTTPS is on and Apache has mod_http2.")}
      ${swt("fast_db", "Fast dev database", "Off (default). On: no binary log, commits are not flushed to disk each time, a bigger buffer pool and, on MySQL, performance_schema off. Plus: much faster migrations, seeders and tests. Minus: if Windows crashes, up to 1 second of writes can be lost, and there is no point-in-time recovery. PostgreSQL: commits do not wait for the disk. Restart " + (st.mysql_flavor === "mariadb" ? "MariaDB" : "MySQL") + (pg && pg.installed ? " and PostgreSQL" : "") + " after changing it.")}
      ${tn.fast_db ? `<label for="s-pool">InnoDB buffer pool</label><div><select id="s-pool" data-setting-val="innodb_buffer_pool">${["256M", "512M", "1G", "2G", "4G"].map(v => `<option ${tn.innodb_buffer_pool === v ? "selected" : ""}>${v}</option>`).join("")}</select>
        <div class="hint">${tn.pool_recommended_mb ? `Recommended for this PC (${Math.round(tn.ram_mb / 1024)} GB RAM): ${tn.pool_recommended_mb >= 1024 ? tn.pool_recommended_mb / 1024 + "G" : tn.pool_recommended_mb + "M"}. ` : ""}Plus: more data is cached, faster queries. Minus: that much RAM is reserved for the database. Default 512M.</div></div>` : ""}
      ${swt("redis_persist", "Keep Redis data across restarts", "Off (default): no snapshots. Plus: no stalls (the Windows build emulates fork, which is slow). Minus: cache, sessions and queued jobs are gone when Redis restarts. On: snapshots every 15 min / 5 min, the opposite trade-off. Restart Redis after changing it.")}
      <label for="s-rmax">Redis memory limit</label><div><select id="s-rmax" data-setting-val="redis_maxmemory">${["256mb", "512mb", "1gb", "2gb", "0"].map(v => `<option value="${v}" ${tn.redis_maxmemory === v ? "selected" : ""}>${v === "0" ? "no limit" : v}</option>`).join("")}</select>
        <div class="hint">Plus: a runaway cache cannot eat all RAM; only keys with an expiry are evicted, so queued jobs and sessions are kept. Minus: when the limit is reached, old cache entries disappear, and writes fail if nothing can be evicted. Default 512mb. Restart Redis after changing it.</div></div>
      ${S.platform === "windows" ? `<label>Speed up (Windows Defender)</label><div id="defender-box"><span class="muted small">Checking…</span></div>` : ""}
    </div></div>
    <h2>HTTPS</h2>
    <div class="panel pad"><div class="form-grid">
      ${sw("ssl", "Enable HTTPS", "Every enabled site is also served at <code>https://name." + esc(st.tld) + "</code> (and its subdomains) with a certificate from Omni Web Server's local CA.")}
      ${sslStatusHTML()}
    </div></div>
    <h2>MySQL</h2>
    <div class="panel pad"><div class="form-grid">
      <label>Connection</label><div class="mono small">DB_HOST=127.0.0.1<br>DB_PORT=${st.mysql_port}<br>DB_USERNAME=root<br>DB_PASSWORD=${st.has_root_password ? "(set)" : ""}
        <div class="hint">Connect with any MySQL client, for example HeidiSQL or DBeaver from the Tools tab.</div></div>
      <label>Root password</label><div><button class="btn" data-act="root-pass">Change root password…</button></div>
    </div></div>
    ${pg && pg.installed ? `<h2>PostgreSQL</h2>
    <div class="panel pad"><div class="form-grid">
      <label>Connection</label><div><div class="mono small">DB_CONNECTION=pgsql<br>DB_HOST=127.0.0.1<br>DB_PORT=${st.postgres_port}<br>DB_USERNAME=postgres<br>DB_PASSWORD=</div>
        <div class="hint">No password is needed, and only this PC can connect. Any PostgreSQL client works, for example DBeaver from the Tools tab.</div></div>
    </div></div>` : ""}
    <h2>Ports</h2>
    <div class="panel pad"><div class="form-grid">
      <label for="s-http">Apache (HTTP)</label><div><input type="number" id="s-http" value="${st.http_port}" style="width:110px"></div>
      <label for="s-https">Apache (HTTPS)</label><div><input type="number" id="s-https" value="${st.https_port}" style="width:110px"></div>
      <label for="s-mysql">MySQL</label><div><input type="number" id="s-mysql" value="${st.mysql_port}" style="width:110px"></div>
      ${pg && pg.installed ? `<label for="s-pg">PostgreSQL</label><div><input type="number" id="s-pg" value="${st.postgres_port}" style="width:110px"></div>` : ""}
      <label for="s-dns">Wildcard DNS</label><div><input type="number" id="s-dns" value="${st.dns_port}" style="width:110px"><div class="hint">Windows requires 53.</div></div>
      <label for="s-dash">Dashboard</label><div><input type="number" id="s-dash" value="${st.dashboard_port}" style="width:110px"><div class="hint">Takes effect after restarting Omni Web Server.</div></div>
      <label></label><div><button class="btn primary" data-act="save-ports">Save ports</button></div>
    </div></div>
    <h2>Updates</h2>
    <div class="panel pad"><div class="form-grid">
      <label>Check for updates</label><div><label><input type="checkbox" data-setting="check_updates" ${S.update.enabled ? "checked" : ""}></label>
        <div class="hint">Asks GitHub once a day whether a newer version exists, the makers of PHP, MySQL, PostgreSQL, Apache, Redis and Mailpit for theirs, getcomposer.org for Composer and winget for the programs on the Tools tab. Nothing about you or your projects is sent. Nothing is installed until you choose Update now.</div></div>
      <label>Version</label><div class="row"><span class="mono small">v${esc(S.version)}</span>
        <span class="small ${S.update.error ? "err" : "muted"}">${S.update.error ? "Last check failed: " + esc(S.update.error)
          : S.update.available ? `Version ${esc(S.update.version)} is available. <a href="${esc(S.update.url)}" target="_blank" rel="noopener">${S.update.can_install ? "What's new" : "Download"}</a>`
          : S.update.checked ? "Up to date (checked " + esc(new Date(S.update.checked).toLocaleString()) + ")" : ""}</span>
        ${S.update.can_install ? `<button class="btn primary" data-act="update-install">Update now</button>` : ""}
        <button class="btn" data-act="update-check">Check now</button></div>
    </div></div>
    <h2>Startup</h2>
    <div class="panel pad"><div class="form-grid">
      ${S.platform === "windows" ? `<label>Start with Windows</label><div id="autorun-box"><span class="muted small">Checking…</span></div>` : ""}
      ${sw("autostart", "Start services", "Start Apache, PHP, the databases and the other services when Omni Web Server starts.")}
      ${S.platform === "windows" ? sw("run_as_admin", "Run as administrator", "Not recommended. On: one Windows prompt at the start, none later for the hosts file and DNS, but PHP and every site and Composer package then run with full rights on this PC. Off: a small helper changes only the hosts file and the DNS rule; without it (portable zip) Windows asks. Takes effect the next time the server starts.") : ""}
      ${sw("open_browser", "Open window", "Show Omni Web Server when <code>ows.exe</code> is started by hand.")}
      <label>Omni Web Server</label><div class="row"><span class="mono small muted">${esc(S.root)} · v${esc(S.version)}</span><button class="btn danger" data-act="quit">Quit Omni Web Server</button></div>
    </div></div>`;
  inColumns($("#tab-settings"), ["Performance", "Updates", "Startup"]);
  if (S.platform === "windows") { loadDefender(); loadAutorun(); }
}

async function loadAutorun() {
  const box = $("#autorun-box");
  if (!box) return;
  try {
    const r = await api("GET", "/api/autorun");
    let note = "";
    if (!r.exe_exists) note = `<div class="notice warn" style="margin-top:6px">${warnIcon()} <code>${esc(r.exe)}</code> is missing. Windows Defender sometimes removes it by mistake (it starts at sign-in without a console window and is not code-signed), and takes the Start menu shortcut and this startup entry with it. Restore it in Windows Security → Virus &amp; threat protection → Protection history (Actions → Restore), or reinstall Omni Web Server, then switch this on again.</div>`;
    else if (r.disabled_by_user) note = `<div class="hint">Switched off in Task Manager → Startup apps. Switching it on here enables it again.</div>`;
    else if (r.stale) note = `<div class="hint">The entry starts <code>${esc(r.command)}</code>. Switch it off and on to point it at this installation.</div>`;
    box.innerHTML = `<label><input type="checkbox" data-autorun ${r.enabled && !r.disabled_by_user ? "checked" : ""} ${!r.exe_exists && !r.enabled ? "disabled" : ""}></label>
      <div class="hint">Start Omni Web Server in the background when you sign in. Together with "Start services", your sites are up right after sign-in.</div>${note}`;
  } catch (e) { box.textContent = e.message; }
}

async function loadDefender() {
  const box = $("#defender-box");
  if (!box) return;
  try {
    const d = await api("GET", "/api/defender");
    const label = { applied: "Exclusions are in place.", partial: "Some exclusions are in place.", none: "No exclusions from Omni.", unknown: "Status unknown (Windows only shows exclusions to administrators)." }[d.state] || d.state;
    box.innerHTML = `<div class="small">${esc(label)}${d.state === "unknown" ? " Last action by Omni: " + (d.applied_by_omni ? "applied." : "none / removed.") : ""}</div>
      <div class="row" style="margin-top:6px"><button class="btn" data-act="defender-apply">Add exclusions…</button><button class="btn" data-act="defender-remove">Remove exclusions…</button></div>
      <div class="hint">Plus: a big speed-up for Laravel, composer and npm (Defender stops scanning every file they open). Minus: these folders are no longer scanned for viruses, so only use packages you trust. Folders: ${d.paths.map(esc).join(", ")}. Processes: ${d.processes.map(esc).join(", ")}. Windows asks for administrator rights; nothing is applied automatically. Remove exclusions undoes exactly this list.</div>`;
  } catch (e) { box.textContent = e.message; }
}

function render() {
  if (!S) return;
  renderGlobal();
  renderNotices();
  if (tab === "overview") renderOverview();
  if (tab === "php") renderPHP(false);
  if (tab === "updates") renderUpdates();
  if (tab === "tools" && !(document.activeElement && document.activeElement.tagName === "SELECT")) renderTools(false);
}

async function refresh(force) {
  if ((busy || offline) && !force) return;
  try {
    const next = await api("GET", "/api/state");
    offline = false;
    const text = JSON.stringify(next);
    if (!force && text === shown) {
      if (tab === "tools") render(); // has its own, slower data
      return;
    }
    S = next;
    shown = text;
    render();
  } catch (e) {
    shown = "";
    offline = !!native && !!e.offline;
    if (offline) renderFooter();
    $("#notices").innerHTML = offline
      ? `<div class="notice error row"><span>Omni Web Server is not running.</span><span class="spacer"></span><button class="btn small" data-report>Report a problem</button><button class="btn small primary" data-act="connect">Start it</button></div>`
      : `<div class="notice error">Cannot reach Omni Web Server: ${esc(e.message)}</div>`;
  }
}

// connect finds the server, starting it when needed (desktop window only).
async function connect() {
  $("#notices").innerHTML = `<div class="notice info">Starting Omni Web Server…</div>`;
  try { await invoke("connect"); } catch (e) {
    offline = true;
    $("#notices").innerHTML = `<div class="notice error row"><span>${esc(e)}</span><span class="spacer"></span><button class="btn small" data-report>Report a problem</button><button class="btn small primary" data-act="connect">Try again</button></div>`;
    return false;
  }
  await refresh(true);
  return !!S;
}

function showTab(name) {
  tab = name;
  for (const b of document.querySelectorAll("nav button")) b.classList.toggle("active", b.dataset.tab === name);
  for (const s of document.querySelectorAll("main > section")) s.hidden = s.id !== "tab-" + name;
  if (S) renderGlobal();
  if (name === "overview") renderOverview();
  if (name === "php") renderPHP(true);
  if (name === "databases") renderDatabases();
  if (name === "tools") renderTools(true);
  if (name === "updates") { renderUpdates(); askTools(); }
  if (name === "import") renderImport(false);
  if (name === "logs") renderLogs();
  if (name === "settings") renderSettings();
  try { localStorage.setItem("omni-tab", name); } catch (e) {}
}

// ---------- updates ----------
function renderUpdates() {
  const u = S.update || {}, list = S.updates || [], all = updatingAll();
  const button = x => {
    if (x.group === "app") return `<a class="btn small" href="${esc(u.url)}" target="_blank" rel="noopener">What's new${u.can_install ? "" : " &amp; download"}</a>
      ${u.can_install ? `<button class="btn small primary" data-act="update-install">Update</button>` : ""}`;
    const svc = { mysqlupdate: "mysql", serviceupdate: x.version }[x.component];
    return `<button class="btn small primary" ${all ? "disabled" : ""} ${svc ? `data-svc-update="${esc(svc)}" data-to="${esc(x.to)}"` : `data-install="${esc(x.component)}" data-version="${esc(x.version)}"`}>Update</button>`;
  };
  const info = { app: "Closes and opens again by itself", server: "", tool: "Installed by winget. Close the program first; Windows may ask for permission" };
  const group = (title, id) => {
    const items = list.filter(x => x.group === id);
    return items.length ? `<h2>${title}</h2><div class="panel svc-list">${items.map(x => `<div class="svc-line">
      <div class="who"><strong>${esc(x.title)}</strong></div><div class="ver">${esc(x.from)} → ${esc(x.to)}</div>
      <div class="info">${info[id]}</div><div class="actions">${button(x)}</div></div>`).join("")}</div>` : "";
  };
  $("#tab-updates").innerHTML = `<h2>Updates <span class="spacer"></span>
      <button class="btn" data-act="update-check">Check now</button>${updateAllButton("primary")}</h2>
    ${u.error ? `<div class="notice warn">The last check failed: ${esc(u.error)}</div>` : ""}
    ${list.length ? "" : `<div class="empty">${u.checked ? "Everything is up to date." : "No updates are known yet."}</div>`}
    ${group("Omni Web Server", "app")}${group("Server", "server")}${group("Programs", "tool")}
    <p class="muted small">${u.checked ? `Checked ${esc(new Date(u.checked).toLocaleString())}. ` : ""}${u.enabled ? "Checked once a day." : "The daily check is off: turn it on in Settings."}${
      list.some(x => x.group === "app") && pendingUpdates().length ? " Omni Web Server has its own button, because it closes while it is updated." : ""}</p>`;
}

// Programs also update themselves, so their versions are read again (at most
// every 5 minutes) when the tab opens.
async function askTools() {
  try { if ((await api("GET", "/api/tools")).some(t => t.checking)) setTimeout(() => { if (tab === "updates") refresh(); }, 8000); } catch (e) {}
}

// ---------- databases ----------
// The installed database servers, MySQL (or MariaDB) first.
function dbServers() {
  return [["mysql", "mysql"], ["pgsql", "postgres"]].map(([id, name]) => {
    const s = S && S.services.find(x => x.name === name);
    return s && s.installed ? { id, title: s.title, on: s.status.state === "running" } : null;
  }).filter(Boolean);
}

async function renderDatabases() {
  const box = $("#tab-databases");
  const servers = dbServers(), running = servers.filter(s => s.on), several = servers.length > 1;
  const title = id => (servers.find(s => s.id === id) || { title: id === "pgsql" ? "PostgreSQL" : "MySQL" }).title;
  let dbs = [], b = { backups: [] }, err = "";
  try { b = await api("GET", "/api/backups"); } catch (e) { err = e.message; }
  for (const s of running) {
    try { dbs.push(...(await api("GET", "/api/databases?server=" + s.id)).map(name => ({ name, server: s.id }))); } catch (e) { err = `${s.title}: ${e.message}`; }
  }
  const last = d => b.backups.find(x => x.database === d.name && x.server === d.server);
  const badge = id => several || id === "pgsql" ? `<span class="badge">${esc(title(id))}</span>` : "";
  const off = servers.filter(s => !s.on).map(s => s.title).join(" and ");
  const when = x => new Date(x.time * 1000).toLocaleString();
  const size = n => n < 1e6 ? Math.max(1, Math.round(n / 1e3)) + " KB" : (n / 1e6).toFixed(1) + " MB";
  const kind = { auto: "daily", before: "before a restore" };
  box.innerHTML = `<h2>Databases <span class="spacer"></span>
      <button class="btn" data-act="db-new" ${running.length ? "" : "disabled"}>New database</button>
      <button class="btn primary" data-act="db-backup-all" ${dbs.length ? "" : "disabled"}>Back up all</button></h2>
    ${err ? `<div class="notice error">${esc(err)}</div>` : ""}
    ${off ? `<div class="notice warn">${esc(off)} ${servers.length - running.length > 1 ? "are" : "is"} not running. Start it on the Overview tab.</div>` : ""}
    ${!running.length ? "" : dbs.length ? `<div class="panel svc-list">${dbs.map(d => `<div class="svc-line">
      <div class="who"><strong>${esc(d.name)}</strong></div><div class="ver">${badge(d.server)}</div>
      <div class="info">${last(d) ? "last backup " + esc(when(last(d))) : "no backup yet"}</div>
      <div class="actions"><button class="btn small" data-db-backup="${esc(d.name)}" data-server="${d.server}">Back up</button></div></div>`).join("")}</div>` : `<div class="empty">No databases yet.</div>`}
    <h2>Backups</h2>
    <div class="row" style="margin-bottom:10px"><label><input type="checkbox" data-setting="daily_backup" ${b.daily ? "checked" : ""}></label>
      <span>Daily backup</span><span class="muted small">Keeps the last 7 of each database. All backups are in <code>${esc(b.folder)}</code>.</span></div>
    ${b.backups.length ? `<div class="panel svc-list">${b.backups.map(x => `<div class="svc-line">
      <div class="who"><strong>${esc(x.database)}</strong></div><div class="ver">${size(x.size)}${badge(x.server)}</div>
      <div class="info">${esc(when(x))}${x.kind ? " · " + kind[x.kind] : ""}</div>
      <div class="actions"><button class="btn small" data-db-restore="${esc(x.file)}" ${running.some(s => s.id === x.server) ? "" : "disabled"}>Restore</button><button class="btn small" data-db-delete="${esc(x.file)}">Delete</button></div></div>`).join("")}</div>` : `<div class="empty">No backups yet.</div>`}`;
  inColumns(box, ["Backups"]);
}

// ---------- dialogs ----------
function dialog(title, fieldsHTML, submitLabel) {
  return new Promise(resolve => {
    const dlg = $("#dlg"), form = $("#dlg-form");
    form.innerHTML = `<h3>${esc(title)}</h3>${fieldsHTML}
      <div class="row" style="justify-content:flex-end"><button class="btn" type="button" data-cancel>Cancel</button><button class="btn primary" value="ok">${esc(submitLabel || "OK")}</button></div>`;
    // Not a submit button: Enter in a field presses the first of those.
    form.querySelector("[data-cancel]").onclick = () => dlg.close();
    dlg.onclose = () => {
      if (dlg.returnValue !== "ok") return resolve(null);
      const out = {};
      for (const el of form.querySelectorAll("[name]")) out[el.name] = el.type === "checkbox" ? el.checked : el.value.trim();
      resolve(out);
    };
    dlg.returnValue = "";
    dlg.showModal();
    const first = form.querySelector("input,select");
    if (first) first.focus();
  });
}
// ask is a yes/no question; true when confirmed.
function ask(text, yes, danger) {
  return new Promise(resolve => {
    const dlg = $("#ask-dlg");
    $("#ask-form").innerHTML = `<div class="ask-text">${esc(text)}</div>
      <div class="row" style="justify-content:flex-end"><button class="btn" value="cancel">Cancel</button><button class="btn ${danger ? "danger" : "primary"}" value="ok">${esc(yes)}</button></div>`;
    dlg.onclose = () => resolve(dlg.returnValue === "ok");
    dlg.returnValue = "";
    dlg.showModal();
  });
}

// reportProblem opens the bug form on GitHub with the versions, and the error of
// a failed task, filled in. The user reads and submits it there. The log goes
// through the clipboard: it is too long for a web address.
async function reportProblem(task) {
  let r = { url: "https://github.com/spasimirkirov/omni-web-server/issues/new?template=bug.yml", log: "" };
  try { r = await api("GET", "/api/report?task=" + enc(task || "")); } catch (e) { /* the server is down: the empty form still works */ }
  const v = await dialog("Report a problem", `
    <div>This opens a form on GitHub in your browser with your version filled in. You need a free GitHub account.</div>
    <div class="hint"><strong>Reports are public.</strong> Nothing is sent until you submit the form there.</div>
    ${r.log ? `<label><input type="checkbox" name="log"> Copy the log, to paste it into the form</label>
    <details><summary>See the log</summary><pre class="report-log">${esc(r.log)}</pre></details>
    <div class="hint">Your user name, email addresses and the MySQL password are hidden. Project names are not.</div>` : ""}`, "Continue on GitHub");
  if (!v) return;
  if (v.log) {
    try { await navigator.clipboard.writeText(r.log); toast("Log copied: paste it into the Log field with Ctrl+V"); }
    catch (e) { toast("Could not copy the log: " + e.message, true); }
  }
  if (native) await invoke("open_external", { url: r.url }); else window.open(r.url, "_blank", "noopener");
}

// Next to a path field, in the desktop window: the folder picker of the system.
const browseButton = () => native ? `<button type="button" class="btn" data-browse>Browse…</button>` : "";
const pathField = (label, name, attrs = "", hint = "") => `<label>${esc(label)}<br><span class="with-browse"><input type="text" class="wide" name="${name}" ${attrs}>${browseButton()}</span></label>${hint ? `<div class="hint">${hint}</div>` : ""}`;

const field = (label, name, attrs = "", hint = "") => `<label>${esc(label)}<br><input type="text" class="wide" name="${name}" ${attrs}></label>${hint ? `<div class="hint">${hint}</div>` : ""}`;

async function installDialog(component) {
  const v = await dialog("Install from URL", field("Download URL (.zip)", "url", 'required placeholder="https://…"', "Use this when automatic download fails or for a specific build."), "Install");
  if (v) await startInstall({ component, url: v.url });
}

// phpOK mirrors the server's check of a Composer PHP constraint ("^8.2",
// ">=8.4", "^7.3|^8.0") against a PHP minor version such as "8.3".
function phpOK(constraint, minor) {
  if (!constraint) return true;
  const have = minor.split(".").map(Number).concat([99]);
  const cmp = (a, b) => { for (let i = 0; i < 3; i++) if ((a[i] || 0) !== (b[i] || 0)) return (a[i] || 0) - (b[i] || 0); return 0; };
  return constraint.split(/\s*\|\|?\s*/).some(alt => alt.replace(/,/g, " ").split(/\s+/).filter(Boolean).every(term => {
    const m = term.match(/^(\^|~|>=|<=|>|<)?(\d+(?:\.\d+)*)/);
    if (!m) return true;
    const v = m[2].split(".").map(Number), c = cmp(have, v);
    switch (m[1] || ">=") {
      case "^": case "~": return c >= 0 && have[0] === v[0];
      case ">=": return c >= 0;
      case ">": return c > 0;
      case "<": return c < 0;
      case "<=": return c <= 0;
    }
    return true;
  }));
}

const slugDB = s => s.toLowerCase().replace(/[^a-z0-9_]+/g, "_").replace(/^_+|_+$/g, "").slice(0, 64);

// taskDialog follows a multi-step task (such as creating a project) in a
// modal: the steps with their state, the live command output and, at the end,
// buttons to open the result. Closing it leaves the task running.
let taskTimer = null;
function taskDialog(id, siteName, onFinish) {
  const dlg = $("#task-dlg");
  let follow = true, logOpen;
  const draw = t => {
    const running = t.status === "running";
    const icon = { done: "✓", failed: "✕" };
    const pre = $("#task-log"), det = $("#task-body details");
    if (pre) follow = pre.scrollTop + pre.clientHeight >= pre.scrollHeight - 8;
    if (det) logOpen = det.open;
    const openLog = logOpen === undefined ? (running || !!t.error) : logOpen || !!t.error;
    $("#task-body").innerHTML = `
      <h3 style="margin:0">${esc(t.title)}</h3>
      <div class="progress ${running && !t.steps ? "indet" : ""}"><div style="width:${Math.max(0, t.progress) * 100}%"></div></div>
      ${t.steps ? `<ul class="tsteps">${t.steps.map(s => `<li class="${s.status}"><span class="ico">${icon[s.status] || ""}</span>${esc(s.name)}</li>`).join("")}</ul>` : `<div class="small muted">${esc(t.message)}</div>`}
      ${t.error ? `<div class="notice error">${esc(t.error)}</div>` : ""}
      ${t.status === "done" ? `<div class="notice info"><span><strong>Ready.</strong> ${t.url ? `Your site is at <a href="${esc(t.url)}" target="_blank" rel="noopener">${esc(t.url)}</a>` : (t.steps || []).some(x => x.name === t.message) ? "" : esc(t.message || "")}</span></div>` : ""}
      <details ${openLog ? "open" : ""}><summary class="small muted">Output</summary><pre class="tlog" id="task-log">${esc((t.log || []).join("\n")) || "…"}</pre></details>
      <div class="row" style="justify-content:flex-end">
        ${running ? `<span class="small muted" style="margin-right:auto">You can close this window: the work goes on in the background.</span><button class="btn" data-task-close>Run in background</button>` : ""}
        ${t.status === "error" ? `<button class="btn" data-report="${t.id}">Report a problem</button><button class="btn" data-log-open="projects">Open the projects log</button><button class="btn primary" data-task-close>Close</button>` : ""}
        ${t.status === "done" ? `${siteName ? `<button class="btn" data-site-open="${esc(siteName)}" data-what="folder">Open folder</button>` : ""}<button class="btn" data-task-close>Close</button>${t.url ? `<a class="btn primary" href="${esc(t.url)}" target="_blank" rel="noopener">Open site</a>` : ""}` : ""}
      </div>`;
    const log = $("#task-log");
    if (log && follow) log.scrollTop = log.scrollHeight;
  };
  const tick = async () => {
    let t;
    try { t = await api("GET", "/api/tasks/" + id); } catch (e) { clearInterval(taskTimer); return; }
    draw(t);
    if (t.status !== "running") { clearInterval(taskTimer); refresh(true); if (onFinish) { const f = onFinish; onFinish = null; f(t); } }
  };
  clearInterval(taskTimer);
  dlg.onclose = () => clearInterval(taskTimer);
  $("#task-body").innerHTML = "";
  dlg.showModal();
  tick();
  taskTimer = setInterval(tick, 1000);
}

// ---------- WordPress settings ----------
let wpSite = "";

async function wpDialog(name) {
  wpSite = name;
  const dlg = $("#wp-dlg");
  $("#wp-body").innerHTML = `<h3>WordPress · ${esc(name)}</h3><div class="small muted">Reading the site…</div>`;
  if (!dlg.open) dlg.showModal();
  try {
    const w = await api("GET", `/api/sites/${enc(name)}/wordpress`);
    if (wpSite === name) $("#wp-body").innerHTML = wpHTML(w);
  } catch (e) {
    $("#wp-body").innerHTML = `<h3>WordPress · ${esc(name)}</h3><div class="notice error">${esc(e.message)}</div><div class="row" style="justify-content:flex-end"><button class="btn" data-wp-close>Close</button></div>`;
  }
}

function wpHTML(w) {
  const s = (S.sites || []).find(x => x.name === w.site) || {};
  const live = !!w.home;
  const constRow = c => {
    const id = "wpc-" + c.name;
    let input;
    if (c.custom) input = `<span class="mono small">${esc(c.raw)}</span> <span class="badge">set in code</span>`;
    else if (c.kind === "bool") input = `<label><input type="checkbox" id="${id}" data-wpc="${c.name}" data-orig="${esc(c.value)}" ${c.value === "true" ? "checked" : ""}></label>`;
    else input = `<select id="${id}" data-wpc="${c.name}" data-orig="${esc(c.value)}"><option value="">WordPress default (${esc(c.default)})</option>${c.options.map(o => `<option ${o === c.value ? "selected" : ""}>${esc(o)}</option>`).join("")}</select>`;
    return `<label for="${id}">${esc(c.label)}<div class="mono small muted" style="font-weight:400">${c.name}</div></label><div>${input}<div class="hint">${esc(c.hint)}</div></div>`;
  };
  const perma = [["", "Plain (?p=123)"], ["/%postname%/", "Post name"], ["/%year%/%monthnum%/%postname%/", "Month and name"], ["/%year%/%monthnum%/%day%/%postname%/", "Day and name"], ["/%category%/%postname%/", "Category and name"], ["/archives/%post_id%", "Numeric"]];
  return `
    <h3>WordPress${w.version ? " " + esc(w.version) : ""} · ${esc(w.site)}</h3>
    ${!w.wpcli ? `<div class="notice info"><span>The site title, address, permalinks and admin passwords live in the database and are changed through <b>WP-CLI</b>. Omni Web Server downloads it once (about 7 MB) and also adds the <code>wp</code> command to your terminals.</span><span class="spacer"></span><button class="btn small primary" data-wp-act="wpcli">Get WP-CLI</button></div>` : ""}
    ${w.error ? `<div class="notice error">Could not read the database: ${esc(w.error)}</div>` : ""}
    ${live ? `<h4>Address</h4>
      ${w.move_to ? `<div class="notice warn">${warnIcon()} WordPress thinks it lives at <b>${esc(w.home)}</b>, so it redirects every page there. Its local address is <b>${esc(w.move_to)}</b>.</div>
        <div class="form-grid">
          <label for="wp-from">Old address to replace</label><div><input type="text" class="wide mono" id="wp-from" value="${esc(w.home)}">
          <div class="hint">Replaced with ${esc(w.move_to)} in every table (posts, widgets, page builder data; serialized and JSON-escaped values included; post GUIDs are left alone). Then home and siteurl${w.url_from_config ? ", and WP_HOME / WP_SITEURL in wp-config.php," : ""} are updated and caches flushed. Export the database first if you want a way back.</div></div>
          <label></label><div><button class="btn primary" data-wp-act="url">Move to ${esc(w.move_to)}</button></div>
        </div>`
      : `<div class="small">✓ <a href="${esc(w.home)}" target="_blank" rel="noopener">${esc(w.home)}</a> matches this site's local address.${w.siteurl && w.siteurl !== w.home ? ` WordPress files: ${esc(w.siteurl)}` : ""}</div>`}` : ""}
    ${w.config && w.config.length ? `<h4>wp-config.php</h4>
      <div class="form-grid">${w.config.map(constRow).join("")}
        ${w.debug_log ? `<label>debug.log</label><div class="small">wp-content/debug.log is ${esc(w.debug_log)}. <button class="link" data-site-open="${esc(w.site)}" data-what="folder">Open folder</button></div>` : ""}
        <label></label><div><button class="btn primary" data-wp-act="config">Save wp-config.php</button><div class="hint">Only changed settings are written; the rest of the file is left as it is.</div></div>
      </div>` : w.config_error ? `<div class="notice error">${esc(w.config_error)}</div>` : ""}
    ${live ? `<h4>Site</h4>
      <div class="form-grid">
        <label for="wp-title">Site title</label><div><input type="text" class="wide" id="wp-title" value="${esc(w.blogname)}"></div>
        <label for="wp-noindex">Search engines</label><div><label class="small"><input type="checkbox" id="wp-noindex" ${w.public ? "" : "checked"}> Discourage search engines from indexing this site</label><div class="hint">Worth having on a copy of a live site, in case it ever gets shared through a public URL.</div></div>
        <label for="wp-perma">Permalinks</label><div><select id="wp-perma">${perma.map(([v, l]) => `<option value="${esc(v)}" ${v === w.permalink ? "selected" : ""}>${esc(l)}${v ? " · " + esc(v) : ""}</option>`).join("")}${perma.some(p => p[0] === w.permalink) ? "" : `<option value="${esc(w.permalink)}" selected disabled>Custom · ${esc(w.permalink)}</option>`}</select>
          <div class="hint">Anything but plain needs the WordPress rules in .htaccess; Omni adds them when they are missing.</div></div>
        <label></label><div><button class="btn primary" data-wp-act="options">Save</button></div>
      </div>
      <h4>Admin login</h4>
      <div class="form-grid">
        <label for="wp-user">Administrator</label><div><select id="wp-user">${(w.admins || []).map(u => `<option>${esc(u)}</option>`).join("")}</select></div>
        <label for="wp-pass">New password</label><div class="row"><input type="text" id="wp-pass" autocomplete="off" placeholder="at least 6 characters" style="flex:1"><button class="btn" data-wp-act="password" ${(w.admins || []).length ? "" : "disabled"}>Set password</button>
          <div class="hint" style="flex-basis:100%">For a database copied from a live site, where you don't know the passwords. Only this local copy changes.</div></div>
      </div>
      <h4>Maintenance</h4>
      <div class="row"><button class="btn" data-wp-act="flush">Flush caches</button><span class="hint">Object cache, all transients and the rewrite rules. Use it when the site shows stale data or 404s after a change.</span></div>` : ""}
    <div class="row" style="justify-content:flex-end">
      ${s.enabled ? `<a class="btn" href="${esc(hostURL(s.host))}wp-admin/" target="_blank" rel="noopener">Open wp-admin</a>` : ""}
      <button class="btn" data-wp-close>Close</button>
    </div>`;
}

async function wpAction(what) {
  const name = wpSite, base = `/api/sites/${enc(name)}/wordpress`, box = $("#wp-body");
  switch (what) {
    case "wpcli": {
      const t = await act("POST", "/api/wpcli/install");
      $("#wp-dlg").close();
      return taskDialog(t.id, "", () => wpDialog(name));
    }
    case "config": {
      const values = {};
      box.querySelectorAll("[data-wpc]").forEach(el => {
        const v = el.type === "checkbox" ? String(el.checked) : el.value;
        if (v !== el.dataset.orig) values[el.dataset.wpc] = v;
      });
      if (!Object.keys(values).length) return toast("Nothing changed");
      await act("POST", base + "/config", { values }, "wp-config.php saved");
      return wpDialog(name);
    }
    case "options": {
      await act("POST", base + "/options", { blogname: $("#wp-title").value, public: !$("#wp-noindex").checked, permalink: $("#wp-perma").value }, "Saved");
      return wpDialog(name);
    }
    case "password": {
      const user = $("#wp-user").value, password = $("#wp-pass").value;
      await act("POST", base + "/password", { user, password }, `Password of ${user} changed`);
      $("#wp-pass").value = "";
      return;
    }
    case "flush": {
      const r = await act("POST", base + "/flush");
      return toast(`Caches flushed, ${r.transients} transient${r.transients === 1 ? "" : "s"} removed`);
    }
    case "url": {
      const from = $("#wp-from").value.trim();
      if (!await ask(`Replace ${from} in the whole database of ${name}?\n\nExport the database first if you want a way back.`, "Replace")) return;
      const t = await act("POST", base + "/url", { from });
      $("#wp-dlg").close();
      return taskDialog(t.id, name, () => wpDialog(name));
    }
  }
}

// The "New project" panel on the Overview tab: a form in the page (not a
// modal) that creates a project in www from a template, fully set up. The
// panel is one DOM node kept across Overview refreshes, so what is typed stays,
// also after a failed attempt.
let npPanel = null, npOpen = false;

async function toggleNewProject() {
  npOpen = !npOpen;
  if (npOpen && !npPanel) {
    try { await buildNewProject(); } catch (e) { npOpen = false; return toast(e.message, true); }
  }
  renderOverview(true);
  if (npOpen) npPanel.scrollIntoView({ behavior: "smooth", block: "start" });
}

async function buildNewProject() {
  const r = await api("GET", "/api/templates");
  const tpls = r.templates, gitOK = r.git;
  let nodeOK = r.node;
  const dbs = {}; // existing databases of each server that runs
  const loadDBs = async () => { for (const s of dbServers()) try { dbs[s.id] = await api("GET", "/api/databases?server=" + s.id); } catch (e) { dbs[s.id] = null; } };
  await loadDBs();
  const phps = (S.php || []).map(p => p.minor);
  const defPHP = S.settings.default_php;
  const servers = dbServers(), mysqlOK = servers.some(s => s.id === "mysql");
  const dbServer = () => $f("db_server")?.value || (servers[0] || {}).id;
  const row = (label, input, hint = "", id = "") => `<label${id ? ` id="${id}"` : ""}>${label}</label><div>${input}${hint ? `<div class="hint">${hint}</div>` : ""}</div>`;

  npPanel = document.createElement("div");
  npPanel.className = "panel np-panel";
  npPanel.innerHTML = `<form id="np-form" novalidate>
    <div class="np-head"><strong>New project</strong><span class="spacer"></span><button type="button" class="btn small" data-act="new-project" aria-label="Close">✕</button></div>
    <div class="form-grid np-grid">
      ${row("Source", `<select name="source"><option value="template">Template</option><option value="git">Git repository</option></select>`, `<span id="np-source-hint"></span>`)}
      <div id="np-git-top" style="display:none">
        ${row("Repository URL", `<input type="text" class="wide" name="repo" placeholder="https://github.com/user/repo.git" autocomplete="off" spellcheck="false">`, "https:// or ssh, for example git@github.com:user/repo.git.")}
        ${row("Branch or tag", `<input type="text" name="branch" placeholder="default branch" autocomplete="off" spellcheck="false" style="width:260px">`, "Optional. Empty uses the default branch of the repository.")}
        ${row("Clone", `<label style="font-weight:400"><input type="checkbox" name="shallow"> Shallow clone (--depth 1)</label>`, "Plus: faster and smaller. Minus: no full history, so log, blame and old branches are missing.")}
        <span id="np-git-missing-label" hidden>Git</span><div id="np-git-missing" hidden></div>
      </div>
      <div id="np-tpl" style="display:contents">
      ${row("Template", `<select name="template" class="wide">${tpls.map(t => `<option value="${esc(t.id)}">${esc(t.name)}</option>`).join("")}</select>`, `<span id="np-desc"></span>`)}
      <span id="np-version-label">Version</span><div id="np-version"></div>
      </div>
      ${row("Project name", `<input type="text" class="wide" name="name" required pattern="[A-Za-z0-9][A-Za-z0-9._ -]{0,62}" placeholder="blog" autocomplete="off">`, `<span id="np-url">The folder in www and the site name.</span>`)}
      ${row("PHP version", phps.length ? `<select name="php">${phps.map(m => `<option ${m === defPHP ? "selected" : ""}>${esc(m)}</option>`).join("")}</select><div class="err small" id="np-php-warn"></div>`
        : `<input type="hidden" name="php" value=""><span class="err small">No PHP installed yet: install a version on the PHP tab first.</span><div class="err small" id="np-php-warn" hidden></div>`, "", "np-php-label")}
      <span id="np-node-label" hidden>Node.js</span><div id="np-node" hidden></div>
      <div id="np-git-opts" style="display:none">
        <span>After cloning</span><div>
          <label style="font-weight:400"><input type="checkbox" name="composer"> Install PHP packages (composer install)</label>
          <div class="hint">Plus: vendor/ is ready. Minus: can take minutes. Runs only if composer.json exists.</div>
          <label style="font-weight:400;margin-top:8px"><input type="checkbox" name="env"> Laravel: copy .env.example to .env and generate the app key</label>
          <div class="hint">Plus: the app boots without manual setup. Minus: the key is new, so old encrypted data will not open. Runs only if .env.example and artisan exist; the key also needs composer install.</div>
          <label style="font-weight:400;margin-top:8px"><input type="checkbox" name="npm"> Install npm packages (npm install)</label>
          <div class="hint">Plus: node_modules/ is ready for the front end. Minus: slow and big, and needs Node.js. Runs only if package.json exists.</div>
        </div>
      </div>
      <span id="np-db-label">Database</span><div id="np-db"></div>
      <div id="np-extra" style="display:contents"></div>
      ${row("Git", gitOK ? `<label style="font-weight:400"><input type="checkbox" name="git" checked> Initialize a Git repository (git init + first commit)</label>` : `<span class="muted small">Install Git from the Tools tab to start projects with a repository.</span>`, "", "np-git-row")}
    </div>
    <div class="notice error" id="np-error" hidden></div>
    <div class="row np-foot"><span class="spacer"></span><button type="button" class="btn" data-act="new-project">Cancel</button><button type="submit" class="btn primary" id="np-create">Create project</button></div>
  </form>`;
  const form = npPanel.querySelector("#np-form"), $f = n => form.querySelector(`[name="${n}"]`), $p = sel => npPanel.querySelector(sel);
  let dbTouched = false;
  const tpl = () => tpls.find(x => x.id === $f("template").value);
  const host = name => name.toLowerCase().replace(/[^a-z0-9-]+/g, "-").replace(/^-+|-+$/g, "");

  const isGit = () => $f("source").value === "git";
  const check = () => {
    const git = isGit(), t = git ? null : tpl();
    const opt = $f("version")?.selectedOptions[0];
    const need = opt ? opt.dataset.php : "";
    const gitNeedsPHP = git && ($f("composer").checked || $f("env").checked);
    $p("#np-php-warn").textContent = git ? (gitNeedsPHP && !phps.length ? "Composer and artisan need PHP: install a version on the PHP tab first." : "")
      : t.id !== "html" && need && !phpOK(need, $f("php").value) ? `This version needs PHP ${need}. Choose another PHP version, or install one on the PHP tab.` : "";
    const db = $f("database"), useDB = $f("use_db");
    const taken = db && !db.disabled && (!useDB || useDB.checked) && dbs[dbServer()] && dbs[dbServer()].some(d => d.toLowerCase() === db.value.trim().toLowerCase());
    if ($p("#np-db-warn")) $p("#np-db-warn").textContent = taken ? `A database named ${db.value.trim()} already exists. Choose another name.` : "";
    const name = $f("name").value.trim();
    const siteTaken = name && (S.sites || []).some(s => s.name.toLowerCase() === name.toLowerCase());
    $p("#np-url").innerHTML = !name ? "The folder in www and the site name."
      : siteTaken ? `<span class="err">A project named ${esc(name)} already exists.</span>`
      : `${esc(S.settings.www_dir)}\\${esc(name)}  ·  http://${esc(host(name))}.${esc(S.settings.tld)}`;
    const needNode = (git ? $f("npm").checked : t.node) && !nodeOK;
    $p("#np-node-label").hidden = $p("#np-node").hidden = !needNode;
    $p("#np-node").innerHTML = needNode ? `<span class="err small">${esc(git ? "npm install" : t.name)} needs Node.js, which is not installed.</span>
      <div class="row" style="margin-top:6px"><button type="button" class="btn small primary" data-install="tool" data-version="node">Install Node.js LTS (system-wide)</button><button type="button" class="btn small" data-np-node-check>Check again</button></div>
      <div class="hint">Installed with winget like any program, so it keeps working without Omni Web Server.</div>` : "";
    $p("#np-git-missing-label").hidden = $p("#np-git-missing").hidden = !git || gitOK;
    $p("#np-git-missing").innerHTML = git && !gitOK ? `<span class="err small">Git is not installed.</span>
      <div class="row" style="margin-top:6px"><button type="button" class="btn small primary" data-install="tool" data-version="git">Install Git</button><button type="button" class="btn small" data-np-git-check>Check again</button></div>
      <div class="hint">Installed with winget like any program (Tools tab).</div>` : "";
    $p("#np-create").disabled = !!(taken || siteTaken || needNode || $p("#np-php-warn").textContent || (git && (!gitOK || !$f("repo").value.trim() || !name)));
  };

  let lastMode = "template";
  const update = () => {
    const git = isGit(), fresh = lastMode !== (lastMode = git ? "git" : "template");
    const t = git ? tpls[0] : tpl(), name = $f("name").value.trim();
    const showEl = (el, on) => { el.style.display = on ? "contents" : "none"; };
    showEl($p("#np-tpl"), !git); showEl($p("#np-git-top"), git); showEl($p("#np-git-opts"), git);
    $f("repo").required = git;
    $p("#np-source-hint").textContent = git ? "Clones a repository into the www folder. Nothing runs after the clone unless you switch it on." : "A ready-made starter, fully set up.";
    $p("#np-desc").textContent = t.description;
    const versions = t.error ? `<div class="notice warn">Could not load the versions: ${esc(t.error)}</div>`
      : t.versions.length ? `<select name="version" class="wide">${t.versions.map(v => `<option value="${esc(v.version)}" data-php="${esc(v.php || "")}">${esc(v.label)}${v.php ? " · PHP " + esc(v.php) : ""}</option>`).join("")}</select>` : "";
    $p("#np-version").innerHTML = versions;
    $p("#np-version-label").hidden = $p("#np-version").hidden = !versions;
    $p("#np-php-label").hidden = $p("#np-php-label").nextElementSibling.hidden = !git && t.id === "html";
    const needDB = !git && t.id === "wordpress";
    const useDBOn = git ? !fresh && !!$f("use_db")?.checked : needDB || $f("use_db")?.checked !== false;
    const choices = servers.filter(s => !needDB || s.id === "mysql");
    const chosen = (choices.find(s => s.id === dbServer()) || choices[0] || {}).id;
    const dbHTML = !git && !t.database ? "" : !(needDB ? mysqlOK : servers.length) ? `<span class="muted small">${needDB ? "WordPress needs MySQL: install it on the Overview tab first." : "Install MySQL or PostgreSQL on the Overview tab to create a database."}</span>`
      : `<div class="row" style="gap:16px"><label style="font-weight:400"><input type="checkbox" name="use_db" ${useDBOn ? "checked" : ""} ${needDB ? "disabled" : ""}> Create a database</label>
         <select name="db_server" aria-label="Database server" ${useDBOn ? "" : "disabled"}>${choices.map(s => `<option value="${s.id}" ${s.id === chosen ? "selected" : ""}>${esc(s.title)}</option>`).join("")}</select>
         <input type="text" name="database" pattern="[A-Za-z0-9_$-]{1,64}" value="${esc($f("database")?.value || slugDB(name))}" autocomplete="off" aria-label="Database name" style="width:260px" ${useDBOn ? "" : "disabled"}></div>
         <div class="err small" id="np-db-warn"></div>
         <div class="hint">${git ? "Plus: DB_* in .env point at it (the .env is created if missing). Minus: an empty database you drop yourself if you delete the project. " : ""}The login is in <b>Settings</b>.${dbs[chosen] ? "" : " The server is not running, so existing names are checked when the project is created."}</div>`;
    $p("#np-db").innerHTML = dbHTML;
    $p("#np-db-label").hidden = $p("#np-db").hidden = !dbHTML;
    const keep = Object.fromEntries(["title", "admin_user", "admin_password", "admin_email"].map(n => [n, $f(n)?.value]));
    const extra = git ? null : {
      laravel: () => row("App name", `<input type="text" class="wide" name="title" value="${esc(keep.title ?? name)}">`, "Goes into APP_NAME. The .env is filled in for the database, Mailpit and the site URL, and the migrations run."),
      symfony: () => row("Symfony", `<label style="font-weight:400"><input type="checkbox" name="webapp"> Full web app (Twig, Doctrine, forms, security…)</label>`),
      wordpress: () => row("Site title", `<input type="text" class="wide" name="title" value="${esc(keep.title ?? name)}">`) +
        row("Admin user", `<input type="text" name="admin_user" value="${esc(keep.admin_user ?? "admin")}" autocomplete="off" style="width:260px">`) +
        row("Admin password", `<input type="password" name="admin_password" value="${esc(keep.admin_password ?? "")}" autocomplete="new-password" style="width:260px">`) +
        row("Admin e-mail", `<input type="email" name="admin_email" value="${esc(keep.admin_email ?? "admin@example.com")}" style="width:260px">`, "Mail is caught by Mailpit, so any address works."),
      php: () => row("Page title", `<input type="text" class="wide" name="title" value="${esc(keep.title ?? name)}">`),
      html: () => row("Page title", `<input type="text" class="wide" name="title" value="${esc(keep.title ?? name)}">`),
    }[t.id.startsWith("laravel") ? "laravel" : t.id];
    $p("#np-extra").innerHTML = extra ? extra() : "";
    $p("#np-git-row").hidden = $p("#np-git-row").nextElementSibling.hidden = git;
    check();
  };

  form.addEventListener("click", async e => {
    if (!e.target.closest("[data-np-node-check], [data-np-git-check]")) return;
    try { const r = await api("GET", "/api/templates"); nodeOK = r.node; gitOK = r.git; } catch (ex) {}
    check();
  });
  // Folder name from the repository URL: https://x/user/repo.git -> repo
  const repoName = u => {
    let s = u.trim().replace(/[?#].*$/, "").replace(/\/+$/, "");
    s = s.slice(Math.max(s.lastIndexOf("/"), s.lastIndexOf(":"), s.lastIndexOf("\\")) + 1).replace(/\.git$/, "");
    return s.replace(/[^A-Za-z0-9._-]+/g, "-").replace(/^[-._]+|[-._]+$/g, "").slice(0, 63);
  };
  let nameTouched = false;
  form.addEventListener("change", e => {
    if (e.target.name === "template" || e.target.name === "source") update();
    if (e.target.name === "use_db") $f("database").disabled = $f("db_server").disabled = !e.target.checked;
    check();
  });
  form.addEventListener("input", e => {
    if (e.target.name === "database") dbTouched = true;
    if (e.target.name === "repo" && !nameTouched) {
      const name = repoName(e.target.value);
      $f("name").value = name;
      if (!dbTouched && $f("database")) $f("database").value = slugDB(name);
    }
    if (e.target.name === "name") {
      nameTouched = !!e.target.value.trim();
      const name = e.target.value.trim();
      if (!dbTouched && $f("database")) $f("database").value = slugDB(name);
      if ($f("title")) $f("title").value = name;
    }
    check();
  });
  form.addEventListener("submit", async e => {
    e.preventDefault();
    const err = $p("#np-error");
    err.hidden = true;
    if (!form.reportValidity()) return;
    const t = tpl(), v = n => ($f(n) ? ($f(n).type === "checkbox" ? $f(n).checked : $f(n).value.trim()) : "");
    const git = isGit();
    if (!git && t.id === "wordpress" && !v("admin_password")) { err.textContent = "Enter a WordPress admin password."; err.hidden = false; return; }
    const body = git ? { source: "git", repo: v("repo"), branch: v("branch"), shallow: v("shallow"), name: v("name"), php: v("php"),
      composer: v("composer"), env: v("env"), npm: v("npm"), database: v("use_db") ? v("database") : "", db_server: v("db_server") } : { template: t.id, version: v("version"), name: v("name"), php: t.id === "html" ? "" : v("php"), title: v("title") || v("name"),
      database: t.database && (t.id === "wordpress" || v("use_db")) ? v("database") : "", db_server: v("db_server"),
      admin_user: v("admin_user"), admin_password: v("admin_password"), admin_email: v("admin_email"), webapp: !!v("webapp"), git: !!v("git") };
    let task;
    try { task = await api("POST", "/api/projects", body); } catch (ex) { err.textContent = ex.message; err.hidden = false; return; }
    taskDialog(task.id, body.name, async done => {
      if (done.status === "done") { npOpen = false; npPanel = null; renderOverview(true); return; }
      // Failed: the form keeps everything; refresh the database list so the
      // name check knows about leftovers, and show the error under the form.
      await loadDBs();
      err.textContent = done.error + " Change what is needed and create the project again.";
      err.hidden = false;
      check();
    });
  });
  update();
}

async function startInstall(body) {
  await act("POST", "/api/install", body, installLabel(body));
}

// The toast for a started install, in words instead of the component id.
function installLabel(body) {
  const [minor, ext, mode] = String(body.version || "").split(":");
  switch (body.component) {
    case "phpext": return `${mode === "download" ? "Downloading" : "Downloading and enabling"} ${ext} for PHP ${minor}`;
    case "phpredis": return minor ? `Adding the redis extension to PHP ${minor}` : "Adding the redis extension";
    case "php": return `Installing PHP ${body.version || ""}`.trim();
    case "projectnode": return `Installing Node.js ${body.version}`;
    case "tool": return `Installing ${body.version}`;
    case "toolupdate": return `Updating ${body.version}`;
    case "composer-reinstall": return "Reinstalling Composer";
    default: return `Installing ${body.component}${body.version ? " " + body.version : ""}`;
  }
}

async function phpInstallDialog() {
  let cat = [];
  let err = "";
  try { cat = await api("GET", "/api/php/catalog"); } catch (e) { err = e.message; }
  const opts = cat.map(r => `<option value="${esc(r.minor)}">PHP ${esc(r.version)}${r.installed ? " (installed " + esc(r.installed) + ")" : ""}</option>`).join("");
  const v = await dialog("Install PHP", `
    ${err ? `<div class="notice warn">${esc(err)}</div>` : ""}
    ${opts ? `<label>Latest releases<br><select name="version" class="wide">${opts}</select></label>` : ""}
    ${field("…or a specific version", "exact", 'placeholder="e.g. 7.4.33 or 8.1.31"', "Older versions are downloaded from the windows.php.net archives.")}
    ${field("…or a download URL", "url", 'placeholder="https://…/php-x.y.z-nts-Win32-vs16-x64.zip"')}`, "Install");
  if (!v) return;
  const body = { component: "php", version: v.exact || v.version || "", url: v.url || "" };
  if (!body.version && !body.url) return toast("Choose a version", true);
  await startInstall(body);
}

async function addSite(path) {
  const name = path.split(/[\\/]/).filter(Boolean).pop() || "";
  const v = await dialog("Add a vhost for a folder outside www", `
    ${pathField("Project folder (absolute path)", "path", `required data-names="name" value="${esc(path)}" placeholder="D:\\projects\\shop"`)}
    ${field("Name", "name", `required value="${esc(siteName(name))}" placeholder="shop"`, "Served at name." + esc(S.settings.tld))}
    <label>PHP version<br><select name="php" class="wide">${phpOptions("")}</select></label>`, "Add");
  if (v) await act("POST", "/api/sites", v, "Added " + v.name);
}
const siteName = s => s.toLowerCase().replace(/[^a-z0-9.-]+/g, "-").replace(/^[-.]+|[-.]+$/g, "");

async function browse(button) {
  const input = button.previousElementSibling;
  const picked = await invoke("pick_folder", { start: input.value || input.dataset.start || S.settings.www_dir });
  if (!picked) return;
  input.value = picked;
  const other = input.dataset.names && input.form && input.form.elements[input.dataset.names];
  if (other && !other.value) other.value = siteName(picked.split(/[\\/]/).filter(Boolean).pop() || "");
}

async function saveCA() {
  if (native) { if (await invoke("save_ca")) toast("Certificate saved"); return; }
  const res = await fetch("/api/ssl/ca.crt", { headers: { "X-Omni-Token": token } });
  if (!res.ok) throw new Error(await res.text());
  const a = document.createElement("a");
  a.href = URL.createObjectURL(await res.blob());
  a.download = "omni-ca.crt";
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}

// ---------- menu of a project (right click) ----------
function closeMenu() { const m = $("#menu"); if (m) m.remove(); }

function siteMenu(s, x, y) {
  closeMenu();
  const on = s.enabled && !s.missing, n = esc(s.name), url = esc(hostURL(s.host));
  const m = document.createElement("div");
  m.id = "menu";
  m.setAttribute("role", "menu");
  m.innerHTML = [
    on ? `<a href="${url}" target="_blank" rel="noopener" role="menuitem">Open site</a><button data-copy="${url}" role="menuitem">Copy address</button>` : "",
    `<button data-site-open="${n}" data-what="folder" role="menuitem">Open folder</button>`,
    S.platform === "windows" ? `<button data-site-open="${n}" data-what="terminal" role="menuitem">Open terminal</button>` : "",
    `<button data-site-root="${n}" role="menuitem">Document root…</button>`,
    s.framework === "wordpress" && !s.missing ? `<button data-wp-open="${n}" role="menuitem">WordPress…</button>` : "",
    s.missing ? "" : `<button data-site-switch="${n}" role="menuitem">${s.enabled ? "Disable" : "Enable"} vhost</button>`,
  ].join("");
  document.body.appendChild(m);
  m.style.left = Math.max(4, Math.min(x, innerWidth - m.offsetWidth - 4)) + "px";
  m.style.top = Math.max(4, Math.min(y, innerHeight - m.offsetHeight - 4)) + "px";
  m.firstElementChild.focus();
}

document.addEventListener("contextmenu", e => {
  const row = e.target.closest("tr[data-site]");
  const s = row && (S.sites || []).find(x => x.name === row.dataset.site);
  if (s && !e.target.closest("input, select")) { e.preventDefault(); return siteMenu(s, e.clientX, e.clientY); }
  // The browser's own menu makes no sense in a window, except for text.
  if (native && !e.target.closest("input, textarea, pre, code, .mono") && !String(getSelection())) e.preventDefault();
});

document.addEventListener("keydown", e => {
  const menu = $("#menu");
  if (menu) {
    if (e.key === "Escape") return closeMenu();
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const items = [...menu.children], i = items.indexOf(document.activeElement);
      return items[(i + (e.key === "ArrowDown" ? 1 : items.length - 1)) % items.length].focus();
    }
  }
  if (!e.ctrlKey || e.altKey || e.shiftKey || document.querySelector("dialog[open]")) return;
  if (e.key === "f") {
    const box = $(tab === "logs" ? "#log-search" : "#site-search");
    if (box && box.offsetParent) { e.preventDefault(); box.focus(); box.select(); }
  }
  if (/^[1-9]$/.test(e.key)) {
    const b = [...document.querySelectorAll("nav button")].filter(b => !b.hidden)[e.key - 1];
    if (b) { e.preventDefault(); showTab(b.dataset.tab); }
  }
});

// Links leave the window for the default browser.
document.addEventListener("click", e => {
  const a = e.target.closest("a[href]");
  if (native && a && /^https?:/.test(a.href)) {
    e.preventDefault();
    invoke("open_external", { url: a.href }).catch(err => toast(String(err), true));
  }
  if (!e.target.closest("#menu") || e.target.closest("#menu > *")) setTimeout(closeMenu);
});

if (native) {
  const hint = show => { $("#drop-hint").hidden = !show; };
  native.event.listen("tauri://drag-enter", () => hint(!!S && !document.querySelector("dialog[open]")));
  native.event.listen("tauri://drag-leave", () => hint(false));
  native.event.listen("tauri://drag-drop", e => {
    hint(false);
    if (S && e.payload.paths.length && !document.querySelector("dialog[open]")) addSite(e.payload.paths[0]).catch(() => {});
  });
}

// ---------- events ----------
document.addEventListener("click", async e => {
  const t = e.target.closest("button, a[data-x]");
  if (!t) return;
  const d = t.dataset;
  try {
    if (d.browse !== undefined) return await browse(t);
    if (d.report !== undefined) return await reportProblem(d.report);
    if (d.copy) { await navigator.clipboard.writeText(d.copy); return toast("Address copied"); }
    if (d.siteSwitch) {
      const on = !S.sites.find(x => x.name === d.siteSwitch).enabled;
      return await act("PATCH", `/api/sites/${enc(d.siteSwitch)}`, { enabled: on }, `${d.siteSwitch}: vhost ${on ? "enabled" : "disabled"}`);
    }
    if (d.tab) return showTab(d.tab);
    if (d.goto) return showTab(d.goto);
    if (d.svc) { await act("POST", `/api/services/${d.svc}/${d.a}`); return; }
    if (d.svcUpdate && d.svcUpdate !== "mysql") {
      const title = S.services.find(s => s.name === d.svcUpdate).title;
      if (!await ask(`Update ${title} to ${d.to}? It stops for a few seconds. If the new version does not start, the old one comes back.`, "Update")) return;
      const t = await act("POST", "/api/install", { component: "serviceupdate", version: d.svcUpdate });
      return taskDialog(t.id, "", () => refresh(true));
    }
    if (d.svcUpdate) {
      if (!await ask(`Update the database server to ${d.to}? The databases stop for a short time while their folder is copied to the backups folder. If the new version does not start, the old one comes back with your data.`, "Update")) return;
      const t = await act("POST", "/api/install", { component: "mysqlupdate" });
      return taskDialog(t.id, "", () => refresh(true));
    }
    if (d.install) return startInstall({ component: d.install, version: d.version || "" });
    if (d.dbBackup) {
      const t = await act("POST", "/api/backups", { database: d.dbBackup, server: d.server });
      return taskDialog(t.id, "", renderDatabases);
    }
    if (d.dbRestore) {
      const b = (await api("GET", "/api/backups")).backups.find(x => x.file === d.dbRestore);
      if (!b || !await ask(`Replace the database ${b.database} with the backup from ${new Date(b.time * 1000).toLocaleString()}? Everything changed since then goes away. The database as it is now is backed up first.`, "Restore", true)) return;
      const t = await act("POST", "/api/backups/restore", { file: b.file });
      return taskDialog(t.id, "", renderDatabases);
    }
    if (d.dbDelete) {
      if (!await ask(`Delete the backup ${d.dbDelete}?`, "Delete", true)) return;
      await act("DELETE", "/api/backups/" + enc(d.dbDelete));
      return renderDatabases();
    }
    if (d.share) {
      const on = d.on === "1";
      if (on) {
        const { problems } = await api("GET", `/api/sites/${enc(d.share)}/share`);
        if (problems.length && !await ask(`Everyone with the address can open ${d.share}:\n\n${problems.map(p => "• " + p).join("\n")}\n\nShare it anyway?`, "Share anyway", true)) return;
      }
      if (on) toast("Starting a Cloudflare tunnel…");
      const r = await act("POST", `/api/sites/${enc(d.share)}/share`, { on });
      if (on && r && r.url) { try { await navigator.clipboard.writeText(r.url); toast("Public URL copied: " + r.url); } catch (e) { toast(r.url); } }
      return;
    }
    if (d.installUrl) return installDialog(d.installUrl);
    if (d.importToggle !== undefined) { importOpen[d.importToggle] = !importOpen[d.importToggle]; return renderImport(false); }
    if (d.importRun !== undefined) return runImport(+d.importRun);
    if (d.pickAll || d.pickNone) {
      for (const c of document.querySelectorAll(`#imp-${d.src} input[data-pick="${d.pickAll || d.pickNone}"]`)) c.checked = !!d.pickAll;
      return updateImportCount(+d.src);
    }
    if (d.taskClose !== undefined) return $("#task-dlg").close();
    if (d.wpOpen) return wpDialog(d.wpOpen);
    if (d.wpClose !== undefined) return $("#wp-dlg").close();
    if (d.wpAct) return wpAction(d.wpAct);
    if (d.logOpen) { $("#task-dlg").close(); logName = d.logOpen; return showTab("logs"); }
    if (d.taskOpen) return taskDialog(+d.taskOpen, d.site || "");
    if (d.log) { logName = d.log; return showTab("logs"); }
    if (d.siteOpen) return act("POST", `/api/sites/${enc(d.siteOpen)}/open`, { what: d.what });
    if (d.siteRemove) { if (await ask(`Remove the vhost ${d.siteRemove}? The folder is not deleted.`, "Remove", true)) await act("DELETE", `/api/sites/${enc(d.siteRemove)}`); return; }
    if (d.siteRoot) {
      const s = S.sites.find(x => x.name === d.siteRoot);
      const v = await dialog(`Document root of ${s.name}`, pathField("Folder (relative to the project, or absolute)", "docroot", `data-start="${esc(s.path)}" value="${esc(s.docroot_override)}" placeholder="auto (detected: ${esc(s.framework)})"`, "Leave empty to use the detected folder, e.g. <code>public</code> for Laravel."), "Save");
      if (v) await act("PATCH", `/api/sites/${enc(s.name)}`, { docroot: v.docroot }, "Document root updated");
      return;
    }
    if (d.peclCheck) {
      toast("Checking downloads.php.net…");
      peclAvail[d.peclCheck] = await api("GET", `/api/php/${enc(d.peclCheck)}/pecl`);
      return renderPHP(true);
    }
    if (d.extOff) return act("POST", `/api/php/${enc(d.minor)}/extensions`, { name: d.extOff, enabled: false }).then(() => renderPHP(true));
    if (d.phpDefault) return act("POST", "/api/php/default", { version: d.phpDefault }, "Default PHP is now " + d.phpDefault).then(() => renderPHP(true));
    if (d.phpRemove) { if (await ask(`Uninstall PHP ${d.phpRemove}? Its folder will be deleted.`, "Uninstall", true)) await act("DELETE", `/api/php/${d.phpRemove}`).then(() => renderPHP(true)); return; }
    if (d.iniDel !== undefined) { const k = t.previousElementSibling.previousElementSibling; k.value = ""; t.previousElementSibling.value = ""; return; }
    if (d.iniSave) {
      const box = document.querySelector(`[data-ini="${CSS.escape(d.iniSave)}"]`);
      const ks = box.querySelectorAll(".ini-k"), vs = box.querySelectorAll(".ini-v");
      const ini = {};
      ks.forEach((k, i) => { if (k.value.trim()) ini[k.value.trim()] = vs[i].value.trim(); });
      const workers = parseInt(document.querySelector(`[data-php-workers="${CSS.escape(d.iniSave)}"]`).value, 10) || 0;
      const mr = document.querySelector(`[data-php-maxreq="${CSS.escape(d.iniSave)}"]`);
      const xd = document.querySelector(`[data-php-xdebug="${CSS.escape(d.iniSave)}"]`);
      const body = { ini, workers };
      if (mr && mr.value !== "") body.max_requests = parseInt(mr.value, 10);
      if (xd) body.xdebug_mode = xd.value;
      await act("POST", `/api/php/${d.iniSave}/settings`, body, "PHP " + d.iniSave + " settings saved; workers restarted");
      return renderPHP(true);
    }
    switch (d.act) {
      case "start-all": return act("POST", "/api/services/all/restart", undefined, "Services started");
      case "db-new": {
        const on = dbServers().filter(s => s.on);
        const v = await dialog("New database", field("Name", "name", 'required maxlength="63" pattern="[A-Za-z0-9_$\\-]+"')
          + (on.length > 1 ? `<label>Server<br><select name="server" class="wide">${on.map(s => `<option value="${s.id}">${esc(s.title)}</option>`).join("")}</select></label>` : ""), "Create");
        if (v) { await act("POST", "/api/databases", { name: v.name, server: v.server || on[0].id }, "Database created"); renderDatabases(); }
        return;
      }
      case "db-backup-all": {
        const t = await act("POST", "/api/backups", {});
        return taskDialog(t.id, "", renderDatabases);
      }
      case "update-all": {
        const db = S.services.some(s => s.name === "mysql" && s.installed && s.update);
        if (!await ask(`Update ${pendingUpdates().map(u => `${u.title} ${u.to}`).join(", ")}? They are updated one after another and each stops for a short time. If a new version of a service does not start, the old one comes back.${db ? " The databases are copied to the backups folder first." : ""}${pendingUpdates().some(u => u.group === "tool") ? " Save your work in the programs from the list: their installers may close them, and Windows may ask for permission." : ""}`, "Update all")) return;
        const t = await act("POST", "/api/install", { component: "updateall" });
        return taskDialog(t.id, "", () => refresh(true));
      }
      case "stop-all": return act("POST", "/api/services/all/stop", undefined, "Services stopped");
      case "rescan": return act("POST", "/api/rescan");
      case "fix-app-url": {
        const bad = (S.sites || []).filter(x => x.url_mismatch && x.url_mismatch.length);
        const list = bad.flatMap(x => x.url_mismatch.map(u => `${x.name}: ${u.key} ${u.value} → ${u.want}`)).join("\n");
        const wp = bad.some(x => x.url_mismatch.some(u => u.file === "database"));
        if (!await ask(`Point these projects at their local address?\n\n${list}${wp ? "\n\nWordPress: the old address is replaced in every table of its database (serialized data included). Export the database first if you are not sure." : ""}`, "Fix")) return;
        const r = await act("POST", "/api/app-url/fix", {});
        const n = r && r.fixed ? r.fixed.length : 0;
        return toast(n ? `Fixed ${n} setting${n === 1 ? "" : "s"}${wp ? " (WordPress runs in Activity)" : ""}` : "Nothing to change");
      }
      case "hosts-sync": return act("POST", "/api/hosts/sync", undefined, "Hosts file updated");
      case "ssl-trust": await act("POST", "/api/ssl/trust", undefined, "Certificate trusted. Reload your https:// tabs."); return renderSettings();
      case "new-project": return toggleNewProject();
      case "add-site": return addSite("");
      case "php-install": return phpInstallDialog();
      case "php-add": {
        const v = await dialog("Add an existing PHP", pathField("PHP folder (with php-cgi) or php-cgi binary", "path", 'required'), "Add");
        if (v) await act("POST", "/api/php/add", v, "PHP added").then(() => renderPHP(true));
        return;
      }
      case "defender-apply": case "defender-remove": {
        const add = d.act === "defender-apply";
        if (!await ask(add ? "Add Windows Defender exclusions for Omni's bin, data, tmp and projects folders and its server processes?\n\nThose folders are no longer scanned for viruses. Windows will ask for administrator rights." : "Remove the Windows Defender exclusions that Omni adds? Windows will ask for administrator rights.", add ? "Add exclusions" : "Remove exclusions")) return;
        await act("POST", "/api/defender", { action: add ? "apply" : "remove" }, add ? "Exclusions added" : "Exclusions removed");
        return loadDefender();
      }
      case "tools-refresh": return renderTools(true);
      case "node-version": {
        const v = await dialog("Install Node.js", field("Version", "version", 'required placeholder="22, 20.18.1 or lts"'), "Install");
        if (v) await startInstall({ component: "node", version: v.version });
        return;
      }
      case "root-pass": {
        const v = await dialog("Change MySQL root password", `<label>New password (empty for none)<br><input type="password" class="wide" name="password"></label>`, "Change");
        if (v) { await act("POST", "/api/mysql/password", v, "Root password changed"); await refresh(true); if (tab === "settings") renderSettings(); }
        return;
      }
      case "log-refresh": return loadLog();
      case "connect":
        if (restart) { const r = restart; restart = null; return r(); }
        if (await connect()) showTab(tab);
        return;
      case "ca-save": try { return await saveCA(); } catch (e) { return toast(e.message || String(e), true); }
      case "import-rescan": return renderImport(true);
      case "update-later": {
        try { localStorage.setItem("omni-update-later", S.update.version); } catch (e) {}
        return renderNotices();
      }
      case "update-install": {
        if (!await ask(`Update to version ${S.update.version} now? Your sites and databases stop for about a minute. Omni Web Server closes and opens again by itself; your projects and settings stay. Windows may ask for permission.`, "Update now")) return;
        const t = await act("POST", "/api/update/install");
        return taskDialog(t.id, "", () => refresh(true));
      }
      case "update-check": {
        t.disabled = true;
        t.textContent = "Checking…";
        try { await act("POST", "/api/update/check", undefined, "Checked for updates"); }
        finally { if (tab === "settings") renderSettings(); }
        return;
      }
      case "save-settings": {
        const newTld = $("#s-tld").value.trim().replace(/^\.+/, "").toLowerCase();
        await act("POST", "/api/settings", { www_dir: $("#s-www").value }, "Settings saved");
        if (newTld && newTld !== S.settings.tld) {
          if (!await ask(`Change the domain suffix from .${S.settings.tld} to .${newTld}?\n\nOmni Web Server updates vhosts, the hosts file, certificates, wildcard DNS and restarts Apache. Windows may ask for administrator rights.\n\nBookmarks are not changed. Afterwards, Fix APP_URL on the Overview tab updates the projects' .env files.`, "Change")) return renderSettings();
          const t = await act("POST", "/api/tld", { tld: newTld });
          taskDialog(t.id, "", () => refresh(true).then(renderSettings));
        }
        return renderSettings();
      }
      case "save-ports": {
        await act("POST", "/api/settings", { http_port: +$("#s-http").value, https_port: +$("#s-https").value, mysql_port: +$("#s-mysql").value, ...($("#s-pg") ? { postgres_port: +$("#s-pg").value } : {}), dns_port: +$("#s-dns").value, dashboard_port: +$("#s-dash").value }, "Ports saved");
        return renderSettings();
      }
      case "quit": 
        if (!await ask("Stop all services and quit Omni Web Server?", "Quit", true)) return;
        await api("POST", "/api/quit");
        if (native) await invoke("exit");
        return;
    }
  } catch (err) { /* reported by act() */ }
});

document.addEventListener("change", async e => {
  const t = e.target, d = t.dataset;
  try {
    if (d.autorun !== undefined) {
      try { await act("POST", "/api/autorun", { enabled: t.checked }, t.checked ? "Omni Web Server starts with Windows" : "Omni Web Server no longer starts with Windows"); } finally { loadAutorun(); }
      return;
    }
    if (d.siteToggle) return act("PATCH", `/api/sites/${enc(d.siteToggle)}`, { enabled: t.checked }, `${d.siteToggle}: vhost ${t.checked ? "enabled" : "disabled"}`);
    if (d.sitePhp !== undefined) { t.blur(); return act("PATCH", `/api/sites/${enc(d.sitePhp)}`, { php: t.value }, `${d.sitePhp} now uses PHP ${t.value || "default"}`); }
    if (d.siteNode !== undefined) {
      const v = t.value;
      t.blur();
      await act("PATCH", `/api/sites/${enc(d.siteNode)}`, { node: v }, `${d.siteNode} now uses ${v ? "Node " + v : "the default Node"}`);
      await refresh(true); // says whether that version is installed
      const s = S.sites.find(x => x.name === d.siteNode);
      if (v && s && !s.node_version) { const job = await act("POST", "/api/install", { component: "projectnode", version: v }); return taskDialog(job.id); }
      return;
    }
    if (d.ext) { await act("POST", `/api/php/${d.minor}/extensions`, { name: d.ext, enabled: t.checked }, `${d.ext} ${t.checked ? "enabled" : "disabled"} for PHP ${d.minor}`); return renderPHP(true); }
    if (d.settingVal) { await act("POST", "/api/settings", { [d.settingVal]: t.value }, "Saved"); return renderSettings(); }
    if (d.siteWorker) return act("PATCH", `/api/sites/${enc(d.siteWorker)}`, { [d.kind]: t.checked }, `${d.siteWorker}: ${d.kind === "queue" ? "queue" : "scheduler"} ${t.checked ? "on" : "off"}`);
    if (d.siteFast) return act("PATCH", `/api/sites/${enc(d.siteFast)}`, { fast_rewrite: t.checked }, `${d.siteFast}: ${t.checked ? ".htaccess skipped" : ".htaccess used"}`);
    if (d.setting) { await act("POST", "/api/settings", { [d.setting]: t.checked }, "Saved"); return tab === "tools" ? renderTools(false) : renderSettings(); }
    if (d.nodeDefault !== undefined) { await act("POST", "/api/node/default", { version: t.value }, "Default Node.js: " + t.value); return renderTools(false); }
    if (t.id === "log-name") { logName = t.value; return loadLog(); }
    if (t.id === "log-follow") { clearInterval(logTimer); logTimer = t.checked ? setInterval(loadLog, 2000) : null; }
  } catch (err) {}
});

document.addEventListener("change", e => {
  if (e.target.dataset.pick) {
    const box = e.target.closest(".import-src");
    if (box) updateImportCount(+box.id.slice(4));
  }
});

document.addEventListener("input", e => {
  if (e.target.id === "site-search") { siteFilter = e.target.value; return filterSites(); }
  if (e.target.id === "log-search") { logFilter = e.target.value; return showLog(); }
  if (e.target.dataset.extFilter !== undefined) {
    phpFilter = e.target.value.toLowerCase();
    window._phpFilterFocus = e.target.dataset.extFilter;
    renderPHP(true);
  }
});


(async () => {
  if (native) { while (!await connect()) await new Promise(r => { restart = r; }); } else await refresh(true);
  if (!S) return; // no key: the message says how to open the page
  await loadImports(false);
  let saved = "overview";
  try { saved = localStorage.getItem("omni-tab") || "overview"; } catch (e) {}
  const tabs = ["overview", "php", "databases", "tools", "updates", "activity", "logs", "settings"].concat(importCache.length ? ["import"] : []);
  showTab(tabs.includes(saved) ? saved : "overview");
  try {
    const before = localStorage.getItem("omni-version");
    localStorage.setItem("omni-version", S.version);
    if (before && before !== S.version) toast("Updated to version " + S.version);
  } catch (e) {}
  // Nothing to update while nobody can see it.
  setInterval(() => { if (!document.hidden) refresh(false); }, 2000);
  api("GET", "/api/node/majors").then(m => { if (m && m.length) { nodeMajors = m; render(); } }).catch(() => {});
  document.addEventListener("visibilitychange", () => { if (!document.hidden) refresh(false); });
})();
