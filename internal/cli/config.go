package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/spf13/cobra"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tsubasaxZZZ/moatly/internal/agent"
	"github.com/tsubasaxZZZ/moatly/internal/config"
	"github.com/tsubasaxZZZ/moatly/internal/launch"
)

// ConfigHost は、moatly config が見る外の世界。
type ConfigHost struct {
	Getenv      func(string) string
	Home        string
	Lstat       func(string) (fs.FileInfo, error)
	FindRuntime func(name string) (string, error) // 見つかったランタイムの名前（podman・docker）
}

// configReport は moatly config が出すもの（--json の形）。
type configReport struct {
	Files  configFiles    `json:"files"`
	Values []config.Value `json:"values"`
	MCP    []mcpValue     `json:"mcp"`
	OTel   *otelValue     `json:"otel"` // OpenTelemetry の送り先（otel: が無ければ null）
	// mcpErr は、使う MCP を決められなかった誤り（名前の重なりなど）。--json では出さない（moatly doctor が出す）
	mcpErr error
}

// mcpValue は、使える外の MCP 1 つ（どの起動でも使うもの: 設定ファイルと、設定の profiles の分）。
type mcpValue struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Source string `json:"source"` // 書いてあるファイル（絶対パス）
	Token  string `json:"token"`  // トークンの有無（none・token・直し方の案内。中身は読まない）
}

// otelValue は、OpenTelemetry の送り先（設定ファイルの otel:）。ヘッダーは名前だけを出す。
type otelValue struct {
	Endpoint       string   `json:"endpoint"`
	Signals        []string `json:"signals"`
	Headers        []string `json:"headers"` // 名前だけ（並べたもの）
	CaptureContent bool     `json:"capture_content"`
	Credentials    string   `json:"credentials"` // 認証の有無（none・set・直し方の案内。中身は読まない）
}

// configFiles は、設定とデータの場所。パスは絶対パス。
type configFiles struct {
	Settings          string   `json:"settings"`
	SettingsFound     bool     `json:"settings_found"`
	Profiles          string   `json:"profiles"`
	ProfilesAvailable []string `json:"profiles_available"`
	Agents            string   `json:"agents"`
	AgentsBuiltIn     []string `json:"agents_built_in"`
	AgentsYours       []string `json:"agents_yours"`
	Data              string   `json:"data"`
}

// ShowConfig は、効いている設定と出どころ、ファイルの場所を out に書く。何も書き換えない。
func ShowConfig(h ConfigHost, out io.Writer, jsonOut bool) error {
	r, err := h.report()
	if err != nil {
		return err
	}
	if jsonOut {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(r)
	}
	writeFiles(out, h.Home, r.Files)
	fmt.Fprintln(out)
	writeValues(out, h.Home, r.Values)
	writeMCP(out, h.Home, r)
	writeOTel(out, r.OTel)
	fmt.Fprint(out, howToChange)
	return nil
}

// report は、ファイルの場所と、効いている値を集める。
func (h ConfigHost) report() (configReport, error) {
	path, err := config.Path(h.Getenv, h.Home)
	if err != nil {
		return configReport{}, err
	}
	dir := filepath.Dir(path)
	f := configFiles{
		Settings:      path,
		Profiles:      filepath.Join(dir, "profiles"),
		Agents:        filepath.Join(dir, "agents"),
		AgentsBuiltIn: agent.Names(""),
		AgentsYours:   []string{},
		Data:          launch.DataDir(h.Getenv, h.Home),
	}
	if _, err := h.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		f.SettingsFound = true
	}
	if f.ProfilesAvailable, err = (config.ProfileDir{Dir: f.Profiles}).Names(); err != nil {
		return configReport{}, err
	}
	if f.ProfilesAvailable == nil {
		f.ProfilesAvailable = []string{}
	}
	files, _ := filepath.Glob(filepath.Join(f.Agents, "*.yaml")) // パターンは正しいので失敗しない
	for _, p := range files {
		f.AgentsYours = append(f.AgentsYours, strings.TrimSuffix(filepath.Base(p), ".yaml"))
	}
	values, err := config.Effective(path, h.Getenv)
	if err != nil {
		return configReport{}, err
	}
	values = slices.Insert(values, slices.IndexFunc(values, func(v config.Value) bool { return v.Name == "llm.context" })+1, h.keyValue())
	for i, v := range values {
		if v.Name == "runtime" && v.Value == "auto" {
			values[i].Value += " (" + h.foundRuntime() + ")"
		}
	}
	mcp, mcpErr := h.mcpValues(path)
	return configReport{Files: f, Values: values, MCP: mcp, mcpErr: mcpErr, OTel: h.otelValue(path)}, nil
}

