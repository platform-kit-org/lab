package reach

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A probe file that Marshal writes is the list that Parse reads.
func TestProbeFileRoundTrip(t *testing.T) {
	probes := []Probe{
		{Kind: ProbeHTTPS, Target: "https://registry.example.org/v2/", Who: FromMachines, For: "images", Proxy: "http://proxy.example.org:3128", Fix: "use a mirror: see the page"},
		{Kind: ProbeDNS, Target: "192.0.2.53:53", Who: FromMachines, For: "names", Name: "registry.example.org"},
		{Kind: ProbeNTP, Target: "ntp.example.org:123", Who: FromMachines, For: "the clock", Optional: true},
		{Kind: ProbeTLS, Target: "cdn.example.org:443", Who: FromWorkstation, For: "layers"},
	}
	raw, err := Marshal(probes)
	require.NoError(t, err)
	got, err := Parse(raw)
	require.NoError(t, err)
	assert.Equal(t, probes, got)
}

func TestProbeFileRejects(t *testing.T) {
	for name, tc := range map[string]struct{ file, want string }{
		"unknown key": {"probes:\n  - { kind: tls, target: a:443, who: machines, for: x, port: 443 }\n", "port"},
		"kind":        {"probes:\n  - { kind: http, target: a, who: machines, for: x }\n", `probes[0].kind "http"`},
		"who":         {"probes:\n  - { kind: tls, target: a:443, who: kind, for: x }\n", `probes[0].who "kind"`},
		"target":      {"probes:\n  - { kind: tls, who: machines, for: x }\n", "probes[0].target is empty"},
		"dns name":    {"probes:\n  - { kind: dns, target: \"1.1.1.1:53\", who: machines, for: x }\n", "probes[0].name is empty"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(tc.file))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// A file without probes is valid: a scenario that needs nothing from outside.
func TestProbeFileEmpty(t *testing.T) {
	probes, err := Parse([]byte("probes: []\n"))
	require.NoError(t, err)
	assert.Empty(t, probes)
}
