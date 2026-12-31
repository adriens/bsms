// Shows a banner while the service does not answer, hides it once it does.
(function () {
  "use strict";
  function banner(show) {
    var el = document.getElementById("offline");
    if (el) {
      el.hidden = !show;
    }
  }
  document.addEventListener("htmx:sendError", function () {
    banner(true);
  });
  document.addEventListener("htmx:afterRequest", function (e) {
    if (e.detail && e.detail.successful) {
      banner(false);
    }
  });
})();
