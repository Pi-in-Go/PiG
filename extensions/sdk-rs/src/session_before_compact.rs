//! Pi's `session_before_compact` event for a Rust handler with lazy, paged `branchEntries`.

use crate::context::{CompactionBranchState, Context};
use serde_json::{Map, Value};
use std::io;
use std::sync::Arc;

/// What a `session_before_compact` handler registered with
/// [`crate::Extension::on_session_before_compact`] receives.
///
/// Handlers that inspect only `preparation` never fetch `branchEntries` from the host;
/// calling [`SessionBeforeCompactEvent::branch_entries`] or
/// [`SessionBeforeCompactEvent::snapshot`] pages them from the host in bounded frames
/// and caches the result for the rest of the dispatch.
pub struct SessionBeforeCompactEvent {
    ctx: Context,
    payload: Value,
    state: Arc<CompactionBranchState>,
}

impl SessionBeforeCompactEvent {
    pub(crate) fn new(
        ctx: &Context,
        mut payload: Value,
        state: Arc<CompactionBranchState>,
    ) -> Self {
        if let Some(object) = payload.as_object_mut() {
            object.remove("_pigBranchEntriesToken");
            object.remove("branchEntries");
        }
        Self {
            ctx: ctx.clone(),
            payload,
            state,
        }
    }

    /// The event fields sent eagerly (`type`, `preparation`, `customInstructions`, `reason`, `willRetry`),
    /// without `branchEntries`.
    pub fn payload(&self) -> &Value {
        &self.payload
    }

    /// Pi's `event.preparation`.
    pub fn preparation(&self) -> Option<&Value> {
        self.payload.get("preparation")
    }

    /// Pi's `event.branchEntries`, fetched in bounded pages on first read and cached.
    pub fn branch_entries(&self) -> io::Result<Vec<Value>> {
        self.state.get(&self.ctx)
    }

    /// The full event as Pi's event object, including `branchEntries`.
    pub fn snapshot(&self) -> io::Result<Value> {
        let entries = self.branch_entries()?;
        let mut out = Map::new();
        if let Some(obj) = self.payload.as_object() {
            for (k, v) in obj {
                out.insert(k.clone(), v.clone());
                if k == "preparation" {
                    out.insert("branchEntries".to_string(), Value::Array(entries.clone()));
                }
            }
        }
        if !out.contains_key("branchEntries") {
            out.insert("branchEntries".to_string(), Value::Array(entries));
        }
        Ok(Value::Object(out))
    }
}
