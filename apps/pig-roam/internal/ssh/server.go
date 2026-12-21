package ssh

// ServerFacetOptions configures all server-side SSH plugin services.
type ServerFacetOptions struct {
	AccessOptions
	Things     ThingsAccess
	Lifecycle  MachineLifecycle
	Connector  ConnectorDeps
	ConfigPath string
	SSHBin     string
}

// ServerFacet wires all server-side services of the ssh plugin: Store, Access, HostService,
// DraftService, ConfigHostsService, TargetsService, and the MachineHosts Connector.
// Upstream: apps/p4/plugins/ssh/server.ts.
type ServerFacet struct {
	Store       Store
	Access      *Access
	Host        *HostService
	Draft       *DraftService
	ConfigHosts *ConfigHostsService
	Targets     *TargetsService
	Connector   MachineConnector
}

// NewServerFacet constructs and wires the server-side SSH plugin facet.
func NewServerFacet(opts ServerFacetOptions) (*ServerFacet, error) {
	store := opts.Store
	if store == nil {
		store = NewMemoryStore()
	}
	accessOpts := opts.AccessOptions
	accessOpts.Store = store
	access, err := NewAccess(accessOpts)
	if err != nil {
		return nil, err
	}
	return &ServerFacet{
		Store:  store,
		Access: access,
		Host: &HostService{
			Store:     store,
			Access:    access,
			Lifecycle: opts.Lifecycle,
		},
		Draft: NewDraftService(access, opts.Things),
		ConfigHosts: &ConfigHostsService{
			Owners:     opts.Owners,
			ConfigPath: opts.ConfigPath,
			SSHBin:     opts.SSHBin,
		},
		Targets: &TargetsService{
			Access: access,
			Things: opts.Things,
		},
		Connector: SSHConnector(access, opts.Connector),
	}, nil
}

// Close shuts down Access (active tests, staged secrets, masters, broker, agent).
func (f *ServerFacet) Close() error {
	if f == nil || f.Access == nil {
		return nil
	}
	return f.Access.Close()
}
