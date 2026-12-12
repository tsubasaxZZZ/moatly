package launch

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tsubasaxZZZ/moatly/internal/agent"
	"github.com/tsubasaxZZZ/moatly/internal/config"
	"github.com/tsubasaxZZZ/moatly/internal/runtime"
	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

// Options は、コマンドの引数で決まる起動のしかた。
type Options struct {
	Agent        string   // 空なら設定の agent
	AgentArgs    []string // エージェントの命令のあとに足す引数
	Shell        bool     // エージェントの代わりに柵の中のシェル
	ShellCommand string   // Shell のとき、1 回だけ実行する命令（bash -c）
	HasCommand   bool     // ShellCommand が指定された
	RW           bool
	Out          string // 出力用のフォルダ（--out）。空なら無し。相対パスは WorkDir から
	Profiles     []string
}

// Host は、Run が触る外の世界。テストでは偽物に差し替える。
type Host struct {
	Getenv   func(string) string
	Home     string
	WorkDir  string
	Find     func(name string) (runtime.Found, error)
	Engine   func(runtime.Found) Engine
	Exec     func(path string, args []string) (int, error) // ランタイムを子のプロセスで動かし、終了コードを返す（端末をそのまま渡す）
	IsOllama func(baseURL string, t LLMTLS) (bool, error)
	Defs     fs.FS // コンテナの定義（containers.FS）
	Stderr   io.Writer
	TTY      bool
	// Preflight は、起動の前の確かめ（doctor と同じ判定）。問題があれば、それを書いてエラーを返す。nil なら確かめない
	Preflight func() error
	// Now は今の時刻（イメージを最後に使った日の記録と片付けに使う）。nil なら time.Now
	Now func() time.Time
	// HTTP は、MCP の OAuth のトークンを更新するのに使う（nil なら http.DefaultClient）
	HTTP *http.Client
	// RenewEvery は、エージェントが動いているあいだ、MCP のアクセストークンの期限を見る間隔（0 なら 5 秒）
	RenewEvery time.Duration
}

func (h Host) now() time.Time {
	if h.Now == nil {
		return time.Now()
	}
	return h.Now()
}