// mcpValues は、どの起動でも使う外の MCP（設定ファイルと、設定の profiles の分）を、起動と同じ決め方で集める。
func (h ConfigHost) mcpValues(path string) ([]mcpValue, error) {
	out := []mcpValue{}
	cfg, err := config.Load(path)
	if err == nil {
		cfg, err = config.ApplyEnv(cfg, h.Getenv)
	}
	if err != nil {
		return out, err
	}
	// 外の LLM の承認はここでは見ない（llm の行と moatly doctor が見る）
	cfg.LLM.RemoteApproved = cfg.LLM.URL
	profiles := filepath.Join(filepath.Dir(path), "profiles")
	r, err := config.Resolve(cfg, config.Flags{}, config.ProfileDir{Dir: profiles})
	if err != nil {
		return out, err
	}
	data := launch.DataDir(h.Getenv, h.Home)
	for _, m := range r.MCP {
		src := path
		if m.Profile != "" {
			src = filepath.Join(profiles, m.Profile+".yaml")
		}
		token, _ := launch.MCPTokenStatus(h.Lstat, launch.MCPTokenPath(data, m.URL), m.Name)
		out = append(out, mcpValue{Name: m.Name, URL: m.URL, Source: src, Token: token})
	}
	return out, nil
}

// otelValue は、OpenTelemetry の送り先と認証の有無（otel: が無いか、設定を読めなければ nil）。
func (h ConfigHost) otelValue(path string) *otelValue {
	cfg, err := config.Load(path)
	if err != nil {
		return nil // 設定の誤りは値の一覧（config.Effective）が返す
	}
	o := cfg.ResolveOTel()
	if o == nil {
		return nil
	}
	headers := make([]string, 0, len(o.Headers))
	for k := range o.Headers {
		headers = append(headers, k)
	}
	slices.Sort(headers)
	cred, _ := launch.OTelAuthStatus(h.Lstat, launch.OTelAuthPath(launch.DataDir(h.Getenv, h.Home)))
	return &otelValue{Endpoint: o.URL, Signals: o.Signals, Headers: headers, CaptureContent: o.CaptureContent, Credentials: cred}
}

// writeOTel は、OpenTelemetry の送り先の節を書く。
func writeOTel(out io.Writer, o *otelValue) {
	if o == nil {
		fmt.Fprintln(out, "\nOpenTelemetry: off (set otel.endpoint in the settings file to send the agent's traces)")
		return
	}
	cred := o.Credentials
	if cred == "none" {
		cred = "none (run moatly login otel if the endpoint needs them)"
	}
	fmt.Fprintln(out, "\nOpenTelemetry (through moatly's relay)")
	writeTable(out, [][]string{
		{"  endpoint", o.Endpoint},
		{"  signals", strings.Join(o.Signals, ", ")},
		{"  headers", listOrNone(o.Headers)},
		{"  capture_content", fmt.Sprint(o.CaptureContent)},
		{"  credentials", cred},
	})
}

// writeMCP は、使える外の MCP の節を書く。
func writeMCP(out io.Writer, home string, r configReport) {
	switch {
	case r.mcpErr != nil:
		fmt.Fprintf(out, "\nMCP servers: error: %s\n", r.mcpErr)
		return
	case len(r.MCP) == 0:
		fmt.Fprintln(out, "\nMCP servers: none (add one with moatly mcp add <name> <url>)")
		return
	}
	fmt.Fprintln(out, "\nMCP servers (through moatly's relay; see moatly mcp list for all)")
	rows := [][]string{}
	for _, m := range r.MCP {
		rows = append(rows, []string{"  " + m.Name, m.URL, short(home, m.Source), m.Token})
	}
	writeTable(out, rows)
}

