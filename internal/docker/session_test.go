package docker

import (
	"strings"
	"testing"
)

func TestBuildCreateClaudeDirCommand_ProducesDockerExecMkdir(t *testing.T) {
	cmd := BuildCreateClaudeDirCommand("my-container")
	expected := []string{
		"docker", "exec", "my-container",
		"mkdir", "-p", "/home/isolarium/.claude",
	}
	assertArgsEqual(t, expected, cmd)
}

func TestBuildWriteCredentialsCommand_ProducesDockerExecWithStdinRedirect(t *testing.T) {
	cmd := BuildWriteCredentialsCommand("my-container")
	expected := []string{
		"docker", "exec", "-i", "my-container",
		"bash", "-c", "cat > /home/isolarium/.claude/.credentials.json",
	}
	assertArgsEqual(t, expected, cmd)
}

func TestBuildChmodCredentialsCommand_ProducesDockerExecChmod(t *testing.T) {
	cmd := BuildChmodCredentialsCommand("my-container")
	expected := []string{
		"docker", "exec", "my-container",
		"chmod", "600", "/home/isolarium/.claude/.credentials.json",
	}
	assertArgsEqual(t, expected, cmd)
}

func TestBuildMarkOnboardingCompleteCommand_ProducesDockerExecPython(t *testing.T) {
	cmd := BuildMarkOnboardingCompleteCommand("my-container")

	assertArgsEqual(t, []string{"docker", "exec", "my-container", "python3", "-c"}, cmd[:5])
	if len(cmd) != 6 {
		t.Fatalf("expected a single script argument, got %d args", len(cmd))
	}
	script := cmd[5]
	for _, expected := range []string{"~/.claude.json", "hasCompletedOnboarding"} {
		if !strings.Contains(script, expected) {
			t.Errorf("expected script to reference %q, got %q", expected, script)
		}
	}
}
