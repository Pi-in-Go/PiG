package server

import (
	"errors"
	"net/http"
	goruntime "runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/hostbridge"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roambackup"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamcore"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamharness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamproviders"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamsecrets"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamsessions"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamsignin"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamthings"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/subagents"
	"github.com/Pi-in-Go/PiG/durable"
	durablecodemode "github.com/Pi-in-Go/PiG/durable/codemode"
)

const maxSlice8BodyBytes = 64 * 1024

// handleP4ThingsSummary serves GET /api/p4/things/summary (AudienceSignedIn).
// Wires internal/roamthings rungs, labels, places, and page metadata.
func (s *Server) handleP4ThingsSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rungs := make([]map[string]any, 0, len(roamthings.Rungs))
	for _, rg := range roamthings.Rungs {
		rungs = append(rungs, map[string]any{
			"rung":  rg,
			"word":  roamthings.RungWord[rg],
			"valid": rg.Valid(),
		})
	}
	sampleLabel := roamthings.Labelled("Workspace", "workspace")
	if rawName := strings.TrimSpace(r.URL.Query().Get("label")); rawName != "" {
		sampleLabel = roamthings.Labelled(rawName, strings.ToLower(rawName))
	}
	kinds := []string{"pi.things.workspace", "pi.sessions.session"}
	if rawKinds := strings.TrimSpace(r.URL.Query().Get("kinds")); rawKinds != "" {
		parts := strings.Split(rawKinds, ",")
		filtered := make([]string, 0, len(parts))
		for _, part := range parts {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				filtered = append(filtered, trimmed)
			}
		}
		if len(filtered) > 0 {
			kinds = filtered
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":              roamthings.PluginName,
		"rungs":               rungs,
		"manageCount":         len(roamthings.EveryManage),
		"pageMessageCount":    len(roamthings.PageMessageCatalog),
		"defaultListPageSize": roamthings.DefaultListPageSize,
		"readAllPageSize":     roamthings.ReadAllPageSize,
		"thingPlaceContract":  roamthings.ThingPlaceContractName,
		"thingPagesRegistry":  roamthings.ThingPagesRegistryName,
		"sampleLabel":         sampleLabel,
		"formattedKinds":      roamthings.FormatRolePlacesKinds(kinds),
	})
}

// handleP4APIV1Info serves GET /api/p4/api-v1/info (AudienceSignedIn).
// Wires internal/roamapi shared agent names, control, IDs, routes, and viewport helpers.
func (s *Server) handleP4APIV1Info(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	width := 1024
	if rawW := strings.TrimSpace(q.Get("width")); rawW != "" {
		n, err := strconv.Atoi(rawW)
		if err != nil || n < 0 || n > 16384 {
			writeJSONError(w, http.StatusBadRequest, "invalid width")
			return
		}
		width = n
	}
	viewID := strings.TrimSpace(q.Get("view"))
	if viewID == "" {
		viewID = "things.what"
	}
	folder := strings.TrimSpace(q.Get("folder"))
	if folder == "" {
		folder = "/workspace"
	}
	kindName := strings.TrimSpace(q.Get("kind"))
	if kindName == "" {
		kindName = "pi.things.workspace"
	}
	verb := strings.TrimSpace(q.Get("verb"))
	if verb == "" {
		verb = "open"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"apiName":              roamapi.APIName,
		"apiVersion":           roamapi.APIVersion,
		"agentKind":            roamapi.AgentKind(kindName),
		"agentTool":            roamapi.AgentTool(kindName, verb),
		"builtInProviderCount": len(roamapi.BuiltInProviderIDs),
		"narrowViewportQuery":  roamapi.NarrowViewportQuery,
		"isNarrowViewport":     roamapi.IsNarrowViewport(width),
		"viewIDValid":          roamapi.IsValidViewID(viewID),
		"folderPathValid":      roamapi.IsValidFolderPath(folder),
		"homePath":             roamapi.HomePath(nil, nil),
		"piMarkCellCount":      len(roamapi.PiMarkCells),
		"invitePath":           roamapi.InvitePath,
		"signOutPath":          roamapi.SignOutPath,
	})
}

