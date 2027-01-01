--------------------------- MODULE ExportTables -------------------------------
EXTENDS Naturals, Sequences, FiniteSets, TLC

CONSTANTS
    Persons,
    Sessions,
    Vaults,
    NONE

VARIABLE dummy

Origins == {"IN_PROCESS", "LOOPBACK", "REMOTE"}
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

\* Instantiate verified spec modules directly so exported tables cannot drift.
RLP == INSTANCE RemoteLoopbackPrivilege WITH
    Persons <- Persons,
    Sessions <- Sessions,
    NONE <- NONE,
    phase <- dummy,
    reqOrigin <- dummy,
    reqAction <- dummy,
    allowRemote <- dummy,
    allowRemoteTerminal <- dummy,
    authLevel <- dummy,
    trustedCaller <- dummy,
    hostOK <- dummy,
    folderInOpened <- dummy,
    admitted <- dummy,
    callerRole <- dummy,
    callerPerson <- dummy,
    callerSession <- dummy,
    targetCaller <- dummy,
    targetSession <- dummy,
    mayAskAdmitted <- dummy,
    inviteSecretInFrag <- dummy,
    inviteSecretInQuery <- dummy

CSA == INSTANCE ChordSyncApplyOrdering WITH
    MaxSeq <- 3,
    MaxEpoch <- 2,
    NONE <- 0,
    nextSeq <- dummy,
    publishedSeq <- dummy,
    diskSeq <- dummy,
    pendingWrite <- dummy,
    reporterEpoch <- dummy,
    serverEpoch <- dummy,
    reporterState <- dummy,
    holdingState <- dummy,
    lastPublishState <- dummy

MLC == INSTANCE MultiLaneCredentialIsolation WITH
    Lanes <- {"lane1", "lane2"},
    Vaults <- Vaults,
    Principals <- Persons,
    Nonces <- {"n1"},
    Flows <- {"f1"},
    NONE <- NONE,
    activeVault <- dummy,
    migrationStage <- dummy,
    migrationSource <- dummy,
    readableVaults <- dummy,
    credLane <- dummy,
    lastKeyOk <- dummy,
    lastKeyVault <- dummy,
    lastReadOk <- dummy,
    lastReadReqLane <- dummy,
    lastReadCredLane <- dummy,
    oauthPrincipal <- dummy,
    oauthNonce <- dummy,
    oauthConsumed <- dummy,
    lastOAuthOk <- dummy,
    lastOAuthFlow <- dummy,
    lastOAuthCaller <- dummy,
    lastOAuthNonce <- dummy

BoolStr(b) == IF b THEN "true" ELSE "false"

EmitAdmit ==
    \A o \in Origins, act \in Actions, ar \in BOOLEAN, art \in BOOLEAN,
       al \in AuthLevels, tc \in BOOLEAN, hk \in BOOLEAN, fk \in BOOLEAN :
        PrintT(
            "ADMIT|" \o o \o "|" \o act \o "|" \o BoolStr(ar) \o "|" \o BoolStr(art) \o "|" \o
            al \o "|" \o BoolStr(tc) \o "|" \o BoolStr(hk) \o "|" \o BoolStr(fk) \o "|" \o
            BoolStr(RLP!AdmitDecision(o, act, ar, art, al, tc, hk, fk))
        )

EmitMayAsk ==
    \A r \in CallerRoles, cp \in Persons \cup {NONE}, cs \in Sessions \cup {NONE},
       tc \in Persons \cup {NONE}, ts \in Sessions \cup {NONE} :
        PrintT(
            "MAYASK|" \o r \o "|" \o cp \o "|" \o cs \o "|" \o tc \o "|" \o ts \o "|" \o
            BoolStr(RLP!MayAskDecision(r, cp, cs, tc, ts))
        )

EmitFence ==
    \A sameInc \in BOOLEAN, rowSeq \in 0..2, rk \in {"whole", "changes"},
       repSeq \in 0..3, cur \in BOOLEAN :
        PrintT(
            "FENCE|" \o BoolStr(sameInc) \o "|" \o ToString(rowSeq) \o "|" \o rk \o "|" \o
            ToString(repSeq) \o "|" \o BoolStr(cur) \o "|" \o
            CSA!FenceDecision(sameInc, rowSeq, rk, repSeq, cur)
        )

EmitKeyFor ==
    \A primary \in Vaults, migSrc \in Vaults \cup {NONE}, v \in Vaults :
        PrintT(
            "KEYFOR|" \o primary \o "|" \o migSrc \o "|" \o v \o "|" \o
            BoolStr(MLC!KeyForAllowed(primary, migSrc, v))
        )

EmitMigrate ==
    \A st \in {"NONE", "PREPARING", "VERIFIED", "SWITCHED"},
       cmd \in {"prepare", "verify", "switch", "cancel", "complete"},
       sameV \in BOOLEAN :
        PrintT(
            "MIGRATE|" \o st \o "|" \o cmd \o "|" \o BoolStr(sameV) \o "|" \o
            BoolStr(MLC!AdvanceMigrationValid(st, cmd, sameV))
        )

ExportAll ==
    /\ dummy = NONE
    /\ EmitAdmit
    /\ EmitMayAsk
    /\ EmitFence
    /\ EmitKeyFor
    /\ EmitMigrate

ExportNext == UNCHANGED dummy

================================================================================
