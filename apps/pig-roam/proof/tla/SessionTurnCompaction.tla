------------------------ MODULE SessionTurnCompaction ------------------------
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS
    MaxEntries,
    MaxQueue,
    EntryKinds,
    NONE

ASSUME MaxEntries \in Nat /\ MaxEntries >= 2
ASSUME MaxQueue \in Nat /\ MaxQueue >= 1
ASSUME EntryKinds = {"USER", "ASSISTANT", "SUMMARY", "SHELL"}

VARIABLES
    convEntries,     \* Set of committed entry IDs in 1..MaxEntries
    entryParent,     \* Function [convEntries -> convEntries \cup {NONE}]
    entryKind,       \* Function [convEntries -> EntryKinds]
    entryAuthority,  \* Function [convEntries -> {"USER_AUTH", "NON_USER_AUTH"}]
    turnState,       \* "IDLE" | "RUNNING" | "STOPPING"
    activeTurnHead,  \* Entry ID in convEntries or NONE
    queue,           \* Sequence of pending user entry IDs
    compacting,      \* BOOLEAN
    compactCutoff,   \* Entry ID in convEntries or NONE
    deleted          \* BOOLEAN

vars == <<convEntries, entryParent, entryKind, entryAuthority, turnState,
          activeTurnHead, queue, compacting, compactCutoff, deleted>>

TurnStates == {"IDLE", "RUNNING", "STOPPING"}
EntryAuthorities == {"USER_AUTH", "NON_USER_AUTH"}
EntryIDs == 1..MaxEntries

\* Direct parent check and bounded ancestor closure over the entry DAG.
RECURSIVE Ancestors(_, _)
Ancestors(e, depth) ==
    IF e = NONE \/ e \notin convEntries \/ depth = 0 THEN {}
    ELSE LET p == entryParent[e]
         IN IF p = NONE THEN {} ELSE {p} \cup Ancestors(p, depth - 1)

Descendants(e) ==
    {x \in convEntries : e \in Ancestors(x, MaxEntries)}

TypeOK ==
    /\ convEntries \subseteq EntryIDs
    /\ DOMAIN entryParent = convEntries
    /\ \A e \in convEntries : entryParent[e] \in convEntries \cup {NONE}
    /\ DOMAIN entryKind = convEntries
    /\ \A e \in convEntries : entryKind[e] \in EntryKinds
    /\ DOMAIN entryAuthority = convEntries
    /\ \A e \in convEntries : entryAuthority[e] \in EntryAuthorities
    /\ turnState \in TurnStates
    /\ activeTurnHead \in EntryIDs \cup {NONE}
    /\ queue \in Seq(EntryIDs)
    /\ Len(queue) <= MaxQueue
    /\ compacting \in BOOLEAN
    /\ compactCutoff \in convEntries \cup {NONE}
    /\ deleted \in BOOLEAN

Init ==
    /\ convEntries = {}
    /\ entryParent = [e \in {} |-> NONE]
    /\ entryKind = [e \in {} |-> "USER"]
    /\ entryAuthority = [e \in {} |-> "NON_USER_AUTH"]
    /\ turnState = "IDLE"
    /\ activeTurnHead = NONE
    /\ queue = <<>>
    /\ compacting = FALSE
    /\ compactCutoff = NONE
    /\ deleted = FALSE

\* Commit a new USER turn entry with USER_AUTH and either start running immediately or queue it.
BeginTurn(eid, parent) ==
    /\ ~deleted
    /\ eid \in EntryIDs \ convEntries
    /\ parent \in convEntries \cup {NONE}
    /\ convEntries' = convEntries \cup {eid}
    /\ entryParent' = [e \in convEntries' |-> IF e = eid THEN parent ELSE entryParent[e]]
    /\ entryKind' = [e \in convEntries' |-> IF e = eid THEN "USER" ELSE entryKind[e]]
    /\ entryAuthority' = [e \in convEntries' |-> IF e = eid THEN "USER_AUTH" ELSE entryAuthority[e]]
    /\ IF turnState = "IDLE" /\ ~compacting
       THEN /\ turnState' = "RUNNING"
            /\ activeTurnHead' = eid
            /\ queue' = queue
       ELSE /\ Len(queue) < MaxQueue
            /\ turnState' = turnState
            /\ activeTurnHead' = activeTurnHead
            /\ queue' = Append(queue, eid)
    /\ UNCHANGED <<compacting, compactCutoff, deleted>>

