package tools

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/output"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/env"
	"github.com/Pi-in-Go/PiG/internal/jsnumber"
)

// Ports packages/durable/src/tools/bash.ts.

const maxTimeoutSeconds = 2_147_483_647 / 1000.0

const bashParameters = `{"type":"object","properties":{"command":{"type":"string","description":"Bash command to execute"},"timeout":{"type":"number","description":"Timeout in seconds (optional, no default timeout)"}},"required":["command"]}`

// BashToolInput is the arguments of the bash tool.
type BashToolInput struct {
	Command string `json:"command"`
	// Timeout is in seconds; nil has no timeout.
	Timeout *float64 `json:"timeout,omitempty"`
}

// BashExecution is the command a bash call is about to run; BashPrepare may
// change any of it.
type BashExecution struct {
	Command    string
	Cwd        string
	Env        map[string]string
	InheritEnv bool
}

// BashPrepare adjusts a bash execution before it runs, with the call's api. An
// error fails the call.
type BashPrepare func(ctx context.Context, execution *BashExecution, api durable.ToolExecutionApi) error

// ShellOutputOptions bounds the output a shell call returns to the model, as its retained tail; past either, the whole
// output is spilled to a file, from which a call another tool makes gets more (programOutputBytes).
type ShellOutputOptions struct {
	// MaxLines defaults to DEFAULT_MAX_LINES.
	MaxLines *int
	// MaxBytes defaults to DEFAULT_MAX_BYTES.
	MaxBytes *int
}

// BashToolOptions configure the bash tool.
type BashToolOptions struct {
	ShellOutputOptions
	// CommandPrefix is prepended, with a newline, to every command.
	CommandPrefix string
	Prepare       BashPrepare
}

type shellLimits struct {
	maxLines int
	maxBytes int
}

func resolveShellLimits(options ShellOutputOptions) shellLimits {
	limits := shellLimits{maxLines: durable.DEFAULT_MAX_LINES, maxBytes: durable.DEFAULT_MAX_BYTES}
	if options.MaxLines != nil {
		limits.maxLines = *options.MaxLines
	}
	if options.MaxBytes != nil {
		limits.maxBytes = *options.MaxBytes
	}
	return limits
}

func shellOutputLine(limits shellLimits) string {
	return fmt.Sprintf("The output you see is truncated to last %d lines or %s (whichever is hit first). If truncated, full output is saved to a temp file.", limits.maxLines, durable.FormatLimit(limits.maxBytes))
}

func validateTimeout(timeout *float64) error {
	if timeout == nil {
		return nil
	}
	if math.IsNaN(*timeout) || math.IsInf(*timeout, 0) || *timeout <= 0 {
		return errors.New("Invalid timeout: must be a finite number of seconds")
	}
	if *timeout > maxTimeoutSeconds {
		return fmt.Errorf("Invalid timeout: maximum is %s seconds", jsnumber.String(maxTimeoutSeconds))
	}
	return nil
}

// prepareExecution is the execution of one call: the command with its prefix, in the environment's working directory,
// then Prepare.
//
// Ports packages/durable/src/tools/bash.ts (prepareExecution).
func prepareExecution(ctx context.Context, command, commandPrefix string, prepare BashPrepare, api durable.ToolExecutionApi) (BashExecution, error) {
	executionEnv, err := requireEnv(api)
	if err != nil {
		return BashExecution{}, err
	}
	execution := BashExecution{Command: command, Cwd: executionEnv.Cwd(), Env: map[string]string{}, InheritEnv: true}
	if commandPrefix != "" {
		execution.Command = commandPrefix + "\n" + command
	}
	if prepare != nil {
		if err := prepare(ctx, &execution, api); err != nil {
			return BashExecution{}, err
		}
	}
	return execution, nil
}

