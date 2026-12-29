package durable

import (
	"encoding/json"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/internal/jsstring"
)

// nestedResultWire is NestedToolExecutionResult's JSON: taskId, structuredOutput, isError, details, diagnostics, usage,
// durationMs, each optional member absent when unset (tool.ts nestedResult, strict JSON without undefined members).
type nestedResultWire struct {
	TaskId           TaskId           `json:"taskId"`
	StructuredOutput *JsonValue       `json:"structuredOutput,omitempty"`
	Structured       bool             `json:"structured,omitempty"`
	IsError          bool             `json:"isError"`
	Details          *JsonValue       `json:"details,omitempty"`
	Diagnostics      []ToolDiagnostic `json:"diagnostics"`
	Usage            *ai.Usage        `json:"usage,omitempty"`
	DurationMs       *int64           `json:"durationMs,omitempty"`
	Subject          JsonObject       `json:"subject,omitempty"`
}

// MarshalJSON writes the members in declaration order, leaving out the absent ones.
func (result NestedToolExecutionResult) MarshalJSON() ([]byte, error) {
	wire := nestedResultWire{TaskId: result.TaskId, Structured: result.Structured, IsError: result.IsError, Diagnostics: result.Diagnostics, Usage: result.Usage, DurationMs: result.DurationMs, Subject: result.Subject}
	if wire.Diagnostics == nil {
		wire.Diagnostics = []ToolDiagnostic{}
	}
	if result.HasStructuredOutput {
		wire.StructuredOutput = &result.StructuredOutput
	}
	if result.HasDetails {
		wire.Details = &result.Details
	}
	return jsstring.MarshalKeepingSurrogates(wire) //perf:ok once per nested tool call result encoded; the members a result lacks are left out, so the Marshaler encodes its wire struct
}

// UnmarshalJSON reads a result written by MarshalJSON; a present null member is a value.
func (result *NestedToolExecutionResult) UnmarshalJSON(data []byte) error {
	var wire struct {
		TaskId           TaskId           `json:"taskId"`
		StructuredOutput json.RawMessage  `json:"structuredOutput"`
		Structured       bool             `json:"structured"`
		IsError          bool             `json:"isError"`
		Details          json.RawMessage  `json:"details"`
		Diagnostics      []ToolDiagnostic `json:"diagnostics"`
		Usage            *ai.Usage        `json:"usage"`
		DurationMs       *int64           `json:"durationMs"`
		Subject          json.RawMessage  `json:"subject"`
	}
	if err := jsstring.UnmarshalKeepingSurrogates(data, &wire); err != nil {
		return err
	}
	*result = NestedToolExecutionResult{TaskId: wire.TaskId, Structured: wire.Structured, IsError: wire.IsError, Diagnostics: wire.Diagnostics, Usage: wire.Usage, DurationMs: wire.DurationMs}
	if wire.Subject != nil {
		value, err := decodeJsonValue(wire.Subject)
		if err != nil {
			return err
		}
		if obj, ok := value.(JsonObject); ok {
			result.Subject = obj
		}
	}
	if wire.StructuredOutput != nil {
		value, err := decodeJsonValue(wire.StructuredOutput)
		if err != nil {
			return err
		}
		result.StructuredOutput, result.HasStructuredOutput = value, true
	}
	if wire.Details != nil {
		value, err := decodeJsonValue(wire.Details)
		if err != nil {
			return err
		}
		result.Details, result.HasDetails = value, true
	}
	return nil
}

func decodeJsonValue(raw json.RawMessage) (JsonValue, error) {
	return decodeJsonText(raw)
}
