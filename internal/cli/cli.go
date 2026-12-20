package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/grgoruzicanin/pi-sandbox/internal/sandbox"
)

const helpHint = "Run pi-sandbox --help for usage."

const usage = `Usage: pi-sandbox [--sync] [DIRECTORY] [--pi-args ARG...]
       pi-sandbox name [DIRECTORY]
       pi-sandbox sync [DIRECTORY]
       pi-sandbox shell [DIRECTORY]
       pi-sandbox stop [DIRECTORY]
       pi-sandbox rm [--volumes] [DIRECTORY]
       pi-sandbox sbx [ARG...]
       pi-sandbox --version
       pi-sandbox --help | -h
DIRECTORY defaults to the current directory.
--pi-args passes all remaining arguments to Pi. Example: pi-sandbox --pi-args --continue
Use ./stop to launch Pi in a directory named stop.
Default: create/reuse the directory sandbox and launch Pi.
name prints the sandbox name without creating it.
sync reinstalls host Pi and package versions and refreshes configuration without launching Pi.
--sync performs the same sync before launching Pi.
shell opens Bash in the sandbox.
stop stops the sandbox without removing it.
rm keeps volumes. Use rm --volumes to delete them, including sessions.
sbx runs sbx directly, passing all remaining arguments unchanged.
Exit Pi in the target sandbox before syncing.
Set PI_SANDBOX_SYNC_GH=1 to include the host github.com login on sync.
Environment: PI_SANDBOX_SLOT, PI_SANDBOX_IMAGE, PI_SANDBOX_KIT`

const (
	actionRun     = "run"
	actionHelp    = "help"
	actionVersion = "version"
	actionName    = "name"
	actionSync    = "sync"
	actionShell   = "shell"
	actionStop    = "stop"
	actionRemove  = "rm"
	actionSBX     = "sbx"
)

type options struct {
	action, directory string
	syncBeforeLaunch  bool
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
		case "--sync":
			o.syncBeforeLaunch, args = true, args[1:]
		case actionName, actionSync, actionShell, actionStop, actionRemove:
			o.action, args = args[0], args[1:]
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
	if args[0] == "--pi-args" {
		if o.action != actionRun {
			return o, fmt.Errorf("%s does not accept Pi arguments.\n%s", o.action, helpHint)
		}
		if len(args) == 1 {
			return o, fmt.Errorf("--pi-args requires at least one argument")
		}
		o.piArgs = args[1:]
		return o, nil
	}
	if strings.HasPrefix(args[0], "-") {
		return o, fmt.Errorf("Unknown option: %s\n%s", args[0], helpHint)
	}
	hint := helpHint
	if o.action == actionRun {
		hint = "Put --pi-args before Pi arguments, e.g. pi-sandbox --pi-args --continue.\n" + hint
	}
	return o, fmt.Errorf("Unexpected argument: %s\n%s", args[0], hint)
}

func Run(args []string) error {
	if len(args) > 0 && args[0] == actionSBX {
		return sandbox.RunSBX(args[1:]...)
	}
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
		if o.action == actionRun && !o.syncBeforeLaunch && filepath.Base(o.directory) == o.directory &&
			errors.Is(err, sandbox.ErrProjectNotFound) {
			return fmt.Errorf("Unknown command or missing directory: %s\n%s", o.directory, helpHint)
		}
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
	case actionSync:
		return s.Sync()
	case actionShell:
		return s.Shell()
	default:
		return s.Launch(o.syncBeforeLaunch, o.piArgs)
	}
}
