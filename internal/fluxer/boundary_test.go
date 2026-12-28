package fluxer_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// libraries start the import paths of what only this adapter may import:
// fluxer-go, LiveKit and the WebRTC types LiveKit's API is made of.
var libraries = []string{"github.com/invaliduser231/", "github.com/livekit/", "github.com/pion/"}

// TestOnlyTheAdapterImportsTheFluxerLibraries keeps the voice seam honest:
// every other package reaches Fluxer through internal/voice (ADR-0006).
func TestOnlyTheAdapterImportsTheFluxerLibraries(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path == adapter || name == "node_modules" || (path != root && strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			for _, library := range libraries {
				if strings.HasPrefix(p, library) {
					rel, _ := filepath.Rel(root, path)
					t.Errorf("%s imports %s; only internal/fluxer may", rel, p)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestTheFluxerLibrariesArePinned holds go.mod to the releases ADR-0006 was
// decided on. Moving to others is fine, after a check on a real installation.
func TestTheFluxerLibrariesArePinned(t *testing.T) {
	mod, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	for module, version := range map[string]string{
		"github.com/invaliduser231/fluxer-go":       "v0.2.0",
		"github.com/invaliduser231/fluxer-go/voice": "v0.1.0",
		"github.com/livekit/server-sdk-go/v2":       "v2.19.0",
	} {
		if !regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(module+" "+version) + `$`).Match(mod) {
			t.Errorf("go.mod must require %s at %s, directly", module, version)
		}
		if regexp.MustCompile(`(?m)^(replace)?\s*` + regexp.QuoteMeta(module) + `( \S+)? =>`).Match(mod) {
			t.Errorf("go.mod replaces %s; pin a release instead", module)
		}
	}
}
