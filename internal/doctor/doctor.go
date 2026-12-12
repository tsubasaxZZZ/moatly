// Package doctor は、moatly を動かすのに要るもの（設定・ランタイム・LLM など）がそろっているかを確かめる。
// 何も変えない: ファイル・イメージ・コンテナ・ネットワーク・VM を作らない、消さない。
// 外に問い合わせるのは、起動のときと同じ LLM の URL だけ。API キーの中身は読まない。
package doctor

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/tsubasaxZZZ/moatly/internal/agent"
	"github.com/tsubasaxZZZ/moatly/internal/config"
	"github.com/tsubasaxZZZ/moatly/internal/launch"

	"github.com/tsubasaxZZZ/moatly/internal/runtime"
)

// Status は 1 つの確かめの結果。
type Status string

const (
	OK   Status = "ok"   // よい
	Fail Status = "fail" // 問題がある（直し方 Fix を付ける）
	Skip Status = "skip" // 当てはまらない・まだ
)

// Check は 1 つの確かめ。
type Check struct {
	ID         string
	Status     Status
	Detail     string
	Fix        string // 直し方（Fail のとき）
	Note       string // 直し方に添える注意（例: large download）
	NeedsHuman bool   // 人に聞いてから直す
}

// Report は doctor の結果。
type Report struct {
	Checks []Check
}

// Engine は、ランタイムの命令を実行して標準出力を返す（launch.Engine と同じ形）。doctor は Output しか使わない。
type Engine interface {
	Output(args ...string) (string, error)
	Run(args ...string) error
}

// Host は、doctor が見る外の世界。テストでは偽物に差し替える。
type Host struct {
	Getenv   func(string) string
	Home     string
	GOOS     string // runtime.GOOS
	Find     func(name string) (runtime.Found, error)
	Engine   func(runtime.Found) Engine
	IsOllama func(baseURL string, t launch.LLMTLS) (bool, error)    // 起動と同じ判定（launch.IsOllama）
	Get      func(url string, t launch.LLMTLS) (int, []byte, error) // LLM の一覧を読む（状態コードと本文）。証明書は t のとおりに確かめる
	Lstat    func(name string) (fs.FileInfo, error)                 // API キーのファイルを見る（中身は読まない）
	Defs     fs.FS                                                  // コンテナの定義（containers.FS）
	Now      func() time.Time                                       // 今の時刻（MCP のサインインの期限の目安）。nil なら time.Now
}

// Run は、10 個の項目を確かめる。
func Run(h Host) Report {
	s := &state{h: h}
	var r Report
	r.Checks = append(r.Checks, s.checkConfig(), s.checkRuntime(), s.checkMachine(), s.checkLLM(), s.checkModel(), s.checkAPIKey(), s.checkProfiles(), s.checkMCP(), s.checkOTel(), s.checkImages())
	return r
}

// state は、前の項目で分かったこと（あとの項目が使う）。
type state struct {
	h         Host
	cfg       config.Config
	cfgShort  string          // 設定ファイルの場所（~ で短くしたもの）
	cfgOK     bool            // 設定ファイル（と環境変数）を読めた
	res       config.Resolved // 外の LLM の承認を除いて決めた設定
	resOK     bool
	found     *runtime.Found // 見つかったランタイム（無ければ nil）
	eng       Engine
	ep        config.Endpoint // LLM の宛先
	ollama    bool            // LLM が Ollama
	llmUp     bool            // LLM に届いた
	connected bool            // ランタイムにつながった
	llmTLS    launch.LLMTLS   // LLM の証明書の確かめ方（llm と model の問い合わせで同じものを使う）
}