// handleP4CoreDaemons serves GET /api/p4/core/daemons (AudienceOwner).
// Wires internal/roamcore app, daemons, installable specs, and markdown engines metadata
// without reading real host $HOME or leaking environment secrets.
func (s *Server) handleP4CoreDaemons(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sys, sysOK := roamcore.SystemOfGo(goruntime.GOOS, goruntime.GOARCH)
	var daemonsResolved *roamcore.PiEnvDaemons
	if sysOK {
		daemonsResolved, _ = roamcore.DaemonsOf(roamcore.DaemonPlaces{System: &sys})
	}
	installablePaths := make([]string, 0, len(roamcore.InstallableFileSpecs))
	for _, spec := range roamcore.InstallableFileSpecs {
		installablePaths = append(installablePaths, spec.Path)
	}
	diagramSources := make([]string, 0, len(roamcore.DiagramSources))
	for src := range roamcore.DiagramSources {
		diagramSources = append(diagramSources, src)
	}
	sort.Strings(diagramSources)

	writeJSON(w, http.StatusOK, map[string]any{
		"api":               roamcore.API,
		"systemSupported":   sysOK,
		"system":            sys,
		"localDaemonFound":  daemonsResolved != nil && daemonsResolved.Local != "",
		"installableCount":  len(roamcore.InstallableFileSpecs),
		"installablePaths":  installablePaths,
		"diagramSources":    diagramSources,
		"codingTools":       roamcore.CodingTools,
		"serverModuleCount": len(roamcore.ServerModules),
		"workerModuleCount": len(roamcore.WorkerModules),
		"plugins": map[string]any{
			"runner":           roamcore.RunnerPluginName,
			"notes":            roamcore.NotesPluginName,
			"tools":            roamcore.ToolsPluginName,
			"page":             roamcore.PagePluginName,
			"notesMessages":    len(roamcore.NotesMessageKeys),
			"toolsMessages":    len(roamcore.ToolsMessageKeys),
			"pageMessages":     len(roamcore.PageMessageKeys),
			"codingToolsKind":  roamcore.CodingToolsKindName,
			"baseRecordMs":     roamcore.BaseRecordMS,
			"forcedExitMs":     roamcore.ForcedExitMS,
			"codemodeWorkerJs": roamcore.CodemodeWorkerFile,
		},
	})
}

// handleP4HarnessTools serves GET /api/p4/harness/tools (AudienceOwner).
// Wires internal/roamharness ToolNames, AllowedTools, ReplyTool, and thing-harness metadata.
func (s *Server) handleP4HarnessTools(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	var snap durable.RegistrySnapshot
	if s.cfg.Runtime != nil {
		if reg := s.cfg.Runtime.DurableRegistry(); reg != nil {
			snap = reg.Snapshot()
		}
	}
	var cmExt *durable.Extension
	replyExtensionActive := false
	if snap != nil {
		for _, ext := range snap.Installed() {
			if ext == nil {
				continue
			}
			if roamharness.IsReplyExtension(ext.Name) {
				replyExtensionActive = true
			}
			if cmExt == nil {
				if ext.Name == durablecodemode.ToolName {
					cmExt = ext
				} else {
					for _, tr := range ext.Tools {
						if tr != nil && tr.ToolSchema.Name == durablecodemode.ToolName {
							cmExt = ext
							break
						}
					}
				}
			}
		}
	}

	var allowlist roamharness.ToolsAllowlist
	if rawAllow, present := q["allow"]; present {
		allowlist = []string{}
		for _, entry := range rawAllow {
			for _, part := range strings.Split(entry, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					allowlist = append(allowlist, trimmed)
				}
			}
		}
	}
	allowedRes := roamharness.AllowedTools(allowlist, snap, cmExt)
	grantedNames := make([]string, 0, len(allowedRes.Tools))
	for _, tr := range allowedRes.Tools {
		grantedNames = append(grantedNames, tr.ToolSchema.Name)
	}

	checkTool := strings.TrimSpace(q.Get("checkTool"))
	if checkTool == "" {
		checkTool = "read"
	}
	refusal := roamharness.ToolNameRefusal(
		roamharness.NamedTool{Name: checkTool},
		roamharness.ToolNaming{Kind: roamharness.ToolNamingFree},
	)

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":               roamharness.PluginName,
		"replyTool":            roamharness.ReplyTool,
		"subagentTool":         roamharness.SubagentTool,
		"openTool":             roamharness.OpenToolName,
		"removeTool":           roamharness.RemoveToolName,
		"renameTool":           roamharness.RenameToolName,
		"workspaceTools":       roamharness.WorkspaceTools,
		"thingPartsRegistry":   roamharness.ThingHarnessParts.Name,
		"ifacePartsRegistry":   roamharness.InterfaceHarnessParts.Name,
		"kindToolsRegistry":    roamharness.KindTools.Name,
		"messageCount":         len(roamharness.EnglishCatalog),
		"allowedCleared":       allowedRes.Cleared,
		"allowedCodemode":      allowedRes.Codemode && cmExt != nil,
		"allowedToolNames":     grantedNames,
		"checkedTool":          checkTool,
		"checkedToolRefusal":   refusal,
		"replyExtensionActive": replyExtensionActive,
		"cliExtensions":        s.cliExtensionDiagnostics(),
	})
}

