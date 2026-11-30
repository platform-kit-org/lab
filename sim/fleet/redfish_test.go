package fleet_test

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/platform-kit-org/lab/sim/fleet"
)

// redfish speaks plain Redfish to one BMC of a fleet: a GET, a POST and a
// PATCH with Basic authentication. The tests of the fleet need no more, and
// so they need no client library.
type redfish struct {
	t          *testing.T
	base       string
	user, pass string
	http       *http.Client
}

func connect(t *testing.T, ep fleet.Endpoint) *redfish {
	t.Helper()
	return connectAs(t, ep, ep.Username, ep.Password)
}

func connectAs(t *testing.T, ep fleet.Endpoint, user, pass string) *redfish {
	t.Helper()
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	t.Cleanup(tr.CloseIdleConnections)
	return &redfish{t: t, base: ep.URL, user: user, pass: pass, http: &http.Client{Transport: tr}}
}

// send does one request and returns the status and the decoded body. A PATCH
// carries the ETag of the resource, which some personalities require.
func (r *redfish) send(method, path string, body any) (int, map[string]any) {
	r.t.Helper()
	var raw io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(r.t, err)
		raw = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(r.t.Context(), method, r.base+path, raw)
	require.NoError(r.t, err)
	if r.user != "" {
		req.SetBasicAuth(r.user, r.pass)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method == http.MethodPatch {
		if tag, _ := r.get(path)["@odata.etag"].(string); tag != "" {
			req.Header.Set("If-Match", tag)
		}
	}
	resp, err := r.http.Do(req)
	require.NoError(r.t, err)
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	require.NoError(r.t, err)
	var doc map[string]any
	if len(b) > 0 {
		_ = json.Unmarshal(b, &doc)
	}
	return resp.StatusCode, doc
}

// get reads one resource, which must be there.
func (r *redfish) get(path string) map[string]any {
	r.t.Helper()
	code, doc := r.send(http.MethodGet, path, nil)
	require.Equal(r.t, http.StatusOK, code, "GET %s", path)
	return doc
}

// do sends a change, which the BMC must accept.
func (r *redfish) do(method, path string, body any) {
	r.t.Helper()
	code, doc := r.send(method, path, body)
	require.Less(r.t, code, 300, "%s %s: %v", method, path, doc)
}

// members are the paths of the members of a collection, in its order.
func (r *redfish) members(path string) []string {
	r.t.Helper()
	list, _ := r.get(path)["Members"].([]any)
	paths := make([]string, len(list))
	for i, m := range list {
		paths[i], _ = m.(map[string]any)["@odata.id"].(string)
	}
	return paths
}

// system is the path of the first system.
func (r *redfish) system() string {
	r.t.Helper()
	systems := r.members("/redfish/v1/Systems")
	require.NotEmpty(r.t, systems)
	return systems[0]
}

// manager is the path of the first manager.
func (r *redfish) manager() string {
	r.t.Helper()
	managers := r.members("/redfish/v1/Managers")
	require.NotEmpty(r.t, managers)
	return managers[0]
}

// media are the paths of the virtual media slots. The collection is a link of
// the manager or of the system, as the personality has it.
func (r *redfish) media() []string {
	r.t.Helper()
	for _, owner := range []string{r.manager(), r.system()} {
		if link, ok := r.get(owner)["VirtualMedia"].(map[string]any); ok {
			return r.members(link["@odata.id"].(string))
		}
	}
	r.t.Fatal("no VirtualMedia collection")
	return nil
}

// powerOn starts the first system.
func (r *redfish) powerOn() {
	r.t.Helper()
	r.do(http.MethodPost, r.system()+"/Actions/ComputerSystem.Reset", map[string]string{"ResetType": "On"})
}