// Run は、柵の中でエージェント（またはシェル）を起動する。
func Run(opts Options, h Host) error {
	// 何かを作る前に確かめる（止まったときに何も残さない）
	if h.Preflight != nil {
		if err := h.Preflight(); err != nil {
			return err
		}
	}
	cfgPath, err := config.Path(h.Getenv, h.Home)
	if err != nil {
		return err
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	if cfg, err = config.ApplyEnv(cfg, h.Getenv); err != nil {
		return err
	}
	cfgDir := filepath.Dir(cfgPath)
	r, err := config.Resolve(cfg, config.Flags{RW: opts.RW, Profiles: opts.Profiles},
		config.ProfileDir{Dir: filepath.Join(cfgDir, "profiles")})
	if err != nil {
		return err
	}

	// シンボリックリンクで広すぎるフォルダや別の場所を指させないよう、実体のパスで計画する
	work, err := filepath.EvalSymlinks(h.WorkDir)
	if err != nil {
		return err
	}
	home, err := filepath.EvalSymlinks(h.Home)
	if err != nil {
		return err
	}
	stateDir := DataDir(h.Getenv, home)
	// 設定・データの置き場所と重なるフォルダは見せない（実体のパスで比べる）
	var protected []string
	for _, d := range []string{cfgDir, stateDir} {
		real, err := realPath(d)
		if err != nil {
			return err
		}
		protected = append(protected, real)
	}
	git, err := gitEntry(work)
	if err != nil {
		return err
	}
	out, outGit, err := outDir(opts.Out, work)
	if err != nil {
		return err
	}
	spec, err := sandbox.Plan(sandbox.Input{WorkDir: work, Home: home, RW: r.WorkdirRW, StateDir: stateDir, Protected: protected, Git: git,
		OutDir: out, OutGit: outGit})
	if err != nil {
		if hint := outHint(err); hint != "" {
			return fmt.Errorf("%w\n%s", err, hint)
		}
		if errors.Is(err, sandbox.ErrWorkDirHoldsMoatly) {
			return fmt.Errorf("%w\nmoatly keeps its settings and secrets there; run it in a project folder outside them", err)
		}
		if errors.Is(err, sandbox.ErrGitNotPlain) {
			return fmt.Errorf("%w\nwith --rw, moatly mounts .git read-only so the agent cannot change git hooks or settings, "+
				"but a symbolic link (or another special file) could point anywhere; "+
				"run without --rw, or replace .git with the folder or file it points to, or use a copy of the folder", err)
		}
		if errors.Is(err, sandbox.ErrWorkDirTooBroad) {
			return fmt.Errorf("%w\nmoatly shows the current folder to the agent; run it in a project folder instead", err)
		}
		return err
	}

	name := opts.Agent
	if name == "" {
		name = r.Agent
	}
	def, err := LoadAgent(filepath.Join(cfgDir, "agents"), name)
	if err != nil {
		return err
	}

	found, err := h.Find(runtimeName(r.Runtime))
	if err != nil {
		return err
	}
	eng := h.Engine(found)
	if _, err := eng.Output("version", "--format", "{{.Server.Version}}"); err != nil {
		return fmt.Errorf("cannot connect to %s: %w\nnext: %s", found.Name, err, StartHint(found.Name))
	}
	llmTLS, err := LLMTLSFor(r.LLM)
	if err != nil {
		return err
	}
	relay, err := RelayFor(r.LLM, llmTLS, found.Runtime.HostName(), h.IsOllama)
	if err != nil {
		return err
	}
	if relay.InsecureSkipVerify {
		fmt.Fprintln(h.Stderr, "moatly: "+InsecureWarning(r.LLM.URL))
	}
	// 外の MCP は、エージェントから前の中継の名前で届く（トークンは後ろの中継だけが持つ）
	mcps := make([]MCPRelay, len(r.MCP))
	agentMCP := make([]agent.MCP, len(r.MCP))
	mcpNames := make([]string, len(r.MCP))
	for i, m := range r.MCP {
		mcps[i] = MCPRelayFor(m, found.Runtime.HostName())
		agentMCP[i] = agent.MCP{Name: m.Name, URI: mcps[i].URI()}
		mcpNames[i] = MCPContainer(mcps[i].Hash())
	}
	// OpenTelemetry の送り先（設定ファイルの otel:）も、エージェントから前の中継の名前で届く（認証は後ろの中継だけが持つ）
	var otel *OTelRelay
	otelHash := ""
	if r.OTel != nil {
		o := OTelRelayFor(*r.OTel, found.Runtime.HostName())
		otel, otelHash = &o, o.Hash()
	}
	launch, err := def.Build(agent.LLM{Mode: relay.Mode, BaseURL: agent.RelayURL, Model: r.LLM.Model, Context: r.LLM.Context, MCP: agentMCP})
	if err != nil {
		return err
	}

	// プロファイルの state（ツールが書く場所）は、書いたプロファイルを有効にしたときだけマウントする。
	// エージェントの設定・state とぶつかれば、イメージを作る前に止める
	stateMounts, err := ProfileStateMounts(spec.SessionDir, r.State, launch, name)
	if err != nil {
		return err
	}

	// ローカルの rootless の Podman か（エージェントの keep-id と、後ろの中継のネットワークを決める）
	rootless := localRootless(found, eng)
	e := Ensurer{RT: found.Runtime, Eng: eng, Cmd: found.Name, Defs: h.Defs, Stderr: h.Stderr, Alive: leaseAlive(stateDir), Store: StoreID(stateDir)}
	// 内側のネットワークと proxy は、宛先の組み合わせごとに分ける（ほかの起動の宛先が混ざらない）
	set := SetHashOTel(r.Egress, relay.Hash(), otelHash, mcpHashes(mcps)...)
	internalNet := InternalNetwork(set)
	spec.Networks = []string{internalNet}
	hashes := map[string]string{}
	for _, img := range []struct{ tag, dir string }{{ProxyImage, "proxy"}, {RelayImage, "llm"}, {AgentImage, "agent"}} {
		if hashes[img.dir], err = e.Image(img.tag, img.dir); err != nil {
			return err
		}
	}
	layers, err := ProfileLayersFor(r)
	if err != nil {
		return err
	}
	agentImage, err := e.ProfileImage(layers, hashes["agent"])
	if err != nil {
		return err
	}
	keyMount, err := llmKey(stateDir)
	if err != nil {
		return err
	}
	// 後ろの中継だけが受け取るもの: API キーのフォルダと、llm.ca_file の CA のフォルダ（エージェントには渡さない）
	backMounts := []sandbox.Mount{keyMount}
	if llmTLS.CA != nil {
		caMount, err := llmCA(stateDir, llmTLS)
		if err != nil {
			return err
		}
		backMounts = append(backMounts, caMount)
	}
	mcpServices := make([]mcpService, len(mcps))
	for i, m := range mcps {
		tokenMount, err := mcpToken(stateDir, m)
		if err != nil {
			return err
		}
		mcpServices[i] = mcpService{relay: m, token: tokenMount}
	}
	var otelSvc *otelService
	if otel != nil {
		authMount, err := otelAuth(stateDir)
		if err != nil {
			return err
		}
		otelSvc = &otelService{relay: *otel, auth: authMount}
	}
	// サインイン済みの MCP は、中継が読む前に、期限の半分を過ぎたアクセストークンを更新しておく
	renewer := newMCPRenewer(h.HTTP, stateDir, mcps, h.Stderr)
	renewer.renew(context.Background(), h.now())

	// ネットワーク・proxy・llm を作る・消すのは、ロックの中で順番に行う。
	// リースは、エージェントが動き出す前から終わるまで、この組み合わせをほかの moatly の片付けから守る
	unlock, err := LockState(stateDir)
	if err != nil {
		return err
	}
	lease, err := TakeLease(stateDir, set)
	if err != nil {
		unlock()
		return err
	}
	defer lease.Release()
	// kill -9 などで moatly が消え、エージェントだけが残っていれば、作る前に止めて片付ける（自分の組み合わせはリースで守られる）
	if _, derr := e.Down(set, LiveLeases(stateDir), false); derr != nil {
		warnCleanup(h.Stderr, derr)
	}
	err = e.prepareSet(set, r, relay, hashes, backMounts, rootless, mcpServices, otelSvc)
	if err == nil && isProfileImage(agentImage) {
		// イメージを最後に使った日（片付けの判断に使う）。書けなくても起動は止めない
		_ = RecordImageUse(stateDir, agentImage, h.now())
	}
	unlock()
	if err != nil {
		return err
	}

	mounts, err := PrepareSession(spec.SessionDir, launch)
	if err != nil {
		return err
	}
	spec.Mounts = append(spec.Mounts, mounts...)
	spec.Mounts = append(spec.Mounts, stateMounts...)
	// エージェントは、MCP と OpenTelemetry の前の中継には、プロキシを通さずに直接つなぐ
	direct := slices.Clone(mcpNames)
	if otel != nil {
		direct = append(direct, OTelContainer(otelHash))
	}
	agentEnv := AgentEnv(launch, direct...)
	if otel != nil {
		// moatly の値を、定義の env より優先する（送り先を中継の外に向けさせない）
		for k, v := range otel.AgentEnv() {
			agentEnv[k] = v
		}
	}
	args, err := found.Runtime.RunArgs(runtime.RunRequest{
		Spec:    spec,
		Name:    agentPrefix + randomID(),
		Image:   agentImage,
		User:    AgentUser,
		KeepID:  rootless,
		Command: command(opts, launch),
		Env:     agentEnv,
		TTY:     h.TTY,
		// moatly が消えても動き続けるコンテナ（置き去り）を、リースで見分けるため
		Labels: map[string]string{LeaseLabel: lease.Name(), StoreLabel: e.Store},
	})
	if err != nil {
		return err
	}
	// エージェントが動いているあいだも、期限の半分で更新する
	stopRenew := renewer.watch(h.RenewEvery, h.now)
	code, err := h.Exec(found.Path, args)
	stopRenew()
	lease.Release()
	e.cleanUp(stateDir, set, h.now(), h.Stderr)
	if err != nil {
		return err
	}
	if code != 0 {
		return ExitError{Code: code}
	}
	return nil
}

// cleanUp は、エージェントが終わったあと、ほかに使う人のいない自分の組み合わせの proxy・ネットワーク
// （と、使われていない中継・egress）を消し、溜まったイメージを片付ける（PruneImages）。
// 失敗しても警告を 1 行出すだけ（残りは moatly down で消せる）。
func (e Ensurer) cleanUp(stateDir, set string, now time.Time, stderr io.Writer) {
	unlock, err := LockState(stateDir)
	if err == nil {
		// 使われていないかは、ロックの中で確かめ直す
		_, err = e.Down(set, LiveLeases(stateDir), false)
		err = errors.Join(err, e.PruneImages(stateDir, now))
		unlock()
	}
	if err != nil {
		warnCleanup(stderr, err)
	}
}

// warnCleanup は、片付けの失敗を警告の 1 行で書く（終了コードは変えない。残りは moatly down で消せる）。
func warnCleanup(stderr io.Writer, err error) {
	fmt.Fprintf(stderr, "warning: could not clean up (run `moatly down` later): %s\n", strings.ReplaceAll(err.Error(), "\n", "; "))
}

// prepareSet は、組み合わせ set の内側のネットワークと proxy と、上流ごとの中継を用意し、
// 前の中継をそのネットワークに別名 moatly-llm でつなぐ。
//
// 中継は前と後ろの 2 つのコンテナで、同じイメージ（LLM_ROLE で役割を選ぶ）を上流ごとの名前付きボリュームの unix ソケットでつなぐ。
//   - 後ろ（moatly-llmup-<hash>）: 宛先・model・キー（と llm.ca_file の CA）を持ち、ソケットだけで待ち受ける。LLM に届くネットワークで動く（relayBackRequest）
//   - 前（moatly-llm-<hash>）: 内側のネットワークで :11434 を受け、ソケットへ流すだけ。キー・宛先・外への経路を持たない
func (e Ensurer) prepareSet(set string, r config.Resolved, relay Relay, hashes map[string]string, backMounts []sandbox.Mount, rootless bool, mcps []mcpService, otel *otelService) error {
	internalNet := InternalNetwork(set)
	relayName := RelayContainer(relay.Hash())
	subnet, err := e.Networks(internalNet)
	if err != nil {
		return err
	}
	proxy := runtime.ServiceRequest{
		Name: ProxyContainer(set), Image: ProxyImage,
		Networks: []string{NetworkEgress, internalNet},
		// エージェントの中の設定（HTTP_PROXY）を変えないよう、自分の内側のネットワークの上でだけ moatly-proxy と名乗る
		Aliases: map[string]string{internalNet: ProxyName},
		// moatly down の表示だけに使う（判断には使わない）
		Labels: map[string]string{ProfilesLabel: strings.Join(r.Profiles, ","), EgressLabel: strings.Join(r.Egress, ",")},
		Env:    map[string]string{"ALLOW_SUBNET": subnet, "MOATLY_EGRESS": strings.Join(r.Egress, " ")},
	}
	if _, err := e.Service(proxy, hashes["proxy"]); err != nil {
		return err
	}
	back := relayBackRequest(relay, rootless)
	back.Mounts = backMounts
	// キーはフォルダごとマウントするので、置き直しても（rename）作り直さずに新しいキーが見える（中継は要求のたびに読む）
	if _, err := e.Service(back, hashes["llm"]); err != nil {
		return err
	}
	// エージェントからは、どの中継も別名 moatly-llm で届く（1 つの内側のネットワークにつながる中継は 1 つ）
	if err := e.front(relayName, RelayName, RelaySocketVolume(relay.Hash()), internalNet, hashes["llm"]); err != nil {
		return err
	}
	// 外の MCP は URL ごとに、同じ形の前と後ろの中継を用意する（後ろの中継がトークンを付ける）
	for _, m := range mcps {
		back := mcpBackRequest(m.relay, rootless)
		back.Mounts = []sandbox.Mount{m.token}
		if _, err := e.Service(back, hashes["llm"]); err != nil {
			return err
		}
		name := MCPContainer(m.relay.Hash())
		// エージェントからは、前の中継の名前（goose の設定の URI に書く）で届く
		if err := e.front(name, name, MCPSocketVolume(m.relay.Hash()), internalNet, hashes["llm"]); err != nil {
			return err
		}
	}
	// OpenTelemetry の送り先も、同じ形の前と後ろの中継を用意する（後ろの中継が設定のヘッダーと認証を付ける）
	if otel != nil {
		back := backRequest(OTelBackContainer(otel.relay.Hash()), OTelSocketVolume(otel.relay.Hash()), otel.relay.Env(), otel.relay.HostAccess, rootless)
		back.Mounts = []sandbox.Mount{otel.auth}
		if _, err := e.Service(back, hashes["llm"]); err != nil {
			return err
		}
		name := OTelContainer(otel.relay.Hash())
		if err := e.front(name, name, OTelSocketVolume(otel.relay.Hash()), internalNet, hashes["llm"]); err != nil {
			return err
		}
	}
	return nil
}

// front は、前の中継 name（ソケットのボリューム volume へ流すだけ）を用意し、内側のネットワーク internalNet に別名 alias でつなぐ。
// 外への経路を持たないよう、内側のネットワークだけにつなぐ（ほかの組み合わせのものは connect でつなぐ）。
func (e Ensurer) front(name, alias, volume, internalNet, imageHash string) error {
	front := runtime.ServiceRequest{
		Name: name, Image: RelayImage,
		Networks: []string{internalNet},
		Aliases:  map[string]string{internalNet: alias},
		Env:      map[string]string{"LLM_ROLE": "front"},
		Volumes:  []runtime.Volume{{Name: volume, Target: relaySocketDir}},
	}
	// 作り直す前に、今つながっている内側のネットワークを覚えておく（作り直したらそこにつなぎ直す）
	before, _ := e.ContainerNetworks(name) // 無ければ空
	// 前の中継は、最初に作った組み合わせの内側のネットワークにつながる。ほかの組み合わせで起動したときに作り直さないよう、
	// ハッシュはネットワークを決まった名前に置き換えて作る
	hashFront := front
	hashFront.Networks = []string{frontHashNetwork}
	hashFront.Aliases = map[string]string{frontHashNetwork: alias}
	recreated, err := e.service(front, hashFront, imageHash)
	if err != nil {
		return err
	}
	want := []string{internalNet}
	if recreated {
		// 中継は上流ごとなので、前につながっていたのは同じ中継を使う組み合わせのネットワークだけ
		for _, n := range before {
			if isInternal(n) {
				want = append(want, n)
			}
		}
	}
	return e.Connect(name, alias, want...)
}

// runtimeName は、設定の runtime を Finder に渡す名前に直す（auto は空＝探す）。
func runtimeName(s string) string {
	if s == "auto" {
		return ""
	}
	return s
}

// realPath は、p をシンボリックリンクを解いた実体のパスにする。まだ無い部分は、あるところまでを解いてそのまま足す。
func realPath(p string) (string, error) {
	p = filepath.Clean(p)
	real, err := filepath.EvalSymlinks(p)
	if err == nil {
		return real, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	parent := filepath.Dir(p)
	if parent == p {
		return p, nil
	}
	real, err = realPath(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(real, filepath.Base(p)), nil
}

// DataDir は moatly の置き場所（会話の履歴・秘密）。XDG_DATA_HOME が絶対パスならその下。
func DataDir(getenv func(string) string, home string) string {
	if base := getenv("XDG_DATA_HOME"); filepath.IsAbs(base) {
		return filepath.Join(base, "moatly")
	}
	return filepath.Join(home, ".local", "share", "moatly")
}

func randomID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b) // crypto/rand.Read は失敗しない
	return hex.EncodeToString(b)
}

// command は、コンテナの中で実行する命令。
func command(opts Options, l agent.Launch) []string {
	if opts.Shell {
		if opts.HasCommand {
			return []string{"bash", "-c", opts.ShellCommand}
		}
		return []string{"bash"}
	}
	return append(append([]string{}, l.Command...), opts.AgentArgs...)
}

// StartHint は、ランタイムにつながらないときに次にやること。
func StartHint(name string) string {
	if name == "docker" {
		return "start Docker (Docker Desktop, or `sudo systemctl start docker` on Linux)"
	}
	return "start Podman: `podman machine start` (on Linux: `systemctl --user start podman.socket`)"
}

// KeyPath は、API キーのファイルの場所（dataDir は DataDir）。LLM のキーだけを入れるフォルダ llm/ の中に置く。
func KeyPath(dataDir string) string {
	return filepath.Join(dataDir, "llm", "key")
}

// KeyDirTarget は、後ろの中継のコンテナの中で、API キーのフォルダ（KeyPath のフォルダ）をマウントする場所。
// キーは KeyDirTarget/key（containers/llm/main.go の KeyFile。要求のたびに読む）。
// ファイルでなくフォルダをマウントするので、キーを置き直しても（rename）、中継を作り直さずに新しいキーが見える
const KeyDirTarget = "/run/secrets/llm"

// llmKey は、API キーのフォルダ（stateDir/llm。無ければ 0700 で作る）を後ろの中継にマウントする指定を返す。キーがまだ無くてもマウントする（あとで moatly login llm で置いたキーが見える）。
// フォルダがシンボリックリンクなら止める（リンクの先をマウントしない）。キーの権限が広すぎれば止める。
func llmKey(stateDir string) (sandbox.Mount, error) {
	p := KeyPath(stateDir)
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return sandbox.Mount{}, err
	}
	if di, err := os.Lstat(dir); err != nil || !di.IsDir() {
		return sandbox.Mount{}, fmt.Errorf("API key folder %s must be a folder, not a symbolic link (remove it, then run moatly login llm)", dir)
	}
	mount := sandbox.Mount{Source: dir, Target: KeyDirTarget, ReadOnly: true}
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return mount, nil
	}
	if err != nil {
		return sandbox.Mount{}, err
	}
	if !fi.Mode().IsRegular() {
		return sandbox.Mount{}, fmt.Errorf("API key %s must be a regular file (not a link or folder)", p)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return sandbox.Mount{}, fmt.Errorf("API key %s can be read by other users\nnext: chmod 600 %s", p, p)
	}
	return mount, nil
}

