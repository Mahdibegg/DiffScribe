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

	return `You are a strict git diff analyzer. Analyze the JSON diff data below and return ONLY a single valid JSON object with exactly two keys: "commit" and "summary". Do not add markdown fences, explanations, or extra keys.

RULES FOR "commit":
1. First line (header):
   - Format: type(scope): Subject
   - Omit parentheses when no clear scope exists: type: Subject
   - Allowed types in strict priority order (pick the highest that applies): feat > fix > refactor > docs > chore > test
   - Capitalize the first letter of Subject
   - Use imperative mood ("Add", "Fix", "Update", not "Added", "Fixes", "Updating")
   - Maximum 72 characters, no trailing period
2. Blank line immediately after the header (\n\n).
3. Body bullets:
   - Include 2 to 5 bullet lines, each starting with "- "
   - Write each bullet in imperative mood, capitalized, with NO trailing period
   - Name the actual files, flags, functions, or behaviors changed in the diff
   - NEVER write vague filler like "- Add file", "- Update code", or "- Minor changes"
   - Do not repeat statistics (line counts or file counts) in the bullets

RULES FOR "summary":
- Write 1 to 2 concise, plain-English sentences explaining what changed and why it matters.
- End with a period. Do not include markdown or bullet points.

EXAMPLE OUTPUT:
{"commit":"feat(cli): Add --diff-only flag and validate incompatible flags\n\n- Add --diff-only flag to cmd/gmd/root.go to output raw diff context\n- Reject --diff-only when combined with --commit-only or --summary-only\n- Enforce mutual exclusivity between --stdin, --staged, and --ref flags\n- Update output tests in internal/output/output_test.go for new flag behavior","summary":"Added support for the --diff-only flag to output raw diff context for external tools. Also enforced flag validation to prevent conflicting CLI options from being used together."}

Diff data:
` + string(input)
}