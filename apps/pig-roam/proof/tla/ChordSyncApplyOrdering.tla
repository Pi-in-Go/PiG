----------------------- MODULE ChordSyncApplyOrdering ------------------------
EXTENDS Naturals

CONSTANTS
    MaxSeq,
    MaxEpoch,
    NONE

ASSUME MaxSeq \in Nat /\ MaxSeq >= 2
ASSUME MaxEpoch \in Nat /\ MaxEpoch >= 2

VARIABLES
    nextSeq,          \* Monotonic next apply sequence number
    publishedSeq,     \* Latest sequence published in memory
    diskSeq,          \* Latest sequence flushed to disk
    pendingWrite,     \* Pending write seq in 1..MaxSeq or NONE
    reporterEpoch,    \* Reporter epoch counter
    serverEpoch,      \* Server acknowledged epoch counter
    reporterState,    \* "NEED_WHOLE" | "DELTA_OK" | "GONE"
    holdingState,     \* "SETTLING" | "LIVE" | "HANDING_OVER" | "RELEASED"
    lastPublishState  \* HoldingStates \cup {"NONE"} (state at which last publish occurred)

vars == <<nextSeq, publishedSeq, diskSeq, pendingWrite, reporterEpoch,
          serverEpoch, reporterState, holdingState, lastPublishState>>

ReporterStates == {"NEED_WHOLE", "DELTA_OK", "GONE"}
HoldingStates == {"SETTLING", "LIVE", "HANDING_OVER", "RELEASED"}

\* Pure fencing decision bound 1:1 to internal/sessions.Fence.
FenceDecision(sameInc, rowSeq, reportKind, reportSeq, current) ==
    IF ~current THEN "stale"
    ELSE IF ~sameInc THEN
        IF reportKind = "whole" THEN "apply" ELSE "sendWhole"
    ELSE IF reportSeq <= rowSeq THEN "behind"
    ELSE IF reportKind = "whole" \/ reportSeq = rowSeq + 1 THEN "apply"
    ELSE "sendWhole"

TypeOK ==
    /\ nextSeq \in 1..(MaxSeq + 1)
    /\ publishedSeq \in 0..MaxSeq
    /\ diskSeq \in 0..MaxSeq
    /\ pendingWrite \in (1..MaxSeq) \cup {NONE}
    /\ reporterEpoch \in 0..MaxEpoch
    /\ serverEpoch \in 0..MaxEpoch
    /\ reporterState \in ReporterStates
    /\ holdingState \in HoldingStates
    /\ lastPublishState \in HoldingStates \cup {"NONE"}

Init ==
    /\ nextSeq = 1
    /\ publishedSeq = 0
    /\ diskSeq = 0
    /\ pendingWrite = NONE
    /\ reporterEpoch = 0
    /\ serverEpoch = 0
    /\ reporterState = "NEED_WHOLE"
    /\ holdingState = "SETTLING"
    /\ lastPublishState = "NONE"

\* Record a new apply entry: advances nextSeq, updates publishedSeq, and coalesces pendingWrite.
RecordApply ==
    /\ nextSeq <= MaxSeq
    /\ LET seq == nextSeq
       IN /\ nextSeq' = nextSeq + 1
          /\ publishedSeq' = seq
          /\ pendingWrite' = seq
    /\ UNCHANGED <<diskSeq, reporterEpoch, serverEpoch, reporterState,
                   holdingState, lastPublishState>>

\* Flush pendingWrite to disk; stale earlier writes were overwritten by RecordApply.
FlushDisk ==
    /\ pendingWrite # NONE
    /\ pendingWrite >= diskSeq
    /\ diskSeq' = pendingWrite
    /\ pendingWrite' = NONE
    /\ UNCHANGED <<nextSeq, publishedSeq, reporterEpoch, serverEpoch,
                   reporterState, holdingState, lastPublishState>>

\* Reporter sends a whole or delta report unless permanently GONE.
ReporterEmit ==
    /\ reporterState \in {"NEED_WHOLE", "DELTA_OK"}
    /\ reporterEpoch < MaxEpoch
    /\ LET nextEp == reporterEpoch + 1
           kind == IF reporterState = "NEED_WHOLE" THEN "whole" ELSE "changes"
       IN /\ FenceDecision(TRUE, serverEpoch, kind, nextEp, TRUE) = "apply"
          /\ reporterEpoch' = nextEp
          /\ serverEpoch' = nextEp
          /\ reporterState' = "DELTA_OK"
    /\ UNCHANGED <<nextSeq, publishedSeq, diskSeq, pendingWrite,
                   holdingState, lastPublishState>>

\* Server answers sendWhole (resets reporter to NEED_WHOLE without regressing serverEpoch).
ServerAskWhole ==
    /\ reporterState = "DELTA_OK"
    /\ reporterState' = "NEED_WHOLE"
    /\ UNCHANGED <<nextSeq, publishedSeq, diskSeq, pendingWrite,
                   reporterEpoch, serverEpoch, holdingState, lastPublishState>>

\* Server answers gone (permanently fences reporter).
ServerMarkGone ==
    /\ reporterState # "GONE"
    /\ reporterState' = "GONE"
    /\ UNCHANGED <<nextSeq, publishedSeq, diskSeq, pendingWrite,
                   reporterEpoch, serverEpoch, holdingState, lastPublishState>>

\* Holdings lifecycle: SETTLING -> LIVE -> HANDING_OVER -> RELEASED.
HoldingGoLive ==
    /\ holdingState = "SETTLING"
    /\ holdingState' = "LIVE"
    /\ UNCHANGED <<nextSeq, publishedSeq, diskSeq, pendingWrite,
                   reporterEpoch, serverEpoch, reporterState, lastPublishState>>

HoldingStartHandover ==
    /\ holdingState \in {"SETTLING", "LIVE"}
    /\ holdingState' = "HANDING_OVER"
    /\ UNCHANGED <<nextSeq, publishedSeq, diskSeq, pendingWrite,
                   reporterEpoch, serverEpoch, reporterState, lastPublishState>>

HoldingRelease ==
    /\ holdingState = "HANDING_OVER"
    /\ holdingState' = "RELEASED"
    /\ UNCHANGED <<nextSeq, publishedSeq, diskSeq, pendingWrite,
                   reporterEpoch, serverEpoch, reporterState, lastPublishState>>

\* Publish a holding snapshot only while LIVE (forbidden once HANDING_OVER or RELEASED).
PublishHolding ==
    /\ holdingState = "LIVE"
    /\ lastPublishState' = holdingState
    /\ UNCHANGED <<nextSeq, publishedSeq, diskSeq, pendingWrite,
                   reporterEpoch, serverEpoch, reporterState, holdingState>>

Next ==
    \/ RecordApply
    \/ FlushDisk
    \/ ReporterEmit
    \/ ServerAskWhole
    \/ ServerMarkGone
    \/ HoldingGoLive
    \/ HoldingStartHandover
    \/ HoldingRelease
    \/ PublishHolding

Spec == Init /\ [][Next]_vars

\* --- Safety Invariants ---

MonotonicApplySequence ==
    /\ diskSeq <= publishedSeq
    /\ publishedSeq < nextSeq

SkipStaleDiskWrite ==
    pendingWrite # NONE => pendingWrite = publishedSeq

FencedReporterAnswers ==
    serverEpoch <= reporterEpoch

HandOverStopsPublish ==
    lastPublishState \notin {"HANDING_OVER", "RELEASED"}
================================================================================
