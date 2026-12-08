package web

import (
	"os"
	"strings"
	"testing"
)

// operatorResponsibility is the statement ADR-0002 puts where operators
// read it: the README and the web UI's About page (PRD 3.1).
const operatorResponsibility = "Complying with those terms is the operator's responsibility."

func TestTheReadmeAndTheAboutPageStateTheOperatorsResponsibility(t *testing.T) {
	for _, path := range []string{"../README.md", "src/lib/components/about.svelte"} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Error(err)
			continue
		}
		// Markdown and markup may wrap and emphasise it.
		text := strings.Join(strings.Fields(strings.NewReplacer("**", "", "<strong>", "", "</strong>", "").Replace(string(b))), " ")
		if !strings.Contains(text, operatorResponsibility) {
			t.Errorf("%s lacks %q", path, operatorResponsibility)
		}
	}
}
