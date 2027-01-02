// Applies the theme kept by the browser before the page shows, and wires the
// toggle (research R7). Dark when nothing is kept.
(function () {
  "use strict";
  var key = "bsms-theme";
  var root = document.documentElement;
  function saved() {
    try {
      return localStorage.getItem(key);
    } catch (e) {
      return null;
    }
  }
  var theme = saved();
  if (theme === "light" || theme === "dark") {
    root.dataset.theme = theme;
  }
  document.addEventListener("DOMContentLoaded", function () {
    var button = document.getElementById("theme-toggle");
    if (!button) {
      return;
    }
    button.addEventListener("click", function () {
      var next = root.dataset.theme === "light" ? "dark" : "light";
      root.dataset.theme = next;
      try {
        localStorage.setItem(key, next);
      } catch (e) {
        // Private browsing: the choice lasts until the page is left.
      }
    });
  });
})();
