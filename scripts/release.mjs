// The release rules (docs/releasing.md): which git tags are releases, what
// each one publishes, and the checks a tag must pass before the release
// workflow publishes anything. Plain Node, no dependencies, so the workflow
// runs it on the runner's own Node. Tested by stream-deck/test/release.test.ts.
//
// usage: node scripts/release.mjs check-tag TAG NOTES_FILE
//          checks a release tag against this checkout; prints the release
//          as GitHub step outputs and writes its changelog section to
//          NOTES_FILE
//        node scripts/release.mjs check-pins
//          checks that the Compose files pin one released version (CI)
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

// MAJOR.MINOR.PATCH with an optional -beta.N, N from 1 to 999 so that the
// plugin's X.Y.Z.N sorts before the plain release's X.Y.Z.1000.
const VERSION = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-beta\.([1-9]\d{0,2}))?$/;
const FORMAT = "MAJOR.MINOR.PATCH or MAJOR.MINOR.PATCH-beta.N (N from 1 to 999)";

/**
 * @param {string} version
 * @returns {{major: string, minor: string, patch: string, beta: string | undefined} | undefined}
 */
function parse(version) {
  const m = VERSION.exec(version);
  if (!m) return undefined;
  const [, major, minor, patch, beta] = m;
  return { major, minor, patch, beta };
}

/**
 * What a release tag publishes.
 * @param {string} tag a git tag, such as v0.1.0-beta.1
 * @returns {{version: string, pluginVersion: string, prerelease: boolean, imageTags: string[]}}
 */
export function release(tag) {
  const version = tag.startsWith("v") ? tag.slice(1) : "";
  const v = parse(version);
  if (!v) throw new Error(`tag ${JSON.stringify(tag)} is not vMAJOR.MINOR.PATCH or vMAJOR.MINOR.PATCH-beta.N (N from 1 to 999)`);
  const prerelease = v.beta !== undefined;
  return {
    version,
    pluginVersion: pluginVersion(version),
    prerelease,
    imageTags: imageTags(version, v.major, v.minor, prerelease),
  };
}

/**
 * The Stream Deck plugin's four-part manifest version: X.Y.Z-beta.N is
 * X.Y.Z.N, and a plain X.Y.Z is X.Y.Z.1000, after its betas.
 * @param {string} version a release version without the v, such as 0.1.0-beta.1
 * @returns {string}
 */
export function pluginVersion(version) {
  const v = parse(version);
  if (!v) throw new Error(`version ${JSON.stringify(version)} is not ${FORMAT}`);
  return `${v.major}.${v.minor}.${v.patch}.${v.beta ?? 1000}`;
}

/**
 * A version's section of CHANGELOG.md (Keep a Changelog: "## [X.Y.Z] - date"),
 * without its heading, up to the next "## " heading or the link definitions
 * at the end. Undefined if there is none or it is empty.
 * @param {string} changelog the text of CHANGELOG.md
 * @param {string} version a release version without the v
 * @returns {string | undefined}
 */
export function changelogSection(changelog, version) {
  const lines = changelog.split("\n");
  const start = lines.findIndex((l) => l.startsWith(`## [${version}]`));
  if (start < 0) return undefined;
  const rest = lines.slice(start + 1);
  const end = rest.findIndex((l) => l.startsWith("## ") || /^\[[^\]]+\]:\s/.test(l));
  const section = rest.slice(0, end < 0 ? undefined : end).join("\n").trim();
  return section || undefined;
}

const REGISTRY = "ghcr.io/ackermannm/";

/**
 * The acoustic-bot images each Compose file names, as [file, image, tag].
 * Commented-out lines don't count.
 * @param {Record<string, string>} files Compose file path → its text
 * @returns {[string, string, string | undefined][]}
 */