// checkConfig は、設定ファイルを読めるかを確かめる。
func (s *state) checkConfig() Check {
	h := s.h
	c := Check{ID: "config"}
	// 設定ファイル（と MOATLY_CONFIG）は人のもの。AI のエージェントは直さずに人に見せる（docs/setup-for-agents.md）
	p, err := config.Path(h.Getenv, h.Home)
	if err != nil {
		return fail(c, err.Error(), "set MOATLY_CONFIG to an absolute path, or unset it", true)
	}
	s.cfgShort = short(h.Home, p)
	fix := "edit " + s.cfgShort + " (see Settings in the README)"
	cfg, err := config.Load(p)
	if err == nil {
		cfg, err = config.ApplyEnv(cfg, h.Getenv)
	}
	if err != nil {
		return fail(c, err.Error(), fix, true)
	}
	s.cfg, s.cfgOK = cfg, true
	// 外の LLM の承認は llm の項目で見る。ここではそれ以外（プロファイルなど）を起動と同じに確かめる
	approved := cfg
	approved.LLM.RemoteApproved = cfg.LLM.URL
	dir := filepath.Dir(p)
	r, err := config.Resolve(approved, config.Flags{}, config.ProfileDir{Dir: filepath.Join(dir, "profiles")})
	if err != nil {
		return fail(c, err.Error(), fix, true)
	}
	def, err := launch.LoadAgent(filepath.Join(dir, "agents"), r.Agent)
	if err == nil {
		_, err = def.Build(agent.LLM{Mode: agent.ModeOllama, BaseURL: agent.RelayURL, Model: r.LLM.Model, Context: r.LLM.Context})
	}
	if err != nil {
		return fail(c, err.Error(), "fix the agent definition in "+short(h.Home, filepath.Join(dir, "agents"))+", or the agent in "+short(h.Home, p), true)
	}
	s.res, s.resOK = r, true
	c.Status, c.Detail = OK, short(h.Home, p)
	if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
		c.Detail += " (not found; using defaults)"
	}
	return c
}

// checkRuntime は、起動と同じ探し方でランタイムを見つけ、版とパスを出す。
func (s *state) checkRuntime() Check {
	h := s.h
	c := Check{ID: "runtime"}
	name := s.cfg.Runtime
	if !s.cfgOK || name == "auto" {
		name = ""
	}
	found, err := h.Find(name)
	if err != nil {
		return fail(c, err.Error(), installHint(h.GOOS), true)
	}
	s.found, s.eng = &found, h.Engine(found)
	c.Status, c.Detail = OK, found.Path
	client := ""
	if out, err := s.eng.Output("--version"); err == nil {
		if client = versionRE.FindString(out); client != "" {
			c.Detail = found.Name + " " + client + " (" + found.Path + ")"
		}
	}
	server, err := s.eng.Output("version", "--format", "{{.Server.Version}}")
	s.connected = err == nil
	// 柵を作るのはサーバー（エンジン）なので、その版が下限を満たすかを見る。
	// つながらない（Mac の VM が止まっている）ときは、手元の命令の版で見る（読めなければ見ない）
	v := strings.TrimSpace(server)
	if !s.connected {
		v = client
	}
	if v != "" || s.connected {
		if err := runtime.CheckVersion(found.Name, v); err != nil {
			return fail(c, err.Error()+" ("+found.Path+")", updateHint(found.Name), true)
		}
	}
	if !s.connected && !s.usesMachine() {
		return fail(c, c.Detail+": cannot connect", launch.StartHint(found.Name), true)
	}
	return c
}

// checkMachine は、macOS の Podman の machine（VM）が動いているかを確かめる。
func (s *state) checkMachine() Check {
	c := Check{ID: "machine"}
	if s.found == nil {
		return skip(c, "no container runtime")
	}
	if !s.usesMachine() {
		return skip(c, "not needed (only Podman on macOS uses a VM)")
	}
	out, err := s.eng.Output("machine", "inspect", "--format", "{{.State}} {{.Rootful}}")
	if err != nil {
		c = fail(c, "no podman machine", "podman machine init --rootful && podman machine start", true)
		c.Note = "creates a VM"
		return c
	}
	f := strings.Fields(out)
	if len(f) == 2 && f[0] != "running" {
		return fail(c, "podman machine is "+f[0], "podman machine start", true)
	}
	if len(f) == 2 && f[1] != "true" {
		return ok(c, "podman machine running (rootless; not the tested setup)")
	}
	return ok(c, "podman machine running (rootful)")
}

