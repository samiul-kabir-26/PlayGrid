/* Shared API + auth helpers for the platform web client. */
(function (global) {
  "use strict";

  var TOKEN_KEY = "platform_token";
  var USER_KEY = "platform_user";

  function token() {
    return global.localStorage.getItem(TOKEN_KEY) || "";
  }

  function user() {
    try {
      return JSON.parse(global.localStorage.getItem(USER_KEY) || "null");
    } catch (e) {
      return null;
    }
  }

  function setAuth(result) {
    global.localStorage.setItem(TOKEN_KEY, result.token);
    global.localStorage.setItem(USER_KEY, JSON.stringify(result.user));
  }

  function clearAuth() {
    global.localStorage.removeItem(TOKEN_KEY);
    global.localStorage.removeItem(USER_KEY);
  }

  function loginUrl(next) {
    return "/login?next=" + encodeURIComponent(next || global.location.pathname + global.location.search);
  }

  async function request(path, options) {
    options = options || {};
    var headers = {};
    if (options.body !== undefined) headers["Content-Type"] = "application/json";
    var bearer = options.token || token();
    if (bearer && options.auth !== false) headers.Authorization = "Bearer " + bearer;
    if (options.launchToken) headers["X-Launch-Token"] = options.launchToken;
    if (options.headers) Object.assign(headers, options.headers);

    var res;
    try {
      res = await fetch("/api/v1" + path, {
        method: options.method || "GET",
        headers: headers,
        body: options.body === undefined ? undefined : JSON.stringify(options.body)
      });
    } catch (e) {
      throw new Error("Network error. The platform API is not reachable.");
    }

    var data = null;
    var text = await res.text();
    if (text) {
      try { data = JSON.parse(text); } catch (e) { data = null; }
    }
    if (!res.ok) {
      var err = new Error((data && data.error && data.error.message) || "Request failed (" + res.status + ")");
      err.status = res.status;
      err.code = data && data.error ? data.error.code : "";
      err.details = data && data.error ? data.error.details : null;
      if (res.status === 401 && options.auth !== false) {
        clearAuth();
      }
      throw err;
    }
    return data;
  }

  function esc(value) {
    return String(value === null || value === undefined ? "" : value)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#39;");
  }

  function formatDate(value) {
    if (!value) return "—";
    var d = new Date(value);
    if (isNaN(d.getTime())) return "—";
    return d.toLocaleString(undefined, {
      year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit"
    });
  }

  function badge(status) {
    var cls = status === "PUBLISHED" || status === "ACTIVE" || status === "PROCESSED" || status === "READY"
      ? "ok"
      : status === "REJECTED" || status === "DEAD" || status === "ARCHIVED" || status === "EXPIRED"
        ? "bad"
        : status === "DRAFT" || status === "PENDING" || status === "UPLOADED"
          ? "muted"
          : "warn";
    return '<span class="badge ' + cls + '">' + esc(status) + "</span>";
  }

  global.PlatformAPI = {
    token: token,
    user: user,
    setAuth: setAuth,
    clearAuth: clearAuth,
    loginUrl: loginUrl,
    request: request,
    esc: esc,
    formatDate: formatDate,
    badge: badge,
    async config() {
      if (!global.__platformConfig) {
        global.__platformConfig = await request("/config", { auth: false });
      }
      return global.__platformConfig;
    }
  };
})(window);
