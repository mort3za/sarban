package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// hookRequest is what Claude Code gives to a PermissionRequest hook.
type hookRequest struct {
	SessionID   string            `json:"session_id"`
	AgentType   string            `json:"agent_type"`
	ToolName    string            `json:"tool_name"`
	ToolInput   json.RawMessage   `json:"tool_input"`
	Suggestions []json.RawMessage `json:"permission_suggestions"`
}

type question struct {
	Question    string `json:"question"`
	Header      string `json:"header"`
	MultiSelect bool   `json:"multiSelect"`
	Options     []struct {
		Label       string `json:"label"`
		Description string `json:"description"`
	} `json:"options"`
}

// conversation turns one Claude request into Telegram messages with buttons,
// and the user's taps and replies into a decision for Claude.
type conversation struct {
	id        string // part of each button, so an old button cannot answer a new request
	title     string
	req       hookRequest
	questions []question
	current   int             // question on screen
	picked    map[string]bool // marked options of a multi-select question
	answers   map[string]string
	result    string // what the user decided, for the final message
}

func newConversation(id, title string, req hookRequest) *conversation {
	c := &conversation{id: id, title: title, req: req, picked: map[string]bool{}, answers: map[string]string{}}
	if req.ToolName == "AskUserQuestion" {
		var input struct {
			Questions []question `json:"questions"`
		}
		_ = json.Unmarshal(req.ToolInput, &input) // no questions: shown as a normal permission
		c.questions = input.Questions
	}
	return c
}

func (c *conversation) heading() string {
	return "🟡 <b>" + telegramHTML(c.title, 200) + "</b>\n\n"
}

// view returns the message text and the buttons for the current step.
func (c *conversation) view() (string, []button) {
	data := func(action string) string { return c.id + ":" + strconv.Itoa(c.current) + ":" + action }
	if len(c.questions) == 0 {
		text := c.heading() + c.describeTool()
		plan := c.req.ToolName == "ExitPlanMode"
		allow, deny, hint := "✅ Allow once", "✖️ Deny", "Or reply to this message to deny and tell Claude what to do."
		if plan {
			allow, deny, hint = "✅ Approve the plan", "✏️ Keep planning", "Or reply to this message with your changes."
		}
		buttons := []button{{allow, data("allow")}}
		for i, s := range c.req.Suggestions {
			if label := suggestionLabel(s); label != "" {
				buttons = append(buttons, button{truncate(label, 60), data("s" + strconv.Itoa(i))})
			}
		}
		return text + "\n\n<i>" + hint + "</i>", append(buttons, button{deny, data("deny")})
	}

	q := c.questions[c.current]
	var text strings.Builder
	text.WriteString(c.heading())
	if len(c.questions) > 1 {
		fmt.Fprintf(&text, "Question %d of %d\n", c.current+1, len(c.questions))
	}
	text.WriteString(telegramHTML(q.Question, 800) + "\n")
	buttons := []button{}
	for i, o := range q.Options {
		fmt.Fprintf(&text, "\n<b>%s</b>", telegramHTML(o.Label, 120))
		if o.Description != "" {
			text.WriteString(": " + telegramHTML(o.Description, 300))
		}
		label := o.Label
		if q.MultiSelect {
			label = map[bool]string{true: "☑️ ", false: "⬜️ "}[c.picked[o.Label]] + label
		}
		buttons = append(buttons, button{truncate(label, 60), data("o" + strconv.Itoa(i))})
	}
	if q.MultiSelect {
		buttons = append(buttons, button{"➡️ Send my choice", data("send")})
	}
	text.WriteString("\n\n<i>Or reply to this message with your own answer.</i>")
	return text.String(), buttons
}

func (c *conversation) describeTool() string {
	var in struct {
		Command     string `json:"command"`
		Description string `json:"description"`
		FilePath    string `json:"file_path"`
		URL         string `json:"url"`
		Plan        string `json:"plan"`
	}
	_ = json.Unmarshal(c.req.ToolInput, &in) // unknown input: shown as it is, below
	if c.req.ToolName == "ExitPlanMode" {
		return "Claude has a plan:\n\n" + markdownHTML(in.Plan, 2500)
	}
	who := "Claude"
	if c.req.AgentType != "" {
		who = "The agent " + telegramHTML(c.req.AgentType, 60)
	}
	text := who + " wants to use <b>" + telegramHTML(c.req.ToolName, 100) + "</b>"
	if in.Description != "" {
		text += "\n" + telegramHTML(in.Description, 400)
	}
	// Show the complete input when the short form could hide something.
	detail := in.Command
	if detail == "" {
		detail = in.FilePath
	}
	if detail == "" {
		detail = in.URL
	}
	if detail == "" {
		detail = string(c.req.ToolInput)
	}
	if len([]rune(detail)) > 1800 {
		text += "\n⚠️ This is long. The end is not shown here."
	}
	return text + "\n<pre>" + telegramHTML(detail, 1800) + "</pre>"
}

