package skill

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// SkillName is the canonical directory name for the skill.
	SkillName = "debrid-sync"
	// SkillFilename is the required entry file inside each skill directory.
	SkillFilename = "SKILL.md"
)

// Target represents an agent skill installation destination.
type Target struct {
	Agent string
	Dir   string
}

// Options configures skill installation or uninstallation.
type Options struct {
	Agents    []string
	SourceDir string // Optional local skill directory when Link is true
	Link      bool
	DryRun    bool
}

// Result describes the outcome for a single target directory.
type Result struct {
	Agent  string
	Dir    string
	Action string // "installed", "linked", "removed", "not-found", "would-install", "would-link", "would-remove"
}

var defaultAgentOrder = []string{"antigravity", "agy", "omp", "agents"}

// ValidAgents returns the supported agent target identifiers in canonical order.
func ValidAgents() []string {
	out := make([]string, len(defaultAgentOrder))
	copy(out, defaultAgentOrder)
	return out
}

// ParseAgents parses a comma-separated list of agent identifiers.
// An empty input returns nil (meaning all default agents).
func ParseAgents(csv string) ([]string, error) {
	if strings.TrimSpace(csv) == "" {
		return nil, nil
	}
	valid := map[string]bool{
		"antigravity": true,
		"agy":         true,
		"omp":         true,
		"agents":      true,
	}
	seen := make(map[string]bool)
	var out []string
	for _, raw := range strings.Split(csv, ",") {
		a := strings.ToLower(strings.TrimSpace(raw))
		if a == "" {
			continue
		}
		if !valid[a] {
			return nil, fmt.Errorf("unknown agent %q (valid: %s)", a, strings.Join(defaultAgentOrder, ", "))
		}
		if !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// Targets resolves the destination directories for the requested agents under homeDir.
func Targets(homeDir string, agents []string) ([]Target, error) {
	if strings.TrimSpace(homeDir) == "" {
		return nil, fmt.Errorf("home directory is empty")
	}
	selected := agents
	if len(selected) == 0 {
		selected = defaultAgentOrder
	}

	pathFor := map[string]string{
		"antigravity": filepath.Join(homeDir, ".gemini", "config", "skills", SkillName),
		"agy":         filepath.Join(homeDir, ".gemini", "antigravity-cli", "skills", SkillName),
		"omp":         filepath.Join(homeDir, ".omp", "agent", "skills", SkillName),
		"agents":      filepath.Join(homeDir, ".agents", "skills", SkillName),
	}

	targets := make([]Target, 0, len(selected))
	for _, agent := range selected {
		dir, ok := pathFor[agent]
		if !ok {
			return nil, fmt.Errorf("unknown agent %q (valid: %s)", agent, strings.Join(defaultAgentOrder, ", "))
		}
		targets = append(targets, Target{
			Agent: agent,
			Dir:   dir,
		})
	}
	return targets, nil
}

// Install installs the debrid-sync skill into each selected target directory.
func Install(homeDir string, skillContent []byte, opts Options) ([]Result, error) {
	if len(skillContent) == 0 && !opts.Link {
		return nil, fmt.Errorf("skill content is empty")
	}
	if opts.Link && strings.TrimSpace(opts.SourceDir) == "" {
		return nil, fmt.Errorf("source directory is required when --link is set")
	}

	targets, err := Targets(homeDir, opts.Agents)
	if err != nil {
		return nil, err
	}

	var absSource string
	if opts.Link {
		absSource, err = filepath.Abs(opts.SourceDir)
		if err != nil {
			return nil, fmt.Errorf("resolve source dir: %w", err)
		}
		if _, err := os.Stat(filepath.Join(absSource, SkillFilename)); err != nil {
			return nil, fmt.Errorf("source skill not found at %s: %w", filepath.Join(absSource, SkillFilename), err)
		}
	}

	results := make([]Result, 0, len(targets))
	for _, t := range targets {
		if opts.DryRun {
			action := "would-install"
			if opts.Link {
				action = "would-link"
			}
			results = append(results, Result{Agent: t.Agent, Dir: t.Dir, Action: action})
			continue
		}

		parent := filepath.Dir(t.Dir)
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return nil, fmt.Errorf("create parent directory %s: %w", parent, err)
		}

		if opts.Link {
			if err := os.RemoveAll(t.Dir); err != nil {
				return nil, fmt.Errorf("remove existing target %s: %w", t.Dir, err)
			}
			if err := os.Symlink(absSource, t.Dir); err != nil {
				return nil, fmt.Errorf("create symlink %s -> %s: %w", t.Dir, absSource, err)
			}
			results = append(results, Result{Agent: t.Agent, Dir: t.Dir, Action: "linked"})
			continue
		}

		// If target is currently a symlink, remove it before creating a real directory.
		if info, err := os.Lstat(t.Dir); err == nil && info.Mode()&os.ModeSymlink != 0 {
			if err := os.Remove(t.Dir); err != nil {
				return nil, fmt.Errorf("remove existing symlink %s: %w", t.Dir, err)
			}
		}

		if err := os.MkdirAll(t.Dir, 0o755); err != nil {
			return nil, fmt.Errorf("create skill directory %s: %w", t.Dir, err)
		}

		destFile := filepath.Join(t.Dir, SkillFilename)
		if err := os.WriteFile(destFile, skillContent, 0o644); err != nil {
			return nil, fmt.Errorf("write %s: %w", destFile, err)
		}
		results = append(results, Result{Agent: t.Agent, Dir: t.Dir, Action: "installed"})
	}
	return results, nil
}

// Uninstall removes the debrid-sync skill directory (or symlink) from each selected target.
func Uninstall(homeDir string, opts Options) ([]Result, error) {
	targets, err := Targets(homeDir, opts.Agents)
	if err != nil {
		return nil, err
	}

	results := make([]Result, 0, len(targets))
	for _, t := range targets {
		_, err := os.Lstat(t.Dir)
		if os.IsNotExist(err) {
			results = append(results, Result{Agent: t.Agent, Dir: t.Dir, Action: "not-found"})
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("stat %s: %w", t.Dir, err)
		}
		if opts.DryRun {
			results = append(results, Result{Agent: t.Agent, Dir: t.Dir, Action: "would-remove"})
			continue
		}
		if err := os.RemoveAll(t.Dir); err != nil {
			return nil, fmt.Errorf("remove %s: %w", t.Dir, err)
		}
		results = append(results, Result{Agent: t.Agent, Dir: t.Dir, Action: "removed"})
	}
	return results, nil
}
