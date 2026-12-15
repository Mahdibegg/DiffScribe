package llm

import (
	"encoding/json"

	gitdiff "github.com/mahdi/DiffScribe/internal/git"
)

// BuildPrompt gives the model all information needed to produce a commit and
// conversational summary. Statistics are included for context but overwritten
// with locally computed values after parsing.
func BuildPrompt(d gitdiff.Diff) string {
	input, _ := json.Marshal(struct {
		Diff    string   `json:"diff"`
		Added   int      `json:"added"`
		Removed int      `json:"removed"`
		Files   []string `json:"files"`
	}{d.Body, d.Added, d.Removed, d.Files})
	return `Analyze this git diff and return only a JSON object with keys "commit" and "summary".
The commit must use type(scope): Subject, with no scope parentheses when no scope is clear.
Choose the type by this strict priority when multiple apply: feat > fix > refactor > docs > chore.
After the subject, include at most 5 imperative bullet lines. Capitalize the subject and each bullet; bullets must not end in periods. Do not add any prefix before the commit type.
Write a concise, conversational summary. Keep both commit and summary in the JSON response.
Example: {"commit":"feat(scope): Subject\n\n- Bullet one","summary":"A concise summary."}

Diff data:
` + string(input)
}
