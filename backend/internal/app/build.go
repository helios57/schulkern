package app

import "runtime/debug"

// Build is the build ID the installation reports (WhoAmI, every feedback item): the short commit
// SHA that Go stamped into the binary, with "+dirty" when the tree had changes, or "dev" for a build
// without version control information. The image build sets it at link time instead
// (-ldflags "-X github.com/helios57/schulkern/backend/internal/app.buildStamp=<sha>", deploy/Dockerfile),
// because the image is built from a source tree without .git.
func Build() string {
	if buildStamp != "" {
		return buildStamp
	}
	return buildID(debug.ReadBuildInfo())
}

// buildStamp is set by the linker in the image build; empty otherwise.
var buildStamp string

// seedStamp says which example data the binary holds (internal/seed/stamp.sh), set by the linker in the image build; empty otherwise.
var seedStamp string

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
