package cmd

import (
	"os/exec"
	"strings"
	"testing"
)

const cmdRoot = "github.com/piprim/git-zf/cmd"

// importAllowed tells whether pkg, a package under cmd/ other than the
// composition root, may import imp ("Architecture" in CLAUDE.md). A package
// is what the directory directly under cmd/ makes it, however deep it lies.
func importAllowed(pkg, imp string) bool {
	under := func(p, root string) bool { return p == root || strings.HasPrefix(p, root+"/") }
	top := func(p string) string { // "" outside cmd/, and for cmd itself
		rest, ok := strings.CutPrefix(p, cmdRoot+"/")
		if !ok {
			return ""
		}
		dir, _, _ := strings.Cut(rest, "/")

		return dir
	}
	from, to, underCmd := top(pkg), top(imp), under(imp, cmdRoot)
	toFlow := strings.HasSuffix(to, "flow")
	switch {
	case from == "cmdutil": // a leaf
		return !underCmd
	case strings.HasSuffix(from, "flow"): // no command package, not cmdutil, no Cobra
		return (!underCmd || toFlow) &&
			!under(imp, "github.com/spf13/cobra") && !under(imp, "github.com/spf13/pflag")
	default: // a command package
		return !underCmd || toFlow || to == "cmdutil"
	}
}

func TestImportAllowed(t *testing.T) {
	t.Parallel()

	const cobra, pflag = "github.com/spf13/cobra", "github.com/spf13/pflag"
	rows := []struct {
		name     string
		pkg, imp string
		want     bool
	}{
		{"a command package imports cmdutil", "/issue", cmdRoot + "/cmdutil", true},
		{"a command package imports a flow package", "/issue", cmdRoot + "/issueflow", true},
		{"a command package imports Cobra", "/issue", cobra, true},
		{"a command package imports no other command package", "/issue", cmdRoot + "/branch", false},
		{"a command package does not import the root", "/issue", cmdRoot, false},
		{"a package under a command package is no flow package, whatever its name", "/issue", cmdRoot + "/branch/subflow", false},
		{"a flow package imports a flow package", "/issueflow", cmdRoot + "/pushflow", true},
		{"a flow package imports the rest of the module", "/issueflow", "github.com/piprim/git-zf/git", true},
		{"a flow package imports no command package", "/issueflow", cmdRoot + "/issue", false},
		{"a flow package does not import cmdutil", "/issueflow", cmdRoot + "/cmdutil", false},
		{"a flow package does not import Cobra", "/issueflow", cobra, false},
		{"a flow package does not import pflag", "/issueflow", pflag, false},
		{"a flow package does not import a package of Cobra", "/issueflow", cobra + "/doc", false},
		{"a package under a flow package does not import Cobra", "/issueflow/sub", cobra, false},
		{"a package under a flow package does not import cmdutil", "/issueflow/sub", cmdRoot + "/cmdutil", false},
		{"cmdutil imports Cobra", "/cmdutil", cobra, true},
		{"cmdutil imports no flow package", "/cmdutil", cmdRoot + "/pushflow", false},
		{"a package under cmdutil imports no flow package", "/cmdutil/sub", cmdRoot + "/pushflow", false},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			if got := importAllowed(cmdRoot+row.pkg, row.imp); got != row.want {
				t.Errorf("importAllowed(%q, %q) = %v, want %v", cmdRoot+row.pkg, row.imp, got, row.want)
			}
		})
	}
}

// TestImportRules pins the import rules of cmd/ on the production files of
// every package under it, however deep. depguard states the same rules for
// the linter (.golangci.yml).
func TestImportRules(t *testing.T) {
	t.Parallel()

	// .Imports holds the imports of the non-test files alone.
	out, err := exec.CommandContext(t.Context(), "go", "list", "-f", `{{.ImportPath}} {{join .Imports " "}}`, "./...").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) < 10 { //nolint:mnd // cmd/ holds more packages than that
		t.Fatalf("go list gave %d packages", len(lines))
	}

	for _, line := range lines {
		pkg, imports, _ := strings.Cut(line, " ")
		if pkg == cmdRoot { // the composition root knows every group
			continue
		}
		t.Run(strings.TrimPrefix(pkg, cmdRoot+"/"), func(t *testing.T) {
			t.Parallel()
			for _, imp := range strings.Fields(imports) {
				if !importAllowed(pkg, imp) {
					t.Errorf("%s must not import %s", pkg, imp)
				}
			}
		})
	}
}
