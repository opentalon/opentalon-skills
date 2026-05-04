package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/opentalon/opentalon/pkg/plugin"
)

const (
	pluginName        = "skills"
	pluginDescription = "Automatic skill extraction and management — learns reusable workflows from session traces"

	defaultMinToolCalls = 5
	defaultMaxSkills    = 50
	skillTag            = "skill"
)

// skillConfig is parsed from the plugin config JSON.
type skillConfig struct {
	MinToolCalls int `json:"min_tool_calls"`
	MaxSkills    int `json:"max_skills"`
}

func (c skillConfig) minToolCalls() int {
	if c.MinToolCalls <= 0 {
		return defaultMinToolCalls
	}
	return c.MinToolCalls
}

func (c skillConfig) maxSkills() int {
	if c.MaxSkills <= 0 {
		return defaultMaxSkills
	}
	return c.MaxSkills
}

// skillHandler implements plugin.Handler, plugin.Configurable, and plugin.RunObserver.
type skillHandler struct {
	host   *plugin.HostClient
	config skillConfig
}

func (h *skillHandler) Configure(configJSON string) error {
	if configJSON != "" {
		if err := json.Unmarshal([]byte(configJSON), &h.config); err != nil {
			return fmt.Errorf("parse config: %w", err)
		}
	}

	// Connect to host service for memory and LLM access.
	var raw map[string]interface{}
	if configJSON != "" {
		_ = json.Unmarshal([]byte(configJSON), &raw)
	}
	hostAddr, _ := raw["__host_addr"].(string)
	if hostAddr == "" {
		return fmt.Errorf("__host_addr not provided — host service required for skill plugin")
	}
	host, err := plugin.DialHost(hostAddr)
	if err != nil {
		return fmt.Errorf("connect to host service: %w", err)
	}
	h.host = host
	slog.Info("skill plugin connected to host service", "addr", hostAddr)
	return nil
}

func (h *skillHandler) Capabilities() plugin.CapabilitiesMsg {
	return plugin.CapabilitiesMsg{
		Name:        pluginName,
		Description: pluginDescription,
		Actions: []plugin.ActionMsg{
			{
				Name:        "list",
				Description: "List all learned skills for the current user",
				Parameters: []plugin.ParameterMsg{
					{Name: "actor_id", Description: "Actor/user ID", Type: "string", Required: true},
				},
				InjectContextArgs: []string{"actor_id"},
			},
			{
				Name:        "delete",
				Description: "Delete a learned skill by ID",
				Parameters: []plugin.ParameterMsg{
					{Name: "skill_id", Description: "Memory ID of the skill to delete", Type: "string", Required: true},
				},
				UserOnly: true,
			},
		},
	}
}

func (h *skillHandler) Execute(req plugin.Request) plugin.Response {
	ctx := context.Background()
	switch req.Action {
	case "list":
		return h.listSkills(ctx, req)
	case "delete":
		return h.deleteSkill(ctx, req)
	default:
		return plugin.Response{CallID: req.ID, Error: fmt.Sprintf("unknown action: %s", req.Action)}
	}
}

