// Package site publishes sites on the tailnet, each at
// https://<name>.<tailnet>, as a Tailscale Service hosted by the server it
// runs on.
package site

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/davidpdrsn/ax/internal/output"
	"github.com/spf13/cobra"
)

// New returns the site command group.
func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "site",
		Short: "Publish folders and local ports as sites on the tailnet",
		Long: `Publish folders and local ports as sites on the tailnet.

A site named NAME is at https://NAME.<tailnet>, reachable from every machine
and phone on the tailnet and nowhere else. Each site is a Tailscale Service
tagged tag:site, hosted by the server that published it. The service records
the site's machine, port and what it serves, so list works from any server.

Publish on a server, such as butbox. Its tailscaled is tagged, so it can host
services, and systemd runs the servers ax starts for folders. They start at
boot and survive switches. The commands read the Tailscale OAuth client's
secret from ~/.config/tailscale/auth-key, which every server has.

The directory of every site is at https://sites.<tailnet>.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(
		newListCommand(),
		newPublishCommand(),
		newRmCommand(),
		newServeDirectoryCommand(),
		newServeFilesCommand(),
	)
	return cmd
}

// Name is a site's name. It is a DNS label, because the site is at
// https://<name>.<tailnet>.
type Name string

var nameRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func parseName(s string) (Name, error) {
	if !nameRE.MatchString(s) {
		return "", fmt.Errorf("site name %q must be lowercase letters, digits and hyphens, and can't start or end with a hyphen", s)
	}
	return Name(s), nil
}

// service is the name of the site's Tailscale Service.
func (n Name) service() string { return "svc:" + string(n) }

// unit is the name of the systemd user unit that serves the site, when ax
// serves it.
func (n Name) unit() string { return "ax-site-" + string(n) + ".service" }

// Source is what a site serves.
type Source interface {
	// process is the program that serves the site on port, given the path
	// to run ax by, or nil when something else listens on the port.
	process(port int, ax string) *process
	// String says what the site serves. The site's service records it.
	String() string
}

// A process is a program that a site's unit runs.
type process struct {
	Argv []string
	// Dir is the working directory, or empty for the home folder.
	Dir string
	// Env holds KEY=VALUE pairs.
	Env []string
}

// Files serves the files in a folder.
type Files struct{ Dir string }

func (f Files) process(port int, ax string) *process {
	return &process{Argv: []string{ax, "site", "serve-files", "--port", strconv.Itoa(port), f.Dir}}
}
func (f Files) String() string { return "files " + f.Dir }

// Command runs a shell command line that serves the site on the port in
// $PORT. It runs in Dir with the PATH it was published with, through Shell.
type Command struct {
	Line  string
	Dir   string
	Path  string
	Shell string
}

func (c Command) process(port int, _ string) *process {
	return &process{
		Argv: []string{c.Shell, "-c", c.Line},
		Dir:  c.Dir,
		Env:  []string{"PORT=" + strconv.Itoa(port), "PATH=" + c.Path},
	}
}
func (c Command) String() string { return fmt.Sprintf("command %q in %s", c.Line, c.Dir) }

// Port forwards to something that already listens on a local port.
type Port struct{}

func (Port) process(int, string) *process { return nil }
func (Port) String() string               { return "port" }

// Directory serves the page that lists every site. Tailnet is the tailnet's
// DNS name, for the links.
type Directory struct{ Tailnet string }

func (d Directory) process(port int, ax string) *process {
	return &process{Argv: []string{ax, "site", "serve-directory", "--port", strconv.Itoa(port), "--tailnet", d.Tailnet}}
}
func (Directory) String() string { return "directory" }

// Site is a published site.
type Site struct {
	Name Name   `json:"name"`
	URL  string `json:"url"`
	// Machine, Port and Serves are empty for a service ax didn't publish.
	Machine string `json:"machine,omitempty"`
	Port    int    `json:"port,omitempty"`
	Serves  string `json:"serves,omitempty"`
}

// The annotations on a site's service that record where it runs.
const (
	annotationMachine = "ax/machine"
	annotationPort    = "ax/port"
	annotationServes  = "ax/serves"
)

// siteTag is the tag of every site's service.
const siteTag = "tag:site"

func siteOf(s service, tailnet string) Site {
	name := Name(s.Name[len("svc:"):])
	port, _ := strconv.Atoi(s.Annotations[annotationPort])
	return Site{
		Name:    name,
		URL:     fmt.Sprintf("https://%s.%s", name, tailnet),
		Machine: s.Annotations[annotationMachine],
		Port:    port,
		Serves:  s.Annotations[annotationServes],
	}
}

// sitesOf returns the sites among services, in the order of services.
func sitesOf(services []service, tailnet string) []Site {
	sites := []Site{}
	for _, s := range services {
		if s.hasTag(siteTag) {
			sites = append(sites, siteOf(s, tailnet))
		}
	}
	return sites
}

// requireServer fails on a machine that can't host sites.
func requireServer() error {
	if runtime.GOOS != "linux" {
		return errors.New("sites run on the servers, which have a tagged tailscaled and systemd. Run this on butbox")
	}
	return nil
}

func newListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List every site on the tailnet",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			api, err := newAPI()
			if err != nil {
				return err
			}
			tailnet, err := tailnetName(ctx)
			if err != nil {
				return err
			}
			services, err := api.services(ctx)
			if err != nil {
				return err
			}
			sites := sitesOf(services, tailnet)
			return output.Print(cmd, sites, func(w io.Writer) error {
				tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
				for _, s := range sites {
					port := ""
					if s.Port != 0 {
						port = strconv.Itoa(s.Port)
					}
					if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.URL, s.Machine, port, s.Serves); err != nil {
						return err
					}
				}
				return tw.Flush()
			})
		},
	}
}

func newPublishCommand() *cobra.Command {
	var port int
	var command string
	var directory bool
	cmd := &cobra.Command{
		Use:   "publish NAME [DIR]",
		Short: "Publish a folder, a server or a local port at https://NAME.<tailnet>",
		Long: `Publish a folder, a server or a local port at https://NAME.<tailnet>.

