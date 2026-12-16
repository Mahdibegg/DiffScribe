package output

import (
	"encoding/json"
	"fmt"
	"io"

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
	if _, err := fmt.Fprintf(w,
		"Changes: +%d/-%d across %d files\n",
		r.Added,
		r.Removed,
		len(r.Files),
	); err != nil {
		return err
	}

	if len(r.Files) > 0 {
		if _, err := fmt.Fprintf(w, "Files: %s\n", join(r.Files)); err != nil {
			return err
		}
	}

	_, err := fmt.Fprintf(w, "\n%s\n\n%s\n", r.Commit, r.Summary)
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
	if _, err := fmt.Fprintln(w, "[DRY RUN] Planned execution"); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "Mode: %s\nProvider: %s\nModel: %s\nTarget output: %s\n", p.Mode, p.Provider, p.Model, p.Output); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "Changes: +%d/-%d across %d files\n", p.Added, p.Removed, p.FilesChanged); err != nil {
		return err
	}
	if p.FilesChanged > 0 {
		if _, err := fmt.Fprintln(w, "Changed files:"); err != nil {
			return err
		}
		for _, file := range p.Files {
			if _, err := fmt.Fprintf(w, "  - %s\n", file); err != nil {
				return err
			}
		}
	}
	return nil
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
