package command

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	installcontract "github.com/mingosx/mingos/components/install/contract"
	"github.com/mingosx/mingos/components/install/internal/codes"
	"github.com/mingosx/mingos/components/install/internal/install"
	"github.com/mingosx/mingos/components/install/internal/layout"
	"github.com/mingosx/mingos/components/install/internal/release"
	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/gittool"
)

// versionLimit bounds each trial run.
const versionLimit = 15 * time.Second

// Input is everything the entry read from the outside world.
type Input struct {
	Args     []string    // the arguments after the program name
	Base     basedir.Env // the variables the base directories are built on
	Cwd      string      // the working directory; "" when it could not be read
	PathList string      // PATH
	Env      []string    // the environment for child processes
	Self     string      // this program's absolute path; "" when it could not be read
	Shell    string      // SHELL
	ZDotDir  string      // ZDOTDIR
	Euid     int         // the effective user id; -1 on Windows
	SudoUser string      // SUDO_USER
}

// Run carries out one call and returns its exit code.
func Run(o cli.Output, in Input) int {
	return o.Run(in.Args, help(in.Base), map[string]func(cli.Line) (cli.Result, error){
		"install": func(line cli.Line) (cli.Result, error) {
			r, err := runInstall(in, line.Values, o.Terminal)
			return installOut{o.Identity, r}, err
		},
		"uninstall": func(cli.Line) (cli.Result, error) {
			r, err := runUninstall(in)
			return uninstallOut{o.Identity, r}, err
		},
	})
}

type installOut struct {
	cli.Identity
	install.Result
}

// Human ends with what is installed now. Its version is known when it is of
// this installer's own release, as with the install line.
func (r installOut) Human() string {
	installed := cli.Identity{Program: contract.Name, Version: r.Version, Commit: r.InstalledCommit}.String()
	if r.InstalledCommit != r.Commit {
		installed = fmt.Sprintf("%s of another release (%.7s)", contract.Name, r.InstalledCommit)
	}
	said := r.PathHint
	if r.ShadowedBy != "" {
		said += "\nwarning: " + r.ShadowedBy + " comes first on your PATH: " + contract.Name + " runs that one, not this"
	}
	installed += " is installed"
	if len(r.Components) > 0 {
		installed += " with " + strings.Join(r.Components, ", ")
	}
	return ending(said, installed)
}

type uninstallOut struct {
	cli.Identity
	install.UninstallResult
}

// Human says the same of a mingos that was gone before.
func (r uninstallOut) Human() string { return ending(r.Stays(), "mingos is uninstalled") }

// ending is what was said, "" when there is nothing, and then how it ended.
func ending(said, end string) string { return strings.TrimPrefix(said+"\n✓ "+end, "\n") }

func runInstall(in Input, values map[string]string, terminal bool) (install.Result, error) {
	from := values[installcontract.From]
	if from == "" {
		e := cli.WrongLine("mingos install", "install needs a release directory: %s DIR", installcontract.From)
		if values[installcontract.Components] == "" {
			e.Hint = "run " + cli.InstallLine // it downloads a release and names it
		}
		return install.Result{}, e
	}
	c, err := config(in)
	if err != nil {
		return install.Result{}, err
	}
	c.Components = values[installcontract.Components]
	selection, err := c.Selection()
	if err != nil {
		return install.Result{}, err
	}
	if !filepath.IsAbs(from) {
		from = filepath.Join(in.Cwd, from)
	}
	rel, err := release.Take(from, c.Places.Programs)
	if err != nil {
		if e, ok := err.(*cli.Error); ok && c.Components != "" {
			e.Hint = "see mingos install --help for how to download the selected components"
		}
		return install.Result{}, err
	}
	if err := rel.Starts(in.Env, versionLimit); err != nil {
		return install.Result{}, err
	}
	return selection.Install(rel, func(programs []layout.Program) error {
		for _, p := range programs {
			if p.Manifest == "" {
				continue
			}
			if err := rel.Try(p.Name, in.Env, versionLimit); err != nil {
				return err
			}
		}
		if selection.Requested(spacecontract.Name) {
			return gittool.Ensure(in.PathList, in.Env, terminal)
		}
		return nil
	})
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
		return install.Config{}, cli.BaseDirUnknown(err)
	}
	if home := places.Home; in.Euid == 0 && in.SudoUser != "" && install.OwnedByOther(home) {
		return install.Config{}, codes.WithSudo.Fail(map[string]string{"home": home}, "sudo runs this as root, in the home of another user: %s", home)
	}
	return install.Config{Places: places, PathList: in.PathList, Program: in.Self,
		Shell: in.Shell, ZDotDir: in.ZDotDir, PathKey: "Environment"}, nil
}
