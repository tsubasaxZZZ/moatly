package launch

// テストリスト（起動の前の確かめ: Host.Preflight。中身は doctor.Preflight、つなぐのは cmd/moatly）
//   [x] Preflight が失敗したら、そのエラーを返し、ランタイムに命令を送らず、起動もしない
//   [-] 作業フォルダ・定義を確かめる前、リース・ロックを作る前、--shell でも呼ぶ（Run の先頭で呼ぶので最初から通る。テストは書かない）
//   → LLM に届かなければ止める（openai とみなさない）は llm_test.go・launch_test.go

import (
	"errors"
	"testing"
)

var errNotStarted = errors.New("not started")

func TestRun_起動の前の確かめが失敗したらランタイムに命令を送らず起動しない(t *testing.T) {
	h := newTestHost(t)
	called := 0
	host := h.host()
	host.Preflight = func(bool) error { called++; return errNotStarted }
	err := Run(Options{}, host)
	if !errors.Is(err, errNotStarted) {
		t.Errorf("Run = %v, want %v", err, errNotStarted)
	}
	if called != 1 {
		t.Errorf("Preflight を %d 回呼んだ, want 1", called)
	}
	if len(h.fake.calls) != 0 || h.execArgs != nil {
		t.Errorf("ランタイムに命令を送った: %v, exec %v", h.fake.calls, h.execArgs)
	}
}