\* Append a SHELL output entry (must carry NON_USER_AUTH, never USER_AUTH).
AppendShellEntry(eid, parent) ==
    /\ ~deleted
    /\ eid \in EntryIDs \ convEntries
    /\ parent \in convEntries \cup {NONE}
    /\ convEntries' = convEntries \cup {eid}
    /\ entryParent' = [e \in convEntries' |-> IF e = eid THEN parent ELSE entryParent[e]]
    /\ entryKind' = [e \in convEntries' |-> IF e = eid THEN "SHELL" ELSE entryKind[e]]
    /\ entryAuthority' = [e \in convEntries' |-> IF e = eid THEN "NON_USER_AUTH" ELSE entryAuthority[e]]
    /\ UNCHANGED <<turnState, activeTurnHead, queue, compacting, compactCutoff, deleted>>

\* Complete the active turn and dequeue the next pending turn if idle.
CompleteTurn(replyID) ==
    /\ turnState \in {"RUNNING", "STOPPING"}
    /\ activeTurnHead # NONE
    /\ replyID \in EntryIDs \ convEntries
    /\ convEntries' = convEntries \cup {replyID}
    /\ entryParent' = [e \in convEntries' |-> IF e = replyID THEN activeTurnHead ELSE entryParent[e]]
    /\ entryKind' = [e \in convEntries' |-> IF e = replyID THEN "ASSISTANT" ELSE entryKind[e]]
    /\ entryAuthority' = [e \in convEntries' |-> IF e = replyID THEN "NON_USER_AUTH" ELSE entryAuthority[e]]
    /\ IF Len(queue) > 0 /\ ~compacting /\ ~deleted
       THEN /\ turnState' = "RUNNING"
            /\ activeTurnHead' = Head(queue)
            /\ queue' = Tail(queue)
       ELSE /\ turnState' = "IDLE"
            /\ activeTurnHead' = NONE
            /\ queue' = queue
    /\ UNCHANGED <<compacting, compactCutoff, deleted>>

\* Request cancellation of the active turn and clear pending queued turns.
StopRun ==
    /\ turnState = "RUNNING"
    /\ turnState' = "STOPPING"
    /\ queue' = <<>>
    /\ UNCHANGED <<convEntries, entryParent, entryKind, entryAuthority,
                   activeTurnHead, compacting, compactCutoff, deleted>>

\* Begin compaction only when idle or cutoff is not a descendant of activeTurnHead.
StartCompact(cutoff) ==
    /\ ~deleted
    /\ ~compacting
    /\ cutoff \in convEntries
    /\ (turnState = "IDLE" \/ cutoff \notin Descendants(activeTurnHead))
    /\ compacting' = TRUE
    /\ compactCutoff' = cutoff
    /\ UNCHANGED <<convEntries, entryParent, entryKind, entryAuthority,
                   turnState, activeTurnHead, queue, deleted>>

\* Finish compaction by appending a SUMMARY entry rooted at compactCutoff.
FinishCompact(summaryID) ==
    /\ compacting
    /\ compactCutoff \in convEntries
    /\ summaryID \in EntryIDs \ convEntries
    /\ convEntries' = convEntries \cup {summaryID}
    /\ entryParent' = [e \in convEntries' |-> IF e = summaryID THEN compactCutoff ELSE entryParent[e]]
    /\ entryKind' = [e \in convEntries' |-> IF e = summaryID THEN "SUMMARY" ELSE entryKind[e]]
    /\ entryAuthority' = [e \in convEntries' |-> IF e = summaryID THEN "NON_USER_AUTH" ELSE entryAuthority[e]]
    /\ compacting' = FALSE
    /\ compactCutoff' = NONE
    /\ UNCHANGED <<turnState, activeTurnHead, queue, deleted>>

Next ==
    \/ \E eid \in EntryIDs, p \in convEntries \cup {NONE} : BeginTurn(eid, p)
    \/ \E eid \in EntryIDs, p \in convEntries \cup {NONE} : AppendShellEntry(eid, p)
    \/ \E rid \in EntryIDs : CompleteTurn(rid)
    \/ StopRun
    \/ \E c \in convEntries : StartCompact(c)
    \/ \E sid \in EntryIDs : FinishCompact(sid)

Spec == Init /\ [][Next]_vars /\ WF_vars(\E rid \in EntryIDs : CompleteTurn(rid))

\* --- Safety Invariants ---

NoCompactionOverActiveTurn ==
    compacting => (turnState = "IDLE" \/ compactCutoff \notin Descendants(activeTurnHead))

MonotonicAncestry ==
    \A e \in convEntries :
        /\ (entryParent[e] = NONE \/ entryParent[e] \in convEntries)
        /\ e \notin Ancestors(e, MaxEntries)

ShellNeverUserAuthority ==
    \A e \in convEntries :
        entryKind[e] = "SHELL" => entryAuthority[e] # "USER_AUTH"

ActiveTurnCommitted ==
    activeTurnHead # NONE => activeTurnHead \in convEntries
================================================================================
