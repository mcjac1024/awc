package daemon

import (
	"os"
	"strconv"
)

// managedGenerationFromEnv carries the binding generation the manager assigned
// to this worker. Legacy executors leave it unset and keep the old handshake.
func managedGenerationFromEnv() int64 {
	value, err := strconv.ParseInt(os.Getenv("AWC_WORKER_GENERATION"), 10, 64)
	if err != nil || value <= 0 {
		return 0
	}
	return value
}
