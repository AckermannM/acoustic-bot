package ytdlp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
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
// into it. Like the image's, it has no optional dependencies.
func (p Python) Install(ctx context.Context, venv string, ch Channel) error {
	python := p.Python
	if python == "" {
		python = "python3"
	}
	if _, err := run(ctx, python, "-m", "venv", venv); err != nil {
		return fmt.Errorf("create the venv: %w", err)
	}
	args := []string{"install", "--no-cache-dir", "--disable-pip-version-check", "--no-deps", "--upgrade"}
	if ch == Nightly {
		// yt-dlp's nightly builds are pre-releases on PyPI.
		args = append(args, "--pre")
	}
	_, err := run(ctx, filepath.Join(venv, "bin", "pip"), append(args, "yt-dlp")...)
	return err
}

// Version returns what bin --version prints.
func (Python) Version(ctx context.Context, bin string) (string, error) {
	return run(ctx, bin, "--version")
}

// Extract runs a short extraction of egress.CheckURL with bin through
// proxy, without downloading the media, and returns the title it found.
func (Python) Extract(ctx context.Context, bin, proxy string) (string, error) {
	args := []string{"--ignore-config", "--no-playlist", "--no-warnings", "--simulate", "--socket-timeout", "20"}
	if proxy != "" {
		args = append(args, "--proxy", proxy)
	}
	return run(ctx, bin, append(args, "--print", "%(title)s", egress.CheckURL)...)
}

// run runs name and returns the last line it printed, or, if it fails,
// an error with the last line of its error output.
func run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("%s took too long", filepath.Base(name))
		}
		if msg := lastLine(stderr.String()); msg != "" {
			return "", errors.New(msg)
		}
		return "", fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	return lastLine(stdout.String()), nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
