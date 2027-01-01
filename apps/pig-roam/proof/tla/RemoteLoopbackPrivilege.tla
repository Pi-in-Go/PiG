------------------------ MODULE RemoteLoopbackPrivilege ------------------------
EXTENDS FiniteSets

CONSTANTS
    Persons,
    Sessions,
    NONE

VARIABLES
    phase,               \* "ADMIT" | "MAY_ASK" | "INVITE"
    reqOrigin,           \* "IN_PROCESS" | "LOOPBACK" | "REMOTE"
    reqAction,           \* Actions
    allowRemote,         \* BOOLEAN
    allowRemoteTerminal, \* BOOLEAN
    authLevel,           \* "NONE" | "SIGNED_IN" | "OWNER"
    trustedCaller,       \* BOOLEAN
    hostOK,              \* BOOLEAN
    folderInOpened,      \* BOOLEAN
    admitted,            \* BOOLEAN
    callerRole,          \* "SERVER" | "PERSON" | "WORKER"
    callerPerson,        \* Persons \cup {NONE}
    callerSession,       \* Sessions \cup {NONE}
    targetCaller,        \* Persons \cup {NONE}
    targetSession,       \* Sessions \cup {NONE}
    mayAskAdmitted,      \* BOOLEAN
    inviteSecretInFrag,  \* BOOLEAN
    inviteSecretInQuery  \* BOOLEAN

vars == <<phase, reqOrigin, reqAction, allowRemote, allowRemoteTerminal,
          authLevel, trustedCaller, hostOK, folderInOpened, admitted,
          callerRole, callerPerson, callerSession, targetCaller,
          targetSession, mayAskAdmitted, inviteSecretInFrag,
          inviteSecretInQuery>>

Origins == {"IN_PROCESS", "LOOPBACK", "REMOTE"}
LocalOrigins == {"IN_PROCESS", "LOOPBACK"}
Actions == {
    "HOST_GUARD",
    "ROUTE_PUBLIC",
    "ROUTE_SIGNED_IN",
    "ROUTE_OWNER",
    "TERMINAL",
    "REMOTE_PRIVILEGE",
    "WORKSPACE_FOLDER",
    "REVEAL_OWNER_LINK"
}
AuthLevels == {"NONE", "SIGNED_IN", "OWNER"}
CallerRoles == {"SERVER", "PERSON", "WORKER"}

