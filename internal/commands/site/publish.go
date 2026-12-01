package site

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// The ports ax picks from for the sites it serves.
const (
	firstPort = 8500
	lastPort  = 8999
)

// publish makes name serve source. port is the local port of a Port source.
func publish(ctx context.Context, name Name, source Source, port int, log io.Writer) (Site, error) {
	unlock, err := lock()
	if err != nil {
		return Site{}, err
	}
	defer unlock()

	machine, err := os.Hostname()
	if err != nil {
		return Site{}, err
	}
	api, err := newAPI()
	if err != nil {
		return Site{}, err
	}
	tailnet, err := tailnetName(ctx)
	if err != nil {
		return Site{}, err
	}
	services, err := api.services(ctx)
	if err != nil {
		return Site{}, err
	}
	existing, found := findService(services, name)
	if found {
		if owner := existing.Annotations[annotationMachine]; owner != "" && owner != machine {
			return Site{}, fmt.Errorf("%s is published on %s. Pick another name, or run 'ax site rm %s' there first", name, owner, name)
		}
	}

	if _, forwards := source.(Port); forwards {
		if err := removeUnit(ctx, name); err != nil {
			return Site{}, err
		}
	} else {
		port = pickPort(existing, found, takenPorts(services, machine), portFree)
		if port == 0 {
			return Site{}, fmt.Errorf("no free port from %d to %d", firstPort, lastPort)
		}
		_, _ = fmt.Fprintf(log, "starting %s on port %d\n", name.unit(), port)
		if err := installUnit(ctx, name, source, port); err != nil {
			return Site{}, err
		}
		if err := waitForPort(ctx, port); err != nil {
			return Site{}, fmt.Errorf("%s didn't start listening on port %d. See 'journalctl --user -u %s': %w", name.unit(), port, name.unit(), err)
		}
	}

	svc := service{
		Name:  name.service(),
		Ports: []string{"tcp:443"},
		Tags:  []string{siteTag},
		Annotations: map[string]string{
			annotationMachine: machine,
			annotationPort:    strconv.Itoa(port),
			annotationServes:  source.String(),
		},
	}
	if found {
		// Keeps the service's addresses.
		svc.Addrs = existing.Addrs
	}
	if err := api.putService(ctx, svc); err != nil {
		return Site{}, err
	}
	if err := serve(ctx, name, port); err != nil {
		return Site{}, err
	}
	return siteOf(svc, tailnet), nil
}

// remove stops serving name and deletes its service.
func remove(ctx context.Context, name Name) error {
	unlock, err := lock()
	if err != nil {
		return err
	}
	defer unlock()

	machine, err := os.Hostname()
	if err != nil {
		return err
	}
	api, err := newAPI()
	if err != nil {
		return err
	}
	services, err := api.services(ctx)
	if err != nil {
		return err
	}
	existing, found := findService(services, name)
	if !found {
		return fmt.Errorf("there's no site named %s", name)
	}
	if owner := existing.Annotations[annotationMachine]; owner != "" && owner != machine {
		return fmt.Errorf("%s is published on %s. Run 'ax site rm %s' there", name, owner, name)
	}
	if err := unserve(ctx, name); err != nil {
		return err
	}
	if err := removeUnit(ctx, name); err != nil {
		return err
	}
	return api.deleteService(ctx, name)
}

func findService(services []service, name Name) (service, bool) {
	for _, s := range services {
		if s.Name == name.service() {
			return s, true
		}
	}
	return service{}, false
}

// takenPorts returns the ports of the sites on machine.
func takenPorts(services []service, machine string) map[int]bool {
	taken := map[int]bool{}
	for _, s := range services {
		if s.Annotations[annotationMachine] != machine {
			continue
		}
		if port, err := strconv.Atoi(s.Annotations[annotationPort]); err == nil {
			taken[port] = true
		}
	}
	return taken
}

// pickPort returns the port for a site that ax serves: the port it had if ax
// served it before, or else the first port in the range that no site on this
// machine has and that free says nothing listens on. It returns 0 when every
// port is taken.
func pickPort(existing service, found bool, taken map[int]bool, free func(int) bool) int {
	if found && existing.Annotations[annotationServes] != (Port{}).String() {
		if port, err := strconv.Atoi(existing.Annotations[annotationPort]); err == nil && port >= firstPort && port <= lastPort {
			return port
		}
	}
	for port := firstPort; port <= lastPort; port++ {
		if !taken[port] && free(port) {
			return port
		}
	}
	return 0
}

func portFree(port int) bool {
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = l.Close()
	return true
}

func waitForPort(ctx context.Context, port int) error {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var d net.Dialer
	for {
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			return conn.Close()
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// lock keeps two publish or rm runs on this machine from picking the same
// port or racing on a unit.
func lock() (unlock func(), err error) {
	dir, err := stateDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "site.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, errors.Join(errors.New("locking site.lock"), err)
	}
	return func() { _ = f.Close() }, nil
}

func stateDir() (string, error) {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return filepath.Join(dir, "ax"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "ax"), nil
}
