package launch

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
)

// Item は、moatly down が消した・残したもの 1 つ。
type Item struct {
	Kind string // container | network | volume
	Name string
	Note string // 表示に添える説明（proxy のプロファイルの名前など）
}

// Report は、moatly down の結果。
type Report struct {
	Removed []Item
	Kept    []Item
	DryRun  bool
	Images  bool // --images（イメージも消した）
}

// inventoryFormat は、コンテナのラベルのプロファイルの名前と、つながっているネットワークと、使うイメージの ID を読む書式。
const inventoryFormat = `{{index .Config.Labels "` + ProfilesLabel + `"}}|` + containerNetworksFormat + `|{{.Image}}` +
	`|{{index .Config.Labels "` + LeaseLabel + `"}}|{{index .Config.Labels "` + StoreLabel + `"}}`

// box は、moatly が作ったコンテナ 1 つ。
type box struct {
	name     string
	profiles string
	networks []string
	image    string // 使うイメージの ID（長い形。Docker は sha256: が付く）
	lease    string // エージェントを起動した moatly のリースの名前（無ければ空）
	store    string // エージェントを起動した moatly の置き場所の識別（無ければ空）
}

// inventory は、moatly が作ったコンテナとネットワーク。
type inventory struct {
	agents   []box
	proxies  []box
	relays   []box    // 前の中継（LLM の moatly-llm-<hash>・前の版の moatly-llm、外の MCP と OpenTelemetry の moatly-svc-<hash>。v0.4.0 以前の名前も）
	backs    []box    // 後ろの中継（moatly-llmup-<hash>・moatly-svcup-<hash>。v0.4.0 以前の名前も）
	volumes  []string // 前と後ろの中継をつなぐソケットのボリューム（moatly-llmsock-<hash>・moatly-svcsock-<hash>。v0.4.0 以前の名前も）
	networks []string // moatly-internal-*・moatly-egress
}

func (e Ensurer) inventory() (inventory, error) {
	var inv inventory
	out, err := e.Eng.Output("ps", "-a", "--format", "{{.Names}}")
	if err != nil {
		return inv, err
	}
	for _, name := range strings.Fields(out) {
		if !strings.HasPrefix(name, agentPrefix) && !isProxy(name) && !isRelay(name) && !isBack(name) {
			continue
		}
		info, err := e.Eng.Output("container", "inspect", "--format", inventoryFormat, name)
		if err != nil {
			continue // 調べるあいだに消えた
		}
		profiles, rest, _ := strings.Cut(strings.TrimSpace(info), "|")
		nets, rest, _ := strings.Cut(rest, "|")
		image, rest, _ := strings.Cut(rest, "|")
		lease, store, _ := strings.Cut(rest, "|")
		b := box{name: name, profiles: profiles, networks: strings.Fields(nets), image: strings.TrimSpace(image),
			lease: strings.TrimSpace(lease), store: strings.TrimSpace(store)}
		switch {
		case strings.HasPrefix(name, agentPrefix):
			inv.agents = append(inv.agents, b)
		case isRelay(name):
			inv.relays = append(inv.relays, b)
		case isBack(name):
			inv.backs = append(inv.backs, b)
		default:
			inv.proxies = append(inv.proxies, b)
		}
	}
	out, err = e.Eng.Output("network", "ls", "--format", "{{.Name}}")
	if err != nil {
		return inv, err
	}
	for _, n := range strings.Fields(out) {
		if isInternal(n) || n == NetworkEgress {
			inv.networks = append(inv.networks, n)
		}
	}
	sort.Strings(inv.networks)
	out, err = e.Eng.Output("volume", "ls", "--format", "{{.Name}}")
	if err != nil {
		return inv, err
	}
	for _, v := range strings.Fields(out) {
		if isSocket(v) {
			inv.volumes = append(inv.volumes, v)
		}
	}
	sort.Strings(inv.volumes)
	sort.Slice(inv.backs, func(i, j int) bool { return inv.backs[i].name < inv.backs[j].name })
	sort.Slice(inv.proxies, func(i, j int) bool { return inv.proxies[i].name < inv.proxies[j].name })
	sort.Slice(inv.relays, func(i, j int) bool { return inv.relays[i].name < inv.relays[j].name })
	return inv, nil
}

// inUse は、エージェントがつながっている内側のネットワークの集まり。
func (inv inventory) inUse() map[string]bool {
	used := map[string]bool{}
	for _, a := range inv.agents {
		for _, n := range a.networks {
			used[n] = true
		}
	}
	return used
}

// proxyNetwork は、proxy の組み合わせの内側のネットワーク。
func proxyNetwork(proxy string) string {
	if proxy == ProxyName {
		return legacyInternal
	}
	return InternalNetwork(strings.TrimPrefix(proxy, proxyPrefix))
}

// step は、消す・残すものの 1 つ。表示の順に並べる。
type step struct {
	item   Item
	remove bool
	args   []string // 消す命令
	done   bool
}