// CreateBashTool creates the bash tool. It runs a command through the
// environment's shell. Its output streams to api.Output, where the Harness keeps
// the tail within the default limits; the result content is that retained
// output. The retained window goes to the environment, which may omit output
// outside it and report how much it omitted, so dropped counts stay exact.
// Output beyond the limits is spilled to a file whose path is reported as a
// diagnostic. A nonzero exit or timeout returns an error, which makes an error
// result that still carries the output and diagnostics.
func CreateBashTool(options *BashToolOptions) *durable.ToolRegistration {
	if options == nil {
		options = &BashToolOptions{}
	}
	limits := resolveShellLimits(options.ShellOutputOptions)
	maxLines, maxBytes := limits.maxLines, limits.maxBytes
	description := fmt.Sprintf("Execute a bash command in the current working directory. Returns combined stdout and stderr. %s Optionally provide a timeout in seconds.", shellOutputLine(limits))
	return &durable.ToolRegistration{
		ToolSchema:             toolSchema("bash", description, bashParameters),
		StructuredOutputSchema: shellStructuredOutputSchema(),
		OutputLimits:           &durable.ToolOutputLimits{MaxLines: &maxLines, MaxBytes: &maxBytes, Retain: durable.RetainTail},
		Execute: func(ctx context.Context, args any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
			input, err := durable.FromJsonValue[BashToolInput](args)
			if err != nil {
				return durable.ToolExecutionResult{}, err
			}
			if err := validateTimeout(input.Timeout); err != nil {
				return durable.ToolExecutionResult{}, err
			}
			execution, err := prepareExecution(ctx, input.Command, options.CommandPrefix, options.Prepare, api)
			if err != nil {
				return durable.ToolExecutionResult{}, err
			}
			return runCommand(ctx, []any{execution.Command}, execution, input.Timeout, limits, api)
		},
	}
}

// runCommand runs each command form in turn until one starts, streaming output to api.Output within the retained window,
// and turns the result into the tool's outcome: a spill diagnostic, an error result for a nonzero exit, and an error for
// a failure such as a timeout. The structured output has the output for programs (programOutput) and the exit code.
//
// Ports packages/durable/src/tools/bash.ts (runCommand).
func runCommand(ctx context.Context, commands []any, execution BashExecution, timeout *float64, limits shellLimits, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
	executionEnv, err := requireEnv(api)
	if err != nil {
		return durable.ToolExecutionResult{}, err
	}
	// upstream: bash.ts runCommand throws when no command form ran (an empty `programs` list).
	if len(commands) == 0 {
		return durable.ToolExecutionResult{}, errors.New("No command to run")
	}
	var result env.ShellExecResult
	var execErr error
	var executionErr *env.ExecutionError
	var failedWithExecutionError bool
	for _, command := range commands {
		result, execErr = executionEnv.Exec(ctx, command, &env.ShellExecOptions{
			Cwd:        execution.Cwd,
			Env:        execution.Env,
			InheritEnv: &execution.InheritEnv,
			Timeout:    timeout,
			OnOutput: func(_ context.Context, text string, info env.ShellOutputInfo) {
				if info.Skipped != nil {
					api.Output(text, *info.Skipped)
					return
				}
				api.Output(text)
			},
			Spill: &env.ShellSpillOptions{AfterBytes: int64(limits.maxBytes), AfterLines: int64(limits.maxLines)},
			// An environment may then omit output outside the retained tail and report the omission.
			Window: api.OutputWindow(),
		})
		executionErr, failedWithExecutionError = errors.AsType[*env.ExecutionError](execErr)
		if execErr == nil || !failedWithExecutionError || executionErr.Code != env.ExecutionErrorSpawnError {
			break
		}
	}
	spillPath := result.SpillPath
	if failedWithExecutionError {
		spillPath = executionErr.SpillPath
	}
	if spillPath != "" {
		api.Diagnostic(durable.ToolDiagnostic{Severity: durable.SeverityInfo, Code: "full_output", Message: "Full output: " + spillPath})
	}
	if execErr != nil {
		return durable.ToolExecutionResult{}, bashFailure(ctx, execErr, executionErr, timeout)
	}
	outText, truncated, err := programOutput(ctx, executionEnv, spillPath, api)
	if err != nil {
		return durable.ToolExecutionResult{}, err
	}
	structured := delta.JsonObjectOf("output", outText, "truncated", truncated)
	if spillPath != "" {
		structured.Set("fullOutputPath", spillPath)
	}
	structured.Set("exitCode", float64(result.ExitCode))
	out := durable.ToolExecutionResult{StructuredOutput: structured, HasStructuredOutput: true}
	if result.ExitCode != 0 {
		isError := true
		out.IsError = &isError
		out.Diagnostics = []durable.ToolDiagnostic{{Severity: durable.SeverityError, Code: "exit_code", Message: fmt.Sprintf("Command exited with code %d", result.ExitCode)}}
	}
	return out, nil
}

