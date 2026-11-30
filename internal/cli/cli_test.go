package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// run runs ax as built for macOS, which has every command.
func run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return runOn(t, "darwin", args...)
}

func runOn(t *testing.T, goos string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = execute(context.Background(), newRoot(goos), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestExitCodes(t *testing.T) {
	tests := []struct {
		args []string
		want int
	}{
		{[]string{"version"}, exitOK},
		{[]string{}, exitOK},
		{[]string{"no-such-command"}, exitUsage},
		{[]string{"version", "--no-such-flag"}, exitUsage},
		{[]string{"version", "extra-arg"}, exitUsage},
		{[]string{"calendar"}, exitOK},
		{[]string{"calendar", "no-such-command"}, exitUsage},
		{[]string{"calendar", "add", "Lunch"}, exitUsage},
		{[]string{"calendar", "add", "--start", "12:00"}, exitUsage},
		{[]string{"calendar", "add", "Lunch", "--start", "noon"}, exitUsage},
		{[]string{"calendar", "add", "Lunch", "--start", "12:00", "--duration", "0s"}, exitUsage},
		{[]string{"calendar", "list", "--days", "0"}, exitUsage},
		{[]string{"calendar", "list", "--from", "tomorrow"}, exitUsage},
		{[]string{"calendar", "get"}, exitUsage},
		{[]string{"calendar", "update", "some-id"}, exitUsage},
		{[]string{"calendar", "update", "some-id", "--duration", "-1h"}, exitUsage},
		{[]string{"calendar", "delete"}, exitUsage},
		{[]string{"weather", "extra-arg"}, exitUsage},
	}
	for _, tt := range tests {
		code, _, stderr := run(t, tt.args...)
		if code != tt.want {
			t.Errorf("ax %s: exit code %d, want %d (stderr: %q)", strings.Join(tt.args, " "), code, tt.want, stderr)
		}
	}
}

func TestVersionJSON(t *testing.T) {
	_, stdout, _ := run(t, "version", "--json")
	var got struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
	}
	if got.Version != version {
		t.Errorf("version %q, want %q", got.Version, version)
	}
}

func TestSkillListsCommands(t *testing.T) {
	code, stdout, _ := run(t, "skill")
	if code != exitOK {
		t.Fatalf("exit code %d", code)
	}
	for _, want := range []string{"# ax", "- `ax version`: Print the version of ax"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("skill output is missing %q:\n%s", want, stdout)
		}
	}
	for _, unwanted := range []string{"ax help", "ax completion"} {
		if strings.Contains(stdout, unwanted) {
			t.Errorf("skill output lists %q:\n%s", unwanted, stdout)
		}
	}
}

func TestMacOSOnlyCommandsAreLeftOutOnLinux(t *testing.T) {
	code, _, _ := runOn(t, "linux", "calendar", "list")
	if code != exitUsage {
		t.Errorf("ax calendar list on linux: exit code %d, want %d", code, exitUsage)
	}
	_, stdout, _ := runOn(t, "linux", "skill")
	if strings.Contains(stdout, "- `ax calendar") {
		t.Errorf("skill output on linux lists ax calendar:\n%s", stdout)
	}
	if !strings.Contains(stdout, "- `ax weather`") {
		t.Errorf("skill output on linux is missing ax weather:\n%s", stdout)
	}
}
