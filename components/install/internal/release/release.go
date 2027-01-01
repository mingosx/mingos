// Package release is the release format, as .github/build.sh writes it, and
// takes mingos's programs out of a release directory.
//
// A release directory holds, for each system mingos is released for, the
// programs as bare files named <program>_<goos>_<goarch> (.exe on Windows),
// and SHA256SUMS in the format of `shasum -a 256`. Only this system's programs
// and their lines count.
package release

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/mingosx/mingos/components/install/internal/codes"
	"github.com/mingosx/mingos/components/install/internal/layout"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/cli"
)

const sumsName = "SHA256SUMS"

// Release is what an install takes from a release directory.
type Release struct {
	Dir    string
	Commit string            // the commit the programs were built from
	Files  map[string][]byte // the programs, by name
}

// Take reads this system's build of each of programs out of the release
// directory dir, without running them. It fails with release_unusable when one
// is not as SHA256SUMS says: a download may have been cut short.
func Take(dir string, programs []layout.Program) (Release, error) {
	sums, err := os.ReadFile(filepath.Join(dir, sumsName))
	if err != nil {
		return Release{}, unusable(dir, err)
	}
	lines := strings.Split(string(sums), "\n")
	r := Release{Dir: dir, Files: map[string][]byte{}}
	for _, p := range programs {
		name := fileName(p.Name)
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return Release{}, unusable(dir, err)
		}
		if line := fmt.Sprintf("%x  %s", sha256.Sum256(data), name); !slices.Contains(lines, line) {
			return Release{}, unusable(dir, fmt.Errorf("%s has no line %q", sumsName, line))
		}
		build, _ := buildinfo.Read(bytes.NewReader(data)) // every program that build.sh makes has it
		r.Files[p.Name], r.Commit = data, cli.NewIdentity(p.Name, build).Commit
	}
	return r, nil
}

// fileName is the file name of program built for this system in a release.
func fileName(program string) string {
	return program + "_" + runtime.GOOS + "_" + runtime.GOARCH + layout.Exe
}

func unusable(dir string, why error) error {
	return codes.ReleaseUnusable.Fail(map[string]string{"source": dir}, "nothing can be installed from %s: %v", dir, why)
}

// Starts tries the root before the installer takes the home lock.
func (r Release) Starts(env []string, limit time.Duration) error {
	return r.Try(contract.Name, env, limit)
}

// Try runs a release program with --version before replacing its installed copy.
// Windows' Smart App Control judges unsigned programs file by file and does
// let the installer run and stop the root: without this step the screen would
// say that mingos is installed, and the command then not start.
func (r Release) Try(program string, env []string, limit time.Duration) error {
	path := filepath.Join(r.Dir, fileName(program))
	if info, err := os.Stat(path); err == nil && info.Mode()&0o111 == 0 { // as downloaded
		_ = os.Chmod(path, info.Mode()|0o111)
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Env = env
	cmd.WaitDelay = time.Second // for what it leaves behind, which may hold its output
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if p, is := errors.AsType[*fs.PathError](err); is {
		err = p.Err // without the path, a temporary one
	}
	why := strings.TrimSpace(err.Error() + "\n" + string(out))
	if ctx.Err() != nil {
		why = fmt.Sprintf("no answer in %v seconds", limit.Seconds())
	}
	return codes.ReleaseWontStart.Fail(map[string]string{"path": path},
		"%s was downloaded but does not run on this computer: %s", program, why)
}
