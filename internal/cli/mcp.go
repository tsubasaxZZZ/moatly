package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/tsubasaxZZZ/moatly/internal/config"
	"github.com/tsubasaxZZZ/moatly/internal/launch"
	"github.com/tsubasaxZZZ/moatly/internal/mcpauth"
)

// MCPAdd は、moatly mcp add <名前> <URL> [-p <プロファイル>]。人が端末で行うことを、その MCP を使う承認とみなす。
// 既定は設定ファイルの mcp:（どの起動でも使う）。profile を付ければ、そのプロファイルの mcp:（-p で有効にしたときに使う）。
func MCPAdd(h SecretHost, name, url, profile string) error {
	if !h.In.IsTerminal() {
		// エージェントやスクリプトが、データの出口を足せないように
		fmt.Fprint(h.Err, "error: moatly mcp add must be run by a person in a terminal\n(adding an MCP server opens a way out for data; a person approves it)\n")
		return ErrReported
	}
	if err := config.ValidateMCPName(name); err != nil {
		return err
	}
	ep, err := config.ParseMCPURL(url)
	if err != nil {
		return err
	}
	if profile != "" {
		if err := config.ValidateProfileName(profile); err != nil {
			return err
		}
	}
	places, err := h.mcpPlaces()
	if err != nil {
		return err
	}
	target := places[0] // 設定ファイル
	if profile != "" {
		target = mcpPlace{profile: profile, path: filepath.Join(filepath.Dir(places[0].path), "profiles", profile+".yaml")}
	}
	// 同じ名前が別の場所にあれば、両方を有効にしたときに起動できなくなるので断る
	entries, err := mcpEntries(places)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.name == name {
			return fmt.Errorf("MCP server %q is already in %s (%s); remove it first: moatly mcp remove %s%s",
				name, e.place.label(), short(h.Home, e.place.path), name, e.place.flag())
		}
	}
	if err := config.AddMCP(target.path, target.kind(), name, url); err != nil {
		return err
	}
	leaves := ""
	if !ep.Local {
		leaves = " What the agent sends to it leaves this machine."
	}
	if profile == "" {
		fmt.Fprintf(h.Out, "Added the MCP server %s (%s) to %s.\n", name, url, short(h.Home, target.path))
		fmt.Fprintf(h.Out, "The agent reaches it through moatly's relay, in every run.%s\n", leaves)
	} else {
		fmt.Fprintf(h.Out, "Added the MCP server %s (%s) to the profile %s (%s).\n", name, url, profile, short(h.Home, target.path))
		fmt.Fprintf(h.Out, "The agent reaches it through moatly's relay, when the profile is enabled (moatly -p %s).%s\n", profile, leaves)
	}
	return h.offerSignIn(name, url)
}

// offerSignIn は、足した MCP がサインインを求めるかを問い合わせ、OAuth（401 と resource_metadata）ならそのままサインインする。
// トークンだけを求めるなら --token を案内する。サインインに失敗しても、足したものは残す。
func (h SecretHost) offerSignIn(name, url string) error {
	tokenHint := fmt.Sprintf("If it needs a token, save it with: moatly mcp login %s --token\n", name)
	if h.MCPAuth == nil {
		fmt.Fprint(h.Out, tokenHint)
		return nil
	}
	ch, err := h.MCPAuth.Probe(url)
	switch {
	case errors.Is(err, mcpauth.ErrNoSignIn):
		fmt.Fprint(h.Out, tokenHint)
		return nil
	case err != nil:
		fmt.Fprintf(h.Out, "Could not reach %s (%s).\nIf it needs a sign-in or a token, run later: moatly mcp login %s (or --token)\n", url, err, name)
		return nil
	case ch.ResourceMetadata == "":
		fmt.Fprintf(h.Out, "The MCP server asks for a token. Save it with: moatly mcp login %s --token\n", name)
		return nil
	}
	fmt.Fprintln(h.Out, "The MCP server asks for a sign-in (OAuth).")
	if err := h.signIn(name, url); err != nil {
		return fmt.Errorf("the MCP server %s was added, but signing in failed: %w\nnext: moatly mcp login %s", name, err, name)
	}
	return nil
}

