package cli

import (
	_ "embed"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
)

//go:embed skill.md
var skillGuide string

func newSkillCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "skill",
		Short: "Print the agent skill for ax, with a list of every command",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return writeSkill(cmd.OutOrStdout(), cmd.Root())
		},
	}
}

// writeSkill prints the guide and then a list of the commands, built from
// the command tree so the list can't drift from the code.
func writeSkill(w io.Writer, root *cobra.Command) error {
	var b strings.Builder
	b.WriteString(skillGuide)
	b.WriteString("\n## Commands\n\n")
	listCommands(&b, root)
	_, err := io.WriteString(w, b.String())
	return err
}

func listCommands(b *strings.Builder, cmd *cobra.Command) {
	for _, sub := range cmd.Commands() {
		if !sub.IsAvailableCommand() || sub.Name() == "help" || sub.Name() == "completion" {
			continue
		}
		if sub.Runnable() {
			usage := strings.TrimSuffix(sub.UseLine(), " [flags]")
			fmt.Fprintf(b, "- `%s`: %s\n", usage, sub.Short)
		}
		listCommands(b, sub)
	}
}
