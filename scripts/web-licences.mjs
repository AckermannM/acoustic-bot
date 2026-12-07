// Reads `pnpm licenses list --prod --json` on stdin and fails if a package's
// licence is not allowed. Licences are SPDX expressions: OR passes if either
// side is allowed, AND only if both are. Identifiers must match the
// allow-list exactly, so "GPL-2.0-only AND MIT" fails even though MIT is
// allowed.
//
// Licences given as font:ID are allowed only for font packages (@fontsource):
// a font is a separate work shipped alongside the program, not combined with
// its code.
//
// usage: pnpm licenses list --prod --json | node scripts/web-licences.mjs ID [ID...] [font:ID...]
import { readFileSync } from "node:fs";

const args = process.argv.slice(2);
const codeLicences = new Set(args.filter((a) => !a.startsWith("font:")));
const fontLicences = new Set([
  ...codeLicences,
  ...args.filter((a) => a.startsWith("font:")).map((a) => a.slice("font:".length)),
]);
const isFont = (name) => /^@fontsource(-variable)?\//.test(name);
// pnpm groups packages by licence: { "MIT": [{ name, versions, license }] }.
const groups = JSON.parse(readFileSync(0, "utf8"));

function permitted(expression, allowed) {
  const tokens = expression.replace(/[()]/g, " $& ").trim().split(/\s+/);
  let i = 0;
  const or = () => {
    let ok = and();
    while (tokens[i] === "OR") { i++; ok = and() || ok; }
    return ok;
  };
  const and = () => {
    let ok = atom();
    while (tokens[i] === "AND") { i++; ok = atom() && ok; }
    return ok;
  };
  const atom = () => {
    const t = tokens[i++];
    if (t === "(") { const ok = or(); i++; return ok; }
    // "WITH exception" never widens what a licence allows; judge the licence.
    if (tokens[i] === "WITH") i += 2;
    return allowed.has(t);
  };
  const ok = or();
  return ok && i === tokens.length;
}

let failed = false;
for (const [group, packages] of Object.entries(groups)) {
  for (const p of packages) {
    const licence = p.license ?? group;
    const ok = permitted(licence, isFont(p.name) ? fontLicences : codeLicences);
    console.log(`${ok ? "ok  " : "FAIL"}  ${p.name}@${p.versions.join(",")}: ${licence}`);
    if (!ok) failed = true;
  }
}
if (failed) {
  console.error("some npm packages are under licences not compatible with AGPL-3.0-or-later");
  process.exit(1);
}
