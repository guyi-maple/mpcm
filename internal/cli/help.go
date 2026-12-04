package cli

import (
	"fmt"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"io"
	"mpcm/internal/providerconfig"
	"os"
	"path/filepath"
	"strings"
)

func providerNames(kind string) []string {
	switch kind {
	case "task":
		return []string{"yaml", "ones"}
	case "coordination":
		return []string{"git"}
	case "storage":
		return []string{"file"}
	}
	return nil
}

// Provider 使用自己的参数解析器，因此显式提供补全候选。
func providerCompletion(kind string) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(_ *cobra.Command, args []string, word string) ([]string, cobra.ShellCompDirective) {
		var candidates []string
		if len(args) == 0 {
			candidates = []string{"connect", "info"}
			if kind == "task" {
				cfg, err := providerconfig.Load()
				if err == nil && cfg.Task.Name == "ones" {
					candidates = append(candidates, "project", "issue-type", "status")
				}
			}
		} else if args[0] == "connect" {
			if len(args) == 1 {
				candidates = providerNames(kind)
			} else if strings.HasPrefix(word, "-") {
				if args[1] == "ones" {
					candidates = []string{"--url", "--project", "--issue-type", "--token-file", "--status-map", "--help"}
				} else {
					candidates = []string{"--path", "--help"}
				}
			} else if len(args) > 2 && (args[len(args)-1] == "--path" || args[len(args)-1] == "--token-file") {
				return nil, cobra.ShellCompDirectiveDefault
			}
		} else if len(args) == 1 && args[0] == "status" {
			candidates = []string{"list", "mappings"}
		} else if len(args) == 1 && args[0] == "project" {
			candidates = []string{"search"}
		} else if len(args) == 1 && args[0] == "issue-type" {
			candidates = []string{"list"}
		} else if strings.HasPrefix(word, "-") {
			if args[0] == "project" {
				candidates = []string{"--name", "--help"}
			} else if args[0] == "issue-type" {
				candidates = []string{"--project", "--help"}
			}
		}
		return candidates, cobra.ShellCompDirectiveNoFileComp
	}
}

