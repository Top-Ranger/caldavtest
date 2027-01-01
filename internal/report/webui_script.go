package report

const webUIScript = `
(function () {
  "use strict";

  const root = document.getElementById("results-app");
  if (!root) {
    return;
  }

  const filter = document.getElementById("status-filter");
  const tbody = document.getElementById("result-rows");
  const table = document.getElementById("results-table");
  const empty = document.getElementById("empty-results");
  const noMatches = document.getElementById("no-matches");
  const state = document.getElementById("run-state");
  let finished = root.dataset.finished === "true";
  let resultCount = tbody.rows.length;
  let cleanupSignature = "";

  function setText(id, value) {
    const node = document.getElementById(id);
    const text = String(value);
    if (node && node.textContent !== text) {
      node.textContent = text;
    }
  }

  function setWidth(id, value) {
    const node = document.getElementById(id);
    const width = String(value) + "%";
    if (node && node.style.width !== width) {
      node.style.width = width;
    }
  }

  function makeElement(tag, className, text) {
    const node = document.createElement(tag);
    if (className) {
      node.className = className;
    }
    if (text !== undefined) {
      node.textContent = text;
    }
    return node;
  }

  function buildRow(item) {
    const row = makeElement("tr", "result-row " + item.status);
    row.dataset.caseId = item.id;
    row.dataset.status = item.status;

    const statusCell = document.createElement("td");
    statusCell.appendChild(makeElement("span", "status " + item.status, item.status));
    row.appendChild(statusCell);
    row.appendChild(makeElement("td", "group", item.group));
    row.appendChild(makeElement("td", "case-id", item.id));

    const detailCell = makeElement("td", "detail");
    if (item.detail) {
      const details = makeElement("details", "case-detail");
      details.appendChild(makeElement("summary", "", "View details"));
      details.appendChild(makeElement("div", "detail-text", item.detail));
      detailCell.appendChild(details);
    } else {
      detailCell.appendChild(makeElement("span", "no-detail", "—"));
    }
    row.appendChild(detailCell);
    row.appendChild(makeElement("td", "duration", item.duration));
    return row;
  }

  function applyFilter() {
    const status = filter.value;
    let visible = 0;
    Array.from(tbody.rows).forEach(function (row) {
      const show = status === "" || row.dataset.status === status;
      row.hidden = !show;
      if (show) {
        visible++;
      }
    });
    table.hidden = resultCount === 0;
    empty.hidden = resultCount !== 0;
    noMatches.hidden = resultCount === 0 || visible !== 0;
    const label = status === "" ? resultCount + " recorded" : visible + " shown · " + resultCount + " recorded";
    setText("result-count", label);
  }

  function syncRows(items) {
    const existing = new Set(Array.from(tbody.rows).map(function (row) {
      return row.dataset.caseId;
    }));
    items.forEach(function (item) {
      if (!existing.has(item.id)) {
        tbody.appendChild(buildRow(item));
        existing.add(item.id);
      }
    });
    resultCount = items.length;
    applyFilter();
  }

  function syncCleanup(errors) {
    const signature = JSON.stringify(errors);
    if (signature === cleanupSignature) {
      return;
    }
    cleanupSignature = signature;
    const list = document.getElementById("cleanup-list");
    list.replaceChildren();
    errors.forEach(function (message) {
      list.appendChild(makeElement("li", "", message));
    });
    document.getElementById("cleanup-errors").hidden = errors.length === 0;
  }

  function updateRunState() {
    state.textContent = finished ? "Finished" : "Live";
    state.classList.toggle("finished", finished);
    state.classList.remove("error");
  }

  function update(data) {
    const progress = data.progress;
    setText("done-count", progress.Done);
    setText("total-count", progress.Total);
    setText("pass-count", progress.Pass);
    setText("fail-count", progress.Fail);
    setText("skip-count", progress.Skip);
    setText("error-count", progress.Error);
    setWidth("pass-bar", progress.PassPct);
    setWidth("fail-bar", progress.FailPct);
    setWidth("error-bar", progress.ErrPct);
    setWidth("skip-bar", progress.SkipPct);
    setText("progress-text", progress.Percent + "% — " + progress.Done + "/" + progress.Total + " tests · " + progress.Pass + " passed, " + progress.Fail + " failed, " + progress.Skip + " skipped, " + progress.Error + " errors · elapsed " + progress.Elapsed);
    setText("features", data.featuresText);
    setText("features-details", data.features ? JSON.stringify(data.features, null, 2) : "discovery pending");
    syncRows(data.results);
    syncCleanup(data.cleanupErrors || []);
    finished = data.finished === true;
    root.dataset.finished = String(finished);
    updateRunState();
  }

  async function refresh() {
    try {
      const response = await fetch("/results.json", {cache: "no-store"});
      if (!response.ok) {
        throw new Error("HTTP " + response.status);
      }
      update(await response.json());
    } catch (error) {
      if (!finished) {
        state.textContent = "Reconnecting";
        state.classList.add("error");
      }
    }
    if (!finished) {
      window.setTimeout(refresh, 2000);
    }
  }

  filter.addEventListener("change", applyFilter);
  applyFilter();
  updateRunState();
  if (!finished) {
    window.setTimeout(refresh, 2000);
  }
})();
`
