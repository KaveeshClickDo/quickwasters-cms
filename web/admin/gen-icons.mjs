// Generates views/icons_gen.go from lucide icon data (ISC licence).
//   node web/admin/gen-icons.mjs <lucide-react>/dist/esm/icons web/admin/views/icons_gen.go
import { pathToFileURL } from "node:url";
import fs from "node:fs";
const [, , iconDir, out] = process.argv;
const names = ["layout-dashboard","map","folder-tree","book-open","folder","message-circle-question","star","image","globe","list","users","log-out","moon","sun","chevrons-left","chevrons-right","menu","x","arrow-right","arrow-left","external-link","plus","search","eye","pen-line","trash-2","copy","circle-check","triangle-alert","image-plus","upload","clock-3","hash","link","file-text","sparkles","calendar","dollar-sign","list-checks","route","settings","house","check","grip-vertical","inbox","mail","lock-keyhole","rotate-ccw","save","eye-off","phone","download","send","sticky-note","video","map-pin"];
const esc = (v) => String(v).replace(/&/g,"&amp;").replace(/"/g,"&quot;").replace(/</g,"&lt;");
let body = "";
for (const name of names) {
  const file = `${iconDir}/${name}.js`;
  if (!fs.existsSync(file)) { console.error("missing", name); process.exit(1); }
  // lucide-react 0.4xx exports createLucideIcon(name, iconNode); newer ones export __iconNode.
  const mod = await import(pathToFileURL(file).href).catch(() => ({}));
  let __iconNode = mod.__iconNode;
  if (!__iconNode) {
    const src = fs.readFileSync(file, "utf8");
    const m = src.match(/createLucideIcon\("[^"]+",\s*(\[[\s\S]*\])\);/);
    __iconNode = Function(`"use strict"; return (${m[1]});`)();
  }
  const inner = __iconNode.map(([tag, attrs]) => `<${tag} ${Object.entries(attrs).filter(([k]) => k !== "key").map(([k, v]) => `${k}="${esc(v)}"`).join(" ")}/>`).join("");
  body += `\t${JSON.stringify(name)}: ${JSON.stringify(inner)},\n`;
}
fs.writeFileSync(out, `// Code generated from lucide (https://lucide.dev, ISC licence) icon data; DO NOT EDIT.
// To add an icon, extend the list in web/admin/gen-icons.mjs and run it (see web/admin/README.md).

package views

var iconPaths = map[string]string{
${body}}
`);
