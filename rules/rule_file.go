package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	rulesv1 "vantaloom.dev/proto/gen/vantaloom/plugins/agent_rules/v1"
	"vantaloom.dev/sdk/go/fsutil"
)

// readRuleDiskState reads a rule file in place: whether it exists, its text (line breaks as \n) and the SHA-256 of
// its bytes on disk (the revision a save must match). A missing file is not an error.
func readRuleDiskState(path string) (exists bool, content, revision string, err error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, "", "", nil
	}
	if err != nil {
		return false, "", "", err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxRuleFileBytes+1))
	if err != nil {
		return false, "", "", err
	}
	if len(raw) > maxRuleFileBytes {
		return true, "", "", errRuleTooLarge
	}
	sum := sha256.Sum256(raw)
	rev := hex.EncodeToString(sum[:])
	norm := fsutil.NormalizeLFBytes(raw)
	return true, norm, rev, nil
}

// writeRuleAtomic writes the file back where it is (keeping its line-break style) when it still has the revision the
// editor read; someone else's change in between is a conflict, never overwritten.
func writeRuleAtomic(path, content, expectedRev string) (*rulesv1.RuleDocument, error) {
	if len(content) > maxRuleFileBytes {
		return nil, errRuleTooLarge
	}
	_, _, curRev, err := readRuleDiskState(path)
	if err != nil {
		return nil, err
	}
	if curRev != strings.TrimSpace(expectedRev) {
		return nil, errRevisionChanged
	}
	if err := fsutil.AtomicWriteTextPreservingEOL(path, content, false); err != nil {
		return nil, err
	}
	_, norm, newRev, err := readRuleDiskState(path)
	if err != nil {
		return nil, err
	}
	return &rulesv1.RuleDocument{
		Name:     filepath.Base(path),
		Path:     path,
		Exists:   true,
		Writable: true,
		Content:  norm,
		Revision: newRev,
	}, nil
}
