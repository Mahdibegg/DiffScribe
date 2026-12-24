package output

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/mahdi/DiffScribe/internal/llm"
)

type Stats struct {
	Added   int `json:"added"`
	Removed int `json:"removed"`
}
type Document struct {
	Stats   Stats    `json:"stats"`
	Files   []string `json:"files"`
	Commit  string   `json:"commit"`
	Summary string   `json:"summary"`
}

func NewDocument(r llm.Result) Document {
	return Document{
		Stats:   Stats{r.Added, r.Removed},
		Files:   r.Files,
		Commit:  r.Commit,
		Summary: r.Summary,
	}
}
func JSON(w io.Writer, r llm.Result) error {
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	return e.Encode(NewDocument(r))
}

func CLI(w io.Writer, r llm.Result) error {
	var b strings.Builder
	fmt.Fprintf(&b, "Changes: +%d/-%d across %d files\n", r.Added, r.Removed, len(r.Files))

	if len(r.Files) > 0 {
		fmt.Fprintf(&b, "Files: %s\n", join(r.Files))
	}

	fmt.Fprintf(&b, "\n%s\n\n%s\n", r.Commit, r.Summary)
	_, err := io.WriteString(w, b.String())
	return err
}

// CommitOnly writes only the commit message and a trailing newline.
func CommitOnly(w io.Writer, r llm.Result) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", r.Commit)
	_, err := io.WriteString(w, b.String())
	return err
}

// SummaryOnly writes only the summary and a trailing newline.
func SummaryOnly(w io.Writer, r llm.Result) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", r.Summary)
	_, err := io.WriteString(w, b.String())
	return err
}

// DryRun renders the resolved execution plan for a terminal without contacting
// an LLM provider or output service.
type DryRunPlan struct {
	Mode         string
	Provider     string
	Model        string
	Output       string
	FilesChanged int
	Files        []string
	Added        int
	Removed      int
}

func DryRun(w io.Writer, p DryRunPlan) error {
	var b strings.Builder
	fmt.Fprintln(&b, "[DRY RUN] Planned execution")
	fmt.Fprintf(&b, "Mode: %s\nProvider: %s\nModel: %s\nTarget output: %s\n", p.Mode, p.Provider, p.Model, p.Output)
	fmt.Fprintf(&b, "Changes: +%d/-%d across %d files\n", p.Added, p.Removed, p.FilesChanged)
	if p.FilesChanged > 0 {
		fmt.Fprintln(&b, "Changed files:")
		for _, file := range p.Files {
			fmt.Fprintf(&b, "  - %s\n", file)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
func join(s []string) string {
	out := ""
	for i, v := range s {
		if i > 0 {
			out += ", "
		}
		out += v
	}
	return out
}
