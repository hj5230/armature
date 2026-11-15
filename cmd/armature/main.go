package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/hj5230/armature/internal/auth"
	"github.com/hj5230/armature/internal/config"
	"github.com/hj5230/armature/internal/deploy"
	"github.com/hj5230/armature/internal/descriptor"
	"github.com/hj5230/armature/internal/gateway"
	"github.com/hj5230/armature/internal/mcp"
	"github.com/hj5230/armature/internal/ops"
	"github.com/hj5230/armature/internal/scaffold"
	"github.com/hj5230/armature/internal/store"
	"github.com/hj5230/armature/internal/supervisor"
	"github.com/hj5230/armature/internal/telemetry"
)

var (
	version     = "0.3.0"
	buildCommit = "dev"
	buildTime   = ""
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]

	var err error
	switch cmd {
	case "init":
		err = cmdInit(args)
	case "add":
		err = cmdAdd(args)
	case "dev":
		err = cmdServe(args, "local")
	case "serve":
		err = cmdServe(args, "cloud")
	case "gen":
		err = cmdGen(args)
	case "ship":
		err = cmdShip(args)
	case "rollback":
		err = cmdRollback(args)
	case "status":
		err = cmdStatus(args)
	case "version", "-v", "--version":
		fmt.Printf("armature %s (commit=%s built=%s)\n", version, buildCommit, buildTime)
	case "-h", "--help", "help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		printUsage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "armature %s: %v\n", cmd, err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Print(`armature — polyglot Protobuf micro-mesh, zero-code BFF gateway & bare-metal ops CLI.

Usage:
  armature init [project-name]                            Scaffold a new armature.yaml workspace
  armature add service <name> --lang go|ts|python|rust    Add a zero-lock-in microservice + proto contract
  armature dev  [-config armature.yaml]                   Start local supervisor, gateway, /_ops & /mcp
  armature serve [-config armature.yaml] [-db path]       Run production gateway + scale-to-zero + /_ops
  armature gen  [-config armature.yaml] [-out build/infra] Render Caddyfile, cloudflared, systemd & launchd
  armature ship [-config armature.yaml] [--dry-run]       Atomic single-SSH release with 4-gate verify
  armature rollback <service> [--release <id>]            Instant symlink rollback on target host
  armature status [-url http://127.0.0.1:8080/_ops]       Fetch plain-text /_ops/ai/status brief
  armature version                                        Print build metadata
`)
}

func cmdInit(args []string) error {
	project := "my-mesh"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		project = args[0]
	}
	if err := scaffold.InitProject(".", project); err != nil {
		return err
	}
	fmt.Printf("Initialized Armature project %q (armature.yaml + contracts/)\n", project)
	return nil
}

func cmdAdd(args []string) error {
	if len(args) < 2 || args[0] != "service" {
		return fmt.Errorf("usage: armature add service <name> [--lang go|ts|python|rust] [--on-demand]")
	}
	name := args[1]
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	lang := fs.String("lang", "go", "service language: go, ts, python, rust")
	onDemand := fs.Bool("on-demand", false, "enable scale-to-zero on-demand lifecycle")
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}
	if err := scaffold.AddService(".", name, *lang, *onDemand); err != nil {
		return err
	}
	fmt.Printf("Added %s service %q (on-demand=%v) and registered in armature.yaml\n", *lang, name, *onDemand)
	return nil
}

func cmdServe(args []string, mode string) error {
	fs := flag.NewFlagSet(mode, flag.ContinueOnError)
	cfgPath := fs.String("config", "armature.yaml", "path to armature.yaml")
	dbFlag := fs.String("db", "", "override SQLite db path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	dbPath := *dbFlag
	if dbPath == "" {
		dbPath = cfg.Ops.DBPath
	}
	if dbPath != "" && !filepath.IsAbs(dbPath) && dbPath != ":memory:" {
		dbPath = filepath.Join(cfg.RootDir, dbPath)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	var cat *descriptor.Catalog
	if cfg.MCP.DescriptorSet != "" {
		descPath := cfg.MCP.DescriptorSet
		if !filepath.IsAbs(descPath) {
			descPath = filepath.Join(cfg.RootDir, descPath)
		}
		if loaded, err := descriptor.LoadFile(descPath); err == nil {
			cat = loaded
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sup := supervisor.New(cfg)
	defer sup.Shutdown(context.Background())
	if mode == "local" {
		if err := sup.StartAlways(ctx); err != nil {
			return err
		}
	}
	sup.StartReaper(ctx, 15*time.Second)

	tel := telemetry.NewCollector(st)
	tel.StartBackground(ctx, time.Minute)

	gw := gateway.New(cfg, sup, tel)
	mcpSrv := mcp.New(cfg, cat, sup)
	opsSrv := ops.New(ops.Options{
		Config:    cfg,
		Store:     st,
		Sup:       sup,
		Telemetry: tel,
		Catalog:   cat,
		MCP:       mcpSrv,
		Mode:      mode,
		BuildSHA:  buildCommit,
	})
	verifier := auth.FromConfig(cfg.Auth)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/meta", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"project":         cfg.Project,
			"version":         version,
			"commit":          buildCommit,
			"mode":            mode,
			"auth_provider":   verifier.Provider(),
			"access_enforced": verifier.Enabled(),
		})
	})
	mux.Handle("/api/rpc/", gw)
	mux.Handle("/rpc/", gw)
	if cfg.MCP.Enabled {
		mux.Handle("/mcp", mcpSrv)
	}
	if cfg.Ops.Enabled {
		prefix := "/" + strings.Trim(cfg.Ops.Path, "/")
		mux.HandleFunc(prefix, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, prefix+"/", http.StatusPermanentRedirect)
		})
		mux.Handle(prefix+"/", http.StripPrefix(prefix, opsSrv))
	}
	for _, stSvc := range cfg.StaticServices() {
		dir := filepath.Join(cfg.RootDir, stSvc.Dir, stSvc.DistDir)
		mp := stSvc.MountPath
		mux.HandleFunc(mp, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, mp+"/", http.StatusPermanentRedirect)
		})
		mux.Handle(mp+"/", http.StripPrefix(mp, http.FileServer(http.Dir(dir))))
	}

	httpSrv := &http.Server{
		Addr:    cfg.Gateway.Listen,
		Handler: auth.Middleware(verifier, mux),
	}
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
	}()

	log.Printf("armature %s listening on http://%s (ops=%s mcp=%v auth=%s)",
		mode, cfg.Gateway.Listen, cfg.Ops.Path, cfg.MCP.Enabled, verifier.Provider())
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func cmdGen(args []string) error {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	cfgPath := fs.String("config", "armature.yaml", "path to armature.yaml")
	outDir := fs.String("out", "build/infra", "output directory for rendered configs")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*outDir, "Caddyfile"), []byte(deploy.RenderCaddyfile(cfg)), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*outDir, "cloudflared.yml"), []byte(deploy.RenderCloudflared(cfg)), 0o644); err != nil {
		return err
	}
	for name, body := range deploy.RenderSystemdUnits(cfg) {
		if err := os.WriteFile(filepath.Join(*outDir, name), []byte(body), 0o644); err != nil {
			return err
		}
	}
	for name, body := range deploy.RenderLaunchdPlists(cfg) {
		if err := os.WriteFile(filepath.Join(*outDir, name), []byte(body), 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("Rendered Caddyfile, cloudflared.yml, systemd units, and launchd plists -> %s\n", *outDir)
	return nil
}

func cmdShip(args []string) error {
	fs := flag.NewFlagSet("ship", flag.ContinueOnError)
	cfgPath := fs.String("config", "armature.yaml", "path to armature.yaml")
	dryRun := fs.Bool("dry-run", false, "print deploy plan without touching remote host")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	relID := time.Now().UTC().Format("20060102-150405")
	if *dryRun {
		fmt.Printf("[dry-run] would ship release %s to %s (%d service(s))\n", relID, cfg.Deploy.Host, len(cfg.Services))
		return nil
	}
	dep := deploy.NewDeployer(cfg, false)
	tmpInfra, err := os.MkdirTemp("", "armature-infra-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpInfra)
	_ = os.WriteFile(filepath.Join(tmpInfra, "Caddyfile"), []byte(deploy.RenderCaddyfile(cfg)), 0o644)
	_ = os.WriteFile(filepath.Join(tmpInfra, "cloudflared.yml"), []byte(deploy.RenderCloudflared(cfg)), 0o644)
	for name, body := range deploy.RenderSystemdUnits(cfg) {
		_ = os.WriteFile(filepath.Join(tmpInfra, name), []byte(body), 0o644)
	}
	out, err := dep.DeployBatch(context.Background(), relID, nil, tmpInfra)
	fmt.Println(out)
	return err
}

func cmdRollback(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: armature rollback <service> [--release <id>]")
	}
	svc := args[0]
	fs := flag.NewFlagSet("rollback", flag.ContinueOnError)
	cfgPath := fs.String("config", "armature.yaml", "path to armature.yaml")
	relID := fs.String("release", "", "specific release id (defaults to previous)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	dep := deploy.NewDeployer(cfg, false)
	unit := fmt.Sprintf("%s-%s", cfg.Project, svc)
	out, err := dep.Rollback(context.Background(), svc, unit, *relID)
	fmt.Println(out)
	return err
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	baseURL := fs.String("url", "http://127.0.0.1:8080/_ops", "base URL of ops control plane")
	if err := fs.Parse(args); err != nil {
		return err
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Get(strings.TrimRight(*baseURL, "/") + "/ai/status")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, err = io.Copy(os.Stdout, resp.Body)
	return err
}
