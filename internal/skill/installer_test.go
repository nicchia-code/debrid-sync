package skill

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseAgents(t *testing.T) {
	got, err := ParseAgents("")
	if err != nil || got != nil {
		t.Fatalf("ParseAgents('') = (%v, %v), want (nil, nil)", got, err)
	}

	got, err = ParseAgents("omp, antigravity, AGY, omp")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"omp", "antigravity", "agy"}
	if len(got) != len(want) {
		t.Fatalf("len(got)=%d want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got[%d]=%q want %q", i, got[i], want[i])
		}
	}

	if _, err := ParseAgents("omp,unknown"); err == nil {
		t.Fatal("expected error for unknown agent")
	}
}

func TestInstallAndUninstallCopy(t *testing.T) {
	home := t.TempDir()
	content := []byte("---\nname: debrid-sync\n---\n# Test\n")

	results, err := Install(home, content, Options{})
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	if len(results) != 4 {
		t.Fatalf("expected 4 targets, got %d", len(results))
	}

	for _, r := range results {
		if r.Action != "installed" {
			t.Errorf("agent %s action=%q want installed", r.Agent, r.Action)
		}
		data, err := os.ReadFile(filepath.Join(r.Dir, SkillFilename))
		if err != nil {
			t.Fatalf("read installed skill for %s: %v", r.Agent, err)
		}
		if string(data) != string(content) {
			t.Errorf("content mismatch for %s", r.Agent)
		}
	}

	// Uninstall only omp
	unres, err := Uninstall(home, Options{Agents: []string{"omp"}})
	if err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}
	if len(unres) != 1 || unres[0].Action != "removed" {
		t.Fatalf("unexpected uninstall result: %+v", unres)
	}
	if _, err := os.Lstat(filepath.Join(home, ".omp", "agent", "skills", SkillName)); !os.IsNotExist(err) {
		t.Fatalf("expected omp skill dir to be removed")
	}
	// Antigravity should still exist
	if _, err := os.Stat(filepath.Join(home, ".gemini", "config", "skills", SkillName, SkillFilename)); err != nil {
		t.Fatalf("expected antigravity skill to remain: %v", err)
	}
}

func TestInstallLinkAndReplaceWithCopy(t *testing.T) {
	home := t.TempDir()
	srcDir := filepath.Join(t.TempDir(), "debrid-sync")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte("---\nname: debrid-sync\n---\n")
	if err := os.WriteFile(filepath.Join(srcDir, SkillFilename), content, 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := Install(home, nil, Options{
		Agents:    []string{"agy"},
		SourceDir: srcDir,
		Link:      true,
	})
	if err != nil {
		t.Fatalf("Install link failed: %v", err)
	}
	if len(res) != 1 || res[0].Action != "linked" {
		t.Fatalf("unexpected result: %+v", res)
	}

	info, err := os.Lstat(res[0].Dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected %s to be a symlink", res[0].Dir)
	}

	// Now overwrite symlink with a copied directory
	res2, err := Install(home, content, Options{Agents: []string{"agy"}})
	if err != nil {
		t.Fatalf("Install copy over symlink failed: %v", err)
	}
	if res2[0].Action != "installed" {
		t.Fatalf("expected installed, got %q", res2[0].Action)
	}
	info2, err := os.Lstat(res2[0].Dir)
	if err != nil {
		t.Fatal(err)
	}
	if info2.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("expected %s to be a real directory, not symlink", res2[0].Dir)
	}
}

func TestDryRunDoesNotWrite(t *testing.T) {
	home := t.TempDir()
	res, err := Install(home, []byte("test"), Options{DryRun: true})
	if err != nil {
		t.Fatalf("dry-run install failed: %v", err)
	}
	for _, r := range res {
		if r.Action != "would-install" {
			t.Errorf("expected would-install, got %q", r.Action)
		}
		if _, err := os.Lstat(r.Dir); !os.IsNotExist(err) {
			t.Errorf("dry-run should not have created %s", r.Dir)
		}
	}
}
