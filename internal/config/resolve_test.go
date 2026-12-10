package config

// テストリスト（Resolve: 設定ファイルの中身とコマンドの引数から、実際に使う設定を決める）
//   [x] workdir: ro で --rw なしなら読み取り専用
//   [x] workdir: rw なら --rw がなくても書ける
//   [x] --rw を付ければ設定にかかわらず書ける
//   [x] -p のプロファイルは設定の profiles に足される（重複は1つに）
//   [x] 知らないプロファイルの名前はエラー（使える名前の一覧付き）
//   [x] 使えるプロファイルが 1 つもなければ一覧は none と書く
//   [x] 知らないプロファイルのエラーに、プロファイルを置く場所（実際のフォルダの <name>.yaml）を書く
//   [x] 有効なプロファイルの egress を集める（重複は1つに）
//   [x] 外の LLM は remote_approved が一致しないと使えない
//   [x] llm.insecure_skip_verify は LLMEndpoint に引き継ぐ（起動・中継・doctor が同じ値を見る）
//   [x] llm.ca_file（絶対パス）は LLMEndpoint に引き継ぐ
//   [x] egress は小文字に揃えてから重ねる（大文字と小文字の違いで同じ宛先が 2 つにならない）

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestResolve_workdirがrwならrwを付けなくても書ける(t *testing.T) {
	cfg := Default()
	cfg.Workdir = "rw"
	got, err := Resolve(cfg, Flags{}, nil)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if !got.WorkdirRW {
		t.Error("WorkdirRW = false, want true")
	}
}

func TestResolve_workdirがroでrwを付けなければ読み取り専用(t *testing.T) {
	got, err := Resolve(Default(), Flags{}, nil)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if got.WorkdirRW {
		t.Error("WorkdirRW = true, want false")
	}
}

func TestResolve_rwを付ければ設定がroでも書ける(t *testing.T) {
	got, err := Resolve(Default(), Flags{RW: true}, nil)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if !got.WorkdirRW {
		t.Error("WorkdirRW = false, want true")
	}
}

// fakeProfiles は、名前とプロファイルの対応をそのまま返す偽物。
type fakeProfiles map[string]Profile

func (f fakeProfiles) Profile(name string) (Profile, bool, error) {
	p, ok := f[name]
	return p, ok, nil
}

func (f fakeProfiles) Names() ([]string, error) {
	var names []string
	for n := range f {
		names = append(names, n)
	}
	return names, nil
}

func TestResolve_pのプロファイルは設定のprofilesに足され重複は1つになる(t *testing.T) {
	cfg := Default()
	cfg.Profiles = []string{"redhat", "github"}
	src := fakeProfiles{"redhat": {}, "github": {}, "pypi": {}}
	got, err := Resolve(cfg, Flags{Profiles: []string{"pypi", "redhat"}}, src)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	want := []string{"redhat", "github", "pypi"}
	if !reflect.DeepEqual(got.Profiles, want) {
		t.Errorf("Profiles = %v, want %v", got.Profiles, want)
	}
}

func TestResolve_知らないプロファイルの名前はエラーで使える名前の一覧付き(t *testing.T) {
	src := fakeProfiles{"redhat": {}, "github": {}}
	_, err := Resolve(Default(), Flags{Profiles: []string{"redaht"}}, src)
	if err == nil {
		t.Fatal("Resolve() error = nil, want error")
	}
	for _, s := range []string{"redaht", "github, redhat"} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q does not contain %q", err, s)
		}
	}
}

func TestResolve_有効なプロファイルのegressを集め重複は1つになる(t *testing.T) {
	src := fakeProfiles{
		"redhat": {Egress: []string{"docs.redhat.com:443", "access.redhat.com:443"}},
		"docs":   {Egress: []string{"docs.redhat.com:443"}},
		"pypi":   {Egress: []string{"pypi.org:443"}},
	}
	got, err := Resolve(Default(), Flags{Profiles: []string{"redhat", "docs"}}, src)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	want := []string{"docs.redhat.com:443", "access.redhat.com:443"}
	if !reflect.DeepEqual(got.Egress, want) {
		t.Errorf("Egress = %v, want %v", got.Egress, want)
	}
}

func TestResolve_egressはhost443の形だけ受け付ける(t *testing.T) {
	ok := []string{"docs.redhat.com:443", "pypi.org:443", "a-b.example.co.jp:443", "Docs.RedHat.com:443"}
	ng := []string{
		"docs.redhat.com:80",   // 443 以外
		"docs.redhat.com",      // ポートなし
		"docs.redhat.com:",     // ポートが空
		"*.redhat.com:443",     // ワイルドカード
		"1.2.3.4:443",          // IP アドレス
		"10.0.0.0/8:443",       // 範囲
		"[::1]:443",            // IPv6
		"localhost:443",        // ドメインでない名前
		"-bad.example.com:443", // ラベルの先頭がハイフン
		"example..com:443",     // 空のラベル
		"https://x.com:443",    // URL
		":443",
	}
	for _, e := range ok {
		src := fakeProfiles{"p": {Egress: []string{e}}}
		if _, err := Resolve(Default(), Flags{Profiles: []string{"p"}}, src); err != nil {
			t.Errorf("egress %q: error = %v, want nil", e, err)
		}
	}
	for _, e := range ng {
		src := fakeProfiles{"p": {Egress: []string{e}}}
		_, err := Resolve(Default(), Flags{Profiles: []string{"p"}}, src)
		if err == nil {
			t.Errorf("egress %q: error = nil, want error", e)
		} else if !strings.Contains(err.Error(), `"p"`) {
			t.Errorf("egress %q: error %q should name the profile", e, err)
		}
	}
}

