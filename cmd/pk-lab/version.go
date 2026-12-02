package main

import (
	"fmt"
	"io"
	"runtime"
	"runtime/debug"

	"github.com/spf13/cobra"
)

// version and commit are set at link time by the release build:
//
//	-X main.version=<number> -X main.commit=<full commit id>
//
// A build with no flags (go build, go install) leaves them empty. Then
// buildVersion reads the module version and the commit from the build
// information that Go stores in the program.
var (
	version = ""
	commit  = ""
)

// buildVersion returns the version and the commit of this build. The version
// is "dev" when nothing names one.
func buildVersion() (v, c string) {
	v, c = version, commit
	if info, ok := debug.ReadBuildInfo(); ok {
		if v == "" && info.Main.Version != "" && info.Main.Version != "(devel)" {
			v = info.Main.Version
		}
		if c == "" {
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" {
					c = s.Value
				}
			}
		}
	}
	if v == "" {
		v = "dev"
	}
	return v, c
}

// versionLine is the one line that "pk-lab version" prints.
func versionLine(v, c string) string {
	line := "pk-lab " + v
	if c != "" {
		line += " (" + c + ")"
	}
	return line + " " + runtime.Version() + " " + runtime.GOOS + "/" + runtime.GOARCH
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "print the version of this build",
		Long: "The line holds the version, the commit that the build came from, the Go version\n" +
			"and the platform. A build from the release has the version of the release. A\n" +
			"build from a work tree prints \"dev\".",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return printVersion(cmd.OutOrStdout())
		},
	}
}

func printVersion(w io.Writer) error {
	_, err := fmt.Fprintln(w, versionLine(buildVersion()))
	return err
}
