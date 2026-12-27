// Package tools is the coding tools of pi-durable: read, write, edit and bash
// over an execution environment. Nothing installs them automatically.
//
// Ports packages/durable/src/tools/index.ts.
package tools

import "github.com/Pi-in-Go/PiG/durable"

// CreateCodingTools is the coding-tools extension: read, write, edit, and bash; nothing installs it automatically.
// CreatePowerShellTool adds powershell. options.Images prepares the images read returns (see ReadToolOptions);
// options.MaxLines and options.MaxBytes bound what read returns and what the model sees of bash (the defaults without them).
func CreateCodingTools(options *ReadToolOptions) *durable.Extension {
	var bashOptions *BashToolOptions
	if options != nil && (options.MaxLines != nil || options.MaxBytes != nil) {
		bashOptions = &BashToolOptions{
			ShellOutputOptions: ShellOutputOptions{MaxLines: options.MaxLines, MaxBytes: options.MaxBytes},
		}
	}
	return &durable.Extension{
		Name:  "coding-tools",
		Tools: []*durable.ToolRegistration{CreateReadTool(options), CreateWriteTool(), CreateEditTool(), CreateBashTool(bashOptions)},
	}
}

// CodingTools is CreateCodingTools without an image processor.
var CodingTools = CreateCodingTools(nil)
