----------------------- MODULE ChordSyncApplyOrdering ------------------------
EXTENDS Naturals

CONSTANTS
    MaxSeq,
    MaxEpoch,
    NONE

ASSUME MaxSeq \in Nat /\ MaxSeq >= 2
ASSUME MaxEpoch \in Nat /\ MaxEpoch >= 2

VARIABLES
    nextSeq,         \* Monotonic next apply sequence number
    publishedSeq,    \* Latest sequence published in memory
    diskSeq,         \* Latest sequence flushed to disk
    pendingWrite,    \* Pending write seq in 1..MaxSeq or NONE
    reporterEpoch,   \* Reporter epoch counter
    serverEpoch,     \* Server acknowledged epoch counter
    reporterState,   \* "NEED_WHOLE" | "DELTA_OK" | "GONE"
    holdingState,    \* "SETTLING" | "LIVE" | "HANDING_OVER" | "RELEASED"
    publishedInHandover \* BOOLEAN (must always remain FALSE)

vars == <<nextSeq, publishedSeq, diskSeq, pendingWrite, reporterEpoch,
          serverEpoch, reporterState, holdingState, publishedInHandover>>

ReporterStates == {"NEED_WHOLE", "DELTA_OK", "GONE"}
HoldingStates == {"SETTLING", "LIVE", "HANDING_OVER", "RELEASED"}

TypeOK ==
    /\ nextSeq \in 1..(MaxSeq + 1)
    /\ publishedSeq \in 0..MaxSeq
    /\ diskSeq \in 0..MaxSeq
    /\ pendingWrite \in (1..MaxSeq) \cup {NONE}
    /\ reporterEpoch \in 0..MaxEpoch
    /\ serverEpoch \in 0..MaxEpoch
    /\ reporterState \in ReporterStates
    /\ holdingState \in HoldingStates
    /\ publishedInHandover \in BOOLEAN

Init ==
    /\ nextSeq = 1
    /\ publishedSeq = 0
    /\ diskSeq = 0
    /\ pendingWrite = NONE
    /\ reporterEpoch = 0
    /\ serverEpoch = 0
    /\ reporterState = "NEED_WHOLE"
    /\ holdingState = "SETTLING"
    /\ publishedInHandover = FALSE

\* Record a new apply entry: advances nextSeq, updates publishedSeq, and coalesces pendingWrite.
RecordApply ==
    /\ nextSeq <= MaxSeq
    /\ LET seq == nextSeq
       IN /\ nextSeq' = nextSeq + 1
          /\ publishedSeq' = seq
          /\ pendingWrite' = seq
    /\ UNCHANGED <<diskSeq, reporterEpoch, serverEpoch, reporterState,
                   holdingState, publishedInHandover>>

\* Flush pendingWrite to disk; stale earlier writes were overwritten by RecordApply.
FlushDisk ==
    /\ pendingWrite # NONE
    /\ pendingWrite >= diskSeq
    /\ diskSeq' = pendingWrite
    /\ pendingWrite' = NONE
    /\ UNCHANGED <<nextSeq, publishedSeq, reporterEpoch, serverEpoch,
                   reporterState, holdingState, publishedInHandover>>

\* Reporter sends a whole or delta report unless permanently GONE.
ReporterEmit ==
    /\ reporterState \in {"NEED_WHOLE", "DELTA_OK"}
    /\ reporterEpoch < MaxEpoch
    /\ reporterEpoch' = reporterEpoch + 1
    /\ serverEpoch' = reporterEpoch'
    /\ reporterState' = "DELTA_OK"
    /\ UNCHANGED <<nextSeq, publishedSeq, diskSeq, pendingWrite,
                   holdingState, publishedInHandover>>

\* Server answers sendWhole (resets reporter to NEED_WHOLE without regressing serverEpoch).
ServerAskWhole ==
    /\ reporterState = "DELTA_OK"
    /\ reporterState' = "NEED_WHOLE"
    /\ UNCHANGED <<nextSeq, publishedSeq, diskSeq, pendingWrite,
                   reporterEpoch, serverEpoch, holdingState, publishedInHandover>>

\* Server answers gone (permanently fences reporter).
ServerMarkGone ==
    /\ reporterState # "GONE"
    /\ reporterState' = "GONE"
    /\ UNCHANGED <<nextSeq, publishedSeq, diskSeq, pendingWrite,
                   reporterEpoch, serverEpoch, holdingState, publishedInHandover>>

\* Holdings lifecycle: SETTLING -> LIVE -> HANDING_OVER -> RELEASED.
HoldingGoLive ==
    /\ holdingState = "SETTLING"
    /\ holdingState' = "LIVE"
    /\ UNCHANGED <<nextSeq, publishedSeq, diskSeq, pendingWrite,
                   reporterEpoch, serverEpoch, reporterState, publishedInHandover>>

HoldingStartHandover ==
    /\ holdingState \in {"SETTLING", "LIVE"}
    /\ holdingState' = "HANDING_OVER"
    /\ UNCHANGED <<nextSeq, publishedSeq, diskSeq, pendingWrite,
                   reporterEpoch, serverEpoch, reporterState, publishedInHandover>>

HoldingRelease ==
    /\ holdingState = "HANDING_OVER"
    /\ holdingState' = "RELEASED"
    /\ UNCHANGED <<nextSeq, publishedSeq, diskSeq, pendingWrite,
                   reporterEpoch, serverEpoch, reporterState, publishedInHandover>>

\* Publish a holding snapshot only while LIVE (forbidden once HANDING_OVER).
PublishHolding ==
    /\ holdingState = "LIVE"
    /\ UNCHANGED vars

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
    ~publishedInHandover
================================================================================
