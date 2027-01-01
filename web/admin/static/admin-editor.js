// Admin editors: Quill rich text, repeatable rows, slug autofill, counters.
// Runs on page load and on every HTMX swap (modals, re-rendered forms).
(function () {
  "use strict";

  // The colour button lists data-colours: the palette the public site keeps
  // (richtext.Palette). There is no highlight button: the site drops
  // background colours. "Clear formatting" removes a colour. Headings start
  // at 2: the post's title is the page's heading 1. Undo, redo, the line,
  // the HTML view and full screen are admin-quill.js's.
  function toolbar(colours) {
    return [
      ["undo", "redo"],
      [{ header: [2, 3, 4, false] }],
      ["bold", "italic", "underline", "strike"],
      [{ script: "sub" }, { script: "super" }],
      [{ color: colours }],
      [{ align: [] }],
      [{ list: "ordered" }, { list: "bullet" }],
      ["blockquote", "code-block"],
      ["link", "image", "divider"],
      ["clean"],
      ["source", "fullscreen"]
    ];
  }

  function initQuill(scope) {
    if (!window.Quill) return;
    scope.querySelectorAll("[data-rich-editor]:not([data-ready])").forEach(function (el) {
      el.setAttribute("data-ready", "");
      var input = el.parentElement.querySelector("[data-rich-input]");
      var colours = (el.getAttribute("data-colours") || "").split(" ").filter(Boolean);
      var qw = window.QwQuill;
      var quill = new window.Quill(el, { theme: "snow", placeholder: "Write the post…",
        modules: { toolbar: { container: toolbar(colours), handlers: qw ? qw.handlers : {} } } });
      // The editor's own parts (admin-quill.js): the link box, among others.
      if (qw) qw.setup(quill);
      if (input.value) quill.clipboard.dangerouslyPasteHTML(input.value);
      // Loading the post isn't a change Undo should take back.
      quill.history.clear();
      var sync = function () { input.value = quill.getLength() > 1 ? quill.root.innerHTML : ""; };
      // A change after loading is the form's too, so admin.js warns before it's left unsaved.
      quill.on("text-change", function () {
        sync();
        input.dispatchEvent(new Event("input", { bubbles: true }));
      });
      var form = el.closest("form");
      if (form) form.addEventListener("submit", sync, true);
    });
  }

  // Repeatable rows: a [data-add-row] button clones the form's
  // <template data-row-template>, replacing __i__ with a fresh index.
  var counter = Date.now() % 100000;
  document.addEventListener("click", function (e) {
    var add = e.target.closest("[data-add-row]");
    if (add) {
      var form = add.closest("form");
      var tpl = form.querySelector("template[data-row-template]");
      var list = form.querySelector("[data-rows]");
      var html = tpl.innerHTML.replace(/__i__/g, String(counter++));
      list.insertAdjacentHTML("beforeend", html);
      var row = list.lastElementChild;
      var num = row.querySelector("[data-number]");
      if (num) num.value = list.querySelectorAll("[data-row]").length; // next day number
      var first = row.querySelector("input:not([type=hidden]), textarea");
      if (first && !num) first.focus();
      return;
    }
    var remove = e.target.closest("[data-remove-row]");
    if (remove) {
      var r = remove.closest("[data-row]");
      if (r) r.remove();
    }
  });

  // Slug autofill: typing in [data-slug-source] fills an empty or untouched
  // [data-slug-target] in the same form.
  function slugify(s) {
    return s.toLowerCase().normalize("NFD").replace(/[̀-ͯ]/g, "")
      .replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 120);
  }
  document.addEventListener("input", function (e) {
    var src = e.target.closest && e.target.closest("[data-slug-source]");
    if (src) {
      var target = src.form && src.form.querySelector("[data-slug-target]");
      if (target && (target.value === "" || target.dataset.auto === "1")) {
        target.value = slugify(src.value);
        target.dataset.auto = "1";
      }
      return;
    }
    if (e.target.matches && e.target.matches("[data-slug-target]")) e.target.dataset.auto = "0";
  });

  // Length hints: inputs with data-count-to="70" show "n / 70".
  function initCounters(scope) {
    scope.querySelectorAll("[data-count-to]:not([data-ready])").forEach(function (el) {
      el.setAttribute("data-ready", "");
      var out = document.createElement("small");
      out.className = "count-hint";
      el.insertAdjacentElement("afterend", out);
      var max = +el.getAttribute("data-count-to");
      var update = function () {
        out.textContent = el.value.length + " / " + max;
        out.classList.toggle("over", el.value.length > max);
      };
      el.addEventListener("input", update);
      update();
    });
  }

  function init(scope) { initQuill(scope); initCounters(scope); }
  document.addEventListener("DOMContentLoaded", function () { init(document); });
  document.addEventListener("htmx:afterSettle", function (e) { init(e.target); });
})();
