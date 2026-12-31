(function () {
  var data = new URLSearchParams(location.hash.slice(1));
  history.replaceState(null, "", location.pathname);
  var token = data.get("access_token");
  if (!token) {
    document.getElementById("msg").textContent = "This link has expired or was already used. Ask for a new one.";
    return;
  }
  document.getElementById("t").value = token;
  document.getElementById("f").submit();
})();
