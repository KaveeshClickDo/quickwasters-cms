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

  // force closes it without asking, as after a box has sent what it held.
  function closeModal(force) {
    var host = document.getElementById("modal");
    if (!host || !host.firstElementChild) return;
    if (force !== true && hasChanges(host) && !window.confirm("Close without sending? What you typed will be lost.")) return;
    forgetChanges(host);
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
  document.addEventListener("close-modal", function () { setTimeout(function () { closeModal(true); }, 0); });
  document.addEventListener("click", function (event) {
    if (event.target.closest("[data-modal-close]")) closeModal();
  });
  document.addEventListener("mousedown", function (event) {
    if (event.target.matches && event.target.matches("[data-modal]")) closeModal();
  });
  document.addEventListener("keydown", function (event) {
    if (event.key === "Escape") closeModal();
  });

  // ---- Unsaved changes ------------------------------------------------------
  // A form marked data-unsaved-warning counts as changed once something is
  // typed or chosen in it (the editor's text too, admin-editor.js), or when
  // it's drawn again with its errors. Leaving the page then makes the browser
  // ask first, and closing a box holding one asks too. Sending the form
  // doesn't ask, and a save that worked clears it. A form is known by its
  // address, as HTMX swaps it for a new one when it answers.
  var changedForms = new Set();
  var sending = false;

  function formKey(form) {
    return form.getAttribute("hx-post") || form.getAttribute("hx-put") || form.getAttribute("action") || "";
  }
  function watchedForms(scope) {
    return Array.prototype.slice.call(scope.querySelectorAll("form[data-unsaved-warning]"));
  }
  function hasChanges(scope) {
    return watchedForms(scope).some(function (form) { return changedForms.has(formKey(form)); });
  }
  function forgetChanges(scope) {
    watchedForms(scope).forEach(function (form) { changedForms.delete(formKey(form)); });
  }
  function noteErrors() {
    watchedForms(document).forEach(function (form) {
      if (form.querySelector(".has-error, [role=alert]")) changedForms.add(formKey(form));
    });
  }
  function noteChange(event) {
    var form = event.target.closest && event.target.closest("form[data-unsaved-warning]");
    if (form) changedForms.add(formKey(form));
  }
  document.addEventListener("DOMContentLoaded", noteErrors);
  document.addEventListener("htmx:afterSwap", noteErrors);
  document.addEventListener("input", noteChange);
  document.addEventListener("change", noteChange);
  document.addEventListener("submit", function (event) {
    if (event.target.matches && event.target.matches("form[data-unsaved-warning]")) sending = true;
  }, true);
  // A form swapped out by its own answer is gone by now, so the save is known
  // by the address it went to, which is the form's.
  document.addEventListener("htmx:afterRequest", function (event) {
    var path = event.detail.pathInfo && event.detail.pathInfo.requestPath;
    if (event.detail.successful && path) changedForms.delete(path);
    sending = false;
  });
  window.addEventListener("beforeunload", function (event) {
    if (sending || !hasChanges(document)) return;
    event.preventDefault();
    event.returnValue = "";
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

  // ---- Email address boxes (Settings) ---------------------------------------
  // One box per address. Add another copies the row template, up to the list's
  // data-max; a row's x removes it, or empties the last box left. Each change
  // fires input on the list, so the form counts as changed.
  function updateEmailAdder(list) {
    var add = list.parentElement.querySelector("[data-add-email]");
    var max = parseInt(list.getAttribute("data-max"), 10) || 5;
    if (add) add.hidden = list.querySelectorAll("[data-email-row]").length >= max;
  }
  function showEmailAdders() {
    document.querySelectorAll("[data-email-rows]").forEach(updateEmailAdder);
  }
  showEmailAdders();
  document.addEventListener("htmx:afterSwap", showEmailAdders);
  document.addEventListener("click", function (event) {
    var add = event.target.closest("[data-add-email]");
    var remove = event.target.closest("[data-remove-email]");
    if (!add && !remove) return;
    var field = (add || remove).closest("fieldset");
    var list = field && field.querySelector("[data-email-rows]");
    if (!list) return;
    if (add) {
      var template = field.querySelector("template[data-email-row-template]");
      var row = template.content.firstElementChild.cloneNode(true);
      list.appendChild(row);
      row.querySelector("input").focus();
    } else {
      var gone = remove.closest("[data-email-row]");
      if (list.querySelectorAll("[data-email-row]").length > 1) gone.remove();
      else gone.querySelector("input").value = "";
      var first = list.querySelector("input");
      if (first) first.focus();
    }
    updateEmailAdder(list);
    list.dispatchEvent(new Event("input", { bubbles: true }));
  });

  // Settings' test email goes to the saved addresses, so after a change not
  // saved yet it waits, and says why.
  document.addEventListener("input", function (event) {
    if (!event.target.closest || !event.target.closest("[data-office-emails]")) return;
    document.querySelectorAll("[data-test-email]").forEach(function (test) {
      var button = test.querySelector("button[type=submit]");
      var note = test.querySelector("[data-test-email-note]");
      if (button) button.disabled = true;
      if (note) note.hidden = false;
    });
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

  // ---- Lists: rows that open, ticks, folded filters -------------------------
  // A click on a row with data-href opens it, unless it was on a link, a
  // button, a field or its tick box, or text was being selected; Ctrl or Cmd
  // opens it in a new tab. The link in the row stays the way in by keyboard.
  document.addEventListener("click", function (event) {
    var row = event.target.closest && event.target.closest("tr[data-href]");
    if (!row || event.target.closest("a, button, input, label, select, textarea, .enquiry-pick")) return;
    if (window.getSelection && String(window.getSelection()) !== "") return;
    var href = row.getAttribute("data-href");
    if (event.ctrlKey || event.metaKey) window.open(href, "_blank", "noopener");
    else window.location.href = href;
  });

  // Ticking rows in a [data-bulk] form shows its bar, saying how many are
  // chosen; the header's box ticks every row on the page.
  function updateBulk(form) {
    var boxes = form.querySelectorAll("input[name=number]");
    var chosen = form.querySelectorAll("input[name=number]:checked").length;
    var bar = form.querySelector("[data-bulk-bar]");
    var count = form.querySelector("[data-bulk-count]");
    var all = form.querySelector("[data-pick-all]");
    if (bar) bar.hidden = chosen === 0;
    if (count) count.textContent = chosen === 1 ? "1 chosen" : chosen + " chosen";
    if (all) {
      all.checked = chosen > 0 && chosen === boxes.length;
      all.indeterminate = chosen > 0 && chosen < boxes.length;
    }
  }
  document.addEventListener("change", function (event) {
    var form = event.target.closest && event.target.closest("form[data-bulk]");
    if (!form) return;
    if (event.target.matches("[data-pick-all]")) {
      form.querySelectorAll("input[name=number]").forEach(function (box) { box.checked = event.target.checked; });
    }
    updateBulk(form);
  });

  // On phones the inbox's form and borough filters fold behind a Filters button.
  document.addEventListener("click", function (event) {
    var button = event.target.closest("[data-filters-toggle]");
    if (!button) return;
    var panel = document.getElementById(button.getAttribute("aria-controls"));
    if (!panel) return;
    var open = !panel.classList.contains("is-open");
    panel.classList.toggle("is-open", open);
    button.setAttribute("aria-expanded", String(open));
  });

  // ---- Photo tiles (the gallery's upload) -----------------------------------
  // A chosen photo shows in its tile, with its name and a button that lets it
  // go; letting it go empties the file box and shows the tile as it was.
  function showTilePhoto(tile) {
    var input = tile.querySelector("input[type=file]");
    var img = tile.querySelector(".photo-tile-preview");
    var name = tile.querySelector(".photo-tile-name");
    var remove = tile.querySelector("[data-photo-remove]");
    var file = input.files && input.files[0];
    if (img.getAttribute("src")) URL.revokeObjectURL(img.getAttribute("src"));
    if (file) img.src = URL.createObjectURL(file);
    else img.removeAttribute("src");
    img.hidden = name.hidden = remove.hidden = !file;
    name.textContent = file ? file.name : "";
    tile.classList.toggle("has-photo", !!file);
  }
  document.addEventListener("change", function (event) {
    var tile = event.target.closest && event.target.closest("[data-photo-tile]");
    if (tile && event.target.matches("input[type=file]")) showTilePhoto(tile);
  });
  document.addEventListener("click", function (event) {
    var remove = event.target.closest("[data-photo-remove]");
    if (!remove) return;
    var input = remove.closest("[data-photo-tile]").querySelector("input[type=file]");
    input.value = "";
    input.dispatchEvent(new Event("change", { bubbles: true }));
  });

  // A box holding a link to copy selects all of it when it gets focus.
  document.addEventListener("focusin", function (event) {
    if (event.target.matches && event.target.matches("[data-select-all]")) event.target.select();
  });

  // ---- Custom selects -------------------------------------------------------
  // Every <select> becomes a themed button and listbox; the real <select>
  // stays in the DOM (invisible) so its value, validation and htmx keep working.
  var customSelectUID = 0;

  function toArray(list) {
    return Array.prototype.slice.call(list);
  }

  function optionLabel(select) {
    var opt = select.options[select.selectedIndex];
    return opt ? opt.textContent : "";
  }

  function closeCustomSelect(wrapper) {
    var trigger = wrapper.querySelector(".custom-select-trigger");
    wrapper.querySelector(".custom-select-panel").hidden = true;
    trigger.setAttribute("aria-expanded", "false");
    wrapper.classList.remove("is-open");
  }

  function closeAllCustomSelects(except) {
    document.querySelectorAll(".custom-select.is-open").forEach(function (wrapper) {
      if (wrapper !== except) closeCustomSelect(wrapper);
    });
  }

  function openCustomSelect(wrapper) {
    closeAllCustomSelects(wrapper);
    var panel = wrapper.querySelector(".custom-select-panel");
    panel.hidden = false;
    wrapper.querySelector(".custom-select-trigger").setAttribute("aria-expanded", "true");
    wrapper.classList.add("is-open");
    var active = panel.querySelector(".custom-select-option.is-selected") || panel.querySelector(".custom-select-option");
    if (active) active.focus();
  }

  function selectCustomOption(wrapper, option) {
    var select = wrapper.querySelector("select");
    if (select.value !== option.dataset.value) {
      select.value = option.dataset.value;
      select.dispatchEvent(new Event("change", { bubbles: true }));
    }
    wrapper.querySelectorAll(".custom-select-option").forEach(function (o) {
      o.classList.toggle("is-selected", o === option);
      o.setAttribute("aria-selected", String(o === option));
    });
    wrapper.querySelector(".custom-select-value").textContent = option.textContent;
    closeCustomSelect(wrapper);
    wrapper.querySelector(".custom-select-trigger").focus();
  }

  function buildCustomSelect(select) {
    if (select.dataset.customSelect) return;
    select.dataset.customSelect = "true";
    var hadFocus = document.activeElement === select;

    var wrapper = document.createElement("span");
    wrapper.className = "custom-select";
    select.parentNode.insertBefore(wrapper, select);

    var trigger = document.createElement("button");
    trigger.type = "button";
    trigger.className = "select custom-select-trigger";
    trigger.setAttribute("aria-haspopup", "listbox");
    trigger.setAttribute("aria-expanded", "false");
    var label = select.getAttribute("aria-label");
    if (label) trigger.setAttribute("aria-label", label);
    if (select.disabled) trigger.disabled = true;
    var value = document.createElement("span");
    value.className = "custom-select-value";
    value.textContent = optionLabel(select);
    trigger.appendChild(value);
    wrapper.appendChild(trigger);

    var panel = document.createElement("div");
    var panelID = "custom-select-panel-" + (++customSelectUID);
    panel.id = panelID;
    panel.className = "custom-select-panel";
    panel.setAttribute("role", "listbox");
    panel.hidden = true;
    toArray(select.options).forEach(function (opt) {
      var item = document.createElement("button");
      item.type = "button";
      item.className = "custom-select-option" + (opt.selected ? " is-selected" : "");
      item.setAttribute("role", "option");
      item.setAttribute("aria-selected", String(opt.selected));
      item.dataset.value = opt.value;
      item.textContent = opt.textContent;
      panel.appendChild(item);
    });
    wrapper.appendChild(panel);
    trigger.setAttribute("aria-controls", panelID);

    // select is last: a <label> wrapping the field forwards a click on its
    // text to the first labelable descendant, which must be the trigger, not
    // the real select (that would pop open the browser's own picker).
    select.tabIndex = -1;
    wrapper.appendChild(select);
    if (hadFocus) trigger.focus();
  }

  function enhanceSelects() {
    document.querySelectorAll("select").forEach(buildCustomSelect);
  }
  enhanceSelects();
  document.addEventListener("htmx:afterSwap", enhanceSelects);

  document.addEventListener("click", function (event) {
    var trigger = event.target.closest(".custom-select-trigger");
    if (trigger) {
      var wrapper = trigger.closest(".custom-select");
      if (wrapper.classList.contains("is-open")) closeCustomSelect(wrapper);
      else openCustomSelect(wrapper);
      return;
    }
    var option = event.target.closest(".custom-select-option");
    if (option) {
      selectCustomOption(option.closest(".custom-select"), option);
      return;
    }
    closeAllCustomSelects();
  });

  document.addEventListener("keydown", function (event) {
    var wrapper = event.target.closest(".custom-select");
    if (!wrapper) return;
    if (event.key === "Escape") {
      closeCustomSelect(wrapper);
      wrapper.querySelector(".custom-select-trigger").focus();
      return;
    }
    var onTrigger = event.target.classList.contains("custom-select-trigger");
    if (onTrigger && (event.key === "ArrowDown" || event.key === "ArrowUp")) {
      event.preventDefault();
      openCustomSelect(wrapper);
      return;
    }
    if (event.target.classList.contains("custom-select-option") && (event.key === "ArrowDown" || event.key === "ArrowUp")) {
      event.preventDefault();
      var options = toArray(wrapper.querySelectorAll(".custom-select-option"));
      var i = options.indexOf(event.target);
      var next = event.key === "ArrowDown" ? options[i + 1] || options[0] : options[i - 1] || options[options.length - 1];
      next.focus();
    }
  });

  // Tabbing out of a custom select, or an htmx swap removing it, should
  // leave no open panel behind.
  document.addEventListener("focusout", function (event) {
    var wrapper = event.target.closest(".custom-select");
    if (!wrapper) return;
    setTimeout(function () {
      if (!wrapper.contains(document.activeElement)) closeCustomSelect(wrapper);
    }, 0);
  });
})();