// checkLLM は、起動と同じ判定（/api/version）で LLM に届くか、Ollama かを確かめる。
func (s *state) checkLLM() Check {
	c := Check{ID: "llm"}
	if !s.cfgOK {
		return skip(c, "cannot check (the config has a problem)")
	}
	ep, err := config.ParseLLMURL(s.cfg.LLM.URL)
	if err != nil {
		return skip(c, "cannot check (see config)") // config の項目が同じ誤りを fail にしている
	}
	s.ep = ep
	if !ep.Local && s.cfg.LLM.RemoteApproved != s.cfg.LLM.URL {
		// 外に送ってよいかは人が決める。承認されていない宛先には問い合わせない
		c = fail(c, s.cfg.LLM.URL+" is outside this machine and not approved",
			"a person adds \"remote_approved: "+s.cfg.LLM.URL+"\" under llm: in "+s.cfgShort, true)
		c.Note = "your data will be sent to this server; an AI agent must not write this line"
		return c
	}
	// 証明書の確かめ方は、起動・中継と同じ（llm.ca_file の CA も、起動と同じ確かめで読む。読むだけ）
	llmTLS, err := launch.LLMTLSFor(config.LLMEndpoint{InsecureSkipVerify: s.cfg.LLM.InsecureSkipVerify, CAFile: s.cfg.LLM.CAFile})
	if err != nil {
		// どの CA を信頼するかは人が決める。確かめ方が決まらないので、LLM には問い合わせない
		c = fail(c, err.Error(), "a person fixes llm.ca_file in "+s.cfgShort+
			" (a PEM file with the CA certificates that sign the LLM's certificate; not a symbolic link), or removes the line", true)
		c.Note = "which CA to trust is a person's decision; an AI agent must not write or change this line"
		return c
	}
	s.llmTLS = llmTLS
	isOllama, err := s.h.IsOllama(ep.Origin(), s.llmTLS)
	if err != nil {
		fix := "start Ollama (open the Ollama app, or run: ollama serve)"
		if !ep.Local {
			fix = "check that " + ep.Origin() + " is up and reachable from this machine"
		}
		return fail(c, "cannot reach "+ep.Origin()+": "+err.Error(), fix, true)
	}
	s.llmUp = true
	s.ollama = isOllama
	target, kind := ep.Origin(), "Ollama"
	if !isOllama {
		target, kind = s.cfg.LLM.URL, "OpenAI-compatible"
	}
	if s.cfg.LLM.CAFile != "" {
		// 警告ではない（確かめは保たれている）。何を足して確かめているかを見せる
		kind += "; also trusting the CA certificates in " + short(s.h.Home, s.cfg.LLM.CAFile) + ", llm.ca_file"
	}
	detail := target + " (" + kind + ")"
	if s.cfg.LLM.InsecureSkipVerify {
		// 人が選んだ設定なので問題に数えない。ただし、何を失っているかと、誰が書く行かを毎回見せる
		detail += " ⚠ TLS certificate not verified (llm.insecure_skip_verify; set by a person, an AI agent must not write this line)"
	}
	return ok(c, detail)
}

// checkModel は、設定のモデルが LLM にあるかを確かめる。
func (s *state) checkModel() Check {
	c := Check{ID: "model"}
	if !s.llmUp {
		return skip(c, "cannot check (see llm)")
	}
	model := s.cfg.LLM.Model
	names, err := s.models()
	if errors.Is(err, errNeedsKey) {
		// doctor はキーを読まない（キーを持つのは中継だけ）。確かめられないことをそのまま言う
		return skip(c, "cannot check: the LLM needs the API key to list its models, and moatly doctor does not use the key. Check llm.model yourself.")
	}
	if err != nil {
		return skip(c, "cannot list the models of the LLM ("+err.Error()+")")
	}
	for _, n := range names {
		if n == model || (s.ollama && !strings.Contains(model, ":") && n == model+":latest") {
			return ok(c, model)
		}
	}
	if s.ollama {
		c = fail(c, model+" is not in Ollama", "ollama pull "+model, true)
		c.Note = "large download"
		return c
	}
	return fail(c, model+" is not offered by the LLM",
		"set llm.model in "+s.cfgShort+" to one of: "+strings.Join(names, ", "), true)
}

// errNeedsKey は、LLM がモデルの一覧にキーを求めた（401・403 を返した）こと。
var errNeedsKey = errors.New("the LLM needs the API key to list its models")

// models は、LLM にあるモデルの名前の一覧（Ollama は /api/tags、OpenAI 互換は <url>/models）。
func (s *state) models() ([]string, error) {
	u := strings.TrimRight(s.cfg.LLM.URL, "/") + "/models"
	if s.ollama {
		u = s.ep.Origin() + "/api/tags"
	}
	status, body, err := s.h.Get(u, s.llmTLS)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, fmt.Errorf("%s returned %d: %w", u, status, errNeedsKey)
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("%s returned %d", u, status)
	}
	var list struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("%s: %w", u, err)
	}
	var names []string
	for _, m := range list.Models {
		names = append(names, m.Name)
	}
	for _, m := range list.Data {
		names = append(names, m.ID)
	}
	return names, nil
}

