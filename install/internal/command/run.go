package command

import (
	"errors"
	"io"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/mingosx/mingos/install/internal/install"
	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/install/internal/release"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// versionLimit bounds the trial run of a release's root.
const versionLimit = 15 * time.Second

// Input is everything the entry read from the outside world.
type Input struct {
	Args     []string         // the arguments after the program name
	Base     basedir.Env      // the variables the base directories are built on
	Cwd      string           // the working directory; "" when it could not be read
	PathList string           // PATH
	Child    []string         // the environment, the root's two variables taken out, for the trial run of a release's root
	Self     string           // this program's absolute path; "" when it could not be read
	Build    *debug.BuildInfo // what go build recorded about this program; nil when nothing
	Stdout   io.Writer
	Stderr   io.Writer
}

// Run carries out one call and returns its exit code.
func Run(in Input) int {
	o := cli.Output{Identity: cli.NewIdentity(program.Name, in.Build), Stdout: in.Stdout, Stderr: in.Stderr}
	req, err := Parse(in.Args)
	switch {
	case err != nil:
		return o.Fail(cli.ExitUsage, err)
	case req.Help:
		return o.Done(help(o.Identity, in.Base))
	case req.Version:
		return o.Done(o.Identity)
	case req.Word == layout.Uninstall.Name:
		r, err := runUninstall(in)
		if err != nil {
			return o.Fail(cli.ExitFailed, hintUninstallLine(err))
		}
		return o.Done(uninstallOut{o.Identity, r})
	}
	r, err := runInstall(in, req.From)
	if err != nil {
		return o.Fail(cli.ExitFailed, err)
	}
	return o.Done(installOut{o.Identity, r})
}

type installOut struct {
	cli.Identity
	install.Result
}

type uninstallOut struct {
	cli.Identity
	install.UninstallResult
}

func runInstall(in Input, from string) (install.Result, error) {
	c, err := config(in)
	if err != nil {
		return install.Result{}, err
	}
	dir, err := sourceDir(from, in.Cwd)
	if err != nil {
		return install.Result{}, err
	}
	rel, err := release.Take(dir, c.Places.Programs())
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

func config(in Input) (install.Config, error) {
	places, err := layout.Resolve(in.Base)
	if err != nil {
		return install.Config{}, program.CodeBaseDirUnknown.Fail(map[string]string{"error": err.Error()}, "no base directory: %v", err)
	}
	return install.Config{Places: places, PathList: in.PathList, Program: in.Self}, nil
}

// hintUninstallLine has err's hint end in README's uninstall line, where it
// ends in a command: an uninstall that failed half way may have taken the
// root away already, and what the caller typed is then not there to run.
func hintUninstallLine(err error) error {
	var e *cli.Error
	if errors.As(err, &e) {
		e.Hint = strings.NewReplacer(program.SameCommand, program.UninstallLine, program.InstallLine, program.UninstallLine).Replace(e.Hint)
	}
	return err
}

// sourceDir is --from as an absolute path.
func sourceDir(from, cwd string) (string, error) {
	switch {
	case from == "":
		return "", program.CodeNoSource.Fail(nil, "no release directory: --from was not given")
	case filepath.IsAbs(from):
		return filepath.Clean(from), nil
	case cwd == "":
		e := program.CodeNoSource.Fail(map[string]string{"source": from},
			"--from %s is relative and the working directory cannot be read", from)
		e.Hint = "give --from as an absolute path"
		return "", e
	}
	return filepath.Join(cwd, from), nil
}
