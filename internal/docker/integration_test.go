//go:build integration

package docker

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/humansintheloop-dev/isolarium/internal/command"
)

const testContainerName = "isolarium-integration-test"

type testContainer struct {
	t           *testing.T
	runner      command.ExecRunner
	name        string
	imageTag    string
	contextDir  string
	metadataDir string
	workDir     string
}

type containerPath string

type containerCommand []string

type worktreeHostPaths struct {
	worktree string
	mainRepo string
}

func newTestContainer(t *testing.T, name string) *testContainer {
	c := &testContainer{
		t:           t,
		runner:      command.ExecRunner{},
		name:        name,
		imageTag:    name + ":latest",
		contextDir:  buildDockerContext(t),
		metadataDir: t.TempDir(),
		workDir:     t.TempDir(),
	}
	c.remove()
	return c
}

func newDefaultTestContainer(t *testing.T) *testContainer {
	return newTestContainer(t, testContainerName)
}

func TestContainerLifecycle_Integration(t *testing.T) {
	c := newDefaultTestContainer(t)
	c.writeMarkerFile()

	c.create()
	c.verifyRunning()
	c.verifyMountedFilesVisible()
	c.destroy()
	c.verifyGone()
}

func TestContainerSecurityFlags_Integration(t *testing.T) {
	c := newDefaultTestContainer(t)

	c.create()
	defer c.remove()

	c.verifyNonRootUser()
	c.verifyCapabilitiesDropped()
}

func (c *testContainer) writeMarkerFile() {
	c.t.Helper()
	if err := os.WriteFile(filepath.Join(c.workDir, "marker.txt"), []byte("integration-test"), 0644); err != nil {
		c.t.Fatalf("failed to write marker file: %v", err)
	}
}

