(function () {
  "use strict";
  var API = window.PlatformAPI;
  var user = API.user();
  var token = API.token();
  var content = document.getElementById("adminContent");
  var categories = [];
  var activeTab = "games";
  var currentGameId = null;
  var searchTimer = null;

  var ADMIN_ROLES = ["SUPER_ADMIN", "GAME_ADMIN", "GAME_REVIEWER", "ANALYST"];
  var EDITOR_ROLES = ["SUPER_ADMIN", "GAME_ADMIN"];
  var REVIEW_ROLES = ["SUPER_ADMIN", "GAME_ADMIN", "GAME_REVIEWER"];
  var STANDARD_EVENTS = ["game_completed", "level_completed", "score_submitted", "game_start", "game_failed", "game_exit"];

  if (!token || !user) {
    window.location.replace(API.loginUrl("/admin"));
    return;
  }
  if (ADMIN_ROLES.indexOf(user.role) < 0) {
    content.innerHTML = '<div class="panel"><h2>Admin access required</h2><p class="muted">Your account does not have an admin role.</p><a class="btn" href="/">Back to catalogue</a></div>';
    return;
  }

  document.getElementById("adminUser").textContent = user.displayName + " · " + user.role;
  document.getElementById("logout").addEventListener("click", function () {
    API.clearAuth();
    window.location.href = "/";
  });

  function canEdit() { return EDITOR_ROLES.indexOf(user.role) >= 0; }
  function canReview() { return REVIEW_ROLES.indexOf(user.role) >= 0; }

  function toast(message, isError) {
    var el = document.getElementById("toast");
    el.textContent = message;
    el.className = "toast show" + (isError ? " error" : "");
    clearTimeout(toast._timer);
    toast._timer = setTimeout(function () { el.className = "toast"; }, 4200);
  }

  function openModal(html) {
    var backdrop = document.getElementById("modalBackdrop");
    document.getElementById("modal").innerHTML = html;
    backdrop.classList.add("open");
    return document.getElementById("modal");
  }
  function closeModal() {
    document.getElementById("modalBackdrop").classList.remove("open");
    document.getElementById("modal").innerHTML = "";
  }
  document.getElementById("modalBackdrop").addEventListener("click", function (e) {
    if (e.target === this) closeModal();
  });

  function showError(err) {
    toast(err.message || "Request failed.", true);
  }

  function shortId(id) { return id ? String(id).slice(0, 8) + "…" : "—"; }

  function slugify(value) {
    return String(value || "").toLowerCase().trim()
      .replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 64);
  }

  function categoryOptions(selected) {
    return '<option value="">Uncategorised</option>' + categories.map(function (c) {
      return '<option value="' + API.esc(c.id) + '"' + (c.id === selected ? " selected" : "") + ">" + API.esc(c.name) + "</option>";
    }).join("");
  }

  function setActiveTab(tab) {
    activeTab = tab;
    document.querySelectorAll(".admin-side .tab").forEach(function (btn) {
      btn.classList.toggle("active", btn.getAttribute("data-tab") === tab);
    });
  }

  document.querySelectorAll(".admin-side .tab").forEach(function (btn) {
    btn.addEventListener("click", function () {
      setActiveTab(btn.getAttribute("data-tab"));
      renderTab();
    });
  });

  function renderTab() {
    currentGameId = null;
    if (activeTab === "games") renderGames();
    else if (activeTab === "sessions") renderSessions();
    else if (activeTab === "events") renderEvents();
    else if (activeTab === "awards") renderAwards();
    else renderAudit();
  }

  /* ------------------------------- Games ------------------------------- */

  async function renderGames() {
    setActiveTab("games");
    content.innerHTML =
      '<div class="panel"><div class="panel-head"><h2>Games</h2><div class="actions">' +
      (canEdit() ? '<button class="btn primary" id="registerGame">Register game</button>' : "") +
      '</div></div><div class="toolbar" style="margin-top:0">' +
      '<input type="text" id="gameSearch" placeholder="Search games…" style="max-width:320px">' +
      '<select id="gameStatus" style="max-width:210px"><option value="">All statuses</option>' +
      ["DRAFT", "UPLOADED", "VALIDATING", "REJECTED", "CONFIGURATION", "REVIEW", "PUBLISHED", "UNPUBLISHED", "ARCHIVED"]
        .map(function (s) { return '<option value="' + s + '">' + s + "</option>"; }).join("") +
      "</select></div><div id=\"gamesTable\"><div class=\"loading\">Loading games…</div></div></div>";

    var registerBtn = document.getElementById("registerGame");
    if (registerBtn) registerBtn.addEventListener("click", registerGameModal);

    document.getElementById("gameSearch").addEventListener("input", function (e) {
      clearTimeout(searchTimer);
      var value = e.target.value;
      searchTimer = setTimeout(function () { loadGames(value.trim(), document.getElementById("gameStatus").value); }, 250);
    });
    document.getElementById("gameStatus").addEventListener("change", function (e) {
      loadGames(document.getElementById("gameSearch").value.trim(), e.target.value);
    });
    loadGames("", "");
  }

  async function loadGames(q, status) {
    var table = document.getElementById("gamesTable");
    if (!table) return;
    var params = new URLSearchParams({ limit: "100" });
    if (q) params.set("q", q);
    if (status) params.set("status", status);
    try {
      var data = await API.request("/admin/games?" + params.toString());
      if (!data.items.length) {
        table.innerHTML = '<div class="empty-state">No games match this filter. Register the first one.</div>';
        return;
      }
      table.innerHTML = '<div class="table-wrap"><table class="data"><thead><tr>' +
        "<th>Game</th><th>Status</th><th>Points</th><th>Featured</th><th>Updated</th><th></th>" +
        "</tr></thead><tbody>" + data.items.map(function (g) {
          return "<tr><td><strong>" + API.esc(g.name) + '</strong><div class="muted small mono">/' + API.esc(g.slug) + "</div></td>" +
            "<td>" + API.badge(g.status) + "</td>" +
            "<td>" + (g.pointsEnabled ? "● Enabled" : '<span class="muted">Off</span>') + "</td>" +
            "<td>" + (g.isFeatured ? "★" : '<span class="muted">—</span>') + "</td>" +
            "<td class=\"muted\">" + API.formatDate(g.updatedAt) + "</td>" +
            '<td class="actions"><button class="btn small" data-open-game="' + API.esc(g.id) + '">Open</button></td></tr>';
        }).join("") + "</tbody></table></div>";

      table.querySelectorAll("[data-open-game]").forEach(function (btn) {
        btn.addEventListener("click", function () { openGame(btn.getAttribute("data-open-game")); });
      });
    } catch (e) {
      table.innerHTML = '<div class="empty-state">' + API.esc(e.message) + "</div>";
    }
  }

  function registerGameModal() {
    var modal = openModal(
      '<div class="panel-head"><h2>Register a game</h2></div>' +
      '<div class="form-error" id="regError"></div>' +
      '<form id="registerForm">' +
      '<div class="field-row"><div class="field"><label>Name</label><input id="regName" required maxlength="120" placeholder="Doodle Jump"></div>' +
      '<div class="field"><label>Slug</label><input id="regSlug" required placeholder="doodle-jump"></div></div>' +
      '<div class="field"><label>Short description</label><input id="regShort" maxlength="300" placeholder="One line shown on the catalogue card"></div>' +
      '<div class="field"><label>Description</label><textarea id="regDesc" placeholder="Full game description"></textarea></div>' +
      '<div class="field-row"><div class="field"><label>Category</label><select id="regCategory">' + categoryOptions("") + "</select></div>" +
      '<div class="field"><label>Orientation</label><select id="regOrientation"><option value="either">Either</option><option value="landscape">Landscape</option><option value="portrait">Portrait</option></select></div></div>' +
      '<div class="field"><label>Instructions / controls</label><textarea id="regInstructions" placeholder="Arrow keys to move, space to jump"></textarea></div>' +
      '<div class="field-row"><div class="field"><label>Thumbnail URL (optional)</label><input id="regThumb" type="text" placeholder="https://… or /assets/thumbnails/…"></div>' +
      '<div class="field"><label>Tags (comma separated)</label><input id="regTags" placeholder="arcade, jumping"></div></div>' +
      '<div class="checkbox"><input type="checkbox" id="regFeatured"><label for="regFeatured" style="margin:0">Feature on the catalogue</label></div>' +
      '<div class="modal-actions"><button type="button" class="btn ghost" id="cancelReg">Cancel</button>' +
      '<button type="submit" class="btn primary" id="submitReg">Create draft</button></div></form>'
    );

    var nameInput = document.getElementById("regName");
    var slugInput = document.getElementById("regSlug");
    var slugTouched = false;
    slugInput.addEventListener("input", function () { slugTouched = true; });
    nameInput.addEventListener("input", function () {
      if (!slugTouched) slugInput.value = slugify(nameInput.value);
    });
    document.getElementById("cancelReg").addEventListener("click", closeModal);

    document.getElementById("registerForm").addEventListener("submit", async function (e) {
      e.preventDefault();
      var errBox = document.getElementById("regError");
      errBox.classList.remove("show");
      var btn = document.getElementById("submitReg");
      btn.disabled = true;
      try {
        var created = await API.request("/admin/games", {
          method: "POST",
          body: {
            name: nameInput.value.trim(),
            slug: slugInput.value.trim(),
            shortDescription: document.getElementById("regShort").value.trim(),
            description: document.getElementById("regDesc").value.trim(),
            categoryId: document.getElementById("regCategory").value || null,
            orientation: document.getElementById("regOrientation").value,
            instructions: document.getElementById("regInstructions").value.trim(),
            thumbnailUrl: document.getElementById("regThumb").value.trim(),
            tags: document.getElementById("regTags").value.split(",").map(function (t) { return t.trim(); }).filter(Boolean),
            isFeatured: document.getElementById("regFeatured").checked
          }
        });
        closeModal();
        toast("Game created. Upload a bundle next.");
        openGame(created.id);
      } catch (err) {
        errBox.textContent = err.message;
        errBox.classList.add("show");
        btn.disabled = false;
      }
    });
    if (modal) nameInput.focus();
  }

  async function openGame(id) {
    currentGameId = id;
    content.innerHTML = '<div class="loading">Loading game…</div>';
    try {
      var results = await Promise.all([
        API.request("/admin/games/" + encodeURIComponent(id)),
        API.request("/admin/games/" + encodeURIComponent(id) + "/versions"),
        API.request("/admin/games/" + encodeURIComponent(id) + "/points-policy")
      ]);
      renderGameDetail(results[0], results[1].items || [], results[2]);
    } catch (e) {
      content.innerHTML = '<div class="panel"><p>' + API.esc(e.message) + '</p><button class="btn" id="backToGames">Back</button></div>';
      document.getElementById("backToGames").addEventListener("click", renderGames);
    }
  }

  function lifecycleButtons(game) {
    var html = "";
    if (canEdit() && game.status === "CONFIGURATION") {
      html += '<button class="btn small" data-action="submit-review">Submit for review</button>';
    }
    if (canReview() && ["REVIEW", "UNPUBLISHED"].indexOf(game.status) >= 0) {
      html += '<button class="btn small primary" data-action="publish">' + (game.status === "UNPUBLISHED" ? "Re-publish" : "Publish") + "</button>";
    }
    if (canReview() && game.status === "PUBLISHED") {
      html += '<button class="btn small danger" data-action="unpublish">Unpublish</button>';
    }
    if (canReview() && game.status !== "ARCHIVED") {
      html += '<button class="btn small danger" data-action="archive">Archive</button>';
    }
    return html;
  }

  function renderGameDetail(game, versions, policyResp) {
    var readyVersion = versions.filter(function (v) { return v.status === "READY"; })[0];
    var policy = policyResp.policy;
    var cfg = policy ? policy.configuration : { enabled: false, policyVersion: 0, eventMappings: [] };
    if (!cfg.eventMappings) cfg.eventMappings = [];

    content.innerHTML =
      '<div class="panel"><div class="panel-head">' +
      '<div><button class="btn small ghost" id="backToGames">← Games</button>' +
      '<h2 style="margin-top:0.6rem">' + API.esc(game.name) + " " + API.badge(game.status) + "</h2>" +
      '<div class="muted small mono">/' + API.esc(game.slug) + "</div></div>" +
      '<div class="actions">' +
      (readyVersion && canEdit() ? '<button class="btn small" id="previewGame">Preview</button>' : "") +
      lifecycleButtons(game) + "</div></div>" +
      '<form id="gameMetaForm"><div class="detail-grid">' +
      '<div class="field"><label>Name</label><input id="g-name" value="' + API.esc(game.name) + '" required maxlength="120"></div>' +
      '<div class="field"><label>Slug</label><input id="g-slug" value="' + API.esc(game.slug) + '" required></div>' +
      '<div class="field"><label>Category</label><select id="g-category">' + categoryOptions(game.categoryId) + "</select></div>" +
      '<div class="field"><label>Orientation</label><select id="g-orientation">' +
      ["either", "landscape", "portrait"].map(function (o) {
        return '<option value="' + o + '"' + (game.orientation === o ? " selected" : "") + ">" + o + "</option>";
      }).join("") + "</select></div>" +
      '<div class="field full"><label>Short description</label><input id="g-short" maxlength="300" value="' + API.esc(game.shortDescription) + '"></div>' +
      '<div class="field full"><label>Description</label><textarea id="g-desc">' + API.esc(game.description) + "</textarea></div>" +
      '<div class="field full"><label>Instructions / controls</label><textarea id="g-instructions">' + API.esc(game.instructions) + "</textarea></div>" +
      '<div class="field"><label>Thumbnail URL</label><input id="g-thumb" value="' + API.esc(game.thumbnailUrl) + '"></div>' +
      '<div class="field"><label>Developer / attribution</label><input id="g-developer" value="' + API.esc(game.developer) + '"></div>' +
      '<div class="field"><label>Tags (comma separated)</label><input id="g-tags" value="' + API.esc((game.tags || []).join(", ")) + '"></div>' +
      '<div class="field"><label>Sort order</label><input id="g-sort" type="number" value="' + (game.sortOrder || 0) + '"></div>' +
      '<div class="checkbox full"><input type="checkbox" id="g-featured"' + (game.isFeatured ? " checked" : "") + '><label for="g-featured" style="margin:0">Featured</label></div>' +
      "</div>" +
      (canEdit() ? '<div class="modal-actions" style="justify-content:flex-start"><button class="btn primary" type="submit" id="saveMeta">Save metadata</button></div>' : "") +
      "</form></div>" +

      '<div class="panel"><div class="panel-head"><h2>Versions &amp; bundle</h2>' +
      '<div class="actions">' + (canEdit() ? '<button class="btn small" id="validateVersion"' + (versions.length ? "" : " disabled") + '>Re-validate latest</button>' : "") +
      "</div></div>" +
      (canEdit() && ["DRAFT", "UPLOADED", "REJECTED", "CONFIGURATION", "UNPUBLISHED"].indexOf(game.status) >= 0
        ? '<div class="field"><label>Upload a prebuilt static ZIP with game-manifest.json at its root</label>' +
        '<div style="display:flex;gap:0.6rem;flex-wrap:wrap"><input type="file" id="bundleFile" accept=".zip" style="max-width:360px">' +
        '<button class="btn small primary" id="uploadBundle">Upload bundle</button></div>' +
        '<p class="form-note">Invalid bundles are rejected and never published. Unpublish a live game before uploading a replacement version.</p></div>' : "") +
      '<div id="versionsArea">' + renderVersionsTable(versions) + "</div></div>" +

      '<div class="panel"><div class="panel-head"><h2>Points policy</h2>' +
      '<div class="actions"><button class="btn small" id="addMapping"' + (canEdit() ? "" : " disabled") + ">Add event mapping</button>" +
      '<button class="btn small primary" id="savePolicy"' + (canEdit() ? "" : " disabled") + ">Save policy version</button></div></div>" +
      '<div class="warn-box">Client-reported scores can be manipulated. This policy only decides which events are eligible for evaluation; it does not make rewards cheat-proof and it never sets point amounts. The Points Engine calculates points.</div>' +
      '<div class="checkbox" style="margin-bottom:0.9rem"><input type="checkbox" id="policyEnabled"' + (cfg.enabled ? " checked" : "") + '><label for="policyEnabled" style="margin:0">Points enabled for this game</label></div>' +
      '<datalist id="eventTypeList">' + STANDARD_EVENTS.map(function (e) { return '<option value="' + e + '">'; }).join("") + "</datalist>" +
      '<div id="policyRows">' + cfg.eventMappings.map(function (m) { return policyRow(m); }).join("") + "</div>" +
      '<p class="form-note">' + (policy ? "Active policy version " + policy.version + " · effective " + API.formatDate(policy.effectiveAt) : "No active policy yet.") + "</p></div>";

    document.getElementById("backToGames").addEventListener("click", renderGames);
    if (readyVersion && canEdit()) {
      document.getElementById("previewGame").addEventListener("click", function () {
        window.open("/preview?gameId=" + encodeURIComponent(game.id), "_blank", "noopener");
      });
    }
    if (canEdit()) {
      document.getElementById("gameMetaForm").addEventListener("submit", async function (e) {
        e.preventDefault();
        var btn = document.getElementById("saveMeta");
        btn.disabled = true;
        try {
          await API.request("/admin/games/" + game.id, {
            method: "PATCH",
            body: {
              name: document.getElementById("g-name").value.trim(),
              slug: document.getElementById("g-slug").value.trim(),
              categoryId: document.getElementById("g-category").value || "",
              orientation: document.getElementById("g-orientation").value,
              shortDescription: document.getElementById("g-short").value.trim(),
              description: document.getElementById("g-desc").value.trim(),
              instructions: document.getElementById("g-instructions").value.trim(),
              thumbnailUrl: document.getElementById("g-thumb").value.trim(),
              developer: document.getElementById("g-developer").value.trim(),
              tags: document.getElementById("g-tags").value.split(",").map(function (t) { return t.trim(); }).filter(Boolean),
              sortOrder: parseInt(document.getElementById("g-sort").value, 10) || 0,
              isFeatured: document.getElementById("g-featured").checked
            }
          });
          toast("Game metadata saved.");
          openGame(game.id);
        } catch (err) { showError(err); btn.disabled = false; }
      });
      var uploadBtn = document.getElementById("uploadBundle");
      if (uploadBtn) uploadBtn.addEventListener("click", function () { uploadBundle(game.id); });
      var validateBtn = document.getElementById("validateVersion");
      if (validateBtn) validateBtn.addEventListener("click", function () { validateLatest(game.id); });
      document.getElementById("addMapping").addEventListener("click", function () {
        document.getElementById("policyRows").insertAdjacentHTML("beforeend", policyRow({
          eventType: "", pointsAction: "", triggerMode: "per_event", maxAwardsPerSession: 0,
          requiresValidation: true, validationLevel: 1, enabled: true
        }));
        bindRemoveButtons();
      });
      document.getElementById("savePolicy").addEventListener("click", function () { savePolicy(game.id); });
    }
    document.querySelectorAll("[data-action]").forEach(function (btn) {
      btn.addEventListener("click", function () { lifecycleAction(game, btn.getAttribute("data-action")); });
    });
    bindRemoveButtons();
  }

  function renderVersionsTable(versions) {
    if (!versions.length) return '<div class="empty-state">No version uploaded yet.</div>';
    return '<div class="table-wrap"><table class="data"><thead><tr>' +
      "<th>Version</th><th>Status</th><th>SDK</th><th>Entry</th><th>Size</th><th>Checksum</th><th>Uploaded</th><th>Validation errors</th>" +
      "</tr></thead><tbody>" + versions.map(function (v) {
        return "<tr><td><strong>" + API.esc(v.version) + "</strong></td><td>" + API.badge(v.status) + "</td>" +
          "<td>" + API.esc(v.sdkVersion || "—") + "</td><td class=\"mono\">" + API.esc(v.entryPath || "—") + "</td>" +
          "<td>" + Math.round((v.sizeBytes || 0) / 1024) + " KB</td>" +
          '<td class="mono" title="' + API.esc(v.checksum) + '">' + API.esc((v.checksum || "").slice(0, 12)) + "…</td>" +
          '<td class="muted">' + API.formatDate(v.createdAt) + "</td>" +
          "<td class=\"small\">" + ((v.validationErrors || []).length ? API.esc(v.validationErrors.join("; ")) : "—") + "</td></tr>";
      }).join("") + "</tbody></table></div>";
  }

  async function uploadBundle(gameId) {
    var input = document.getElementById("bundleFile");
    if (!input.files || !input.files[0]) { toast("Choose a ZIP file first.", true); return; }
    var fd = new FormData();
    fd.append("bundle", input.files[0]);
    toast("Uploading and validating bundle…");
    try {
      var res = await fetch("/api/v1/admin/games/" + encodeURIComponent(gameId) + "/versions", {
        method: "POST",
        headers: { "Authorization": "Bearer " + API.token() },
        body: fd
      });
      var data = null;
      var text = await res.text();
      if (text) { try { data = JSON.parse(text); } catch (e) { data = null; } }
      if (!res.ok) {
        var msg = data && data.error ? data.error.message : "Upload failed (" + res.status + ")";
        if (data && data.error && data.error.details && data.error.details.length) {
          msg += ": " + data.error.details.join("; ");
        }
        throw new Error(msg);
      }
      toast("Version " + data.version + " uploaded and validated.");
      openGame(gameId);
    } catch (e) { showError(e); }
  }

  async function validateLatest(gameId) {
    try {
      var v = await API.request("/admin/games/" + gameId + "/validate", { method: "POST", body: {} });
      toast(v.status === "READY" ? "Latest version is valid." : "Validation failed: " + (v.validationErrors || []).join("; "), v.status !== "READY");
      openGame(gameId);
    } catch (e) { showError(e); }
  }

  async function lifecycleAction(game, action) {
    if (action === "archive" && !window.confirm("Archive this game? It will disappear from the catalogue.")) return;
    if (action === "unpublish" && !window.confirm("Unpublish this game? Players will no longer see it.")) return;
    try {
      await API.request("/admin/games/" + game.id + "/" + action, { method: "POST", body: {} });
      toast("Game " + action.replace("-", " ") + " completed.");
      openGame(game.id);
    } catch (e) { showError(e); }
  }

  function policyRow(m) {
    m = m || {};
    var events = STANDARD_EVENTS.slice();
    if (m.eventType && events.indexOf(m.eventType) < 0) events.push(m.eventType);
    return '<div class="policy-row">' +
      '<div><label>Event type</label><input list="eventTypeList" data-p="eventType" value="' + API.esc(m.eventType || "") + '" placeholder="level_completed">' +
      '<div class="form-note">' + (events.indexOf(m.eventType) < 0 ? 'custom or ' : "") + "standard event name</div></div>" +
      '<div><label>Points Engine action</label><input data-p="pointsAction" value="' + API.esc(m.pointsAction || "") + '" placeholder="MINI_GAME_LEVEL_COMPLETED"></div>' +
      '<div><label>Trigger</label><select data-p="triggerMode">' +
      '<option value="per_event"' + (m.triggerMode !== "once_per_session" ? " selected" : "") + ">per_event</option>" +
      '<option value="once_per_session"' + (m.triggerMode === "once_per_session" ? " selected" : "") + ">once_per_session</option></select></div>" +
      '<div><label>Max / session</label><input type="number" min="0" data-p="maxAwardsPerSession" value="' + (m.maxAwardsPerSession || 0) + '"></div>' +
      '<div><label>Validation</label><select data-p="validationLevel">' +
      [0, 1, 2, 3].map(function (l) {
        return '<option value="' + l + '"' + (String(m.validationLevel || 0) === String(l) ? " selected" : "") + ">Level " + l + "</option>";
      }).join("") + "</select></div>" +
      '<label class="small" style="display:flex;align-items:center;gap:0.3rem;padding-bottom:0.45rem"><input type="checkbox" data-p="enabled"' + (m.enabled !== false ? " checked" : "") + "> On</label>" +
      '<button type="button" class="btn small danger remove-mapping" title="Remove">×</button></div>';
  }

  function bindRemoveButtons() {
    document.querySelectorAll(".remove-mapping").forEach(function (btn) {
      btn.onclick = function () { btn.closest(".policy-row").remove(); };
    });
  }

  async function savePolicy(gameId) {
    var rows = Array.prototype.map.call(document.querySelectorAll("#policyRows .policy-row"), function (row) {
      return {
        eventType: row.querySelector('[data-p="eventType"]').value.trim(),
        pointsAction: row.querySelector('[data-p="pointsAction"]').value.trim(),
        triggerMode: row.querySelector('[data-p="triggerMode"]').value,
        maxAwardsPerSession: parseInt(row.querySelector('[data-p="maxAwardsPerSession"]').value, 10) || 0,
        validationLevel: parseInt(row.querySelector('[data-p="validationLevel"]').value, 10) || 0,
        requiresValidation: true,
        enabled: row.querySelector('[data-p="enabled"]').checked
      };
    });
    try {
      await API.request("/admin/games/" + gameId + "/points-policy", {
        method: "PUT",
        body: {
          enabled: document.getElementById("policyEnabled").checked,
          policyVersion: 0,
          eventMappings: rows
        }
      });
      toast("New points policy version saved.");
      openGame(gameId);
    } catch (e) { showError(e); }
  }

  /* ---------------------------- Reporting ------------------------------ */

  function filterBar(id, placeholder, options) {
    return '<div class="toolbar" style="margin-top:0">' +
      (placeholder ? '<input type="text" id="' + id + '" placeholder="' + placeholder + '" style="max-width:300px">' : "") +
      (options ? '<select id="' + id + 'Select" style="max-width:220px">' + options + "</select>" : "") +
      '<button class="btn small" id="refreshTab">Refresh</button></div>';
  }

  async function renderSessions() {
    setActiveTab("sessions");
    content.innerHTML = '<div class="panel"><div class="panel-head"><h2>Game sessions</h2></div>' +
      filterBar("", "", '<option value="">All statuses</option><option value="ACTIVE">ACTIVE</option><option value="COMPLETED">COMPLETED</option><option value="EXPIRED">EXPIRED</option><option value="ABANDONED">ABANDONED</option>') +
      '<div id="sessionsTable"><div class="loading">Loading sessions…</div></div></div>';
    var load = async function () {
      var status = document.getElementById("Select").value;
      var params = new URLSearchParams({ limit: "100" });
      if (status) params.set("status", status);
      try {
        var data = await API.request("/admin/game-sessions?" + params.toString());
        renderSimpleTable("sessionsTable", ["Session", "User", "Game", "Status", "Events", "Started", "Ended"], data.items.map(function (s) {
          return [('<span class="mono">' + shortId(s.id) + "</span>"), '<span class="mono">' + shortId(s.userId) + "</span>",
            '<span class="mono">' + shortId(s.gameId) + "</span>", API.badge(s.status), String(s.eventCount),
            API.formatDate(s.startedAt), API.formatDate(s.endedAt)];
        }));
      } catch (e) { document.getElementById("sessionsTable").innerHTML = '<div class="empty-state">' + API.esc(e.message) + "</div>"; }
    };
    document.getElementById("Select").addEventListener("change", load);
    document.getElementById("refreshTab").addEventListener("click", load);
    load();
  }

  async function renderEvents() {
    setActiveTab("events");
    content.innerHTML = '<div class="panel"><div class="panel-head"><h2>Game events</h2></div>' +
      filterBar("eventType", "Filter by event type…") +
      '<div id="eventsTable"><div class="loading">Loading events…</div></div></div>';
    var load = async function () {
      var type = document.getElementById("eventType").value.trim();
      var params = new URLSearchParams({ limit: "100" });
      if (type) params.set("eventType", type);
      try {
        var data = await API.request("/admin/game-events?" + params.toString());
        renderSimpleTable("eventsTable", ["Type", "Session", "Sequence", "Status", "Payload", "Received"], data.items.map(function (e) {
          return ["<strong>" + API.esc(e.eventType) + "</strong>", '<span class="mono">' + shortId(e.sessionId) + "</span>",
            String(e.sequence), API.badge(e.validationStatus),
            '<span class="mono small">' + API.esc(JSON.stringify(e.payload || {}).slice(0, 120)) + "</span>",
            API.formatDate(e.receivedAt)];
        }));
      } catch (e) { document.getElementById("eventsTable").innerHTML = '<div class="empty-state">' + API.esc(e.message) + "</div>"; }
    };
    document.getElementById("refreshTab").addEventListener("click", load);
    document.getElementById("eventType").addEventListener("change", load);
    load();
  }

  async function renderAwards() {
    setActiveTab("awards");
    content.innerHTML = '<div class="panel"><div class="panel-head"><h2>Point award outbox</h2></div>' +
      filterBar("", "", '<option value="">All statuses</option>' +
        ["PENDING", "PROCESSING", "PROCESSED", "FAILED", "DEAD"].map(function (s) {
          return '<option value="' + s + '">' + s + "</option>";
        }).join("")) +
      '<p class="form-note">The platform queues award requests here and the Points Engine decides the actual points. Retries use exponential backoff with idempotency keys.</p>' +
      '<div id="awardsTable"><div class="loading">Loading awards…</div></div></div>';
    var load = async function () {
      var status = document.getElementById("Select").value;
      var params = new URLSearchParams({ limit: "100" });
      if (status) params.set("status", status);
      try {
        var data = await API.request("/admin/points-awards?" + params.toString());
        renderSimpleTable("awardsTable", ["Action", "Event", "Session", "Status", "Attempts", "Reference", "Error", "Created"], data.items.map(function (a) {
          return ["<strong>" + API.esc(a.pointsAction) + "</strong>", API.esc(a.eventType), '<span class="mono">' + shortId(a.sessionId) + "</span>",
            API.badge(a.status), String(a.attemptCount), '<span class="mono small">' + API.esc(a.pointsEngineReference || "—") + "</span>",
            '<span class="small">' + API.esc(a.lastError || "—") + "</span>", API.formatDate(a.createdAt)];
        }));
      } catch (e) { document.getElementById("awardsTable").innerHTML = '<div class="empty-state">' + API.esc(e.message) + "</div>"; }
    };
    document.getElementById("Select").addEventListener("change", load);
    document.getElementById("refreshTab").addEventListener("click", load);
    load();
  }

  async function renderAudit() {
    setActiveTab("audit");
    content.innerHTML = '<div class="panel"><div class="panel-head"><h2>Admin audit log</h2></div>' +
      filterBar("", "") + '<div id="auditTable"><div class="loading">Loading audit log…</div></div></div>';
    var load = async function () {
      try {
        var data = await API.request("/admin/audit-logs?limit=100");
        renderSimpleTable("auditTable", ["When", "Actor", "Action", "Resource", "IP"], data.items.map(function (a) {
          return [API.formatDate(a.createdAt), '<span class="mono">' + shortId(a.actorUserId) + "</span>",
            "<strong>" + API.esc(a.action) + "</strong>", API.esc(a.resourceType) + " " + '<span class="mono">' + shortId(a.resourceId) + "</span>",
            API.esc(a.ipAddress || "—")];
        }));
      } catch (e) { document.getElementById("auditTable").innerHTML = '<div class="empty-state">' + API.esc(e.message) + "</div>"; }
    };
    document.getElementById("refreshTab").addEventListener("click", load);
    load();
  }

  function renderSimpleTable(targetId, headers, rows) {
    var el = document.getElementById(targetId);
    if (!rows.length) { el.innerHTML = '<div class="empty-state">Nothing recorded yet.</div>'; return; }
    el.innerHTML = '<div class="table-wrap"><table class="data"><thead><tr>' +
      headers.map(function (h) { return "<th>" + h + "</th>"; }).join("") +
      "</tr></thead><tbody>" + rows.map(function (cells) {
        return "<tr>" + cells.map(function (c) { return "<td>" + c + "</td>"; }).join("") + "</tr>";
      }).join("") + "</tbody></table></div>";
  }

  async function init() {
    try {
      var cats = await API.request("/game-categories", { auth: false });
      categories = cats.items || [];
    } catch (e) { categories = []; }
    renderTab();
  }

  init();
})();
