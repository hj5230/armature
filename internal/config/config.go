package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	DefaultListenAddr     = "127.0.0.1:8080"
	DefaultOpsPath        = "/_ops"
	DefaultBasePort       = 18100
	DefaultIdleTimeout    = 10 * time.Minute
	DefaultStartupTimeout = 5 * time.Second
	DefaultReqTimeout     = 30 * time.Second
	DefaultMaxBodyMB      = 16
	DefaultKeepReleases   = 5
)

var serviceNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// Config is the single declarative source of truth parsed from armature.yaml.
type Config struct {
	Version  int                 `yaml:"version" json:"version"`
	Project  string              `yaml:"project" json:"project"`
	Gateway  GatewayConfig       `yaml:"gateway" json:"gateway"`
	Auth     AuthConfig          `yaml:"auth" json:"auth"`
	Ops      OpsConfig           `yaml:"ops" json:"ops"`
	MCP      MCPConfig           `yaml:"mcp" json:"mcp"`
	Shell    ShellConfig         `yaml:"shell" json:"shell"`
	Deploy   DeployConfig        `yaml:"deploy" json:"deploy"`
	Services map[string]*Service `yaml:"services" json:"services"`

	RootDir string `yaml:"-" json:"root_dir"`
}

type GatewayConfig struct {
	Listen      string   `yaml:"listen" json:"listen"`
	CORSOrigins []string `yaml:"cors_origins,omitempty" json:"cors_origins,omitempty"`
}

type AuthConfig struct {
	// Provider is one of: "cloudflare-access", "bearer", "dev-bypass", or "" (disabled).
	Provider   string   `yaml:"provider" json:"provider"`
	TeamDomain string   `yaml:"team_domain,omitempty" json:"team_domain,omitempty"`
	Audiences  []string `yaml:"audiences,omitempty" json:"audiences,omitempty"`
	TokenEnv   string   `yaml:"token_env,omitempty" json:"token_env,omitempty"`
}

type OpsConfig struct {
	Enabled bool   `yaml:"enabled" json:"enabled"`
	Path    string `yaml:"path,omitempty" json:"path,omitempty"`
	DBPath  string `yaml:"db_path,omitempty" json:"db_path,omitempty"`
}

type MCPConfig struct {
	Enabled       bool     `yaml:"enabled" json:"enabled"`
	DescriptorSet string   `yaml:"descriptor_set,omitempty" json:"descriptor_set,omitempty"`
	Allow         []string `yaml:"allow,omitempty" json:"allow,omitempty"`
}

type ShellConfig struct {
	Enabled bool   `yaml:"enabled" json:"enabled"`
	Title   string `yaml:"title,omitempty" json:"title,omitempty"`
}

type DeployConfig struct {
	Driver       string       `yaml:"driver,omitempty" json:"driver,omitempty"` // ssh-systemd | local-daemon
	Host         string       `yaml:"host,omitempty" json:"host,omitempty"`
	SSHKey       string       `yaml:"ssh_key,omitempty" json:"ssh_key,omitempty"`
	BaseDir      string       `yaml:"base_dir,omitempty" json:"base_dir,omitempty"`
	KeepReleases int          `yaml:"keep_releases,omitempty" json:"keep_releases,omitempty"`
	TunnelID     string       `yaml:"tunnel_id,omitempty" json:"tunnel_id,omitempty"`
	Domains      []string     `yaml:"domains,omitempty" json:"domains,omitempty"`
	SmokeChecks  []SmokeCheck `yaml:"smoke_checks,omitempty" json:"smoke_checks,omitempty"`
}

type SmokeCheck struct {
	Service   string `yaml:"service" json:"service"`
	Procedure string `yaml:"procedure" json:"procedure"`
	BodyJSON  string `yaml:"body_json,omitempty" json:"body_json,omitempty"`
	Expect    int    `yaml:"expect_status,omitempty" json:"expect_status,omitempty"`
}