// handleP4SessionsNaming serves GET and POST /api/p4/sessions/naming (AudienceOwner, guardMutation on POST).
// Wires internal/roamsessions FirstMessageName/NameFrom, time-ago, and status MarkOf.
func (s *Server) handleP4SessionsNaming(w http.ResponseWriter, r *http.Request) {
	nowMs := roamsessions.EpochMs(time.Now().UnixMilli())
	switch r.Method {
	case http.MethodGet:
		q := r.URL.Query()
		said := q.Get("said")
		if said == "" {
			said = "Inspect   project\tstructure\nand summarize"
		}
		attention := strings.TrimSpace(q.Get("attention"))
		locale := strings.TrimSpace(q.Get("locale"))
		if locale == "" {
			locale = "en"
		}
		ageMs := int64(5 * roamsessions.MinuteMs)
		if rawAge := strings.TrimSpace(q.Get("ageMs")); rawAge != "" {
			n, err := strconv.ParseInt(rawAge, 10, 64)
			if err != nil || n < 0 {
				writeJSONError(w, http.StatusBadRequest, "invalid ageMs")
				return
			}
			ageMs = n
		}
		timeAgo, hasTime := roamsessions.FormatTimeAgo(nowMs-roamsessions.EpochMs(ageMs), nowMs, locale)
		status := roamsessions.MarkOf(roamsessions.RowStatus{Attention: attention})
		writeJSON(w, http.StatusOK, map[string]any{
			"plugin":         roamsessions.PluginName,
			"name":           roamsessions.NameFrom(said),
			"maxLength":      roamsessions.FirstMessageNameMax,
			"namingPageSize": roamsessions.NamingPageSize,
			"herePageSize":   roamsessions.HerePageSize,
			"status":         status,
			"timeAgo":        timeAgo,
			"hasTimeAgo":     hasTime,
			"locale":         locale,
		})
	case http.MethodPost:
		var req struct {
			Said       string `json:"said"`
			Attention  string `json:"attention,omitempty"`
			ReadAt     *int64 `json:"readAt,omitempty"`
			AnsweredAt *int64 `json:"answeredAt,omitempty"`
			AgeMs      *int64 `json:"ageMs,omitempty"`
			Locale     string `json:"locale,omitempty"`
		}
		if status, msg := decodeLimitedJSON(r, maxSlice8BodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		if strings.TrimSpace(req.Said) == "" {
			writeJSONError(w, http.StatusBadRequest, "said is required")
			return
		}
		locale := strings.TrimSpace(req.Locale)
		if locale == "" {
			locale = "en"
		}
		row := roamsessions.RowStatus{Attention: strings.TrimSpace(req.Attention)}
		if req.ReadAt != nil {
			row.Marks = map[string]any{roamsessions.ReadAtMarkName: *req.ReadAt}
		}
		if req.AnsweredAt != nil {
			row.Summary = map[string]any{"answeredAt": *req.AnsweredAt}
		}
		var timeAgo string
		var hasTime bool
		if req.AgeMs != nil {
			if *req.AgeMs < 0 {
				writeJSONError(w, http.StatusBadRequest, "ageMs must be non-negative")
				return
			}
			timeAgo, hasTime = roamsessions.FormatTimeAgo(nowMs-roamsessions.EpochMs(*req.AgeMs), nowMs, locale)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"plugin":     roamsessions.PluginName,
			"name":       roamsessions.NameFrom(req.Said),
			"maxLength":  roamsessions.FirstMessageNameMax,
			"status":     roamsessions.MarkOf(row),
			"timeAgo":    timeAgo,
			"hasTimeAgo": hasTime,
			"locale":     locale,
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleP4ProvidersOffers serves GET /api/p4/providers/offers (AudienceOwner).
// Report counts and public catalog metadata without exposing configured model rows.
func (s *Server) handleP4ProvidersOffers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var held map[string]bool
	if s.cfg.Runtime != nil {
		keys, err := s.cfg.Runtime.OpenVaultSecretKeys(r.Context())
		if err != nil {
			s.recordLog("error", "server", "provider offers vault lookup failed: "+err.Error())
			writeJSONError(w, http.StatusServiceUnavailable, "provider offers unavailable")
			return
		}
		held = keys
	}

	var rows []roamproviders.ProviderRows
	indexByProvider := make(map[string]int)
	if err := s.visitInProcessCatalog(held, func(cm catalogModel) {
		idx, ok := indexByProvider[cm.Provider]
		if !ok {
			idx = len(rows)
			indexByProvider[cm.Provider] = idx
			rows = append(rows, roamproviders.ProviderRows{
				Provider:     roamproviders.ProviderID(cm.Provider),
				Name:         cm.DisplayName,
				ProviderName: cm.ProviderName,
			})
		}
		rows[idx].Models = append(rows[idx].Models, roamproviders.ModelInfo{
			Model:         roamproviders.ModelID(cm.Model),
			Name:          cm.Name,
			Reasoning:     cm.Thinking,
			ContextWindow: cm.ContextWindow,
		})
	}); err != nil {
		s.recordLog("error", "server", "provider offers catalog lookup failed: "+err.Error())
		writeJSONError(w, http.StatusServiceUnavailable, "provider offers unavailable")
		return
	}

	kindNames := make([]string, 0, len(roamproviders.BuiltInModelProviders))
	for _, kind := range roamproviders.BuiltInModelProviders {
		if kind != nil {
			kindNames = append(kindNames, kind.Name)
		}
	}
	sort.Strings(kindNames)

	q := r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	filtered := rows
	if query != "" {
		filtered = roamproviders.FilteredRows(rows, query)
	}
	levels := roamproviders.MatchingLevels(strings.TrimSpace(q.Get("level")))

	filteredModelCount := 0
	for _, row := range filtered {
		filteredModelCount += len(row.Models)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":             roamproviders.PluginName,
		"interfaceName":      roamproviders.ModelProviderV1.Name,
		"builtInCount":       len(kindNames),
		"builtInKinds":       kindNames,
		"tickRungs":          roamproviders.ModelProviderTickRungs,
		"filteredRowCount":   len(filtered),
		"filteredModelCount": filteredModelCount,
		"matchingLevelCount": len(levels),
		"secretsIncluded":    false,
	})
}

// handleP4SecretsVaultSelection serves GET /api/p4/secrets/vault-selection (AudienceOwner).
// Reports read-only open primary metadata for an already-open runtime secrets vault without
// reading key material, inferring cryptographic validity, provisioning, or fabricating migration state.
func (s *Server) handleP4SecretsVaultSelection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	selectionAvailable := false
	keyPresent := false
	primaryVaultName := ""

	if s.cfg.Runtime != nil {
		status, err := s.cfg.Runtime.SecretsVaultStatus()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if status.Available {
			selectionAvailable = true
			keyPresent = status.KeyPresent
			primaryVaultName = status.Vault
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":              roamsecrets.PluginName,
		"owner":               roamsecrets.SecretsOwner,
		"vaultInterface":      roamsecrets.VaultV1.Name,
		"fileVaultKind":       roamsecrets.FileVaultKind.Name,
		"backendsRegistry":    roamsecrets.VaultBackends.Name,
		"maxSecretValueBytes": roamsecrets.MaxSecretValueBytes,
		"secretKeyBytes":      roamsecrets.SecretKeyBytes,
		"selectionAvailable":  selectionAvailable,
		"keyPresent":          keyPresent,
		"primaryVaultName":    primaryVaultName,
		"messagesNamespace":   roamsecrets.Messages.Namespace,
		"secretValuesExposed": false,
	})
}

// handleP4HostBridgeSpec serves GET /api/p4/host-bridge/spec (AudienceSignedIn).
// Wires internal/hostbridge conformance spec counts, routeKeys, safe-areas, and controls metadata.
func (s *Server) handleP4HostBridgeSpec(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	spec := hostbridge.BuildConformanceSpec()
	safeAreaNames := make([]string, 0, len(hostbridge.SafeAreaProperties))
	for _, prop := range hostbridge.SafeAreaProperties {
		safeAreaNames = append(safeAreaNames, prop.Name)
	}
	routeKeyProbe := strings.TrimSpace(r.URL.Query().Get("routeKey"))
	if routeKeyProbe == "" {
		routeKeyProbe = "/w/pi/view/things.what"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":                   hostbridge.PluginName,
		"spec":                     spec.Spec,
		"version":                  spec.Version,
		"hostMessageCount":         len(spec.HostMessages),
		"pageMessageCount":         len(spec.PageMessages),
		"routeKeyCount":            len(spec.RouteKeys),
		"traceCount":               len(spec.Traces),
		"windowTraceCount":         len(spec.WindowTraces),
		"safeAreaProperties":       safeAreaNames,
		"interactiveSelectorCount": len(hostbridge.InteractiveSelectors),
		"routeKeyProbe":            routeKeyProbe,
		"routeKeyValid":            hostbridge.IsRouteKey(routeKeyProbe),
	})
}

