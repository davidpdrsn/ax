package site

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"html/template"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// The serve commands are what the units of published sites run, so they're
// hidden from help and ax skill.

func newServeFilesCommand() *cobra.Command {
	var port int
	cmd := &cobra.Command{
		Use:    "serve-files DIR",
		Short:  "Serve the files in DIR on a local port",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return listen(cmd.Context(), port, filesHandler(args[0]))
		},
	}
	cmd.Flags().IntVar(&port, "port", 0, "local port to listen on")
	_ = cmd.MarkFlagRequired("port")
	return cmd
}

func newServeDirectoryCommand() *cobra.Command {
	var port int
	var tailnet string
	cmd := &cobra.Command{
		Use:    "serve-directory",
		Short:  "Serve the page that lists every site on a local port",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			api, err := newAPI()
			if err != nil {
				return err
			}
			return listen(cmd.Context(), port, directoryHandler(api, tailnet))
		},
	}
	cmd.Flags().IntVar(&port, "port", 0, "local port to listen on")
	cmd.Flags().StringVar(&tailnet, "tailnet", "", "the tailnet's DNS name, for the links")
	_ = cmd.MarkFlagRequired("port")
	_ = cmd.MarkFlagRequired("tailnet")
	return cmd
}

// filesHandler serves the files in dir, except those with a part of their
// path that starts with a dot, so publishing a repo doesn't publish its .git.
func filesHandler(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for part := range strings.SplitSeq(r.URL.Path, "/") {
			if strings.HasPrefix(part, ".") {
				http.NotFound(w, r)
				return
			}
		}
		files.ServeHTTP(w, r)
	})
}

// listen serves handler on the local port until ctx is done.
func listen(ctx context.Context, port int, handler http.Handler) error {
	server := &http.Server{
		Addr:              net.JoinHostPort("127.0.0.1", strconv.Itoa(port)),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// directoryHandler serves the directory page on every path. It asks the API
// for the sites on each request and tells browsers not to keep the page, so
// it never shows an old list.
func directoryHandler(api *api, tailnet string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		services, err := api.services(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		var page bytes.Buffer
		if err := directoryPage(&page, sitesOf(services, tailnet), tailnet); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(page.Bytes())
	})
}

//go:embed directory.html
var directoryHTML string

var directoryTemplate = template.Must(template.New("directory").Parse(directoryHTML))

// directoryPage writes the page that lists sites, leaving out the directory
// itself.
func directoryPage(w *bytes.Buffer, sites []Site, tailnet string) error {
	sites = slices.DeleteFunc(slices.Clone(sites), func(s Site) bool {
		return s.Serves == Directory{}.String()
	})
	var machines []string
	for _, s := range sites {
		if s.Machine != "" && !slices.Contains(machines, s.Machine) {
			machines = append(machines, s.Machine)
		}
	}
	slices.Sort(machines)
	return directoryTemplate.Execute(w, struct {
		Sites    []Site
		Machines []string
		Tailnet  string
	}{sites, machines, tailnet})
}
