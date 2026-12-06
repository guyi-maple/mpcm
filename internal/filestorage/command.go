package filestorage

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"mpcm/internal/output"
	"os"
	"path/filepath"
	"strings"
)

func Connect(ctx context.Context, args []string, in io.Reader, out io.Writer) (map[string]string, error) {
	fs := flag.NewFlagSet("file", flag.ContinueOnError)
	fs.SetOutput(out)
	path := fs.String("path", "", "directory for design and reference files")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() != 0 {
		return nil, errors.New("unexpected file provider arguments")
	}
	if *path == "" {
		if _, err := fmt.Fprint(out, "Storage directory: "); err != nil {
			return nil, err
		}
		v, err := bufio.NewReader(in).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		*path = strings.TrimSpace(v)
	}
	if *path == "" {
		return nil, errors.New("storage directory required")
	}
	p, err := filepath.Abs(*path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(p)
	if err == nil && !info.IsDir() {
		return nil, errors.New("storage path is not a directory")
	}
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return map[string]string{"path": p}, nil
}
func Command(ctx context.Context, args []string, settings map[string]string, in io.Reader, out io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintln(out, "File storage provider commands:\n  info    Show configured directory\n  --help  Show this help")
		return err
	}
	if args[0] == "info" {
		if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
			_, err := fmt.Fprintln(out, "Usage: mpcm provider storage info")
			return err
		}
		if len(args) != 1 {
			return errors.New("info takes no arguments")
		}
		return output.Write(out, output.JSON(ctx), map[string]string{"path": settings["path"]})
	}
	return fmt.Errorf("unknown file storage command %q", args[0])
}