// writeFiles は、ファイルの場所の 4 行を、~ で短くし、揃えて書く。
func writeFiles(out io.Writer, home string, f configFiles) {
	var settingsNote string
	if !f.SettingsFound {
		settingsNote = "(not found; defaults are used)"
	}
	agentsNote := "built in: " + listOrNone(f.AgentsBuiltIn)
	if len(f.AgentsYours) > 0 {
		agentsNote += "; yours: " + strings.Join(f.AgentsYours, ", ")
	}
	rows := [][3]string{
		{"Settings file", short(home, f.Settings), settingsNote},
		{"Profiles", short(home, f.Profiles) + "/", "(available: " + listOrNone(f.ProfilesAvailable) + ")"},
		{"Agents", short(home, f.Agents) + "/", "(" + agentsNote + ")"},
		{"Data", short(home, f.Data), ""},
	}
	width := 0
	for _, r := range rows {
		width = max(width, len(r[1]))
	}
	for _, r := range rows {
		fmt.Fprintln(out, strings.TrimRight(fmt.Sprintf("%-15s%-*s   %s", r[0], width, r[1], r[2]), " "))
	}
}

// listOrNone は、名前をカンマで並べる（なければ none）。
func listOrNone(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// short は、ホームの下のパスを ~ で短くする。
func short(home, p string) string {
	if rel, err := filepath.Rel(home, p); err == nil && !strings.HasPrefix(rel, "..") {
		return "~/" + filepath.ToSlash(rel)
	}
	return p
}

// writeValues は、値の行（名前・値・出どころ）を揃えて書く。
func writeValues(out io.Writer, home string, values []config.Value) {
	shown := func(v config.Value) string {
		if v.Value == "" {
			return "(none)"
		}
		if v.Name == "llm.ca_file" {
			// 値がパスなのはこれだけ。出どころと同じく ~ で短くする
			return short(home, v.Value)
		}
		return v.Value
	}
	width, nameWidth := 0, 0
	for _, v := range values {
		width = max(width, len(shown(v)))
		nameWidth = max(nameWidth, len(v.Name))
	}
	for _, v := range values {
		src := v.Source
		if filepath.IsAbs(src) {
			src = short(home, src)
		}
		fmt.Fprintf(out, "%-*s  %-*s   %s\n", nameWidth, v.Name, width, shown(v), src)
	}
}

// foundRuntime は、runtime が auto のときに使われるランタイムの名前（見つからなければ not found）。
func (h ConfigHost) foundRuntime() string {
	name, err := h.FindRuntime("")
	if err != nil {
		return "not found"
	}
	return name
}

// keyValue は、API キーのファイルの有無だけを見た llm.key の値。中身は読まない（Lstat だけ）。
func (h ConfigHost) keyValue() config.Value {
	p := launch.KeyPath(launch.DataDir(h.Getenv, h.Home))
	v := config.Value{Name: "llm.key", Value: "not set", Source: p}
	fi, err := h.Lstat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		v.Value = "unknown (" + err.Error() + ")"
	case !fi.Mode().IsRegular():
		v.Value = "not a regular file (remove it, then run moatly login llm)"
	case fi.Mode().Perm()&0o077 != 0:
		v.Value = fmt.Sprintf("set (mode %04o; run chmod 600 %s)", fi.Mode().Perm(), p)
	default:
		v.Value = "set"
	}
	return v
}

// howToChange は、moatly config の最後の案内。config は見るだけで、値はファイルで変える。
const howToChange = `
To change a value, edit the settings file. Fields that widen the
sandbox or change whom it trusts (profiles, workdir, remote_approved,
llm.ca_file, llm.insecure_skip_verify, otel) can be set only there.
`

// AddConfig は、moatly config（効いている設定を見るだけ）を cmd に足す。
func AddConfig(cmd *cobra.Command, show func(jsonOut bool) error) {
	var jsonOut bool
	c := &cobra.Command{
		Use:   "config [--json]",
		Short: "Show the settings in effect and where each comes from (changes nothing)",
		Long: `Show the settings in effect and where each comes from: default, the settings file,
or an environment variable. Also shows where the files are, whether the API key
is saved (never the key itself), the MCP servers used in every run and whether
a token is saved for each, and the OpenTelemetry endpoint (otel:) and whether
credentials are saved for it. Nothing is changed: to change a value, edit the settings file.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return show(jsonOut)
		},
	}
	c.Flags().BoolVar(&jsonOut, "json", false, "print the result as JSON (for scripts and AI agents)")
	cmd.AddCommand(c)
	cmd.Example += "\n  moatly config                show the settings in effect and where each comes from"
}
