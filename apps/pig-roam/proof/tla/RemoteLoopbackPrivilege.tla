------------------------ MODULE RemoteLoopbackPrivilege ------------------------
EXTENDS FiniteSets

CONSTANTS
    Persons,
    SignIns,
    Sessions,
    Owners,
    NONE

ASSUME Owners \subseteq Persons

VARIABLES
    bindPolicy,           \* "LOOPBACK_ONLY" | "ALLOW_REMOTE"
    terminalPolicy,       \* "DENY_REMOTE" | "ALLOW_REMOTE_TERMINAL"
    reqOrigin,            \* "LOOPBACK" | "REMOTE" | "RELAY"
    forwardedHeaderSpoof, \* BOOLEAN (X-Forwarded-For: 127.0.0.1 present)
    authKind,             \* "ANON" | "BEARER"
    authPerson,           \* Persons \cup {NONE}
    authSignIn,           \* SignIns \cup {NONE}
    revokedSignIns,       \* SUBSET SignIns
    routeClass,           \* "PUBLIC" | "API_READ" | "API_MUTATION" | "PTY_TERMINAL" | "SESSION_ACCESS"
    admitted,             \* BOOLEAN (result of last AdmitRequest)
    callerRole,           \* "SERVER" | "PERSON" | "WORKER"
    callerPerson,         \* Persons \cup {NONE}
    callerSession,        \* Sessions \cup {NONE}
    targetCaller,         \* Persons \cup {NONE}
    targetSession,        \* Sessions \cup {NONE}
    mayAskAdmitted,       \* BOOLEAN
    inviteSecretInFrag    \* BOOLEAN (invite secret strictly in URL #fragment)

vars == <<bindPolicy, terminalPolicy, reqOrigin, forwardedHeaderSpoof,
          authKind, authPerson, authSignIn, revokedSignIns, routeClass,
          admitted, callerRole, callerPerson, callerSession, targetCaller,
          targetSession, mayAskAdmitted, inviteSecretInFrag>>

BindPolicies == {"LOOPBACK_ONLY", "ALLOW_REMOTE"}
TerminalPolicies == {"DENY_REMOTE", "ALLOW_REMOTE_TERMINAL"}
Origins == {"LOOPBACK", "REMOTE", "RELAY"}
RouteClasses == {"PUBLIC", "API_READ", "API_MUTATION", "PTY_TERMINAL", "SESSION_ACCESS"}
CallerRoles == {"SERVER", "PERSON", "WORKER"}

TypeOK ==
    /\ bindPolicy \in BindPolicies
    /\ terminalPolicy \in TerminalPolicies
    /\ reqOrigin \in Origins
    /\ forwardedHeaderSpoof \in BOOLEAN
    /\ authKind \in {"ANON", "BEARER"}
    /\ authPerson \in Persons \cup {NONE}
    /\ authSignIn \in SignIns \cup {NONE}
    /\ revokedSignIns \subseteq SignIns
    /\ routeClass \in RouteClasses
    /\ admitted \in BOOLEAN
    /\ callerRole \in CallerRoles
    /\ callerPerson \in Persons \cup {NONE}
    /\ callerSession \in Sessions \cup {NONE}
    /\ targetCaller \in Persons \cup {NONE}
    /\ targetSession \in Sessions \cup {NONE}
    /\ mayAskAdmitted \in BOOLEAN
    /\ inviteSecretInFrag \in BOOLEAN

Init ==
    /\ bindPolicy = "LOOPBACK_ONLY"
    /\ terminalPolicy = "DENY_REMOTE"
    /\ reqOrigin = "LOOPBACK"
    /\ forwardedHeaderSpoof = FALSE
    /\ authKind = "ANON"
    /\ authPerson = NONE
    /\ authSignIn = NONE
    /\ revokedSignIns = {}
    /\ routeClass = "PUBLIC"
    /\ admitted = FALSE
    /\ callerRole = "SERVER"
    /\ callerPerson = NONE
    /\ callerSession = NONE
    /\ targetCaller = NONE
    /\ targetSession = NONE
    /\ mayAskAdmitted = FALSE
    /\ inviteSecretInFrag = TRUE

SetPolicies(bp, tp) ==
    /\ bp \in BindPolicies
    /\ tp \in TerminalPolicies
    /\ bindPolicy' = bp
    /\ terminalPolicy' = tp
    /\ admitted' = FALSE
    /\ UNCHANGED <<reqOrigin, forwardedHeaderSpoof, authKind, authPerson,
                   authSignIn, revokedSignIns, routeClass, callerRole,
                   callerPerson, callerSession, targetCaller, targetSession,
                   mayAskAdmitted, inviteSecretInFrag>>

RevokeSignIn(sid) ==
    /\ sid \in SignIns
    /\ revokedSignIns' = revokedSignIns \cup {sid}
    /\ admitted' = FALSE
    /\ UNCHANGED <<bindPolicy, terminalPolicy, reqOrigin, forwardedHeaderSpoof,
                   authKind, authPerson, authSignIn, routeClass, callerRole,
                   callerPerson, callerSession, targetCaller, targetSession,
                   mayAskAdmitted, inviteSecretInFrag>>

\* AdmitRequest ignores spoofed X-Forwarded-* headers and enforces remote auth & PTY opt-in.
AdmitRequest(origin, spoof, aKind, aPerson, aSignIn, rClass) ==
    /\ origin \in Origins
    /\ spoof \in BOOLEAN
    /\ aKind \in {"ANON", "BEARER"}
    /\ aPerson \in Persons \cup {NONE}
    /\ aSignIn \in SignIns \cup {NONE}
    /\ rClass \in RouteClasses
    /\ (aKind = "BEARER" => aPerson \in Persons /\ aSignIn \in SignIns)
    /\ reqOrigin' = origin
    /\ forwardedHeaderSpoof' = spoof
    /\ authKind' = aKind
    /\ authPerson' = aPerson
    /\ authSignIn' = aSignIn
    /\ routeClass' = rClass
    /\ LET validBearer == (aKind = "BEARER" /\ aSignIn \notin revokedSignIns)
           remoteAllowed == (bindPolicy = "ALLOW_REMOTE" /\ validBearer)
           ptyAllowed == (terminalPolicy = "ALLOW_REMOTE_TERMINAL" /\ aPerson \in Owners)
       IN admitted' =
            IF origin = "LOOPBACK" THEN TRUE
            ELSE IF rClass = "PUBLIC" THEN (bindPolicy = "ALLOW_REMOTE")
            ELSE IF rClass = "PTY_TERMINAL" THEN (remoteAllowed /\ ptyAllowed)
            ELSE remoteAllowed
    /\ UNCHANGED <<bindPolicy, terminalPolicy, revokedSignIns, callerRole,
                   callerPerson, callerSession, targetCaller, targetSession,
                   mayAskAdmitted, inviteSecretInFrag>>

\* MayAsk enforces the trust boundary for SessionAccess queries.
CheckMayAsk(role, cPerson, cSession, tCaller, tSession) ==
    /\ role \in CallerRoles
    /\ cPerson \in Persons \cup {NONE}
    /\ cSession \in Sessions \cup {NONE}
    /\ tCaller \in Persons \cup {NONE}
    /\ tSession \in Sessions \cup {NONE}
    /\ callerRole' = role
    /\ callerPerson' = cPerson
    /\ callerSession' = cSession
    /\ targetCaller' = tCaller
    /\ targetSession' = tSession
    /\ mayAskAdmitted' =
         CASE role = "SERVER" -> TRUE
           [] role = "PERSON" -> (cPerson # NONE /\ cPerson = tCaller)
           [] role = "WORKER" -> (cSession # NONE /\ cSession = tSession)
    /\ UNCHANGED <<bindPolicy, terminalPolicy, reqOrigin, forwardedHeaderSpoof,
                   authKind, authPerson, authSignIn, revokedSignIns, routeClass,
                   admitted, inviteSecretInFrag>>

Next ==
    \/ \E bp \in BindPolicies, tp \in TerminalPolicies : SetPolicies(bp, tp)
    \/ \E sid \in SignIns : RevokeSignIn(sid)
    \/ \E o \in Origins, sp \in BOOLEAN, ak \in {"ANON", "BEARER"},
          ap \in Persons \cup {NONE}, as \in SignIns \cup {NONE}, rc \in RouteClasses :
          AdmitRequest(o, sp, ak, ap, as, rc)
    \/ \E r \in CallerRoles, cp \in Persons \cup {NONE}, cs \in Sessions \cup {NONE},
          tc \in Persons \cup {NONE}, ts \in Sessions \cup {NONE} :
          CheckMayAsk(r, cp, cs, tc, ts)

Spec == Init /\ [][Next]_vars

\* --- Safety Invariants ---

NoUnauthenticatedRemoteAccess ==
    (admitted /\ reqOrigin # "LOOPBACK" /\ routeClass # "PUBLIC") =>
        (authKind = "BEARER" /\ authSignIn \notin revokedSignIns /\ bindPolicy = "ALLOW_REMOTE")

NoRemoteTerminalWithoutOptIn ==
    (admitted /\ reqOrigin # "LOOPBACK" /\ routeClass = "PTY_TERMINAL") =>
        (terminalPolicy = "ALLOW_REMOTE_TERMINAL" /\ authPerson \in Owners)

SpoofedForwardedHeadersIgnored ==
    (forwardedHeaderSpoof /\ reqOrigin # "LOOPBACK" /\ routeClass # "PUBLIC" /\ authKind = "ANON") =>
        ~admitted

MayAskTrustBoundary ==
    mayAskAdmitted =>
        ( \/ callerRole = "SERVER"
          \/ (callerRole = "PERSON" /\ callerPerson = targetCaller /\ callerPerson # NONE)
          \/ (callerRole = "WORKER" /\ callerSession = targetSession /\ callerSession # NONE) )

InviteSecretFragmentOnly ==
    inviteSecretInFrag = TRUE
================================================================================
