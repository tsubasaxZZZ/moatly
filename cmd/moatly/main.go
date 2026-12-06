// moatly は、AI のコーディングエージェントを柵の中のコンテナで動かす。
package main

import (
	"errors"
	"fmt"
	"os"
	goruntime "runtime"
	"runtime/debug"

	"github.com/tsubasaxZZZ/moatly/containers"
	"github.com/tsubasaxZZZ/moatly/internal/cli"
	"github.com/tsubasaxZZZ/moatly/internal/doctor"
	"github.com/tsubasaxZZZ/moatly/internal/launch"
	"github.com/tsubasaxZZZ/moatly/internal/runtime"
)

// errProblems は、doctor（または起動の前の確かめ）が問題を見つけたこと（結果は書いてあるので、終了コード 1 だけにする）。
var errProblems = errors.New("problems found")

// version は moatly の版。リリースのビルドは ldflags（-X main.version=...）で入れる。ふだんのビルドは dev。
var version = "dev"

func main() {
	cmd := cli.NewCommand(run, runDoctor)
	bi, _ := debug.ReadBuildInfo()
	cli.SetVersion(cmd, cli.VersionString(version, bi))
	cli.AddDown(cmd, runDown)
	cli.AddConfig(cmd, runConfig)
	cli.AddLogin(cmd, func(name string) error {
		return withSecrets(func(h cli.SecretHost) error { return cli.Login(h, name) })
	}, func(name string) error {
		return withSecrets(func(h cli.SecretHost) error { return cli.Logout(h, name) })
	})
	if err := cmd.Execute(); err != nil {
		// エージェントの終了コードは、そのまま moatly の終了コードにする（何も書かない）
		var exit launch.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.Code)
		}
		if !errors.Is(err, errProblems) && !errors.Is(err, cli.ErrReported) {
			fmt.Fprintln(os.Stderr, "moatly:", err)
		}
		os.Exit(1)
	}
}

func run(o launch.Options) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	wd, err := os.Getwd()
	if err != nil {
		return err
	}
	return launch.Run(o, launch.Host{
		Getenv:  os.Getenv,
		Home:    home,
		WorkDir: wd,
		Find:    runtime.HostFinder().Find,
		Engine: func(f runtime.Found) launch.Engine {
			return launch.CommandEngine{Path: f.Path, Stderr: os.Stderr}
		},
		Exec:     launch.RunProcess,
		IsOllama: launch.IsOllama,
		Defs:     containers.FS,
		Stderr:   os.Stderr,
		TTY:      cli.IsTerminal(os.Stdin) && cli.IsTerminal(os.Stdout),
		// 起動の前に doctor と同じ判定を流し、問題があれば起動しない
		Preflight: func() error {
			r := doctor.Preflight(doctorHost(home))
			if r.OK() {
				return nil
			}
			doctor.WriteNotStarted(os.Stderr, r)
			return errProblems
		},
	})
}

func runDoctor(jsonOut bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	r := doctor.Run(doctorHost(home))
	if jsonOut {
		if err := doctor.WriteJSON(os.Stdout, r); err != nil {
			return err
		}
	} else {
		doctor.WriteText(os.Stdout, r)
	}
	if !r.OK() {
		return errProblems
	}
	return nil
}

func runDown(opts launch.DownOptions) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return launch.RunDown(opts, launch.Host{
		Getenv: os.Getenv,
		Home:   home,
		Find:   runtime.HostFinder().Find,
		Engine: func(f runtime.Found) launch.Engine {
			return launch.CommandEngine{Path: f.Path, Stderr: os.Stderr}
		},
		Stderr: os.Stderr,
	}, os.Stdout)
}

// doctorHost は、doctor（と起動の前の確かめ）が見る本物の外の世界。
func doctorHost(home string) doctor.Host {
	return doctor.Host{
		Getenv: os.Getenv,
		Home:   home,
		GOOS:   goruntime.GOOS,
		Find:   runtime.HostFinder().Find,
		Engine: func(f runtime.Found) doctor.Engine {
			return launch.CommandEngine{Path: f.Path}
		},
		IsOllama: launch.IsOllama,
		Get:      doctor.HTTPGet,
		Lstat:    os.Lstat,
		Defs:     containers.FS,
	}
}

func runConfig(jsonOut bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return cli.ShowConfig(cli.ConfigHost{
		Getenv: os.Getenv,
		Home:   home,
		Lstat:  os.Lstat,
		FindRuntime: func(name string) (string, error) {
			f, err := runtime.HostFinder().Find(name)
			return f.Name, err
		},
	}, os.Stdout, jsonOut)
}

// withSecrets は、moatly login・logout に本物の端末と置き場所を渡す。
func withSecrets(f func(cli.SecretHost) error) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return f(cli.SecretHost{
		Getenv: os.Getenv,
		Home:   home,
		In:     &cli.StdinTerminal{},
		Out:    os.Stdout,
		Err:    os.Stderr,
	})
}
