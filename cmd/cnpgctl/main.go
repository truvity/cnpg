// Command cnpgctl operates on CloudNativePG clusters built from these
// charts:
//
//	cnpgctl verify --namespace <ns> --cluster <name>   read-only assertions
//	cnpgctl guard empty-bootstrap --namespace <ns> --cluster <name> --destination s3://<bucket>/<path> [--server-name <dir>]
//	cnpgctl guard stuck-reload --namespace <ns> --cluster <name> [--stuck-for 5m] [--dry-run]
//	cnpgctl drill --namespace <ns> --cluster <name>    a restore drill (creates and deletes a Cluster)
//	cnpgctl monthly-copy --source s3://<bucket>/<path> --server-name <dir> --destination s3://<bucket>/<path>
//	cnpgctl drill-metrics --namespace <ns> --source <ns>/<cluster>   exports drill results
//	cnpgctl grants --database <db> --connect <role> [--connect <role>]   a database's own CONNECT grants
//
// See docs/cnpgctl.md and docs/restore-drill.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/truvity/cnpg/v2/pkg/drill"
	"github.com/truvity/cnpg/v2/pkg/monthly"
	"github.com/truvity/cnpg/v2/pkg/verify"
)

// Version is stamped by the release.
var Version = "dev"

// errFailed marks a run whose assertions failed; the report already said why.
var errFailed = errors.New("assertions failed")

func main() {
	// SIGTERM too: a drill Job that is stopped still tears its Cluster down.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr, deps{})
	switch {
	case err == nil:
	case errors.Is(err, errFailed):
		os.Exit(1)
	case errors.Is(err, drill.ErrInProgress):
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(3)
	case errors.Is(err, flag.ErrHelp):
	default:
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
}

const usage = `cnpgctl %s

Usage:
  cnpgctl verify [flags]          read-only assertions against a live cluster
  cnpgctl guard empty-bootstrap [flags]
                                  refuse an initdb bootstrap onto a non-empty archive
  cnpgctl guard stuck-reload [flags]
                                  reload every instance of a Cluster stuck by cloudnative-pg#11627
  cnpgctl drill [flags]           a restore drill: recover the archive into a
                                  throwaway Cluster, check it, delete it (WRITES)
  cnpgctl monthly-copy [flags]    keep one base backup of the month, with its WAL, in a second
                                  archive (WRITES, never deletes)
  cnpgctl drill-metrics [flags]   serve the recorded drill results as metrics
  cnpgctl grants [flags]          revoke CONNECT and TEMPORARY on a database from PUBLIC
                                  and grant CONNECT to its own roles (WRITES)
  cnpgctl version

Run "cnpgctl <command> -h" (or "cnpgctl guard stuck-reload -h") for the flags.
`

// deps override the clients (tests); zero values mean the real ones.
type deps struct {
	verify verify.Source
	drill  drill.Deps
	// monthly is the object store of `monthly-copy`.
	monthly monthly.Store
}

// run dispatches the command.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, d deps) error {
	if len(args) == 0 {
		_, _ = fmt.Fprintf(stderr, usage, Version)
		return errors.New("a command is required")
	}
	switch args[0] {
	case "verify":
		return runVerify(ctx, args[1:], stdout, stderr, d.verify)
	case "guard":
		return runGuard(ctx, args[1:], stdout, stderr)
	case "drill":
		return runDrill(ctx, args[1:], stdout, stderr, d.drill)
	case "drill-metrics":
		return runDrillMetrics(ctx, args[1:], stderr, d.drill.Kube)
	case "monthly-copy":
		return runMonthlyCopy(ctx, args[1:], stdout, stderr, d.monthly)
	case "grants":
		return runGrants(ctx, args[1:], stdout, stderr)
	case "version", "--version":
		_, _ = fmt.Fprintln(stdout, Version)
		return nil
	case "-h", "--help", "help":
		_, _ = fmt.Fprintf(stdout, usage, Version)
		return nil
	}
	_, _ = fmt.Fprintf(stderr, usage, Version)
	return fmt.Errorf("unknown command %q", args[0])
}

func runVerify(ctx context.Context, args []string, stdout, stderr io.Writer, src verify.Source) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		kubeconfig = fs.String("kubeconfig", "", "kubeconfig path (default: $KUBECONFIG, then ~/.kube/config)")
		kctx       = fs.String("context", "", "kubeconfig context (default: the current one)")
		namespace  = fs.String("namespace", "", "namespace of the Cluster (required)")
		cluster    = fs.String("cluster", "", "name of the Cluster (required)")
		backupAge  = fs.Duration("max-backup-age", verify.DefaultMaxBackupAge, "how old the last successful backup may be")
		certValid  = fs.Duration("min-cert-validity", verify.DefaultMinCertValidity, "how long each certificate must remain valid")
		poolLabel  = fs.String("pool-label", "", "assert every instance Pod runs on a node labelled key=value (off by default)")
		applied    = fs.Bool("check-applied", false, "assert every Database and DatabaseRole of the cluster reports status.applied true")
		identity   = fs.Bool("check-identity", false, "assert the backup sidecar of every instance Pod has Pod Identity credentials (env)")
		output     = fs.String("output", "text", "text or json")
	)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *namespace == "" || *cluster == "" {
		return errors.New("--namespace and --cluster are required")
	}
	if *poolLabel != "" {
		if _, _, err := verify.ParsePoolLabel(*poolLabel); err != nil {
			return fmt.Errorf("--pool-label: %w", err)
		}
	}
	if *output != "text" && *output != "json" {
		return fmt.Errorf("--output must be text or json, got %q", *output)
	}
	if src == nil {
		ks, err := verify.NewKubeSource(*kubeconfig, *kctx)
		if err != nil {
			return err
		}
		src = ks
	}
	rep, err := verify.Run(ctx, src, verify.Options{
		Namespace: *namespace, Cluster: *cluster,
		MaxBackupAge: *backupAge, MinCertValidity: *certValid,
		PoolLabel: *poolLabel, CheckApplied: *applied, CheckIdentity: *identity,
		Now: time.Now(),
	})
	if err != nil {
		return err
	}
	if *output == "json" {
		if err := verify.WriteJSON(stdout, rep); err != nil {
			return err
		}
	} else {
		verify.WriteText(stdout, rep)
	}
	if rep.Failed() {
		return errFailed
	}
	return nil
}
