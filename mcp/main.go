// Command workspace-mcp lets a local agent work in the workspace over MCP, as the user agent.
// docs/mcp.md describes what the agent can reach and how that is enforced.
//
// Everything here runs as agent, except folders. The subcommands are used by scripts/decide-mcp.sh, config/s6/mcp/run,
// and the server itself:
//
//	folders VARIABLE CONFIG_FILE            as root: choose which of the owner's extra folders to open
//	jail server|job CONFIG_FILE COMMAND...  lock this process into the allowed paths, then become COMMAND
//	check CONFIG_FILE                       prove, from inside the jail, that it holds
//	serve CONFIG_FILE                       answer MCP on the socket in file descriptor 0
//	supervise CONFIG_FILE COMMAND           run one job and wait for everything it started
//	write PATH                              change one file as the tool write was asked to on standard input
package main

import (
	"fmt"
	"os"
)

const (
	agentFolder = "/workspace/agent"
	agentHome   = agentFolder + "/.home"
	tmpDir      = "/run/workspace-mcp/tmp"
	jobDir      = "/run/workspace-mcp/jobs"
)

func main() {
	args := os.Args[1:]
	var err error
	switch {
	case len(args) >= 4 && args[0] == "jail":
		err = jail(args[1] == "server", args[2], args[3:])
	case len(args) == 3 && args[0] == "folders":
		err = acceptFolders(args[1], args[2])
	case len(args) == 2 && args[0] == "check":
		err = check(args[1])
	case len(args) == 2 && args[0] == "serve":
		err = serve(args[1])
	case len(args) == 3 && args[0] == "supervise":
		err = supervise(args[1], args[2])
	case len(args) == 2 && args[0] == "write":
		err = writeInJail(args[1])
	default:
		err = fmt.Errorf("unknown arguments")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
