package app

import "runtime/debug"

// Build is the build ID the installation reports (WhoAmI, every feedback item): the short commit
// SHA that Go stamped into the binary, with "+dirty" when the tree had changes, or "dev" for a build
// without version control information.
func Build() string { return buildID(debug.ReadBuildInfo()) }

func buildID(info *debug.BuildInfo, ok bool) string {
	if !ok {
		return "dev"
	}
	var revision, modified string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			modified = s.Value
		}
	}
	if len(revision) < 7 {
		return "dev"
	}
	if modified == "true" {
		return revision[:7] + "+dirty"
	}
	return revision[:7]
}