// signIn は、url にブラウザでサインインし、結果を言う。
func (h SecretHost) signIn(name, url string) error {
	if err := h.MCPAuth.SignIn(url, launch.MCPOAuthStore(launch.DataDir(h.Getenv, h.Home), url)); err != nil {
		return err
	}
	fmt.Fprintf(h.Out, "Signed in to the MCP server %s (%s).\n", name, url)
	fmt.Fprintf(h.Out, "moatly renews the access token while it runs. Only the relay for %s reads the access token; the refresh token stays on this machine, outside every container.\n", name)
	return nil
}

// mcpPlace は、mcp: を書けるファイル 1 つ（設定ファイルか、プロファイル）。
type mcpPlace struct {
	profile string // 空なら設定ファイル
	path    string
}

func (p mcpPlace) kind() config.MCPFile {
	if p.profile == "" {
		return config.SettingsFile
	}
	return config.ProfileFile
}

// label は、エラーと一覧に出す場所の言い方（config.Resolve のエラーと同じ言い方）。
func (p mcpPlace) label() string {
	if p.profile == "" {
		return "the settings file"
	}
	return fmt.Sprintf("profile %q", p.profile)
}

// flag は、その場所を選ぶ moatly mcp の引数（設定ファイルなら空）。
func (p mcpPlace) flag() string {
	if p.profile == "" {
		return ""
	}
	return " -p " + p.profile
}

// mcpPlaces は、mcp: を書ける場所（先頭が設定ファイル、そのあとプロファイルのフォルダの *.yaml を名前の順）。
func (h SecretHost) mcpPlaces() ([]mcpPlace, error) {
	cfgPath, err := config.Path(h.Getenv, h.Home)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(filepath.Dir(cfgPath), "profiles")
	names, err := config.ProfileDir{Dir: dir}.Names()
	if err != nil {
		return nil, err
	}
	places := []mcpPlace{{path: cfgPath}}
	for _, n := range names {
		places = append(places, mcpPlace{profile: n, path: filepath.Join(dir, n+".yaml")})
	}
	return places, nil
}

// mcpEntry は、どこかに書いてある MCP 1 つ。
type mcpEntry struct {
	name, url string
	place     mcpPlace
}

// mcpEntries は、places に書いてある MCP（場所の順、その中は名前の順）。
func mcpEntries(places []mcpPlace) ([]mcpEntry, error) {
	var out []mcpEntry
	for _, p := range places {
		m, err := config.MCPIn(p.path)
		if err != nil {
			return nil, err
		}
		names := make([]string, 0, len(m))
		for n := range m {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			out = append(out, mcpEntry{name: n, url: m[n].URL, place: p})
		}
	}
	return out, nil
}

// MCPList は、moatly mcp list。名前・URL・書いてある場所・認証（トークンの有無。中身は読まない）を出す。
func MCPList(h SecretHost) error {
	places, err := h.mcpPlaces()
	if err != nil {
		return err
	}
	entries, err := mcpEntries(places)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Fprintln(h.Out, "No MCP servers. Add one with: moatly mcp add <name> <url>")
		return nil
	}
	data := launch.DataDir(h.Getenv, h.Home)
	rows := [][]string{{"NAME", "URL", "WHERE", "AUTH"}}
	for _, e := range entries {
		where := "settings (" + short(h.Home, e.place.path) + ")"
		if e.place.profile != "" {
			where = "profile " + e.place.profile + " (moatly -p " + e.place.profile + ")"
		}
		auth, _ := launch.MCPAuthStatus(os.Lstat, data, e.url, e.name, h.now())
		rows = append(rows, []string{e.name, e.url, where, auth})
	}
	writeTable(h.Out, rows)
	return nil
}

// writeTable は、列を揃えて書く（列のあいだは 3 つの空白。最後の列は揃えない）。
func writeTable(w io.Writer, rows [][]string) {
	widths := make([]int, len(rows[0]))
	for _, r := range rows {
		for i, c := range r[:len(r)-1] {
			widths[i] = max(widths[i], len(c))
		}
	}
	for _, r := range rows {
		var b strings.Builder
		for i, c := range r[:len(r)-1] {
			fmt.Fprintf(&b, "%-*s   ", widths[i], c)
		}
		b.WriteString(r[len(r)-1])
		fmt.Fprintln(w, b.String())
	}
}

