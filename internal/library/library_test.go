package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultExportPathAndDirs(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("REEL_HOME", tmp)

	if err := EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	for _, dir := range []string{RootDir(), ExportsDir(), ProjectsDir()} {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			t.Fatalf("expected dir %s to exist", dir)
		}
	}

	ts := time.Date(2026, 12, 13, 15, 4, 5, 0, time.UTC)
	got := DefaultExportPathAt("Reel Studio Launch!", ".mp4", ts)
	want := filepath.Join(tmp, "Exports", "reel-studio-launch-20261213-150405.mp4")
	if got != want {
		t.Fatalf("DefaultExportPathAt = %q, want %q", got, want)
	}
}

func TestListExportsSortingAndSafeDelete(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("REEL_HOME", tmp)
	if err := EnsureDirs(); err != nil {
		t.Fatal(err)
	}

	older := filepath.Join(ExportsDir(), "alpha-demo-20261210-100000.mp4")
	newer := filepath.Join(ExportsDir(), "beta-demo-20261213-120000.mp4")
	ignored := filepath.Join(ExportsDir(), "cover.png")
	if err := os.WriteFile(older, []byte("old-video"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newer, []byte("new-video-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ignored, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	t1 := time.Now().Add(-2 * time.Hour)
	t2 := time.Now().Add(-1 * time.Minute)
	_ = os.Chtimes(older, t1, t1)
	_ = os.Chtimes(newer, t2, t2)

	items, err := ListExports()
	if err != nil {
		t.Fatalf("ListExports: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 video exports, got %d", len(items))
	}
	if items[0].Path != newer || items[1].Path != older {
		t.Fatalf("expected newest-first order, got %+v", items)
	}
	if items[0].Title != "Beta Demo" {
		t.Fatalf("expected humanized title 'Beta Demo', got %q", items[0].Title)
	}

	// Refuse deleting outside ExportsDir
	outside := filepath.Join(tmp, "secret.txt")
	if err := os.WriteFile(outside, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := DeleteExport(outside); err == nil {
		t.Fatalf("expected DeleteExport to reject file outside ExportsDir")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside file should remain intact: %v", err)
	}

	// Allow deleting inside ExportsDir
	if err := DeleteExport(older); err != nil {
		t.Fatalf("DeleteExport valid file: %v", err)
	}
	if _, err := os.Stat(older); !os.IsNotExist(err) {
		t.Fatalf("expected deleted export to be removed")
	}
}

func TestRecordRecentProjectDedupAndOrder(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("REEL_HOME", tmp)
	if err := EnsureDirs(); err != nil {
		t.Fatal(err)
	}

	p1 := filepath.Join(tmp, "a.reel.json")
	p2 := filepath.Join(tmp, "b.reel.json")
	p3 := filepath.Join(ProjectsDir(), "c.reel.json")
	projJSON := `{"schema_version":1,"id":"demo","title":"Demo Proj","theme":"studio-dark","output":{"aspect":"16:9"}}`
	for _, p := range []string{p1, p2, p3} {
		if err := os.WriteFile(p, []byte(projJSON), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := RecordRecentProject(p1); err != nil {
		t.Fatal(err)
	}
	if err := RecordRecentProject(p2); err != nil {
		t.Fatal(err)
	}
	// Re-recording p1 must move it to front without duplicates
	if err := RecordRecentProject(p1); err != nil {
		t.Fatal(err)
	}

	recents := ListRecentProjects()
	if len(recents) != 2 || recents[0] != p1 || recents[1] != p2 {
		t.Fatalf("unexpected recent order: %v", recents)
	}

	projects, err := ListProjects()
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(projects) != 3 {
		t.Fatalf("expected 3 projects (2 recent + 1 in ProjectsDir), got %d", len(projects))
	}
	if projects[0].Path != p1 || projects[1].Path != p2 || projects[2].Path != p3 {
		t.Fatalf("unexpected project order: %+v", projects)
	}
	if projects[0].Title != "Demo Proj" || !strings.EqualFold(projects[0].Theme, "studio-dark") {
		t.Fatalf("expected parsed project metadata, got %+v", projects[0])
	}
}
