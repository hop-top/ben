package spec

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Size caps for eval fixture files (cc-skills `files`), enforced at load.
const (
	// MaxEvalFileBytes caps one file.
	MaxEvalFileBytes = 64 << 10
	// MaxEvalFilesBytes caps the sum of one eval's files.
	MaxEvalFilesBytes = 256 << 10
)

// EvalFile is one resolved fixture file of an eval: path as listed (cleaned,
// slash-separated), its text, and the sha256 of its bytes ("sha256:<hex>").
type EvalFile struct {
	Path    string
	Content string
	SHA256  string
}

// FullPrompt is the prompt sent to the model: the eval prompt followed by one
// fenced block per fixture file, in listed order. It is the same in the skill
// and control states; only the skill prefix differs between them.
func (e EvalCase) FullPrompt() string {
	if len(e.Resolved) == 0 {
		return e.Prompt
	}
	var b strings.Builder
	b.WriteString(e.Prompt)
	for _, f := range e.Resolved {
		fence := fenceFor(f.Content)
		fmt.Fprintf(&b, "\n\nFile: %s\n%s\n%s", f.Path, fence, f.Content)
		if !strings.HasSuffix(f.Content, "\n") {
			b.WriteString("\n")
		}
		b.WriteString(fence)
	}
	return b.String()
}

// fenceFor returns a backtick fence longer than any backtick run in s (min 3).
func fenceFor(s string) string {
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	n := longest + 1
	if n < 3 {
		n = 3
	}
	return strings.Repeat("`", n)
}

// resolveEvalFiles reads every eval's Files relative to packDir into
// Resolved. A path may not be absolute or leave packDir (lexically or via a
// symlink); a file must exist, be a regular UTF-8 text file without NULs, and
// fit the caps. Errors name the eval id and path.
func (s *Spec) resolveEvalFiles(packDir string) error {
	root, err := filepath.EvalSymlinks(packDir)
	if err != nil {
		root = packDir
	}
	for i := range s.Evals {
		e := &s.Evals[i]
		e.Resolved = nil
		seen := map[string]bool{}
		total := 0
		for _, rel := range e.Files {
			f, err := readEvalFile(root, packDir, rel)
			if err != nil {
				return fmt.Errorf("eval %s: files: %q: %w", e.ID, rel, err)
			}
			if seen[f.Path] {
				return fmt.Errorf("eval %s: files: %q: listed twice", e.ID, rel)
			}
			seen[f.Path] = true
			total += len(f.Content)
			if total > MaxEvalFilesBytes {
				return fmt.Errorf("eval %s: files: total size exceeds %d bytes (at %q)", e.ID, MaxEvalFilesBytes, rel)
			}
			e.Resolved = append(e.Resolved, f)
		}
	}
	return nil
}

func readEvalFile(root, packDir, rel string) (EvalFile, error) {
	var f EvalFile
	if strings.TrimSpace(rel) == "" {
		return f, fmt.Errorf("empty path")
	}
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return f, fmt.Errorf("absolute path not allowed (must stay inside the pack dir)")
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return f, fmt.Errorf("path escapes the pack dir")
	}
	full := filepath.Join(packDir, clean)
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		if os.IsNotExist(err) {
			return f, fmt.Errorf("file not found")
		}
		return f, err
	}
	if r, err := filepath.Rel(root, real); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return f, fmt.Errorf("path escapes the pack dir (via symlink)")
	}
	st, err := os.Stat(real)
	if err != nil {
		return f, err
	}
	if !st.Mode().IsRegular() {
		return f, fmt.Errorf("not a regular file")
	}
	if st.Size() > MaxEvalFileBytes {
		return f, fmt.Errorf("file is %d bytes, exceeds the %d byte per-file cap", st.Size(), MaxEvalFileBytes)
	}
	b, err := os.ReadFile(real)
	if err != nil {
		return f, err
	}
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return f, fmt.Errorf("binary file (NUL byte or invalid UTF-8); only text files are supported")
	}
	h := sha256.Sum256(b)
	return EvalFile{Path: filepath.ToSlash(clean), Content: string(b), SHA256: "sha256:" + hex.EncodeToString(h[:])}, nil
}
