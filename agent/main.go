//go:build linux

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"
)

const defaultStateDir = "/var/lib/infravey-agent"

const usage = `Usage:
  infravey-agent enroll --server https://host [--ca FILE] [--state-dir DIR] --token-file FILE
  infravey-agent run --address host:9443 [--ca FILE] [--state-dir DIR]

--ca replaces system server trust roots for the selected command.
Enrollment also accepts --token, but its value can be visible in process listings.
The state directory defaults to /var/lib/infravey-agent.

Defaults can be set in the environment (flags take precedence):
  INFRAVEY_AGENT_SERVER, INFRAVEY_AGENT_ADDRESS, INFRAVEY_AGENT_CA, INFRAVEY_AGENT_STATE_DIR
Tokens are never read from the environment.

run renews its certificate automatically when less than a third of its
lifetime remains and reconnects with the renewed certificate.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := log.New(os.Stderr, "infravey-agent: ", log.LstdFlags)
	if err := cli(ctx, os.Args[1:], os.Stdout, logger); err != nil {
		logger.Print(err)
		os.Exit(1)
	}
}

func cli(ctx context.Context, args []string, out io.Writer, logger *log.Logger) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(out, usage)
		return nil
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard) // Flag errors can contain credentials from malformed options.
	stateDir := flags.String("state-dir", envOr("INFRAVEY_AGENT_STATE_DIR", defaultStateDir), "")
	ca := flags.String("ca", os.Getenv("INFRAVEY_AGENT_CA"), "")
	var server, token, tokenFile, address *string
	switch args[0] {
	case "enroll":
		server = flags.String("server", os.Getenv("INFRAVEY_AGENT_SERVER"), "")
		token = flags.String("token", "", "")
		tokenFile = flags.String("token-file", "", "")
	case "run":
		address = flags.String("address", os.Getenv("INFRAVEY_AGENT_ADDRESS"), "")
	default:
		return errors.New("unknown command; see --help")
	}
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(out, usage)
		return nil
	} else if err != nil || flags.NArg() != 0 {
		return errors.New("invalid command options; see --help")
	}
	if *stateDir == "" {
		return errors.New("--state-dir must not be empty")
	}
	if server != nil {
		if (*token == "") == (*tokenFile == "") {
			return errors.New("provide exactly one of --token-file or --token")
		}
		if *tokenFile != "" {
			value, err := readToken(*tokenFile)
			if err != nil {
				return err
			}
			*token = value
		}
		if err := enroll(ctx, *server, *token, *ca, *stateDir); err != nil {
			return err
		}
		fmt.Fprintln(out, "Enrollment successful.")
		return nil
	}
	return run(ctx, *address, *ca, *stateDir, logger.Printf)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
