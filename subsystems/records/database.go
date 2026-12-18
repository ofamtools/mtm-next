package records

import "ofam.dev/mtm-next/ext/sqlite"

type (
	Database           = sqlite.Database
	DatabaseOptions    = sqlite.DatabaseOptions
	DatabaseResolution = sqlite.DatabaseResolution
	SyncOptions        = sqlite.SyncOptions
	SyncReport         = sqlite.SyncReport
)

const (
	LegacyOnly    = sqlite.LegacyOnly
	BothExist     = sqlite.BothExist
	BothOutOfSync = sqlite.BothOutOfSync
)

func ResolveDatabase(options DatabaseOptions) (DatabaseResolution, error) {
	return sqlite.ResolveDatabase(options)
}

func SnapshotDatabase(options DatabaseOptions, dstPath string) error {
	return sqlite.SnapshotDatabase(options, dstPath)
}

func VerifyDatabase(path string) error { return sqlite.VerifyDatabase(path) }

func InspectDatabase(path string) (Database, error) { return sqlite.InspectDatabase(path) }

func DiscoverDatabases(home, configured, active string) ([]Database, error) {
	return sqlite.DiscoverDatabases(home, configured, active)
}

func SyncDatabases(source, target string, options SyncOptions) (SyncReport, error) {
	return sqlite.SyncDatabases(source, target, options)
}
