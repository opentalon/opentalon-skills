package main

import (
	"strings"
	"testing"

	"github.com/opentalon/opentalon/pkg/plugin"
)

func TestSkillConfig_defaults(t *testing.T) {
	var c skillConfig
	if c.minToolCalls() != defaultMinToolCalls {
		t.Errorf("minToolCalls() = %d, want %d", c.minToolCalls(), defaultMinToolCalls)
	}
	if c.maxSkills() != defaultMaxSkills {
		t.Errorf("maxSkills() = %d, want %d", c.maxSkills(), defaultMaxSkills)
	}
}

func TestSkillConfig_custom(t *testing.T) {
	c := skillConfig{MinToolCalls: 10, MaxSkills: 100}
	if c.minToolCalls() != 10 {
		t.Errorf("minToolCalls() = %d, want 10", c.minToolCalls())
	}
	if c.maxSkills() != 100 {
		t.Errorf("maxSkills() = %d, want 100", c.maxSkills())
	}
}

func TestSkillConfig_negativeUsesDefaults(t *testing.T) {
	c := skillConfig{MinToolCalls: -1, MaxSkills: -5}
	if c.minToolCalls() != defaultMinToolCalls {
		t.Errorf("minToolCalls() = %d, want %d", c.minToolCalls(), defaultMinToolCalls)
	}
	if c.maxSkills() != defaultMaxSkills {
		t.Errorf("maxSkills() = %d, want %d", c.maxSkills(), defaultMaxSkills)
	}
}

func TestCapabilities(t *testing.T) {
	h := &skillHandler{}
	caps := h.Capabilities()
	if caps.Name != pluginName {
		t.Errorf("Name = %q, want %q", caps.Name, pluginName)
	}
	if caps.Description != pluginDescription {
		t.Errorf("Description = %q, want %q", caps.Description, pluginDescription)
	}
	if len(caps.Actions) != 2 {
		t.Fatalf("got %d actions, want 2", len(caps.Actions))
	}
	if caps.Actions[0].Name != "list" {
		t.Errorf("action[0].Name = %q, want list", caps.Actions[0].Name)
	}
	if caps.Actions[1].Name != "delete" {
		t.Errorf("action[1].Name = %q, want delete", caps.Actions[1].Name)
	}
	if !caps.Actions[1].UserOnly {
		t.Error("delete action should be UserOnly")
	}
}

func TestExecute_unknownAction(t *testing.T) {
	h := &skillHandler{}
	resp := h.Execute(plugin.Request{ID: "req-1", Action: "bogus"})
	if resp.Error == "" {
		t.Fatal("expected error for unknown action")
	}
	if resp.CallID != "req-1" {
		t.Errorf("CallID = %q, want req-1", resp.CallID)
	}
	if !strings.Contains(resp.Error, "unknown action") {
		t.Errorf("error = %q, want it to contain 'unknown action'", resp.Error)
	}
}

func TestExecute_deleteMissingSkillID(t *testing.T) {
	h := &skillHandler{}
	resp := h.Execute(plugin.Request{ID: "req-2", Action: "delete", Args: map[string]string{}})
	if resp.Error == "" {
		t.Fatal("expected error for missing skill_id")
	}
	if !strings.Contains(resp.Error, "skill_id is required") {
		t.Errorf("error = %q, want it to contain 'skill_id is required'", resp.Error)
	}
}

func TestHasErrorRecovery(t *testing.T) {
	tests := []struct {
		name  string
		calls []plugin.ToolCallEntry
		want  bool
	}{
		{
			name:  "no calls",
			calls: nil,
			want:  false,
		},
		{
			name: "no errors",
			calls: []plugin.ToolCallEntry{
				{Plugin: "a", Action: "do", ResultContent: "ok"},
				{Plugin: "a", Action: "do", ResultContent: "ok"},
			},
			want: false,
		},
		{
			name: "error then success same plugin",
			calls: []plugin.ToolCallEntry{
				{Plugin: "a", Action: "do", ResultError: "fail"},
				{Plugin: "a", Action: "do", ResultContent: "ok"},
			},
			want: true,
		},
		{
			name: "error only",
			calls: []plugin.ToolCallEntry{
				{Plugin: "a", Action: "do", ResultError: "fail"},
			},
			want: false,
		},
		{
			name: "error then success different plugin",
			calls: []plugin.ToolCallEntry{
				{Plugin: "a", Action: "do", ResultError: "fail"},
				{Plugin: "b", Action: "do", ResultContent: "ok"},
			},
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasErrorRecovery(tt.calls); got != tt.want {
				t.Errorf("hasErrorRecovery() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIsSkillWorthy(t *testing.T) {
	h := &skillHandler{} // uses defaults

	// Below threshold, no error recovery.
	event := plugin.RunCompleteEvent{
		ToolCalls: make([]plugin.ToolCallEntry, 2),
	}
	if h.isSkillWorthy(event) {
		t.Error("expected not skill-worthy with 2 tool calls and no recovery")
	}

	// At threshold.
	event.ToolCalls = make([]plugin.ToolCallEntry, defaultMinToolCalls)
	if !h.isSkillWorthy(event) {
		t.Errorf("expected skill-worthy with %d tool calls", defaultMinToolCalls)
	}

	// Below threshold but with error recovery.
	event.ToolCalls = []plugin.ToolCallEntry{
		{Plugin: "p", Action: "a", ResultError: "err"},
		{Plugin: "p", Action: "a", ResultContent: "ok"},
	}
	if !h.isSkillWorthy(event) {
		t.Error("expected skill-worthy with error recovery")
	}
}

func TestBuildToolTrace(t *testing.T) {
	calls := []plugin.ToolCallEntry{
		{Plugin: "shell", Action: "exec", Args: map[string]string{"cmd": "ls"}, ResultContent: "file.txt"},
		{Plugin: "editor", Action: "open", ResultError: "not found"},
		{Plugin: "editor", Action: "open", Args: map[string]string{"path": "/a"}, ResultContent: strings.Repeat("x", 400)},
	}
	trace := buildToolTrace(calls)

	if !strings.Contains(trace, "Plugin: shell, Action: exec") {
		t.Error("missing shell entry")
	}
	if !strings.Contains(trace, "Args: map[cmd:ls]") {
		t.Error("missing args")
	}
	if !strings.Contains(trace, "Result: file.txt") {
		t.Error("missing result content")
	}
	if !strings.Contains(trace, "ERROR: not found") {
		t.Error("missing error")
	}
	if !strings.Contains(trace, "...") {
		t.Error("long result should be truncated")
	}
}
