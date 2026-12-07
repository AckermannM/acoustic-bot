package ts3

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

const teamspeakGo = "github.com/honeybbq/teamspeak-go"

// TestOnlyTheAdapterImportsTeamspeakGo keeps the voice seam honest: every
// other package reaches TeamSpeak through internal/voice (PRD 3.6).
func TestOnlyTheAdapterImportsTeamspeakGo(t *testing.T) {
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
			if path == adapter || name == "node_modules" || name == ".sandbox" || (name != "." && strings.HasPrefix(name, ".")) {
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
			if p == teamspeakGo || strings.HasPrefix(p, teamspeakGo+"/") {
				rel, _ := filepath.Rel(root, path)
				t.Errorf("%s imports %s; only internal/ts3 may", rel, p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// pinned matches a tagged release, not a pseudo-version of some commit.
var pinned = regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(teamspeakGo) + `\s+v\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?\s*$`)

func TestTeamspeakGoIsPinnedToARelease(t *testing.T) {
	mod, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	line := pinned.Find(mod)
	if line == nil || regexp.MustCompile(`\d{14}-[0-9a-f]{12}`).Match(line) {
		t.Errorf("go.mod must require %s at an exact tagged release", teamspeakGo)
	}
	if strings.Contains(string(mod), "replace "+teamspeakGo) {
		t.Errorf("go.mod replaces %s; pin a release instead", teamspeakGo)
	}
}
