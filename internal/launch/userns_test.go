package launch

import (
	"slices"

	"github.com/tsubasaxZZZ/moatly/internal/runtime"
	"strings"
	"testing"
)

// podmanInfoUserNS は、ローカルの rootless かを読む podman info の引数をつないだもの。
const podmanInfoUserNS = "info --format {{.Host.Security.Rootless}} {{.Host.ServiceIsRemote}}"

const keepID = "--userns=keep-id:uid=1000,gid=1000"

func TestRun_ローカルのrootlessのPodmanならエージェントにだけkeep_idを付ける(t *testing.T) {
	h := newTestHost(t)
	h.fake.replies[podmanInfoUserNS] = "true false\n"
	args := h.mustRun(Options{})
	if !slices.Contains(args, keepID) {
		t.Errorf("exec = %q, want %s", args, keepID)
	}
	for _, c := range h.fake.calls {
		if strings.Join(c[:min(2, len(c))], " ") == "run -d" && slices.ContainsFunc(c, func(a string) bool { return strings.HasPrefix(a, "--userns") }) {
			t.Errorf("中継のコンテナに --userns が付いた: %q", c)
		}
	}
}

func TestRun_rootfulやリモートのPodmanならkeep_idを付けない(t *testing.T) {
	for _, info := range []string{"false true\n", "true true\n", "false false\n"} {
		h := newTestHost(t)
		h.fake.replies[podmanInfoUserNS] = info
		if args := h.mustRun(Options{}); slices.Contains(args, keepID) {
			t.Errorf("info %q: exec = %q, want keep-id なし", info, args)
		}
	}
}

func TestRun_Dockerならpodman_infoを見ずkeep_idを付けない(t *testing.T) {
	h := newTestHost(t)
	h.fake.replies[podmanInfoUserNS] = "true false\n"
	host := h.host()
	host.Find = func(string) (runtime.Found, error) {
		return runtime.Found{Name: "docker", Path: "/usr/local/bin/docker", Runtime: runtime.Docker{}}, nil
	}
	if err := Run(Options{}, host); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if h.fake.called(podmanInfoUserNS) {
		t.Errorf("docker に podman info を聞いた: %q", h.fake.calls)
	}
}
