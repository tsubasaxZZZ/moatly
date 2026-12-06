package launch

// テストリスト（ランタイムを子のプロセスで動かす。終わったあとに片付けるため、exec で置き換えない）
//   [x] 子のプロセスの終了コードを返す
//   [x] 受け取ったシグナル（Ctrl-C・SIGTERM・SIGHUP）は子のプロセスに渡し、moatly は子が終わるまで待つ
//   [ ] ランタイムの子のプロセスには、ランタイムのフォルダを PATH に足して渡す（PATH の外の docker が、同じフォルダの
//       docker-credential-desktop を見つけられずにビルドで失敗した）。CommandEngine も同じ
//   [ ] PATH に既にあれば足さない・PATH が空なら、そのフォルダだけ

import (
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestRunProcess_子のプロセスの終了コードを返す(t *testing.T) {
	code, err := runProcess("/bin/sh", []string{"-c", "exit 3"}, nil)
	if err != nil || code != 3 {
		t.Errorf("runProcess() = %d, %v, want 3", code, err)
	}
}

func TestRunProcess_シグナルを子のプロセスに渡し子が終わるまで待つ(t *testing.T) {
	sigs := make(chan os.Signal, 1)
	go func() {
		time.Sleep(300 * time.Millisecond)
		sigs <- syscall.SIGTERM
	}()
	code, err := runProcess("/bin/sh", []string{"-c", "trap 'exit 7' TERM; while :; do sleep 0.05; done"}, sigs)
	if err != nil || code != 7 {
		t.Errorf("runProcess() = %d, %v, want 7（子が SIGTERM を受けて終わる）", code, err)
	}
}

// runtimeWithHelper は、同じフォルダに helper を置いたランタイムの偽物を作る。偽物は helper が PATH で見つかれば 0 で終わる。
func runtimeWithHelper(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	rt := filepath.Join(dir, "docker")
	if err := os.WriteFile(rt, []byte("#!/bin/sh\ncommand -v moatly-test-helper >/dev/null || exit 9\necho found\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "moatly-test-helper"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	return rt
}

func TestRunProcess_ランタイムのフォルダをPATHに足して同じフォルダのヘルパーが見つかる(t *testing.T) {
	rt := runtimeWithHelper(t)
	if code, err := runProcess(rt, nil, nil); err != nil || code != 0 {
		t.Errorf("runProcess() = %d, %v, want 0（同じフォルダの helper が PATH で見つかる）", code, err)
	}
}

func TestCommandEngine_ランタイムのフォルダをPATHに足して同じフォルダのヘルパーが見つかる(t *testing.T) {
	rt := runtimeWithHelper(t)
	if out, err := (CommandEngine{Path: rt}).Output(); err != nil || out != "found\n" {
		t.Errorf("Output() = %q, %v, want found", out, err)
	}
	if err := (CommandEngine{Path: rt, Stderr: io.Discard}).Run(); err != nil {
		t.Errorf("Run() = %v, want nil", err)
	}
}

func TestPathWithDir_既にあれば足さず空ならそのフォルダだけ(t *testing.T) {
	for _, c := range []struct{ path, dir, want string }{
		{"/usr/bin:/bin", "/opt/x/bin", "/usr/bin:/bin:/opt/x/bin"},
		{"/usr/bin:/opt/x/bin:/bin", "/opt/x/bin", "/usr/bin:/opt/x/bin:/bin"},
		{"", "/opt/x/bin", "/opt/x/bin"},
	} {
		if got := pathWithDir(c.path, c.dir); got != c.want {
			t.Errorf("pathWithDir(%q, %q) = %q, want %q", c.path, c.dir, got, c.want)
		}
	}
}
