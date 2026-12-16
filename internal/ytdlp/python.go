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
	requires, _, err := output(ctx, filepath.Join(venv, "bin", "python"), "-c", printRequires)
	if err != nil {
		return fmt.Errorf("read yt-dlp's requirements: %w", err)
	}
	ejs := solverPin(requires)
	if ejs == "" {
		return errors.New("the new yt-dlp pins no version of its challenge solver scripts (yt-dlp-ejs)")
	}
	_, err = run(ctx, pip, append(install, "yt-dlp-ejs=="+ejs)...)
	return err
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
