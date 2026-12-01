// pk-lab is the program of the lab tool. It builds a lab from a lab file: a
// network, a kind cluster, and machines with simulated BMCs. It also serves
// simulated BMCs alone. A scenario and people run it.
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"

	"github.com/GSI-HPC/go-clikit/cobratree"
	"github.com/GSI-HPC/go-clikit/termtext"
	"github.com/spf13/cobra"

	"github.com/platform-kit-org/lab/sim"
)

// The log lines hold text that a client of a simulated BMC wrote, so they are
// escaped before they reach the terminal.
func init() { log.SetOutput(termtext.NewEscapeWriter(os.Stderr)) }

// newRoot builds the command tree. Cobra keeps the values of the flags from
// one Execute to the next, so a test builds a new tree for each command line.
func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "pk-lab",
		Short: "build a virtual lab from a lab file: a network, a kind cluster, machines with simulated BMCs",
		Long: `exit status:
  0  success
  1  error; the message is on stderr, as "pk-lab: <message>" or "Error: <message>"`,
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	// The help of a command starts with its line in the list of commands.
	root.SetHelpTemplate("{{.Short}}\n\n{{with .Long}}{{. | trimTrailingWhitespaces}}\n\n{{end}}" +
		"{{if or .Runnable .HasSubCommands}}{{.UsageString}}{{end}}")
	cobra.EnableCommandSorting = false
	root.AddCommand(labCmds()...)
	root.AddCommand(simCmd())
	root.AddCommand(versionCmd(), manCmd())
	cobratree.Strict(root)
	root.SetFlagErrorFunc(cobratree.FlagError)
	return root
}

func main() {
	os.Exit(run(newRoot(), os.Args[1:], os.Stderr))
}

// run executes one command line and returns its exit status. An error is
// written to stderr as "pk-lab: <message>", and a wrong command line also
// names the help of the command. The message is escaped: an error can hold
// text from a file or a BMC.
func run(root *cobra.Command, args []string, stderr io.Writer) int {
	root.SetArgs(args)
	cmd, err := root.ExecuteC()
	if err == nil {
		return 0
	}
	// The shell part wrote its own message.
	var exit exitError
	if errors.As(err, &exit) {
		return exit.code
	}
	fmt.Fprintf(stderr, "pk-lab: %s\n", termtext.EscapeLines(err.Error()))
	if cobratree.IsUsage(err) {
		fmt.Fprintf(stderr, "run: %s --help\n", cmd.CommandPath())
	}
	return 1
}

// signalContext is the context of a command that serves: Ctrl-C or SIGTERM
// cancels it.
func signalContext() (ctx context.Context, stop context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// simCmd serves simulated BMCs: one, or a fleet from a file.
func simCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sim",
		Short: "run simulated BMCs: serve one, or a fleet with a VM behind each",
	}
	serve := &cobra.Command{Use: "serve [flags]", Short: "serve one simulated BMC (Redfish) for tests and demos", Args: cobra.NoArgs}
	fs := serve.Flags()
	fixture := fs.String("fixture", "generic",
		"embedded fixture name ("+strings.Join(sim.Fixtures(), ", ")+") or a path to a fixture YAML")
	listen := fs.String("listen", "127.0.0.1:8000", "listen address")
	serveTLS := fs.Bool("tls", false, "serve HTTPS with an ephemeral self-signed certificate")
	verbose := fs.Bool("verbose", false, "log every request (default: only state-changing ones)")
	// A name of an embedded fixture, or a file once the word looks like a path.
	_ = serve.RegisterFlagCompletionFunc("fixture", func(_ *cobra.Command, _ []string, word string) ([]string, cobra.ShellCompDirective) {
		if strings.ContainsAny(word, "./") {
			return nil, cobra.ShellCompDirectiveDefault
		}
		return sim.Fixtures(), cobra.ShellCompDirectiveNoFileComp
	})
	serve.RunE = func(*cobra.Command, []string) error {
		f, err := sim.LoadFixture(*fixture)
		if err != nil {
			return err
		}
		st := sim.NewState(f)
		// Bind BEFORE logging, so the "serving" line means the listener is really up.
		ln, err := simListen(*listen, st, *serveTLS)
		if err != nil {
			return err
		}
		scheme := "http"
		if *serveTLS {
			scheme = "https"
		}
		account := "no accounts, open"
		if len(f.Accounts) > 0 {
			// A fixture value, not a secret: the factory account is how anybody
			// gets in at all.
			account = "account " + f.Accounts[0].Username + " / " + f.Accounts[0].Password
		}
		log.Printf("sim: serving %s (%s) on %s://%s/redfish/v1 (%s)", f.Name, f.Vendor, scheme, ln.Addr(), account)
		return http.Serve(ln, logRequests(sim.NewServer(st), "sim", *verbose))
	}
	cmd.AddCommand(serve, simFleetCmd())
	return cmd
}

// simListen binds addr. With serveTLS the listener presents the certificate
// of st, which starts as a new self-signed one. So the Certificate resources
// show it, and a replaced identity reaches the wire, as in the fleet.
func simListen(addr string, st *sim.State, serveTLS bool) (net.Listener, error) {
	if !serveTLS {
		return net.Listen("tcp", addr)
	}
	cert, err := sim.EphemeralCert()
	if err != nil {
		return nil, err
	}
	st.SetServedCertificate(cert)
	return tls.Listen("tcp", addr, &tls.Config{GetCertificate: st.TLSCertificate, MinVersion: tls.VersionTLS12})
}

// logRequests is the sim's console: state-changing requests — power, media, boot,
// the events a demo or a debugging session watches for — always log, with their
// (tiny, Redfish-action) JSON bodies; read-only poll traffic only with verbose.
// A body that is not JSON — a firmware image, a certificate upload — is not
// read here at all, and what is logged has its secrets blanked.
func logRequests(next http.Handler, prefix string, verbose bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body string
		if r.Method != http.MethodGet && r.Body != nil &&
			strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			b, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(b))
			body = loggable(b)
		}
		rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(rec, r)
		if r.Method == http.MethodGet && !verbose {
			return
		}
		line := fmt.Sprintf("%s: %s %s -> %d", prefix, r.Method, r.URL.Path, rec.code)
		if body != "" {
			line += " " + body
		}
		log.Print(line)
	})
}

// Secrets a Redfish request body can carry: a Password property (session
// login, account PATCH, media credentials) and userinfo in an image URL.
var (
	passwordValue = regexp.MustCompile(`("Password"\s*:\s*)"(?:[^"\\]|\\.)*"`)
	urlUserinfo   = regexp.MustCompile(`://[^/@\s"]+@`)
)

// loggable is a request body as one line, without its secrets, and cut to a
// length that a log line can hold.
func loggable(body []byte) string {
	s := strings.Join(strings.Fields(string(body)), " ")
	s = passwordValue.ReplaceAllString(s, `${1}"***"`)
	s = urlUserinfo.ReplaceAllString(s, "://***@")
	if len(s) > 512 {
		s = s[:512] + "…"
	}
	return s
}

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.code = code
	r.ResponseWriter.WriteHeader(code)
}
