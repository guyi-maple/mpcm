package gitcoordination

import (
	"context"
	"fmt"
	"io"
	"mpcm/internal/output"
)

// Command handles provider-specific commands for the selected Git provider.
func Command(ctx context.Context, args []string, settings map[string]string, in io.Reader, out io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintln(out, "Git coordination provider commands:\n  info    Show configured repository\n  --help  Show this help")
		return err
	}
	switch args[0] {
	case "info":
		if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
			_, err := fmt.Fprintln(out, "Usage: mpcm provider coordination info")
			return err
		}
		if len(args) != 1 {
			return fmt.Errorf("info takes no arguments")
		}
		return output.Write(out, output.JSON(ctx), map[string]string{"path": settings["path"]})
	default:
		return fmt.Errorf("unknown Git coordination provider command %q", args[0])
	}
}
