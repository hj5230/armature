package scaffold

import (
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
