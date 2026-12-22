// Package service implements builtin.agent-memory (H10, Claude Code's memdir): one memory per .md file (a header with
// name, description and type, then the content) and a MEMORY.md index per folder that the plugin rewrites from the
// files. System memory is per agent kind (<data>/agent-memory/agents/<kind>/), a conversation's memory lives in its
// capabilities/memory/. The vantaloom_update_memory tool (capability.go) saves and deletes, the turn context
// (turn_context.go) hands the agent its indexes.
package memory

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"

	"vantaloom.dev/plugins/agent-capabilities/sessiondirs"
	memoryv1 "vantaloom.dev/proto/gen/vantaloom/plugins/agent_memory/v1"
	"vantaloom.dev/proto/gen/vantaloom/plugins/agent_memory/v1/agent_memoryv1connect"
)

const (
	indexFileName    = "MEMORY.md"
	sessionMemoryDir = "memory"
	// maxEntryBytes bounds one memory's file.
	maxEntryBytes = 64 << 10
	// maxEntries bounds one folder (Claude Code scans at most 200 files).
	maxEntries = 200
)

var (
	errNeedConv  = errors.New("会话级记忆要给会话 id")
	errNeedAgent = errors.New("系统级记忆按智能体分：要给智能体种类")
	errBadScope  = errors.New("范围只能是系统级或会话级")
	errBadKind   = errors.New("智能体种类只能是小写字母、数字和连字符")
	errTooLarge  = fmt.Errorf("一条记忆太长（上限 %d KB）", maxEntryBytes>>10)
	errTooMany   = fmt.Errorf("这一份记忆已经有 %d 条，先删掉一些", maxEntries)
	errNotFound  = errors.New("没有这条记忆")
	agentKindRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
)

// Store is the AgentMemoryService handler.
type Store struct {
	agent_memoryv1connect.UnimplementedAgentMemoryServiceHandler

	root     string // <data>/agent-memory
	sessions sessiondirs.Resolver
	convs    ConversationReader
	host     HostContextReader

	mu sync.Mutex // serializes every write (tool, settings page)
}

func NewStore(dataDir string, sessions sessiondirs.Resolver) (*Store, error) {
	return NewStoreWithContext(dataDir, sessions, nil, nil)
}

func NewStoreWithContext(dataDir string, sessions sessiondirs.Resolver, convs ConversationReader, host HostContextReader) (*Store, error) {
	root := filepath.Join(dataDir, "agent-memory")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	return &Store{root: root, sessions: sessions, convs: convs, host: host}, nil
}

// target names one memory folder.
type target struct {
	scope     memoryv1.MemoryScope
	agentKind string
	convID    string
}

func (s *Store) dirFor(ctx context.Context, t target) (string, error) {
	switch t.scope {
	case memoryv1.MemoryScope_MEMORY_SCOPE_SYSTEM:
		kind := strings.TrimSpace(t.agentKind)
		if kind == "" {
			return "", errNeedAgent
		}
		if !agentKindRe.MatchString(kind) {
			return "", errBadKind
		}
		return filepath.Join(s.root, "agents", kind), nil
	case memoryv1.MemoryScope_MEMORY_SCOPE_SESSION:
		if strings.TrimSpace(t.convID) == "" {
			return "", errNeedConv
		}
		if s.sessions == nil {
			return "", errors.New("session-files is unavailable")
		}
		capDir, err := s.sessions.CapabilitiesDir(ctx, t.convID)
		if err != nil {
			return "", err
		}
		return filepath.Join(capDir, sessionMemoryDir), nil
	default:
		return "", errBadScope
	}
}

