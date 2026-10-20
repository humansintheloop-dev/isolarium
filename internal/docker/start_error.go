package docker

import (
	"fmt"
	"strings"
)

const mountFailureAdvice = "Docker must be allowed to access this path: check Docker Desktop > Settings > Resources > File sharing, " +
	"and on macOS grant Docker Desktop Full Disk Access under System Settings > Privacy & Security. " +
	"Cloud-synced (Dropbox, iCloud, Google Drive) and network directories often cannot be mounted at all.\n" +
	"Re-run with --work-directory set to a directory Docker can mount."

var mountFailureMarkers = []string{
	"error while creating mount source path",
	"Mounts denied",
	"bind source path does not exist",
	"invalid mount config",
}

func describeStartFailure(workDir string, output []byte, err error) error {
	dockerOutput := strings.TrimSpace(string(output))
	if !isMountFailure(dockerOutput) {
		return fmt.Errorf("%w\n%s", err, dockerOutput)
	}
	return fmt.Errorf("docker could not mount the work directory %s (%w)\n%s\n\n%s",
		workDir, err, dockerOutput, mountFailureAdvice)
}

func isMountFailure(dockerOutput string) bool {
	for _, marker := range mountFailureMarkers {
		if strings.Contains(dockerOutput, marker) {
			return true
		}
	}
	return false
}
