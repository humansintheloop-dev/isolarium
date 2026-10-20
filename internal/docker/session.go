package docker

import (
	"fmt"
	"os/exec"
	"strings"
)

func CopyClaudeCredentials(name, credentials string) error {
	if err := runContainerCommand(BuildCreateClaudeDirCommand(name), "failed to create .claude directory"); err != nil {
		return err
	}

	if err := writeCredentials(name, credentials); err != nil {
		return err
	}

	if err := runContainerCommand(BuildChmodCredentialsCommand(name), "failed to set credentials permissions"); err != nil {
		return err
	}

	return MarkOnboardingComplete(name)
}

func MarkOnboardingComplete(name string) error {
	return runContainerCommand(BuildMarkOnboardingCompleteCommand(name), "failed to mark Claude onboarding complete")
}

func writeCredentials(name, credentials string) error {
	args := BuildWriteCredentialsCommand(name)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin = strings.NewReader(credentials)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to write credentials: %w\noutput: %s", err, output)
	}
	return nil
}

func runContainerCommand(args []string, failureDescription string) error {
	cmd := exec.Command(args[0], args[1:]...)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w\noutput: %s", failureDescription, err, output)
	}
	return nil
}

func BuildCreateClaudeDirCommand(name string) []string {
	return []string{
		"docker", "exec", name,
		"mkdir", "-p", "/home/isolarium/.claude",
	}
}

func BuildWriteCredentialsCommand(name string) []string {
	return []string{
		"docker", "exec", "-i", name,
		"bash", "-c", "cat > /home/isolarium/.claude/.credentials.json",
	}
}

func BuildChmodCredentialsCommand(name string) []string {
	return []string{
		"docker", "exec", name,
		"chmod", "600", "/home/isolarium/.claude/.credentials.json",
	}
}

const markOnboardingCompleteScript = `import json, os
path = os.path.expanduser("~/.claude.json")
try:
    with open(path) as f:
        config = json.load(f)
except (OSError, ValueError):
    config = {}
config["hasCompletedOnboarding"] = True
with open(path, "w") as f:
    json.dump(config, f, indent=2)
`

func BuildMarkOnboardingCompleteCommand(name string) []string {
	return []string{
		"docker", "exec", name,
		"python3", "-c", markOnboardingCompleteScript,
	}
}
