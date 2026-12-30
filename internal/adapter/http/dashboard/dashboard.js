"use strict";

const byID = (id) => document.getElementById(id);
const agentNames = {
  antigravity: "Antigravity",
  claude: "Claude Code",
  codex: "Codex",
  copilot: "GitHub Copilot",
  cursor: "Cursor",
  "gemini-cli": "Gemini CLI",
  opencode: "OpenCode",
};
const alternateAgents = {
  antigravity: "codex",
  claude: "cursor",
  codex: "antigravity",
  copilot: "claude",
  cursor: "claude",
  "gemini-cli": "codex",
  opencode: "claude",
};
let providersLoaded = false;

function populateProviderSelects(providers) {
  const target = byID("target");
  const historySelect = byID("history-agent");
  const prevTarget = target.value;
  const prevHistory = historySelect.value;

  for (const p of providers) {
    agentNames[p.id] = p.display_name || p.id;
    if (p.default_alternate) alternateAgents[p.id] = p.default_alternate;
  }

  target.replaceChildren();
  const placeholder = document.createElement("option");
  placeholder.value = "";
  placeholder.disabled = true;
  placeholder.selected = !prevTarget;
  placeholder.textContent = "Waiting for active session";
  target.append(placeholder);

  historySelect.replaceChildren();
  const allOption = document.createElement("option");
  allOption.value = "";
  allOption.textContent = "All agents";
  historySelect.append(allOption);

  for (const p of providers) {
    const label = p.display_name || p.id;
    const tOpt = document.createElement("option");
    tOpt.value = p.id;
    tOpt.textContent = label;
    target.append(tOpt);

    const hOpt = document.createElement("option");
    hOpt.value = p.id;
    hOpt.textContent = label;
    historySelect.append(hOpt);
  }
  if (prevTarget) target.value = prevTarget;
  if (prevHistory) historySelect.value = prevHistory;
}

async function loadProviders() {
  try {
    const providers = await request("/api/providers");
    if (Array.isArray(providers) && providers.length) {
      populateProviderSelects(providers);
      providersLoaded = true;
    }
  } catch {
    if (!providersLoaded) {
      populateProviderSelects(
        Object.entries(agentNames).map(([id, display_name]) => ({ id, display_name, default_alternate: alternateAgents[id] }))
      );
    }
  }
}
const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
const numberFormat = new Intl.NumberFormat();
const preview = byID("preview");
let session = null;
let refreshing = false;
let generating = false;
let opening = false;
let saving = false;
let handoffResult = null;
const manualHandoffChoices = new Set();

function applyHandoffSettings(settings) {
  if (!session) return;
  if (!manualHandoffChoices.has("target")) byID("target").value = settings.target_agent ?? alternateAgents[session.harness] ?? "codex";
  if (!manualHandoffChoices.has("workflow")) byID("workflow").value = settings.workflow ?? "general";
  if (!manualHandoffChoices.has("diff")) byID("diff").checked = settings.include_diff ?? true;
}

function showDate(value) {
  const date = new Date(value);
  return value && Number.isFinite(date.getTime()) ? dateFormat.format(date) : "Unavailable";
}

function connection(state, label) {
  const indicator = byID("connection");
  indicator.dataset.state = state;
  indicator.textContent = label;
}

function notice(message) {
  const note = byID("status-note");
  note.textContent = message;
  note.hidden = !message;
}

function renderQuota(list, limits) {
  if (!limits.length) {
    const label = document.createElement("p");
    label.className = "muted";
    label.textContent = "Quota unavailable";
    list.append(label);
    return;
  }
  for (const limit of limits) {
    const item = document.createElement("div");
    item.className = "quota-item";
    const label = document.createElement("strong");
    label.textContent = [limit.bucket, limit.window, limit.window_minutes && limit.window_minutes + " min"]
      .filter(Boolean).join(" · ") + " · " + limit.used_percent.toFixed(1) + "% used";
    const meter = document.createElement("progress");
    meter.max = 100;
    meter.value = Math.max(0, Math.min(limit.used_percent, 100));
    meter.setAttribute("aria-label", label.textContent);
    const timing = document.createElement("p");
    timing.className = "muted";
    const reset = limit.resets_at;
    const resetText = reset && new Date(reset).getTime() <= Date.now() ? "Reset passed. Awaiting fresh data." :
      reset ? "Resets " + showDate(reset) + "." : "Reset time unavailable.";
    timing.textContent = "Observed " + showDate(limit.observed_at) + ". " + resetText;
    item.append(label, meter, timing);
    list.append(item);
  }
}

