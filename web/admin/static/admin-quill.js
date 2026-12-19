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
      href.addEventListener("input", function () { fieldError(hrefField, ""); });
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

  // ---- Pictures -----------------------------------------------------------------
  // Quill's own picture keeps only its alt, width and height. This one keeps
  // its title and its WordPress placement class too (alignleft, aligncenter,
  // alignright: the blog's CSS places them), so opening and saving an
  // imported post leaves its pictures where they were. A picture with a
  // caption is WordPress's figure, kept whole as one block.

  var BaseImage = Quill.import("formats/image");
  var IMAGE_ATTRIBUTES = ["alt", "title", "width", "height", "class"];
  var PICTURE_TYPES = ["image/jpeg", "image/png", "image/webp"];
  var MAX_PICTURE = 10 * 1024 * 1024;
  var PLACEMENTS = [
    { value: "", label: "In the text" },
    { value: "alignleft", label: "Left" },
    { value: "aligncenter", label: "Centre" },
    { value: "alignright", label: "Right" }
  ];
  var SIZES = [
    { value: "300", label: "Small", hint: "300 px" },
    { value: "500", label: "Medium", hint: "500 px" },
    { value: "800", label: "Large", hint: "the column" },
    { value: "full", label: "Full", hint: "its own size" }
  ];

  function setAttribute(node, name, value) {
    // An empty alt says "decorative", so it stays; any other empty value goes.
    if (value || (name === "alt" && value === "")) node.setAttribute(name, value);
    else node.removeAttribute(name);
  }

  class Picture extends BaseImage {
    static formats(node) {
      var f = {};
      IMAGE_ATTRIBUTES.forEach(function (a) { if (node.hasAttribute(a)) f[a] = node.getAttribute(a); });
      return f;
    }
    format(name, value) {
      if (IMAGE_ATTRIBUTES.indexOf(name) < 0) {
        super.format(name, value);
        return;
      }
      setAttribute(this.domNode, name, value);
    }
  }
  Quill.register(Picture, true);

  var BlockEmbed = Quill.import("blots/block/embed");
  class Figure extends BlockEmbed {
    static create(value) {
      var node = super.create();
      var v = value || {};
      node.setAttribute("class", "wp-caption" + (v.align ? " " + v.align : ""));
      // Its caption is changed in the picture box, not typed into the page.
      node.setAttribute("contenteditable", "false");
      var img = document.createElement("img");
      img.setAttribute("src", BaseImage.sanitize(v.src || ""));
      ["alt", "title", "width", "height"].forEach(function (a) { setAttribute(img, a, v[a] == null ? null : v[a]); });
      var caption = document.createElement("figcaption");
      caption.className = "wp-caption-text";
      caption.textContent = v.caption || "";
      node.appendChild(img);
      node.appendChild(caption);
      return node;
    }
    static value(node) {
      var img = node.querySelector("img");
      var caption = node.querySelector("figcaption");
      var v = { src: img ? img.getAttribute("src") : "", caption: caption ? caption.textContent : "", align: placementOf(node.getAttribute("class")) };
      ["alt", "title", "width", "height"].forEach(function (a) { if (img && img.hasAttribute(a)) v[a] = img.getAttribute(a); });
      return v;
    }
  }
  Figure.blotName = "figure";
  Figure.tagName = "FIGURE";
  Quill.register(Figure, true);

  function placementOf(classes) {
    var m = String(classes || "").match(/\balign(left|right|center)\b/);
    return m ? m[0] : "";
  }

  // pictureAt describes the picture (or captioned picture) node, for the box.
  function pictureAt(quill, node) {
    var figure = node.closest("figure");
    var blot = Quill.find(figure || node);
    if (!blot || !quill.root.contains(figure || node)) return null;
    var img = figure ? figure.querySelector("img") : node;
    var v = figure ? Figure.value(figure) : Object.assign({ src: img.getAttribute("src") }, Picture.formats(img), { align: placementOf(img.getAttribute("class")), caption: "" });
    v.naturalWidth = img.naturalWidth;
    v.naturalHeight = img.naturalHeight;
    return { index: blot.offset(quill.scroll), figure: !!figure, node: figure || node, value: v };
  }

  // sized returns the width and height for a size choice, keeping the shape.
  function sized(choice, natW, natH, curW, curH) {
    var w = natW, h = natH;
    if (!(w > 0 && h > 0)) {
      w = +curW;
      h = +curH;
    }
    if (!(w > 0 && h > 0)) return null;
    var want = choice === "full" ? w : Math.min(+choice || w, w);
    return { width: String(Math.round(want)), height: String(Math.round(want * h / w)) };
  }

  function segmented(name, options, chosen, label) {
    var group = el("fieldset", { "class": "field full segmented-field" }, [el("legend", { "class": "field-label", text: label })]);
    var row = el("div", { "class": "segmented" });
    options.forEach(function (o) {
      var input = el("input", { type: "radio", name: name, value: o.value, checked: o.value === chosen });
      row.appendChild(el("label", { title: o.hint || "" }, [input, el("span", { text: o.label })]));
    });
    group.appendChild(row);
    return group;
  }

  function uploadPicture(url, file, alt) {
    var shrink = window.QwShrink ? window.QwShrink.picture(file) : Promise.resolve(file);
    return shrink.then(function (f) {
      if (f.size > MAX_PICTURE) throw new Error("This picture is over 10 MB even made smaller: use a smaller one.");
      return send(url, f, alt);
    });
  }

  function send(url, file, alt) {
    var body = new FormData();
    body.append("image", file, file.name || "picture");
    body.append("alt", alt);
    return fetch(url, { method: "POST", body: body, credentials: "same-origin", headers: { Accept: "application/json" } })
      .then(function (res) {
        return res.json().catch(function () { return {}; }).then(function (data) {
          if (!res.ok || !data.url) throw new Error(data.error || "The picture couldn't be uploaded (" + res.status + "). Please try again.");
          return data;
        });
      });
  }

  function notice(title, text) {
    return openDialog(title, "", function (body, done) {
      var ok = el("button", { type: "button", "class": "btn btn-primary", text: "OK" });
      ok.addEventListener("click", function () { done(null); });
      body.appendChild(el("p", { "class": "confirm-text", text: text }));
      body.appendChild(el("div", { "class": "form-actions" }, [ok]));
    });
  }

  // editPicture opens the picture box: for a new picture at the selection (from
  // the toolbar, or a pasted or dropped file), or for the picture clicked.
  function editPicture(quill, opts) {
    opts = opts || {};
    var uploadURL = quill.container.getAttribute("data-upload-url") || "";
    var current = opts.current || null;
    var range = opts.range || quill.getSelection(true) || { index: Math.max(quill.getLength() - 1, 0), length: 0 };
    if (!uploadURL && !current) {
      notice("Save the post first", "Pictures are kept in the post's own folder, so create the post first, then add its pictures.").then(function () { quill.focus(); });
      return;
    }
    var v = current ? current.value : { alt: null, title: "", caption: "", align: "aligncenter" };
    var file = opts.file || null;
    var objectURL = "";

    openDialog(current ? "Edit picture" : "Add picture", "Alt text helps people using screen readers, and search engines.", function (body, done, form) {
      var preview = el("img", { "class": "picture-preview", alt: "" });
      var previewWrap = el("div", { "class": "picture-preview-wrap full" }, [preview]);
      var showFile = function (f) {
        if (objectURL) URL.revokeObjectURL(objectURL);
        objectURL = URL.createObjectURL(f);
        preview.src = objectURL;
        previewWrap.hidden = false;
      };
      if (file) showFile(file);
      else if (current) preview.src = v.src;
      else previewWrap.hidden = true;

      var chooser = el("input", { type: "file", name: "image", accept: PICTURE_TYPES.join(",") });
      var chooserField = field(current ? "Replace with another picture" : "Picture", chooser, "JPEG, PNG or WebP, up to 10 MB." + (current ? " Leave empty to keep this one." : ""));
      if (file && !current) chooserField.hidden = true;
      chooser.addEventListener("change", function () {
        fieldError(chooserField, "");
        if (chooser.files[0]) {
          file = chooser.files[0];
          showFile(file);
        }
      });

      var decorative = el("input", { type: "checkbox", name: "decorative", checked: v.alt === "" });
      var alt = el("input", { type: "text", name: "alt", maxlength: "300", autocomplete: "off", value: v.alt || "", disabled: v.alt === "" });
      var altField = field("Alt text", alt, "What the picture shows, in a few words, such as \"Three sofas loaded in our van\".");
      decorative.addEventListener("change", function () {
        alt.disabled = decorative.checked;
        if (decorative.checked) fieldError(altField, "");
      });
      alt.addEventListener("input", function () { fieldError(altField, ""); });
      var decorativeField = el("label", { "class": "check-field full" }, [decorative, el("span", { text: "Decorative: it adds nothing to the text (no alt text)" })]);
      var title = el("input", { type: "text", name: "title", maxlength: "200", autocomplete: "off", value: v.title || "" });
      var caption = el("input", { type: "text", name: "caption", maxlength: "300", autocomplete: "off", value: v.caption || "" });

      var sizes = SIZES.slice();
      var chosenSize = current ? "as-is" : "800";
      if (current) {
        var cw = v.width || "";
        var match = SIZES.filter(function (s) { return s.value === String(cw); })[0];
        if (match) chosenSize = match.value;
        else sizes.unshift({ value: "as-is", label: cw ? "As it is (" + cw + " px)" : "As it is" });
      }
      var grid = el("div", { "class": "form-grid" }, [
        previewWrap,
        chooserField,
        altField,
        decorativeField,
        field("Title", title, "Optional: shown when the mouse rests on the picture."),
        field("Caption", caption, "Optional: shown under the picture."),
        segmented("placement", PLACEMENTS, current ? v.align || "" : "aligncenter", "Placement"),
        segmented("size", sizes, chosenSize, "Size")
      ]);
      var problem = el("p", { "class": "callout callout-danger", role: "alert", hidden: true });
      var remove = current ? el("button", { type: "button", "class": "btn btn-danger-outline", text: "Remove picture" }) : null;
      var cancel = el("button", { type: "button", "class": "btn btn-secondary", text: "Cancel" });
      var save = el("button", { type: "submit", "class": "btn btn-primary", text: current ? "Save picture" : "Add picture" });
      body.appendChild(grid);
      body.appendChild(problem);
      body.appendChild(el("div", { "class": "form-actions" }, [remove, el("span", { "class": "grow" }), cancel, save]));
      cancel.addEventListener("click", function () { done(null); });
      if (remove) remove.addEventListener("click", function () { done({ remove: true }); });

      form.addEventListener("submit", function (e) {
        e.preventDefault();
        problem.hidden = true;
        fieldError(chooserField, "");
        fieldError(altField, "");
        var ok = true;
        if (!current && !file) {
          fieldError(chooserField, "Choose the picture to add.");
          chooserField.hidden = false;
          ok = false;
        } else if (file && PICTURE_TYPES.indexOf(file.type) < 0) {
          fieldError(chooserField, "Use a JPEG, PNG or WebP picture.");
          chooserField.hidden = false;
          ok = false;
        }
        var altText = alt.value.replace(/\s+/g, " ").trim();
        if (!decorative.checked && !altText) {
          fieldError(altField, "Say what the picture shows, or tick Decorative.");
          if (ok) alt.focus();
          ok = false;
        }
        if (!ok) return;
        var result = {
          alt: decorative.checked ? "" : altText,
          title: title.value.trim(),
          caption: caption.value.replace(/\s+/g, " ").trim(),
          align: (form.querySelector("input[name=placement]:checked") || {}).value || "",
          size: (form.querySelector("input[name=size]:checked") || {}).value || "800"
        };
        if (!file) {
          done(result);
          return;
        }
        save.disabled = true;
        save.textContent = "Uploading…";
        uploadPicture(uploadURL, file, result.alt).then(function (data) {
          result.src = data.url;
          result.naturalWidth = data.width;
          result.naturalHeight = data.height;
          done(result);
        }, function (err) {
          problem.textContent = err.message;
          problem.hidden = false;
          save.disabled = false;
          save.textContent = current ? "Save picture" : "Add picture";
        });
      });
    }).then(function (res) {
      if (objectURL) URL.revokeObjectURL(objectURL);
      quill.focus();
      if (!res) {
        quill.setSelection(current ? current.index : range.index, 0, "silent");
        return;
      }
      if (res.remove) {
        quill.deleteText(current.index, 1, "user");
        quill.setSelection(current.index, 0, "silent");
        return;
      }
      var src = res.src || v.src;
      var choice = res.size === "as-is" ? (v.width ? String(v.width) : "full") : res.size;
      var size = res.src ? sized(choice, res.naturalWidth, res.naturalHeight) : sized(choice, v.naturalWidth, v.naturalHeight, v.width, v.height);
      var attrs = { alt: res.alt, title: res.title || null, width: size ? size.width : null, height: size ? size.height : null };
      // A picture inside a link keeps its link.
      var link = current && !current.figure ? quill.getFormat(current.index, 1).link : null;
      if (link) attrs.link = link;
      var at = current ? current.index : range.index;
      if (!current && range.length) quill.deleteText(at, range.length, "user");
      if (res.caption) {
        placePicture(quill, at, current, { figure: { src: src, alt: res.alt, title: res.title, width: attrs.width, height: attrs.height, align: res.align, caption: res.caption } }, "user");
      } else {
        placePicture(quill, at, current, { image: src, attrs: Object.assign({}, attrs, { "class": res.align || null }) }, "user");
      }
      var sel = quill.getSelection();
      quill.setSelection(sel ? sel.index : at + 1, 0, "silent");
    });
  }

  // placePicture puts a picture (pic.image with pic.attrs, or a captioned
  // pic.figure) at index, in place of current when there is one. Quill 1
  // places a block (the captioned figure) right with insertEmbed, splitting the
  // line it lands in, but not inside a combined change, so these are separate
  // steps; the editor's history keeps them as one.
  function placePicture(quill, at, current, pic, source) {
    // The picture being replaced is found again by its element, as the text
    // may have changed since the box opened.
    var indexOf = function (node) {
      var b = node && quill.root.contains(node) ? Quill.find(node) : null;
      return b ? b.offset(quill.scroll) : -1;
    };
    if (current && indexOf(current.node) >= 0) at = indexOf(current.node);
    if (pic.figure) {
      quill.insertEmbed(at, "figure", pic.figure, source);
      var old = current ? indexOf(current.node) : -1;
      if (old < 0) return;
      var line = current.figure ? null : quill.getLine(old)[0];
      quill.deleteText(old, 1, source);
      // A picture that was alone on its line leaves the line empty: it goes too.
      if (line && line.domNode.parentNode && line.domNode.tagName === "P" && line.length() === 1) {
        quill.deleteText(line.offset(quill.scroll), 1, source);
      }
      return;
    }
    if (current) {
      quill.deleteText(at, 1, source);
      // A captioned block becomes a picture on a line of its own.
      if (current.figure) quill.insertText(at, "\n", source);
    }
    quill.insertEmbed(at, "image", pic.image, source);
    quill.formatText(at, 1, pic.attrs, source);
  }

  function imageFiles(list) {
    return Array.prototype.filter.call(list || [], function (f) { return /^image\//.test(f.type); });
  }

  function setupPictures(quill) {
    var root = quill.root;
    // Clicking a picture opens its box.
    root.addEventListener("click", function (e) {
      var img = e.target.closest && e.target.closest("img, figure");
      if (!img || !root.contains(img)) return;
      var node = img.tagName === "FIGURE" ? img.querySelector("img") || img : img;
      var current = pictureAt(quill, node);
      if (!current) return;
      e.preventDefault();
      editPicture(quill, { current: current });
    });
    // A pasted picture file opens the box with it, before Quill would keep it
    // inside the text.
    root.addEventListener("paste", function (e) {
      var files = imageFiles(e.clipboardData && e.clipboardData.files);
      if (!files.length) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      editPicture(quill, { file: files[0], range: quill.getSelection(true) });
    }, true);
    // So does a dropped one, where it was dropped.
    root.addEventListener("dragover", function (e) {
      if (e.dataTransfer && Array.prototype.indexOf.call(e.dataTransfer.types || [], "Files") >= 0) e.preventDefault();
    });
    root.addEventListener("drop", function (e) {
      var files = imageFiles(e.dataTransfer && e.dataTransfer.files);
      if (!files.length) return;
      e.preventDefault();
      var range = null;
      var caret = document.caretRangeFromPoint ? document.caretRangeFromPoint(e.clientX, e.clientY) : null;
      if (caret) {
        var blot = Quill.find(caret.startContainer, true);
        if (blot && root.contains(caret.startContainer)) {
          range = { index: blot.offset(quill.scroll) + (caret.startContainer.nodeType === 3 ? caret.startOffset : 0), length: 0 };
        }
      }
      editPicture(quill, { file: files[0], range: range || quill.getSelection(true) });
    });
    // Pictures that come inside pasted text as data (from Word, say) are
    // uploaded as files, keeping their alt text; without an upload address (a
    // post not created yet) they stay as they are.
    var busy = false;
    quill.on("text-change", function (delta, old, source) {
      if (source !== "user" || busy) return;
      var uploadURL = quill.container.getAttribute("data-upload-url");
      if (!uploadURL || !root.querySelector('img[src^="data:"]')) return;
      busy = true;
      var next = function () {
        var img = root.querySelector('img[src^="data:"]');
        var blot = img && Quill.find(img);
        if (!blot) {
          busy = false;
          return;
        }
        fetch(img.getAttribute("src")).then(function (r) { return r.blob(); }).then(function (blob) {
          if (PICTURE_TYPES.indexOf(blob.type) < 0) throw new Error("not a picture type the site keeps");
          var ext = blob.type.split("/")[1].replace("jpeg", "jpg");
          return uploadPicture(uploadURL, new File([blob], "pasted." + ext, { type: blob.type }), img.getAttribute("alt") || "");
        }).then(function (data) {
          var b = Quill.find(img);
          if (!b || !root.contains(img)) return;
          var at = b.offset(quill.scroll);
          var attrs = Picture.formats(img);
          if (!attrs.width) {
            attrs.width = String(data.width);
            attrs.height = String(data.height);
          }
          var link = quill.getFormat(at, 1).link;
          if (link) attrs.link = link;
          placePicture(quill, at, { figure: false, node: img }, { image: data.url, attrs: attrs }, "api");
        }).catch(function () {
          img.setAttribute("data-not-uploaded", "");
        }).then(function () {
          // One at a time; one that failed is left and not tried again.
          if (root.querySelector('img[src^="data:"]:not([data-not-uploaded])')) next();
          else busy = false;
        });
      };
      next();
    });
  }

  // ---- Tools ------------------------------------------------------------------
  // Undo and redo, a horizontal line, the HTML view, full screen, a name on
  // every button, Ctrl+K for links, and under the editor its word count and
  // reading time and a few checks.

  var icons = Quill.import("ui/icons");
  icons.undo = '<svg viewBox="0 0 18 18"><polygon class="ql-fill ql-stroke" points="6 10 4 12 2 10 6 10"/><path class="ql-stroke" d="M8.09,13.91A4.6,4.6,0,0,0,9,14,5,5,0,1,0,4,9"/></svg>';
  icons.redo = '<svg viewBox="0 0 18 18"><polygon class="ql-fill ql-stroke" points="12 10 14 12 16 10 12 10"/><path class="ql-stroke" d="M9.91,13.91A4.6,4.6,0,0,1,9,14a5,5,0,1,1,5-5"/></svg>';
  icons.divider = '<svg viewBox="0 0 18 18"><line class="ql-stroke" x1="2" x2="16" y1="9" y2="9"/><line class="ql-stroke ql-thin" x1="5" x2="13" y1="5" y2="5"/><line class="ql-stroke ql-thin" x1="5" x2="13" y1="13" y2="13"/></svg>';
  icons.source = '<span class="qw-tool-text">HTML</span>';
  icons.fullscreen = '<svg viewBox="0 0 18 18"><polyline class="ql-stroke" points="3 7 3 3 7 3"/><polyline class="ql-stroke" points="11 3 15 3 15 7"/><polyline class="ql-stroke" points="15 11 15 15 11 15"/><polyline class="ql-stroke" points="7 15 3 15 3 11"/></svg>';

  class Divider extends BlockEmbed {}
  Divider.blotName = "divider";
  Divider.tagName = "HR";
  Quill.register(Divider, true);

  // What each button is called, as its tooltip and for screen readers.
  var BUTTON_NAMES = [
    [".ql-undo", "Undo (Ctrl+Z)"], [".ql-redo", "Redo (Ctrl+Y)"], [".ql-header .ql-picker-label", "Heading"],
    [".ql-bold", "Bold (Ctrl+B)"], [".ql-italic", "Italic (Ctrl+I)"], [".ql-underline", "Underline (Ctrl+U)"], [".ql-strike", "Strikethrough"],
    ['.ql-script[value="sub"]', "Subscript, as in CO₂"], ['.ql-script[value="super"]', "Superscript, as in m²"],
    [".ql-color .ql-picker-label", "Text colour"], [".ql-align .ql-picker-label", "Alignment"],
    ['.ql-list[value="ordered"]', "Numbered list"], ['.ql-list[value="bullet"]', "Bulleted list"],
    [".ql-blockquote", "Quote"], [".ql-code-block", "Code"], [".ql-link", "Link (Ctrl+K)"], [".ql-image", "Picture"],
    [".ql-divider", "Horizontal line"], [".ql-clean", "Clear formatting"], [".ql-source", "HTML view"], [".ql-fullscreen", "Full screen (Esc to leave)"]
  ];

  function nameButtons(toolbar) {
    BUTTON_NAMES.forEach(function (n) {
      toolbar.querySelectorAll(n[0]).forEach(function (b) {
        b.setAttribute("title", n[1]);
        b.setAttribute("aria-label", n[1]);
      });
    });
  }

  // prettyHTML puts each block on its own line, for the HTML view.
  function prettyHTML(html) {
    return html
      .replace(/(<\/(p|h[1-6]|li|blockquote|pre|figure|ul|ol)>|<hr>|<(ul|ol)>)/g, function (m) { return m + "\n"; })
      .replace(/\n+$/, "");
  }

  var WORDS_PER_MINUTE = 220; // as the post's page counts

  function wordCount(quill) {
    var text = quill.getText().trim();
    return text ? text.split(/\s+/).length : 0;
  }

  function isOwnLink(href) {
    return /^\/(?!\/)/.test(href) || OWN_SITE.test(href);
  }

  // checks lists what the text could do better, for search engines and
  // people using screen readers, as [kind, text, action] items.
  function checks(quill) {
    var root = quill.root;
    var out = [];
    var noAlt = root.querySelectorAll("img:not([alt])");
    if (noAlt.length) {
      out.push(["warn", (noAlt.length === 1 ? "1 picture has" : noAlt.length + " pictures have") + " no alt text: say what it shows, or mark it decorative.", "picture"]);
    } else if (root.querySelector("img")) {
      out.push(["ok", "Every picture has alt text, or is marked decorative."]);
    }
    var last = 1;
    var problem = "";
    root.querySelectorAll("h1, h2, h3, h4, h5, h6").forEach(function (h) {
      var n = +h.tagName.charAt(1);
      var words = h.textContent.trim();
      if (words.length > 40) words = words.slice(0, 40) + "…";
      if (!problem && n === 1) problem = "\"" + words + "\" is a heading 1: the post's title is its heading 1, so use heading 2 for its sections.";
      else if (!problem && n > last + 1) problem = "\"" + words + "\" is a heading " + n + " after a heading " + last + ": use heading " + (last + 1) + ".";
      last = n;
    });
    if (problem) out.push(["warn", problem]);
    else if (root.querySelector("h2, h3, h4")) out.push(["ok", "The headings are in order."]);
    else if (wordCount(quill) > 300) out.push(["tip", "No headings yet: a long post reads better in sections, each under a heading 2."]);
    var own = 0, other = 0;
    root.querySelectorAll("a[href]").forEach(function (a) {
      var href = a.getAttribute("href");
      if (isOwnLink(href)) own++;
      else if (/^https?:/i.test(href)) other++;
    });
    if (own) out.push(["ok", (own === 1 ? "1 link" : own + " links") + " to the site's own pages" + (other ? ", " + other + " to other sites." : ".")]);
    else out.push(["tip", "No links to the site's own pages yet: a link to a service or area page helps readers and search engines."]);
    return out;
  }

  function setupTools(quill) {
    var toolbarModule = quill.getModule("toolbar");
    var toolbar = toolbarModule && toolbarModule.container;
    var wrap = quill.container.parentElement;
    if (!toolbar || !wrap) return;
    nameButtons(toolbar);
    wrap.classList.add("rich-tools");
    var tools = quill.qwTools = {};

    quill.keyboard.addBinding({ key: "K", shortKey: true }, function (range) {
      editLink(quill, range);
      return false;
    });

    // The HTML view: a text box with the post's HTML, back to the editor
    // with its changes, and always back before the form is sent.
    var source = el("textarea", { "class": "rich-source", spellcheck: "false", "aria-label": "The post's HTML" });
    var sourceNote = el("p", { "class": "rich-source-note", text: "The post's HTML. When the post is saved, what the site doesn't keep is removed: scripts, styles, other tags and attributes." });
    source.hidden = sourceNote.hidden = true;
    quill.container.insertAdjacentElement("afterend", source);
    source.insertAdjacentElement("beforebegin", sourceNote);
    var inSource = false;
    var showSource = function (on) {
      if (on === inSource) return;
      inSource = on;
      wrap.classList.toggle("is-source", on);
      toolbar.querySelector(".ql-source").classList.toggle("ql-active", on);
      if (on) {
        source.style.height = Math.max(quill.container.offsetHeight, 320) + "px";
        source.value = prettyHTML(quill.root.innerHTML);
        quill.container.style.display = "none";
        source.hidden = sourceNote.hidden = false;
        source.focus();
      } else {
        // Line breaks between tags go; any other is a space, as in HTML.
        quill.clipboard.dangerouslyPasteHTML(source.value.replace(/>\s*\n\s*</g, "><").replace(/\s*\n\s*/g, " "), "user");
        source.hidden = sourceNote.hidden = true;
        quill.container.style.display = "";
        quill.focus();
      }
    };
    tools.source = function () { showSource(!inSource); };
    var form = wrap.closest("form");
    if (form) form.addEventListener("submit", function () { showSource(false); }, true);

    // Full screen, left with the button or Escape.
    var full = false;
    var showFull = function (on) {
      if (on === full) return;
      full = on;
      wrap.classList.toggle("is-fullscreen", on);
      toolbar.querySelector(".ql-fullscreen").classList.toggle("ql-active", on);
      document.body.style.overflow = on ? "hidden" : "";
      quill.focus();
    };
    tools.fullscreen = function () { showFull(!full); };
    document.addEventListener("keydown", function (e) {
      if (full && e.key === "Escape" && !document.querySelector("dialog.qw-dialog[open]")) showFull(false);
    });

    // Under the editor: words, reading time and the checks.
    var status = el("p", { "class": "rich-status", "aria-live": "polite" });
    var list = el("ul", { "class": "rich-checks" });
    wrap.appendChild(status);
    wrap.appendChild(list);
    var timer = 0;
    var update = function () {
      timer = 0;
      var words = wordCount(quill);
      status.textContent = words.toLocaleString("en-GB") + (words === 1 ? " word" : " words") + " · about " + Math.max(1, Math.ceil(words / WORDS_PER_MINUTE)) + " min read";
      list.textContent = "";
      checks(quill).forEach(function (c) {
        var item = el("li", { "class": "check check-" + c[0] }, [el("span", { text: c[1] })]);
        if (c[2] === "picture") {
          var show = el("button", { type: "button", "class": "check-action", text: "Show the first" });
          show.addEventListener("click", function () {
            var img = quill.root.querySelector("img:not([alt])");
            var current = img && pictureAt(quill, img);
            if (!current) return;
            img.scrollIntoView({ block: "center" });
            editPicture(quill, { current: current });
          });
          item.appendChild(show);
        }
        list.appendChild(item);
      });
    };
    quill.on("text-change", function () {
      if (!timer) timer = setTimeout(update, 300);
    });
    // After the post is loaded into the editor, which is just after this.
    timer = setTimeout(update, 0);
  }

  // ---- Set-up ---------------------------------------------------------------

  // The toolbar's own buttons' handlers, given to Quill as it's built: Quill
  // attaches a button only to a handler, or a format, it knows then. In a
  // handler, this.quill is the editor.
  var handlers = {
    undo: function () { this.quill.history.undo(); },
    redo: function () { this.quill.history.redo(); },
    divider: function () {
      var range = this.quill.getSelection(true);
      this.quill.insertEmbed(range.index, "divider", true, "user");
      this.quill.setSelection(range.index + 1, 0, "silent");
    },
    source: function () { if (this.quill.qwTools) this.quill.qwTools.source(); },
    fullscreen: function () { if (this.quill.qwTools) this.quill.qwTools.fullscreen(); }
  };

  window.QwQuill = {
    handlers: handlers,
    // setup adds the editor's own parts to a new Quill.
    setup: function (quill) {
      var toolbar = quill.getModule("toolbar");
      if (toolbar) {
        toolbar.addHandler("link", function () { editLink(quill); });
        toolbar.addHandler("image", function () { editPicture(quill); });
      }
      setupLinkTooltip(quill);
      setupPictures(quill);
      setupTools(quill);
    },
    // For the browser checks.
    normaliseHref: normaliseHref
  };
})();
