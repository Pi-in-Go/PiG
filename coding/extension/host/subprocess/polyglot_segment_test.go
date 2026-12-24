package subprocess

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/testenv"
	"github.com/Pi-in-Go/PiG/internal/toolchain"
)

// Exercise the same dialog cancellation, error prefix, state, stream mutation
// and retained-generation checks as the packed Go SDK. Each factory also calls
// the host before registration, while later routes may not have connected yet.
func TestPolyglotCellSegment(t *testing.T) {
	for _, tc := range []struct {
		language, tool string
		factory        func(*testing.T, string) ExtConfig
	}{
		{"rust", "cargo", rustSegmentFactory},
		{"python", toolchain.PythonExecutable(runtime.GOOS, exec.LookPath), pythonSegmentFactory},
		{"lisp", toolchain.SBCLExecutable(runtime.GOOS, exec.LookPath), lispSegmentFactory},
	} {
		t.Run(tc.language, func(t *testing.T) {
			testenv.RequireSubprocess(t, tc.language)
			if _, err := exec.LookPath(tc.tool); err != nil {
				t.Skip(err)
			}
			if tc.language == "lisp" {
				withLispHooks(t, true)
			}
			var configs []ExtConfig
			for _, name := range []string{"a", "b", "c"} {
				configs = append(configs, tc.factory(t, name))
			}
			testNativeCellSegment(t, configs)
		})
	}
}

func rustSegmentFactory(t *testing.T, name string) ExtConfig {
	t.Helper()
	dir := t.TempDir()
	crate := "segment_" + name
	write(t, filepath.Join(dir, "Cargo.toml"), fmt.Sprintf(`[package]
name = %q
version = "0.1.0"
edition = "2024"
[dependencies]
pig-sdk = { path = %q }
serde_json = "1"
`, crate, filepath.ToSlash(filepath.Join(findModuleRoot(t), "extensions", "sdk-rs"))))
	write(t, filepath.Join(dir, "src", "lib.rs"), fmt.Sprintf(`use pig_sdk::Extension;
use serde_json::json;
use std::sync::{Arc, Mutex};

pub fn new_extension() -> Extension {
    let name = pig_sdk::strip_frontmatter(%q).unwrap();
    let mut ext = Extension::new(name.clone());
    let stream = Arc::new(Mutex::new(String::new()));
    let latest = stream.clone();
    ext.on_event("message_update", move |_, data| {
        let text = &mut data["message"]["content"][0]["text"];
        *latest.lock().unwrap() = text.as_str().unwrap().to_string();
        *text = json!("private");
        None
    });
    ext.on_event_result("input", move |ctx, data| {
        let text = data["text"].as_str().unwrap();
        if name == "b" {
            if text == "fail:a/v/ab" { return Err("middle failed".into()); }
            if text == "x:a//ab" { let _ = ctx.input("cancel", ""); }
        }
        Ok(Some(json!({"action":"transform", "text":format!("{text}:{name}/{}/{}", ctx.session_name(), stream.lock().unwrap())})))
    });
    ext
}
`, name))
	return packedRustFactoryConfig(name, dir, crate, name)
}

func pythonSegmentFactory(t *testing.T, name string) ExtConfig {
	t.Helper()
	dir := t.TempDir()
	module := "segment_" + name
	write(t, filepath.Join(dir, module+".py"), fmt.Sprintf(`import pig_sdk

def new_extension() -> pig_sdk.Extension:
    name = pig_sdk.strip_frontmatter(%q)
    ext = pig_sdk.Extension(name)
    stream = ""
    def update(ctx, data):
        nonlocal stream
        block = data["message"]["content"][0]
        stream = block["text"]
        block["text"] = "private"
    def transform(ctx, data):
        text = data["text"]
        if name == "b":
            if text == "fail:a/v/ab":
                raise ValueError("middle failed")
            if text == "x:a//ab":
                ctx.input("cancel")
        return {"action":"transform", "text":f"{text}:{name}/{ctx.session_name}/{stream}"}
    ext.on_event("message_update", update)
    ext.on_event("input", transform)
    return ext
`, name))
	return packedPythonFactoryConfig(name, dir, module, name)
}

func lispSegmentFactory(t *testing.T, name string) ExtConfig {
	t.Helper()
	dir := t.TempDir()
	pkg := "segment_" + name
	write(t, filepath.Join(dir, pkg+".lisp"), fmt.Sprintf(`(defpackage %[1]q (:use "CL"))
(in-package %[1]q)
(defun new-extension ()
  (let* ((name (pig:strip-frontmatter %[2]q)) (ext (pig:make-extension name)) (latest ""))
    (pig:on ext "message_update"
      (lambda (ctx data)
        (declare (ignore ctx))
        (let ((block (aref (pig:jget (pig:jget data "message") "content") 0)))
          (setf latest (pig:jget block "text") (gethash "text" block) "private"))
        nil))
    (pig:on ext "input"
      (lambda (ctx data)
        (let ((text (pig:jget data "text")))
          (when (equal name "b")
            (when (equal text "fail:a/v/ab") (error "middle failed"))
            (when (equal text "x:a//ab") (pig:ctx-input ctx "cancel")))
          (pig:obj "action" "transform" "text" (format nil "~A:~A/~A/~A" text name (pig:ctx-session-name ctx) latest)))))
    ext))
`, pkg, name))
	return ExtConfig{Name: name, Source: dir, Enabled: true, RuntimeKind: "subprocess", RuntimeLanguage: "lisp", EntrypointKind: "factory", Package: pkg, Factory: "new-extension", ContentHash: name}
}
