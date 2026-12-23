package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/grgoruzicanin/pi-sandbox/internal/engine"
	"github.com/grgoruzicanin/pi-sandbox/internal/sandbox"
)

const helpHint = "Run pi-sandbox --help for usage."

const (
	actionRun     = "run"
	actionHelp    = "help"
	actionVersion = "version"
	actionName    = "name"
	actionSync    = "sync"
	actionShell   = "shell"
	actionStop    = "stop"
	actionRemove  = "remove"
	actionExec    = "exec"
	actionVolumes = "volumes"
	actionVolume  = "volume"
	actionSecret  = "secret"
)

const syncHelp = `Sync replaces the sandbox's Pi installation, configuration, packages and saved
credentials with the selected host setup. Pi may be upgraded or downgraded.
Sessions are preserved. Exit Pi before syncing.
Set PI_SANDBOX_SYNC_GH=1 to provision GitHub access on creation or sync.`

var commands = []struct{ name, syntax, description string }{
	{actionRun, "[run] [--sync] [DIRECTORY] [-- ARG...]", `Launch Pi. First use installs the latest stable Pi in the sandbox.
No host Pi required unless you use --sync to import the host setup first.
Everything after -- goes directly to Pi. Example: pi-sandbox -- --continue
` + syncHelp},
	{actionName, "name [DIRECTORY]", "Print the sandbox name without creating it."},
	{actionSync, "sync [DIRECTORY]", `Replace the sandbox setup from host Pi without launching it.
` + syncHelp},
	{actionShell, "shell [DIRECTORY]", "Open Bash in the sandbox, installing Pi on first use."},
	{actionStop, "stop [DIRECTORY]", "Stop the sandbox without removing it."},
	{actionRemove, "remove [--volumes] [-f | --force] [DIRECTORY]", `Remove the sandbox but keep its volumes by default.
Volumes retain credentials, configuration, packages and Pi sessions.
--volumes permanently deletes all of them.
-f, --force skips all removal prompts and can remove a sandbox in use.`},
	{actionExec, "exec [DIRECTORY] -- COMMAND [ARG...]", "Execute in the guest without installing or checking Pi."},
	{actionVolumes, "volumes", "List named volumes, including retained volumes."},
	{actionVolume, "volume rm [-f | --force] NAME", "Permanently delete a named volume."},
	{actionSecret, "secret set|remove github [DIRECTORY]", "Provision or remove a sandbox credential. Adding a credential may restart the sandbox."},
	{actionVersion, "version | --version", "Print the launcher version."},
	{actionHelp, "help [COMMAND] | --help | -h", "Show general or command-specific help."},
}

func showHelp(topic string) error {
	if topic == "" {
		fmt.Println("Usage:")
	}
	for _, cmd := range commands {
		if topic == "" {
			summary, _, _ := strings.Cut(cmd.description, "\n")
			fmt.Printf("  pi-sandbox %s\n      %s\n", cmd.syntax, summary)
		} else if topic == cmd.name {
			fmt.Printf("Usage: pi-sandbox %s\n%s\n", cmd.syntax, cmd.description)
			return nil
		}
	}
	if topic != "" {
		return fmt.Errorf("Unknown help topic: %s\n%s", topic, helpHint)
	}
	fmt.Println(`
DIRECTORY defaults to the current directory. Use ./stop for a directory named stop.
Everything after -- goes directly to Pi. Example: pi-sandbox -- --continue
` + syncHelp + `
remove retains sensitive data. remove --volumes permanently deletes all Pi state and sessions.
Use pi-sandbox help COMMAND for details.
Environment: PI_SANDBOX_SLOT, PI_SANDBOX_IMAGE, PI_SANDBOX_ENVIRONMENT,
PI_SANDBOX_WORKDIR, PI_SANDBOX_IDLE_TIMEOUT, PI_SANDBOX_SYNC_GIT, PI_SANDBOX_SYNC_GH`)
	return nil
}

type options struct {
	action, directory   string
	helpTopic           string
	syncBeforeLaunch    bool
	volumes, force      bool
	piArgs              []string
	operation, resource string
}

