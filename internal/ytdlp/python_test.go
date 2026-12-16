package ytdlp_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// yt-dlp 2026.12.6's requirements as its package metadata lists them,
// abridged: the solver scripts it pins, in two extras, and others.
const ytdlpRequires = `curl-cffi!=0.6.*,<0.18,>=0.5.10; (implementation_name == 'cpython') and extra == 'curl-cffi'
mutagen; extra == 'default'
requests<3,>=2.32.2; extra == 'default'
yt-dlp-ejs==0.9.0; extra == 'default'
deno>=2.9.8; extra == 'deno'
requests==2.34.2; extra == 'pin'
yt-dlp-ejs==0.9.0; extra == 'pin'
deno==2.9.8; extra == 'pin-deno'`

// fakePython writes a python3 whose "-m venv DIR" makes a venv with a pip
// that logs each call's arguments as a line of DIR/pip.log, and a python
// that prints requires, as the yt-dlp it installs lists its requirements.
// That yt-dlp prints 2026.12.7 for --version, and its arguments otherwise,
// after a warning; or exits with an error if they include --proxy
// socks5h://down.
func fakePython(t *testing.T, requires string) string {
	t.Helper()
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("needs /bin/sh")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "requires"), []byte(requires+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	py := filepath.Join(dir, "python3")
	script := `#!/bin/sh
[ "$1 $2" = "-m venv" ] || exit 2
mkdir -p "$3/bin"
cat > "$3/bin/python" <<EOF
#!/bin/sh
cat "` + filepath.Join(dir, "requires") + `"
EOF
cat > "$3/bin/pip" <<EOF
#!/bin/sh
echo "\$@" >> "$3/pip.log"
cat > "$3/bin/yt-dlp" <<'YT'
#!/bin/sh
case "\$*" in
--version) echo 2026.12.7 ;;
*socks5h://down*) echo "ERROR: Unable to connect to proxy" >&2; exit 1 ;;
*) echo "[youtube] Extracting URL" >&2; echo "WARNING: [youtube] jNQXAC9IVRw: n challenge solving failed" >&2; echo "\$@" ;;
esac
YT
chmod +x "$3/bin/yt-dlp"
EOF
chmod +x "$3/bin/pip" "$3/bin/python"
`
	if err := os.WriteFile(py, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return py
}

// pipCalls returns the arguments of each pip call in venv.
func pipCalls(t *testing.T, venv string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(venv, "pip.log"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func TestPythonInstallsYtDlpWithTheSolverScriptsItPins(t *testing.T) {
	env := ytdlp.Python{Python: fakePython(t, ytdlpRequires)}
	stable := filepath.Join(t.TempDir(), "venv")
	if err := env.Install(t.Context(), stable, ytdlp.Stable); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"install --no-cache-dir --disable-pip-version-check --no-deps --upgrade yt-dlp",
		"install --no-cache-dir --disable-pip-version-check --no-deps yt-dlp-ejs==0.9.0",
	}
	if got := pipCalls(t, stable); !slices.Equal(got, want) {
		t.Errorf("stable: pip calls\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	nightly := filepath.Join(t.TempDir(), "venv")
	if err := env.Install(t.Context(), nightly, ytdlp.Nightly); err != nil {
		t.Fatal(err)
	}
	want = []string{
		"install --no-cache-dir --disable-pip-version-check --no-deps --upgrade --pre yt-dlp",
		"install --no-cache-dir --disable-pip-version-check --no-deps yt-dlp-ejs==0.9.0",
	}
	if got := pipCalls(t, nightly); !slices.Equal(got, want) {
		t.Errorf("nightly: pip calls\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if v, err := env.Version(t.Context(), filepath.Join(stable, "bin", "yt-dlp")); err != nil || v != "2026.12.7" {
		t.Errorf("version = %q, %v; want 2026.12.7", v, err)
	}
}

func TestPythonRefusesAYtDlpThatPinsNoSolverScripts(t *testing.T) {
	for name, requires := range map[string]string{
		"none":        "mutagen; extra == 'default'",
		"unpinned":    "yt-dlp-ejs; extra == 'default'",
		"other extra": "yt-dlp-ejs==0.9.0; extra == 'pin'",
	} {
		t.Run(name, func(t *testing.T) {
			env := ytdlp.Python{Python: fakePython(t, requires)}
			err := env.Install(t.Context(), filepath.Join(t.TempDir(), "venv"), ytdlp.Stable)
			if err == nil || !strings.Contains(err.Error(), "yt-dlp-ejs") {
				t.Errorf("err = %v, want one naming yt-dlp-ejs", err)
			}
		})
	}
}

func TestPythonExtractsTheCheckVideoThroughTheProxy(t *testing.T) {
	env := ytdlp.Python{Python: fakePython(t, ytdlpRequires)}
	venv := filepath.Join(t.TempDir(), "venv")
	if err := env.Install(t.Context(), venv, ytdlp.Stable); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(venv, "bin", "yt-dlp")

	got, err := env.Extract(t.Context(), bin, "socks5h://lease@127.0.0.1:1080")
	if err != nil || !strings.Contains(got.Title, "--proxy socks5h://lease@127.0.0.1:1080") || !strings.Contains(got.Title, "--simulate") {
		t.Errorf("through the proxy: %+v, %v; want a simulated extraction through it", got, err)
	}
	if want := []string{"WARNING: [youtube] jNQXAC9IVRw: n challenge solving failed"}; !slices.Equal(got.Warnings, want) {
		t.Errorf("warnings = %q, want %q", got.Warnings, want)
	}
	if got, err := env.Extract(t.Context(), bin, ""); err != nil || strings.Contains(got.Title, "--proxy") {
		t.Errorf("direct: %+v, %v; want no proxy", got, err)
	}
	if _, err := env.Extract(t.Context(), bin, "socks5h://down"); err == nil || !strings.Contains(err.Error(), "Unable to connect to proxy") {
		t.Errorf("failing: err = %v, want yt-dlp's error", err)
	}
}

// fakeVenv writes a venv whose python prints requires, as yt-dlp lists
// its requirements, and whose yt-dlp prints debug, as yt-dlp -v without
// a URL does before it exits with an error. It returns its yt-dlp.
func fakeVenv(t *testing.T, requires, debug string) string {
	t.Helper()
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("needs /bin/sh")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{"requires": requires, "debug": debug} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(out+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	scripts := map[string]string{
		"python": "#!/bin/sh\ncat " + filepath.Join(dir, "requires") + "\n",
		"yt-dlp": "#!/bin/sh\n[ \"$*\" = \"--ignore-config -v\" ] || exit 3\ncat " + filepath.Join(dir, "debug") +
			" >&2\necho 'yt-dlp: error: You must provide at least one URL.' >&2\nexit 2\n",
	}
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(bin, "yt-dlp")
}

// debugHeader is what yt-dlp -v prints first, with the optional libraries
// and JS runtimes it found.
func debugHeader(libraries, runtimes string) string {
	return `[debug] Command-line config: ['-v']
[debug] yt-dlp version stable@2026.12.06 from yt-dlp/yt-dlp [0a046790f] (pip)
[debug] Optional libraries: ` + libraries + `
[debug] JS runtimes: ` + runtimes + `
[debug] Proxy map: {}`
}

func TestPythonTellsWhatAYtDlpSolvesChallengesWith(t *testing.T) {
	for _, tc := range []struct {
		name, libraries, runtimes string
		want                      ytdlp.Solver
	}{
		{"both", "sqlite3-3.54.1, yt_dlp_ejs-0.9.0", "deno-2.7.4", ytdlp.Solver{Runtimes: []string{"deno-2.7.4"}, Scripts: "0.9.0", Pinned: "0.9.0"}},
		{"no scripts", "sqlite3-3.54.1", "deno-2.7.4", ytdlp.Solver{Runtimes: []string{"deno-2.7.4"}, Pinned: "0.9.0"}},
		{"other scripts", "yt_dlp_ejs-0.8.0", "deno-2.7.4, node-24.1.0", ytdlp.Solver{Runtimes: []string{"deno-2.7.4", "node-24.1.0"}, Scripts: "0.8.0", Pinned: "0.9.0"}},
		{"none", "none", "none", ytdlp.Solver{Pinned: "0.9.0"}},
		{"disabled", "yt_dlp_ejs-0.9.0", "none (disabled)", ytdlp.Solver{Scripts: "0.9.0", Pinned: "0.9.0"}},
		{"unusable", "yt_dlp_ejs-0.9.0", "deno-1.40.0 (unsupported), node (unknown)", ytdlp.Solver{Scripts: "0.9.0", Pinned: "0.9.0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := fakeVenv(t, ytdlpRequires, debugHeader(tc.libraries, tc.runtimes))
			got, err := ytdlp.Python{}.Solver(t.Context(), bin)
			if err != nil || !slices.Equal(got.Runtimes, tc.want.Runtimes) || got.Scripts != tc.want.Scripts || got.Pinned != tc.want.Pinned {
				t.Errorf("solver = %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

// The image's yt-dlp is a link on the PATH to its venv's.
func TestPythonFindsTheVenvOfAYtDlpOnThePath(t *testing.T) {
	bin := fakeVenv(t, ytdlpRequires, debugHeader("yt_dlp_ejs-0.9.0", "deno-2.7.4"))
	path := t.TempDir()
	if err := os.Symlink(bin, filepath.Join(path, "yt-dlp")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", path+string(os.PathListSeparator)+os.Getenv("PATH"))
	got, err := ytdlp.Python{}.Solver(t.Context(), "yt-dlp")
	if err != nil || got.Pinned != "0.9.0" || got.Scripts != "0.9.0" {
		t.Errorf("solver = %+v, %v; want the pin from its venv", got, err)
	}
}

func TestPythonFailsWhenAYtDlpDoesntTellWhatItHas(t *testing.T) {
	bin := fakeVenv(t, ytdlpRequires, "Traceback (most recent call last):\nImportError: no yt_dlp")
	if _, err := (ytdlp.Python{}).Solver(t.Context(), bin); err == nil {
		t.Error("err = nil, want one")
	}
}
