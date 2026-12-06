package runtime

// テストリスト（ランタイムの版の下限）
//   [x] Docker は Engine 28 以上なら通す（isolated のゲートウェイが要る）
//   [x] Docker 27 は止める。何の版が要るかを言う
//   [x] Podman は 6.0 以上なら通す（結合テストが通った 6.2 の major）
//   [x] Podman 5 は止める
//   [x] 版の後ろの -rc・改行などは無視して数字で比べる（29.10.1 > 28.0、28.0.0-rc.1 は 28.0）
//   [x] 版が読めなければ止める（確かめられないものを通さない）

import (
	"strings"
	"testing"
)

func TestCheckVersion_Docker28以上なら通す(t *testing.T) {
	for _, v := range []string{"28.0.0", "28.5.2", "29.10.1"} {
		if err := CheckVersion("docker", v); err != nil {
			t.Errorf("CheckVersion(docker, %s) = %v, want nil", v, err)
		}
	}
}

func TestCheckVersion_Docker27は止める(t *testing.T) {
	err := CheckVersion("docker", "27.5.1")
	if err == nil || !strings.Contains(err.Error(), "28.0") {
		t.Errorf("CheckVersion(docker, 27.5.1) = %v, want 28.0 を言うエラー", err)
	}
}

func TestCheckVersion_Podman6以上なら通しPodman5は止める(t *testing.T) {
	for _, v := range []string{"6.0.0", "6.2.1", "7.1"} {
		if err := CheckVersion("podman", v); err != nil {
			t.Errorf("CheckVersion(podman, %s) = %v, want nil", v, err)
		}
	}
	err := CheckVersion("podman", "5.6.2")
	if err == nil || !strings.Contains(err.Error(), "6.0") {
		t.Errorf("CheckVersion(podman, 5.6.2) = %v, want 6.0 を言うエラー", err)
	}
}

func TestCheckVersion_版の後ろの印は無視して数字で比べる(t *testing.T) {
	for _, v := range []string{"28.0.0-rc.1", "28", "v28.1.0", "6.0.0-dev", "29.10.1\n"} {
		name := "docker"
		if strings.HasPrefix(v, "6") {
			name = "podman"
		}
		if err := CheckVersion(name, v); err != nil {
			t.Errorf("CheckVersion(%s, %s) = %v, want nil", name, v, err)
		}
	}
}

func TestCheckVersion_版が読めなければ止める(t *testing.T) {
	for _, v := range []string{"", "unknown", "dev"} {
		err := CheckVersion("docker", v)
		if err == nil || !strings.Contains(err.Error(), "cannot read") {
			t.Errorf("CheckVersion(docker, %q) = %v, want 読めないと言うエラー", v, err)
		}
	}
}
