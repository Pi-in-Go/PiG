--------------------- MODULE MultiLaneCredentialIsolation ----------------------
EXTENDS FiniteSets

CONSTANTS
    Lanes,
    Vaults,
    Principals,
    Nonces,
    Flows,
    NONE

VARIABLES
    activeVault,       \* Vaults
    migrationStage,    \* "NONE" | "PREPARING" | "VERIFIED" | "SWITCHED"
    readableVaults,    \* SUBSET Vaults
    credLane,          \* Function [Vaults -> Lanes]
    lastKeyOk,         \* BOOLEAN
    lastKeyVault,      \* Vaults \cup {NONE}
    lastReadOk,        \* BOOLEAN
    lastReadReqLane,   \* Lanes
    lastReadCredLane,  \* Lanes
    oauthPrincipal,    \* Function [Flows -> Principals]
    oauthNonce,        \* Function [Flows -> Nonces]
    oauthConsumed,     \* Function [Flows -> BOOLEAN]
    lastOAuthOk,       \* BOOLEAN
    lastOAuthFlow,     \* Flows \cup {NONE}
    lastOAuthCaller,   \* Principals \cup {NONE}
    lastOAuthNonce     \* Nonces \cup {NONE}

vars == <<activeVault, migrationStage, readableVaults, credLane, lastKeyOk,
          lastKeyVault, lastReadOk, lastReadReqLane, lastReadCredLane,
          oauthPrincipal, oauthNonce, oauthConsumed, lastOAuthOk,
          lastOAuthFlow, lastOAuthCaller, lastOAuthNonce>>

MigrationStages == {"NONE", "PREPARING", "VERIFIED", "SWITCHED"}

TypeOK ==
    /\ activeVault \in Vaults
    /\ migrationStage \in MigrationStages
    /\ readableVaults \subseteq Vaults
    /\ DOMAIN credLane = Vaults
    /\ \A v \in Vaults : credLane[v] \in Lanes
    /\ lastKeyOk \in BOOLEAN
    /\ lastKeyVault \in Vaults \cup {NONE}
    /\ lastReadOk \in BOOLEAN
    /\ lastReadReqLane \in Lanes
    /\ lastReadCredLane \in Lanes
    /\ DOMAIN oauthPrincipal = Flows
    /\ \A f \in Flows : oauthPrincipal[f] \in Principals
    /\ DOMAIN oauthNonce = Flows
    /\ \A f \in Flows : oauthNonce[f] \in Nonces
    /\ DOMAIN oauthConsumed = Flows
    /\ \A f \in Flows : oauthConsumed[f] \in BOOLEAN
    /\ lastOAuthOk \in BOOLEAN
    /\ lastOAuthFlow \in Flows \cup {NONE}
    /\ lastOAuthCaller \in Principals \cup {NONE}
    /\ lastOAuthNonce \in Nonces \cup {NONE}

Init ==
    /\ activeVault \in Vaults
    /\ migrationStage = "NONE"
    /\ readableVaults = {activeVault}
    /\ credLane \in [Vaults -> Lanes]
    /\ lastKeyOk = FALSE
    /\ lastKeyVault = NONE
    /\ lastReadOk = FALSE
    /\ lastReadReqLane \in Lanes
    /\ lastReadCredLane = lastReadReqLane
    /\ oauthPrincipal \in [Flows -> Principals]
    /\ oauthNonce \in [Flows -> Nonces]
    /\ oauthConsumed = [f \in Flows |-> FALSE]
    /\ lastOAuthOk = FALSE
    /\ lastOAuthFlow = NONE
    /\ lastOAuthCaller = NONE
    /\ lastOAuthNonce = NONE

