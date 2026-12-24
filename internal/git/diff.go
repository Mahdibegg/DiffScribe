// Package git reads unified diffs and computes their exact line statistics.
package git

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	MaxDiffChars    = 24000
	truncatedMarker = "\n[DIFF TRUNCATED]"
)

var (
	ErrNotGitRepository = errors.New("not a git repository")
	ErrNoChanges        = errors.New("no changes found")
)

// Diff contains the (possibly truncated) diff body and statistics computed
// from the complete raw diff.
type Diff struct {
	Body    string   `json:"diff"`
	RawBody string   `json:"-"`
	Added   int      `json:"added"`
	Removed int      `json:"removed"`
	Files   []string `json:"files"`
}

// Options selects a git diff source. Set ReadStdin to consume Stdin instead
// of invoking git. Ref selects git diff <ref>; Staged selects --staged.
type Options struct {
	Staged    bool
	Ref       string
	ReadStdin bool
	Stdin     io.Reader
}

// Read obtains a diff from stdin or the current repository, then parses it.
func Read(ctx context.Context, opts Options) (Diff, error) {
	var raw []byte
	if opts.ReadStdin {
		r := opts.Stdin
		if r == nil {
			r = os.Stdin
		}
		b, err := io.ReadAll(r)
		if err != nil {
			return Diff{}, fmt.Errorf("read diff from stdin: %w", err)
		}
		raw = b
	} else {
		args := []string{"diff"}
		if opts.Staged {
			args = append(args, "--staged")
		}
		if opts.Ref != "" {
			args = append(args, opts.Ref)
		}
		cmd := exec.CommandContext(ctx, "git", args...)
		b, err := cmd.CombinedOutput()
		if err != nil {
			if bytes.Contains(bytes.ToLower(b), []byte("not a git repository")) {
				return Diff{}, fmt.Errorf("%w: %s", ErrNotGitRepository, strings.TrimSpace(string(b)))
			}
			return Diff{}, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
		}
		raw = b
	}
	return Parse(string(raw))
}

// Parse computes exact line counts and the complete changed-file list before
// truncating the diff body for downstream prompts.
func Parse(raw string) (Diff, error) {
	result := Diff{Files: make([]string, 0)}
	seen := make(map[string]struct{})
	scanner := bufio.NewScanner(strings.NewReader(raw))
	// Diff lines can contain very long source lines and binary metadata.
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "diff --git "):
			if name := fileFromDiffHeader(strings.TrimPrefix(line, "diff --git ")); name != "" {
				addFile(&result.Files, seen, name)
			}
		case strings.HasPrefix(line, "rename to "):
			name := strings.TrimPrefix(line, "rename to ")
			if name, ok := unquotePath(name); ok {
				addFile(&result.Files, seen, name)
			}
		case strings.HasPrefix(line, "+++ "):
			name := strings.TrimPrefix(line, "+++ ")
			if name != "/dev/null" {
				if decoded, ok := unquotePath(name); ok {
					name = decoded
				}
				if strings.HasPrefix(name, "b/") {
					name = name[2:]
				}
				addFile(&result.Files, seen, name)
			}
		}
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++ ") {
			result.Added++
		} else if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "--- ") {
			result.Removed++
		}
	}
	if err := scanner.Err(); err != nil {
		return Diff{}, fmt.Errorf("parse diff: %w", err)
	}
	if strings.TrimSpace(raw) == "" || (len(result.Files) == 0 && result.Added == 0 && result.Removed == 0) {
		return Diff{}, ErrNoChanges
	}
	result.RawBody = raw
	result.Body = truncate(raw, MaxDiffChars)
	return result, nil
}

func truncate(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	keep := limit - utf8.RuneCountInString(truncatedMarker)
	if keep < 0 {
		keep = 0
	}
	var b strings.Builder
	b.Grow(limit)
	for _, r := range s {
		if keep == 0 {
			break
		}
		b.WriteRune(r)
		keep--
	}
	return b.String() + truncatedMarker
}

func addFile(files *[]string, seen map[string]struct{}, name string) {
	if name == "" {
		return
	}
	if _, ok := seen[name]; ok {
		return
	}
	seen[name] = struct{}{}
	*files = append(*files, name)
}

func fileFromDiffHeader(header string) string {
	_, right, ok := splitDiffPaths(header)
	if !ok {
		return ""
	}
	if strings.HasPrefix(right, "b/") {
		right = right[2:]
	}
	return right
}

func splitDiffPaths(s string) (string, string, bool) {
	if !strings.HasPrefix(strings.TrimLeft(s, " "), "\"") {
		idx := strings.Index(s, " b/")
		if idx < 0 {
			return "", "", false
		}
		return s[:idx], s[idx+1:], true
	}
	readToken := func(input string) (string, string, bool) {
		input = strings.TrimLeft(input, " ")
		if strings.HasPrefix(input, "\"") {
			quoted := true
			for i := 1; i < len(input); i++ {
				if input[i] == '\\' {
					i++
					continue
				}
				if input[i] == '"' {
					v, err := strconv.Unquote(input[:i+1])
					return v, strings.TrimLeft(input[i+1:], " "), err == nil && quoted
				}
			}
			return "", "", false
		}
		return "", "", false
	}
	left, rest, ok := readToken(s)
	if !ok {
		return "", "", false
	}
	right, _, ok := readToken(rest)
	return left, right, ok
}

func unquotePath(path string) (string, bool) {
	if strings.HasPrefix(path, "\"") {
		v, err := strconv.Unquote(path)
		return v, err == nil
	}
	return path, true
}
