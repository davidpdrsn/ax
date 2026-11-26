package cli

import (
	"fmt"
	"io"

	"github.com/davidpdrsn/ax/internal/output"
	"github.com/spf13/cobra"
)

func newVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version of ax",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			result := struct {
				Version string `json:"version"`
			}{version}
			return output.Print(cmd, result, func(w io.Writer) error {
				_, err := fmt.Fprintln(w, version)
				return err
			})
		},
	}
}
