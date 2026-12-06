# Licence options for acoustic-bot: OSL-3.0, AGPL-3.0, MPL-2.0

> Research for ticket #4. Written 2026-12-06. **Not legal advice.** Every claim below cites the
> primary source it was checked against. Anything marked **(unverified)** is reasoning or an
> assumption that no primary source settles; a court or a lawyer would have the final word.

## Question

Which open-source licence fits acoustic-bot (a self-hosted, network-served TeamSpeak bot)?
Compare OSL-3.0, AGPL-3.0 and MPL-2.0 on network-use copyleft, patent terms, and compatibility
with our likely dependencies and borrowings: TSLib/Panda, tsclientlib, Mendil, the SinusBot
scripts, FFmpeg, and yt-dlp run as an external process. Which licences rule out which reuse?

## Short answer

**The licence follows the stack/fork decision.**

- **Fork Panda, or ship a modified (TS6-patched) TSLib** → the forked or modified code must stay
  **OSL-3.0** (OSL §1(c)). Practically, the project then becomes OSL-3.0. That rules out pulling in
  any GPL/AGPL code (Mendil included), because the FSF lists OSL as GPL-incompatible.
- **Rust + tsclientlib** (MIT OR Apache-2.0) → no dependency forces anything; the choice is free.
  **AGPL-3.0** gives the strongest network copyleft and can absorb GPL-3.0 code (Mendil);
  **MPL-2.0** is the most reuse-friendly but has no network clause.
- **The combination to avoid: AGPL-3.0 (or GPL) for our code + TSLib in the same .NET process.**
  The FSF's view is that linking in a shared address space makes one program, and OSL and GPL-family
  terms each demand the combined work be under their own licence.
- FFmpeg and yt-dlp run as **separate processes** do not constrain the choice under any of the
  three. What they do bring is their own obligations when we **ship** them in our Docker image.

## The three licences, side by side

| | OSL-3.0 | AGPL-3.0 | MPL-2.0 |
|---|---|---|---|
| OSI-approved / FSF-free | yes / yes | yes / yes | yes / yes |
| Copyleft scope | "Derivative Works" (copyright-law notion) | whole "work based on the Program" incl. combined works | **per file** only |
| Network trigger | **yes**: §5 "External Deployment" is treated as distribution, incl. "made available as an application intended for use over a network" | **yes, if modified**: §13, users "interacting with it remotely through a computer network" must be offered source | **none**; obligations arise only on distribution |
| Patent grant | §2, from Licensor, for patent claims "embodied in the Original Work" | §11, each contributor's "essential patent claims" | §2.1(b), each contributor's patent claims |
| Patent retaliation | §10: suing Licensor/any licensee alleging the Original Work infringes a patent **terminates the whole licence** | §10 bars patent suits by conveyors; termination via §8 | §5.2: patent suit against a Contributor Version terminates rights under §2.1 (copyright and patent) |
| GPL/AGPL compatible | **no** (FSF) | GPL-3.0: combinable via §13 | **yes**, via §3.3 "Secondary Licenses" (GPL-2.0+, LGPL-2.1+, AGPL-3.0), unless Exhibit B is attached |
| Other quirks | §9 asks distributors to make "a reasonable effort under the circumstances to obtain the express assent of recipients"; §11 venue is the Licensor's jurisdiction (Germany for us); §12 loser pays attorneys' fees | Bot must expose a "get the source" offer to users | File headers required; a Larger Work can be under any licence (§3.3) |