// handleP4EnvironmentsLocal serves GET /api/p4/environments/local (AudienceOwner).
// Wires internal/environments ThisDevice, LocalMode, and MachineSettingsParts safe metadata
// without dumping process environment variables or host secrets.
func (s *Server) handleP4EnvironmentsLocal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	localMode, err := environments.LocalModeOf("")
	localModeValid := err == nil

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":                   environments.PluginName,
		"thisDeviceKind":           environments.ThisDevice.Name,
		"thisDeviceFilesID":        environments.ThisDeviceFilesID,
		"thisDeviceRoot":           environments.ThisDeviceRoot,
		"machineInterface":         environments.MachineV1.Name,
		"machineSettingsRegistry":  environments.MachineSettingsParts.Name,
		"machineHostsRegistry":     environments.MachineHosts.Name,
		"machineEnvsRegistry":      environments.MachineEnvs.Name,
		"machineProcessesRegistry": environments.MachineProcesses.Name,
		"tickRungs":                environments.MachineV1TickRungs,
		"localModeKind":            localMode.Kind,
		"localModeValid":           localModeValid,
		"envVarsDumped":            false,
	})
}

// handleP4BackupCommands serves GET /api/p4/backup/commands (AudienceOwner).
// Wires internal/roambackup Commands, messages, and chunked metadata.
func (s *Server) handleP4BackupCommands(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	cmds := roambackup.NewCommands(roambackup.CommandsOptions{})
	specs := cmds.Specs()
	names := make([]string, 0, len(specs))
	for _, spec := range specs {
		names = append(names, spec.Name)
	}
	pluginTitle, _ := roambackup.Messages.T(roambackup.MsgPlugin)

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":            roambackup.PluginName,
		"backupKind":        roambackup.BackupKind.Name,
		"commands":          names,
		"commandCount":      len(names),
		"chunkBytes":        roambackup.ChunkBytes,
		"listPageSize":      roambackup.ListPageSize,
		"maxPauseMs":        roambackup.MaxPauseMS,
		"messagesNamespace": roambackup.Messages.Namespace,
		"pluginTitle":       pluginTitle,
		"targetsRegistry":   roambackup.BackupTargetsRegistry.Name,
	})
}