// 所有命令都应在父级帮助中可发现，并说明参数的作用。
func applyCommandHelp(root *cobra.Command) {
	descriptions := map[string]string{
		"version": "Show the CLI version", "iteration bind": "Bind a local iteration to a task provider iteration", "iteration binding": "Show the task provider iteration binding", "iteration create": "Create an iteration (requires --name)", "iteration current": "Select the current iteration", "iteration list": "List iterations", "iteration add-task": "Add an existing task to an iteration", "iteration archive run": "Archive a completed iteration", "iteration archive show": "Show the archive snapshot as JSON", "iteration archive lock": "Inspect the archive lock", "iteration archive recover": "Recover an interrupted archive lock after reconciliation", "iteration archive status": "Show archive progress", "iteration archive check": "Check whether all iteration tasks are complete", "design get": "Show the overview and design sections", "task list": "List tasks in the selected iteration", "task get": "Show a task", "task context": "Show a task and its referenced design sections", "task refs": "Replace design references under a lease", "task lease get": "Show the task lease", "task lease claim": "Acquire a lease and output its credential and fence", "task lease renew": "Renew a task lease", "task lease release": "Release a task lease", "task lease finish-recovery": "Finish recovery after reconciling previous writes",
	}
	details := map[string]string{
		"iteration bind":             "Bind a local iteration to an existing remote task provider iteration. Requires coordination and --provider-iteration ID. Mapping is permanent and unique within the provider namespace; no remote validation is performed. Example: mpcm iteration bind sprint-1 --provider-iteration REMOTE_ID",
		"iteration binding":          "Show the remote iteration ID associated with a local iteration for the selected task provider. Example: mpcm iteration binding sprint-1",
		"iteration":                  "Iterations group tasks, design and archives. Select one with current or --iteration.",
		"iteration create":           "Create an active iteration. ID must be unique and --name is required. Example: mpcm iteration create sprint-1 --name 'Sprint 1'",
		"iteration current":          "Select an existing iteration for subsequent task and design commands. Writes the selection to the provider configuration. Example: mpcm iteration current sprint-1",
		"iteration list":             "List iteration IDs, states and names.",
		"iteration add-task":         "Associate an existing TASK ID with ITERATION. Requires a task provider and coordination provider. Example: mpcm iteration add-task sprint-1 TASK-1",
		"iteration archive":          "Archive ID snapshots its design and completed tasks, then archives tasks and removes active iteration design and references. Requires coordination and all tasks complete. Use check before run and status to inspect progress. Example: mpcm iteration archive run sprint-1",
		"iteration archive run":      "Archive an iteration after checking all tasks are complete. Saves a snapshot, archives tasks, then removes active design and references. Example: mpcm iteration archive run sprint-1",
		"iteration archive show":     "Print the saved iteration snapshot as JSON. Example: mpcm iteration archive show sprint-1",
		"iteration archive lock":     "Print the iteration archive lock as JSON. Example: mpcm iteration archive lock sprint-1",
		"iteration archive status":   "Print the archive phase or not_started. Example: mpcm iteration archive status sprint-1",
		"iteration archive check":    "Check that every associated task is complete without performing archival. Example: mpcm iteration archive check sprint-1",
		"iteration archive recover":  "Recover an interrupted archive lock. Requires --session, --actor, --reason and --confirm-reconciled after the old process and writes have stopped and state has been reconciled. Example: mpcm iteration archive recover sprint-1 --session SESSION --actor USER --reason REASON --confirm-reconciled",
		"design":                     "Read or replace the design for the selected iteration.",
		"design get":                 "Print the overview and sections of the selected iteration's design. Example: mpcm design get",
		"design put":                 "Replace the entire design for the selected iteration. Requires --overview FILE; repeat --section ID=FILE for sections. A single FILE may be - for stdin. Requires coordination and an active iteration. Example: mpcm design put --overview overview.txt --section api=api.txt",
		"task":                       "Manage tasks and their leases. Use --iteration or select a current iteration.",
		"task list":                  "List task ID, status, version and title. With a selected iteration, lists its members only. Example: mpcm task list",
		"task get":                   "Print the task identified by ID, including its parent when present. Example: mpcm task get TASK-1",
		"task children":              "List direct children of ID in the selected iteration. Example: mpcm task children TASK-1",
		"task tree":                  "Show the task hierarchy for the selected iteration. Optionally pass ID to show its descendants. Example: mpcm task tree TASK-1",
		"task context":               "Print the task, design overview and referenced sections. Example: mpcm task context TASK-1",
		"task create":                "Create a task in the selected iteration; --parent ID creates a child of an existing task in the same iteration. ONES may enforce its own issue hierarchy rules. ONES requires a provider iteration binding (iteration bind). Requires --title and coordination; --description reads a file or - for stdin. If association fails, the created ID is reported for recovery. Example: mpcm task create --title 'Implement API' --description task.txt",
		"task refs":                  "Replace all design section references for ID. Requires a selected iteration, --version, --credential and --fence from a lease. Repeat --ref; no --ref clears references. Example: mpcm task refs TASK-1 --version VERSION --credential SECRET --fence 1 --ref api",
		"task transition":            "Change status under an active lease. Supply --credential, --fence, --version, --actor, --from and --to; use unified status values todo, doing and done; the provider maps them to its own statuses. Example: mpcm task transition TASK-1 --credential SECRET --fence 1 --version VERSION --actor USER --from todo --to doing",
		"task lease":                 "Acquire, inspect, renew, release or recover task leases. Claim returns a secret credential and fence; retain both for writes.",
		"task lease get":             "Print the lease record as JSON. Example: mpcm task lease get TASK-1",
		"task lease claim":           "Acquire a lease for a task in the selected active iteration. Supply --owner; --ttl defaults to 1m. Returns credential, fence and expiry as JSON. Example: mpcm task lease claim TASK-1 --owner USER --ttl 5m",
		"task lease renew":           "Renew using --owner, --credential and --fence from the current lease; --ttl defaults to 1m. Example: mpcm task lease renew TASK-1 --owner USER --credential SECRET --fence 1 --ttl 5m",
		"task lease release":         "Release using --owner, --credential and --fence from the current lease. Example: mpcm task lease release TASK-1 --owner USER --credential SECRET --fence 1",
		"task lease recover":         "Start recovery for an expired session. Supply --session, --actor, --reason and --confirm-stopped after checking the previous agent has stopped. Example: mpcm task lease recover TASK-1 --session SESSION --actor USER --reason REASON --confirm-stopped",
		"task lease finish-recovery": "Complete recovery after previous writes have ended and the task state is reconciled. Requires --confirm-reconciled. Example: mpcm task lease finish-recovery TASK-1 --confirm-reconciled",
		"version":                    "Print the CLI version. Example: mpcm version",
		"provider":                   "Connect a task, coordination or storage provider. Configuration is stored in .mpcm/providers.yaml or the file named by MPCM_CONFIG. Run mpcm provider KIND --help for provider commands.",
	}
	var visit func(*cobra.Command)
	visit = func(c *cobra.Command) {
		key := strings.TrimPrefix(c.CommandPath(), "mpcm ")
		if c.Short == "" {
			c.Short = descriptions[key]
		}
		if detail := details[key]; detail != "" {
			c.Long = detail
		}
		if c.ValidArgsFunction == nil {
			c.ValidArgsFunction = cobra.NoFileCompletions
		}
		// 未声明文件类型的选项不应补全本地文件或访问后端。
		c.Flags().VisitAll(func(f *pflag.Flag) {
			if f.Value.Type() == "bool" || f.Name == "help" {
				return
			}
			if key == "task transition" && (f.Name == "from" || f.Name == "to") {
				_ = c.RegisterFlagCompletionFunc(f.Name, func(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
					return []string{"todo", "doing", "done"}, cobra.ShellCompDirectiveNoFileComp
				})
				return
			}
			if key == "design put" && f.Name == "section" {
				_ = c.RegisterFlagCompletionFunc(f.Name, completeSectionFile)
				return
			}
			if (key == "design put" && f.Name == "overview") || (key == "task create" && f.Name == "description") {
				return
			}
			_ = c.RegisterFlagCompletionFunc(f.Name, cobra.NoFileCompletions)
		})
		for _, child := range c.Commands() {
			visit(child)
		}
	}
	visit(root)
	_ = root.RegisterFlagCompletionFunc("iteration", cobra.NoFileCompletions)
}