function renderAgents(agents) {
  const list = byID("agent-list");
  list.replaceChildren();
  const note = byID("agent-note");
  note.textContent = agents.length ? "" : "Agent status unavailable.";
  for (const agent of agents) {
    const row = document.createElement("li");
    const heading = document.createElement("strong");
    heading.textContent = (agentNames[agent.harness] ?? agent.harness) + (agent.active ? " · Active" : "");
    const state = document.createElement("p");
    state.className = "muted";
    state.textContent = {
      matched: "Last active " + showDate(agent.last_active),
      no_session: "No matching session",
      scan_unavailable: "Scan unavailable",
    }[agent.result] ?? "Scan result unavailable";
    const quota = document.createElement("div");
    quota.className = "quota";
    renderQuota(quota, agent.usage_limits ?? []);
    row.append(heading, state, quota);
    list.append(row);
  }
}

function renderStatus(status = {}) {
  session = status.active_session ?? null;
  const target = byID("target");
  if (session && !target.value) {
    target.value = alternateAgents[session.harness] ?? "codex";
    target.disabled = false;
  }
  if (status.workspace || session?.workspace) byID("workspace").textContent = status.workspace || session.workspace;
  byID("agent").textContent = session ? (agentNames[session.harness] ?? session.harness) : "No active session";
  byID("branch").textContent = status.git_branch || "Unavailable";
  byID("activity").textContent = showDate(session?.last_active);
  byID("files").textContent = Number.isInteger(status.dirty_count) ? numberFormat.format(status.dirty_count) : "Unavailable";
  byID("tokens").textContent = session?.token_burn_known ? numberFormat.format(session.token_burn) : "Unavailable";
  byID("cost").textContent = session?.cost_est_usd > 0 ? "~$" + session.cost_est_usd.toFixed(3) + " USD" : "Unavailable";
  renderAgents(status.agents ?? []);
  byID("generate").disabled = !session || generating || opening;
}

async function request(path, options) {
  const response = await fetch(path, { signal: AbortSignal.timeout(12000), ...options });
  if (!response.ok) {
    const body = await response.json().catch(() => ({}));
    const error = new Error(body.error || "HTTP " + response.status);
    error.status = response.status;
    throw error;
  }
  return response.json();
}

async function refresh() {
  if (refreshing) return;
  refreshing = true;
  byID("refresh").disabled = true;
  try {
    const health = await request("/health");
    byID("workspace").textContent = health.workspace;
    connection("online", "Daemon connected");
    const [status, settings] = await Promise.all([
      request("/api/status"),
      request("/api/settings").catch(() => null),
      providersLoaded ? Promise.resolve() : loadProviders(),
    ]);
    renderStatus(status);
    if (!generating && settings) applyHandoffSettings(settings);
    if (session) {
      notice("");
    } else if (status.agents?.some((agent) => agent.result === "scan_unavailable")) {
      notice("No matching session found in the completed scans. Some agents could not be checked.");
    } else {
      notice("No matching session found. Start a supported agent in this workspace, then refresh.");
    }
  } catch (error) {
    renderStatus();
    if (error.status === 404) {
      notice("No matching session found. Start a supported agent in this workspace, then refresh.");
    } else if (error.status) {
      notice("Could not load workspace status. " + error.message);
    } else {
      connection("offline", "Daemon disconnected");
      notice("Could not reach Handuff. Start the daemon again or refresh to reconnect.");
    }
    if (byID("workspace").textContent === "Resolving workspace…") {
      byID("workspace").textContent = "Workspace unavailable";
    }
  } finally {
    refreshing = false;
    byID("refresh").disabled = false;
  }
}

byID("refresh").addEventListener("click", refresh);
const events = new EventSource("/api/events");
events.onopen = refresh;
events.onmessage = refresh;
events.onerror = () => connection("offline", "Live updates disconnected");
window.setInterval(refresh, 15000);
refresh();
loadCheckpoints();

