package launch

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

// Lease は、起動している moatly が使っている組み合わせの印。
// 置き場所の leases/ の下のファイルに組み合わせのハッシュを書き、プロセスが生きているあいだ flock で持つ。
// プロセスが終われば（kill -9 でも）OS がロックを外すので、持ち主のいないファイルは古いと分かる。
// エージェントのコンテナが動き出す前の、起動の途中の組み合わせを片付けから守る。
type Lease struct {
	f    *os.File
	name string
}

// TakeLease は、組み合わせ hash のリースを取る。
func TakeLease(dir, hash string) (*Lease, error) {
	d := filepath.Join(dir, "leases")
	if err := os.MkdirAll(d, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(d, strconv.Itoa(os.Getpid())+"-"+randomID()), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		os.Remove(f.Name())
		return nil, err
	}
	if _, err := f.WriteString(hash); err != nil {
		f.Close()
		os.Remove(f.Name())
		return nil, err
	}
	return &Lease{f: f, name: filepath.Base(f.Name())}, nil
}

// Release は、リースを手放す（ファイルを消してからロックを外す）。
func (l *Lease) Release() {
	if l == nil || l.f == nil {
		return
	}
	os.Remove(l.f.Name())
	l.f.Close()
	l.f = nil
}

// LiveLeases は、持ち主のいるリースの組み合わせ（重複なし・並べたもの）。持ち主のいないファイルは消す。
func LiveLeases(dir string) []string {
	d := filepath.Join(dir, "leases")
	entries, _ := os.ReadDir(d) // なければ空
	seen := map[string]bool{}
	var hashes []string
	for _, e := range entries {
		p := filepath.Join(d, e.Name())
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
		if err == nil {
			os.Remove(p) // 持ち主がいない
			f.Close()
			continue
		}
		if errors.Is(err, syscall.EWOULDBLOCK) {
			b, _ := os.ReadFile(p)
			if h := strings.TrimSpace(string(b)); h != "" && !seen[h] {
				seen[h] = true
				hashes = append(hashes, h)
			}
		}
		f.Close()
	}
	sort.Strings(hashes)
	return hashes
}

// LockState は、置き場所の下のロックを取る（ネットワーク・proxy・llm を作る・消すを順番にする）。
// 片付けは「使われていないか」をロックの中で確かめ直してから消すので、起動の途中のものを消さない。
func LockState(dir string) (func(), error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// Name は、リースの名前（leases/ の下のファイルの名前）。エージェントのコンテナのラベルに付ける。
func (l *Lease) Name() string { return l.name }

// LeaseAlive は、名前 name のリースの持ち主の moatly が生きているか。
func LeaseAlive(dir, name string) bool {
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return false
	}
	f, err := os.Open(filepath.Join(dir, "leases", name))
	if err != nil {
		return false // 無い（手放した・持ち主のいないものとして消された）
	}
	defer f.Close()
	// 持ち主が生きていれば、そのロックで取れない
	return errors.Is(syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}

// leaseAlive は、置き場所 dir のリースで持ち主が生きているかを確かめる関数（Ensurer.Alive）。
func leaseAlive(dir string) func(string) bool {
	return func(name string) bool { return LeaseAlive(dir, name) }
}