// checkAPIKey は、API キーのファイルの有無と権限を確かめる。中身は読まない。
func (s *state) checkAPIKey() Check {
	c := Check{ID: "api_key"}
	p := launch.KeyPath(launch.DataDir(s.h.Getenv, s.h.Home))
	// 起動はキーのフォルダをマウントするので、フォルダがリンクなら起動と同じく止める
	if di, err := s.h.Lstat(filepath.Dir(p)); err == nil && !di.IsDir() {
		dir := filepath.Dir(p)
		return fail(c, short(s.h.Home, dir)+" must be a folder, not a symbolic link", "remove "+dir+", then run moatly login llm", true)
	}
	fi, err := s.h.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		if s.ollama && s.ep.Local {
			return skip(c, "not needed (local Ollama)")
		}
		// キーは人が自分の端末で置く（moatly login llm）
		c = skip(c, "not set (needed only if your LLM requires a key)")
		c.Fix, c.NeedsHuman = "moatly login llm", true
		return c
	}
	if err != nil {
		return fail(c, err.Error(), "", true)
	}
	if !fi.Mode().IsRegular() {
		return fail(c, short(s.h.Home, p)+" must be a regular file (not a link or folder)", "replace "+p+" with a regular file that holds only the key", true)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return fail(c, fmt.Sprintf("%s can be read by other users (mode %04o)", short(s.h.Home, p), fi.Mode().Perm()), "chmod 600 "+p+", or save it again with moatly login llm", true)
	}
	return ok(c, fmt.Sprintf("%s (mode %04o)", short(s.h.Home, p), fi.Mode().Perm()))
}

// checkProfiles は、有効なプロファイルの名前と、宛先・ツールの数を出す。
func (s *state) checkProfiles() Check {
	c := Check{ID: "profiles"}
	if !s.resOK {
		return skip(c, "cannot check (the config has a problem)")
	}
	if len(s.res.Profiles) == 0 {
		return skip(c, "none enabled")
	}
	return ok(c, fmt.Sprintf("%s (%s, %s)", strings.Join(s.res.Profiles, ", "),
		plural(len(s.res.Egress), "destination"), plural(len(s.res.Tools), "tool")))
}

// checkMCP は、使う外の MCP（設定ファイルと、設定の profiles の分）の名前と、トークンの有無・サインインの期限の目安を出す。
// トークンの中身は読まない（サインインの期限は、秘密を含まない status.json から読む）。
func (s *state) checkMCP() Check {
	c := Check{ID: "mcp"}
	if !s.resOK {
		return skip(c, "cannot check (the config has a problem)")
	}
	if len(s.res.MCP) == 0 {
		return skip(c, "none")
	}
	data := launch.DataDir(s.h.Getenv, s.h.Home)
	now := time.Now
	if s.h.Now != nil {
		now = s.h.Now
	}
	var names []string
	for _, m := range s.res.MCP {
		p := launch.MCPTokenPath(data, m.URL)
		status, good := launch.MCPAuthStatus(s.h.Lstat, data, m.URL, m.Name, now())
		if inner, isOAuth := strings.CutPrefix(status, "oauth ("); isOAuth {
			// サインイン（人がブラウザで行う。moatly mcp login）
			if !good {
				fix := "a person signs in again: moatly mcp login " + m.Name
				if strings.HasPrefix(inner, "mode ") {
					fix = "chmod 600 " + launch.MCPOAuthStore(data, m.URL).StateFile() + ", or sign in again with moatly mcp login " + m.Name
				}
				return fail(c, m.Name+": "+status, fix, true)
			}
			names = append(names, m.Name+" (oauth, "+strings.TrimSuffix(inner, ")")+")")
			continue
		}
		if !good {
			// トークンは人が自分の端末で置く（moatly mcp login）
			fix := "chmod 600 " + p + ", or save it again with moatly mcp login " + m.Name + " --token"
			if !strings.HasPrefix(status, "token (mode") {
				fix = "remove " + p + ", then run moatly mcp login " + m.Name + " --token"
			}
			return fail(c, m.Name+": "+status, fix, true)
		}
		if status == "none" {
			status = "no token"
		}
		names = append(names, m.Name+" ("+status+")")
	}
	return ok(c, strings.Join(names, ", "))
}

