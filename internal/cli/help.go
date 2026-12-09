package cli

import (
	"fmt"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"io"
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
				candidates = append(candidates, "ones", "check")
			}
		} else if args[0] == "check" && kind == "task" && strings.HasPrefix(word, "-") {
			candidates = []string{"--requirement", "--formt-json", "--help"}
		} else if args[0] == "connect" {
			if len(args) == 1 {
				candidates = providerNames(kind)
			} else if strings.HasPrefix(word, "-") {
				if args[1] == "ones" {
					candidates = []string{"--url", "--project", "--project-name", "--issue-type", "--issue-type-name", "--token-file", "--status-map", "--help"}
				} else {
					candidates = []string{"--path", "--help"}
				}
			} else if len(args) > 2 && (args[len(args)-1] == "--path" || args[len(args)-1] == "--token-file") {
				return nil, cobra.ShellCompDirectiveDefault
			}
		} else if kind == "task" && args[0] == "ones" {
			sub := args[1:]
			if len(sub) == 0 {
				candidates = []string{"info", "project", "issue-type", "status", "iteration", "requirement", "task", "workflow"}
			} else if len(sub) == 1 {
				switch sub[0] {
				case "iteration":
					candidates = []string{"list", "search"}
				case "requirement":
					candidates = []string{"list", "approve", "reconcile"}
				case "workflow":
					candidates = []string{"show", "set-status", "set-route"}
				case "task":
					candidates = []string{"create"}
				case "status":
					candidates = []string{"list", "mappings"}
				case "project":
					candidates = []string{"search"}
				case "issue-type":
					candidates = []string{"list"}
				}
			} else if len(sub) > 2 && sub[0] == "workflow" && sub[1] == "set-status" && sub[len(sub)-1] == "--step" && !strings.HasPrefix(word, "-") {
				candidates = []string{"planning", "design", "approved", "development", "development_done"}
			} else if len(sub) > 2 && sub[0] == "task" && sub[len(sub)-1] == "--description-file" && !strings.HasPrefix(word, "-") {
				return nil, cobra.ShellCompDirectiveDefault
			} else if strings.HasPrefix(word, "-") {
				switch sub[0] {
				case "requirement":
					candidates = []string{"--iteration", "--formt-json", "--help"}
					if sub[1] == "reconcile" {
						candidates = append(candidates, "--requirement")
					}
				case "workflow":
					if sub[1] == "set-status" {
						candidates = []string{"--step", "--name", "--help"}
					}
					if sub[1] == "set-route" {
						candidates = []string{"--from", "--to", "--via", "--help"}
					}
				case "task":
					candidates = []string{"--iteration", "--requirement", "--title", "--description", "--description-file", "--help"}
				case "iteration":
					candidates = []string{"--project", "--formt-json", "--help"}
					if sub[1] == "search" {
						candidates = append(candidates, "--name")
					}
				case "project":
					candidates = []string{"--name", "--help"}
				case "issue-type":
					candidates = []string{"--project", "--help"}
				}
			}
		}
		if strings.HasPrefix(word, "-") {
			candidates = append(candidates, "--formt-json")
		}
		return candidates, cobra.ShellCompDirectiveNoFileComp
	}
}

