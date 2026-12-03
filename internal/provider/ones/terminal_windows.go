//go:build windows

package ones

import (
	"golang.org/x/sys/windows"
	"io"
	"os"
)

func disableEcho(input io.Reader) (func(), error) {
	f, ok := input.(*os.File)
	if !ok {
		return func() {}, nil
	}
	h := windows.Handle(f.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return nil, err
	}
	if err := windows.SetConsoleMode(h, mode&^windows.ENABLE_ECHO_INPUT); err != nil {
		return nil, err
	}
	return func() { _ = windows.SetConsoleMode(h, mode) }, nil
}