func (h *skillHandler) listSkills(ctx context.Context, req plugin.Request) plugin.Response {
	actorID := req.Args["actor_id"]
	memories, err := h.host.ReadMemories(ctx, actorID, skillTag)
	if err != nil {
		return plugin.Response{CallID: req.ID, Error: fmt.Sprintf("read skills: %v", err)}
	}
	if len(memories) == 0 {
		return plugin.Response{CallID: req.ID, Content: "No learned skills yet."}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Found %d skill(s):\n\n", len(memories))
	for _, m := range memories {
		fmt.Fprintf(&sb, "**ID:** %s\n%s\n---\n", m.ID, m.Content)
	}
	return plugin.Response{CallID: req.ID, Content: sb.String()}
}

func (h *skillHandler) deleteSkill(ctx context.Context, req plugin.Request) plugin.Response {
	skillID := req.Args["skill_id"]
	if skillID == "" {
		return plugin.Response{CallID: req.ID, Error: "skill_id is required"}
	}
	if err := h.host.DeleteMemory(ctx, skillID); err != nil {
		return plugin.Response{CallID: req.ID, Error: fmt.Sprintf("delete skill: %v", err)}
	}
	return plugin.Response{CallID: req.ID, Content: fmt.Sprintf("Skill %s deleted.", skillID)}
}

// OnRunComplete implements plugin.RunObserver — called by the host after each run.
func (h *skillHandler) OnRunComplete(event plugin.RunCompleteEvent) {
	if !h.isSkillWorthy(event) {
		return
	}

	ctx := context.Background()
	log := slog.Default()

	// Build a tool trace for the LLM.
	trace := buildToolTrace(event.ToolCalls)

	// Ask the LLM to extract a skill.
	prompt := fmt.Sprintf(`Given the following completed task session, extract a reusable skill.

User request: %s

Tool calls executed (in order):
%s

Extract a YAML skill definition with these fields:
- name: a short kebab-case identifier
- trigger: a generalized version of the user request (replace specific values with placeholders)
- steps: ordered list with plugin, action, and a brief description
- preconditions: what must be true for this skill to work
- error_handling: recovery steps observed or recommended
- outcome: expected result description

Output ONLY the YAML block, no explanation or markdown fences.`, event.UserMessage, trace)

	resp, err := h.host.LLMComplete(ctx, "You extract reusable skill definitions from task execution traces.", prompt, 1024)
	if err != nil {
		log.Warn("skill extraction: LLM call failed", "error", err)
		return
	}

	skillYAML := strings.TrimSpace(resp.Content)
	if skillYAML == "" {
		return
	}

	// Prune if at capacity.
	h.maybePrune(ctx, event.ActorID)

	// Store the skill.
	_, err = h.host.WriteMemory(ctx, event.ActorID, skillYAML, skillTag)
	if err != nil {
		log.Warn("skill extraction: failed to store", "error", err)
		return
	}
	log.Info("skill extraction: stored new skill", "actor", event.ActorID)
}

func (h *skillHandler) isSkillWorthy(event plugin.RunCompleteEvent) bool {
	if len(event.ToolCalls) >= h.config.minToolCalls() {
		return true
	}
	return hasErrorRecovery(event.ToolCalls)
}

func hasErrorRecovery(calls []plugin.ToolCallEntry) bool {
	failedPlugins := make(map[string]bool)
	for _, tc := range calls {
		if tc.ResultError != "" {
			failedPlugins[tc.Plugin] = true
		} else if failedPlugins[tc.Plugin] {
			return true
		}
	}
	return false
}

func (h *skillHandler) maybePrune(ctx context.Context, actorID string) {
	memories, err := h.host.ReadMemories(ctx, actorID, skillTag)
	if err != nil || len(memories) < h.config.maxSkills() {
		return
	}
	// Remove the oldest (last in the DESC-sorted list).
	oldest := memories[len(memories)-1]
	if err := h.host.DeleteMemory(ctx, oldest.ID); err != nil {
		slog.Default().Warn("skill prune failed", "error", err)
	}
}

func buildToolTrace(calls []plugin.ToolCallEntry) string {
	var sb strings.Builder
	for _, tc := range calls {
		fmt.Fprintf(&sb, "- Plugin: %s, Action: %s", tc.Plugin, tc.Action)
		if len(tc.Args) > 0 {
			fmt.Fprintf(&sb, ", Args: %v", tc.Args)
		}
		sb.WriteString("\n")
		if tc.ResultError != "" {
			fmt.Fprintf(&sb, "  Result: ERROR: %s\n", tc.ResultError)
		} else if tc.ResultContent != "" {
			preview := tc.ResultContent
			if len(preview) > 300 {
				preview = preview[:300] + "..."
			}
			fmt.Fprintf(&sb, "  Result: %s\n", preview)
		}
	}
	return sb.String()
}
