//go:build e2e

package server

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
)

// startProfiles records a CPU profile of the whole process into dir and returns
// a function that stops it and adds the heap and allocation profiles. The
// files are <pid>.cpu.pprof, <pid>.heap.pprof and <pid>.allocs.pprof; ci/profile.sh
// merges the files of all test processes.
func startProfiles(dir string) (stop func(), err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	name := func(kind string) string {
		return filepath.Join(dir, fmt.Sprintf("%d.%s.pprof", os.Getpid(), kind))
	}
	cpu, err := os.Create(name("cpu"))
	if err != nil {
		return nil, err
	}
	if err := pprof.StartCPUProfile(cpu); err != nil {
		cpu.Close()
		return nil, err
	}
	return func() {
		pprof.StopCPUProfile()
		cpu.Close()
		runtime.GC() // the heap profile shows what is still in use
		for _, kind := range []string{"heap", "allocs"} {
			f, err := os.Create(name(kind))
			if err != nil {
				continue
			}
			_ = pprof.Lookup(kind).WriteTo(f, 0)
			f.Close()
		}
	}, nil
}
