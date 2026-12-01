package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVersionCommandPrintsOneLine(t *testing.T) {
	code, stdout, stderr := runCLI(t, "version")
	assert.Equal(t, 0, code, stderr)
	assert.Empty(t, stderr)
	assert.Regexp(t, `^pk-lab \S+ .*go1\.\d+.* linux/\w+\n$`, stdout)
}

func TestVersionCommandTakesNoArgument(t *testing.T) {
	code, _, stderr := runCLI(t, "version", "now")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "pk-lab:")
}

func TestVersionLine(t *testing.T) {
	assert.True(t, strings.HasPrefix(versionLine("1.2.3", "abc"), "pk-lab 1.2.3 (abc) go"))
	assert.True(t, strings.HasPrefix(versionLine("dev", ""), "pk-lab dev go"))
}

// A release build sets the version and the commit with -ldflags -X. The test
// builds the program the same way and runs it.
func TestVersionFromLinkerFlags(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "pk-lab")
	build := exec.Command("go", "build", "-o", bin,
		"-ldflags", "-X main.version=9.8.7 -X main.commit=0123456789abcdef0123456789abcdef01234567", ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	out, err := build.CombinedOutput()
	require.NoError(t, err, string(out))
	got, err := exec.Command(bin, "version").Output()
	require.NoError(t, err)
	assert.Contains(t, string(got), "pk-lab 9.8.7 (0123456789abcdef0123456789abcdef01234567) go")
}
