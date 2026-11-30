package lab_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/platform-kit-org/lab/scripts"
)

// The lab tool does not know a scenario: no package outside scenarios/
// imports a package below it.
func TestTheToolImportsNoScenario(t *testing.T) {
	const scenarios = "github.com/platform-kit-org/lab/scenarios"
	checked := 0
	require.NoError(t, filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch {
			case path == "scenarios", path == "docs", path == "bin":
				return filepath.SkipDir
			case path != "." && strings.HasPrefix(d.Name(), "."):
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		require.NoError(t, err, path)
		checked++
		for _, imp := range file.Imports {
			name, err := strconv.Unquote(imp.Path.Value)
			require.NoError(t, err, path)
			assert.False(t, name == scenarios || strings.HasPrefix(name, scenarios+"/"),
				"%s imports %s: move the code to the scenario, or give the tool what it needs as a value", path, name)
		}
		return nil
	}))
	assert.Greater(t, checked, 20, "the test reads the Go files of the tool")
}

// A scenario uses the lab tool through the program pk-lab only. The shell
// part of the lab tool is inside the program, so a script of a scenario that
// names a file of it works in this repository and nowhere else.
func TestAScenarioRunsNoScriptOfTheTool(t *testing.T) {
	inside, err := fs.ReadDir(scripts.FS, ".")
	require.NoError(t, err)
	require.NotEmpty(t, inside)
	checked := 0
	require.NoError(t, filepath.WalkDir("scenarios", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".sh" {
			return err
		}
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		checked++
		for n, line := range strings.Split(string(raw), "\n") {
			for _, script := range inside {
				assert.NotContains(t, line, script.Name(),
					"%s:%d names %s, a part of pk-lab: run a command of pk-lab", path, n+1, script.Name())
			}
		}
		return nil
	}))
	assert.NotZero(t, checked, "the test reads the scripts of the scenarios")
}
