package ytdlp_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// fakePython writes a python3 whose "-m venv DIR" makes a venv with a pip
// that logs its arguments to DIR/pip.log and installs a yt-dlp that
// prints 2026.12.7 for --version, and its arguments otherwise; or exits
// with an error if they include the check URL and --proxy socks5h://down.
func fakePython(t *testing.T) string {
	t.Helper()
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("needs /bin/sh")
	}
	py := filepath.Join(t.TempDir(), "python3")
	script := `#!/bin/sh
[ "$1 $2" = "-m venv" ] || exit 2
mkdir -p "$3/bin"
cat > "$3/bin/pip" <<EOF
#!/bin/sh
echo "\$@" > "$3/pip.log"
cat > "$3/bin/yt-dlp" <<'YT'
#!/bin/sh
case "\$*" in
--version) echo 2026.12.7 ;;
*socks5h://down*) echo "ERROR: Unable to connect to proxy" >&2; exit 1 ;;
*) echo "\$@" ;;
esac
YT
chmod +x "$3/bin/yt-dlp"
EOF
chmod +x "$3/bin/pip"
`
	if err := os.WriteFile(py, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return py
}

func pipArgs(t *testing.T, venv string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(venv, "pip.log"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func TestPythonInstallsFromPyPIWithoutDependencies(t *testing.T) {
	env := ytdlp.Python{Python: fakePython(t)}
	stable := filepath.Join(t.TempDir(), "venv")
	if err := env.Install(t.Context(), stable, ytdlp.Stable); err != nil {
		t.Fatal(err)
	}
	if got := pipArgs(t, stable); got != "install --no-cache-dir --disable-pip-version-check --no-deps --upgrade yt-dlp" {
		t.Errorf("stable: pip %s", got)
	}
	nightly := filepath.Join(t.TempDir(), "venv")
	if err := env.Install(t.Context(), nightly, ytdlp.Nightly); err != nil {
		t.Fatal(err)
	}
	if got := pipArgs(t, nightly); got != "install --no-cache-dir --disable-pip-version-check --no-deps --upgrade --pre yt-dlp" {
		t.Errorf("nightly: pip %s", got)
	}
	if v, err := env.Version(t.Context(), filepath.Join(stable, "bin", "yt-dlp")); err != nil || v != "2026.12.7" {
		t.Errorf("version = %q, %v; want 2026.12.7", v, err)
	}
}

func TestPythonExtractsTheCheckVideoThroughTheProxy(t *testing.T) {
	env := ytdlp.Python{Python: fakePython(t)}
	venv := filepath.Join(t.TempDir(), "venv")
	if err := env.Install(t.Context(), venv, ytdlp.Stable); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(venv, "bin", "yt-dlp")

	got, err := env.Extract(t.Context(), bin, "socks5h://lease@127.0.0.1:1080")
	if err != nil || !strings.Contains(got, "--proxy socks5h://lease@127.0.0.1:1080") || !strings.Contains(got, "--simulate") {
		t.Errorf("through the proxy: %q, %v; want a simulated extraction through it", got, err)
	}
	if got, err := env.Extract(t.Context(), bin, ""); err != nil || strings.Contains(got, "--proxy") {
		t.Errorf("direct: %q, %v; want no proxy", got, err)
	}
	if _, err := env.Extract(t.Context(), bin, "socks5h://down"); err == nil || !strings.Contains(err.Error(), "Unable to connect to proxy") {
		t.Errorf("failing: err = %v, want yt-dlp's error", err)
	}
}