Sources: OSL-3.0 text (https://opensource.org/license/osl-3-0, SPDX text
https://spdx.org/licenses/OSL-3.0.html) §§1(c), 2, 5, 9, 10, 11, 12. AGPL-3.0 text
(https://www.gnu.org/licenses/agpl-3.0.txt) §§5 (aggregate), 10, 11, 13. MPL-2.0 text
(https://www.mozilla.org/en-US/MPL/2.0/) §§1.5, 1.7, 1.12, 2.1, 3.1–3.3, 5.2, Exhibit B.
OSI/FSF status: SPDX licence list JSON (https://spdx.org/licenses/licenses.json, fields
`isOsiApproved`/`isFsfLibre`). FSF compatibility verdicts: https://www.gnu.org/licenses/license-list.html
(#OSL: "incompatible with the GNU GPL in several ways"; "we recommend that no version of the OSL be
used for any software"; #MPL-2.0: Section 3.3 gives indirect GPL compatibility, but code with the
Exhibit B notice is "not compatible with the GPL or AGPL"; #AGPLv3.0: combining GPLv3 and AGPLv3
modules in one project is allowed).

### Network copyleft applied to a TS bot

- **OSL-3.0 §5**: "use … in any way such that the Original Work or Derivative Works may be used by
  anyone other than You … or made available as an application intended for use over a network"
  counts as distribution. Our community using the bot over TeamSpeak and the web UI very likely
  qualifies **(unverified: no case law checked)**. The consequence is only that source must be
  available (§3), which a public GitHub repo already satisfies.
- **AGPL-3.0 §13** applies only "if you modify the Program". It requires a *prominent* offer of the
  Corresponding Source to remote users. For us that means a footer link in the web UI and probably a
  `!source` chat command. Whether TS voice/chat counts as "interacting remotely through a computer
  network" is not defined in the text, but it reads that way **(unverified)**.
- **MPL-2.0** has no such clause. An operator who modifies the bot and only runs it never has to
  publish anything.

## Dependencies and borrowings

Licence facts were checked against each repo's own licence file (GitHub API
`repos/<owner>/<repo>/license` plus the file contents) on 2026-12-06.

| Dependency | Licence (verified) | How we'd use it | OSL-3.0 project | AGPL-3.0 project | MPL-2.0 project |
|---|---|---|---|---|---|
| **TSLib** (Splamy/TS3AudioBot, `TSLib/`) | OSL-3.0. Repo `LICENSE`; file headers: "redistribute it and/or modify it under the terms of the Open Software License v. 3.0" | linked library, same process | ok | **conflict (see below)** | ok if TSLib stays a separate OSL module **(unverified)** |
| **Panda** (KaanBahaSever/panda) incl. `lib/TSLib` + `tslib-ts6.patch` | OSL-3.0 (`LICENSE`; `lib/README.md`: TSLib copy "licensed under the Open Software License 3.0") | fork, or vendor the patched TSLib | ok, required for forked code | **conflict** | forked Panda code must stay OSL, so only the separate-module route works |
| **tsclientlib** (ReSpeak) | MIT **or** Apache-2.0, at our option (`LICENSE-MIT`, `LICENSE-APACHE`, README "Licensed under either of") | Rust crate | ok | ok (Apache-2.0 is GPLv3-compatible per FSF; MIT is too) | ok |
| **Mendil** (ulaski/mendil) | GPL-3.0-**or-later** (`LICENSE`, `package.json` `"license": "GPL-3.0-or-later"`, README) | copy code (Node.js, so unlikely for a .NET/Rust project) | **ruled out** (OSL is GPL-incompatible) | ok via AGPL §13 (Mendil parts stay GPL-3.0) | ruled out unless the whole project goes GPL |
| **SinusBot scripts** (SinusBot/scripts) | MIT (`LICENSE`, "Copyright (c) 2019 Michael Friese, Max Schmitt, Jonas Bögle") | copy or port JS | ok, keep the notice | ok | ok |
| **FFmpeg** | LGPL-2.1+ by default; GPL-2.0+ with `--enable-gpl`; GPL-3.0 with some options (`LICENSE.md`) | external process (CLI) | no constraint on our licence | no constraint | no constraint |
| **yt-dlp** | Unlicense for the git repo, sdist and wheel; **PyInstaller binaries are GPLv3+ as a combined work**; zipimport binary adds ISC/MIT code (README "Licensing") | external process | no constraint on our licence | no constraint | no constraint |

### Why AGPL + TSLib conflicts

- OSL §1(c): Derivative Works "that You distribute or communicate shall be licensed under this
  Open Software License". AGPL §5(c): the whole work must be licensed under the AGPL. Both cannot
  hold for one combined work, which is why the FSF calls OSL GPL-incompatible.
- Whether linking an **unmodified** TSLib makes our code a "Derivative Work" is the crux.
  - The OSL defines Derivative Works by reference to copyright law (§1(b)) and says nothing about
    linking.
  - TS3AudioBot's README states the licensor's intent: "OSL allows you to link to our libraries
    without needing to disclose your own project". That supports the reading that our code can
    keep its own licence.
  - The **FSF/GPL side** still considers code "designed to run linked together in a shared address
    space" one program (GPL FAQ, https://www.gnu.org/licenses/gpl-faq.html). So an AGPL
    project would have to treat TSLib as part of its Corresponding Source, which it cannot
    relicense.
  - Net: AGPL + TSLib is at best legally murky and at worst a violation **(unverified; this is the
    part to put to a lawyer if we ever want it)**. Panda's TS6 patch also makes our TSLib copy a
    modified work, which removes any doubt for that copy: it must be OSL.

### MPL-2.0 + TSLib

MPL §3.3 lets a "Larger Work" be under "terms of Your choice", and MPL copyleft is per file. So
MPL never objects to OSL files sitting next to MPL files. The open question is the OSL side: if our
code counted as a Derivative Work of TSLib, OSL would demand OSL for it. The TS3AudioBot author's
stated intent says no **(unverified legally)**.

### External processes (FFmpeg, yt-dlp)

- AGPL/GPL §5 "aggregate": inclusion of a covered work in an aggregate "does not cause this License
  to apply to the other parts". GPL FAQ: "pipes, sockets and command-line arguments are
  communication mechanisms normally used between two separate programs". So spawning `ffmpeg` /
  `yt-dlp` does not mix licences under any of the three.
- **But shipping them in our Docker image is distribution of *their* code.**
  - FFmpeg: LGPL/GPL source-offer obligations apply to the binary we ship. The licence depends on
    the build (https://www.ffmpeg.org/legal.html).
  - yt-dlp: installing from PyPI (wheel = Unlicense only) avoids the GPLv3+ PyInstaller binary.
  - This is independent of our licence choice.
- If we ever **link** libav* in-process instead (e.g. bindings), an LGPL build is fine for all
  three. A GPL build would rule out OSL **(reasoned from the FSF incompatibility verdict)**.

## Which licences rule out which reuse

| If acoustic-bot is… | …we cannot | …we can |
|---|---|---|
| **OSL-3.0** | copy GPL/AGPL code (Mendil); link GPL-only libraries (e.g. a `--enable-gpl` FFmpeg in-process) | fork Panda, vendor/patch TSLib, use tsclientlib, MIT scripts, FFmpeg/yt-dlp as processes |
| **AGPL-3.0** | fork Panda or vendor/patch TSLib; (very likely) link TSLib at all | copy GPL-3.0(+) code (Mendil), use tsclientlib, MIT scripts, GPL FFmpeg, processes |
| **MPL-2.0** | copy GPL code into our files (it would make the work GPL); fork Panda wholesale (forked files stay OSL) | link TSLib as a separate OSL module (with the caveat above), use tsclientlib, MIT scripts, processes; our code can be reused by GPL/AGPL projects |

## Recommendation (as far as the evidence supports one)

1. **Decide fork-vs-fresh and stack first; the licence follows.**
2. **.NET building on Panda / patched TSLib → OSL-3.0.** It is forced for the forked code, it
   keeps the network clause we'd want, and its venue clause (§11) points to the licensor's home
   courts, i.e. Germany. Costs: the FSF recommends against it, it is GPL-incompatible, and §9's
   "express assent" duty is unusual **(what a "reasonable effort" means in practice is
   unverified)**.
3. **Rust + tsclientlib, fresh → AGPL-3.0.** It is the closest match to OSL's network-use intent,
   it is the widely understood choice for self-hosted network services, and it can take GPL-3.0
   code. Pick MPL-2.0 instead only if letting operators keep private modifications is acceptable.
4. Whatever we pick: ship yt-dlp from PyPI (not the PyInstaller binary), document the FFmpeg
   build licence, and keep SinusBot-script MIT notices on anything ported.

## Not verified / open

- Whether linking unmodified TSLib makes our code an OSL "Derivative Work". Only the licensor's
  README intent and the general FSF view were found; there is no court ruling.
- Whether TeamSpeak voice/chat interaction triggers AGPL §13 / OSL §5. The plain reading says yes.
- The brief says `command.js` and `sinusbot-commands.js` in the SinusBot 1.1f package are MIT by
  David Kartnaller. Not re-checked here (local package). The GitHub `SinusBot/scripts` repo
  `LICENSE` is MIT with different copyright holders, so check each file's header before porting.
- Licence of `@honeybbq/teamspeak` and of other transitive deps (Concentus, Opus bindings, etc.)
  was out of scope.
- `GLOSSARY.md` referenced by the ticket workflow does not exist in the repo at HEAD `d04c8fb`.

## Side note: EUPL-1.2 (not in the ticket)

EUPL-1.2 (OSI-approved, FSF-free) is worth a look for an EU maintainer.
- Its definition of "Distribution or Communication" includes "providing access to its essential
  functionalities", so it has network copyleft.
- Its Article 5 compatibility clause plus appendix lists GPL-2/3, AGPL-3, **OSL-2.1/3.0**, EPL-1.0,
  CeCILL-2.0/2.1, MPL-2 and others: a work combining EUPL code with code under one of these "can be
  [distributed] under the terms of this Compatible Licence".
- It is available in all EU languages and is EU-law-oriented.
- Source: EUPL-1.2 text (SPDX `EUPL-1.2`, https://interoperable-europe.ec.europa.eu/collection/eupl/eupl-text-eupl-12).
- **Caveat:** the clause runs one way (EUPL → compatible licence). It does not make OSL code
  relicensable to EUPL, so with TSLib the combined work would still end up OSL.
