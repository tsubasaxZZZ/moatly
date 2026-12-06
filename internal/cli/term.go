package cli

import (
	"bufio"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/term"
)

// IsTerminal は f が端末か。文字デバイスかどうかでは見分けない（/dev/null も文字デバイス）。
func IsTerminal(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

// StdinTerminal は、標準入力の端末。人がキーを打ち込むのに使う。
type StdinTerminal struct {
	reader *bufio.Reader
}

// IsTerminal は、標準入力が端末か。
func (t *StdinTerminal) IsTerminal() bool { return IsTerminal(os.Stdin) }

// ReadHidden は、画面に出さずに 1 行読む。読んでいる途中で Ctrl-C を押されても、画面に出す設定に戻してから終わる。
func (t *StdinTerminal) ReadHidden() ([]byte, error) {
	fd := int(os.Stdin.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return nil, err
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	defer func() {
		signal.Stop(sig)
		close(done)
	}()
	go func() {
		select {
		case <-sig:
			_ = term.Restore(fd, state)
			fmt.Fprintln(os.Stderr)
			os.Exit(130)
		case <-done:
		}
	}()
	return term.ReadPassword(fd)
}

// ReadLine は 1 行読む（y/N の答え）。
func (t *StdinTerminal) ReadLine() (string, error) {
	if t.reader == nil {
		t.reader = bufio.NewReader(os.Stdin)
	}
	return t.reader.ReadString('\n')
}
