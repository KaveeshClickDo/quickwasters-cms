// The blog editor's own Quill parts, for Quill 1.3.7: a link that keeps its
// type and tab setting, and the box that sets them. Loaded after Quill and
// before admin-editor.js, which calls QwQuill.setup for each editor.
(function () {
  "use strict";
  if (!window.Quill) return;
  var Quill = window.Quill;

  // ---- Dialog -----------------------------------------------------------------
  // A native <dialog> dressed as the admin's modal: it keeps the focus inside,
  // and Escape closes it. build(body) fills the body; the promise ends with the
  // value given to close(), or null when the box is closed any other way.

  var CLOSE_ICON = '<svg xmlns="http://www.w3.org/2000/svg" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg>';

  function el(tag, attrs, children) {
    var node = document.createElement(tag);
    Object.keys(attrs || {}).forEach(function (k) {
      var v = attrs[k];
      if (v === false || v == null) return;
      if (k === "text") node.textContent = v;
      else if (k === "html") node.innerHTML = v; // only our own constant markup
      else node.setAttribute(k, v === true ? "" : v);
    });
    (children || []).forEach(function (c) { if (c) node.appendChild(c); });
    return node;
  }

  function openDialog(title, subtitle, build) {
    return new Promise(function (resolve) {
      var result = null;
      var dialog = el("dialog", { "class": "qw-dialog", "aria-label": title });
      var form = el("form", { "class": "modal", method: "dialog", novalidate: true });
      var close = el("button", { type: "button", "class": "icon-btn icon-btn-default", "aria-label": "Close", title: "Close", html: CLOSE_ICON });
      var header = el("header", { "class": "modal-header" }, [
        el("div", {}, [el("h2", { text: title }), subtitle ? el("p", { text: subtitle }) : null]),
        close
      ]);
      var body = el("div", { "class": "modal-body" });
      form.appendChild(header);
      form.appendChild(body);
      dialog.appendChild(form);
      var done = function (value) {
        result = value === undefined ? null : value;
        dialog.close();
      };
      close.addEventListener("click", function () { done(null); });
      // A click on the backdrop (the dialog element itself, outside the form) closes it.
      dialog.addEventListener("mousedown", function (e) { if (e.target === dialog) done(null); });
      // Escape closes this box only, not a modal behind it.
      dialog.addEventListener("keydown", function (e) { if (e.key === "Escape") e.stopPropagation(); });
      dialog.addEventListener("close", function () {
        dialog.remove();
        resolve(result);
      });
      build(body, done, form);
      document.body.appendChild(dialog);
      dialog.showModal();
      var first = body.querySelector("input:not([type=hidden]):not([type=checkbox]):not([type=radio]), textarea");
      if (first) first.focus();
    });
  }

  function field(label, control, hint) {
    return el("label", { "class": "field full" }, [
      el("span", { "class": "field-label", text: label }),
      control,
      hint ? el("small", { text: hint }) : null
    ]);
  }

  function fieldError(fieldNode, message) {
    var old = fieldNode.querySelector("em");
    if (old) old.remove();
    fieldNode.classList.toggle("has-error", !!message);
    var hint = fieldNode.querySelector("small");
    if (hint) hint.hidden = !!message;
    if (message) fieldNode.appendChild(el("em", { text: message }));
  }

  // ---- Links ------------------------------------------------------------------
  // Quill's own link opens every link in a new tab and drops any rel it didn't
  // write itself. This one keeps a link's target and rel as they are, so
  // opening and saving a post changes none of its links. Its value is the
  // address alone, or {href, target, rel} when the link has either.

  // The rel words a link may carry; richtext's policy keeps the same.
  var REL_WORDS = ["nofollow", "sponsored", "ugc", "noopener", "noreferrer"];
  // The link types the box offers. Google reads sponsored and ugc as hints
  // like nofollow, so a link has one of them at most.
  var LINK_TYPES = [
    { value: "", label: "Followed", hint: "A normal link: search engines follow it. Use it for the site's own pages and sources you trust." },
    { value: "nofollow", label: "Nofollow", hint: "Search engines don't follow it or count it as a vote for the page." },
    { value: "sponsored", label: "Sponsored", hint: "A paid link, an advert or an affiliate link." },
    { value: "ugc", label: "UGC", hint: "Written by someone else, such as a customer or a forum post." }
  ];

  function cleanRel(rel) {
    var seen = {};
    return String(rel || "").toLowerCase().split(/\s+/).filter(function (w) {
      if (REL_WORDS.indexOf(w) < 0 || seen[w]) return false;
      seen[w] = true;
      return true;
    }).join(" ");
  }

  function linkValue(value) {
    if (typeof value === "string") return { href: value, target: "", rel: "" };
    value = value || {};
    return { href: value.href || "", target: value.target === "_blank" ? "_blank" : "", rel: cleanRel(value.rel) };
  }

  function setLinkAttributes(node, v) {
    if (v.target) node.setAttribute("target", "_blank");
    else node.removeAttribute("target");
    if (v.rel) node.setAttribute("rel", v.rel);
    else node.removeAttribute("rel");
  }

  function linkFormat(node) {
    var v = { href: node.getAttribute("href"), target: node.getAttribute("target") === "_blank" ? "_blank" : "", rel: cleanRel(node.getAttribute("rel")) };
    return v.target || v.rel ? v : v.href;
  }

  var BaseLink = Quill.import("formats/link");
  class Link extends BaseLink {
    static create(value) {
      var v = linkValue(value);
      var node = super.create(v.href);
      setLinkAttributes(node, v);
      return node;
    }
    static formats(node) {
      return linkFormat(node);
    }
    format(name, value) {
      if (name !== this.statics.blotName || !value) {
        super.format(name, value);
        return;
      }
      var v = linkValue(value);
      this.domNode.setAttribute("href", this.constructor.sanitize(v.href));
      setLinkAttributes(this.domNode, v);
    }
  }
  Quill.register(Link, true);

  // The site's own addresses, written by hand or pasted from the live site,
  // are kept as paths, so they work on the test site and in the preview too.
  var OWN_SITE = /^(?:https?:)?\/\/(?:www\.)?quickwasters\.co\.uk(?=[/?#]|$)/i;

  // normaliseHref returns the address to keep, or "" when it isn't one.
  function normaliseHref(raw) {
    var href = String(raw || "").trim();
    if (!href) return "";
    if (OWN_SITE.test(href)) {
      href = href.replace(OWN_SITE, "") || "/";
      if (href.charAt(0) !== "/") href = "/" + href;
      return href;
    }
    if (/^(\/|#)/.test(href)) return href;
    if (/^(https?:\/\/|mailto:|tel:)/i.test(href)) return /\s/.test(href) ? "" : href;
    if (/^[^\s@\/:]+@[^\s@\/:]+\.[a-z]{2,}$/i.test(href)) return "mailto:" + href;
    if (/^(www\.)?[a-z0-9-]+(\.[a-z0-9-]+)+([\/?#].*)?$/i.test(href)) return "https://" + href;
    return "";
  }

  function isExternal(href) {
    return /^https?:\/\//i.test(href);
  }

  function relOf(type, newTab) {
    var words = [];
    if (type) words.push(type);
    if (newTab) words.push("noopener");
    return words.join(" ");
  }

  function typeOf(rel) {
    var words = cleanRel(rel).split(" ");
    if (words.indexOf("sponsored") >= 0) return "sponsored";
    if (words.indexOf("ugc") >= 0) return "ugc";
    if (words.indexOf("nofollow") >= 0) return "nofollow";
    return "";
  }

  // findLink returns the link at index and the range it covers, or null.
  function findLink(quill, index, length) {
    var found = quill.scroll.descendant(BaseLink, index);
    var link = found[0];
    if (!link) return null;
    var start = index - found[1];
    // The selection must stay inside the one link.
    if (length && index + length > start + link.length()) return null;
    return { blot: link, index: start, length: link.length() };
  }

  // editLink opens the link box for the selection: a new link on the selected
  // text (or on new text), or the link the cursor is in.
  function editLink(quill, at) {
    var range = at || quill.getSelection(true);
    if (!range) return;
    var current = findLink(quill, range.index, range.length);
    var v = current ? linkValue(Link.formats(current.blot.domNode)) : { href: "", target: "", rel: "" };
    var needsText = !current && range.length === 0;
    var tabTouched = !!current;

    openDialog(current ? "Edit link" : "Add link", current ? "" : "Links to the site's own pages open in the same tab.", function (body, done) {
      var href = el("input", { type: "text", name: "href", inputmode: "url", autocomplete: "off", spellcheck: "false", placeholder: "/about-us/ or https://…", value: v.href });
      var hrefField = field("Address", href, "A page of this site (/page/) or a full address (https://…).");
      var text = el("input", { type: "text", name: "text", autocomplete: "off" });
      var textField = needsText ? field("Text", text, "The words that show as the link. Left empty, the address is shown.") : null;
      var newTab = el("input", { type: "checkbox", name: "new_tab", checked: !!v.target });
      newTab.addEventListener("change", function () { tabTouched = true; });
      href.addEventListener("input", function () {
        if (!tabTouched) newTab.checked = isExternal(normaliseHref(href.value));
      });
      var tab = el("label", { "class": "check-field full" }, [newTab, el("span", { text: "Open in a new tab" })]);
      var chosen = typeOf(v.rel);
      var radios = LINK_TYPES.map(function (t) {
        var input = el("input", { type: "radio", name: "link_type", value: t.value, checked: t.value === chosen });
        return el("label", { "class": "choice" }, [input, el("span", {}, [el("strong", { text: t.label }), el("small", { text: t.hint })])]);
      });
      var types = el("fieldset", { "class": "field full choice-group" }, [el("legend", { "class": "field-label", text: "Link type" })].concat(radios));
      var grid = el("div", { "class": "form-grid" }, [hrefField, textField, tab, types]);
      var remove = current ? el("button", { type: "button", "class": "btn btn-danger-outline", text: "Remove link" }) : null;
      var cancel = el("button", { type: "button", "class": "btn btn-secondary", text: "Cancel" });
      var save = el("button", { type: "submit", "class": "btn btn-primary", text: current ? "Save link" : "Add link" });
      var actions = el("div", { "class": "form-actions" }, [remove, el("span", { "class": "grow" }), cancel, save]);
      body.appendChild(grid);
      body.appendChild(actions);
      cancel.addEventListener("click", function () { done(null); });
      if (remove) remove.addEventListener("click", function () { done({ remove: true }); });
      body.closest("form").addEventListener("submit", function (e) {
        e.preventDefault();
        var clean = normaliseHref(href.value);
        if (!clean) {
          fieldError(hrefField, href.value.trim() ? "Not an address: use /page/ for this site, or https://…" : "Type the address the link goes to.");
          href.focus();
          return;
        }
        var type = (body.querySelector("input[name=link_type]:checked") || {}).value || "";
        done({ href: clean, target: newTab.checked ? "_blank" : "", rel: relOf(type, newTab.checked), text: needsText ? text.value.trim() : "" });
      });
    }).then(function (res) {
      quill.focus();
      if (!res) {
        quill.setSelection(range.index, range.length, "silent");
        return;
      }
      var target = current || range;
      if (res.remove) {
        quill.formatText(target.index, target.length, "link", false, "user");
        quill.setSelection(target.index + target.length, 0, "silent");
        return;
      }
      var value = res.target || res.rel ? { href: res.href, target: res.target, rel: res.rel } : res.href;
      if (needsText) {
        var words = res.text || res.href.replace(/^mailto:|^tel:/, "");
        quill.insertText(range.index, words, "link", value, "user");
        quill.setSelection(range.index + words.length, 0, "silent");
      } else {
        quill.formatText(target.index, target.length, "link", value, "user");
        quill.setSelection(target.index + target.length, 0, "silent");
      }
    });
  }

  // The link tooltip Quill shows when the cursor is in a link: its Edit opens
  // the link box, and it says the link's type and tab setting.
  function setupLinkTooltip(quill) {
    var tooltip = quill.theme && quill.theme.tooltip;
    if (!tooltip) return;
    var edit = tooltip.edit;
    tooltip.edit = function (mode, preview) {
      if (mode === "link" && tooltip.linkRange) {
        var r = tooltip.linkRange;
        tooltip.hide();
        editLink(quill, { index: r.index, length: 0 });
        return;
      }
      edit.call(tooltip, mode, preview);
    };
    var flags = el("span", { "class": "qw-link-flags" });
    var preview = tooltip.root.querySelector("a.ql-preview");
    if (preview) preview.insertAdjacentElement("afterend", flags);
    quill.on("selection-change", function (range) {
      if (!range) return;
      var current = findLink(quill, range.index, 0);
      if (!current) {
        flags.textContent = "";
        return;
      }
      var v = linkValue(Link.formats(current.blot.domNode));
      var words = [];
      var type = typeOf(v.rel);
      words.push(type ? LINK_TYPES.filter(function (t) { return t.value === type; })[0].label.toLowerCase() : "followed");
      if (v.target) words.push("new tab");
      flags.textContent = words.join(" · ");
    });
  }

  // ---- Set-up ---------------------------------------------------------------

  window.QwQuill = {
    // setup adds the editor's own parts to a new Quill.
    setup: function (quill) {
      var toolbar = quill.getModule("toolbar");
      if (toolbar) toolbar.addHandler("link", function () { editLink(quill); });
      setupLinkTooltip(quill);
    },
    // For the browser checks.
    normaliseHref: normaliseHref
  };
})();