byID("handoff").addEventListener("change", (event) => {
  manualHandoffChoices.add(event.target.id);
  handoffResult = null;
  byID("save-brief").disabled = true;
  preview.value = "";
  byID("copy").disabled = true;
  byID("handoff-note").textContent = "";
});

byID("handoff").addEventListener("submit", async (event) => {
  event.preventDefault();
  if (!session || generating || opening) return;
  generating = true;
  handoffResult = null;
  byID("save-brief").disabled = true;
  const target = byID("target");
  const diff = byID("diff");
  const workflow = byID("workflow");
  const note = byID("handoff-note");
  target.disabled = workflow.disabled = diff.disabled = byID("generate").disabled = byID("copy").disabled = true;
  preview.value = "";
  note.textContent = "Generating preview…";
  try {
    const settings = await request("/api/settings");
    if (!session) throw new Error("The active session is unavailable.");
    applyHandoffSettings(settings);
    const result = await request("/api/handoff", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ workspace_dir: session.workspace, target_agent: target.value, include_diff: diff.checked, workflow: workflow.value }),
    });
    preview.value = result.brief_markdown;
    handoffResult = result;
    byID("save-brief").disabled = saving || !preview.value;
    byID("copy").disabled = !preview.value;
    const source = agentNames[result.source_harness] ?? result.source_harness;
    note.textContent = "Source: " + source + " · Estimated brief tokens: " + numberFormat.format(result.token_estimate);
  } catch (error) {
    note.textContent = "Could not generate the brief. " + error.message;
  } finally {
    generating = false;
    target.disabled = workflow.disabled = diff.disabled = false;
    byID("generate").disabled = !session;
  }
});

function checkpointDetails(item) {
  return [item.branch || "Branch unavailable", item.commit?.slice(0, 12) || "Commit unavailable",
    showDate(item.captured_at)].join(" · ");
}

async function loadCheckpoints() {
  const list = byID("checkpoint-list");
  const note = byID("checkpoint-note");
  try {
    const items = await request("/api/checkpoints");
    list.replaceChildren();
    for (const item of items) {
      const row = document.createElement("li");
      const details = document.createElement("div");
      const name = document.createElement("strong");
      name.textContent = item.name;
      const meta = document.createElement("p");
      meta.className = "muted";
      meta.textContent = checkpointDetails(item);
      details.append(name, meta);
      const open = document.createElement("button");
      open.type = "button";
      open.className = "secondary";
      open.textContent = "Open";
      open.setAttribute("aria-label", "Open checkpoint " + item.name);
      open.addEventListener("click", () => openCheckpoint(item.id));
      row.append(details, open);
      list.append(row);
    }
    note.textContent = items.length ? "" : "No checkpoints saved for this workspace.";
    return true;
  } catch (error) {
    note.textContent = "Could not load checkpoints. " + error.message;
    return false;
  }
}

async function openCheckpoint(id) {
  if (generating || opening || saving) return;
  opening = true;
  byID("generate").disabled = true;
  const note = byID("checkpoint-note");
  try {
    const item = await request("/api/checkpoints/" + encodeURIComponent(id));
    handoffResult = null;
    byID("save-brief").disabled = true;
    preview.value = item.brief_markdown;
    byID("copy").disabled = !preview.value;
    const revision = {
      changed: "The current Git branch or commit differs from this checkpoint.",
      unchanged: "The current Git branch and commit match this checkpoint.",
      unavailable: "Could not compare the current Git revision with this checkpoint.",
    }[item.revision_status];
    note.textContent = "";
    byID("handoff-note").textContent = item.name + " · " + checkpointDetails(item) + ". " + revision;
    preview.focus();
  } catch (error) {
    note.textContent = "Could not open the checkpoint. " + error.message;
  } finally {
    opening = false;
    byID("generate").disabled = !session || generating;
  }
}

