package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = Main(context.Background(), args, &out, &errOut)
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
		{[]string{"site"}, exitOK},
		{[]string{"site", "publish"}, exitUsage},
		{[]string{"site", "publish", "Bad_Name", "--port", "80"}, exitUsage},
		{[]string{"site", "publish", "x"}, exitUsage},
		{[]string{"site", "publish", "x", "dir", "--port", "80"}, exitUsage},
		{[]string{"site", "publish", "x", "--port", "80", "--directory"}, exitUsage},
		{[]string{"site", "publish", "x", "--port", "0"}, exitUsage},
		{[]string{"site", "publish", "x", "--command", " "}, exitUsage},
		{[]string{"site", "publish", "x", "--command", "srv", "--port", "80"}, exitUsage},
		{[]string{"site", "rm"}, exitUsage},
		{[]string{"site", "rm", "-x"}, exitUsage},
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
