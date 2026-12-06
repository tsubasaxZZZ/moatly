package launch

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// CommandEngine は、ランタイムの命令を本当に実行する Engine。
type CommandEngine struct {
	Path   string    // podman・docker の実行ファイル
	Stderr io.Writer // ビルドなどの経過を見せる先
}

// Output は命令を実行して標準出力を返す。
func (c CommandEngine) Output(args ...string) (string, error) {
	cmd := runtimeCommand(c.Path, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", c.Path, firstArgs(args), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// Run は、出力を Stderr に流しながら命令を実行する。
func (c CommandEngine) Run(args ...string) error {
	cmd := runtimeCommand(c.Path, args...)
	cmd.Stdout, cmd.Stderr = c.Stderr, c.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", c.Path, firstArgs(args), err)
	}
	return nil
}

// firstArgs は、エラーに出す命令の頭（長い引数を並べない）。
func firstArgs(args []string) string {
	if len(args) > 2 {
		args = args[:2]
	}
	return strings.Join(args, " ")
}

// RunProcess は、ランタイムを子のプロセスで動かし、終了コードを返す（端末はそのまま渡す）。
// エージェントが終わったあとに片付けるため、exec で置き換えない。Ctrl-C・SIGTERM・SIGHUP は
// moatly では止まらずに子に渡し、子（とコンテナ）が終わるのを待つ。
func RunProcess(path string, args []string) (int, error) {
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	return runProcess(path, args, sigs)
}

// ExitError は、エージェント（ランタイムの子のプロセス）が 0 以外で終わったこと。moatly も同じ終了コードで終わる。
type ExitError struct{ Code int }

func (e ExitError) Error() string { return fmt.Sprintf("exit status %d", e.Code) }

// runProcess は path を子のプロセスで動かし、終了コードを返す。sigs で受けたシグナルは子に渡す。
func runProcess(path string, args []string, sigs <-chan os.Signal) (int, error) {
	cmd := runtimeCommand(path, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	done := make(chan struct{})
	go func() {
		for {
			select {
			case s := <-sigs:
				_ = cmd.Process.Signal(s) // ランタイムがコンテナに渡す
			case <-done:
				return
			}
		}
	}()
	err := cmd.Wait()
	close(done)
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal()), nil
		}
		return ee.ExitCode(), nil
	}
	return 0, err
}

// pathWithDir は、PATH の値 path の最後に dir を足す（既にあればそのまま）。
func pathWithDir(path, dir string) string {
	if path == "" {
		return dir
	}
	if slices.Contains(filepath.SplitList(path), dir) {
		return path
	}
	return path + string(filepath.ListSeparator) + dir
}

// runtimeCommand は、ランタイムを動かす命令を作る。ランタイムのフォルダを PATH の最後に足す。
// PATH の外で見つけたランタイム（Docker Desktop のアプリの中など）が、同じフォルダのヘルパー
// （docker-credential-desktop など）を見つけられるように。
func runtimeCommand(path string, args ...string) *exec.Cmd {
	cmd := exec.Command(path, args...)
	cmd.Env = append(os.Environ(), "PATH="+pathWithDir(os.Getenv("PATH"), filepath.Dir(path)))
	return cmd
}
