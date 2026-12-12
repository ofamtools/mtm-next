package daemon

import mtmdaemon "ofam.dev/mtm-next/daemon"

// ProbeProcess reads a local process's executable and arguments after checking
// existence with signal zero. A caller can still verify existence alone when
// ps cannot inspect an existing process.
func ProbeProcess(pid int) (comm, args string, exists bool) {
	return mtmdaemon.ProbeProcess(pid)
}

// HarnessCommand resolves a recorded harness ID using the same launch config.
func HarnessCommand(id string) string {
	return mtmdaemon.HarnessCommand(mtmdaemon.DefaultConfigDir(), id)
}

// ProcessMatchesCommand compares executable names only. Shell command payloads
// and Node script entry points can identify wrapped processes. Other arguments
// cannot serve as executable identities.
func ProcessMatchesCommand(runningComm, runningArgs, expectedCommand, expectedHarness string) bool {
	return mtmdaemon.ProcessMatchesCommand(runningComm, runningArgs, expectedCommand, expectedHarness)
}