function composeImages(files) {
  return Object.entries(files).flatMap(([file, text]) =>
    text.split("\n").flatMap((line) => {
      const m = /^\s*image:\s*["']?([^"'\s#]+)/.exec(line);
      if (!m || !m[1].startsWith(REGISTRY)) return [];
      const [image, tag] = m[1].split(":");
      return [/** @type {[string, string, string | undefined]} */ ([file, image, tag])];
    }),
  );
}

/**
 * What keeps the Compose files from pinning exactly this version: one line
 * per image pinned to another tag, and per file without an image of ours.
 * @param {Record<string, string>} files Compose file path → its text
 * @param {string} version a release version without the v
 * @returns {string[]}
 */
export function composePinProblems(files, version) {
  const images = composeImages(files);
  const problems = [];
  for (const file of Object.keys(files)) {
    if (!images.some(([f]) => f === file)) problems.push(`${file}: no ${REGISTRY} image`);
  }
  for (const [file, image, tag] of images) {
    if (tag !== version) problems.push(`${file}: ${image}:${tag ?? ""}, not ${version}`);
  }
  return problems;
}

const CHANGELOG = "CHANGELOG.md";
const COMPOSE = ["deploy/compose.yaml", "deploy/egress/compose.yaml"];

/** @param {(path: string) => string} read */
function composeFiles(read) {
  return Object.fromEntries(COMPOSE.map((f) => [f, read(f)]));
}

/**
 * @param {(path: string) => string} read
 * @param {string} version
 */
function changelogProblems(read, version) {
  return changelogSection(read(CHANGELOG), version) ? [] : [`${CHANGELOG} has no section for ${version}`];
}

/**
 * The checks a tag must pass before the release workflow publishes: its
 * format, the changelog section and the Compose pins. (That the commit is
 * on main is the workflow's own check.) Throws with every problem, one per
 * line.
 * @param {string} tag the git tag pushed
 * @param {(path: string) => string} read reads a file of the tagged commit
 * @returns {ReturnType<typeof release> & {notes: string}} the release, and its notes from the changelog
 */
export function checkTag(tag, read) {
  const r = release(tag);
  const problems = [...changelogProblems(read, r.version), ...composePinProblems(composeFiles(read), r.version)];
  if (problems.length) throw new Error(problems.join("\n"));
  return { ...r, notes: /** @type {string} */ (changelogSection(read(CHANGELOG), r.version)) };
}

/**
 * The check on every pull request: the Compose files pin one release
 * version, and the changelog has its section. Throws otherwise.
 * @param {(path: string) => string} read reads a file of the commit
 * @returns {string} the pinned version
 */
export function checkPins(read) {
  const tags = [...new Set(composeImages(composeFiles(read)).map(([, , tag]) => tag ?? ""))];
  if (tags.length === 0) throw new Error(`the Compose files name no ${REGISTRY} image`);
  if (tags.length !== 1) throw new Error(`the Compose files pin different versions: ${tags.join(", ")}`);
  const [version] = tags;
  pluginVersion(version); // throws unless it is a release version
  const problems = changelogProblems(read, version);
  if (problems.length) throw new Error(problems.join("\n"));
  return version;
}

// Before 1.0, beta and latest both follow the newest release. From 1.0,
// latest (with MAJOR and MAJOR.MINOR) follows the newest plain release and
// beta the newest beta.
/**
 * @param {string} version
 * @param {string} major
 * @param {string} minor
 * @param {boolean} prerelease
 */
function imageTags(version, major, minor, prerelease) {
  if (major === "0") return [version, "beta", "latest"];
  if (prerelease) return [version, "beta"];
  return [version, "latest", major, `${major}.${minor}`];
}

/** @param {string[]} argv */
function main([command, ...args]) {
  const root = join(fileURLToPath(import.meta.url), "../..");
  const read = (/** @type {string} */ path) => readFileSync(join(root, path), "utf8");
  try {
    if (command === "check-tag" && args.length === 2) {
      const r = checkTag(args[0], read);
      writeFileSync(args[1], r.notes + "\n");
      console.log(`version=${r.version}`);
      console.log(`plugin-version=${r.pluginVersion}`);
      console.log(`prerelease=${r.prerelease}`);
      console.log(`image-tags=${r.imageTags.join(" ")}`);
    } else if (command === "check-pins" && args.length === 0) {
      console.error(`The Compose files pin ${checkPins(read)}, which has a changelog section.`);
    } else {
      console.error("usage: node scripts/release.mjs check-tag TAG NOTES_FILE | check-pins");
      process.exitCode = 2;
    }
  } catch (err) {
    // One GitHub Actions error annotation per problem.
    for (const line of (err instanceof Error ? err.message : String(err)).split("\n")) console.error(`::error::${line}`);
    process.exitCode = 1;
  }
}

if (process.argv[1] === fileURLToPath(import.meta.url)) main(process.argv.slice(2));