func TestResolve_外のLLMはremote_approvedが一致しないと使えない(t *testing.T) {
	cfg := Default()
	cfg.LLM.URL = "https://api.example.com/v1"
	for _, approved := range []string{"", "https://api.example.com/v2", "https://other.example.com/v1"} {
		cfg.LLM.RemoteApproved = approved
		_, err := Resolve(cfg, Flags{}, nil)
		if !errors.Is(err, ErrRemoteNotApproved) {
			t.Errorf("remote_approved %q: error = %v, want ErrRemoteNotApproved", approved, err)
		}
	}
}

func TestResolve_外のLLMはremote_approvedが一致すれば使えてLLMの設定が返る(t *testing.T) {
	cfg := Default()
	cfg.LLM.URL = "https://api.example.com/v1"
	cfg.LLM.RemoteApproved = "https://api.example.com/v1"
	cfg.LLM.Model = "m"
	got, err := Resolve(cfg, Flags{}, nil)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	want := LLMEndpoint{
		Endpoint: Endpoint{Scheme: "https", Host: "api.example.com", Port: 443, Path: "/v1"},
		URL:      "https://api.example.com/v1",
		Model:    "m",
		Context:  32768,
	}
	if !reflect.DeepEqual(got.LLM, want) {
		t.Errorf("LLM = %+v, want %+v", got.LLM, want)
	}
}

func TestResolve_runtimeとagentは設定の値になる(t *testing.T) {
	cfg := Default()
	cfg.Runtime = "podman"
	cfg.Agent = "opencode"
	got, err := Resolve(cfg, Flags{}, nil)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if got.Runtime != "podman" || got.Agent != "opencode" {
		t.Errorf("Runtime, Agent = %q, %q", got.Runtime, got.Agent)
	}
}

func TestResolve_egressは小文字に揃えてから重ねる(t *testing.T) {
	src := fakeProfiles{
		"a": {Egress: []string{"Docs.RedHat.com:443"}},
		"b": {Egress: []string{"docs.redhat.com:443"}},
	}
	got, err := Resolve(Default(), Flags{Profiles: []string{"a", "b"}}, src)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	want := []string{"docs.redhat.com:443"}
	if !reflect.DeepEqual(got.Egress, want) {
		t.Errorf("Egress = %v, want %v", got.Egress, want)
	}
}

func TestResolve_使えるプロファイルが1つもなければ一覧はnoneと書く(t *testing.T) {
	_, err := Resolve(Default(), Flags{Profiles: []string{"nope"}}, fakeProfiles{})
	want := `unknown profile "nope" (available: none)`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Resolve() error = %v, want %q", err, want)
	}
}

func TestResolve_知らないプロファイルのエラーにプロファイルを置く場所を書く(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "profiles")
	_, err := Resolve(Default(), Flags{Profiles: []string{"nope"}}, ProfileDir{Dir: dir})
	want := `unknown profile "nope" (available: none). Put profiles in ` + filepath.Join(dir, "<name>.yaml")
	if err == nil || err.Error() != want {
		t.Errorf("Resolve() error = %v, want %q", err, want)
	}
}

func TestResolve_insecure_skip_verifyはLLMEndpointに引き継ぐ(t *testing.T) {
	cfg := Default()
	cfg.LLM.URL = "https://llm.example.com/v1"
	cfg.LLM.RemoteApproved = cfg.LLM.URL
	cfg.LLM.InsecureSkipVerify = true
	got, err := Resolve(cfg, Flags{}, nil)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if !got.LLM.InsecureSkipVerify {
		t.Error("LLM.InsecureSkipVerify = false, want true")
	}
}

func TestResolve_ca_fileはLLMEndpointに引き継ぐ(t *testing.T) {
	cfg := Default()
	cfg.LLM.URL = "https://llm.example.com/v1"
	cfg.LLM.RemoteApproved = cfg.LLM.URL
	cfg.LLM.CAFile = "/etc/corp/ca.pem"
	got, err := Resolve(cfg, Flags{}, nil)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if got.LLM.CAFile != "/etc/corp/ca.pem" {
		t.Errorf("LLM.CAFile = %q, want /etc/corp/ca.pem", got.LLM.CAFile)
	}
}
