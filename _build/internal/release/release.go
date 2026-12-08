package release

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"

	"github.com/infinity6-ai/execllel/must"
)

// FetchTags attempts to fetch git tags from origin (best effort, errors ignored).
func FetchTags(repoDir string) {
	if repoDir == "" {
		repoDir = "."
	}
	cmd := exec.Command("git", "fetch", "--tags", "origin")
	cmd.Dir = repoDir
	_ = cmd.Run()
}

// TagExists checks whether a git tag exists locally or on remote origin.
func TagExists(repoDir string, tag string) bool {
	if tag == "" {
		return false
	}
	if repoDir == "" {
		repoDir = "."
	}

	// Best-effort tag fetch
	FetchTags(repoDir)

	// 1. Check local tag via rev-parse refs/tags/<tag>
	cmd := exec.Command("git", "rev-parse", "-q", "--verify", "refs/tags/"+tag)
	cmd.Dir = repoDir
	if err := cmd.Run(); err == nil {
		return true
	}

	// 2. Check local tag dereferenced commit
	cmdCommit := exec.Command("git", "rev-parse", "-q", "--verify", "refs/tags/"+tag+"^{commit}")
	cmdCommit.Dir = repoDir
	if err := cmdCommit.Run(); err == nil {
		return true
	}

	// 3. Check local git tag list
	cmdList := exec.Command("git", "tag", "-l", tag)
	cmdList.Dir = repoDir
	var outList bytes.Buffer
	cmdList.Stdout = &outList
	if err := cmdList.Run(); err == nil {
		lines := strings.Split(strings.TrimSpace(outList.String()), "\n")
		for _, line := range lines {
			if strings.TrimSpace(line) == tag {
				return true
			}
		}
	}

	// 4. Check remote tags on origin
	cmdRemote := exec.Command("git", "ls-remote", "--tags", "origin", "refs/tags/"+tag)
	cmdRemote.Dir = repoDir
	var outRemote bytes.Buffer
	cmdRemote.Stdout = &outRemote
	if err := cmdRemote.Run(); err == nil {
		if strings.TrimSpace(outRemote.String()) != "" {
			return true
		}
	}

	return false
}

// CheckTagExists checks tag existence taking the invert (notFlag) into account.
// If notFlag is false: returns nil if tag exists, error if it does not exist.
// If notFlag is true: returns nil if tag does NOT exist, error if it already exists.
func CheckTagExists(repoDir string, tag string, notFlag bool) error {
	exists := TagExists(repoDir, tag)

	if notFlag {
		if exists {
			return fmt.Errorf("release tag %q already exists (expected NOT to exist)", tag)
		}
		fmt.Printf("tag %q does not exist (OK)\n", tag)
		return nil
	}

	if !exists {
		return fmt.Errorf("release tag %q does not exist", tag)
	}
	fmt.Printf("tag %q exists\n", tag)
	return nil
}

// MustCheckTagExists runs CheckTagExists and panics on error (caught by PipeV).
func MustCheckTagExists(repoDir string, tag string, notFlag bool) {
	must.Must(CheckTagExists(repoDir, tag, notFlag))
}