// 帮助无需连接后端，避免 Agent 为查询用法而触发网络或依赖配置。
func providerHelp(out io.Writer, kind string, args []string) bool {
	if len(args) < 2 || (args[len(args)-1] != "--help" && args[len(args)-1] != "-h") || args[0] == "connect" {
		return false
	}
	key := strings.Join(args[:len(args)-1], " ")
	var help string
	switch key {
	case "info":
		help = "Show the selected provider configuration as JSON. No arguments."
	case "status":
		if kind == "task" {
			help = "Commands: list (show ONES project status IDs); mappings (show configured ID mappings)."
		}
	case "status list":
		if kind == "task" {
			help = "List ONES project status IDs and names as JSON. Requires a connected ONES provider. Example: mpcm provider task status list"
		}
	case "status mappings":
		if kind == "task" {
			help = "Show configured ONES status ID to unified status mappings as JSON. Example: mpcm provider task status mappings"
		}
	case "project":
		if kind == "task" {
			help = "Commands: search --name NAME (search ONES projects)."
		}
	case "project search":
		if kind == "task" {
			help = "Search ONES projects by name and print JSON. Requires --name NAME. Example: mpcm provider task project search --name MPCM"
		}
	case "issue-type":
		if kind == "task" {
			help = "Commands: list [--project ID] (list ONES issue types)."
		}
	case "issue-type list":
		if kind == "task" {
			help = "List ONES issue types as JSON. --project ID overrides the configured project; defaults to the connected project. Example: mpcm provider task issue-type list --project PROJECT_ID"
		}
	}
	if help == "" {
		return false
	}
	fmt.Fprintf(out, "Usage: mpcm provider %s %s\n\n%s\n", kind, key, help)
	return true
}

// --section 的值是 ID=FILE，保留 ID 前缀后补全路径。
func completeSectionFile(_ *cobra.Command, _ []string, word string) ([]string, cobra.ShellCompDirective) {
	id, path, ok := strings.Cut(word, "=")
	if !ok || id == "" {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	dir, base := filepath.Split(path)
	lookup := dir
	if lookup == "" {
		lookup = "."
	}
	entries, err := os.ReadDir(lookup)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var results []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), base) {
			value := id + "=" + dir + entry.Name()
			if entry.IsDir() {
				value += "/"
			}
			results = append(results, value)
		}
	}
	return results, cobra.ShellCompDirectiveNoFileComp
}

func providerConnectHelp(out io.Writer, kind, name string) bool {
	var detail string
	switch kind + "/" + name {
	case "task/yaml":
		detail = "--path FILE: YAML task file. If omitted, prompts for a path. The file is created on first task creation."
	case "task/ones":
		detail = "--project ID, --issue-type ID and --token-file FILE are required. The token file must be readable only by its owner. --url URL defaults to https://mcp.ones.cn/mcp and must use HTTPS. Repeat --status-map STATUS_ID=todo|doing|done to map ONES workflow target IDs. Status categories to_do, in_progress and done map automatically when reading; explicit mappings take precedence. A transition requires mappings for all its workflow targets. Connection performs read-only ONES metadata checks."
	case "coordination/git":
		detail = "--path REPO: existing shared Git repository. If omitted, prompts for a path. All collaborators must use the same repository."
	case "storage/file":
		detail = "--path DIR: storage directory. If omitted, prompts for a path. A missing directory can be created when storing data."
	default:
		return false
	}
	fmt.Fprintf(out, "Usage: mpcm provider %s connect %s [options]\n\n%s\n\nValidates the settings and saves the selection to .mpcm/providers.yaml (or MPCM_CONFIG). Paths are stored as absolute paths.\n", kind, name, detail)
	if name == "ones" {
		fmt.Fprintln(out, "Example: mpcm provider task connect ones --project PROJECT_ID --issue-type TYPE_ID --token-file /path/to/token")
	} else {
		fmt.Fprintf(out, "Example: mpcm provider %s connect %s --path /path/to/%s\n", kind, name, name)
	}
	return true
}
