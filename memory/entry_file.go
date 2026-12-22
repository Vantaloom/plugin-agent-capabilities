package memory

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode"

	memoryv1 "vantaloom.dev/proto/gen/vantaloom/plugins/agent_memory/v1"
	"vantaloom.dev/sdk/go/fsutil"
)

// One memory file, as Claude Code writes them:
//
//	---
//	name: "<name>"
//	description: "<one line — decides relevance later>"
//	type: "user" | "feedback" | "project" | "reference"
//	---
//
//	<content>

var errBadEntry = errors.New("记忆要有名字、一句话描述和类型（user、feedback、project、reference），名字和描述各一行")

var typeNames = map[memoryv1.MemoryType]string{
	memoryv1.MemoryType_MEMORY_TYPE_USER:      "user",
	memoryv1.MemoryType_MEMORY_TYPE_FEEDBACK:  "feedback",
	memoryv1.MemoryType_MEMORY_TYPE_PROJECT:   "project",
	memoryv1.MemoryType_MEMORY_TYPE_REFERENCE: "reference",
}

func typeName(t memoryv1.MemoryType) string { return typeNames[t] }

// parseType reads a type name; unknown ones are untyped (Claude Code tolerates them too).
func parseType(s string) memoryv1.MemoryType {
	for t, name := range typeNames {
		if strings.EqualFold(strings.TrimSpace(s), name) {
			return t
		}
	}
	return memoryv1.MemoryType_MEMORY_TYPE_UNSPECIFIED
}

func validateEntry(e *memoryv1.MemoryEntry) error {
	name, desc := strings.TrimSpace(e.GetName()), strings.TrimSpace(e.GetDescription())
	if name == "" || desc == "" || strings.ContainsAny(name+desc, "\r\n") || typeName(e.GetType()) == "" {
		return errBadEntry
	}
	if len(e.GetContent())+len(name)+len(desc) > maxEntryBytes {
		return errTooLarge
	}
	return nil
}

func renderEntry(e *memoryv1.MemoryEntry) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("name: " + strconv.Quote(strings.TrimSpace(e.GetName())) + "\n")
	b.WriteString("description: " + strconv.Quote(strings.TrimSpace(e.GetDescription())) + "\n")
	b.WriteString("type: " + typeName(e.GetType()) + "\n")
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimSpace(strings.ReplaceAll(e.GetContent(), "\r\n", "\n")))
	b.WriteString("\n")
	return b.String()
}

func writeEntryFile(path string, e *memoryv1.MemoryEntry) error {
	return atomicWrite(path, renderEntry(e))
}

// readEntry reads one memory file; a file without a header is a memory named after its file, untyped.
func readEntry(path string) (*memoryv1.MemoryEntry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	file := st.Name()
	header, body := splitHeader(strings.ReplaceAll(strings.TrimPrefix(string(raw), string(rune(0xFEFF))), "\r\n", "\n"))
	e := &memoryv1.MemoryEntry{
		File: file, Path: path, UpdatedAtUnixMs: st.ModTime().UnixMilli(),
		Name: header["name"], Description: header["description"], Type: parseType(header["type"]),
		Content: strings.TrimSpace(body),
	}
	if strings.TrimSpace(e.Name) == "" {
		e.Name = strings.TrimSuffix(file, ".md")
	}
	return e, nil
}

// splitHeader reads the flat `key: value` lines between the leading `---` lines (quoted values unquoted).
func splitHeader(text string) (map[string]string, string) {
	header := map[string]string{}
	if !strings.HasPrefix(text, "---\n") {
		return header, text
	}
	rest := text[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return header, text
	}
	for _, line := range strings.Split(rest[:end], "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(key) == "" || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		header[strings.TrimSpace(key)] = unquote(strings.TrimSpace(value))
	}
	body := rest[end+4:]
	if i := strings.IndexByte(body, '\n'); i >= 0 {
		body = body[i+1:]
	} else {
		body = ""
	}
	return header, body
}

func unquote(v string) string {
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		if s, err := strconv.Unquote(v); err == nil {
			return s
		}
		return v[1 : len(v)-1]
	}
	if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
		return strings.ReplaceAll(v[1:len(v)-1], "''", "'")
	}
	return v
}

// fileNameFor makes a file name from a memory's name: letters and digits kept (any script), the rest "_".
func fileNameFor(name string) string {
	var b strings.Builder
	lastSep := true
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSep = false
		} else if !lastSep {
			b.WriteByte('_')
			lastSep = true
		}
		if len([]rune(b.String())) >= 60 {
			break
		}
	}
	base := strings.Trim(b.String(), "_")
	if base == "" || fsutil.ValidateLeafName(base+".md") != nil || strings.EqualFold(base, "memory") {
		base = "memory_note"
	}
	return base + ".md"
}

// freeFileName adds _2, _3… until the name is not taken in the folder.
func freeFileName(want string, existing []*memoryv1.MemoryEntry) string {
	taken := map[string]bool{}
	for _, e := range existing {
		taken[strings.ToLower(e.GetFile())] = true
	}
	if !taken[strings.ToLower(want)] {
		return want
	}
	stem := strings.TrimSuffix(want, ".md")
	for i := 2; ; i++ {
		c := fmt.Sprintf("%s_%d.md", stem, i)
		if !taken[strings.ToLower(c)] {
			return c
		}
	}
}
