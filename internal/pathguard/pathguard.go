package pathguard

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// deniedSecretEnvs lists core Tapis, AI provider, and OS environment variables that
// pipeline YAML configs are NEVER allowed to reference, even if explicitly configured.
var deniedSecretEnvs = map[string]bool{
	"GEMINI_API_KEY":                 true,
	"GOOGLE_API_KEY":                 true,
	"ANTHROPIC_API_KEY":              true,
	"OPENAI_API_KEY":                 true,
	"META_API_KEY":                   true,
	"OPENROUTER_API_KEY":             true,
	"MISTRAL_API_KEY":                true,
	"DASHSCOPE_API_KEY":              true,
	"DEEPSEEK_API_KEY":               true,
	"XAI_API_KEY":                    true,
	"GROQ_API_KEY":                   true,
	"TOGETHER_API_KEY":               true,
	"FIREWORKS_API_KEY":              true,
	"AZURE_OPENAI_API_KEY":           true,
	"ZHIPU_API_KEY":                  true,
	"MOONSHOT_API_KEY":               true,
	"SILICONFLOW_API_KEY":            true,
	"ARK_API_KEY":                    true,
	"MINIMAX_API_KEY":                true,
	"COHERE_API_KEY":                 true,
	"HF_TOKEN":                       true,
	"NVIDIA_API_KEY":                 true,
	"LITELLM_API_KEY":                true,
	"TAPIS_API_KEY":                  true,
	"TAPIS_AUTH_TOKEN":               true,
	"TAPIS_USERS":                    true,
	"TAPIS_MASTER_KEY":               true,
	"TAPIS_ALERT_WEBHOOK_URL":        true,
	"TELEGRAM_BOT_TOKEN":             true,
	"TELEGRAM_WEBHOOK_SECRET":        true,
	"WHATSAPP_APP_SECRET":            true,
	"WHATSAPP_ACCESS_TOKEN":          true,
	"WHATSAPP_VERIFY_TOKEN":          true,
	"INBOUND_EMAIL_SECRET":           true,
	"PATH":                           true,
	"HOME":                           true,
	"USER":                           true,
	"SHELL":                          true,
	"SSH_AUTH_SOCK":                  true,
	"GITHUB_TOKEN":                   true,
	"GH_TOKEN":                       true,
	"NPM_TOKEN":                      true,
	"GOOGLE_APPLICATION_CREDENTIALS": true,
	"FIREBASE_TOKEN":                 true,
}

// allowedSecretPrefixes defines the default safe prefixes for connector secrets
// referenced from declarative pipeline YAML files.
var allowedSecretPrefixes = []string{
	"TAPIS_SECRET_",
	"TAPIS_EXTRACTOR_",
	"TAPIS_SINK_",
	"TAPIS_SOURCE_",
	"TAPIS_PG_",
	"TAPIS_POSTGRES_",
	"TAPIS_MYSQL_",
	"TAPIS_MSSQL_",
	"TAPIS_IMAP_",
	"TAPIS_S3_",
	"TAPIS_WEBHOOK_",
	"TAPIS_XERO_",
	"TAPIS_COMPLIANCE_",
}

// ValidateSecretEnvName verifies that a pipeline-referenced environment variable name
// is permitted (never a core AI/auth/OS credential, and either matches a safe connector
// prefix or is explicitly listed in TAPIS_ALLOWED_SECRET_ENVS).
func ValidateSecretEnvName(envName string) error {
	name := strings.TrimSpace(envName)
	if name == "" {
		return nil
	}
	upper := strings.ToUpper(name)
	if deniedSecretEnvs[upper] {
		return fmt.Errorf("pipeline secret env %q is blocked by security policy (core/host credentials cannot be referenced from YAML)", name)
	}
	for _, pref := range allowedSecretPrefixes {
		if strings.HasPrefix(upper, pref) {
			return nil
		}
	}
	if extra := strings.TrimSpace(os.Getenv("TAPIS_ALLOWED_SECRET_ENVS")); extra != "" {
		for _, item := range strings.Split(extra, ",") {
			if strings.EqualFold(strings.TrimSpace(item), name) {
				return nil
			}
		}
	}
	return fmt.Errorf("pipeline secret env %q is not in an allowed prefix (use TAPIS_SECRET_* / TAPIS_EXTRACTOR_* / TAPIS_PG_* / TAPIS_MYSQL_* / TAPIS_MSSQL_* / TAPIS_S3_* / TAPIS_IMAP_* / TAPIS_WEBHOOK_* or opt in via TAPIS_ALLOWED_SECRET_ENVS)", name)
}

// ResolveSecretEnv validates envName against the secret allowlist before reading os.Getenv.
func ResolveSecretEnv(envName string) (string, error) {
	name := strings.TrimSpace(envName)
	if name == "" {
		return "", nil
	}
	if err := ValidateSecretEnvName(name); err != nil {
		return "", err
	}
	return os.Getenv(name), nil
}

// ConfinePath resolves targetPath (including symlinks along its existing ancestor chain)
// and verifies it lies strictly within at least one directory in allowedRoots.
// Set TAPIS_ALLOW_UNRESTRICTED_PATHS=true to disable path confinement explicitly.
func ConfinePath(targetPath string, allowedRoots ...string) (string, error) {
	raw := strings.TrimSpace(targetPath)
	if raw == "" {
		return "", fmt.Errorf("path cannot be empty")
	}
	if strings.ContainsRune(raw, 0) {
		return "", fmt.Errorf("path contains NUL byte")
	}
	absTarget, err := filepath.Abs(filepath.Clean(raw))
	if err != nil {
		return "", fmt.Errorf("resolve path %q: %w", raw, err)
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("TAPIS_ALLOW_UNRESTRICTED_PATHS")), "true") {
		return absTarget, nil
	}
	resolvedTarget, err := resolveWithAncestorSymlinks(absTarget)
	if err != nil {
		return "", fmt.Errorf("resolve symlinks for %q: %w", raw, err)
	}

	validRoots := make([]string, 0, len(allowedRoots))
	for _, root := range allowedRoots {
		r := strings.TrimSpace(root)
		if r == "" {
			continue
		}
		absRoot, err := filepath.Abs(filepath.Clean(r))
		if err != nil {
			continue
		}
		resolvedRoot, err := resolveWithAncestorSymlinks(absRoot)
		if err != nil {
			resolvedRoot = absRoot
		}
		validRoots = append(validRoots, resolvedRoot)
	}
	if len(validRoots) == 0 {
		return "", fmt.Errorf("no allowed root directories configured for path %q", raw)
	}

	for _, root := range validRoots {
		rel, err := filepath.Rel(root, resolvedTarget)
		if err != nil {
			continue
		}
		if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
			return resolvedTarget, nil
		}
	}
	return "", fmt.Errorf("path %q escapes allowed directories (set TAPIS_ALLOW_UNRESTRICTED_PATHS=true or configure allowed roots to permit)", raw)
}

// ParseDirList splits an OS path-list (or comma-separated list) from an environment variable.
func ParseDirList(envName string) []string {
	raw := strings.TrimSpace(os.Getenv(envName))
	if raw == "" {
		return nil
	}
	var out []string
	for _, chunk := range filepath.SplitList(raw) {
		for _, sub := range strings.Split(chunk, ",") {
			if s := strings.TrimSpace(sub); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// resolveWithAncestorSymlinks evaluates symlinks on the deepest existing ancestor of absPath
// and appends the remaining non-existent path segments cleanly.
func resolveWithAncestorSymlinks(absPath string) (string, error) {
	cur := absPath
	var tail []string
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return filepath.Clean(resolved), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(absPath), nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}
