package topics

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Provenance identifies the VCS branch/bookmark and revision of the parent
// project repository.
type Provenance struct {
	Branch string
	Rev    string
}

// IsEmpty reports whether no VCS provenance could be determined.
func (p Provenance) IsEmpty() bool {
	return p.Branch == "" && p.Rev == ""
}

const vcsProbeTimeout = 2 * time.Second

// DetectProvenance inspects projectDir (never .topics/) to determine the
// current branch/bookmark and revision. When projectDir contains a .jj
// directory, Jujutsu metadata is preferred (and combined with git short SHA
// when colocated); otherwise git is used.
func DetectProvenance(ctx context.Context, projectDir string) Provenance {
	if projectDir == "" {
		return Provenance{}
	}
	if ctx == nil {
		ctx = context.Background()
	}

	probeCtx, cancel := context.WithTimeout(ctx, vcsProbeTimeout)
	defer cancel()

	if info, err := os.Stat(filepath.Join(projectDir, ".jj")); err == nil && info.IsDir() {
		if prov := detectJJ(probeCtx, projectDir); !prov.IsEmpty() {
			return prov
		}
	}
	return detectGit(probeCtx, projectDir)
}

func detectJJ(ctx context.Context, dir string) Provenance {
	// Capture short change ID and bookmarks on @ (or nearest parent bookmark if @ has none).
	out, err := runCmd(ctx, dir, "jj", "log", "-r", "@", "--no-graph", "-T", `change_id.short() ++ "\t" ++ bookmarks`)
	if err != nil {
		return Provenance{}
	}
	parts := strings.SplitN(strings.TrimSpace(out), "\t", 2)
	changeID := strings.TrimSpace(parts[0])
	var branch string
	if len(parts) == 2 {
		// Take the first bookmark name, stripping trailing '*' (local divergence marker).
		fields := strings.Fields(parts[1])
		if len(fields) > 0 {
			branch = strings.TrimSuffix(fields[0], "*")
		}
	}

	// If colocated with git, include the short git SHA alongside the jj change ID.
	gitRev := gitShortSHA(ctx, dir)
	rev := ""
	switch {
	case gitRev != "" && changeID != "":
		rev = gitRev + " (jj: " + changeID + ")"
	case changeID != "":
		rev = "jj: " + changeID
	default:
		rev = gitRev
	}

	return Provenance{Branch: branch, Rev: rev}
}

func detectGit(ctx context.Context, dir string) Provenance {
	rev := gitShortSHA(ctx, dir)
	branch, err := runCmd(ctx, dir, "git", "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		branch = ""
	}
	branch = strings.TrimSpace(branch)
	if branch == "HEAD" {
		branch = "detached"
	}
	return Provenance{Branch: branch, Rev: rev}
}

func gitShortSHA(ctx context.Context, dir string) string {
	out, err := runCmd(ctx, dir, "git", "rev-parse", "--short", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func runCmd(ctx context.Context, dir, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}
