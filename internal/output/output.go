// Package output prints command results as JSON or as text for people.
package output

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/spf13/cobra"
)

// Print writes v to the command's stdout as indented JSON when --json is set,
// and calls human with the command's stdout otherwise.
func Print(cmd *cobra.Command, v any, human func(w io.Writer) error) error {
	asJSON, err := cmd.Flags().GetBool("json")
	if err != nil {
		return fmt.Errorf("reading --json: %w", err)
	}
	if !asJSON {
		return human(cmd.OutOrStdout())
	}
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
