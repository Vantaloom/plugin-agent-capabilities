package memory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"

	harnessv1 "vantaloom.dev/proto/gen/vantaloom/harness/v1"
	acphostv1 "vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1"
	memoryv1 "vantaloom.dev/proto/gen/vantaloom/plugins/agent_memory/v1"
)

type fakeSessions struct{ root string }

func (f fakeSessions) CapabilitiesDir(_ context.Context, convID string) (string, error) {
	dir := filepath.Join(f.root, convID, "capabilities")
	return dir, os.MkdirAll(dir, 0o755)
}

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := NewStore(t.TempDir(), fakeSessions{root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func callTool(t *testing.T, s *Store, kind, conv, args string) (string, bool) {
	t.Helper()
	res, err := Capability{Store: s}.InvokeCapabilityTool(context.Background(), connect.NewRequest(&harnessv1.InvokeCapabilityToolRequest{
		ConversationId: conv, ToolName: updateMemoryTool, ArgumentsJson: args, AgentKind: kind,
	}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg.GetContentText(), res.Msg.GetIsError()
}

func turnContext(t *testing.T, s *Store, kind, conv string) *acphostv1.ProvideTurnContextResponse {
	t.Helper()
	res, err := TurnContext{Store: s}.ProvideTurnContext(context.Background(), connect.NewRequest(&acphostv1.ProvideTurnContextRequest{ConversationId: conv, BaseRuntimeId: kind}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg
}

func list(t *testing.T, s *Store, scope memoryv1.MemoryScope, kind, conv string) *memoryv1.ListMemoriesResponse {
	t.Helper()
	res, err := s.ListMemories(context.Background(), connect.NewRequest(&memoryv1.ListMemoriesRequest{Scope: scope, AgentKind: kind, ConversationId: conv}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg
}

const (
	sys  = memoryv1.MemoryScope_MEMORY_SCOPE_SYSTEM
	sess = memoryv1.MemoryScope_MEMORY_SCOPE_SESSION
)

// H10: the tool saves one memory per file (the same name updates it) and deletes by name; the index is rewritten
// from the files; system memory belongs to the calling kind of agent.
func TestToolSavesOneMemoryPerFileAndKeepsTheIndex(t *testing.T) {
	s := newTestStore(t)
	if text, isErr := callTool(t, s, "codex", "c1", `{"action":"save","scope":"system","name":"User role","description":"senior Go dev, new to the frontend","type":"user","content":"Explain React by Go analogies."}`); isErr {
		t.Fatal(text)
	}
	callTool(t, s, "codex", "c1", `{"action":"save","scope":"system","name":"测试偏好","description":"集成测试连真库","type":"feedback","content":"不要 mock 数据库。\n**Why:** 上次 mock 掩盖了迁移问题。"}`)
	callTool(t, s, "codex", "c1", `{"action":"save","scope":"session","name":"freeze","description":"merge freeze from 2026-12-20","type":"project","content":"No merges after 2026-12-20."}`)
	// The same name (any case) updates it; the latest spelling is kept.
	callTool(t, s, "codex", "c1", `{"action":"save","scope":"system","name":"user role","description":"senior Go dev, learning React","type":"user","content":"Use Go analogies."}`)

	got := list(t, s, sys, "codex", "")
	if len(got.GetEntries()) != 2 || got.GetEntries()[0].GetFile() != "user_role.md" || got.GetEntries()[0].GetDescription() != "senior Go dev, learning React" ||
		got.GetEntries()[1].GetFile() != "测试偏好.md" || !strings.Contains(got.GetEntries()[1].GetContent(), "**Why:**") {
		t.Fatalf("system entries: %+v", got.GetEntries())
	}
	index, err := os.ReadFile(filepath.Join(got.GetDir(), indexFileName))
	if err != nil || string(index) != "- [user role](user_role.md) [user] — senior Go dev, learning React\n- [测试偏好](测试偏好.md) [feedback] — 集成测试连真库\n" {
		t.Fatalf("index: %q %v", index, err)
	}
	raw, _ := os.ReadFile(filepath.Join(got.GetDir(), "user_role.md"))
	if !strings.HasPrefix(string(raw), "---\nname: \"user role\"\ndescription: \"senior Go dev, learning React\"\ntype: user\n---\n\nUse Go analogies.") {
		t.Fatalf("file: %q", raw)
	}
	// Another kind of agent has its own system memory.
	if n := len(list(t, s, sys, "vantaloom", "").GetEntries()); n != 0 {
		t.Fatalf("vantaloom sees codex's memory: %d", n)
	}
	if n := len(list(t, s, sess, "", "c1").GetEntries()); n != 1 {
		t.Fatalf("session entries: %d", n)
	}

	if text, isErr := callTool(t, s, "codex", "c1", `{"action":"delete","scope":"system","name":"测试偏好"}`); isErr {
		t.Fatal(text)
	}
	index, _ = os.ReadFile(filepath.Join(got.GetDir(), indexFileName))
	if strings.Contains(string(index), "测试偏好") || len(list(t, s, sys, "codex", "").GetEntries()) != 1 {
		t.Fatalf("after delete: %q", index)
	}

	for _, bad := range []string{
		`{"action":"save","scope":"system","name":"x","description":"d","type":"opinion","content":"c"}`,
		`{"action":"save","scope":"system","name":"x","type":"user","content":"no description"}`,
		`{"action":"delete","scope":"system","name":"nope"}`,
		`{"action":"save","scope":"elsewhere","name":"x","description":"d","type":"user"}`,
	} {
		if _, isErr := callTool(t, s, "codex", "c1", bad); !isErr {
			t.Fatalf("accepted %s", bad)
		}
	}
	if _, isErr := callTool(t, s, "", "c1", `{"action":"save","scope":"system","name":"x","description":"d","type":"user","content":"c"}`); !isErr {
		t.Fatal("system memory without knowing the agent")
	}
}

// H10: the turn context gives Claude Code's memory instructions and both indexes (folders named, readable), changes
// its fingerprint only when an index changes, and caps an index like Claude Code's MEMORY.md.
func TestTurnContextGivesInstructionsAndIndexes(t *testing.T) {
	s := newTestStore(t)
	empty := turnContext(t, s, "vantaloom", "c1")
	if empty.GetFingerprint() == "" || !strings.Contains(empty.GetText(), "## Types of memory") || strings.Count(empty.GetText(), "(empty)") != 2 ||
		len(empty.GetReadableDirs()) != 2 {
		t.Fatalf("empty: %+v", empty)
	}
	callTool(t, s, "vantaloom", "c1", `{"action":"save","scope":"system","name":"role","description":"data scientist","type":"user","content":"logging focus"}`)
	one := turnContext(t, s, "vantaloom", "c1")
	if one.GetFingerprint() == empty.GetFingerprint() || !strings.Contains(one.GetText(), "- [role](role.md) [user] — data scientist") ||
		strings.Contains(one.GetText(), "logging focus") || !strings.Contains(one.GetText(), one.GetReadableDirs()[0]) {
		t.Fatalf("one: %s", one.GetText())
	}
	if again := turnContext(t, s, "vantaloom", "c1"); again.GetFingerprint() != one.GetFingerprint() {
		t.Fatal("unchanged indexes keep the fingerprint")
	}

	var entries []*memoryv1.MemoryEntry
	for i := 0; i < 230; i++ {
		entries = append(entries, &memoryv1.MemoryEntry{Name: "n", File: "f.md", Description: "d", Type: memoryv1.MemoryType_MEMORY_TYPE_USER})
	}
	capped := cappedIndex(entries)
	if strings.Count(capped, "- [") != maxIndexLines || !strings.Contains(capped, "WARNING: MEMORY.md is 230 lines (limit: 200)") {
		t.Fatalf("capped: %q", capped[len(capped)-200:])
	}
}

// The one-file memory from before H10 becomes one memory the first time it is read.
func TestLegacyMemoryFileBecomesOneMemory(t *testing.T) {
	s := newTestStore(t)
	dir := filepath.Join(s.root, "agents", "vantaloom")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, indexFileName), []byte("Prefers tabs.\r\nDeploys on Fridays.\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := list(t, s, sys, "vantaloom", "").GetEntries()
	if len(got) != 1 || got[0].GetFile() != "earlier_notes.md" || got[0].GetContent() != "Prefers tabs.\nDeploys on Fridays." ||
		got[0].GetType() != memoryv1.MemoryType_MEMORY_TYPE_REFERENCE {
		t.Fatalf("adopted: %+v", got)
	}
	index, _ := os.ReadFile(filepath.Join(dir, indexFileName))
	if !strings.HasPrefix(string(index), "- [早先的记忆](earlier_notes.md) [reference]") {
		t.Fatalf("index: %q", index)
	}
}

func TestSettingsPageEditsByFile(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	res, err := s.SaveMemoryEntry(ctx, connect.NewRequest(&memoryv1.SaveMemoryEntryRequest{
		Scope: sess, ConversationId: "c9", Name: "deploy", Description: "how we deploy", Type: memoryv1.MemoryType_MEMORY_TYPE_REFERENCE, Content: "see runbook",
	}))
	if err != nil {
		t.Fatal(err)
	}
	file := res.Msg.GetEntry().GetFile()
	// Renaming through the page keeps the file.
	if _, err := s.SaveMemoryEntry(ctx, connect.NewRequest(&memoryv1.SaveMemoryEntryRequest{
		Scope: sess, ConversationId: "c9", File: file, Name: "deploys", Description: "how we deploy", Type: memoryv1.MemoryType_MEMORY_TYPE_REFERENCE, Content: "runbook v2",
	})); err != nil {
		t.Fatal(err)
	}
	got := list(t, s, sess, "", "c9").GetEntries()
	if len(got) != 1 || got[0].GetFile() != file || got[0].GetName() != "deploys" {
		t.Fatalf("renamed: %+v", got)
	}
	if _, err := s.DeleteMemoryEntry(ctx, connect.NewRequest(&memoryv1.DeleteMemoryEntryRequest{Scope: sess, ConversationId: "c9", File: file})); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(list(t, s, sess, "", "c9").GetDir(), indexFileName)); !os.IsNotExist(err) {
		t.Fatalf("an empty folder has no index: %v", err)
	}
	_, err = s.ListMemories(ctx, connect.NewRequest(&memoryv1.ListMemoriesRequest{Scope: sys, AgentKind: "../etc"}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("bad agent kind: %v", err)
	}
}

func TestDescribeMarksToolCrossAgent(t *testing.T) {
	res, err := Capability{}.DescribeCapabilities(context.Background(), connect.NewRequest(&harnessv1.DescribeCapabilitiesRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	tools := res.Msg.GetTools()
	if len(tools) != 1 || tools[0].GetName() != updateMemoryTool || !tools[0].GetCrossAgent() {
		t.Fatalf("tools: %+v", tools)
	}
}