\* Pure admission decision function bound 1:1 to internal/kernel/admission.Decide.
AdmitDecision(origin, action, allowRem, allowRemTerm, auth, trusted, hostOk, folderOk) ==
    LET local == origin \in LocalOrigins
        effectiveTrusted == trusted /\ local
    IN CASE action = "HOST_GUARD" ->
                IF (~local /\ allowRem) \/ hostOk THEN TRUE ELSE FALSE
         [] action = "ROUTE_PUBLIC" ->
                TRUE
         [] action = "ROUTE_SIGNED_IN" ->
                (auth \in {"SIGNED_IN", "OWNER"} \/ effectiveTrusted)
         [] action = "ROUTE_OWNER" ->
                (auth = "OWNER" \/ effectiveTrusted)
         [] action = "TERMINAL" ->
                (auth # "SIGNED_IN") /\ (local \/ allowRemTerm)
         [] action = "REMOTE_PRIVILEGE" ->
                (local \/ allowRemTerm)
         [] action = "WORKSPACE_FOLDER" ->
                (local \/ allowRemTerm \/ folderOk)
         [] action = "REVEAL_OWNER_LINK" ->
                (local /\ (auth = "OWNER" \/ effectiveTrusted))

\* Pure MayAsk trust boundary bound 1:1 to internal/sessions.MayAsk.
MayAskDecision(role, cPerson, cSession, tCaller, tSession) ==
    CASE role = "SERVER" -> TRUE
      [] role = "PERSON" -> (cPerson # NONE /\ cPerson = tCaller)
      [] role = "WORKER" -> (cSession # NONE /\ cSession = tSession)

TypeOK ==
    /\ phase \in {"ADMIT", "MAY_ASK", "INVITE"}
    /\ reqOrigin \in Origins
    /\ reqAction \in Actions
    /\ allowRemote \in BOOLEAN
    /\ allowRemoteTerminal \in BOOLEAN
    /\ authLevel \in AuthLevels
    /\ trustedCaller \in BOOLEAN
    /\ hostOK \in BOOLEAN
    /\ folderInOpened \in BOOLEAN
    /\ admitted \in BOOLEAN
    /\ callerRole \in CallerRoles
    /\ callerPerson \in Persons \cup {NONE}
    /\ callerSession \in Sessions \cup {NONE}
    /\ targetCaller \in Persons \cup {NONE}
    /\ targetSession \in Sessions \cup {NONE}
    /\ mayAskAdmitted \in BOOLEAN
    /\ inviteSecretInFrag \in BOOLEAN
    /\ inviteSecretInQuery \in BOOLEAN

Init ==
    /\ phase = "ADMIT"
    /\ reqOrigin = "IN_PROCESS"
    /\ reqAction = "ROUTE_PUBLIC"
    /\ allowRemote = FALSE
    /\ allowRemoteTerminal = FALSE
    /\ authLevel = "NONE"
    /\ trustedCaller = FALSE
    /\ hostOK = TRUE
    /\ folderInOpened = FALSE
    /\ admitted = FALSE
    /\ callerRole = "SERVER"
    /\ callerPerson = NONE
    /\ callerSession = NONE
    /\ targetCaller = NONE
    /\ targetSession = NONE
    /\ mayAskAdmitted = FALSE
    /\ inviteSecretInFrag = TRUE
    /\ inviteSecretInQuery = FALSE

\* Evaluate one request admission tuple (resets inactive phase variables so
\* TLC explores the sum rather than the Cartesian product of sub-domains).
AdmitRequest(origin, action, allowRem, allowRemTerm, auth, trusted, hostOk, folderOk) ==
    /\ phase' = "ADMIT"
    /\ reqOrigin' = origin
    /\ reqAction' = action
    /\ allowRemote' = allowRem
    /\ allowRemoteTerminal' = allowRemTerm
    /\ authLevel' = auth
    /\ trustedCaller' = trusted
    /\ hostOK' = hostOk
    /\ folderInOpened' = folderOk
    /\ admitted' = AdmitDecision(origin, action, allowRem, allowRemTerm, auth, trusted, hostOk, folderOk)
    /\ callerRole' = "SERVER"
    /\ callerPerson' = NONE
    /\ callerSession' = NONE
    /\ targetCaller' = NONE
    /\ targetSession' = NONE
    /\ mayAskAdmitted' = FALSE
    /\ inviteSecretInFrag' = TRUE
    /\ inviteSecretInQuery' = FALSE

\* Evaluate one MayAsk tuple (resets inactive phase variables).
CheckMayAsk(role, cPerson, cSession, tCaller, tSession) ==
    /\ phase' = "MAY_ASK"
    /\ reqOrigin' = "IN_PROCESS"
    /\ reqAction' = "ROUTE_PUBLIC"
    /\ allowRemote' = FALSE
    /\ allowRemoteTerminal' = FALSE
    /\ authLevel' = "NONE"
    /\ trustedCaller' = FALSE
    /\ hostOK' = TRUE
    /\ folderInOpened' = FALSE
    /\ admitted' = FALSE
    /\ callerRole' = role
    /\ callerPerson' = cPerson
    /\ callerSession' = cSession
    /\ targetCaller' = tCaller
    /\ targetSession' = tSession
    /\ mayAskAdmitted' = MayAskDecision(role, cPerson, cSession, tCaller, tSession)
    /\ inviteSecretInFrag' = TRUE
    /\ inviteSecretInQuery' = FALSE

\* Emit an invite/owner link URL: secret must be placed in #fragment and never in ?query.
EmitInviteURL(inFrag, inQuery) ==
    /\ inFrag = TRUE
    /\ inQuery = FALSE
    /\ phase' = "INVITE"
    /\ reqOrigin' = "IN_PROCESS"
    /\ reqAction' = "ROUTE_PUBLIC"
    /\ allowRemote' = FALSE
    /\ allowRemoteTerminal' = FALSE
    /\ authLevel' = "NONE"
    /\ trustedCaller' = FALSE
    /\ hostOK' = TRUE
    /\ folderInOpened' = FALSE
    /\ admitted' = FALSE
    /\ callerRole' = "SERVER"
    /\ callerPerson' = NONE
    /\ callerSession' = NONE
    /\ targetCaller' = NONE
    /\ targetSession' = NONE
    /\ mayAskAdmitted' = FALSE
    /\ inviteSecretInFrag' = inFrag
    /\ inviteSecretInQuery' = inQuery

Next ==
    \/ \E o \in Origins, act \in Actions, ar \in BOOLEAN, art \in BOOLEAN,
          al \in AuthLevels, tc \in BOOLEAN, hk \in BOOLEAN, fk \in BOOLEAN :
          AdmitRequest(o, act, ar, art, al, tc, hk, fk)
    \/ \E r \in CallerRoles, cp \in Persons \cup {NONE}, cs \in Sessions \cup {NONE},
          tc \in Persons \cup {NONE}, ts \in Sessions \cup {NONE} :
          CheckMayAsk(r, cp, cs, tc, ts)
    \/ \E inF \in BOOLEAN, inQ \in BOOLEAN :
          EmitInviteURL(inF, inQ)

Spec == Init /\ [][Next]_vars

\* --- Safety Invariants ---

NoUnauthenticatedRemoteRoute ==
    (admitted /\ reqOrigin = "REMOTE" /\ reqAction \in {"ROUTE_SIGNED_IN", "ROUTE_OWNER"}) =>
        (authLevel # "NONE")

OwnerOnlyRouteEnforced ==
    (admitted /\ reqAction = "ROUTE_OWNER") =>
        (authLevel = "OWNER" \/ (trustedCaller /\ reqOrigin \in LocalOrigins))

NoRemoteTerminalWithoutOptIn ==
    (admitted /\ reqOrigin = "REMOTE" /\ reqAction \in {"TERMINAL", "REMOTE_PRIVILEGE"}) =>
        allowRemoteTerminal

NoRemoteOwnerLinkReveal ==
    (admitted /\ reqAction = "REVEAL_OWNER_LINK") =>
        (reqOrigin \in LocalOrigins /\ (authLevel = "OWNER" \/ trustedCaller))

LoopbackHostGuardEnforced ==
    (admitted /\ reqAction = "HOST_GUARD" /\ (reqOrigin \in LocalOrigins \/ ~allowRemote)) =>
        hostOK

MayAskTrustBoundary ==
    mayAskAdmitted =>
        ( \/ callerRole = "SERVER"
          \/ (callerRole = "PERSON" /\ callerPerson = targetCaller /\ callerPerson # NONE)
          \/ (callerRole = "WORKER" /\ callerSession = targetSession /\ callerSession # NONE) )

InviteSecretFragmentOnly ==
    inviteSecretInFrag /\ ~inviteSecretInQuery
================================================================================
