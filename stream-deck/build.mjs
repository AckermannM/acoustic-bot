// Builds the plugin: bundles the code into the .sdPlugin folder, writes the
// licence notices beside it, validates the folder against Elgato's manifest
// schema and packs it into dist/<uuid>.streamDeckPlugin.
//
// usage: [VERSION=X.Y.Z[-beta.N]] node build.mjs [--no-pack]
//   --no-pack: only fill the folder, e.g. to copy it into OpenDeck's
//   plugins folder while developing.
//   VERSION: the release version, stamped into the packed manifest in four
//   parts (scripts/release.mjs): X.Y.Z-beta.N is X.Y.Z.N, X.Y.Z is
//   X.Y.Z.1000. Without it the manifest keeps the repo's placeholder.
import { execFileSync } from "node:child_process";
import { cpSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { build } from "esbuild";
import { pluginVersion } from "../scripts/release.mjs";

const uuid = "io.github.ackermannm.acoustic-bot";
const folder = `${uuid}.sdPlugin`;
const pack = !process.argv.includes("--no-pack");
// Mapped before building, so a bad VERSION fails at once.
const version = process.env.VERSION ? pluginVersion(process.env.VERSION) : undefined;

rmSync(join(folder, "bin"), { recursive: true, force: true });

// The plugin: one ESM file for Node 20, with no node_modules beside it.
await build({
  entryPoints: ["src/main.ts"],
  outfile: join(folder, "bin/plugin.js"),
  bundle: true,
  platform: "node",
  target: "node20",
  format: "esm",
  // ws asks for these optional native helpers and does without them.
  external: ["bufferutil", "utf-8-validate"],
  banner: { js: "import { createRequire as __createRequire } from 'node:module'; const require = __createRequire(import.meta.url);" },
  legalComments: "none",
  logLevel: "warning",
});

// The property inspectors: one script per page, for the app's browser view.
const inspectors = readdirSync("src/inspector")
  .filter((f) => f.endsWith(".ts") && !["connection.ts", "panels.ts"].includes(f))
  .map((f) => join("src/inspector", f));
await build({
  entryPoints: inspectors,
  outdir: join(folder, "ui"),
  bundle: true,
  platform: "browser",
  target: "es2020",
  format: "iife",
  logLevel: "warning",
});

// The licences of what the bundle contains, which MIT asks to ship with it.
const groups = JSON.parse(execFileSync("pnpm", ["licenses", "list", "--prod", "--json"], { encoding: "utf8" }));
const notices = [
  "acoustic-bot for Stream Deck is under the MIT licence:",
  "",
  readFileSync("LICENSE", "utf8").trim(),
];
for (const p of Object.values(groups).flat().sort((a, b) => a.name.localeCompare(b.name))) {
  const dir = p.paths[0];
  const file = readdirSync(dir).find((f) => /^(licen[cs]e|copying)(\.|$)/i.test(f));
  if (!file) throw new Error(`${p.name} has no licence file to ship`);
  notices.push("", "-".repeat(72), `${p.name}@${p.versions.join(",")} (${p.license})`, "", readFileSync(join(dir, file), "utf8").trim());
}
writeFileSync(join(folder, "LICENSES.txt"), notices.join("\n") + "\n");

if (pack) {
  const streamdeck = (...args) => execFileSync("pnpm", ["exec", "streamdeck", ...args, "--no-update-check"], { stdio: "inherit" });
  const readManifest = (dir) => JSON.parse(readFileSync(join(dir, "manifest.json"), "utf8"));
  const writeManifest = (dir, manifest) => writeFileSync(join(dir, "manifest.json"), JSON.stringify(manifest, null, 2) + "\n");

  const tmp = mkdtempSync(join(tmpdir(), "acoustic-bot-stream-deck-"));
  try {
    // Pack a copy, so the release version stays out of the checked-in manifest.
    const staged = join(tmp, "pack", folder);
    cpSync(folder, staged, { recursive: true });
    if (version) writeManifest(staged, { ...readManifest(staged), Version: version });

    // Elgato's schema knows only Windows and macOS; the "linux" entry is for
    // OpenDeck (docs/stream-deck/opendeck-findings.md). Validate everything
    // else on a copy without it, then pack the copy with it.
    const copy = join(tmp, "validate", folder);
    cpSync(staged, copy, { recursive: true });
    const manifest = readManifest(copy);
    manifest.OS = manifest.OS.filter((os) => os.Platform !== "linux");
    writeManifest(copy, manifest);
    streamdeck("validate", copy);

    rmSync("dist", { recursive: true, force: true });
    console.log('\nPacking. The two errors about "OS" below are the linux entry, and expected:');
    streamdeck("pack", staged, "--output", "dist", "--ignore-validation", "--no-file-list");
    console.log(`Packed version ${readManifest(staged).Version}.`);
  } finally {
    rmSync(tmp, { recursive: true, force: true });
  }
}