// Down は、使われていない proxy・内側のネットワーク・llm・egress を消す。
// 動いているエージェントがつながっている内側のネットワークと、その proxy、llm は残す。
func (e Ensurer) Down(only string, leased []string, dryRun bool) (Report, error) {
	inv, err := e.inventory()
	if err != nil {
		return Report{}, err
	}
	orphans := e.orphans(&inv)
	used := inv.inUse()
	// 起動の途中や動いている moatly（リース）の組み合わせも、使われているとみなす
	for _, h := range leased {
		used[InternalNetwork(h)] = true
	}

	// 組み合わせごとに、proxy とネットワークを並べる（proxy の無いネットワークも拾う）
	var sets []*step
	var networks []*step
	seen := map[string]bool{}
	addNetwork := func(net string) {
		if seen[net] {
			return
		}
		seen[net] = true
		s := &step{item: Item{Kind: "network", Name: net}, remove: !used[net], args: []string{"network", "rm", net}}
		sets = append(sets, s)
		networks = append(networks, s)
	}
	var containers []*step
	for _, o := range orphans {
		s := &step{item: Item{Kind: "container", Name: o.name, Note: "(orphaned: its moatly is gone)"}, remove: true, args: []string{"rm", "-f", o.name}}
		sets = append(sets, s)
		containers = append(containers, s)
	}
	// 置き去りのエージェントの組み合わせは、1 つに絞っていても見る（止めたあとに片付けるため）
	orphanNets := map[string]bool{}
	for _, o := range orphans {
		for _, n := range o.networks {
			orphanNets[n] = true
		}
	}
	inScope := func(net string) bool { return only == "" || net == InternalNetwork(only) || orphanNets[net] }
	otherProxies := false // 見ない組み合わせの proxy（egress につながったまま残る）
	for _, p := range inv.proxies {
		net := proxyNetwork(p.name)
		if !inScope(net) {
			otherProxies = true
			continue
		}
		s := &step{item: Item{Kind: "container", Name: p.name, Note: profilesNote(p.profiles)}, remove: !used[net], args: []string{"rm", "-f", p.name}}
		sets = append(sets, s)
		containers = append(containers, s)
		addNetwork(net)
	}
	for _, n := range inv.networks {
		if isInternal(n) && inScope(n) {
			addNetwork(n)
		}
	}

	anyUsed := false
	for n := range used {
		anyUsed = anyUsed || isInternal(n)
	}
	// 中継は上流ごと。つながる内側のネットワークが 1 つでも使われていれば残す
	var tail []*step
	var relays []*step
	for _, rb := range inv.relays {
		keep := false
		for _, n := range rb.networks {
			keep = keep || (isInternal(n) && used[n])
		}
		s := &step{item: Item{Kind: "container", Name: rb.name}, remove: !keep, args: []string{"rm", "-f", rb.name}}
		relays = append(relays, s)
		tail = append(tail, s)
	}
	// 後ろの中継とソケットのボリュームは、同じハッシュの前の中継に従う（前の中継が無ければ消す）
	keptRelay := map[string]bool{}
	for _, rs := range relays {
		if !rs.remove {
			keptRelay[pairKey(rs.item.Name)] = true
		}
	}
	var backs []*step
	for _, b := range inv.backs {
		s := &step{item: Item{Kind: "container", Name: b.name}, remove: !keptRelay[pairKey(b.name)], args: []string{"rm", "-f", b.name}}
		backs = append(backs, s)
		tail = append(tail, s)
	}
	var volumes []*step
	for _, v := range inv.volumes {
		s := &step{item: Item{Kind: "volume", Name: v}, remove: !keptRelay[pairKey(v)], args: []string{"volume", "rm", v}}
		volumes = append(volumes, s)
		tail = append(tail, s)
	}
	var egress *step
	if slices.Contains(inv.networks, NetworkEgress) {
		egress = &step{item: Item{Kind: "network", Name: NetworkEgress}, remove: !anyUsed && !otherProxies, args: []string{"network", "rm", NetworkEgress}}
		tail = append(tail, egress)
	}

	var errs []error
	run := func(s *step) {
		if s != nil && s.remove && dryRun {
			s.done = true
			return
		}
		if s != nil && s.remove {
			_, err := e.Eng.Output(s.args...)
			s.done = err == nil
			if err != nil {
				errs = append(errs, fmt.Errorf("remove %s %s: %w", s.item.Kind, s.item.Name, err))
			}
		}
	}
	// コンテナを先に消し、llm は消すネットワークから外してから、ネットワークを消す
	for _, s := range containers {
		run(s)
	}
	for i, rs := range relays {
		run(rs)
		if rs.remove || dryRun {
			continue
		}
		for _, s := range networks {
			if s.remove && slices.Contains(inv.relays[i].networks, s.item.Name) {
				_, _ = e.Eng.Output("network", "disconnect", s.item.Name, rs.item.Name)
			}
		}
	}
	// 後ろの中継を消してから、ソケットのボリュームと egress を消す
	for _, s := range append(backs, volumes...) {
		run(s)
	}
	for _, s := range networks {
		run(s)
	}
	run(egress)

	r := Report{DryRun: dryRun}
	for _, s := range append(sets, tail...) {
		switch {
		case !s.remove:
			r.Kept = append(r.Kept, s.item)
		case s.done:
			r.Removed = append(r.Removed, s.item)
		}
	}
	return r, errors.Join(errs...)
}