// programOutputBytes is the most bytes of the spill file a program gets; more when the model's limit is higher, so it
// never gets less.
const programOutputBytes = 1024 * 1024

// programOutput returns the output for structuredOutput: the retained tail, or, when that dropped something and another
// tool made the call, what the spill file holds.
func programOutput(ctx context.Context, executionEnv env.ExecutionEnv, spillPath string, api durable.ToolExecutionApi) (string, bool, error) {
	retained, truncated := api.RetainedOutput()
	window := api.OutputWindow()
	if !truncated || spillPath == "" || api.Caller() == durable.CallerModel || window == nil {
		return retained, truncated, nil
	}
	maxBytes := max(programOutputBytes, window.MaxBytes)
	spilled, spilledTruncated, ok := readSpill(ctx, executionEnv, spillPath, maxBytes)
	// An abort fails the read too; it ends the call, which must not reach afterTool as a success.
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if ok {
		return spilled, spilledTruncated, nil
	}
	return retained, truncated, nil
}

// readSpill reads the spilled output, sanitized like the retained one: whole within maxBytes, else its first and last
// halves of that around a marker. Returns ok=false when the file cannot be read, or not all that is asked of it.
func readSpill(ctx context.Context, executionEnv env.ExecutionEnv, path string, maxBytes int) (string, bool, bool) {
	reader, err := executionEnv.OpenBinaryReader(ctx, path, nil)
	if err != nil {
		return "", false, false
	}
	defer func() { _ = reader.Close(ctx) }()
	info, err := reader.Info(ctx)
	if err != nil {
		return "", false, false
	}
	size := info.Size
	if size <= int64(maxBytes) {
		whole, ok := readAllExact(ctx, reader, 0, size)
		if !ok {
			return "", false, false
		}
		return output.SanitizeOutput(decodeText(whole)), false, true
	}
	//portlint:allow numbers intentional integer half of byte budget (Math.floor(maxBytes / 2))
	half := int64(maxBytes / 2)
	head, ok := readAllExact(ctx, reader, 0, half)
	if !ok {
		return "", false, false
	}
	tail, ok := readAllExact(ctx, reader, size-half, half)
	if !ok {
		return "", false, false
	}
	// A character cut by the tail's start: at most three continuation bytes, though output that is not UTF-8 may have
	// any number in a row. The head's decoder holds back the one its end cuts, which omitted leaves uncounted.
	start := 0
	for start < 3 && start < len(tail) && (tail[start]&0xc0) == 0x80 {
		start++
	}
	var headDecoder env.StreamDecoder
	first := output.SanitizeOutput(headDecoder.Decode(head))
	tailDecoder := env.NewRangeDecoder()
	last := output.SanitizeOutput(tailDecoder.Decode(tail[start:]) + tailDecoder.Flush())
	omitted := size - 2*half + int64(start)
	return fmt.Sprintf("%s\n\n[... %d bytes omitted ...]\n\n%s", first, omitted, last), true, true
}

func readAllExact(ctx context.Context, reader env.BinaryReader, offset, length int64) ([]byte, bool) {
	data, err := reader.Read(ctx, offset, length)
	if err != nil || int64(len(data)) != length {
		return nil, false
	}
	return data, true
}

// timeoutMessage formats a timeout's message. When the shell had exited before the deadline, it gives the shell's exit
// code, so a command that finished and failed is not taken for a slow one: only background processes kept writing to its
// output (pi #11613).
func timeoutMessage(timeout *float64, exited *env.ExecutionExited) string {
	seconds := "undefined"
	if timeout != nil {
		seconds = jsnumber.String(*timeout)
	}
	timedOut := fmt.Sprintf("Command timed out after %s seconds", seconds)
	if exited == nil {
		return timedOut
	}
	afterSeconds := math.Round(exited.AfterMs/100) / 10
	return fmt.Sprintf("%s. The shell exited with code %d after %s seconds, but background processes it started kept writing output until the timeout.", timedOut, exited.ExitCode, jsnumber.String(afterSeconds))
}

// bashFailure is the error a failed command reports: the execution error itself
// when the call was aborted, otherwise a message about the timeout or abort.
func bashFailure(ctx context.Context, execErr error, executionErr *env.ExecutionError, timeout *float64) error {
	if executionErr == nil {
		return execErr
	}
	switch {
	case executionErr.Code == env.ExecutionErrorAborted && ctx.Err() != nil:
		return execErr
	case executionErr.Code == env.ExecutionErrorTimeout:
		return errors.New(timeoutMessage(timeout, executionErr.Exited))
	case executionErr.Code == env.ExecutionErrorAborted:
		return errors.New("Command aborted")
	}
	return execErr
}

