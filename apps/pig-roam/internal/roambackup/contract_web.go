package roambackup

// RestoreBackupToken is the backup plugin's component token on the page (`pi.backup.restore-backup`):
// the owner's card restoring a new Pi from a backup (shown only for the owner on a new Pi).
// The React component itself (`restore-card.tsx`, `web.tsx`) stays out of scope.
// Upstream: apps/p4/plugins/backup/contract.web.ts (`RestoreBackup`).
var RestoreBackupToken = PluginID("restore-backup")

// RestoreBackupProps describes the empty props taken by the RestoreBackup component (`Record<never, never>`).
// Upstream: apps/p4/plugins/backup/contract.web.ts.
type RestoreBackupProps struct{}
