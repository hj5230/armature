package scaffold

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// InitProject scaffolds a clean Armature workspace with armature.yaml and buf configs.
func InitProject(dir, projectName string) error {
	if strings.TrimSpace(projectName) == "" {
		projectName = "my-mesh"
	}
	files := map[string]string{
		"armature.yaml":          renderArmatureYAML(projectName),
		"contracts/buf.yaml":     bufYAMLTemplate,
		"contracts/buf.gen.yaml": bufGenYAMLTemplate,
		".gitignore":             projectGitignoreTemplate,
	}
	for rel, content := range files {
		dst := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// AddService scaffolds a zero-lock-in microservice in Go, TypeScript, Python, or Rust,
// creates its Protobuf contract, and registers it in armature.yaml.
func AddService(dir, name, lang string, onDemand bool) error {
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		return fmt.Errorf("service name is required")
	}
	lang = strings.TrimSpace(strings.ToLower(lang))
	if lang == "" {
		lang = "go"
	}

	protoRel := filepath.Join("contracts", name, "v1", name+".proto")
	protoDst := filepath.Join(dir, protoRel)
	if err := os.MkdirAll(filepath.Dir(protoDst), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(protoDst, []byte(renderProto(name)), 0o644); err != nil {
		return err
	}

	svcDir := filepath.Join(dir, "services", name)
	if err := os.MkdirAll(svcDir, 0o755); err != nil {
		return err
	}

	var runCmd, buildCmd string
	switch lang {
	case "go":
		runCmd = "go run ."
		buildCmd = fmt.Sprintf("CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o dist/%s .", name)
		if err := os.WriteFile(filepath.Join(svcDir, "main.go"), []byte(renderGoService(name)), 0o644); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(svcDir, "go.mod"), []byte(fmt.Sprintf("module example.com/%s\n\ngo 1.25.0\n", name)), 0o644); err != nil {
			return err
		}
	case "ts":
		runCmd = "node server.mjs"
		if err := os.WriteFile(filepath.Join(svcDir, "server.mjs"), []byte(renderTSService(name)), 0o644); err != nil {
			return err
		}
	case "python":
		runCmd = "python3 server.py"
		if err := os.WriteFile(filepath.Join(svcDir, "server.py"), []byte(renderPythonService(name)), 0o644); err != nil {
			return err
		}
	case "rust":
		runCmd = "cargo run --quiet"
		buildCmd = "cargo build --release"
		if err := os.MkdirAll(filepath.Join(svcDir, "src"), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(svcDir, "Cargo.toml"), []byte(renderRustCargo(name)), 0o644); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(svcDir, "src", "main.rs"), []byte(renderRustService(name)), 0o644); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported language %q (use go, ts, python, or rust)", lang)
	}

	manifestPath := filepath.Join(dir, "armature.yaml")
	if raw, err := os.ReadFile(manifestPath); err == nil {
		lifecycle := "always"
		extra := ""
		if onDemand {
			lifecycle = "on-demand"
			extra = "    idle_timeout: 5m\n"
		}
		buildLine := ""
		if buildCmd != "" {
			buildLine = fmt.Sprintf("    build_cmd: %s\n", buildCmd)
		}
		block := fmt.Sprintf("\n  %s:\n    lang: %s\n    dir: services/%s\n    proto: %s\n    package: %s.v1\n    lifecycle: %s\n%s    command: %s\n%s    memory_max: 64M\n",
			name, lang, name, filepath.ToSlash(protoRel), name, lifecycle, extra, runCmd, buildLine)
		updated := string(raw)
		if !strings.Contains(updated, "\nservices:") && !strings.HasPrefix(updated, "services:") {
			updated += "\nservices:\n"
		}
		if err := os.WriteFile(manifestPath, []byte(updated+block), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func pascalCase(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '_' })
	var b strings.Builder
	for _, p := range parts {
		if p != "" {
			b.WriteString(strings.ToUpper(p[:1]) + p[1:])
		}
	}
	return b.String()
}
