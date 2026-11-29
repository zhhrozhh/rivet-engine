// Package claudecli adapts a local Claude CLI subscription to Go-owned tool dispatch.
package claudecli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	engine "github.com/zhhrozhh/rivet-engine"
)

type Client struct {
	Model, Directory string
	session          string
}

func (c *Client) Step(ctx context.Context, prompt string, tools []engine.Tool, results []engine.Result) (engine.ModelStep, error) {
	var step engine.ModelStep
	if len(tools) > 0 {
		if results != nil {
			b, err := json.Marshal(results)
			if err != nil {
				return step, err
			}
			prompt = "Tool results: " + string(b)
		} else {
			b, err := json.Marshal(tools)
			if err != nil {
				return step, err
			}
			prompt += "\nAvailable functions: " + string(b)
		}
		prompt += "\nRespond with a single JSON object: {\"calls\":[{\"name\":\"function\",\"args\":{}}]} or {\"text\":\"final answer\"}."
	}
	for attempt := 0; attempt < 5; attempt++ {
		args := []string{"-p", "--output-format", "json", "--tools", "", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`, "--setting-sources", ""}
		if c.Model != "" {
			args = append(args, "--model", c.Model)
		}
		if c.session != "" {
			args = append(args, "--resume", c.session)
		}
		cmd := exec.CommandContext(ctx, "claude", args...)
		cmd.Dir = c.Directory
		cmd.Stdin = strings.NewReader(prompt)
		b, err := cmd.Output()
		var r struct {
			Result  string
			Session string `json:"session_id"`
			IsError bool   `json:"is_error"`
		}
		if err != nil || json.Unmarshal(b, &r) != nil || r.IsError || r.Session == "" {
			if ctx.Err() != nil {
				return step, ctx.Err()
			}
			return step, fmt.Errorf("Claude CLI failed or returned invalid session response (process error: %v)", err)
		}
		c.session = r.Session
		if len(tools) == 0 {
			return engine.ModelStep{Text: r.Result}, nil
		}
		step = engine.ModelStep{}
		err = json.Unmarshal([]byte(engine.JSONText(r.Result)), &step)
		if err == nil && (step.Text != "" || len(step.Calls) > 0) {
			return step, nil
		}
		if err == nil {
			err = errors.New("empty decision")
		}
		prompt = "Invalid decision: " + err.Error() + ". No calls executed. Resend the entire decision as JSON."
	}
	return step, errors.New("Claude CLI returned five invalid decisions")
}
