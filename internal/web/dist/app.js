const payload = document.querySelector("#payload");
const statusLine = document.querySelector("#status");
const output = document.querySelector("#output");
const exportKind = document.querySelector("#export-kind");
const healthLine = document.querySelector("#health");

let versionID = "";
let taskID = "";
let firstCandidateID = "";

function setStatus(value) {
  statusLine.textContent = value;
}

function show(value) {
  output.textContent = JSON.stringify(value, null, 2);
}

async function refreshHealth() {
  try {
    const data = await request("/api/v1/health");
    const summary = data.summary || {};
    healthLine.textContent = `版本 ${summary.observation_versions || 0} · 任务 ${summary.tasks || 0} · 事件 ${summary.operation_events || 0}`;
  } catch (error) {
    healthLine.textContent = "后端状态不可用";
  }
}

function demoObservation() {
  const channels = 16;
  const samples = 128;
  const frequencies = Array.from({ length: channels }, (_, i) => 400 + i);
  const matrix = Array.from({ length: channels }, (_, c) =>
    Array.from({ length: samples }, (_, s) => ((s + c) % 5) - 2)
  );
  matrix[15][40] = 90;
  return {
    observed_at: "2026-08-26T00:00:00Z",
    sample_interval_us: 1000,
    frequencies_mhz: frequencies,
    beams: [{ id: "beam-a", power_matrix: matrix }],
    search_parameters: {
      dm_min: 0,
      dm_max: 0,
      dm_step: 1,
      snr_threshold: 5,
      widths: [1],
      max_bad_channel_ratio: 0.5,
      coincidence_beam_threshold: 2
    }
  };
}

async function request(path, options = {}) {
  const response = await fetch(path, {
    ...options,
    headers: { "Content-Type": "application/json", ...(options.headers || {}) }
  });
  const data = await response.json();
  if (!response.ok) {
    throw new Error(JSON.stringify(data));
  }
  return data;
}

document.querySelector("#load-demo")?.addEventListener("click", () => {
  payload.value = JSON.stringify(demoObservation(), null, 2);
  setStatus("样例已载入");
});

document.querySelector("#import")?.addEventListener("click", async () => {
  const data = await request("/api/v1/observations", { method: "POST", body: payload.value });
  versionID = data.version_id;
  setStatus(`已导入 ${versionID}`);
  show(data);
  await refreshHealth();
});

document.querySelector("#create")?.addEventListener("click", async () => {
  const data = await request("/api/v1/search-tasks", {
    method: "POST",
    headers: { "Idempotency-Key": versionID || "demo" },
    body: JSON.stringify({ version_id: versionID })
  });
  taskID = data.task_id;
  const candidates = await request(`/api/v1/search-tasks/${taskID}/candidates`);
  firstCandidateID = ((candidates.ordered_candidates || [])[0] || {}).candidate_id;
  setStatus(`任务 ${taskID}`);
  show(candidates);
  await refreshHealth();
});

document.querySelector("#cancel")?.addEventListener("click", async () => {
  show(await request(`/api/v1/search-tasks/${taskID}/cancel`, { method: "POST" }));
});

document.querySelector("#review")?.addEventListener("click", async () => {
  show(await request(`/api/v1/search-tasks/${taskID}/reviews`, {
    method: "POST",
    body: JSON.stringify({
      event_id: "frontend-review-1",
      candidate_id: firstCandidateID,
      verdict: "retained",
      reason_code: "visible_pulse",
      evidence_digest: "frontend-demo"
    })
  }));
  await refreshHealth();
});

document.querySelector("#export")?.addEventListener("click", () => {
  window.location.href = `/api/v1/search-tasks/${taskID}/export?kind=${exportKind.value}`;
});

payload.value = JSON.stringify(demoObservation(), null, 2);
refreshHealth();
