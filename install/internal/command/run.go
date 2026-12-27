package command

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	installcontract "github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/install/internal/install"
	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/install/internal/release"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// versionLimit bounds the trial run of a release's root.
const versionLimit = 15 * time.Second

// Input is everything the entry read from the outside world.
type Input struct {
	Args     []string    // the arguments after the program name
	Base     basedir.Env // the variables the base directories are built on
	Cwd      string      // the working directory; "" when it could not be read
	PathList string      // PATH
	Child    []string    // the environment, for the trial run of a release's root
	Self     string      // this program's absolute path; "" when it could not be read
	Shell    string      // SHELL
	ZDotDir  string      // ZDOTDIR
	PathKey  string      // on Windows, the key below HKEY_CURRENT_USER that holds the user's Path
	Euid     int         // the effective user id; -1 on Windows
	SudoUser string      // SUDO_USER
}

// Run carries out one call and returns its exit code.
func Run(o cli.Output, in Input) int {
	line, err := cli.Parse(o.Identity.Program, words, in.Args)
	o.Word = line.Word
	switch {
	case err != nil:
		return o.Fail(cli.ExitUsage, err)
	case line.Help:
		return o.Done(help(o, in.Base))
	case line.Version:
		return o.Done(o.Identity)
	case line.Word == installcontract.Uninstall.Name:
		r, err := runUninstall(in)
		if err != nil {
			return o.Fail(cli.ExitFailed, err)
		}
		return o.Done(uninstallOut{o.Identity, r})
	case line.Values[optFrom] == "":
		e := cli.CodeUsage.Fail(nil, "%s needs a release directory: %s DIR", line.Word, optFrom)
		e.Hint = "run " + cli.InstallLine // it downloads a release and names it
		return o.Fail(cli.ExitUsage, e)
	}
	r, err := runInstall(in, line.Values[optFrom])
	if err != nil {
		return o.Fail(cli.ExitFailed, err)
	}
	return o.Done(installOut{o.Identity, r})
}

type installOut struct {
	cli.Identity
	install.Result
}

// Human ends with what is installed now. Its version is known when it is of
// this installer's own release, as with the install line.
func (r installOut) Human() string {
	id := cli.Identity{Program: contract.Name, Version: r.Version, Commit: r.InstalledCommit}
	if r.InstalledCommit != r.Commit {
		id.Version = "of another release"
	}
	said := []string{r.PathHint}
	if r.ShadowedBy != "" {
		said = append(said, "warning: "+r.ShadowedBy+" comes first on your PATH: "+contract.Name+" runs that one, not this")
	}
	return ending(said, id.Human()+" is installed")
}

type uninstallOut struct {
	cli.Identity
	install.UninstallResult
}

// Human says the same of a mingos that was gone before. Of the directories
// that stay it names those no other one lies around.
func (r uninstallOut) Human() string {
	said := []string{r.PathHint}
	for _, dir := range r.KeptDirs {
		if !slices.Contains(r.KeptDirs, filepath.Dir(dir)) {
			said = append(said, "Kept, with what is in it: "+dir)
		}
	}
	return ending(said, "mingos is uninstalled")
}

// ending is what was said, "" when there is nothing, and then how it ended.
func ending(said []string, end string) string {
	return strings.TrimPrefix(strings.Join(append(said, "✓ "+end), "\n"), "\n")
}

func runInstall(in Input, from string) (install.Result, error) {
	c, err := config(in)
	if err != nil {
		return install.Result{}, err
	}
	if !filepath.IsAbs(from) {
		from = filepath.Join(in.Cwd, from)
	}
	rel, err := release.Take(from, c.Places.Programs)
	if err != nil {
		return install.Result{}, err
	}
	if err := rel.Starts(in.Child, versionLimit); err != nil {
		return install.Result{}, err
	}
	return install.Install(c, rel)
}

func runUninstall(in Input) (install.UninstallResult, error) {
	c, err := config(in)
	if err != nil {
		return install.UninstallResult{}, err
	}
	return install.Uninstall(c)
}

// config is what both words work with. It refuses sudo that kept the user's
// home, as macOS does by itself: with all three, not for root in a container
// nor in a home of its own.
func config(in Input) (install.Config, error) {
	places, err := layout.Resolve(in.Base)
	if err != nil {
		return install.Config{}, cli.CodeBaseDirUnknown.Fail(map[string]string{"error": err.Error()}, "no base directory: %v", err)
	}
	if home := in.Base.Home; in.Euid == 0 && in.SudoUser != "" && install.OwnedByOther(home) {
		return install.Config{}, program.CodeWithSudo.Fail(map[string]string{"home": home}, "sudo runs this as root, in the home of another user: %s", home)
	}
	return install.Config{Places: places, PathList: in.PathList, Program: in.Self,
		Home: in.Base.Home, Shell: in.Shell, ZDotDir: in.ZDotDir, PathKey: in.PathKey}, nil
}
