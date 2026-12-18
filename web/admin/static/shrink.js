// Pictures made smaller in the browser before they're uploaded: at most 1920
// pixels on the longest side (the largest size the site shows), saved again
// as JPEG, or as WebP when the picture has see-through parts. A picture that
// wouldn't get smaller, or that the browser can't read, goes as it is. The
// server still checks every file, turns it upright, removes its metadata and
// makes its WebP sizes.
//
// QwShrink.picture(file) gives a promise of the file to send. A file input
// with data-shrink has its picture made smaller as soon as it's chosen, and
// says what was done in its field's hint.
(function () {
  "use strict";

  var MAX_SIDE = 1920;
  var QUALITY = 0.85;
  var SMALL = 300 * 1024; // a picture already this small and narrow enough goes as it is
  var TYPES = ["image/jpeg", "image/png", "image/webp"];

  function toBlob(canvas, type, quality) {
    return new Promise(function (resolve) { canvas.toBlob(resolve, type, quality); });
  }

  // seeThrough reports whether any pixel is less than fully opaque.
  function seeThrough(ctx, w, h) {
    var data = ctx.getImageData(0, 0, w, h).data;
    for (var i = 3; i < data.length; i += 4) {
      if (data[i] < 255) return true;
    }
    return false;
  }

  function renamed(name, type) {
    var ext = type === "image/webp" ? ".webp" : type === "image/png" ? ".png" : ".jpg";
    return String(name || "picture").replace(/\.[^.\/\\]*$/, "") + ext;
  }

  function picture(file) {
    if (!file || TYPES.indexOf(file.type) < 0 || !window.createImageBitmap) return Promise.resolve(file);
    return createImageBitmap(file, { imageOrientation: "from-image" }).then(function (bitmap) {
      var w = bitmap.width, h = bitmap.height;
      var scale = Math.min(1, MAX_SIDE / Math.max(w, h));
      if (scale === 1 && file.size <= SMALL) {
        bitmap.close();
        return file;
      }
      var canvas = document.createElement("canvas");
      canvas.width = Math.max(1, Math.round(w * scale));
      canvas.height = Math.max(1, Math.round(h * scale));
      var ctx = canvas.getContext("2d");
      ctx.imageSmoothingQuality = "high";
      ctx.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
      bitmap.close();
      var type = file.type !== "image/jpeg" && seeThrough(ctx, canvas.width, canvas.height) ? "image/webp" : "image/jpeg";
      return toBlob(canvas, type, QUALITY).then(function (blob) {
        // A browser that can't write WebP gives PNG instead; any type the
        // server doesn't take, or no gain, and the original goes.
        if (!blob || TYPES.indexOf(blob.type) < 0 || blob.size >= file.size) return file;
        return new File([blob], renamed(file.name, blob.type), { type: blob.type, lastModified: Date.now() });
      });
    }).catch(function () {
      return file; // a picture the browser can't read: the server decides
    });
  }

  function size(bytes) {
    return bytes >= 1024 * 1024 ? (bytes / 1024 / 1024).toFixed(1) + " MB" : Math.max(1, Math.round(bytes / 1024)) + " KB";
  }

  // A file input with data-shrink: its picture is made smaller once chosen;
  // the form's buttons wait meanwhile.
  document.addEventListener("change", function (e) {
    var input = e.target;
    if (!input.matches || !input.matches("input[type=file][data-shrink]") || !input.files || !input.files[0] || input.dataset.shrunk === "1") return;
    var original = input.files[0];
    var form = input.form;
    var buttons = form ? form.querySelectorAll("button[type=submit]") : [];
    var field = input.closest(".field");
    var hint = field && field.querySelector("small");
    if (hint && !hint.dataset.text) hint.dataset.text = hint.textContent;
    Array.prototype.forEach.call(buttons, function (b) { b.disabled = true; });
    if (hint) hint.textContent = "Making the picture smaller…";
    picture(original).then(function (out) {
      if (out !== original && window.DataTransfer) {
        var dt = new DataTransfer();
        dt.items.add(out);
        input.dataset.shrunk = "1";
        input.files = dt.files;
        input.dispatchEvent(new Event("change", { bubbles: true }));
        delete input.dataset.shrunk;
      }
      if (hint) {
        hint.textContent = out !== original
          ? "Made smaller for upload: " + size(original.size) + " → " + size(out.size) + "."
          : hint.dataset.text + (original.size ? " Sent as it is (" + size(original.size) + ")." : "");
      }
    }).then(function () {
      Array.prototype.forEach.call(buttons, function (b) { b.disabled = false; });
    });
  });

  window.QwShrink = { picture: picture, maxSide: MAX_SIDE };
})();