func buildDockerContext(t *testing.T) string {
	t.Helper()
	dir, err := WriteDockerTempfile()
	if err != nil {
		t.Fatalf("failed to write Docker context: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func (c *testContainer) create() {
	c.t.Helper()
	creator := &Creator{
		Runner:      c.runner,
		MetadataDir: c.metadataDir,
		ImageTag:    c.imageTag,
	}
	if err := creator.Create(c.name, c.workDir, c.contextDir); err != nil {
		c.t.Fatalf("Create failed: %v", err)
	}
}

func (c *testContainer) destroy() {
	c.t.Helper()
	destroyer := &Destroyer{
		Runner:      c.runner,
		MetadataDir: c.metadataDir,
	}
	if err := destroyer.Destroy(c.name); err != nil {
		c.t.Fatalf("Destroy failed: %v", err)
	}
}

func (c *testContainer) remove() {
	_, _ = c.runner.Run("docker", "rm", "-f", c.name)
}

func (c *testContainer) removeImage() {
	_, _ = c.runner.Run("docker", "rmi", "-f", c.imageTag)
}

func (c *testContainer) exec(cmd containerCommand) ([]byte, error) {
	args := BuildExecCommand(c.name, nil, cmd)
	return c.runner.Run(args[0], args[1:]...)
}

func (c *testContainer) execOrFail(cmd containerCommand) string {
	c.t.Helper()
	output, err := c.exec(cmd)
	if err != nil {
		c.t.Fatalf("%v failed inside container: %v\noutput: %s", cmd, err, output)
	}
	return string(output)
}

func (c *testContainer) state() string {
	checker := &StateChecker{Runner: c.runner}
	return checker.GetState(c.name)
}

func (c *testContainer) verifyRunning() {
	c.t.Helper()
	if state := c.state(); state != "running" {
		c.t.Fatalf("expected container state 'running', got %q", state)
	}
}

func (c *testContainer) verifyGone() {
	c.t.Helper()
	if state := c.state(); state != "none" {
		c.t.Errorf("expected container state 'none' after destroy, got %q", state)
	}
}

func (c *testContainer) verifyMountedFilesVisible() {
	c.t.Helper()
	output := c.execOrFail(containerCommand{"cat", "/home/isolarium/repo/marker.txt"})
	if !strings.Contains(output, "integration-test") {
		c.t.Errorf("expected marker file content 'integration-test', got %q", output)
	}
}

func (c *testContainer) verifyNonRootUser() {
	c.t.Helper()
	if user := strings.TrimSpace(c.execOrFail(containerCommand{"whoami"})); user == "root" {
		c.t.Error("container is running as root, expected non-root user")
	}
}

func (c *testContainer) verifyCapabilitiesDropped() {
	c.t.Helper()
	capValue, found := procStatus(c.execOrFail(containerCommand{"cat", "/proc/1/status"})).effectiveCapabilities()
	if !found {
		c.t.Error("CapEff line not found in /proc/1/status")
		return
	}
	if capValue != "0000000000000000" {
		c.t.Errorf("expected all capabilities dropped (CapEff: 0000000000000000), got CapEff: %s", capValue)
	}
}

type procStatus string

func (s procStatus) effectiveCapabilities() (string, bool) {
	for _, line := range strings.Split(string(s), "\n") {
		if strings.HasPrefix(line, "CapEff:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "CapEff:")), true
		}
	}
	return "", false
}

func TestDockerfileCreatesSymlinkHierarchyForWorktreeBuildArgs_Integration(t *testing.T) {
	c := newTestContainer(t, "isolarium-worktree-test")

	paths := worktreeHostPaths{
		worktree: "/Users/dev/src/myproject-wt-feature",
		mainRepo: "/Users/dev/src/myproject",
	}

	c.buildImageWithWorktreeArgs(paths)
	defer c.removeImage()

	c.start(nil)
	defer c.remove()

	c.verifySymlinkTarget(containerPath(paths.worktree), "/home/isolarium/repo")
	c.verifySymlinkTarget(containerPath(paths.mainRepo), "/home/isolarium/main-repo")
	c.verifyParentDirectoriesAreMode555(containerPath(paths.worktree))
	c.verifyParentDirectoriesAreMode555(containerPath(paths.mainRepo))
}

func TestDockerfileCreatesNoSymlinksWithoutBuildArgs_Integration(t *testing.T) {
	c := newTestContainer(t, "isolarium-no-worktree-test")

	c.buildImage(nil)
	defer c.removeImage()

	c.start(nil)
	defer c.remove()

	c.verifyNoFileAt("/Users")
}

type dockerOptions []string

func (c *testContainer) buildImageWithWorktreeArgs(paths worktreeHostPaths) {
	c.t.Helper()
	c.buildImage(dockerOptions{
		"--build-arg", "WORKTREE_HOST_PATH=" + paths.worktree,
		"--build-arg", "MAIN_REPO_HOST_PATH=" + paths.mainRepo,
	})
}

func (c *testContainer) buildImage(buildArgs dockerOptions) {
	c.t.Helper()
	args := append([]string{"build", "-t", c.imageTag}, buildArgs...)
	if output, err := c.runner.Run("docker", append(args, c.contextDir)...); err != nil {
		c.t.Fatalf("failed to build image: %v\noutput: %s", err, output)
	}
}

func (c *testContainer) start(volumeArgs dockerOptions) {
	c.t.Helper()
	args := append([]string{"run", "-d", "--name", c.name}, volumeArgs...)
	if output, err := c.runner.Run("docker", append(args, c.imageTag)...); err != nil {
		c.t.Fatalf("failed to start container: %v\noutput: %s", err, output)
	}
}

func (c *testContainer) startWithWorktreeMounts(paths worktreeHostPaths) {
	c.t.Helper()
	c.start(dockerOptions{
		"-v", fmt.Sprintf("%s:/home/isolarium/repo", paths.worktree),
		"-v", fmt.Sprintf("%s:/home/isolarium/main-repo", paths.mainRepo),
	})
}

func (c *testContainer) verifySymlinkTarget(symlinkPath, expectedTarget containerPath) {
	c.t.Helper()
	actual := containerPath(strings.TrimSpace(c.execOrFail(containerCommand{"readlink", string(symlinkPath)})))
	if actual != expectedTarget {
		c.t.Errorf("expected symlink %s -> %s, got -> %s", symlinkPath, expectedTarget, actual)
	}
}

func (c *testContainer) verifyParentDirectoriesAreMode555(path containerPath) {
	c.t.Helper()
	for parent := filepath.Dir(string(path)); parent != "/"; parent = filepath.Dir(parent) {
		if mode := strings.TrimSpace(c.execOrFail(containerCommand{"stat", "-c", "%a", parent})); mode != "555" {
			c.t.Errorf("expected directory %s to have mode 555, got %s", parent, mode)
		}
	}
}

func (c *testContainer) verifyNoFileAt(path containerPath) {
	c.t.Helper()
	if _, err := c.exec(containerCommand{"test", "-e", string(path)}); err == nil {
		c.t.Errorf("expected %s to not exist in container without worktree args", path)
	}
}

func TestWorktreeGitOperationsWork_Integration(t *testing.T) {
	c := newTestContainer(t, "isolarium-worktree-git-ops-test")

	paths := createRepoWithWorktreeForIntegration(t)

	c.buildImageWithWorktreeArgs(paths)
	defer c.removeImage()

	c.startWithWorktreeMounts(paths)
	defer c.remove()

	c.execOrFail(containerCommand{"git", "-C", paths.worktree, "status"})
	c.verifySymlinkExistsAt(containerPath(paths.worktree))
}

type gitRepo struct {
	t   *testing.T
	dir string
}

type gitArgs []string

func createRepoWithWorktreeForIntegration(t *testing.T) worktreeHostPaths {
	t.Helper()
	repo := gitRepo{t: t, dir: resolvedTempDir(t)}
	repo.git(gitArgs{"init"})
	repo.git(gitArgs{"config", "user.email", "test@test.com"})
	repo.git(gitArgs{"config", "user.name", "Test User"})
	if err := os.WriteFile(filepath.Join(repo.dir, "test.txt"), []byte("test content"), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}
	repo.git(gitArgs{"add", "test.txt"})
	repo.git(gitArgs{"commit", "-m", "initial commit"})

	worktreeDir := filepath.Join(resolvedTempDir(t), "my-worktree")
	repo.git(gitArgs{"worktree", "add", worktreeDir, "-b", "worktree-branch"})
	return worktreeHostPaths{worktree: worktreeDir, mainRepo: repo.dir}
}

func (r gitRepo) git(args gitArgs) {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v failed: %v\n%s", args, err, output)
	}
}

func resolvedTempDir(t *testing.T) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("failed to resolve symlinks for temp dir: %v", err)
	}
	return resolved
}

