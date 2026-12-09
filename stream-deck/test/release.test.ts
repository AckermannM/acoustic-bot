// The release rules in scripts/release.mjs: which tags are releases, what
// each one publishes, and the checks a tag must pass before anything is
// published (docs/releasing.md). They live outside the plugin, but run with
// its tests so a mistake shows on a pull request, not only on a tag.
import { describe, expect, it } from "vitest";
import { changelogSection, checkPins, checkTag, composePinProblems, pluginVersion, release } from "../../scripts/release.mjs";

describe("release", () => {
  it("reads a beta tag", () => {
    expect(release("v0.1.0-beta.1")).toEqual({
      version: "0.1.0-beta.1",
      pluginVersion: "0.1.0.1",
      prerelease: true,
      imageTags: ["0.1.0-beta.1", "beta", "latest"],
    });
  });

  it("sorts a plain release's plugin version after its betas", () => {
    expect(release("v1.0.0").pluginVersion).toBe("1.0.0.1000");
    expect(release("v1.2.3-beta.999").pluginVersion).toBe("1.2.3.999");
  });

  it("moves beta and latest to every release before 1.0", () => {
    expect(release("v0.4.2-beta.3").imageTags).toEqual(["0.4.2-beta.3", "beta", "latest"]);
  });

  it("from 1.0 moves latest, MAJOR and MAJOR.MINOR to a plain release", () => {
    expect(release("v1.0.0")).toMatchObject({
      prerelease: false,
      imageTags: ["1.0.0", "latest", "1", "1.0"],
    });
    expect(release("v2.3.1").imageTags).toEqual(["2.3.1", "latest", "2", "2.3"]);
  });

  it("from 1.0 moves only beta to a beta", () => {
    expect(release("v1.1.0-beta.2").imageTags).toEqual(["1.1.0-beta.2", "beta"]);
  });

  it.each([
    "0.1.0-beta.1",
    "v0.1",
    "v0.1.0-rc.1",
    "v0.1.0-beta",
    "v0.1.0-beta.0",
    "v0.1.0-beta.1000",
    "v01.0.0",
    "v0.1.0-beta.01",
    "v0.1.0+build",
    "v0.1.0-beta.1\n",
    "",
  ])("refuses %j", (tag) => {
    expect(() => release(tag)).toThrow(/vMAJOR\.MINOR\.PATCH/);
  });
});

describe("pluginVersion", () => {
  it("maps a version to the manifest's four parts", () => {
    expect(pluginVersion("0.1.0-beta.1")).toBe("0.1.0.1");
    expect(pluginVersion("1.0.0")).toBe("1.0.0.1000");
  });

  it.each(["v0.1.0-beta.1", "sha-6f0576f1a2b3", "dev"])("refuses %j", (version) => {
    expect(() => pluginVersion(version)).toThrow(/MAJOR\.MINOR\.PATCH/);
  });
});

describe("changelogSection", () => {
  const changelog = [
    "# Changelog",
    "",
    "## [Unreleased]",
    "",
    "## [0.2.0-beta.10] - 2027-03-01",
    "",
    "### Added",
    "",
    "- Not this one.",
    "",
    "## [0.2.0-beta.1] - 2027-02-01",
    "",
    "### Added",
    "",
    "- Discord.",
    "",
    "### Fixed",
    "",
    "- A **Queue** bug.",
    "",
    "## [0.1.0-beta.1] - 2026-12-09",
    "",
    "- The first beta.",
    "",
    "[0.2.0-beta.1]: https://github.com/AckermannM/acoustic-bot/releases/tag/v0.2.0-beta.1",
    "",
  ].join("\n");

  it("returns the version's section without its heading", () => {
    expect(changelogSection(changelog, "0.2.0-beta.1")).toBe(
      "### Added\n\n- Discord.\n\n### Fixed\n\n- A **Queue** bug.",
    );
  });

  it("leaves out the link definitions after the last section", () => {
    expect(changelogSection(changelog, "0.1.0-beta.1")).toBe("- The first beta.");
  });

  it.each(["0.3.0", "0.2.0-beta", "Unreleased"])("finds no section for %j", (version) => {
    expect(changelogSection(changelog, version)).toBeUndefined();
  });

  it("counts an empty section as none", () => {
    expect(changelogSection("## [1.0.0] - 2028-01-01\n\n## [0.9.0]\n\n- x\n", "1.0.0")).toBeUndefined();
  });
});

