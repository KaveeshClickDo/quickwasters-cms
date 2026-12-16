// Admin panel behaviour that has to run in the browser: colour scheme,
// sidebar state and toasts. Everything else is rendered by the server.
(function () {
  "use strict";

  var themeKey = "qw-admin-theme";

  function csrfToken() {
    try {
      return JSON.parse(document.body.getAttribute("hx-headers") || "{}")["X-CSRF-Token"] || "";
    } catch (e) {
      return "";
    }
  }

  // ---- Toasts -------------------------------------------------------------
  function showToast(detail) {
    if (!detail || !detail.message) return;
    var region = document.getElementById("toasts");
    if (!region) return;
    var toast = document.createElement("div");
    toast.className = "toast toast-" + (detail.kind || "info");
    toast.setAttribute("role", detail.kind === "error" ? "alert" : "status");
    toast.textContent = detail.message;
    region.appendChild(toast);
    setTimeout(function () {
      toast.classList.add("is-leaving");
      setTimeout(function () { toast.remove(); }, 250);
    }, detail.kind === "error" ? 7000 : 4000);
  }

  // Fired by the server through the HX-Trigger response header.
  document.addEventListener("toast", function (event) { showToast(event.detail); });

  document.addEventListener("htmx:responseError", function (event) {
    if (event.detail.xhr.getResponseHeader("HX-Trigger")) return;
    showToast({ kind: "error", message: "Something went wrong. Please try again." });
  });
  document.addEventListener("htmx:sendError", function () {
    showToast({ kind: "error", message: "Could not reach the server. Check your connection." });
  });

  document.addEventListener("DOMContentLoaded", function () {
    // Deep links (e.g. /bookings/42) render the page with the modal ready.
    var pending = document.querySelector("template[data-open-modal]");
    var host = document.getElementById("modal");
    if (pending && host) {
      host.appendChild(pending.content.cloneNode(true));
      pending.remove();
      document.body.style.overflow = "hidden";
      if (window.htmx) window.htmx.process(host);
    }
    var region = document.getElementById("toasts");
    var flash = region && region.getAttribute("data-flash");
    if (flash) {
      try { showToast(JSON.parse(flash)); } catch (e) { /* ignore malformed flash */ }
    }
  });

  // ---- Modals -------------------------------------------------------------
  // Modal fragments are swapped into #modal; closing empties it and returns
  // focus to the control that opened it.
  var modalOpener = null;

  function closeModal() {
    var host = document.getElementById("modal");
    if (!host || !host.firstElementChild) return;
    host.innerHTML = "";
    document.body.style.overflow = "";
    if (modalOpener && document.contains(modalOpener)) modalOpener.focus();
    modalOpener = null;
  }

  document.addEventListener("htmx:beforeRequest", function (event) {
    var target = event.detail.target;
    if (target && target.id === "modal") modalOpener = event.detail.elt;
  });

  document.addEventListener("htmx:afterSwap", function (event) {
    if (event.detail.target && event.detail.target.id === "modal" && event.detail.target.firstElementChild) {
      document.body.style.overflow = "hidden";
      // Focus the first field, or the dialog itself, never an action button
      // (an accidental Enter must not resend an email or cancel a booking).
      var field = event.detail.target.querySelector(".modal-body input:not([type=hidden]):not([disabled]), .modal-body select, .modal-body textarea:not([readonly])");
      var dialog = event.detail.target.querySelector(".modal");
      if (field) field.focus();
      else if (dialog) { dialog.setAttribute("tabindex", "-1"); dialog.focus(); }
    }
  });

  // Deferred so any other HX-Trigger events from the same response still
  // bubble from the (soon removed) form first.
  document.addEventListener("close-modal", function () { setTimeout(closeModal, 0); });
  document.addEventListener("click", function (event) {
    if (event.target.closest("[data-modal-close]")) closeModal();
  });
  document.addEventListener("mousedown", function (event) {
    if (event.target.matches && event.target.matches("[data-modal]")) closeModal();
  });
  document.addEventListener("keydown", function (event) {
    if (event.key === "Escape") closeModal();
  });

  // ---- Repeating form rows --------------------------------------------------
  // Removing a row is purely client-side; existing records add their id to a
  // hidden "*_ids_to_delete" list named by data-delete-name.
  document.addEventListener("click", function (event) {
    var button = event.target.closest("[data-remove-row]");
    if (!button) return;
    var row = button.closest("[data-row]");
    if (!row) return;
    var deleteName = row.getAttribute("data-delete-name");
    var id = row.getAttribute("data-id");
    if (deleteName && id) {
      var input = document.createElement("input");
      input.type = "hidden";
      input.name = deleteName;
      input.value = id;
      row.closest("form").appendChild(input);
    }
    row.remove();
  });

  // ---- Password fields ------------------------------------------------------
  // The eye button shows and hides what was typed. It stays hidden until this
  // script runs, and a form always sends its passwords as password fields, so
  // password managers still save them.
  function showPasswordToggles() {
    document.querySelectorAll("[data-password-toggle][hidden]").forEach(function (button) {
      button.hidden = false;
    });
  }
  showPasswordToggles();
  document.addEventListener("htmx:afterSwap", showPasswordToggles);
  document.addEventListener("click", function (event) {
    var button = event.target.closest("[data-password-toggle]");
    if (!button) return;
    var input = document.getElementById(button.getAttribute("aria-controls"));
    if (!input) return;
    var show = input.type === "password";
    input.type = show ? "text" : "password";
    button.setAttribute("aria-pressed", String(show));
    button.setAttribute("aria-label", show ? "Hide password" : "Show password");
    input.focus();
  });
  document.addEventListener("submit", function (event) {
    event.target.querySelectorAll("[data-password-toggle]").forEach(function (button) {
      var input = document.getElementById(button.getAttribute("aria-controls"));
      if (input) input.type = "password";
      button.setAttribute("aria-pressed", "false");
      button.setAttribute("aria-label", "Show password");
    });
  }, true);

  // ---- Colour scheme ------------------------------------------------------
  document.addEventListener("click", function (event) {
    if (!event.target.closest("[data-theme-toggle]")) return;
    var next = document.documentElement.dataset.theme === "dark" ? "light" : "dark";
    document.documentElement.dataset.theme = next;
    try { localStorage.setItem(themeKey, next); } catch (e) { /* storage unavailable */ }
  });

  // ---- Sidebar --------------------------------------------------------------
  document.addEventListener("click", function (event) {
    var shell = document.querySelector("[data-app-shell]");
    if (!shell) return;
    if (event.target.closest("[data-sidebar-collapse]")) {
      var collapsed = shell.classList.toggle("sidebar-collapsed");
      var body = new URLSearchParams({ collapsed: String(collapsed), _csrf: csrfToken() });
      fetch("/admin/preferences/sidebar", { method: "POST", body: body, credentials: "same-origin" });
    } else if (event.target.closest("[data-nav-open]")) {
      shell.classList.add("nav-open");
      document.querySelector("[data-sidebar]").classList.add("is-open");
    } else if (event.target.closest("[data-nav-close]")) {
      shell.classList.remove("nav-open");
      document.querySelector("[data-sidebar]").classList.remove("is-open");
    }
  });

  // A box holding a link to copy selects all of it when it gets focus.
  document.addEventListener("focusin", function (event) {
    if (event.target.matches && event.target.matches("[data-select-all]")) event.target.select();
  });
})();