// handleP4SubagentsTasks serves GET /api/p4/subagents/tasks (AudienceOwner).
// Returns real Durable task and caller snapshots from the active runtime alongside
// internal/subagents interface metadata, distinguishing an unavailable session from
// an empty one and propagating read errors.
func (s *Server) handleP4SubagentsTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	callerID := strings.TrimSpace(q.Get("conversationId"))
	if callerID == "" {
		callerID = strings.TrimSpace(q.Get("caller"))
	}

	resp := map[string]any{
		"plugin":        subagents.PluginName,
		"toolName":      subagents.SubagentTool,
		"mainSender":    subagents.MainSender,
		"toolsKindName": subagents.SubagentToolsKindName,
		"messageCount":  len(subagents.CatalogKeys()),
	}

	if s.cfg.Runtime == nil {
		if callerID != "" {
			if n, err := strconv.ParseInt(callerID, 10, 64); err != nil || n <= 0 {
				writeJSONError(w, http.StatusBadRequest, "invalid durable conversation id")
				return
			}
		}
		resp["sessionAvailable"] = false
		resp["callers"] = []runtime.DurableTaskCallerView{}
		resp["tasks"] = []runtime.DurableTaskView{}
		resp["taskCount"] = 0
		resp["liveTaskCount"] = 0
		resp["subagentTaskCount"] = 0
		resp["liveSubagentCount"] = 0
		resp["namedCount"] = 0
		resp["unsettledSubmissions"] = 0
		writeJSON(w, http.StatusOK, resp)
		return
	}

	snap, err := s.cfg.Runtime.SnapshotDurableSubagentTasks(r.Context(), callerID)
	if err != nil {
		switch {
		case errors.Is(err, runtime.ErrInvalidDurableConversationID):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, runtime.ErrDurableConversationNotFound):
			writeJSONError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, runtime.ErrDurableSessionUnavailable):
			resp["sessionAvailable"] = false
			resp["callers"] = []runtime.DurableTaskCallerView{}
			resp["tasks"] = []runtime.DurableTaskView{}
			resp["taskCount"] = 0
			resp["liveTaskCount"] = 0
			resp["subagentTaskCount"] = 0
			resp["liveSubagentCount"] = 0
			resp["namedCount"] = 0
			resp["unsettledSubmissions"] = 0
			writeJSON(w, http.StatusOK, resp)
		default:
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	resp["sessionAvailable"] = true
	resp["scheduling"] = snap.Scheduling
	resp["callers"] = snap.Callers
	resp["tasks"] = snap.Tasks
	resp["taskCount"] = snap.TaskCount
	resp["liveTaskCount"] = snap.LiveTaskCount
	resp["subagentTaskCount"] = snap.SubagentTaskCount
	resp["liveSubagentCount"] = snap.LiveSubagentCount
	resp["namedCount"] = snap.NamedSubagentCount
	resp["unsettledSubmissions"] = snap.UnsettledSubmits
	if snap.SelectedCaller != nil {
		resp["selectedCaller"] = snap.SelectedCaller
		resp["hostTopLevel"] = snap.SelectedCaller.TopLevel
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleP4SignInSummary serves GET /api/p4/sign-in/summary (AudienceSignedIn).
// Returns public-safe metadata plus aggregate sign-in counts visible to the caller
// without exposing any person identities, subjects, or credentials.
func (s *Server) handleP4SignInSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	available, scope, countedPeople, activeSignIns, err := s.signInSummaryForCaller(r)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":            roamsignin.PluginName,
		"pageSignInStorage": roamsignin.PageSignInStorage,
		"mySignInsContract": roamsignin.MySignIns.Name,
		"peopleContract":    roamsignin.PeopleSignIns.Name,
		"messagesNamespace": roamsignin.Messages.Namespace,
		"available":         available,
		"scope":             scope,
		"countedPeople":     countedPeople,
		"activeSignIns":     activeSignIns,
		"tokensExposed":     false,
	})
}