// entries reads a folder's memories, in index order (type, then name). A free-text
// MEMORY.md from before (no memory files beside it) is first turned into one memory, so nothing is lost.
func (s *Store) entries(dir string) ([]*memoryv1.MemoryEntry, error) {
	if err := s.adoptLegacyIndex(dir); err != nil {
		return nil, err
	}
	list, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*memoryv1.MemoryEntry
	for _, e := range list {
		name := e.Name()
		if e.IsDir() || !strings.EqualFold(filepath.Ext(name), ".md") || strings.EqualFold(name, indexFileName) {
			continue
		}
		entry, err := readEntry(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	sortEntries(out)
	return out, nil
}

func sortEntries(list []*memoryv1.MemoryEntry) {
	slices.SortFunc(list, func(a, b *memoryv1.MemoryEntry) int {
		if a.GetType() != b.GetType() {
			return int(typeOrder(a.GetType())) - int(typeOrder(b.GetType()))
		}
		return strings.Compare(a.GetName(), b.GetName())
	})
}

// typeOrder: user, feedback, project, reference, then untyped.
func typeOrder(t memoryv1.MemoryType) int32 {
	if t == memoryv1.MemoryType_MEMORY_TYPE_UNSPECIFIED {
		return 99
	}
	return int32(t)
}

// adoptLegacyIndex turns a MEMORY.md that holds free text (the one-file memory from before H10) into a memory of
// its own when no memory files are there yet; the index is rewritten afterwards.
func (s *Store) adoptLegacyIndex(dir string) error {
	raw, err := os.ReadFile(filepath.Join(dir, indexFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	text := strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n"))
	if text == "" || isIndexText(text) {
		return nil
	}
	list, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range list {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".md") && !strings.EqualFold(e.Name(), indexFileName) {
			return nil // memory files exist: the index is ours
		}
	}
	entry := &memoryv1.MemoryEntry{
		File: "earlier_notes.md", Name: "早先的记忆", Description: "改成一条一个文件之前的全部记忆（原样）",
		Type: memoryv1.MemoryType_MEMORY_TYPE_REFERENCE, Content: text,
	}
	if err := writeEntryFile(filepath.Join(dir, entry.GetFile()), entry); err != nil {
		return err
	}
	return writeIndex(dir)
}

// isIndexText: every non-empty line is an index line ("- [name](file.md) …") or a heading.
func isIndexText(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ">") {
			continue
		}
		if !strings.HasPrefix(line, "- [") {
			return false
		}
	}
	return true
}

// writeIndex rewrites MEMORY.md from the folder's files: one line per memory, "- [name](file.md) — description".
func writeIndex(dir string) error {
	list, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var entries []*memoryv1.MemoryEntry
	for _, e := range list {
		name := e.Name()
		if e.IsDir() || !strings.EqualFold(filepath.Ext(name), ".md") || strings.EqualFold(name, indexFileName) {
			continue
		}
		entry, err := readEntry(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		entries = append(entries, entry)
	}
	sortEntries(entries)
	if len(entries) == 0 {
		err := os.Remove(filepath.Join(dir, indexFileName))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	return atomicWrite(filepath.Join(dir, indexFileName), indexText(entries))
}

func indexText(entries []*memoryv1.MemoryEntry) string {
	var b strings.Builder
	for _, e := range entries {
		b.WriteString(indexLine(e))
		b.WriteString("\n")
	}
	return b.String()
}

func indexLine(e *memoryv1.MemoryEntry) string {
	line := "- [" + e.GetName() + "](" + e.GetFile() + ")"
	if t := typeName(e.GetType()); t != "" {
		line += " [" + t + "]"
	}
	if d := strings.TrimSpace(e.GetDescription()); d != "" {
		line += " — " + d
	}
	return line
}

func atomicWrite(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", path, time.Now().UnixNano())
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func memoryErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errNeedConv), errors.Is(err, errNeedAgent), errors.Is(err, errBadScope), errors.Is(err, errBadKind),
		errors.Is(err, errTooLarge), errors.Is(err, errTooMany), errors.Is(err, errBadEntry):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, errNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	default:
		var ce *connect.Error
		if errors.As(err, &ce) {
			return err
		}
		return connect.NewError(connect.CodeInternal, err)
	}
}

// save writes one memory (found by file, else by name; a new one gets a file named after it) and rewrites the index.
func (s *Store) save(ctx context.Context, t target, file string, e *memoryv1.MemoryEntry) (*memoryv1.MemoryEntry, error) {
	if err := validateEntry(e); err != nil {
		return nil, err
	}
	dir, err := s.dirFor(ctx, t)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, err := s.entries(dir)
	if err != nil {
		return nil, err
	}
	file = strings.TrimSpace(file)
	if file != "" {
		if !slices.ContainsFunc(existing, func(x *memoryv1.MemoryEntry) bool { return x.GetFile() == file }) {
			return nil, errNotFound
		}
	} else {
		for _, x := range existing {
			if strings.EqualFold(x.GetName(), strings.TrimSpace(e.GetName())) {
				file = x.GetFile()
				break
			}
		}
	}
	if file == "" {
		if len(existing) >= maxEntries {
			return nil, errTooMany
		}
		file = freeFileName(fileNameFor(e.GetName()), existing)
	}
	path := filepath.Join(dir, file)
	if err := writeEntryFile(path, e); err != nil {
		return nil, err
	}
	if err := writeIndex(dir); err != nil {
		return nil, err
	}
	return readEntry(path)
}

// remove deletes one memory (by file, else by name) and rewrites the index.
func (s *Store) remove(ctx context.Context, t target, file, name string) (*memoryv1.MemoryEntry, error) {
	dir, err := s.dirFor(ctx, t)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, err := s.entries(dir)
	if err != nil {
		return nil, err
	}
	var hit *memoryv1.MemoryEntry
	for _, x := range existing {
		if (file != "" && x.GetFile() == file) || (file == "" && strings.EqualFold(x.GetName(), strings.TrimSpace(name))) {
			hit = x
			break
		}
	}
	if hit == nil {
		return nil, errNotFound
	}
	if err := os.Remove(hit.GetPath()); err != nil {
		return nil, err
	}
	return hit, writeIndex(dir)
}

func (s *Store) ListMemories(ctx context.Context, req *connect.Request[memoryv1.ListMemoriesRequest]) (*connect.Response[memoryv1.ListMemoriesResponse], error) {
	m := req.Msg
	dir, err := s.dirFor(ctx, target{scope: m.GetScope(), agentKind: m.GetAgentKind(), convID: m.GetConversationId()})
	if err != nil {
		return nil, memoryErr(err)
	}
	s.mu.Lock()
	entries, err := s.entries(dir)
	s.mu.Unlock()
	if err != nil {
		return nil, memoryErr(err)
	}
	return connect.NewResponse(&memoryv1.ListMemoriesResponse{Entries: entries, Dir: dir}), nil
}

func (s *Store) SaveMemoryEntry(ctx context.Context, req *connect.Request[memoryv1.SaveMemoryEntryRequest]) (*connect.Response[memoryv1.SaveMemoryEntryResponse], error) {
	m := req.Msg
	entry, err := s.save(ctx, target{scope: m.GetScope(), agentKind: m.GetAgentKind(), convID: m.GetConversationId()}, m.GetFile(),
		&memoryv1.MemoryEntry{Name: m.GetName(), Description: m.GetDescription(), Type: m.GetType(), Content: m.GetContent()})
	if err != nil {
		return nil, memoryErr(err)
	}
	return connect.NewResponse(&memoryv1.SaveMemoryEntryResponse{Entry: entry}), nil
}

func (s *Store) DeleteMemoryEntry(ctx context.Context, req *connect.Request[memoryv1.DeleteMemoryEntryRequest]) (*connect.Response[memoryv1.DeleteMemoryEntryResponse], error) {
	m := req.Msg
	if strings.TrimSpace(m.GetFile()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("要给文件名"))
	}
	if _, err := s.remove(ctx, target{scope: m.GetScope(), agentKind: m.GetAgentKind(), convID: m.GetConversationId()}, m.GetFile(), ""); err != nil {
		return nil, memoryErr(err)
	}
	return connect.NewResponse(&memoryv1.DeleteMemoryEntryResponse{}), nil
}
