package cli

import (
	"fmt"
	"runtime/debug"
	"strings"

	"github.com/grgoruzicanin/pi-sandbox/internal/sandbox"
)

const usage = `Usage: pi-sandbox [--sync] [DIRECTORY] [-- PI_ARGUMENTS...]
       pi-sandbox {--name|--sync-only|--shell|--stop} [DIRECTORY]
       pi-sandbox --rm [--volumes] [DIRECTORY]
       pi-sandbox --version
       pi-sandbox --help | -h
DIRECTORY defaults to the current directory. Example: pi-sandbox -- --continue
Default: create/reuse the directory sandbox and launch Pi.
--sync reinstalls host Pi and package versions, refreshes configuration, then launches Pi.
--sync-only does the same without launching Pi.
--rm keeps volumes. Use --rm --volumes to delete them, including sessions.
Exit Pi in the target sandbox before syncing.
Set PI_SANDBOX_SYNC_GH=1 to include the host github.com login on sync.
Environment: PI_SANDBOX_SLOT, PI_SANDBOX_IMAGE, PI_SANDBOX_KIT`

const (
	actionRun      = "run"
	actionHelp     = "help"
	actionVersion  = "version"
	actionName     = "name"
	actionSync     = "sync"
	actionSyncOnly = "sync-only"
	actionShell    = "shell"
	actionStop     = "stop"
	actionRemove   = "rm"
)

type options struct {
	action, directory string
	volumes           bool
	piArgs            []string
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
		case "--" + actionName, "--" + actionSync, "--" + actionSyncOnly,
			"--" + actionShell, "--" + actionStop, "--" + actionRemove:
			o.action, args = args[0][2:], args[1:]
		}
	}
	if o.action == actionRemove && len(args) > 0 && args[0] == "--volumes" {
		o.volumes, args = true, args[1:]
	}
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		o.directory, args = args[0], args[1:]
	}
	if len(args) == 0 {
		return o, nil
	}
	hint := "Run pi-sandbox --help for usage."
	if o.action == actionRun || o.action == actionSync {
		if args[0] == "--" {
			o.piArgs = args[1:]
			return o, nil
		}
		hint = "Put -- before Pi arguments, e.g. pi-sandbox -- --continue."
	} else if args[0] == "--" {
		return o, fmt.Errorf("--%s does not accept Pi arguments.\n%s", o.action, hint)
	}
	if strings.HasPrefix(args[0], "-") {
		return o, fmt.Errorf("Unknown option: %s\n%s", args[0], hint)
	}
	return o, fmt.Errorf("Unexpected argument: %s\n%s", args[0], hint)
}

func Run(args []string) error {
	o, err := parse(args)
	if err != nil {
		return err
	}
	switch o.action {
	case actionHelp:
		fmt.Println(usage)
		return nil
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
		return err
	}
	switch o.action {
	case actionName:
		fmt.Println(s.Name())
		return nil
	case actionStop:
		return s.Stop()
	case actionRemove:
		return s.Remove(o.volumes)
	case actionSyncOnly:
		return s.Sync()
	case actionShell:
		return s.Shell()
	default:
		return s.Launch(o.action == actionSync, o.piArgs)
	}
}
