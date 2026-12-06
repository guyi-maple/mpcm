package yamltask

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Connect requests and validates this provider's configuration.
func Connect(ctx context.Context, args []string, in io.Reader, out io.Writer) (map[string]string, error) {
	fs := flag.NewFlagSet("yaml", flag.ContinueOnError)
	fs.SetOutput(out)
	path := fs.String("path", "", "YAML task file path")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() != 0 {
		return nil, errors.New("unexpected yaml provider arguments")
	}
	if *path == "" {
		if _, err := fmt.Fprint(out, "YAML task file path: "); err != nil {
			return nil, err
		}
		line, err := bufio.NewReader(in).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		*path = strings.TrimSpace(line)
	}
	if *path == "" {
		return nil, errors.New("YAML task file path is required")
	}
	absolute, err := filepath.Abs(*path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absolute)
	if err == nil {
		if info.IsDir() {
			return nil, errors.New("task path is a directory")
		}
		if _, err = (Provider{Path: absolute}).List(ctx); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return map[string]string{"path": absolute}, nil
}
