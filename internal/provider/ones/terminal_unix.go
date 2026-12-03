//go:build !windows

package ones

import (
	"io"
	"os"
	"os/exec"
)

func disableEcho(input io.Reader) (func(), error) {
	f, ok := input.(*os.File)
	if !ok {
		return func() {}, nil
	}
	cmd := exec.Command("stty", "-echo")
	cmd.Stdin = f
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return func() { cmd := exec.Command("stty", "echo"); cmd.Stdin = f; _ = cmd.Run() }, nil
}