func (c *testContainer) verifySymlinkExistsAt(path containerPath) {
	c.t.Helper()
	if output := c.execOrFail(containerCommand{"ls", "-la", string(path)}); !strings.Contains(output, "->") {
		c.t.Errorf("expected symlink at %s, ls output: %s", path, output)
	}
}

func TestMarkOnboardingCompletePreservesExistingConfig_Integration(t *testing.T) {
	c := newDefaultTestContainer(t)

	c.create()
	defer c.remove()

	c.execOrFail(containerCommand{"bash", "-c", `echo '{"firstStartVersion": "2.1.241"}' > /home/isolarium/.claude.json`})

	if err := MarkOnboardingComplete(c.name); err != nil {
		t.Fatalf("MarkOnboardingComplete failed: %v", err)
	}

	c.verifyClaudeConfigContains(`"hasCompletedOnboarding": true`, `"firstStartVersion": "2.1.241"`)
}

func TestMarkOnboardingCompleteCreatesMissingConfig_Integration(t *testing.T) {
	c := newDefaultTestContainer(t)

	c.create()
	defer c.remove()

	if err := MarkOnboardingComplete(c.name); err != nil {
		t.Fatalf("MarkOnboardingComplete failed: %v", err)
	}

	c.verifyClaudeConfigContains(`"hasCompletedOnboarding": true`)
}

func (c *testContainer) verifyClaudeConfigContains(expected ...string) {
	c.t.Helper()
	config := c.execOrFail(containerCommand{"cat", "/home/isolarium/.claude.json"})
	for _, fragment := range expected {
		if !strings.Contains(config, fragment) {
			c.t.Errorf("expected .claude.json to contain %s, got %s", fragment, config)
		}
	}
}