With DIR, ax serves the files in DIR from a systemd user unit,
ax-site-NAME.service, on a free port from 8500 to 8999. It serves the folder
in place, so a change to the files shows at once. Files and folders whose
names start with a dot, such as .git, are left out.

With --command, the unit runs a server: the command line, through sh, in the
current folder, with PORT set to a free port and the PATH you publish with.
The server must listen on 127.0.0.1:$PORT. The unit restarts it when it exits
and starts it at boot. Run anything it needs from a stable path, such as a
nix build --out-link, rather than from a nix develop shell, whose store
paths a garbage collection can delete. Publish again to restart it, such as
after an update.

With --port, the site forwards to something else that listens on that local
port, and keeping it running is up to you. With --directory, ax serves the
page that lists every site.

Publishing a name that exists on this machine replaces that site. A name
another machine publishes is refused. The new name can take up to a minute
to resolve on other machines.`,
		Example: `  ax site publish ai-review ~/research-ai-review/site
  ax site publish games --command ./app/bin/gaming-backlog
  ax site publish website --port 3001
  ax site publish sites --directory`,
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.RangeArgs(1, 2)(cmd, args); err != nil {
				return err
			}
			if _, err := parseName(args[0]); err != nil {
				return err
			}
			given := 0
			for _, set := range []bool{len(args) == 2, cmd.Flags().Changed("command"), cmd.Flags().Changed("port"), directory} {
				if set {
					given++
				}
			}
			if given != 1 {
				return errors.New("give exactly one of DIR, --command, --port or --directory")
			}
			if cmd.Flags().Changed("command") && strings.TrimSpace(command) == "" {
				return errors.New("--command is empty")
			}
			if cmd.Flags().Changed("port") && (port < 1 || port > 65535) {
				return fmt.Errorf("--port %d isn't a port", port)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireServer(); err != nil {
				return err
			}
			name, _ := parseName(args[0])
			var source Source
			switch {
			case len(args) == 2:
				dir, err := folder(args[1])
				if err != nil {
					return err
				}
				source = Files{Dir: dir}
			case cmd.Flags().Changed("command"):
				dir, err := os.Getwd()
				if err != nil {
					return err
				}
				shell, err := exec.LookPath("sh")
				if err != nil {
					return err
				}
				source = Command{Line: command, Dir: dir, Path: os.Getenv("PATH"), Shell: shell}
			case directory:
				tailnet, err := tailnetName(cmd.Context())
				if err != nil {
					return err
				}
				source = Directory{Tailnet: tailnet}
			default:
				source = Port{}
			}
			site, err := publish(cmd.Context(), name, source, port, cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			return output.Print(cmd, site, func(w io.Writer) error {
				_, err := fmt.Fprintf(w, "%s serves %s on port %d\n", site.URL, site.Serves, site.Port)
				return err
			})
		},
	}
	cmd.Flags().StringVar(&command, "command", "", "run this server, which listens on $PORT, in the current folder")
	cmd.Flags().IntVar(&port, "port", 0, "forward to something that already listens on this local port")
	cmd.Flags().BoolVar(&directory, "directory", false, "serve the page that lists every site")
	return cmd
}

// folder returns dir as an absolute path, and fails if it isn't a folder.
func folder(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s isn't a folder", abs)
	}
	return abs, nil
}

func newRmCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "rm NAME",
		Short: "Stop serving a site and delete its service",
		Long: `Stop serving a site and delete its service.

Run it on the machine that published the site. It stops and deletes the
site's unit if ax served it, and leaves the files and anything else that
listened on the site's port alone.`,
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.ExactArgs(1)(cmd, args); err != nil {
				return err
			}
			_, err := parseName(args[0])
			return err
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireServer(); err != nil {
				return err
			}
			name, _ := parseName(args[0])
			if err := remove(cmd.Context(), name); err != nil {
				return err
			}
			result := struct {
				Name Name `json:"name"`
			}{name}
			return output.Print(cmd, result, func(w io.Writer) error {
				_, err := fmt.Fprintf(w, "Removed %s\n", name)
				return err
			})
		},
	}
}
