package site

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// unitPath is where the unit file of name's site goes.
func unitPath(name Name) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "systemd", "user", name.unit()), nil
}

// unitFile returns the unit that runs p. Lingering starts it at boot,
// without a login.
func unitFile(name Name, source Source, p *process) string {
	var service strings.Builder
	argv := make([]string, len(p.Argv))
	for i, arg := range p.Argv {
		argv[i] = quoteArg(arg)
	}
	fmt.Fprintf(&service, "ExecStart=%s\n", strings.Join(argv, " "))
	if p.Dir != "" {
		fmt.Fprintf(&service, "WorkingDirectory=%s\n", escapeSpecifiers(p.Dir))
	}
	for _, env := range p.Env {
		fmt.Fprintf(&service, "Environment=%s\n", quoteEnv(env))
	}
	return fmt.Sprintf(`# Written by ax site publish. Remove it with ax site rm %s.
[Unit]
Description=ax site %s: %s

[Service]
%sRestart=always
RestartSec=5

[Install]
WantedBy=default.target
`, name, name, escapeSpecifiers(source.String()), service.String())
}

// quoteArg quotes s as one argument of ExecStart, where % starts a specifier
// and $ a variable.
func quoteArg(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`).Replace(s) + `"`
}

// quoteEnv quotes a KEY=VALUE pair for Environment, where % starts a
// specifier.
func quoteEnv(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(s) + `"`
}

// escapeSpecifiers escapes the % that starts a specifier in a unit setting.
func escapeSpecifiers(s string) string { return strings.ReplaceAll(s, "%", "%%") }

// axPath returns the path to run ax by in a unit: the path this ax was run
// by, without resolving symlinks. On a server that's
// /run/current-system/sw/bin/ax, which still exists after a switch and a
// garbage collection, unlike the store path it links to.
func axPath() (string, error) {
	if strings.Contains(os.Args[0], "/") {
		return filepath.Abs(os.Args[0])
	}
	return exec.LookPath(os.Args[0])
}

// installUnit writes and (re)starts the unit that serves source on port.
func installUnit(ctx context.Context, name Name, source Source, port int) error {
	path, err := unitPath(name)
	if err != nil {
		return err
	}
	ax, err := axPath()
	if err != nil {
		return fmt.Errorf("finding ax for the unit: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(unitFile(name, source, source.process(port, ax))), 0o644); err != nil {
		return err
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", name.unit()}, {"restart", name.unit()}} {
		if err := systemctl(ctx, args...); err != nil {
			return err
		}
	}
	return nil
}

// removeUnit stops and deletes name's unit, if it has one.
func removeUnit(ctx context.Context, name Name) error {
	path, err := unitPath(name)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err := systemctl(ctx, "disable", "--now", name.unit()); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	return systemctl(ctx, "daemon-reload")
}

func systemctl(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, "systemctl", append([]string{"--user"}, args...)...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("systemctl --user %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(out.String()))
	}
	return nil
}