// MCPLogin は、moatly mcp login <名前> --token [-p <プロファイル>]。固定のトークンを、moatly login llm と同じ打ち込み方で
// <data>/mcp/<URL のハッシュ>/token に保存する。--token の無い login（OAuth のサインイン）はまだ無い。
func MCPLogin(h SecretHost, name string, token bool, profile string) error {
	if !h.In.IsTerminal() {
		// トークンがスクリプトや AI のエージェントを通らないように、人が端末で行うときだけ受け付ける
		fmt.Fprint(h.Err, "error: moatly mcp login must be run by a person in a terminal\n(a token should not pass through scripts or AI agents)\n")
		return ErrReported
	}
	e, err := h.findMCP(name, profile)
	if err != nil {
		return err
	}
	if !token {
		if h.MCPAuth == nil {
			return errors.New("signing in is not available in this build")
		}
		err := h.signIn(name, e.url)
		if errors.Is(err, mcpauth.ErrNoSignIn) {
			return fmt.Errorf("the MCP server %s (%s) does not ask for a sign-in; if it needs a fixed token, run: moatly mcp login %s --token", name, e.url, name)
		}
		return err
	}
	data := launch.DataDir(h.Getenv, h.Home)
	p := launch.MCPTokenPath(data, e.url)
	saved, err := h.askSecret(p, "moatly mcp login "+name+" --token", "A token is already saved for "+e.url+". Replace it?", "Kept the saved token.",
		fmt.Sprintf("Token for the MCP server %s at %s", name, e.url), "no token was entered; nothing was saved",
		filepath.Join(data, "mcp"))
	if err != nil || !saved {
		return err
	}
	// 固定のトークンにしたら、サインインの状態は消す（moatly が更新で書き換えないように）
	if err := os.RemoveAll(launch.MCPOAuthStore(data, e.url).Dir); err != nil {
		return err
	}
	fmt.Fprintf(h.Out, "Saved to %s (mode 0600).\nOnly the relay for %s reads it. The agent never sees the token.\n", short(h.Home, p), name)
	return nil
}

// findMCP は、名前 name の MCP を探す（profile が空でなければ、そのプロファイルだけ）。
// 見つからなければ moatly mcp list を案内する。URL の違う同じ名前が 2 か所にあれば、-p で選ぶよう言う。
func (h SecretHost) findMCP(name, profile string) (mcpEntry, error) {
	places, err := h.mcpPlaces()
	if err != nil {
		return mcpEntry{}, err
	}
	entries, err := mcpEntries(places)
	if err != nil {
		return mcpEntry{}, err
	}
	var found []mcpEntry
	for _, e := range entries {
		if e.name == name && (profile == "" || e.place.profile == profile) {
			found = append(found, e)
		}
	}
	switch {
	case len(found) == 0 && profile != "":
		return mcpEntry{}, fmt.Errorf("no MCP server named %q in profile %q (see moatly mcp list)", name, profile)
	case len(found) == 0:
		return mcpEntry{}, fmt.Errorf("no MCP server named %q (see moatly mcp list)", name)
	case len(found) > 1:
		var where []string
		for _, e := range found {
			where = append(where, e.place.label())
		}
		return mcpEntry{}, fmt.Errorf("MCP server %q is in %s; choose one with -p <profile>", name, strings.Join(where, " and "))
	}
	return found[0], nil
}

// MCPRemove は、moatly mcp remove <名前> [-p <プロファイル>]。設定から消し、保存したトークンも消す
// （ほかの名前が同じ URL を使っていれば、トークンは残す）。消すのは柵を狭める向きなので、端末でなくても行う。
func MCPRemove(h SecretHost, name, profile string) error {
	e, err := h.findMCP(name, profile)
	if err != nil {
		return err
	}
	if err := config.RemoveMCP(e.place.path, e.place.kind(), name); err != nil {
		return err
	}
	where := short(h.Home, e.place.path)
	if e.place.profile != "" {
		where = "the profile " + e.place.profile + " (" + where + ")"
	}
	fmt.Fprintf(h.Out, "Removed the MCP server %s from %s.\n", name, where)
	places, err := h.mcpPlaces()
	if err != nil {
		return err
	}
	entries, err := mcpEntries(places)
	if err != nil {
		return err
	}
	for _, other := range entries {
		if other.url == e.url {
			fmt.Fprintf(h.Out, "Kept its saved token: %s also uses %s.\n", other.name, e.url)
			return nil
		}
	}
	data := launch.DataDir(h.Getenv, h.Home)
	oauth := launch.MCPOAuthStore(data, e.url).Dir
	if _, err := os.Lstat(oauth); err == nil {
		if err := os.RemoveAll(oauth); err != nil {
			return err
		}
		fmt.Fprintln(h.Out, "Removed its sign-in.")
	}
	err = os.Remove(launch.MCPTokenPath(data, e.url))
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	default:
		fmt.Fprintln(h.Out, "Removed its saved token.")
	}
	return nil
}

