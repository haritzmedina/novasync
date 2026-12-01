package conflicts

import (
	"os"
	"path/filepath"
	"testing"

	"novasync/internal/store"
)

func TestParseConflictRelPath(t *testing.T) {
	cases := []struct {
		in       string
		wantRel  string
		wantSide int
		wantOK   bool
	}{
		{"note.txt.conflict1", "note.txt", 1, true},
		{"sub/note.txt.conflict2", "sub/note.txt", 2, true},
		{"sub/note.conflict1.txt", "sub/note.txt", 1, true},
		{"normal.txt", "", 0, false},
	}
	for _, tc := range cases {
		rel, side, ok := ParseConflictRelPath(tc.in)
		if ok != tc.wantOK || rel != tc.wantRel || side != tc.wantSide {
			t.Fatalf("ParseConflictRelPath(%q) = (%q, %d, %v), want (%q, %d, %v)",
				tc.in, rel, side, ok, tc.wantRel, tc.wantSide, tc.wantOK)
		}
	}
}

func TestIndexAndResolveConflicts(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "test.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	s1 := filepath.Join(root, "s1")
	s2 := filepath.Join(root, "s2")
	_ = os.MkdirAll(s1, 0o755)
	_ = os.MkdirAll(s2, 0o755)

	c1, _ := st.CreateConnection(store.Connection{Name: "s1", Type: store.ConnLocal, BasePath: s1})
	c2, _ := st.CreateConnection(store.Connection{Name: "s2", Type: store.ConnLocal, BasePath: s2})
	job, _ := st.CreateJob(store.Job{
		Name: "bi", Side1ConnID: c1.ID, Side2ConnID: c2.ID,
		Engine: store.EngineRclone, Mode: store.ModeBidirectional, ConflictPolicy: store.PolicyManual,
	})
	run, _ := st.CreateRun(store.Run{JobID: job.ID, Trigger: store.TriggerManual, Status: store.StatusRunning})

	// Helper to seed a conflict pair across both sides (matching rclone bisync output)
	seedPair := func(rel, content1, content2 string) {
		p1a := filepath.Join(s1, rel+".conflict1")
		p1b := filepath.Join(s2, rel+".conflict1")
		p2a := filepath.Join(s1, rel+".conflict2")
		p2b := filepath.Join(s2, rel+".conflict2")
		_ = os.MkdirAll(filepath.Dir(p1a), 0o755)
		_ = os.MkdirAll(filepath.Dir(p1b), 0o755)
		_ = os.WriteFile(p1a, []byte(content1), 0o644)
		_ = os.WriteFile(p1b, []byte(content1), 0o644)
		_ = os.WriteFile(p2a, []byte(content2), 0o644)
		_ = os.WriteFile(p2b, []byte(content2), 0o644)
	}

	seedPair("a.txt", "from-side-1", "from-side-2")
	seedPair("sub/b.txt", "b-one", "b-two")
	seedPair("c.txt", "c-one", "c-two")

	count, err := IndexConflicts(st, job, run.ID, s1, s2)
	if err != nil || count != 3 {
		t.Fatalf("IndexConflicts = (%d, %v), want 3", count, err)
	}
	// Re-indexing without changes should deduplicate pending conflicts.
	count2, err := IndexConflicts(st, job, run.ID, s1, s2)
	if err != nil || count2 != 0 {
		t.Fatalf("second IndexConflicts = (%d, %v), want 0", count2, err)
	}

	pending, err := st.ListConflicts(job.ID, store.ConflictPending)
	if err != nil || len(pending) != 3 {
		t.Fatalf("ListConflicts = (%d, %v)", len(pending), err)
	}

	for _, c := range pending {
		switch c.RelPath {
		case "a.txt":
			if err := ResolveConflict(st, c.ID, store.ConflictResolvedSide1, s1, s2); err != nil {
				t.Fatalf("resolve side1: %v", err)
			}
			got1, _ := os.ReadFile(filepath.Join(s1, "a.txt"))
			got2, _ := os.ReadFile(filepath.Join(s2, "a.txt"))
			if string(got1) != "from-side-1" || string(got2) != "from-side-1" {
				t.Fatalf("side1 resolution content mismatch: %q / %q", got1, got2)
			}
		case "sub/b.txt":
			if err := ResolveConflict(st, c.ID, store.ConflictResolvedSide2, s1, s2); err != nil {
				t.Fatalf("resolve side2: %v", err)
			}
			got1, _ := os.ReadFile(filepath.Join(s1, "sub", "b.txt"))
			got2, _ := os.ReadFile(filepath.Join(s2, "sub", "b.txt"))
			if string(got1) != "b-two" || string(got2) != "b-two" {
				t.Fatalf("side2 resolution content mismatch: %q / %q", got1, got2)
			}
		case "c.txt":
			if err := ResolveConflict(st, c.ID, store.ConflictResolvedBoth, s1, s2); err != nil {
				t.Fatalf("resolve both: %v", err)
			}
			matches1, _ := filepath.Glob(filepath.Join(s1, "c_side*_*.txt"))
			if len(matches1) != 2 {
				t.Fatalf("expected 2 sideA/sideB files in s1, got %v", matches1)
			}
		}
	}

	rem, _ := st.ListConflicts(job.ID, store.ConflictPending)
	if len(rem) != 0 {
		t.Fatalf("expected 0 pending conflicts remaining, got %d", len(rem))
	}
}