byID("save-checkpoint").addEventListener("submit", async (event) => {
  event.preventDefault();
  if (!handoffResult || saving || opening) return;
  const input = byID("checkpoint-name");
  const note = byID("checkpoint-note");
  const name = input.value.trim();
  if (!name) {
    input.focus();
    return;
  }
  saving = true;
  byID("save-brief").disabled = true;
  try {
    const saved = await request("/api/checkpoints", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name, handoff: handoffResult }),
    });
    input.value = "";
    const loaded = await loadCheckpoints();
    note.textContent = "Saved “" + saved.name + "”." + (loaded ? "" : " Reload the page to refresh the list.");
  } catch (error) {
    note.textContent = "Could not save the checkpoint. " + error.message;
  } finally {
    saving = false;
    byID("save-brief").disabled = !handoffResult;
  }
});

byID("copy").addEventListener("click", async () => {
  const note = byID("handoff-note");
  try {
    await navigator.clipboard.writeText(preview.value);
    note.textContent = "Brief copied to clipboard.";
  } catch {
    preview.focus();
    preview.select();
    note.textContent = "Brief selected. Use your keyboard shortcut to copy it.";
  }
});

const historyAgent = byID("history-agent");
const historyMore = byID("history-more");
let historyPage = null;
let loadingHistory = false;

async function loadHistory(older = false) {
  if (loadingHistory || (older && !historyPage?.next_before_id)) return;
  loadingHistory = true;
  const refresh = byID("history-refresh");
  refresh.disabled = historyMore.disabled = historyAgent.disabled = true;
  const info = byID("history-info");
  const coverage = byID("history-coverage");
  const list = byID("history-list");
  try {
    const query = new URLSearchParams({ agent: historyAgent.value });
    if (older) {
      query.set("from", historyPage.from);
      query.set("to", historyPage.to);
      query.set("before_id", historyPage.next_before_id);
    }
    historyPage = await request("/api/usage/history?" + query);
    if (!older) list.replaceChildren();
    coverage.textContent = (historyPage.recording ? "Recording enabled." : "Recording paused. Start with handuff serve --record-usage to collect new readings.") +
      (historyPage.started_at ? " Collection began " + showDate(historyPage.started_at) + "." : "") +
      (historyPage.last_success_at ? " Last successful scan " + showDate(historyPage.last_success_at) + "." : "");
    const money = (value) => value == null ? "Unavailable" : "$" + value.toFixed(3) + " USD";
    byID("history-estimate").textContent = money(historyPage.api_equivalent_estimated_usd);
    byID("history-charges").textContent = money(historyPage.actual_charges_usd);
    info.textContent = historyPage.observations.length
      ? "Last seven days. Token counts are cumulative per session. Missing metrics have no reading."
      : "No readings in this range. Missing metrics have no reading.";
    for (const reading of historyPage.observations) {
      const item = document.createElement("li");
      const detail = document.createElement("div");
      const title = document.createElement("strong");
      const agent = agentNames[reading.harness] ?? reading.harness;
      const value = reading.kind === "session_tokens"
        ? numberFormat.format(reading.tokens) + " session tokens" + (reading.baseline ? " · baseline" : "")
        : reading.quota.bucket + " · " + reading.quota.window + " · " + reading.quota.used_percent.toFixed(1) + "% quota used";
      title.textContent = agent + " · " + value;
      const meta = document.createElement("p");
      meta.className = "muted";
      meta.textContent = [reading.session_id, reading.source.replaceAll("_", " "), "Collected " + showDate(reading.observed_at),
        reading.source_at && "Source " + showDate(reading.source_at),
        reading.quota?.resets_at && "Reset " + showDate(reading.quota.resets_at)].filter(Boolean).join(" · ");
      detail.append(title, meta);
      item.append(detail);
      list.append(item);
    }
    historyMore.hidden = !historyPage.next_before_id;
  } catch (error) {
    if (!older) {
      historyPage = null;
      list.replaceChildren();
      historyMore.hidden = true;
      coverage.textContent = "";
      byID("history-estimate").textContent = "Unavailable";
      byID("history-charges").textContent = "Unavailable";
    }
    info.textContent = "Could not read usage history. " + error.message;
  } finally {
    loadingHistory = false;
    refresh.disabled = historyMore.disabled = historyAgent.disabled = false;
  }
}

byID("history-refresh").addEventListener("click", () => loadHistory());
historyAgent.addEventListener("change", () => loadHistory());
historyMore.addEventListener("click", () => loadHistory(true));
loadHistory();