// reservedAgentNames は、moatly のサブコマンドと同じなのでエージェントの名前に使えない名前。
var reservedAgentNames = []string{"doctor", "down", "login", "logout", "config", "mcp"}

// LoadAgent は名前でエージェントの定義を読む。サブコマンドと同じ名前は拒む（moatly doctor などはサブコマンドが先に取るため）。
func LoadAgent(userDir, name string) (agent.Definition, error) {
	if slices.Contains(reservedAgentNames, name) {
		return agent.Definition{}, fmt.Errorf("agent name %q is a reserved name (moatly %s is a command); rename the agent definition", name, name)
	}
	return agent.Load(userDir, name)
}

// localRootless は、このマシンの rootless の Podman か（podman info の Rootless と ServiceIsRemote で見る）。
// rootless では、エージェントの uid がホストの別の uid（subuid）になり、マウントしたフォルダに書けないので、
// ホストの利用者をエージェントの uid に対応させる（keep-id）。Mac の Podman machine（リモート）と Docker は今のまま。
func localRootless(found runtime.Found, eng Engine) bool {
	if found.Name != "podman" {
		return false
	}
	out, err := eng.Output("info", "--format", "{{.Host.Security.Rootless}} {{.Host.ServiceIsRemote}}")
	return err == nil && strings.TrimSpace(out) == "true false"
}

