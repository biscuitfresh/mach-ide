// Command mach-cli is Mach's L7 headless CLI, local Unix-socket Engine Daemon,
// and Model Context Protocol (MCP) server.
//
// Layer: L7.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"mach.dev/engine/automation"
	"mach.dev/engine/protocol"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "mach-cli: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printRootUsage()
		return nil
	}

	switch args[0] {
	case "commands":
		return runCommands(args[1:])
	case "inspect":
		return runInspect(args[1:])
	case "run":
		return runCommandExec(args[1:])
	case "serve":
		return runServe(args[1:])
	case "mcp":
		return runMCP(args[1:])
	default:
		return fmt.Errorf("unknown subcommand %q (run 'mach-cli --help')", args[0])
	}
}

func printRootUsage() {
	fmt.Println(`Usage: mach-cli <subcommand> [options]

Subcommands:
  commands   List all registered Mach Engine commands and parameter schemas
  inspect    Discover Go & Flutter modules, SDKs, stubs, and run configs in a workspace
  run        Execute a single registered command headlessly
  serve      Start the local Unix-socket JSON-RPC 2.0 Engine Daemon (machd)
  mcp        Start the stdio MCP server (requires --automation-read-root & --automation-write-root)`)
}

func runCommands(args []string) error {
	fs := flag.NewFlagSet("commands", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "Emit command specifications as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}
	s := session.New(vfs.NewMemFS())
	specs := s.Registry().List()
	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(specs)
	}
	for _, sp := range specs {
		fmt.Printf("%-28s  %s\n", sp.ID, sp.Summary)
	}
	return nil
}

func runInspect(args []string) error {
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	workspace := fs.String("workspace", ".", "Workspace root directory to inspect")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}
	absRoot, err := filepath.Abs(*workspace)
	if err != nil {
		return err
	}
	s := session.New(vfs.NewOSFS(filepath.Join(absRoot, ".mach", "history")))
	payload, _ := json.Marshal(map[string]string{"rootDir": absRoot})
	res, err := s.Dispatch("workspace.inspect", payload)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(res)
}

func runCommandExec(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	workspace := fs.String("workspace", "", "Optional workspace directory to open before running")
	cmdID := fs.String("cmd", "", "Registered command ID to execute (required)")
	params := fs.String("params", "{}", "JSON object parameters for the command")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}
	if *cmdID == "" {
		return errors.New("--cmd is required")
	}

	histDir := ""
	if *workspace != "" {
		absWS, err := filepath.Abs(*workspace)
		if err != nil {
			return err
		}
		histDir = filepath.Join(absWS, ".mach", "history")
	}
	s := session.New(vfs.NewOSFS(histDir))
	// Close flushes debounced crash-recovery writes before the process exits.
	defer s.Close()
	if *workspace != "" {
		openRaw, _ := json.Marshal(map[string]string{"rootDir": *workspace})
		if _, err := s.Dispatch("workspace.open", openRaw); err != nil {
			return err
		}
	}
	out, err := s.Dispatch(*cmdID, json.RawMessage(*params))
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	sock := fs.String("socket", protocol.DefaultDaemonSocketPath(), "Unix domain socket path")
	token := fs.String("token", "", "Optional bearer token required on every RPC call")
	readRoot := fs.String("automation-read-root", "", "Optional authorized read root")
	writeRoot := fs.String("automation-write-root", "", "Optional authorized write root")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}

	var auth *automation.AuthorizedWorkspace
	if *readRoot != "" || *writeRoot != "" {
		var err error
		auth, err = automation.NewAuthorizedWorkspace(*readRoot, *writeRoot)
		if err != nil {
			return err
		}
	}

	sess := session.New(vfs.NewOSFS(""))
	defer sess.Close()
	srv := &automation.DaemonServer{
		Session: sess,
		Token:   *token,
		AuthWS:  auth,
	}
	ln, err := srv.ServeUnix(*sock)
	if err != nil {
		return err
	}
	defer ln.Close()
	fmt.Fprintf(os.Stderr, "machd listening on unix://%s\n", *sock)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	return nil
}

func runMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	readRoot := fs.String("automation-read-root", "", "Authorized directory agents may read (required)")
	writeRoot := fs.String("automation-write-root", "", "Authorized directory agents may write (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}
	// AGENTS.md Rule #18: MUST refuse to start without both roots.
	auth, err := automation.NewAuthorizedWorkspace(*readRoot, *writeRoot)
	if err != nil {
		return err
	}
	histDir := filepath.Join(*writeRoot, ".mach", "history")
	s := session.New(vfs.NewOSFS(histDir))
	defer s.Close()
	return automation.ServeMCPStdio(s, auth, os.Stdin, os.Stdout)
}