\* Advance vault custody migration strictly in NONE -> PREPARING -> VERIFIED -> SWITCHED -> NONE.
AdvanceMigration(nextStage, targetVault) ==
    /\ nextStage \in MigrationStages
    /\ targetVault \in Vaults
    /\ \/ (migrationStage = "NONE" /\ nextStage = "PREPARING")
       \/ (migrationStage = "PREPARING" /\ nextStage = "VERIFIED")
       \/ (migrationStage = "VERIFIED" /\ nextStage = "SWITCHED")
       \/ (migrationStage = "SWITCHED" /\ nextStage = "NONE")
       \/ nextStage = "NONE"
    /\ migrationStage' = nextStage
    /\ IF nextStage = "SWITCHED"
       THEN /\ activeVault' = targetVault
            /\ readableVaults' = readableVaults \cup {targetVault}
       ELSE /\ activeVault' = activeVault
            /\ readableVaults' = readableVaults
    /\ UNCHANGED <<credLane, lastKeyOk, lastKeyVault, lastReadOk,
                   lastReadReqLane, lastReadCredLane, oauthPrincipal,
                   oauthNonce, oauthConsumed, lastOAuthOk, lastOAuthFlow,
                   lastOAuthCaller, lastOAuthNonce>>

\* KeyFor succeeds iff vault is in readableVaults.
QueryKeyFor(v) ==
    /\ v \in Vaults
    /\ lastKeyVault' = v
    /\ lastKeyOk' = (v \in readableVaults)
    /\ UNCHANGED <<activeVault, migrationStage, readableVaults, credLane,
                   lastReadOk, lastReadReqLane, lastReadCredLane,
                   oauthPrincipal, oauthNonce, oauthConsumed, lastOAuthOk,
                   lastOAuthFlow, lastOAuthCaller, lastOAuthNonce>>

\* ReadCredential succeeds iff request lane matches credential lane and vault is readable.
ReadCredential(reqLane, v) ==
    /\ reqLane \in Lanes
    /\ v \in Vaults
    /\ lastReadReqLane' = reqLane
    /\ lastReadCredLane' = credLane[v]
    /\ lastReadOk' = (reqLane = credLane[v] /\ v \in readableVaults)
    /\ UNCHANGED <<activeVault, migrationStage, readableVaults, credLane,
                   lastKeyOk, lastKeyVault, oauthPrincipal, oauthNonce,
                   oauthConsumed, lastOAuthOk, lastOAuthFlow, lastOAuthCaller,
                   lastOAuthNonce>>

\* CompleteOAuth requires matching principal + nonce and single-use consumption.
CompleteOAuth(f, caller, nonce) ==
    /\ f \in Flows
    /\ caller \in Principals
    /\ nonce \in Nonces
    /\ lastOAuthFlow' = f
    /\ lastOAuthCaller' = caller
    /\ lastOAuthNonce' = nonce
    /\ IF ~oauthConsumed[f] /\ oauthPrincipal[f] = caller /\ oauthNonce[f] = nonce
       THEN /\ oauthConsumed' = [oauthConsumed EXCEPT ![f] = TRUE]
            /\ lastOAuthOk' = TRUE
       ELSE /\ oauthConsumed' = oauthConsumed
            /\ lastOAuthOk' = FALSE
    /\ UNCHANGED <<activeVault, migrationStage, readableVaults, credLane,
                   lastKeyOk, lastKeyVault, lastReadOk, lastReadReqLane,
                   lastReadCredLane, oauthPrincipal, oauthNonce>>

Next ==
    \/ \E st \in MigrationStages, v \in Vaults : AdvanceMigration(st, v)
    \/ \E v \in Vaults : QueryKeyFor(v)
    \/ \E l \in Lanes, v \in Vaults : ReadCredential(l, v)
    \/ \E f \in Flows, p \in Principals, n \in Nonces : CompleteOAuth(f, p, n)

Spec == Init /\ [][Next]_vars

\* --- Safety Invariants ---

KeyForOnlyReadableCustodian ==
    lastKeyOk => lastKeyVault \in readableVaults

StrictLaneIsolation ==
    lastReadOk => lastReadReqLane = lastReadCredLane

NoCrossPrincipalOAuthCompletion ==
    lastOAuthOk =>
        /\ lastOAuthFlow \in Flows
        /\ oauthPrincipal[lastOAuthFlow] = lastOAuthCaller
        /\ oauthNonce[lastOAuthFlow] = lastOAuthNonce
        /\ oauthConsumed[lastOAuthFlow] = TRUE

ActiveVaultAlwaysReadable ==
    activeVault \in readableVaults
================================================================================