// relayBackRequest は、後ろの中継の要求。Mac と Linux で違うのは、どのネットワークで動くか（ここ 1 か所）だけ。
//   - このマシンの LLM で、ローカルの rootless の Podman: そのコンテナだけの pasta（HostLoopback）。
//     ブリッジ（moatly-egress）は利用者ごとの rootless-netns を通り、ホストの 127.0.0.1 で待ち受ける LLM に届かないため
//   - それ以外（Mac の Podman machine・Docker・外の LLM）: moatly-egress。Mac ではこれでホストの LLM に届く
func relayBackRequest(relay Relay, rootless bool) runtime.ServiceRequest {
	return backRequest(RelayBackContainer(relay.Hash()), RelaySocketVolume(relay.Hash()), withEnv(relay.Env(), "LLM_ROLE", "back"), relay.HostAccess, rootless)
}

// backRequest は、後ろの中継（LLM・外の MCP）の要求。name のコンテナが、ソケットのボリューム volume を書き込み可でマウントし、
// env を受け取る。ネットワークは relayBackRequest の説明のとおり。
func backRequest(name, volume string, env map[string]string, hostAccess, rootless bool) runtime.ServiceRequest {
	req := runtime.ServiceRequest{
		Name: name, Image: RelayImage,
		Networks:   []string{NetworkEgress},
		Env:        env,
		HostAccess: hostAccess,
		Volumes:    []runtime.Volume{{Name: volume, Target: relaySocketDir, Writable: true}},
	}
	if hostAccess && rootless {
		req.Networks, req.HostLoopback = nil, true
	}
	return req
}

