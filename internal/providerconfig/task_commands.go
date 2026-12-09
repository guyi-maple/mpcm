package providerconfig

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"mpcm/internal/jiratask"
	"mpcm/internal/onestask"
)

// taskCommandAdapter 注册专属命令的入口，CLI 不需要了解任何后端参数。
type taskCommandAdapter struct {
	help              func([]string, io.Writer) error
	connectHelp       func(io.Writer) error
	complete          func([]string, string) ([]string, cobra.ShellCompDirective)
	connectComplete   func([]string, string) ([]string, cobra.ShellCompDirective)
	mergeSettings     func(map[string]string, map[string]string)
	standalone        func([]string) bool
	standaloneCommand func(context.Context, []string, io.Writer) error
}

var taskCommandAdapters = map[string]taskCommandAdapter{
	"ones": {help: onestask.CommandHelp, connectHelp: onestask.ConnectHelp, complete: onestask.Complete, connectComplete: onestask.CompleteConnect, mergeSettings: onestask.MergeSettings},
	"jira": {help: jiratask.CommandHelp, connectHelp: jiratask.ConnectHelp, complete: jiratask.Complete, connectComplete: jiratask.CompleteConnect, standalone: jiratask.CanRunWithoutConnection, standaloneCommand: jiratask.Discovery},
}

func TaskCommandNames() []string {
	names := make([]string, 0, len(taskCommandAdapters))
	for name := range taskCommandAdapters {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
func ProviderNames(kind string) []string {
	if kind == "task" {
		return []string{"yaml", "ones", "jira"}
	}
	names := []string{}
	for name := range commands[kind] {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
func HasTaskCommand(name string) bool { _, ok := taskCommandAdapters[name]; return ok }
func TaskConnectHelp(name string, out io.Writer) bool {
	v, ok := taskCommandAdapters[name]
	if !ok {
		return false
	}
	_ = v.connectHelp(out)
	return true
}
func TaskConnectCompletion(name string, args []string, word string) ([]string, cobra.ShellCompDirective) {
	v, ok := taskCommandAdapters[name]
	if !ok {
		if len(args) > 0 && args[len(args)-1] == "--path" && !strings.HasPrefix(word, "-") {
			return nil, cobra.ShellCompDirectiveDefault
		}
		return []string{"--path", "--help", "--formt-json"}, cobra.ShellCompDirectiveNoFileComp
	}
	return v.connectComplete(args, word)
}
func TaskCommandCompletion(name string, args []string, word string) ([]string, cobra.ShellCompDirective) {
	v, ok := taskCommandAdapters[name]
	if !ok {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return v.complete(args, word)
}
func TaskCommand(ctx context.Context, name string, args []string, in io.Reader, out io.Writer) error {
	v, ok := taskCommandAdapters[name]
	if !ok {
		return fmt.Errorf("unknown task provider %q", name)
	}
	if len(args) == 0 {
		return v.help(nil, out)
	}
	for i, arg := range args {
		if arg == "--help" || arg == "-h" {
			return v.help(args[:i], out)
		}
	}
	if v.standalone != nil && v.standalone(args) {
		return v.standaloneCommand(ctx, args, out)
	}
	return CommandNamed(ctx, "task", name, args, in, out)
}