// suggestionLabel names one of Claude's "always allow" choices.
func suggestionLabel(raw json.RawMessage) string {
	var s struct {
		Type        string `json:"type"`
		Behavior    string `json:"behavior"`
		Mode        string `json:"mode"`
		Destination string `json:"destination"`
		Rules       []struct {
			ToolName    string `json:"toolName"`
			RuleContent string `json:"ruleContent"`
		} `json:"rules"`
		Directories []string `json:"directories"`
	}
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	when := "always"
	if s.Destination == "session" {
		when = "in this chat"
	}
	switch s.Type {
	case "addRules":
		if s.Behavior != "allow" || len(s.Rules) == 0 {
			return ""
		}
		names := []string{}
		for _, r := range s.Rules {
			name := r.ToolName
			if r.RuleContent != "" {
				name = r.RuleContent
			}
			names = append(names, name)
		}
		return "✅ Allow " + when + ": " + strings.Join(names, ", ")
	case "addDirectories":
		return "✅ Allow folder " + when + ": " + strings.Join(s.Directories, ", ")
	case "setMode":
		if s.Mode == "acceptEdits" {
			return "✅ Allow, and accept edits " + when
		}
		return "✅ Allow, and use mode “" + s.Mode + "” " + when
	}
	return ""
}

// tap handles a button. It returns the hook output when the request is decided.
func (c *conversation) tap(data string) []byte {
	parts := strings.Split(data, ":")
	if len(parts) != 3 || parts[0] != c.id || parts[1] != strconv.Itoa(c.current) {
		return nil // a button of an older step
	}
	action := parts[2]
	if len(c.questions) == 0 {
		switch {
		case action == "allow":
			c.result = "✅ Allowed"
			return c.allow(nil)
		case action == "deny":
			c.result = "✖️ Denied"
			return deny("The user denied this from Telegram.")
		case strings.HasPrefix(action, "s"):
			i, err := strconv.Atoi(action[1:])
			if err == nil && i >= 0 && i < len(c.req.Suggestions) {
				c.result = suggestionLabel(c.req.Suggestions[i])
				return c.allow([]json.RawMessage{c.req.Suggestions[i]})
			}
		}
		return nil
	}

	q := c.questions[c.current]
	if action == "send" {
		labels := []string{}
		for _, o := range q.Options {
			if c.picked[o.Label] {
				labels = append(labels, o.Label)
			}
		}
		if len(labels) == 0 {
			return nil
		}
		return c.answer(strings.Join(labels, ", "))
	}
	i, err := strconv.Atoi(strings.TrimPrefix(action, "o"))
	if err != nil || i < 0 || i >= len(q.Options) {
		return nil
	}
	label := q.Options[i].Label
	if q.MultiSelect {
		c.picked[label] = !c.picked[label]
		return nil
	}
	return c.answer(label)
}

// reply handles a text answer.
func (c *conversation) reply(text string) []byte {
	if text = strings.TrimSpace(text); text == "" {
		return nil
	}
	if len(c.questions) > 0 {
		return c.answer(text)
	}
	c.result = "✏️ You replied: " + text
	return deny("The user did not allow this and says: " + text)
}

func (c *conversation) answer(text string) []byte {
	c.answers[c.questions[c.current].Question] = text
	if c.current+1 < len(c.questions) {
		c.current++
		c.picked = map[string]bool{}
		return nil
	}
	lines := []string{}
	for _, q := range c.questions {
		lines = append(lines, "✅ "+c.answers[q.Question])
	}
	c.result = strings.Join(slices.Compact(lines), "\n")
	return c.allow(nil)
}

func (c *conversation) allow(permissions []json.RawMessage) []byte {
	decision := map[string]any{"behavior": "allow"}
	if len(permissions) > 0 {
		decision["updatedPermissions"] = permissions
	}
	if len(c.questions) > 0 {
		var input map[string]any
		if json.Unmarshal(c.req.ToolInput, &input) != nil {
			return nil
		}
		input["answers"] = c.answers
		decision["updatedInput"] = input
	} else if c.req.ToolName == "ExitPlanMode" {
		decision["updatedInput"] = c.req.ToolInput
	}
	return hookOutput(decision)
}

func deny(message string) []byte {
	return hookOutput(map[string]any{"behavior": "deny", "message": message})
}

func hookOutput(decision map[string]any) []byte {
	out, err := json.Marshal(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": hookEvent, "decision": decision,
	}})
	if err != nil {
		return nil
	}
	return out
}
