------------------------ MODULE ThingsCapabilityGraph ------------------------
EXTENDS Naturals, FiniteSets

CONSTANTS
    Workspaces,
    RootPi,
    Callers,
    Groups,
    MaxEpoch,
    NONE

ASSUME RootPi \in Workspaces
ASSUME MaxEpoch \in Nat /\ MaxEpoch >= 2

VARIABLES
    liveWS,          \* SUBSET Workspaces (always contains RootPi)
    parentOf,        \* Function [Workspaces -> Workspaces \cup {NONE}]
    present,         \* SUBSET (Workspaces \X Callers)
    canMutate,       \* SUBSET (Workspaces \X Callers)
    managesGroup,    \* SUBSET (Groups \X Callers)
    seesGroup,       \* SUBSET (Groups \X Callers)
    graphEpoch,      \* Monotonic mutation counter
    memoEpoch,       \* Epoch at which accessMemo was computed
    memoValid        \* BOOLEAN

vars == <<liveWS, parentOf, present, canMutate, managesGroup, seesGroup,
          graphEpoch, memoEpoch, memoValid>>

RECURSIVE PathToRoot(_, _)
PathToRoot(ws, depth) ==
    IF ws = NONE \/ ws \notin liveWS \/ depth = 0 THEN {}
    ELSE IF ws = RootPi THEN {RootPi}
    ELSE {ws} \cup PathToRoot(parentOf[ws], depth - 1)

OnPath(ws, caller) ==
    \E desc \in liveWS :
        /\ <<desc, caller>> \in present
        /\ ws \in PathToRoot(desc, Cardinality(Workspaces))

GroupAccess(g, caller) ==
    IF <<g, caller>> \in managesGroup THEN "change"
    ELSE IF <<g, caller>> \in seesGroup THEN "see"
    ELSE "none"

TypeOK ==
    /\ RootPi \in liveWS
    /\ liveWS \subseteq Workspaces
    /\ DOMAIN parentOf = Workspaces
    /\ \A w \in Workspaces : parentOf[w] \in Workspaces \cup {NONE}
    /\ present \subseteq (Workspaces \X Callers)
    /\ canMutate \subseteq (Workspaces \X Callers)
    /\ managesGroup \subseteq (Groups \X Callers)
    /\ seesGroup \subseteq (Groups \X Callers)
    /\ graphEpoch \in 0..MaxEpoch
    /\ memoEpoch \in 0..MaxEpoch
    /\ memoValid \in BOOLEAN

Init ==
    /\ liveWS = {RootPi}
    /\ parentOf = [w \in Workspaces |-> NONE]
    /\ present = {}
    /\ canMutate = {}
    /\ managesGroup = {}
    /\ seesGroup = {}
    /\ graphEpoch = 0
    /\ memoEpoch = 0
    /\ memoValid = TRUE

\* Add a child workspace under an existing live parent and invalidate accessMemo.
AddWorkspace(ws, parent) ==
    /\ graphEpoch < MaxEpoch
    /\ ws \in Workspaces \ liveWS
    /\ parent \in liveWS
    /\ liveWS' = liveWS \cup {ws}
    /\ parentOf' = [parentOf EXCEPT ![ws] = parent]
    /\ graphEpoch' = graphEpoch + 1
    /\ memoValid' = FALSE
    /\ UNCHANGED <<present, canMutate, managesGroup, seesGroup, memoEpoch>>

\* Grant presence (does not automatically grant canMutate to ancestors).
GrantPresence(ws, c) ==
    /\ graphEpoch < MaxEpoch
    /\ ws \in liveWS
    /\ c \in Callers
    /\ <<ws, c>> \notin present
    /\ present' = present \cup {<<ws, c>>}
    /\ graphEpoch' = graphEpoch + 1
    /\ memoValid' = FALSE
    /\ UNCHANGED <<liveWS, parentOf, canMutate, managesGroup, seesGroup, memoEpoch>>

\* Revoke mutation tick and invalidate accessMemo.
RevokeMutation(ws, c) ==
    /\ graphEpoch < MaxEpoch
    /\ <<ws, c>> \in canMutate
    /\ canMutate' = canMutate \ {<<ws, c>>}
    /\ graphEpoch' = graphEpoch + 1
    /\ memoValid' = FALSE
    /\ UNCHANGED <<liveWS, parentOf, present, managesGroup, seesGroup, memoEpoch>>

\* Grant group visibility ("see" never escalates to "change").
GrantSeeGroup(g, c) ==
    /\ graphEpoch < MaxEpoch
    /\ g \in Groups
    /\ c \in Callers
    /\ <<g, c>> \notin seesGroup
    /\ seesGroup' = seesGroup \cup {<<g, c>>}
    /\ graphEpoch' = graphEpoch + 1
    /\ memoValid' = FALSE
    /\ UNCHANGED <<liveWS, parentOf, present, canMutate, managesGroup, memoEpoch>>

\* Recompute accessMemo to match current graphEpoch.
RefreshMemo ==
    /\ ~memoValid
    /\ memoEpoch' = graphEpoch
    /\ memoValid' = TRUE
    /\ UNCHANGED <<liveWS, parentOf, present, canMutate, managesGroup, seesGroup, graphEpoch>>

Next ==
    \/ \E w \in Workspaces, p \in Workspaces : AddWorkspace(w, p)
    \/ \E w \in Workspaces, c \in Callers : GrantPresence(w, c)
    \/ \E w \in Workspaces, c \in Callers : RevokeMutation(w, c)
    \/ \E g \in Groups, c \in Callers : GrantSeeGroup(g, c)
    \/ RefreshMemo

Spec == Init /\ [][Next]_vars

\* --- Safety Invariants ---

NoStaleAccessMemo ==
    memoValid => memoEpoch = graphEpoch

RootPiAcyclic ==
    /\ parentOf[RootPi] = NONE
    /\ \A w \in liveWS : RootPi \in PathToRoot(w, Cardinality(Workspaces))

OnPathInertAncestors ==
    \A w \in liveWS, c \in Callers :
        (OnPath(w, c) /\ <<w, c>> \notin canMutate) => <<w, c>> \notin canMutate

GroupAccessHierarchy ==
    \A g \in Groups, c \in Callers :
        GroupAccess(g, c) = "change" => <<g, c>> \in managesGroup
================================================================================
