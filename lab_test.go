package lab_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/platform-kit-org/lab"
	"github.com/platform-kit-org/lab/spec"
)

// A test of another repository renders the lab from SpecFile, so it must be
// a lab that renders.
func TestSpecFileRenders(t *testing.T) {
	s, err := spec.Parse(lab.SpecFile)
	require.NoError(t, err)
	require.NoError(t, s.Resolve(spec.Host{Arch: "amd64", KVM: true}))
	files, err := spec.Render(s, "lab.yaml")
	require.NoError(t, err)
	require.NotEmpty(t, files[spec.FileFleet])
}
