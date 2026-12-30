package tools

import (
	"context"
	"errors"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/durable"
)

// Ports packages/durable/src/tools/write.ts.

const writeParameters = `{"type":"object","properties":{"path":{"type":"string","description":"Path to the file to write (relative or absolute)"},"content":{"type":"string","description":"Content to write to the file"}},"required":["path","content"]}`

// WriteToolInput is the arguments of the write tool.
type WriteToolInput struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// CreateWriteTool creates the write tool: it writes a file, creating it and its
// parent directories.
func CreateWriteTool() *durable.ToolRegistration {
	return &durable.ToolRegistration{
		ToolSchema: toolSchema("write", "Write content to a file. Creates the file if it doesn't exist, overwrites if it does. Automatically creates parent directories.", writeParameters),
		// A caller listing its calls (code mode) keeps the file, which its cut arguments may lose behind the content.
		Subject: pathSubject,
		Execute: executeWrite,
	}
}

func pathSubject(args any, _ *durable.ToolOutcome) (durable.JsonObject, error) {
	switch typed := args.(type) {
	case map[string]any:
		return delta.JsonObjectOf("path", typed["path"]), nil
	case durable.JsonObject:
		return delta.JsonObjectOf("path", typed.Value("path")), nil
	default:
		return delta.JsonObjectOf(), nil
	}
}

func executeWrite(ctx context.Context, args any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
	input, err := durable.FromJsonValue[WriteToolInput](args)
	if err != nil {
		return durable.ToolExecutionResult{}, err
	}
	executionEnv, err := requireEnv(api)
	if err != nil {
		return durable.ToolExecutionResult{}, err
	}
	absolutePath, err := resolveWriteToolPath(ctx, executionEnv, input.Path)
	if err != nil {
		return durable.ToolExecutionResult{}, err
	}
	return withFileMutationQueue(ctx, executionEnv, absolutePath, func() (durable.ToolExecutionResult, error) {
		if ctx.Err() != nil {
			return durable.ToolExecutionResult{}, errors.New("Operation aborted")
		}
		if err := executionEnv.WriteFile(ctx, absolutePath, input.Content); err != nil {
			return durable.ToolExecutionResult{}, err
		}
		if ctx.Err() != nil {
			return durable.ToolExecutionResult{}, errors.New("Operation aborted")
		}
		return durable.ToolExecutionResult{Output: []ai.ToolResultMessageContent{ai.TextContent{Text: "Successfully wrote to " + input.Path}}}, nil
	})
}
