package launch

// テストリスト（置き場所の下のロックとリース）
//   [x] 取っているリースの組み合わせは「動いている」に出る。手放したら出ない（ファイルも消える）
//   [x] 持ち主がいない（ロックの外れた）リースは古いとみなして消す（kill -9 や落ちたときの残り）
//   [x] ロックは同時に 1 つだけ。先に取った人が外すまで待つ
//   [x] リースの名前で、その持ち主の moatly が生きているかが分かる（手放した・無い名前なら生きていない）

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestLease_取っているあいだだけ動いているに出る(t *testing.T) {
	dir := t.TempDir()
	l, err := TakeLease(dir, setA)
	if err != nil {
		t.Fatal(err)
	}
	if got := LiveLeases(dir); !slices.Equal(got, []string{setA}) {
		t.Errorf("LiveLeases() = %q, want [%s]", got, setA)
	}
	l.Release()
	if got := LiveLeases(dir); len(got) != 0 {
		t.Errorf("LiveLeases() = %q, want 空", got)
	}
	if files, _ := os.ReadDir(filepath.Join(dir, "leases")); len(files) != 0 {
		t.Errorf("leases = %v, want ファイルが消える", files)
	}
}

func TestLease_持ち主のいないリースは古いとみなして消す(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, "leases", "999-dead")
	if err := os.MkdirAll(filepath.Dir(stale), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte(setB), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LiveLeases(dir); len(got) != 0 {
		t.Errorf("LiveLeases() = %q, want 空", got)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("古いリースが残っている: %v", err)
	}
}

func TestLock_同時に1つだけで先に取った人が外すまで待つ(t *testing.T) {
	dir := t.TempDir()
	unlock, err := LockState(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan struct{})
	go func() {
		u, err := LockState(dir)
		if err == nil {
			u()
		}
		close(got)
	}()
	select {
	case <-got:
		t.Fatal("先に取った人が外す前に取れた")
	case <-time.After(200 * time.Millisecond):
	}
	unlock()
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("外したあとも取れない")
	}
}

func TestLeaseAlive_リースの名前で持ち主が生きているかが分かる(t *testing.T) {
	dir := t.TempDir()
	l, err := TakeLease(dir, setA)
	if err != nil {
		t.Fatal(err)
	}
	name := l.Name()
	if name == "" || !LeaseAlive(dir, name) {
		t.Errorf("取っているリース %q が生きていない", name)
	}
	l.Release()
	if LeaseAlive(dir, name) {
		t.Errorf("手放したリース %q が生きている", name)
	}
	if LeaseAlive(dir, "999-nothere") || LeaseAlive(dir, "../lock") {
		t.Errorf("無い名前・おかしな名前が生きている")
	}
}