// 所有命令都应在父级帮助中可发现，并说明参数的作用。
func applyCommandHelp(root *cobra.Command) {
	descriptions := map[string]string{
		"version": "Show the CLI version", "iteration bind": "Bind a local iteration to a task provider iteration", "iteration binding": "Show the task provider iteration binding", "iteration create": "Create an iteration (requires --name)", "iteration current": "Select the current iteration", "iteration list": "List iterations", "iteration add-task": "Add an existing task to an iteration", "iteration archive run": "Archive a completed iteration", "iteration archive show": "Show the archive snapshot", "iteration archive lock": "Inspect the archive lock", "iteration archive recover": "Recover an interrupted archive lock after reconciliation", "iteration archive status": "Show archive progress", "iteration archive check": "Check whether all iteration tasks are complete", "design get": "Show the overview and design sections", "task list": "List tasks in the selected iteration", "task get": "Show a task", "task context": "Show a task and its referenced design sections", "task refs": "Replace design references under a lease", "task lease get": "Show the task lease", "task lease claim": "Acquire a lease and output its credential and fence", "task lease renew": "Renew a task lease", "task lease release": "Release a task lease", "task lease finish-recovery": "Finish recovery after reconciling previous writes",
	}
	details := map[string]string{
		"iteration bind":             "Bind a local iteration to an existing remote task provider iteration. Requires Git coordination (defaults to the current repository) and --provider-iteration ID. Mapping is permanent and unique within the provider namespace; no remote validation is performed. Example: mpcm iteration bind sprint-1 --provider-iteration REMOTE_ID",
		"iteration binding":          "Show the remote iteration ID associated with a local iteration for the selected task provider. Example: mpcm iteration binding sprint-1",
		"iteration":                  "Iterations group tasks, design and archives. Select one with current or --iteration.",
		"iteration create":           "Create an active iteration. ID must be unique and --name is required. Example: mpcm iteration create sprint-1 --name 'Sprint 1'",
		"iteration current":          "Select an existing iteration for subsequent task and design commands. Writes the selection to the provider configuration. Example: mpcm iteration current sprint-1",
		"iteration list":             "List iteration IDs, states and names.",
		"iteration add-task":         "Associate an existing TASK ID with ITERATION. Requires a task provider and coordination provider. Example: mpcm iteration add-task sprint-1 TASK-1",
		"iteration archive":          "Archive ID snapshots its design and completed tasks, then archives tasks and removes active iteration design and references. Requires coordination and all tasks complete. Use check before run and status to inspect progress. Example: mpcm iteration archive run sprint-1",
		"iteration archive run":      "Archive an iteration after checking all tasks are complete. Saves a snapshot, archives tasks, then removes active design and references. Example: mpcm iteration archive run sprint-1",
		"iteration archive show":     "Print the saved iteration snapshot. Example: mpcm iteration archive show sprint-1",
		"iteration archive lock":     "Print the iteration archive lock. Example: mpcm iteration archive lock sprint-1",
		"iteration archive status":   "Print the archive phase or not_started. Example: mpcm iteration archive status sprint-1",
		"iteration archive check":    "Check that every associated task is complete without performing archival. Example: mpcm iteration archive check sprint-1",
		"iteration archive recover":  "Recover an interrupted archive lock. Requires --session, --actor, --reason and --confirm-reconciled after the old process and writes have stopped and state has been reconciled. Example: mpcm iteration archive recover sprint-1 --session SESSION --actor USER --reason REASON --confirm-reconciled",
		"design":                     "Read or replace the design for the selected iteration.",
		"design get":                 "Print the overview and sections of the selected iteration's design. Example: mpcm design get",
		"design put":                 "Replace the entire design for the selected iteration. Requires --overview FILE; repeat --section ID=FILE for sections. A single FILE may be - for stdin. Requires coordination and an active iteration. Example: mpcm design put --overview overview.txt --section api=api.txt",
		"task":                       "Manage tasks and their leases. Use --iteration or select a current iteration.",
		"task sync":                  "Import all configured task-type work items from the bound ONES iteration into the current iteration. Existing associations are retained; repeat safely. Requires coordination and an iteration binding. Example: mpcm task sync",
		"task list":                  "List task ID, status, version and title. With a selected iteration, lists its members only. Example: mpcm task list",
		"task get":                   "Print the task identified by ID, including its parent when present. Example: mpcm task get TASK-1",
		"task children":              "List direct children of ID in the selected iteration. Example: mpcm task children TASK-1",
		"task tree":                  "Show the task hierarchy for the selected iteration. Optionally pass ID to show its descendants. Example: mpcm task tree TASK-1",
		"task cascade":               "Retry automatic parent completion starting from an already completed task in the selected iteration. Requires --actor. Each parent is leased, all direct children are checked, and todo parents move through doing to done. Use --parent-ones-workflow ID to choose an ONES completion workflow when ambiguous. Existing leases prevent completion. If a write or lease outcome is uncertain, the returned recovery credential must be retained and the task and iteration locks reconciled before retry. Example: mpcm task cascade TASK-1 --actor USER",
		"task context":               "Print the task, design overview and referenced sections. Example: mpcm task context TASK-1",
		"task create":                "Create a task in the selected iteration; --parent ID creates a child of an existing task in the same iteration. ONES may enforce its own issue hierarchy rules. ONES requires a provider iteration binding (iteration bind) and automatically creates or reuses a carrier requirement for top-level tasks. Requires --title and coordination; --description supplies text, while --description-file reads a file or - for stdin. These options are mutually exclusive. If association fails, the created ID is reported for recovery. Example: mpcm task create --title 'Implement API' --description 'API details'",
		"task refs":                  "Replace all design section references for ID. Requires a selected iteration, --version, --credential and --fence from a lease. Repeat --ref; no --ref clears references. Example: mpcm task refs TASK-1 --version VERSION --credential SECRET --fence 1 --ref api",
		"task transition":            "Change status under an active lease. Supply --credential, --fence, --version, --actor, --from and --to; use unified status values todo, doing and done. When a task reaches done, complete eligible parent tasks after acquiring their leases and checking all direct children. A partial failure reports the completed task; use task cascade to retry after reconciliation. For ambiguous ONES transitions, --ones-workflow ID selects the task workflow and --parent-ones-workflow ID selects the parent completion workflow. ONES direct subtasks may also complete their parent requirement. Example: mpcm task transition TASK-1 --credential SECRET --fence 1 --version VERSION --actor USER --from todo --to doing",
		"task lease":                 "Acquire, inspect, renew, release or recover task leases. Claim returns a secret credential and fence; retain both for writes.",
		"task lease get":             "Print the lease record. Example: mpcm task lease get TASK-1",
		"task lease claim":           "Acquire a lease for a task in the selected active iteration. ONES requires its parent requirement to be in the configured approved or development step (defaults: 方案评审通过 or 研发中); after acquisition it moves approved to development. If this update fails, the credential is still printed for recovery. Supply --owner; --ttl defaults to 1m. Returns credential, fence and expiry. Example: mpcm task lease claim TASK-1 --owner USER --ttl 5m",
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
			if (key == "design put" && f.Name == "overview") || (key == "task create" && f.Name == "description-file") {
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
	named := kind == "task" && strings.HasPrefix(key, "ones ")
	lookup := key
	if named {
		lookup = strings.TrimPrefix(key, "ones ")
	}
	if kind == "task" && !named && key != "info" && key != "check" {
		return false
	}
	var help string
	switch lookup {
	case "check":
		help = "Run a read-only self-check of the connected task provider. Reports problems and checks that cannot be verified. For ONES, --requirement ID also checks executable transitions from that requirement's current status; other states remain unverified. Use --formt-json for JSON. Example: mpcm provider task check --requirement REQUIREMENT_ID"
	case "workflow":
		help = "Configure ONES requirement workflow semantics. Commands: show, set-status, set-route. Settings are local to this provider connection. Run each command with --help."
	case "workflow show":
		help = "Show required semantic steps, their default and configured project status names, and routes. Example: mpcm provider task ones workflow show --formt-json"
	case "workflow set-status":
		help = "Map a semantic requirement step to a project status name. Steps: planning, design, approved, development, development_done. Saves local provider configuration, not ONES. Requires --step and --name. Example: mpcm provider task ones workflow set-status --step design --name '设计中'"
	case "workflow set-route":
		help = "Configure an ordered route between exact ONES status names. Requires --from and --to; repeat --via for intermediate status names in execution order. Omitting --via selects a direct transition. Each step must have exactly one executable workflow; failures may leave an intermediate status. Example: mpcm provider task ones workflow set-route --from '待规划' --to '评审通过' --via '设计中'"
	case "info":
		help = "Show the selected provider configuration. No arguments."
	case "iteration":
		if kind == "task" {
			help = "List or search ONES project iterations.\n\nCommands:\n  list    List project iterations\n  search  Search project iterations by name\n\nRun either command with --help for options."
		}
	case "iteration list":
		if kind == "task" {
			help = "List iterations in the connected ONES project as a table.\n\nOptions:\n      --project ID  Override the connected project ID\n      --formt-json  Output JSON instead of a table\n  -h, --help        Show this help\n\nONES returns at most 50 results. Use iteration search --name to narrow the list.\n\nExample:\n  mpcm provider task ones iteration list"
		}
	case "iteration search":
		if kind == "task" {
			help = "Search iterations in the connected ONES project by name keyword.\n\nOptions:\n      --name NAME   Iteration name keyword (required)\n      --project ID  Override the connected project ID\n      --formt-json  Output JSON instead of a table\n  -h, --help        Show this help\n\nResults contain at most 50 iterations; use --formt-json for JSON.\n\nExample:\n  mpcm provider task ones iteration search --name Sprint"
		}
	case "requirement":
		if kind == "task" {
			help = "Commands: list --iteration ID (list requirements); approve --iteration ID (approve all iteration requirements); reconcile --iteration ID --requirement ID (recheck direct subtasks and complete the requirement)."
		}
	case "requirement list":
		if kind == "task" {
			help = "List all requirement IDs, titles and descriptions in an ONES iteration.\n\nOptions:\n      --iteration ID  ONES iteration ID (required)\n\nExample:\n  mpcm provider task ones requirement list --iteration SPRINT_ID"
		}
	case "requirement approve":
		if kind == "task" {
			help = "Set all requirements in an ONES iteration to the configured approved step (default 方案评审通过). The iteration must be bound to an active local iteration. Results are reported per requirement; failures may leave partial changes and require reconciliation.\n\nOptions:\n      --iteration ID  ONES iteration ID (required)\n      --formt-json    Output JSON\n\nExample:\n  mpcm provider task ones requirement approve --iteration SPRINT_ID"
		}
	case "requirement reconcile":
		if kind == "task" {
			help = "Recheck every direct ONES subtask of a requirement; if all are complete, move it to the configured development_done status. Requires an active local iteration bound to --iteration ID and --requirement ID. Failures may leave prior writes; inspect the requirement and recover any retained iteration lock before retrying.\n\nExample:\n  mpcm provider task ones requirement reconcile --iteration SPRINT_ID --requirement REQUIREMENT_ID"
		}
	case "task":
		if kind == "task" {
			help = "Commands: create (create an ONES subtask under a requirement)."
		}
	case "task create":
		if kind == "task" {
			help = "Create an ONES subtask under an existing requirement in the specified ONES iteration. The ONES iteration must be bound to an active local iteration; the requirement must belong to that project and iteration. This command writes to ONES under the iteration lock and moves the requirement to the configured design step (default 方案设计中); on failure the created task ID is reported for reconciliation. Run mpcm task sync to import tasks into the CLI.\n\nOptions:\n      --iteration ID          ONES iteration ID (required)\n      --requirement ID        Parent requirement ID (required)\n      --title TEXT            Task title (required)\n      --description TEXT     Task description\n      --description-file FILE Description file, or - for stdin; exclusive with --description\n\nExample:\n  mpcm provider task ones task create --iteration SPRINT_ID --requirement REQ_ID --title 'Implement API'"
		}
	case "status":
		if kind == "task" {
			help = "Commands: list (show ONES project status IDs); mappings (show configured ID mappings)."
		}
	case "status list":
		if kind == "task" {
			help = "List ONES project status IDs and names. Requires a connected ONES provider. Example: mpcm provider task ones status list"
		}
	case "status mappings":
		if kind == "task" {
			help = "Show configured ONES status ID to unified status mappings. Example: mpcm provider task ones status mappings"
		}
	case "project":
		if kind == "task" {
			help = "Commands: search --name NAME (search ONES projects)."
		}
	case "project search":
		if kind == "task" {
			help = "Search ONES projects by name. Requires --name NAME. Example: mpcm provider task ones project search --name MPCM"
		}
	case "issue-type":
		if kind == "task" {
			help = "Commands: list [--project ID] (list ONES issue types)."
		}
	case "issue-type list":
		if kind == "task" {
			help = "List ONES issue types. --project ID overrides the configured project; defaults to the connected project. Example: mpcm provider task ones issue-type list --project PROJECT_ID"
		}
	}
	if help == "" {
		return false
	}
	if strings.Contains(help, "--formt-json") {
		fmt.Fprintf(out, "Usage: mpcm provider %s %s\n\n%s\n", kind, key, help)
	} else {
		fmt.Fprintf(out, "Usage: mpcm provider %s %s\n\n%s\n\nOptions:\n      --formt-json  Output JSON instead of terminal text\n", kind, key, help)
	}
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
	var help string
	switch kind + "/" + name {
	case "task/ones":
		help = `Connect an ONES task provider.

Usage:
  mpcm provider task connect ones [options]

Options:
      --project ID          ONES project ID
      --project-name NAME   Exact ONES project name (alternative to --project)
      --issue-type ID       ONES subtask work item type ID (子任务)
      --issue-type-name NAME Exact type name: 子任务 (alternative to --issue-type)
      --token-file FILE     Token file, accessible only by its owner (required)
      --url URL             HTTPS MCP endpoint (default: https://mcp.ones.cn/mcp)
      --status-map ID=STATE Map a status ID to todo, doing, or done; repeatable
      --formt-json          Output JSON instead of terminal text
  -h, --help                Show this help

Selection:
  Provide exactly one project selector and one issue type selector. Names are
  matched exactly. Duplicate names list candidates; select an ID to continue.
  A project search with 50 results may be truncated and requires an ID.

Status mapping:
  ONES categories to_do, in_progress, and done map to todo, doing, and done
  when reading tasks. Explicit mappings take precedence. For transitions,
  map every available workflow target; exactly one must match the target state.
  Each connection replaces all previous mappings.

Configuration:
  Checks project metadata without modifying ONES. Saves settings to
  .mpcm/providers.yaml, or the file specified by MPCM_CONFIG.
  The token file path is saved as an absolute path; its contents are not saved.

Examples:
  mpcm provider task connect ones --project-name MPCM --issue-type-name 子任务 \
    --token-file /path/to/token
  mpcm provider task connect ones --project PROJECT_ID --issue-type TYPE_ID \
    --token-file /path/to/token
  mpcm provider task connect ones --project PROJECT_ID --issue-type TYPE_ID \
    --token-file /path/to/token --status-map STATUS_ID=doing
`
	case "task/yaml":
		help = `Connect a YAML task provider.

Usage:
  mpcm provider task connect yaml [options]

Options:
      --path FILE  Task file path; prompts if omitted
      --formt-json Output JSON; --path is required
  -h, --help       Show this help

Use this command to select a task file explicitly. With no task provider
configured, YAML uses tasks.yaml next to the provider configuration
(.mpcm/providers.yaml unless MPCM_CONFIG is set). This command saves the
selected absolute path. The task file is created when the first task is created.

Examples:
  mpcm provider task connect yaml --path /path/to/tasks.yaml
`
	case "coordination/git":
		help = `Connect a Git coordination provider.

Usage:
  mpcm provider coordination connect git [options]

Options:
      --path REPO  Git worktree or bare repository (default: current repository)
      --formt-json Output JSON instead of terminal text
  -h, --help       Show this help

Without --path, the current project repository is used. The absolute Git
common directory is saved to .mpcm/providers.yaml, or MPCM_CONFIG.
All collaborators must use the same repository; separate clones do not share
coordination state.

Examples:
  mpcm provider coordination connect git
  mpcm provider coordination connect git --path /path/to/coordination.git
`
	case "storage/file":
		help = `Connect a file storage provider.

Usage:
  mpcm provider storage connect file [options]

Options:
      --path DIR   Storage directory; prompts if omitted
      --formt-json Output JSON; --path is required
  -h, --help      Show this help

A missing directory can be created when data is stored. The absolute path is
saved to .mpcm/providers.yaml, or the file specified by MPCM_CONFIG.

Examples:
  mpcm provider storage connect file --path /path/to/storage
`
	default:
		return false
	}
	fmt.Fprint(out, help)
	return true
}