func (s *Server) signInSummaryForCaller(r *http.Request) (available bool, scope string, countedPeople int, activeSignIns int, err error) {
	if s.cfg.Runtime == nil {
		return false, "unavailable", 0, 0, nil
	}
	client := s.cfg.Runtime.SignInsClient()
	if client == nil {
		return false, "unavailable", 0, 0, nil
	}

	const pageSize = 200
	if s.isOwner(r) {
		scope = "all"
		seenPeople := make(map[string]struct{})
		after := ""
		for {
			page, next, pageErr := client.AllRows(r.Context(), pageSize, after)
			if pageErr != nil {
				return true, scope, 0, 0, pageErr
			}
			for _, row := range page {
				if row.Principal.Kind != "person" || row.Principal.Person == "" {
					continue
				}
				seenPeople[string(row.Principal.Person)] = struct{}{}
				activeSignIns++
			}
			if next == "" || len(page) == 0 {
				break
			}
			after = next
		}
		return true, scope, len(seenPeople), activeSignIns, nil
	}

	caller, _, ok := s.callerForRequest(r)
	if !ok || caller.Person == "" {
		return false, "unavailable", 0, 0, nil
	}
	scope = "self"
	after := ""
	for {
		page, next, pageErr := client.RowsOfPersonByLastUse(r.Context(), caller.Person, pageSize, after)
		if pageErr != nil {
			return true, scope, 0, 0, pageErr
		}
		for _, row := range page {
			if row.Principal.Kind != "person" || string(row.Principal.Person) != caller.Person {
				continue
			}
			activeSignIns++
		}
		if next == "" || len(page) == 0 {
			break
		}
		after = next
	}
	if activeSignIns > 0 {
		countedPeople = 1
	}
	return true, scope, countedPeople, activeSignIns, nil
}
