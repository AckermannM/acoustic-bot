package ytdlp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/AckermannM/acoustic-bot/internal/egress"
)

// Python is the Env of the image: yt-dlp from PyPI, installed with pip
// into a venv of the image's Python.
type Python struct {
	// Python is the interpreter that makes venvs; "python3" if empty.
	Python string
}

// Install creates a venv at venv and installs the latest yt-dlp of ch
// into it, with the version of the challenge solver scripts (yt-dlp-ejs)
// that yt-dlp pins. Like the image's, it has no other optional
// dependencies: without the scripts yt-dlp can't solve YouTube's JS
// challenges, and some formats are refused with HTTP 403.
func (p Python) Install(ctx context.Context, venv string, ch Channel) error {
	python := p.Python
	if python == "" {
		python = "python3"
	}
	if _, err := run(ctx, python, "-m", "venv", venv); err != nil {
		return fmt.Errorf("create the venv: %w", err)
	}
	pip := filepath.Join(venv, "bin", "pip")
	install := []string{"install", "--no-cache-dir", "--disable-pip-version-check", "--no-deps"}
	args := append(slices.Clone(install), "--upgrade")
	if ch == Nightly {
		// yt-dlp's nightly builds are pre-releases on PyPI.
		args = append(args, "--pre")
	}
	if _, err := run(ctx, pip, append(args, "yt-dlp")...); err != nil {
		return err
	}
	ejs, err := pinnedScripts(ctx, filepath.Join(venv, "bin"))
	if err != nil {
		return fmt.Errorf("read yt-dlp's requirements: %w", err)
	}
	if ejs == "" {
		return errors.New("the new yt-dlp pins no version of its challenge solver scripts (yt-dlp-ejs)")
	}
	_, err = run(ctx, pip, append(install, "yt-dlp-ejs=="+ejs)...)
	return err
}

// pinnedScripts returns the version of the challenge solver scripts that
// the yt-dlp in the venv whose programs are in binDir pins, "" if none.
func pinnedScripts(ctx context.Context, binDir string) (string, error) {
	requires, _, err := output(ctx, filepath.Join(binDir, "python"), "-c", printRequires)
	if err != nil {
		return "", err
	}
	return solverPin(requires), nil
}

// printRequires prints the requirements in yt-dlp's package metadata, one
// per line.
const printRequires = `import importlib.metadata as m; print("\n".join(m.requires("yt-dlp") or []))`

// ejsPin matches the requirement that pins yt-dlp-ejs in yt-dlp's
// default extra, such as yt-dlp-ejs==0.9.0; extra == 'default'.
var ejsPin = regexp.MustCompile(`(?i)^yt[-_.]dlp[-_.]ejs\s*==\s*([^\s;,]+)\s*;.*\bextra\s*==\s*["']default["']`)

// solverPin returns the version of yt-dlp-ejs that requires, yt-dlp's
// requirements one per line, pin, or "" if they pin none.
func solverPin(requires string) string {
	for line := range strings.Lines(requires) {
		if m := ejsPin.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			return m[1]
		}
	}
	return ""
}

// Version returns what bin --version prints.
func (Python) Version(ctx context.Context, bin string) (string, error) {
	return run(ctx, bin, "--version")
}

// Extract runs a short extraction of egress.CheckURL with bin through
// proxy, without downloading the media, and returns the title it found
// and the warnings yt-dlp logged on the way.
func (Python) Extract(ctx context.Context, bin, proxy string) (Extraction, error) {
	args := []string{"--ignore-config", "--no-playlist", "--simulate", "--socket-timeout", "20"}
	if proxy != "" {
		args = append(args, "--proxy", proxy)
	}
	stdout, stderr, err := output(ctx, bin, append(args, "--print", "%(title)s", egress.CheckURL)...)
	if err != nil {
		return Extraction{}, err
	}
	x := Extraction{Title: lastLine(stdout)}
	for line := range strings.Lines(stderr) {
		if strings.HasPrefix(line, "WARNING:") {
			x.Warnings = append(x.Warnings, strings.TrimSpace(line))
		}
	}
	return x, nil
}

// Solver reads what bin found from the debug header yt-dlp -v prints, and
// the version of the solver scripts it pins from the package metadata of
// its venv: bin, links resolved, sits next to the venv's python. Without
// a URL yt-dlp exits with an error after the header.
func (Python) Solver(ctx context.Context, bin string) (Solver, error) {
	cmd := exec.CommandContext(ctx, bin, "--ignore-config", "-v")
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	_ = cmd.Run()
	if ctx.Err() != nil {
		return Solver{}, fmt.Errorf("%s took too long", filepath.Base(bin))
	}
	libraries, ok := debugList(errOut.String(), "Optional libraries")
	runtimes, ok2 := debugList(errOut.String(), "JS runtimes")
	if !ok || !ok2 {
		return Solver{}, fmt.Errorf("yt-dlp -v didn't say what it found: %s", lastLine(errOut.String()))
	}
	var s Solver
	for _, lib := range libraries {
		if v, ok := strings.CutPrefix(lib, "yt_dlp_ejs-"); ok {
			s.Scripts = v
		}
	}
	for _, rt := range runtimes {
		// "none", "none (disabled)", "deno-1.40.0 (unsupported)" and
		// "node (unknown)" are no runtime it can use.
		if rt != "none" && !strings.Contains(rt, " ") {
			s.Runtimes = append(s.Runtimes, rt)
		}
	}
	if path, err := exec.LookPath(bin); err == nil {
		if real, err := filepath.EvalSymlinks(path); err == nil {
			// A yt-dlp outside a venv has no pin to read.
			if pin, err := pinnedScripts(ctx, filepath.Dir(real)); err == nil {
				s.Pinned = pin
			}
		}
	}
	return s, nil
}

// debugList returns the items of the list labelled label in the debug
// header yt-dlp -v printed, such as "[debug] JS runtimes: deno-2.7.4",
// and whether it printed one.
func debugList(header, label string) ([]string, bool) {
	for line := range strings.Lines(header) {
		if list, ok := strings.CutPrefix(strings.TrimSpace(line), "[debug] "+label+": "); ok {
			return strings.Split(list, ", "), true
		}
	}
	return nil, false
}

// run runs name and returns the last line it printed, or, if it fails,
// an error with the last line of its error output.
func run(ctx context.Context, name string, args ...string) (string, error) {
	stdout, _, err := output(ctx, name, args...)
	return lastLine(stdout), err
}

// output runs name and returns what it printed to its output and its
// error output, or, if it fails, an error with the last line of its error
// output.
func output(ctx context.Context, name string, args ...string) (stdout, stderr string, err error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", "", fmt.Errorf("%s took too long", filepath.Base(name))
		}
		if msg := lastLine(errOut.String()); msg != "" {
			return "", "", errors.New(msg)
		}
		return "", "", fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	return out.String(), errOut.String(), nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
