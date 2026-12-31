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
    explicitMutate,  \* SUBSET (Workspaces \X Callers) (explicit mutation grants)
    effectiveMutate, \* SUBSET (Workspaces \X Callers) (computed mutation capability)
    managesGroup,    \* SUBSET (Groups \X Callers)
    seesGroup,       \* SUBSET (Groups \X Callers)
    groupAccess,     \* Function [Groups \X Callers -> {"none", "see", "change"}]
    graphEpoch,      \* Monotonic mutation counter
    memoEpoch,       \* Epoch at which accessMemo was computed
    memoValid        \* BOOLEAN

vars == <<liveWS, parentOf, present, explicitMutate, effectiveMutate,
          managesGroup, seesGroup, groupAccess, graphEpoch, memoEpoch, memoValid>>

GroupAccessLevels == {"none", "see", "change"}

RECURSIVE PathToRoot(_, _)
PathToRoot(ws, depth) ==
    IF ws = NONE \/ ws \notin liveWS \/ depth = 0 THEN {}
    ELSE IF ws = RootPi THEN {RootPi}
    ELSE {ws} \cup PathToRoot(parentOf[ws], depth - 1)

OnPath(ws, caller) ==
    \E desc \in liveWS :
        /\ <<desc, caller>> \in present
        /\ ws \in PathToRoot(desc, Cardinality(Workspaces))

TypeOK ==
    /\ RootPi \in liveWS
    /\ liveWS \subseteq Workspaces
    /\ DOMAIN parentOf = Workspaces
    /\ \A w \in Workspaces : parentOf[w] \in Workspaces \cup {NONE}
    /\ present \subseteq (Workspaces \X Callers)
    /\ explicitMutate \subseteq (Workspaces \X Callers)
    /\ effectiveMutate \subseteq (Workspaces \X Callers)
    /\ managesGroup \subseteq (Groups \X Callers)
    /\ seesGroup \subseteq (Groups \X Callers)
    /\ DOMAIN groupAccess = (Groups \X Callers)
    /\ \A gc \in Groups \X Callers : groupAccess[gc] \in GroupAccessLevels
    /\ graphEpoch \in 0..MaxEpoch
    /\ memoEpoch \in 0..MaxEpoch
    /\ memoValid \in BOOLEAN

Init ==
    /\ liveWS = {RootPi}
    /\ parentOf = [w \in Workspaces |-> NONE]
    /\ present = {}
    /\ explicitMutate = {}
    /\ effectiveMutate = {}
    /\ managesGroup = {}
    /\ seesGroup = {}
    /\ groupAccess = [gc \in Groups \X Callers |-> "none"]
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
    /\ UNCHANGED <<present, explicitMutate, effectiveMutate, managesGroup,
                   seesGroup, groupAccess, memoEpoch>>

\* Grant presence (does NOT grant effectiveMutate to ancestors on path).
GrantPresence(ws, c) ==
    /\ graphEpoch < MaxEpoch
    /\ ws \in liveWS
    /\ c \in Callers
    /\ <<ws, c>> \notin present
    /\ present' = present \cup {<<ws, c>>}
    /\ graphEpoch' = graphEpoch + 1
    /\ memoValid' = FALSE
    /\ UNCHANGED <<liveWS, parentOf, explicitMutate, effectiveMutate,
                   managesGroup, seesGroup, groupAccess, memoEpoch>>

\* Explicitly grant mutation on a workspace.
GrantMutation(ws, c) ==
    /\ graphEpoch < MaxEpoch
    /\ ws \in liveWS
    /\ c \in Callers
    /\ <<ws, c>> \notin explicitMutate
    /\ explicitMutate' = explicitMutate \cup {<<ws, c>>}
    /\ effectiveMutate' = effectiveMutate \cup {<<ws, c>>}
    /\ graphEpoch' = graphEpoch + 1
    /\ memoValid' = FALSE
    /\ UNCHANGED <<liveWS, parentOf, present, managesGroup, seesGroup,
                   groupAccess, memoEpoch>>

\* Revoke mutation tick and invalidate accessMemo.
RevokeMutation(ws, c) ==
    /\ graphEpoch < MaxEpoch
    /\ <<ws, c>> \in explicitMutate
    /\ explicitMutate' = explicitMutate \ {<<ws, c>>}
    /\ effectiveMutate' = effectiveMutate \ {<<ws, c>>}
    /\ graphEpoch' = graphEpoch + 1
    /\ memoValid' = FALSE
    /\ UNCHANGED <<liveWS, parentOf, present, managesGroup, seesGroup,
                   groupAccess, memoEpoch>>

\* Grant group visibility ("see" never escalates to "change").
GrantSeeGroup(g, c) ==
    /\ graphEpoch < MaxEpoch
    /\ g \in Groups
    /\ c \in Callers
    /\ <<g, c>> \notin seesGroup
    /\ seesGroup' = seesGroup \cup {<<g, c>>}
    /\ groupAccess' = [groupAccess EXCEPT ![<<g, c>>] =
         IF <<g, c>> \in managesGroup THEN "change" ELSE "see"]
    /\ graphEpoch' = graphEpoch + 1
    /\ memoValid' = FALSE
    /\ UNCHANGED <<liveWS, parentOf, present, explicitMutate, effectiveMutate,
                   managesGroup, memoEpoch>>

\* Grant group management ("change").
GrantManageGroup(g, c) ==
    /\ graphEpoch < MaxEpoch
    /\ g \in Groups
    /\ c \in Callers
    /\ <<g, c>> \notin managesGroup
    /\ managesGroup' = managesGroup \cup {<<g, c>>}
    /\ groupAccess' = [groupAccess EXCEPT ![<<g, c>>] = "change"]
    /\ graphEpoch' = graphEpoch + 1
    /\ memoValid' = FALSE
    /\ UNCHANGED <<liveWS, parentOf, present, explicitMutate, effectiveMutate,
                   seesGroup, memoEpoch>>

\* Recompute accessMemo to match current graphEpoch.
RefreshMemo ==
    /\ ~memoValid
    /\ memoEpoch' = graphEpoch
    /\ memoValid' = TRUE
    /\ UNCHANGED <<liveWS, parentOf, present, explicitMutate, effectiveMutate,
                   managesGroup, seesGroup, groupAccess, graphEpoch>>

Next ==
    \/ \E w \in Workspaces, p \in Workspaces : AddWorkspace(w, p)
    \/ \E w \in Workspaces, c \in Callers : GrantPresence(w, c)
    \/ \E w \in Workspaces, c \in Callers : GrantMutation(w, c)
    \/ \E w \in Workspaces, c \in Callers : RevokeMutation(w, c)
    \/ \E g \in Groups, c \in Callers : GrantSeeGroup(g, c)
    \/ \E g \in Groups, c \in Callers : GrantManageGroup(g, c)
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
        (OnPath(w, c) /\ <<w, c>> \notin explicitMutate) => <<w, c>> \notin effectiveMutate

GroupAccessHierarchy ==
    \A g \in Groups, c \in Callers :
        groupAccess[<<g, c>>] = "change" => <<g, c>> \in managesGroup
================================================================================
