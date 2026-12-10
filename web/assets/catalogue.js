(function () {
  "use strict";
  var API = window.PlatformAPI;
  var user = API.user();
  var token = API.token();

  function renderNav() {
    var nav = document.getElementById("nav");
    var html = "";
    if (token && user) {
      html += '<span class="nav-user">' + API.esc(user.displayName) + "</span>";
      html += '<a class="btn small ghost" href="/">My history</a>';
      if (["SUPER_ADMIN", "GAME_ADMIN", "GAME_REVIEWER", "ANALYST"].indexOf(user.role) >= 0) {
        html += '<a class="btn small ghost" href="/admin">Admin</a>';
      }
      html += '<button class="btn small ghost" id="logout">Sign out</button>';
    } else {
      html += '<a class="btn small ghost" href="/login">Sign in</a>';
      html += '<a class="btn small primary" href="/login?mode=register">Create account</a>';
    }
    nav.innerHTML = html;
    if (token && user) {
      document.getElementById("heroAuth").textContent = "My play history";
      document.getElementById("heroAuth").href = "#history";
      document.getElementById("heroAuth").onclick = function (e) { e.preventDefault(); showHistory(); };
      var logout = document.getElementById("logout");
      logout.addEventListener("click", function () {
        API.clearAuth();
        window.location.reload();
      });
    } else if (token && !user) {
      API.clearAuth();
    }
  }

  var state = { q: "", category: "", featured: false };

  async function loadCategories() {
    try {
      var data = await API.request("/game-categories", { auth: false });
      var chips = document.getElementById("chips");
      chips.innerHTML = '<button class="chip active" data-category="">All games</button>' +
        (data.items || []).map(function (c) {
          return '<button class="chip" data-category="' + API.esc(c.slug) + '">' + API.esc(c.name) + "</button>";
        }).join("");
      chips.querySelectorAll(".chip").forEach(function (chip) {
        chip.addEventListener("click", function () {
          chips.querySelectorAll(".chip").forEach(function (c) { c.classList.remove("active"); });
          chip.classList.add("active");
          state.category = chip.getAttribute("data-category") || "";
          loadGames();
        });
      });
    } catch (e) {
      /* categories are optional decoration */
    }
  }

  async function loadGames() {
    var grid = document.getElementById("grid");
    grid.innerHTML = '<div class="loading">Loading games…</div>';
    var params = new URLSearchParams();
    params.set("limit", "60");
    if (state.q) params.set("q", state.q);
    if (state.category) params.set("category", state.category);
    if (state.featured) params.set("featured", "true");
    try {
      var data = await API.request("/games?" + params.toString(), { auth: false });
      document.getElementById("statGames").textContent = String(data.total);
      renderGames(data.items || []);
    } catch (e) {
      grid.innerHTML = "";
      var empty = document.getElementById("empty");
      empty.hidden = false;
      empty.textContent = "Could not load the catalogue. " + e.message;
    }
  }

  function renderGames(games) {
    var grid = document.getElementById("grid");
    var empty = document.getElementById("empty");
    if (!games.length) {
      grid.innerHTML = "";
      empty.hidden = false;
      return;
    }
    empty.hidden = true;
    grid.innerHTML = games.map(function (g) {
      var href = token ? "/play/" + encodeURIComponent(g.slug) : API.loginUrl("/play/" + g.slug);
      var initial = API.esc((g.name || "?").charAt(0).toUpperCase());
      var cover = g.thumbnailUrl
        ? '<img src="' + API.esc(g.thumbnailUrl) + '" alt="" loading="lazy" data-cover>'
        : '<div class="cover-fallback">' + initial + "</div>";
      return '<article class="game-card">' +
        '<a class="game-cover" href="' + href + '" aria-label="Play ' + API.esc(g.name) + '">' +
        cover + (g.isFeatured ? '<span class="featured">Featured</span>' : "") + "</a>" +
        '<div class="game-card-body">' +
        "<h3>" + API.esc(g.name) + "</h3>" +
        "<p>" + API.esc(g.shortDescription || g.description || "A mini-game on PlayGrid.") + "</p>" +
        '<div class="game-card-meta">' +
        '<span class="tag">' + API.esc(g.categoryName || g.orientation || "casual") + "</span>" +
        (g.pointsEnabled ? '<span class="points-tag">● Points</span>' : "") +
        "</div>" +
        '<a class="btn small primary" href="' + href + '">Play</a>' +
        "</div></article>";
    }).join("");

    grid.querySelectorAll("img[data-cover]").forEach(function (img) {
      img.addEventListener("error", function () {
        var fallback = document.createElement("div");
        fallback.className = "cover-fallback";
        fallback.textContent = "?";
        img.replaceWith(fallback);
      });
    });
  }

  async function showHistory() {
    var grid = document.getElementById("grid");
    var empty = document.getElementById("empty");
    if (!token) {
      window.location.href = API.loginUrl("/");
      return;
    }
    document.getElementById("chips").innerHTML = "";
    grid.innerHTML = '<div class="loading">Loading your play history…</div>';
    try {
      var data = await API.request("/me/game-history?limit=50");
      if (!data.items.length) {
        grid.innerHTML = "";
        empty.hidden = false;
        empty.innerHTML = "You have not played a game yet. <a href=\"#catalogue\">Pick one →</a>";
        return;
      }
      empty.hidden = true;
      grid.innerHTML = '<div style="grid-column:1/-1" class="panel table-wrap"><table class="data"><thead><tr>' +
        "<th>Game</th><th>Status</th><th>Events</th><th>Points awards</th><th>Played</th>" +
        "</tr></thead><tbody>" + data.items.map(function (h) {
          return "<tr><td><a href=\"/play/" + encodeURIComponent(h.gameSlug) + "\">" + API.esc(h.gameName) + "</a></td>" +
            "<td>" + API.badge(h.status) + "</td><td>" + h.eventCount + "</td>" +
            "<td>" + h.awardsProcessed + "</td><td>" + API.formatDate(h.startedAt) + "</td></tr>";
        }).join("") + "</tbody></table></div>";
    } catch (e) {
      grid.innerHTML = "";
      empty.hidden = false;
      empty.textContent = e.message;
    }
  }

  var timer;
  document.getElementById("search").addEventListener("input", function (e) {
    clearTimeout(timer);
    var value = e.target.value;
    timer = setTimeout(function () {
      state.q = value.trim();
      window.location.hash = "catalogue";
      loadGames();
    }, 250);
  });

  renderNav();
  loadCategories();
  loadGames();
})();