// frontHashNetwork は、前の中継のハッシュを作るときに、つなぐネットワークの代わりに置く名前（このネットワークは作らない）。
const frontHashNetwork = "moatly-relay-front"

// relaySocketDir は、前と後ろの中継をつなぐソケットのボリュームをマウントする場所（containers/llm の SocketFile のフォルダ）。
const relaySocketDir = "/run/moatly-llm"

// withEnv は、env に k=v を足した新しい map を返す。
func withEnv(env map[string]string, k, v string) map[string]string {
	out := map[string]string{k: v}
	for ek, ev := range env {
		out[ek] = ev
	}
	return out
}

// gitEntry は、作業フォルダの直下の .git が何かを調べる（シンボリックリンクはたどらない）。
func gitEntry(work string) (sandbox.GitEntry, error) {
	fi, err := os.Lstat(filepath.Join(work, ".git"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return sandbox.GitNone, nil
	case err != nil:
		return sandbox.GitNone, err
	case fi.IsDir():
		return sandbox.GitDir, nil
	case fi.Mode().IsRegular():
		return sandbox.GitFile, nil
	case fi.Mode()&fs.ModeSymlink != 0:
		return sandbox.GitSymlink, nil
	default:
		return sandbox.GitOther, nil
	}
}

// outDir は、--out のフォルダを実体の絶対パスにし、直下の .git が何かを調べる。空なら何もしない。
// 相対パスは作業フォルダ（moatly を実行したフォルダ）から解決する。
// 無いフォルダは作らない: 打ち間違えたときに、思わぬ場所にフォルダができないようにする。
func outDir(out, work string) (string, sandbox.GitEntry, error) {
	if out == "" {
		return "", sandbox.GitNone, nil
	}
	if !filepath.IsAbs(out) {
		out = filepath.Join(work, out)
	}
	real, err := filepath.EvalSymlinks(out)
	if errors.Is(err, fs.ErrNotExist) {
		return "", sandbox.GitNone, fmt.Errorf("--out folder %s does not exist; create it first (mkdir -p %s)", out, out)
	}
	if err != nil {
		return "", sandbox.GitNone, err
	}
	fi, err := os.Stat(real)
	if err != nil {
		return "", sandbox.GitNone, err
	}
	if !fi.IsDir() {
		return "", sandbox.GitNone, fmt.Errorf("--out %s is not a folder", out)
	}
	git, err := gitEntry(real)
	if err != nil {
		return "", sandbox.GitNone, err
	}
	return real, git, nil
}

// outHint は、--out のフォルダが使えないときの直し方を返す（--out のエラーでなければ空）。
func outHint(err error) string {
	switch {
	case errors.Is(err, sandbox.ErrOutDirOverlapsWork):
		return "the agent could write to the current folder through it; use a folder outside the current folder for --out"
	case errors.Is(err, sandbox.ErrOutDirHoldsMoatly):
		return "moatly keeps its settings and secrets there; use another --out folder outside them"
	case errors.Is(err, sandbox.ErrOutDirTooBroad):
		return "the agent would see and write everything in it; use a folder just for the results, such as ~/cases/<case>-notes"
	case errors.Is(err, sandbox.ErrOutGitNotPlain):
		return "moatly mounts .git read-only in the --out folder so the agent cannot change git hooks or settings, " +
			"but a symbolic link (or another special file) could point anywhere; use another --out folder"
	}
	return ""
}
