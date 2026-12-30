package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseStatsAndFiles(t *testing.T) {
	raw := "diff --git a/a.go b/a.go\nindex 111..222 100644\n--- a/a.go\n+++ b/a.go\n@@ -1,4 +1,5 @@\n-old\n---literal\n+new\n+\n+++literal\n context\n"
	got, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Added != 3 || got.Removed != 2 || len(got.Files) != 1 || got.Files[0] != "a.go" || got.Body != raw {
		t.Fatalf("unexpected parsed diff: %#v", got)
	}
}

func TestParseHunkContentThatLooksLikeHeaders(t *testing.T) {
	// Inside a hunk, "--- " / "+++ " are removed/added content (e.g. a
	// removed "-- comment" line), not file headers, and added lines that
	// look like "diff --git" / "rename to" headers are content too.
	raw := "diff --git a/query.sql b/query.sql\n" +
		"--- a/query.sql\n" +
		"+++ b/query.sql\n" +
		"@@ -1,3 +1,4 @@\n" +
		" select 1;\n" +
		"--- old comment\n" +
		"-select 2;\n" +
		"+++ replacement\n" +
		"+diff --git a/fake b/fake\n" +
		"+rename to fake2\n" +
		"diff --git a/b.go b/b.go\n" +
		"--- a/b.go\n" +
		"+++ b/b.go\n" +
		"@@ -1 +1 @@\n" +
		"-old\n" +
		"\\ No newline at end of file\n" +
		"+new\n"
	got, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Added != 4 || got.Removed != 3 || len(got.Files) != 2 || got.Files[0] != "query.sql" || got.Files[1] != "b.go" {
		t.Fatalf("unexpected parsed diff: %#v", got)
	}
}

func TestParseBinaryAndRename(t *testing.T) {
	raw := "diff --git a/old.bin b/new.bin\nsimilarity index 100%\nrename from old.bin\nrename to new.bin\n"
	got, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Added != 0 || got.Removed != 0 || len(got.Files) != 1 || got.Files[0] != "new.bin" {
		t.Fatalf("unexpected binary/rename result: %#v", got)
	}
}

func TestParseQuotedFilenameAndDeletedFile(t *testing.T) {
	quoted := "diff --git \"a/my file.go\" \"b/my file.go\"\n--- \"a/my file.go\"\n+++ \"b/my file.go\"\n@@ -1 +1 @@\n-old\n+new\n"
	got, err := Parse(quoted)
	if err != nil || len(got.Files) != 1 || got.Files[0] != "my file.go" {
		t.Fatalf("quoted filename parse = %#v, %v", got, err)
	}
	deleted := "diff --git a/deleted.go b/deleted.go\n--- a/deleted.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-gone\n"
	got, err = Parse(deleted)
	if err != nil || len(got.Files) != 1 || got.Files[0] != "deleted.go" || got.Removed != 1 {
		t.Fatalf("deleted file parse = %#v, %v", got, err)
	}
}

func TestTruncateBoundary(t *testing.T) {
	prefix := "diff --git a/a b/a\n+++ b/a\n"
	for _, size := range []int{MaxDiffChars, MaxDiffChars + 1} {
		raw := prefix + "+" + strings.Repeat("x", size-len([]rune(prefix))-1)
		if size == MaxDiffChars+1 {
			raw += "x"
		}
		got, err := Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if size == MaxDiffChars {
			if got.Body != raw || strings.HasSuffix(got.Body, truncatedMarker) {
				t.Fatalf("exact-limit body unexpectedly truncated: %d", len([]rune(got.Body)))
			}
		} else if len([]rune(got.Body)) != MaxDiffChars || !strings.HasSuffix(got.Body, truncatedMarker) {
			t.Fatalf("over-limit body = %d runes, suffix %v", len([]rune(got.Body)), strings.HasSuffix(got.Body, truncatedMarker))
		}
	}
}

func TestParseEmptyAndTruncation(t *testing.T) {
	if _, err := Parse("\n"); !errors.Is(err, ErrNoChanges) {
		t.Fatalf("Parse(empty) error = %v", err)
	}
	body := "diff --git a/file b/file\n+++ b/file\n" + strings.Repeat("+é\n", 12000)
	got, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 1 || got.Added != 12000 || !strings.HasSuffix(got.Body, truncatedMarker) || len([]rune(got.Body)) != MaxDiffChars {
		t.Fatalf("truncation or full stats failed: chars=%d added=%d files=%v", len([]rune(got.Body)), got.Added, got.Files)
	}
}

func TestReadStdin(t *testing.T) {
	got, err := Read(context.Background(), Options{ReadStdin: true, Stdin: strings.NewReader("diff --git a/a b/a\n+a\n")})
	if err != nil {
		t.Fatal(err)
	}
	if got.Added != 1 || got.Files[0] != "a" {
		t.Fatalf("unexpected stdin result: %#v", got)
	}
}

func TestReadGitModes(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "config", "user.email", "test@example.com")
	runGit(t, dir, "config", "user.name", "Test")
	path := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(path, []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "file.txt")
	runGit(t, dir, "commit", "-qm", "base")
	if err := os.WriteFile(path, []byte("base\nworking\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readInDir(t, dir, Options{})
	if err != nil || got.Added != 1 {
		t.Fatalf("unstaged diff = %#v, %v", got, err)
	}
	runGit(t, dir, "add", "file.txt")
	got, err = readInDir(t, dir, Options{Staged: true})
	if err != nil || got.Added != 1 {
		t.Fatalf("staged diff = %#v, %v", got, err)
	}
	got, err = readInDir(t, dir, Options{Ref: "HEAD"})
	if err != nil || got.Added != 1 {
		t.Fatalf("ref diff = %#v, %v", got, err)
	}
}

func TestReadTypedErrors(t *testing.T) {
	if _, err := readInDir(t, t.TempDir(), Options{}); !errors.Is(err, ErrNotGitRepository) {
		t.Fatalf("not-repository error = %v", err)
	}
	dir := t.TempDir()
	runGit(t, dir, "init", "-q")
	if _, err := readInDir(t, dir, Options{}); !errors.Is(err, ErrNoChanges) {
		t.Fatalf("no-changes error = %v", err)
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func readInDir(t *testing.T, dir string, opts Options) (Diff, error) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	return Read(context.Background(), opts)
}