describe("composePinProblems", () => {
  const host = (tag: string) =>
    `services:\n  acoustic-bot:\n    image: ghcr.io/ackermannm/acoustic-bot:${tag}\n    restart: unless-stopped\n`;
  const egress = (tag: string) =>
    `services:\n  acoustic-bot-egress:\n    # image: ghcr.io/ackermannm/acoustic-bot-egress:main\n    image: "ghcr.io/ackermannm/acoustic-bot-egress:${tag}"\n`;

  it("passes when every file pins exactly the version", () => {
    expect(
      composePinProblems({ "deploy/compose.yaml": host("0.1.0-beta.1"), "deploy/egress/compose.yaml": egress("0.1.0-beta.1") }, "0.1.0-beta.1"),
    ).toEqual([]);
  });

  it("names each image pinned to another tag", () => {
    expect(
      composePinProblems({ "deploy/compose.yaml": host("main"), "deploy/egress/compose.yaml": egress("0.1.0-beta.10") }, "0.1.0-beta.1"),
    ).toEqual([
      "deploy/compose.yaml: ghcr.io/ackermannm/acoustic-bot:main, not 0.1.0-beta.1",
      "deploy/egress/compose.yaml: ghcr.io/ackermannm/acoustic-bot-egress:0.1.0-beta.10, not 0.1.0-beta.1",
    ]);
  });

  it("refuses a file with no acoustic-bot image", () => {
    expect(composePinProblems({ "deploy/compose.yaml": "services: {}\n" }, "0.1.0-beta.1")).toEqual([
      "deploy/compose.yaml: no ghcr.io/ackermannm/ image",
    ]);
  });
});

describe("checkTag and checkPins", () => {
  // A repository as the release checks read it: path → text.
  function repo(pins: { host: string; egress: string }, changelog: string) {
    const files: Record<string, string> = {
      "CHANGELOG.md": changelog,
      "deploy/compose.yaml": `    image: ghcr.io/ackermannm/acoustic-bot:${pins.host}\n`,
      "deploy/egress/compose.yaml": `    image: ghcr.io/ackermannm/acoustic-bot-egress:${pins.egress}\n`,
    };
    return (path: string) => {
      if (!(path in files)) throw new Error(`unexpected read of ${path}`);
      return files[path];
    };
  }
  const beta1 = "# Changelog\n\n## [0.1.0-beta.1] - 2026-12-09\n\n- The first beta.\n";
  const pinned = (v: string) => ({ host: v, egress: v });

  it("checkTag returns the release and its notes", () => {
    expect(checkTag("v0.1.0-beta.1", repo(pinned("0.1.0-beta.1"), beta1))).toEqual({
      version: "0.1.0-beta.1",
      pluginVersion: "0.1.0.1",
      prerelease: true,
      imageTags: ["0.1.0-beta.1", "beta", "latest"],
      notes: "- The first beta.",
    });
  });

  it("checkTag names every problem at once", () => {
    const read = repo({ host: "0.1.0-beta.1", egress: "main" }, "# Changelog\n");
    expect(() => checkTag("v0.1.0-beta.1", read)).toThrow(
      "CHANGELOG.md has no section for 0.1.0-beta.1\n" +
        "deploy/egress/compose.yaml: ghcr.io/ackermannm/acoustic-bot-egress:main, not 0.1.0-beta.1",
    );
  });

  it("checkTag refuses a bad tag before reading anything", () => {
    expect(() => checkTag("latest", () => { throw new Error("read"); })).toThrow(/vMAJOR/);
  });

  it("checkPins returns the version the Compose files pin", () => {
    expect(checkPins(repo(pinned("0.1.0-beta.1"), beta1))).toBe("0.1.0-beta.1");
  });

  it("checkPins refuses Compose files that pin different versions", () => {
    expect(() => checkPins(repo({ host: "0.1.0-beta.1", egress: "0.1.0-beta.2" }, beta1))).toThrow(
      "the Compose files pin different versions: 0.1.0-beta.1, 0.1.0-beta.2",
    );
  });

  it("checkPins refuses a pin that is no release version", () => {
    expect(() => checkPins(repo(pinned("main"), beta1))).toThrow(/version "main" is not MAJOR/);
  });

  it("checkPins refuses a pinned version without a changelog section", () => {
    expect(() => checkPins(repo(pinned("0.1.0-beta.2"), beta1))).toThrow(
      "CHANGELOG.md has no section for 0.1.0-beta.2",
    );
  });
});
