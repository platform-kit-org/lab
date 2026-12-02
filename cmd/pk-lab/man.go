package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/cobra/doc"
)

// manCmd writes one man page for each command of the tree. It is hidden: a
// person uses the pages, and the build of a package or of a release archive
// runs this command. The pages come from the same tree as the help text, so
// a new command or flag has its page with no other change.
func manCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "__man <dir>",
		Short:  "write the man pages of all commands into <dir>",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return writeManPages(cmd.Root(), args[0], cmd.OutOrStdout())
		},
	}
}

// writeManPages writes the pages in section 1 into dir, creates dir when it
// is not there, and lists the files on out.
func writeManPages(root *cobra.Command, dir string, out io.Writer) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	v, _ := buildVersion()
	// The man page does not carry the time of the build: the same commit
	// gives the same page.
	root.DisableAutoGenTag = true
	header := &doc.GenManHeader{
		Title:   "PK-LAB",
		Section: "1",
		Source:  "pk-lab " + v,
		Manual:  "pk-lab",
		Date:    manDate(),
	}
	// The pages come from Markdown. It takes <file> for a tag and drops it.
	// A backslash keeps the angle bracket.
	defer escapeAngles(root)()
	if err := doc.GenManTree(root, header, dir); err != nil {
		return err
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.1"))
	if err != nil {
		return err
	}
	for _, f := range files {
		if _, err := fmt.Fprintln(out, f); err != nil {
			return err
		}
	}
	return nil
}

// manDate is the date in the header of a page. SOURCE_DATE_EPOCH is the
// convention of reproducible builds. Without it, the time of the commit that
// Go stored in the program is used, and without that, the time now.
func manDate() *time.Time {
	if s := os.Getenv("SOURCE_DATE_EPOCH"); s != "" {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			t := time.Unix(n, 0).UTC()
			return &t
		}
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.time" {
				if t, err := time.Parse(time.RFC3339, s.Value); err == nil {
					t = t.UTC()
					return &t
				}
			}
		}
	}
	t := time.Now().UTC()
	return &t
}

// escapeAngles puts a backslash before each "<" in the texts of each command.
// The function that it returns puts the texts back.
func escapeAngles(root *cobra.Command) (restore func()) {
	type texts struct{ use, short, long, example string }
	saved := map[*cobra.Command]texts{}
	esc := func(s string) string { return strings.ReplaceAll(s, "<", `\<`) }
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		saved[c] = texts{c.Use, c.Short, c.Long, c.Example}
		c.Use, c.Short, c.Long, c.Example = esc(c.Use), esc(c.Short), esc(c.Long), esc(c.Example)
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
	return func() {
		for c, t := range saved {
			c.Use, c.Short, c.Long, c.Example = t.use, t.short, t.long, t.example
		}
	}
}