// isProxy は、moatly の proxy のコンテナの名前か（前の版の moatly-proxy も含む）。
func isProxy(name string) bool { return strings.HasPrefix(name, proxyPrefix) || name == ProxyName }

// relayNames は、中継の組（前・後ろ・ソケットのボリューム）の名前の頭と、組を表す鍵の頭。
// v0.4.0 以前の外の MCP・OpenTelemetry の名前も、片付けのために見る。
var relayNames = []struct{ front, back, socket, key string }{
	{relayPrefix, relayBackPrefix, relaySocketPrefix, "llm:"},
	{svcPrefix, svcBackPrefix, svcSocketPrefix, "svc:"},
	{legacyMCPPrefix, legacyMCPBackPrefix, legacyMCPSocketPrefix, "mcp:"},
	{legacyOTelPrefix, legacyOTelBackPrefix, legacyOTelSocketPrefix, "otel:"},
}

// isRelay は、moatly の前の中継（LLM・外の MCP・OpenTelemetry）のコンテナの名前か（前の版の moatly-llm も含む）。
func isRelay(name string) bool {
	if name == RelayName {
		return true
	}
	for _, n := range relayNames {
		if strings.HasPrefix(name, n.front) {
			return true
		}
	}
	return false
}

// isBack は、moatly の後ろの中継（LLM・外の MCP・OpenTelemetry）のコンテナの名前か。
func isBack(name string) bool {
	for _, n := range relayNames {
		if strings.HasPrefix(name, n.back) {
			return true
		}
	}
	return false
}

// isSocket は、前と後ろの中継をつなぐソケットのボリュームの名前か。
func isSocket(name string) bool {
	for _, n := range relayNames {
		if strings.HasPrefix(name, n.socket) {
			return true
		}
	}
	return false
}

// pairKey は、前の中継・後ろの中継・ソケットのボリュームの名前から、組（種類とハッシュ）を表す鍵を作る。
// 後ろの中継とボリュームは、同じ鍵の前の中継に従って残すか消すかを決める。
func pairKey(name string) string {
	for _, n := range relayNames {
		for _, p := range []string{n.front, n.back, n.socket} {
			if h, ok := strings.CutPrefix(name, p); ok {
				return n.key + h
			}
		}
	}
	return name
}

// isInternal は、エージェントをつなぐ内側のネットワークの名前か（前の版の moatly-internal も含む）。
func isInternal(name string) bool {
	return strings.HasPrefix(name, internalPrefix) || name == legacyInternal
}

// profilesNote は、proxy の行に添えるプロファイルの名前（ラベルから。表示だけに使う）。
func profilesNote(profiles string) string {
	if profiles == "" {
		return "(no profile)"
	}
	return "(profiles: " + strings.ReplaceAll(profiles, ",", ", ") + ")"
}

// Write は、moatly down の結果を人が読む形で書く。
func (r Report) Write(w io.Writer) {
	switch {
	case len(r.Removed) > 0 && r.DryRun:
		fmt.Fprintln(w, "Would remove (dry run, nothing is removed):")
	case len(r.Removed) > 0:
		fmt.Fprintln(w, "Removed:")
	default:
		fmt.Fprintln(w, "Nothing to remove.")
	}
	writeItems(w, r.Removed)
	if len(r.Kept) > 0 {
		fmt.Fprintln(w, "Kept (in use by a running agent):")
		writeItems(w, r.Kept)
	}
	if r.Images {
		fmt.Fprintln(w, "Images are rebuilt on the next run (needs the internet).")
		fmt.Fprintln(w, "Conversation history and settings are not touched.")
		return
	}
	fmt.Fprintln(w, "Images, conversation history and settings are not touched.")
}

func writeItems(w io.Writer, items []Item) {
	for _, it := range items {
		line := fmt.Sprintf("  %-9s  %s", it.Kind, it.Name)
		if it.Note != "" {
			line += "   " + it.Note
		}
		fmt.Fprintln(w, line)
	}
}

// boxes は、moatly が作ったコンテナのすべて（エージェント・proxy・前と後ろの中継）。
func (inv inventory) boxes() []box {
	all := append(append([]box{}, inv.agents...), inv.proxies...)
	return append(append(all, inv.relays...), inv.backs...)
}

// orphans は、置き去りのエージェント（自分と同じ置き場所の識別とリースのラベルがあり、その持ち主の moatly が
// もういないもの）を inv.agents から外して返す。リースは置き場所ごとにあるので、ほかの置き場所のエージェントや、
// ラベルの無いエージェント（前の版で起動したもの）は、持ち主を確かめられないため置き去りとみなさない。
func (e Ensurer) orphans(inv *inventory) []box {
	if e.Alive == nil || e.Store == "" {
		return nil
	}
	var live, gone []box
	for _, a := range inv.agents {
		if a.lease != "" && a.store == e.Store && !e.Alive(a.lease) {
			gone = append(gone, a)
		} else {
			live = append(live, a)
		}
	}
	inv.agents = live
	return gone
}
