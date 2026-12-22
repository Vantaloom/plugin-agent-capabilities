package memory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"connectrpc.com/connect"

	acphostv1 "vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1"
	"vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1/acp_hostv1connect"
	memoryv1 "vantaloom.dev/proto/gen/vantaloom/plugins/agent_memory/v1"
)

// The turn context (H10): Claude Code's memory instructions (memdir.ts / memoryTypes.ts, adapted to saving with the
// tool), then this agent's system index and this conversation's index — each MEMORY.md capped like Claude Code's
// (200 lines, 25 KB, a warning when cut). The bodies stay in their files; the agent reads them by the paths given.
// The text goes again only when an index changed (acp-host's fingerprint rule); the folders are readable to the
// agent's file tools (readable_dirs).

const (
	maxIndexLines = 200
	maxIndexBytes = 25_000
)

// TurnContext hands an agent its memory indexes at the start of a user turn.
type TurnContext struct {
	acp_hostv1connect.UnimplementedAgentTurnContextServiceHandler
	Store *Store
}

func (t TurnContext) ProvideTurnContext(ctx context.Context, req *connect.Request[acphostv1.ProvideTurnContextRequest]) (*connect.Response[acphostv1.ProvideTurnContextResponse], error) {
	m := req.Msg
	sysDir, err := t.Store.dirFor(ctx, target{scope: memoryv1.MemoryScope_MEMORY_SCOPE_SYSTEM, agentKind: m.GetBaseRuntimeId()})
	if err != nil {
		return nil, memoryErr(err)
	}
	t.Store.mu.Lock()
	sys, err := t.Store.entries(sysDir)
	t.Store.mu.Unlock()
	if err != nil {
		return nil, memoryErr(err)
	}
	var sess []*memoryv1.MemoryEntry
	sessDir := ""
	if strings.TrimSpace(m.GetConversationId()) != "" {
		if sessDir, err = t.Store.dirFor(ctx, target{scope: memoryv1.MemoryScope_MEMORY_SCOPE_SESSION, convID: m.GetConversationId()}); err != nil {
			return nil, memoryErr(err)
		}
		t.Store.mu.Lock()
		sess, err = t.Store.entries(sessDir)
		t.Store.mu.Unlock()
		if err != nil {
			return nil, memoryErr(err)
		}
	}
	fp, text := memoryTurnContext(sysDir, sys, sessDir, sess)
	dirs := []string{sysDir}
	if sessDir != "" {
		dirs = append(dirs, sessDir)
	}
	return connect.NewResponse(&acphostv1.ProvideTurnContextResponse{Fingerprint: fp, Text: text, ReadableDirs: dirs}), nil
}

// memoryTurnContext is the block and its fingerprint (the indexes and folders; the instructions never change).
func memoryTurnContext(sysDir string, sys []*memoryv1.MemoryEntry, sessDir string, sess []*memoryv1.MemoryEntry) (string, string) {
	sysIndex, sessIndex := cappedIndex(sys), cappedIndex(sess)
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s", sysDir, sysIndex, sessDir, sessIndex)
	var b strings.Builder
	b.WriteString("<vantaloom_memory>\n")
	b.WriteString(memoryInstructions)
	b.WriteString("\n\n## This agent's memory — every conversation with this agent (scope \"system\"; folder ")
	b.WriteString(sysDir)
	b.WriteString(")\n")
	b.WriteString(orEmpty(sysIndex))
	if sessDir != "" {
		b.WriteString("\n## This conversation's memory (scope \"session\"; folder ")
		b.WriteString(sessDir)
		b.WriteString(")\n")
		b.WriteString(orEmpty(sessIndex))
	}
	b.WriteString("</vantaloom_memory>")
	return hex.EncodeToString(h.Sum(nil))[:16], b.String()
}

func orEmpty(index string) string {
	if strings.TrimSpace(index) == "" {
		return "(empty)\n"
	}
	return index
}

