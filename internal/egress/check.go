package egress

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// CheckURL is the video the Egress Test extracts: YouTube's first upload,
// 19 seconds long and unlikely to go away.
const CheckURL = "https://www.youtube.com/watch?v=jNQXAC9IVRw"

// Check runs a short yt-dlp extraction of CheckURL through proxyURL,
// without downloading the media, and returns what it found.
func Check(ctx context.Context, proxyURL string) (string, error) {
	cmd := exec.CommandContext(ctx, "yt-dlp",
		"--ignore-config", "--no-playlist", "--no-warnings", "--simulate",
		"--socket-timeout", "20",
		"--proxy", proxyURL,
		"--print", "%(title)s",
		CheckURL)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", errors.New("yt-dlp took too long")
		}
		if msg := lastLine(stderr.String()); msg != "" {
			return "", errors.New(msg)
		}
		return "", fmt.Errorf("yt-dlp: %w", err)
	}
	return fmt.Sprintf("yt-dlp extracted %q through the Egress.", lastLine(stdout.String())), nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