const powershellParameters = `{"type":"object","properties":{"command":{"type":"string","description":"PowerShell command to execute"},"timeout":{"type":"number","description":"Timeout in seconds (optional, no default timeout)"}},"required":["command"]}`

// PowerShellToolInput is the arguments of the powershell tool.
type PowerShellToolInput = BashToolInput

// PowerShellToolOptions configure the powershell tool.
type PowerShellToolOptions struct {
	ShellOutputOptions
	// CommandPrefix is prepended, with a newline, to every command.
	CommandPrefix string
	Prepare       BashPrepare
	// Programs are the PowerShell programs to try in order; the default is pwsh, then powershell. A program that cannot
	// start is skipped.
	Programs []string
}

// utf8Output makes the output UTF-8 whatever the console's code page, as the coding agent's powershell tool does.
const utf8Output = "try { [Console]::OutputEncoding=[System.Text.Encoding]::UTF8 } catch {}"

var powershellArgs = []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command"}

// CreatePowerShellTool creates the powershell tool. It runs a PowerShell command like the bash tool, but through
// PowerShell instead of the environment's shell: pwsh (PowerShell 7), else Windows PowerShell, started directly with the
// command as an argument, so no other shell parses it. PowerShell 7 telemetry is off unless Prepare set
// POWERSHELL_TELEMETRY_OPTOUT.
//
// Ports packages/durable/src/tools/bash.ts (createPowerShellTool).
func CreatePowerShellTool(options *PowerShellToolOptions) *durable.ToolRegistration {
	if options == nil {
		options = &PowerShellToolOptions{}
	}
	programs := options.Programs
	if programs == nil {
		programs = []string{"pwsh", "powershell"}
	}
	limits := resolveShellLimits(options.ShellOutputOptions)
	maxLines, maxBytes := limits.maxLines, limits.maxBytes
	description := fmt.Sprintf("Execute a PowerShell command in the current working directory. Returns combined stdout and stderr. %s Optionally provide a timeout in seconds.", shellOutputLine(limits))
	return &durable.ToolRegistration{
		ToolSchema:             toolSchema("powershell", description, powershellParameters),
		StructuredOutputSchema: shellStructuredOutputSchema(),
		OutputLimits:           &durable.ToolOutputLimits{MaxLines: &maxLines, MaxBytes: &maxBytes, Retain: durable.RetainTail},
		Execute: func(ctx context.Context, args any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
			input, err := durable.FromJsonValue[PowerShellToolInput](args)
			if err != nil {
				return durable.ToolExecutionResult{}, err
			}
			if err := validateTimeout(input.Timeout); err != nil {
				return durable.ToolExecutionResult{}, err
			}
			execution, err := prepareExecution(ctx, input.Command, options.CommandPrefix, options.Prepare, api)
			if err != nil {
				return durable.ToolExecutionResult{}, err
			}
			script := utf8Output + "\n" + execution.Command
			commands := make([]any, len(programs))
			for i, program := range programs {
				commands[i] = append(append([]string{program}, powershellArgs...), script)
			}
			// pwsh spends ~25 ms of every start on telemetry, and this starts one per command.
			execEnv := make(map[string]string, len(execution.Env)+1)
			execEnv["POWERSHELL_TELEMETRY_OPTOUT"] = "1"
			maps.Copy(execEnv, execution.Env)
			execution.Env = execEnv
			return runCommand(ctx, commands, execution, input.Timeout, limits, api)
		},
	}
}

// shellStructuredOutputSchema is what a program that calls bash or powershell receives (bash.ts shellStructuredOutputSchema).
func shellStructuredOutputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"output":         map[string]any{"type": "string", "description": "Combined stdout and stderr, whole up to 1 MiB (or the tool's own byte limit, when higher). Longer output keeps its start and end around an omission marker; when the full output's file cannot be read, only its end."},
			"truncated":      map[string]any{"type": "boolean", "description": "Whether `output` omits part of the command's output"},
			"fullOutputPath": map[string]any{"type": "string", "description": "File with the complete output, when it was spilled"},
			"exitCode":       map[string]any{"type": "number"},
		},
		"required": []any{"output", "truncated", "exitCode"},
	}
}