type Service struct {
	Name           string   `yaml:"-" json:"name"`
	Kind           string   `yaml:"kind,omitempty" json:"kind,omitempty"`           // rpc (default) | static
	Lang           string   `yaml:"lang,omitempty" json:"lang,omitempty"`           // go | ts | python | rust | binary
	Dir            string   `yaml:"dir,omitempty" json:"dir,omitempty"`
	Proto          string   `yaml:"proto,omitempty" json:"proto,omitempty"`
	Package        string   `yaml:"package,omitempty" json:"package,omitempty"`
	Port           int      `yaml:"port,omitempty" json:"port,omitempty"`
	Command        string   `yaml:"command,omitempty" json:"command,omitempty"`
	BuildCmd       string   `yaml:"build_cmd,omitempty" json:"build_cmd,omitempty"`
	CheckCmds      []string `yaml:"check_cmds,omitempty" json:"check_cmds,omitempty"`
	DistDir        string   `yaml:"dist_dir,omitempty" json:"dist_dir,omitempty"`
	MountPath      string   `yaml:"mount_path,omitempty" json:"mount_path,omitempty"`
	Domain         string   `yaml:"domain,omitempty" json:"domain,omitempty"`
	Lifecycle      string   `yaml:"lifecycle,omitempty" json:"lifecycle,omitempty"` // always (default) | on-demand
	IdleTimeout    string   `yaml:"idle_timeout,omitempty" json:"idle_timeout,omitempty"`
	StartupTimeout string   `yaml:"startup_timeout,omitempty" json:"startup_timeout,omitempty"`
	MemoryMax      string   `yaml:"memory_max,omitempty" json:"memory_max,omitempty"`
	RateLimitRPS   float64  `yaml:"rate_limit_rps,omitempty" json:"rate_limit_rps,omitempty"`
	MaxBodyMB      int      `yaml:"max_body_mb,omitempty" json:"max_body_mb,omitempty"`
	Timeout        string   `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	PassHeaders    []string `yaml:"pass_headers,omitempty" json:"pass_headers,omitempty"`
	Critical       bool     `yaml:"critical,omitempty" json:"critical,omitempty"`

	IdleDuration    time.Duration `yaml:"-" json:"-"`
	StartupDuration time.Duration `yaml:"-" json:"-"`
	RequestTimeout  time.Duration `yaml:"-" json:"-"`
}

// Addr returns the loopback host:port assigned to this RPC service.
func (s *Service) Addr() string {
	return fmt.Sprintf("127.0.0.1:%d", s.Port)
}

// Load reads and validates an armature.yaml file from disk.
func Load(path string) (*Config, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve config path: %w", err)
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", abs, err)
	}
	cfg, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	cfg.RootDir = filepath.Dir(abs)
	return cfg, nil
}

// Parse decodes YAML bytes, applies defaults, allocates deterministic loopback
// ports for any RPC services without explicit ports, and validates invariants.
func Parse(raw []byte) (*Config, error) {
	var cfg Config
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse armature.yaml: %w", err)
	}
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	if strings.TrimSpace(cfg.Project) == "" {
		return nil, fmt.Errorf("config: project name is required")
	}
	if !serviceNameRe.MatchString(cfg.Project) {
		return nil, fmt.Errorf("config: invalid project name %q (must match %s)", cfg.Project, serviceNameRe.String())
	}
	if cfg.Gateway.Listen == "" {
		cfg.Gateway.Listen = DefaultListenAddr
	}
	if cfg.Ops.Path == "" {
		cfg.Ops.Path = DefaultOpsPath
	}
	if cfg.Deploy.KeepReleases <= 0 {
		cfg.Deploy.KeepReleases = DefaultKeepReleases
	}
	if cfg.Deploy.BaseDir == "" {
		cfg.Deploy.BaseDir = "/opt/" + cfg.Project
	}
	if cfg.Services == nil {
		cfg.Services = map[string]*Service{}
	}

	switch cfg.Auth.Provider {
	case "", "dev-bypass", "bearer", "cloudflare-access":
	default:
		return nil, fmt.Errorf("config: unsupported auth.provider %q", cfg.Auth.Provider)
	}

	names := cfg.ServiceNames()
	usedPorts := map[int]string{}
	usedMounts := map[string]string{}

	for _, name := range names {
		if !serviceNameRe.MatchString(name) {
			return nil, fmt.Errorf("config: invalid service name %q", name)
		}
		svc := cfg.Services[name]
		if svc == nil {
			svc = &Service{}
			cfg.Services[name] = svc
		}
		svc.Name = name
		if svc.Kind == "" {
			svc.Kind = "rpc"
		}
		if svc.Kind != "rpc" && svc.Kind != "static" {
			return nil, fmt.Errorf("config: service %q has invalid kind %q", name, svc.Kind)
		}
		if svc.Lifecycle == "" {
			svc.Lifecycle = "always"
		}
		if svc.Lifecycle != "always" && svc.Lifecycle != "on-demand" {
			return nil, fmt.Errorf("config: service %q has invalid lifecycle %q", name, svc.Lifecycle)
		}
		if svc.MaxBodyMB <= 0 {
			svc.MaxBodyMB = DefaultMaxBodyMB
		}

		var err error
		svc.IdleDuration, err = parseDurationOrDefault(svc.IdleTimeout, DefaultIdleTimeout)
		if err != nil {
			return nil, fmt.Errorf("config: service %q idle_timeout: %w", name, err)
		}
		svc.StartupDuration, err = parseDurationOrDefault(svc.StartupTimeout, DefaultStartupTimeout)
		if err != nil {
			return nil, fmt.Errorf("config: service %q startup_timeout: %w", name, err)
		}
		svc.RequestTimeout, err = parseDurationOrDefault(svc.Timeout, DefaultReqTimeout)
		if err != nil {
			return nil, fmt.Errorf("config: service %q timeout: %w", name, err)
		}

		if svc.Kind == "rpc" && svc.Port > 0 {
			if prev, dup := usedPorts[svc.Port]; dup {
				return nil, fmt.Errorf("config: duplicate port %d on services %q and %q", svc.Port, prev, name)
			}
			usedPorts[svc.Port] = name
		}
		if svc.Kind == "static" {
			if svc.MountPath == "" {
				svc.MountPath = "/apps/" + name
			}
			svc.MountPath = "/" + strings.Trim(svc.MountPath, "/")
			if prev, dup := usedMounts[svc.MountPath]; dup {
				return nil, fmt.Errorf("config: duplicate mount_path %q on services %q and %q", svc.MountPath, prev, name)
			}
			usedMounts[svc.MountPath] = name
		}
	}

	// Deterministic loopback port assignment for RPC services without an explicit port.
	nextPort := DefaultBasePort
	for _, name := range names {
		svc := cfg.Services[name]
		if svc.Kind != "rpc" || svc.Port > 0 {
			continue
		}
		for usedPorts[nextPort] != "" {
			nextPort++
		}
		svc.Port = nextPort
		usedPorts[nextPort] = name
		nextPort++
	}

	return &cfg, nil
}

// ServiceNames returns all configured service names in deterministic lexical order.
func (c *Config) ServiceNames() []string {
	names := make([]string, 0, len(c.Services))
	for name := range c.Services {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// RPCServices returns all RPC services sorted by name.
func (c *Config) RPCServices() []*Service {
	var out []*Service
	for _, name := range c.ServiceNames() {
		if svc := c.Services[name]; svc.Kind == "rpc" {
			out = append(out, svc)
		}
	}
	return out
}

// StaticServices returns all static web/micro-app services sorted by name.
func (c *Config) StaticServices() []*Service {
	var out []*Service
	for _, name := range c.ServiceNames() {
		if svc := c.Services[name]; svc.Kind == "static" {
			out = append(out, svc)
		}
	}
	return out
}

func parseDurationOrDefault(raw string, def time.Duration) (time.Duration, error) {
	if strings.TrimSpace(raw) == "" {
		return def, nil
	}
	d, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil {
		return 0, err
	}
	if d <= 0 {
		return 0, fmt.Errorf("duration must be positive: %s", raw)
	}
	return d, nil
}

// ExpandHome replaces a leading "~/" with the current user's home directory.
func ExpandHome(p string) string {
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
