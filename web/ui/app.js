// The dashboard in the browser: the banner while the service does not
// answer, the live mode over /events/stream (contracts/http.md) and the
// browser notifications (FR-026). The HTML always comes from the server.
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

  var live = document.getElementById("live");
  if (!live) {
    return;
  }

  function status(state, text) {
    var el = document.getElementById("live-status");
    if (!el) {
      return;
    }
    el.className = "live-status " + state;
    el.querySelector(".text").textContent = text;
  }

  // Browser notifications, when the tab is hidden: the titles of the
  // console, never a text nor a number.
  var notifyKey = "bsms-notify";
  var button = document.getElementById("notify-toggle");
  var prefix = document.title.indexOf("[démo]") === 0 ? "bsms (simulation) — " : "bsms — ";
  var phoneDown = false;
  function notifyOn() {
    try {
      return window.Notification && Notification.permission === "granted" && localStorage.getItem(notifyKey) === "on";
    } catch (e) {
      return false;
    }
  }
  function showButton() {
    if (!button || !window.Notification) {
      return;
    }
    button.hidden = false;
    button.setAttribute("aria-pressed", notifyOn() ? "true" : "false");
  }
  if (button && window.Notification) {
    showButton();
    button.addEventListener("click", function () {
      var on = !notifyOn();
      try {
        localStorage.setItem(notifyKey, on ? "on" : "off");
      } catch (e) {
        // Private browsing: no lasting choice.
      }
      if (on && Notification.permission !== "granted") {
        Notification.requestPermission().then(showButton);
      } else {
        showButton();
      }
    });
  }
  var failed = { rejected: "rejeté", unknown: "résultat inconnu", expired: "expiré" };
  function notify(ev) {
    var title = null;
    var body = "";
    var tag = ev.event;
    if (ev.event === "sms_received") {
      title = "SMS reçu";
      body = "nouveau SMS dans la boîte de réception";
    } else if (failed[ev.event]) {
      title = "SMS en échec (DLQ)";
      body = "#" + ev.id + " " + failed[ev.event];
      tag = "failed";
    } else if (ev.event === "connect_failed") {
      if (phoneDown) {
        return;
      }
      phoneDown = true;
      title = "Téléphone déconnecté";
      body = "connexion Bluetooth impossible";
      tag = "phone";
    } else if (ev.event === "phone_back") {
      phoneDown = false;
      title = "Téléphone de retour";
      body = "connexion Bluetooth rétablie";
      tag = "phone";
    }
    if (title && document.hidden && notifyOn()) {
      new Notification(prefix + title, { body: body, tag: "bsms-" + tag, icon: "/ui/favicon.svg" });
    }
  }

  if (live.dataset.refresh !== "live" || !window.EventSource) {
    return;
  }
  var timer = null;
  function refresh() {
    htmx.trigger(document.body, "bsms:refresh");
  }
  var stream = new EventSource("/events/stream");
  stream.onopen = function () {
    status("live", "direct");
    refresh();
  };
  stream.onerror = function () {
    status("reconnecting", "reconnexion…");
  };
  stream.onmessage = function (m) {
    try {
      notify(JSON.parse(m.data));
    } catch (e) {
      // Not an event of the journal.
    }
    clearTimeout(timer);
    timer = setTimeout(refresh, 300);
  };
})();