// cappedIndex is a folder's MEMORY.md as the agent sees it: at most maxIndexLines lines and maxIndexBytes bytes
// (cut at a line end), with Claude Code's warning when cut.
func cappedIndex(entries []*memoryv1.MemoryEntry) string {
	full := indexText(entries)
	lines := strings.Split(strings.TrimRight(full, "\n"), "\n")
	cutLines := len(lines) > maxIndexLines
	if cutLines {
		lines = lines[:maxIndexLines]
	}
	text := strings.Join(lines, "\n")
	cutBytes := len(text) > maxIndexBytes
	if cutBytes {
		text = text[:maxIndexBytes]
		if i := strings.LastIndexByte(text, '\n'); i > 0 {
			text = text[:i]
		}
	}
	if text != "" {
		text += "\n"
	}
	switch {
	case cutLines && cutBytes:
		text += fmt.Sprintf("\n> WARNING: MEMORY.md is %d lines and %d bytes. Only part of it was loaded. Keep entries short; delete what no longer holds.\n", len(strings.Split(strings.TrimRight(full, "\n"), "\n")), len(full))
	case cutLines:
		text += fmt.Sprintf("\n> WARNING: MEMORY.md is %d lines (limit: %d). Only part of it was loaded. Delete memories that no longer hold.\n", len(strings.Split(strings.TrimRight(full, "\n"), "\n")), maxIndexLines)
	case cutBytes:
		text += fmt.Sprintf("\n> WARNING: MEMORY.md is %d bytes (limit: %d) — descriptions are too long. Only part of it was loaded.\n", len(full), maxIndexBytes)
	}
	return text
}

// memoryInstructions are Claude Code's auto-memory instructions (memdir.ts buildMemoryLines, memoryTypes.ts),
// with saving done through vantaloom_update_memory instead of writing files and keeping the index by hand.
const memoryInstructions = `You have a persistent memory that Vantaloom keeps for you: one file per memory, listed in the indexes below (each line: name, file, type, a one-line description). Build it up over time so that future conversations have a complete picture of who the user is, how they like to work with you, what to avoid or repeat, and the context behind the work they give you.

If the user explicitly asks you to remember something, save it immediately as whichever type fits best. If they ask you to forget something, find and delete it.

## Types of memory
- user: the user's role, goals, responsibilities and knowledge. Save when you learn details about them that should shape how you help. Never record negative judgements.
- feedback: guidance the user has given you about how to approach work — both what to avoid and what to keep doing. Record from failure AND success: corrections ("no, not that", "stop doing X") and quiet confirmations ("yes, exactly", an unusual choice accepted without pushback). Body: the rule, then a **Why:** line and a **How to apply:** line.
- project: ongoing work, goals, initiatives, decisions, bugs or incidents that are not derivable from the code or git history. Always convert relative dates to absolute dates. Body: the fact or decision, then **Why:** and **How to apply:** lines.
- reference: pointers to where information can be found in external systems (tickets, dashboards, channels, documents).

## What NOT to save in memory
- Code patterns, conventions, architecture, file paths or project structure — these can be derived by reading the current project.
- Git history, recent changes, or who changed what — git is authoritative.
- Debugging solutions or fix recipes — the fix is in the code and its commit message has the context.
- Anything already in the instruction files (CLAUDE.md, AGENTS.md, GEMINI.md…).
- Ephemeral task details: work in progress, temporary state, this conversation's context.
These exclusions apply even when the user explicitly asks you to save. If they ask you to save a list or a summary, ask what was surprising or non-obvious about it — that is the part worth keeping.

## How to save memories
Use the vantaloom_update_memory tool: action "save" with a short name, a one-line description (it is used to decide relevance in future conversations, so be specific), the type and the content. Saving under an existing name updates that memory — check the index first and update rather than write a duplicate. Delete memories that turn out to be wrong or outdated (action "delete"). Organize by topic, not chronologically. scope "system" is this agent's memory across all its conversations; scope "session" belongs to this conversation only. For progress within this conversation, use a plan or tasks, not memory.

## When to access memories
- When memories seem relevant, or the user refers to earlier work: read the memory's file (its folder is given with each index) with your file-reading tool.
- You MUST access memory when the user explicitly asks you to check, recall or remember.
- If the user says to ignore or not use memory, proceed as if it were empty: do not apply, cite or mention remembered facts.
- Memories can become stale. A memory that names a file, function or flag is a claim that it existed when the memory was written: check that it still exists before recommending it. If a memory conflicts with what you observe now, trust what you observe — and update or delete the stale memory rather than acting on it.`
