(function () {
  "use strict";
  var API = window.PlatformAPI;
  var params = new URLSearchParams(window.location.search);
  var next = params.get("next") || "/";
  if (next.charAt(0) !== "/" || next.charAt(1) === "/") next = "/";
  var mode = params.get("mode") === "register" ? "register" : "login";

  if (API.token()) {
    window.location.replace(next);
    return;
  }

  var form = document.getElementById("auth-form");
  var errorBox = document.getElementById("error");
  var submit = document.getElementById("submit");

  function applyMode() {
    var register = mode === "register";
    document.getElementById("title").textContent = register ? "Create your account" : "Welcome back";
    document.getElementById("subtitle").textContent = register
      ? "One account unlocks every game in the catalogue."
      : "Sign in to play games and track your points.";
    document.getElementById("name-field").hidden = !register;
    document.getElementById("displayName").required = register;
    submit.textContent = register ? "Create account" : "Sign in";
    document.getElementById("password").autocomplete = register ? "new-password" : "current-password";
    document.getElementById("switch").innerHTML = register
      ? 'Already have an account? <a href="?mode=login' + (next !== "/" ? "&next=" + encodeURIComponent(next) : "") + '">Sign in</a>'
      : 'New here? <a href="?mode=register' + (next !== "/" ? "&next=" + encodeURIComponent(next) : "") + '">Create an account</a>';
  }

  applyMode();

  form.addEventListener("submit", async function (event) {
    event.preventDefault();
    errorBox.classList.remove("show");
    submit.disabled = true;
    submit.textContent = mode === "register" ? "Creating account…" : "Signing in…";
    var body = {
      email: document.getElementById("email").value.trim(),
      password: document.getElementById("password").value
    };
    if (mode === "register") {
      body.displayName = document.getElementById("displayName").value.trim();
    }
    try {
      var path = mode === "register" ? "/auth/register" : "/auth/login";
      var result = await API.request(path, { method: "POST", body: body, auth: false });
      API.setAuth(result);
      window.location.replace(next);
    } catch (e) {
      errorBox.textContent = e.message;
      errorBox.classList.add("show");
      submit.disabled = false;
      submit.textContent = mode === "register" ? "Create account" : "Sign in";
    }
  });
})();
