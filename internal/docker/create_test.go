package docker

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/humansintheloop-dev/isolarium/internal/command"
)

func TestCreateChecksDockerAndBuildsImageAndStartsContainerAndWritesMetadata(t *testing.T) {
	metadataDir := t.TempDir()

	runner := command.NewFakeRunner(t)
	runner.OnCommand("docker", "info").Returns("")
	hostUID := fmt.Sprintf("HOST_UID=%d", os.Getuid())
	runner.OnCommand("docker", "build", "-t", "isolarium:latest", "--build-arg", hostUID, metadataDir).Returns("")
	runner.OnCommand("docker", "run", "-d",
		"--name", "my-env",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
		"-v", "/home/user/project:/home/isolarium/repo",
		"-v", knownHostsVolume(),
		"isolarium:latest",
	).Returns("container-id-abc123\n")

	creator := &Creator{
		Runner:      runner,
		MetadataDir: metadataDir,
		ImageTag:    "isolarium:latest",
	}

	err := creator.Create("my-env", "/home/user/project", metadataDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	runner.VerifyExecuted()

	metadataPath := filepath.Join(metadataDir, "my-env", "container", "metadata.json")
	data, err := os.ReadFile(metadataPath)
	if err != nil {
		t.Fatalf("failed to read metadata: %v", err)
	}

	var meta DockerMetadata
	if err := json.Unmarshal(data, &meta); err != nil {
		t.Fatalf("failed to parse metadata: %v", err)
	}

	if meta.Type != "container" {
		t.Errorf("expected type %q, got %q", "container", meta.Type)
	}
	if meta.WorkDirectory != "/home/user/project" {
		t.Errorf("expected work directory %q, got %q", "/home/user/project", meta.WorkDirectory)
	}
}

func TestCreateWithWorktreePassesBuildArgsAndSecondVolume(t *testing.T) {
	metadataDir := t.TempDir()

	runner := command.NewFakeRunner(t)
	runner.OnCommand("docker", "info").Returns("")
	hostUID := fmt.Sprintf("HOST_UID=%d", os.Getuid())
	runner.OnCommand("docker", "build", "-t", "isolarium:latest",
		"--build-arg", hostUID,
		"--build-arg", "WORKTREE_HOST_PATH=/home/user/worktree",
		"--build-arg", "MAIN_REPO_HOST_PATH=/home/user/main-repo",
		metadataDir,
	).Returns("")
	runner.OnCommand("docker", "run", "-d",
		"--name", "my-env",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
		"-v", "/home/user/worktree:/home/isolarium/repo",
		"-v", knownHostsVolume(),
		"-v", "/home/user/main-repo:/home/isolarium/main-repo",
		"isolarium:latest",
	).Returns("container-id-abc123\n")

	creator := &Creator{
		Runner:      runner,
		MetadataDir: metadataDir,
		ImageTag:    "isolarium:latest",
		Worktree: &WorktreeConfig{
			WorktreeHostPath: "/home/user/worktree",
			MainRepoHostPath: "/home/user/main-repo",
			MainRepoDir:      "/home/user/main-repo",
		},
	}

	err := creator.Create("my-env", "/home/user/worktree", metadataDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	runner.VerifyExecuted()
}

func TestCreateFailsWhenDockerNotAvailable(t *testing.T) {
	metadataDir := t.TempDir()

	runner := command.NewFakeRunner(t)
	runner.OnCommand("docker", "info").Fails(
		&fakeExecError{msg: "docker not found"},
	)

	creator := &Creator{
		Runner:      runner,
		MetadataDir: metadataDir,
		ImageTag:    "isolarium:latest",
	}

	err := creator.Create("my-env", "/home/user/project", metadataDir)
	if err == nil {
		t.Fatal("expected error when Docker is not available")
	}

	expectedMessage := "docker is not installed or not running; install Docker Desktop (macOS) or Docker Engine (Linux) to use container mode"
	if !strings.Contains(err.Error(), expectedMessage) {
		t.Errorf("expected error message to contain %q, got %q", expectedMessage, err.Error())
	}
}

type fakeExecError struct {
	msg string
}

func (e *fakeExecError) Error() string {
	return e.msg
}

func TestCreateExplainsDockerMountFailure(t *testing.T) {
	err := createWithFailedContainerStart(t,
		"docker: Error response from daemon: error while creating mount source path "+
			"'/host_mnt/home/user/project': mkdir /host_mnt/home/user: operation not permitted\n")

	assertErrorContains(t, err, "docker could not mount the work directory /home/user/project")
	assertErrorContains(t, err, "--work-directory")
	assertErrorContains(t, err, "operation not permitted")
}

func TestCreateExplainsDockerMountDeniedFailure(t *testing.T) {
	err := createWithFailedContainerStart(t,
		"docker: Error response from daemon: Mounts denied: The path /home/user/project "+
			"is not shared from the host and is not known to Docker.\n")

	assertErrorContains(t, err, "docker could not mount the work directory /home/user/project")
	assertErrorContains(t, err, "is not shared from the host")
}

func TestCreateIncludesDockerOutputForOtherStartFailures(t *testing.T) {
	err := createWithFailedContainerStart(t,
		"docker: Error response from daemon: Conflict. The container name \"/my-env\" is already in use\n")

	assertErrorContains(t, err, "is already in use")
	if strings.Contains(err.Error(), "docker could not mount") {
		t.Errorf("did not expect mount guidance for an unrelated failure, got %q", err.Error())
	}
}

func createWithFailedContainerStart(t *testing.T, dockerOutput string) error {
	t.Helper()
	metadataDir := t.TempDir()

	runner := command.NewFakeRunner(t)
	runner.OnCommand("docker", "info").Returns("")
	hostUID := fmt.Sprintf("HOST_UID=%d", os.Getuid())
	runner.OnCommand("docker", "build", "-t", "isolarium:latest", "--build-arg", hostUID, metadataDir).Returns("")
	runner.OnCommand("docker", "run", "-d",
		"--name", "my-env",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
		"-v", "/home/user/project:/home/isolarium/repo",
		"-v", knownHostsVolume(),
		"isolarium:latest",
	).FailsWithOutput(dockerOutput, &fakeExecError{msg: "exit status 125"})

	creator := &Creator{
		Runner:      runner,
		MetadataDir: metadataDir,
		ImageTag:    "isolarium:latest",
	}

	err := creator.Create("my-env", "/home/user/project", metadataDir)
	if err == nil {
		t.Fatal("expected error when the container fails to start")
	}
	return err
}

func assertErrorContains(t *testing.T, err error, expected string) {
	t.Helper()
	if !strings.Contains(err.Error(), expected) {
		t.Errorf("expected error to contain %q, got %q", expected, err.Error())
	}
}