// checkOTel は、OpenTelemetry の送り先（設定ファイルの otel:）と、このマシンか外か・信号・認証の有無を出す。
// 送り先の形は config が確かめる（形が違えば config が fail）。認証の中身は読まない（lstat だけ）。
func (s *state) checkOTel() Check {
	c := Check{ID: "otel"}
	if !s.resOK {
		return skip(c, "cannot check (the config has a problem)")
	}
	o := s.res.OTel
	if o == nil {
		return skip(c, "off")
	}
	p := launch.OTelAuthPath(launch.DataDir(s.h.Getenv, s.h.Home))
	status, good := launch.OTelAuthStatus(s.h.Lstat, p)
	if !good {
		// 認証は人が自分の端末で置く（moatly login otel）
		fix := "chmod 600 " + p + ", or save them again with moatly login otel"
		if !strings.HasPrefix(status, "set (mode") {
			fix = "remove " + p + ", then run moatly login otel"
		}
		return fail(c, "credentials: "+status, fix, true)
	}
	where := "outside this machine"
	if o.Endpoint.Local {
		where = "this machine"
	}
	cred := "credentials set"
	if status == "none" {
		cred = "no credentials"
	}
	return ok(c, fmt.Sprintf("%s (%s; %s; %s)", o.URL, where, strings.Join(o.Signals, ", "), cred))
}

// checkImages は、起動に使うイメージが今の定義で作られているかを、ラベルを読むだけで確かめる（作らない）。
func (s *state) checkImages() Check {
	c := Check{ID: "images"}
	if s.found == nil {
		return skip(c, "cannot check (no container runtime)")
	}
	if !s.connected {
		return skip(c, "cannot check (cannot connect to "+s.found.Name+")")
	}
	if !s.resOK {
		return skip(c, "cannot check (the config has a problem)")
	}
	e := launch.Ensurer{RT: s.found.Runtime, Eng: s.eng, Defs: s.h.Defs}
	layers, err := launch.ProfileLayersFor(s.res)
	if err != nil {
		return fail(c, err.Error(), "", false)
	}
	st, err := e.ImagesStatus(layers)
	if err != nil {
		return fail(c, err.Error(), "", false)
	}
	switch st {
	case launch.ImagesMissing:
		return skip(c, "not built yet (built on the first run; needs the internet)")
	case launch.ImagesStale:
		return skip(c, "out of date (rebuilt on the next run; needs the internet)")
	}
	return ok(c, "up to date")
}

// plural は "1 tool" / "2 tools"。
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// usesMachine は、ランタイムが VM（podman machine）の中で動くか（macOS の Podman）。
func (s *state) usesMachine() bool {
	return s.h.GOOS == "darwin" && s.found != nil && s.found.Name == "podman"
}

// versionRE は、ランタイムの --version の出力の版の部分。
var versionRE = regexp.MustCompile(`\d+\.\d+(\.\d+)?`)

// installHint は、ランタイムの入れ方（OS ごと）。
func installHint(goos string) string {
	if goos == "darwin" {
		return "install Podman: brew install podman (or the installer from https://podman.io), then podman machine init --rootful && podman machine start"
	}
	return "install Podman: sudo dnf install podman (Fedora, RHEL) or sudo apt install podman (Debian, Ubuntu)"
}

// updateHint は、ランタイムが古いときの更新の案内。
func updateHint(name string) string {
	if name == "docker" {
		return "update Docker to Engine 28 or later (Docker Desktop: Check for updates; Linux: https://docs.docker.com/engine/install/)"
	}
	return "update Podman to 6.0 or later (https://podman.io/docs/installation)"
}

// ok は、c を OK にする。
func ok(c Check, detail string) Check {
	c.Status, c.Detail = OK, detail
	return c
}

// skip は、c を Skip にする。
func skip(c Check, detail string) Check {
	c.Status, c.Detail = Skip, detail
	return c
}

// fail は、c を Fail にして詳細と直し方を入れる。
func fail(c Check, detail, fix string, human bool) Check {
	c.Status, c.Detail, c.Fix, c.NeedsHuman = Fail, detail, fix, human
	return c
}

// short は、ホームの下のパスを ~ で短くする。
func short(home, p string) string {
	if rel, err := filepath.Rel(home, p); err == nil && !strings.HasPrefix(rel, "..") {
		return "~/" + filepath.ToSlash(rel)
	}
	return p
}

// Problems は Fail の数。
func (r Report) Problems() int {
	n := 0
	for _, c := range r.Checks {
		if c.Status == Fail {
			n++
		}
	}
	return n
}

// OK は、問題が 1 つもないか。
func (r Report) OK() bool { return r.Problems() == 0 }