// MCPCommands は、moatly mcp のサブコマンドが呼ぶもの。
type MCPCommands struct {
	Add    func(name, url, profile string) error
	List   func() error
	Login  func(name string, token bool, profile string) error
	Remove func(name, profile string) error
}

// AddMCP は、moatly mcp（add・list・login・remove）を cmd に足す。
func AddMCP(cmd *cobra.Command, c MCPCommands) {
	mcp := &cobra.Command{
		Use:   "mcp",
		Short: "Add, list and remove MCP servers outside the sandbox, and sign in to them",
		Long: `Add, list and remove MCP servers (Streamable HTTP) that the agent uses through moatly's relay.
The agent reaches each server only through a relay that lets through the server's URL and nothing else.
A token or a sign-in is held outside the sandbox; the agent never sees it.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	var profile string
	add := &cobra.Command{
		Use:   "add <name> <url> [-p <profile>]",
		Short: "Add an MCP server (a person runs this in a terminal; that is the approval)",
		Long: `Add an MCP server. By default it goes into the settings file and is used in every run.
With -p, it goes into that profile and is used when the profile is enabled.
If the server asks for an OAuth sign-in, moatly signs in right away (see moatly mcp login).
The name uses a-z, 0-9 and -. A URL outside this machine must use https.
This must be run by a person: it refuses input that does not come from a terminal.`,
		Args: exactArgs(2, "moatly mcp add <name> <url>"),
		RunE: func(_ *cobra.Command, args []string) error { return c.Add(args[0], args[1], profile) },
	}
	add.Flags().StringVarP(&profile, "profile", "p", "", "write it into this profile instead of the settings file")
	list := &cobra.Command{
		Use:   "list",
		Short: "List MCP servers: name, URL, where it is written, and its token or sign-in",
		Args:  cobra.NoArgs,
		RunE:  func(*cobra.Command, []string) error { return c.List() },
	}
	var token bool
	login := &cobra.Command{
		Use:   "login <name> [--token] [-p <profile>]",
		Short: "Sign in to an MCP server in your browser, or save a fixed token (the agent never sees either)",
		Long: `Sign in to an MCP server that uses OAuth: moatly opens the sign-in page in your browser
and receives the answer on 127.0.0.1. The refresh token is saved per URL to <data>/mcp-oauth/<hash>/
(mode 0600) and is never put into any container. moatly renews the access token while it runs and
writes only the access token to <data>/mcp/<hash>/token, which only the relay for that server reads.

With --token, type in a fixed token instead (the input is hidden). It is saved to <data>/mcp/<hash>/token
with mode 0600, in a folder with mode 0700 (see moatly config for <data>).
If the URL in the settings changes, the saved token or sign-in is not used.
This must be run by a person: it refuses input that does not come from a terminal.`,
		Args: exactArgs(1, "moatly mcp login <name> [--token]"),
		RunE: func(_ *cobra.Command, args []string) error { return c.Login(args[0], token, profile) },
	}
	login.Flags().BoolVar(&token, "token", false, "type in a fixed token (an API key or a personal access token)")
	login.Flags().StringVarP(&profile, "profile", "p", "", "the profile the server is written in (when the name is in more than one place)")
	remove := &cobra.Command{
		Use:   "remove <name> [-p <profile>]",
		Short: "Remove an MCP server from the settings, and its saved token or sign-in",
		Args:  exactArgs(1, "moatly mcp remove <name>"),
		RunE:  func(_ *cobra.Command, args []string) error { return c.Remove(args[0], profile) },
	}
	remove.Flags().StringVarP(&profile, "profile", "p", "", "the profile the server is written in (when the name is in more than one place)")
	mcp.AddCommand(add, list, login, remove)
	cmd.AddCommand(mcp)
	cmd.Example += "\n  moatly mcp add docs <url>    let the agent use an MCP server (through moatly's relay)"
}

// exactArgs は、引数が n 個でなければ使い方 usage を案内する。
func exactArgs(n int, usage string) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) != n {
			return fmt.Errorf("usage: %s", usage)
		}
		return nil
	}
}