func parse(args []string) (options, error) {
	o := options{action: actionRun, directory: "."}
	if len(args) > 0 {
		switch args[0] {
		case "--" + actionHelp, "-h", "--" + actionVersion:
			if len(args) != 1 {
				return o, fmt.Errorf("Usage: pi-sandbox %s", args[0])
			}
			o.action = actionHelp
			if args[0] == "--"+actionVersion {
				o.action = actionVersion
			}
			return o, nil
		case actionRun, actionName, actionSync, actionShell, actionStop, actionRemove, actionHelp, actionVersion, actionExec, actionSecret, actionVolume, actionVolumes:
			o.action, args = args[0], args[1:]
		}
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") && o.action != actionVersion {
		o.helpTopic, o.action = o.action, actionHelp
		return o, nil
	}
	switch o.action {
	case actionVolumes:
		if len(args) != 0 {
			return o, fmt.Errorf("usage: pi-sandbox volumes")
		}
	case actionVolume:
		if len(args) == 3 && (args[1] == "-f" || args[1] == "--force") {
			o.force = true
			args = []string{args[0], args[2]}
		}
		if len(args) != 2 || args[0] != "rm" || args[1] == "" || strings.HasPrefix(args[1], "-") {
			return o, fmt.Errorf("usage: pi-sandbox volume rm [-f] NAME")
		}
		o.resource = args[1]
		return o, nil
	case actionSecret:
		if len(args) < 2 || (args[0] != "set" && args[0] != "remove") {
			return o, fmt.Errorf("usage: pi-sandbox secret set|remove PROVIDER [DIRECTORY]")
		}
		o.operation, o.resource, args = args[0], args[1], args[2:]
	}
flags:
	for len(args) > 0 {
		switch {
		case o.action == actionRun && args[0] == "--sync" && !o.syncBeforeLaunch:
			o.syncBeforeLaunch = true
		case o.action == actionRemove && args[0] == "--volumes" && !o.volumes:
			o.volumes = true
		case o.action == actionRemove && (args[0] == "-f" || args[0] == "--force") && !o.force:
			o.force = true
		default:
			break flags
		}
		args = args[1:]
	}
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") && o.action != actionVersion {
		if o.action == actionHelp {
			if len(args) > 1 {
				return o, fmt.Errorf("Unexpected argument: %s\n%s", args[1], helpHint)
			}
			o.helpTopic = args[0]
		} else {
			o.directory = args[0]
		}
		args = args[1:]
	}
	if len(args) == 0 {
		if o.action == actionExec {
			return o, fmt.Errorf("expected -- COMMAND")
		}
		return o, nil
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		o.helpTopic, o.action = o.action, actionHelp
		return o, nil
	}
	if args[0] == "--" {
		if o.action != actionRun && o.action != actionExec {
			return o, fmt.Errorf("%s does not accept Pi arguments.\n%s", o.action, helpHint)
		}
		if len(args) == 1 || (o.action == actionExec && args[1] == "") {
			return o, fmt.Errorf("expected an argument after --")
		}
		o.piArgs = args[1:]
		return o, nil
	}
	if strings.HasPrefix(args[0], "-") {
		return o, fmt.Errorf("Unknown option: %s\n%s", args[0], helpHint)
	}
	hint := helpHint
	if o.action == actionRun {
		hint = "Put -- before Pi arguments, e.g. pi-sandbox -- --continue.\n" + hint
	}
	return o, fmt.Errorf("Unexpected argument: %s\n%s", args[0], hint)
}

func Run(args []string) error {
	o, err := parse(args)
	if err != nil {
		return err
	}
	switch o.action {
	case actionVolumes:
		return engine.ListVolumes(os.Stdout)
	case actionVolume:
		return sandbox.RemoveVolume(o.resource, o.force)
	case actionHelp:
		return showHelp(o.helpTopic)
	case actionVersion:
		version := "dev"
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
			version = info.Main.Version
		}
		fmt.Println("pi-sandbox", version)
		return nil
	}
	s, err := sandbox.New(o.directory)
	if err != nil {
		if o.action == actionRun && !o.syncBeforeLaunch && filepath.Base(o.directory) == o.directory &&
			errors.Is(err, sandbox.ErrProjectNotFound) {
			return fmt.Errorf("Unknown command or missing directory: %s\n%s", o.directory, helpHint)
		}
		return err
	}
	defer s.Close()
	switch o.action {
	case actionExec:
		return s.Exec(o.piArgs)
	case actionSecret:
		return s.Secret(o.resource, o.operation == "remove")
	case actionName:
		fmt.Println(s.Name())
		return nil
	case actionStop:
		return s.Stop()
	case actionRemove:
		return s.Remove(o.volumes, o.force)
	case actionSync:
		return s.Sync()
	case actionShell:
		return s.Shell()
	default:
		return s.Launch(o.syncBeforeLaunch, o.piArgs)
	}
}
