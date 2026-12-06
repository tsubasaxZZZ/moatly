package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// MCPFile は、mcp: を書くファイルの種類（書いた結果を何として確かめるか）。
type MCPFile int

const (
	SettingsFile MCPFile = iota // 設定ファイル（config.yaml）
	ProfileFile                 // プロファイル（profiles/<名前>.yaml）
)

// ErrMCPNotFound は、ファイルの mcp: にその名前が無いこと。
var ErrMCPNotFound = errors.New("no such MCP server")

// AddMCP は、ファイル path の mcp: に name → url を足す（moatly mcp add）。
// ほかの項目とコメントは残す。同じ名前がもうあればエラー。ファイルが無ければ 0600 で作る。
func AddMCP(path string, kind MCPFile, name, url string) error {
	if err := ValidateMCPName(name); err != nil {
		return err
	}
	if _, err := ParseMCPURL(url); err != nil {
		return err
	}
	return editYAML(path, kind, func(root *yaml.Node) error {
		mcp := mappingValue(root, "mcp")
		if mcp == nil {
			mcp = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			root.Content = append(root.Content, scalar("mcp"), mcp)
		}
		if mappingValue(mcp, name) != nil {
			return fmt.Errorf("MCP server %q is already in %s; remove it first (moatly mcp remove %s)", name, path, name)
		}
		server := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{scalar("url"), scalar(url)}}
		mcp.Content = append(mcp.Content, scalar(name), server)
		return nil
	})
}

// RemoveMCP は、ファイル path の mcp: から name を消す（moatly mcp remove）。最後の 1 つなら mcp: ごと消す。
// 名前が無ければ ErrMCPNotFound を返す（何も書かない）。
func RemoveMCP(path string, kind MCPFile, name string) error {
	return editYAML(path, kind, func(root *yaml.Node) error {
		mcp := mappingValue(root, "mcp")
		if mcp == nil || !removeKey(mcp, name) {
			return ErrMCPNotFound
		}
		if len(mcp.Content) == 0 {
			removeKey(root, "mcp")
		}
		return nil
	})
}

// MCPIn は、ファイル path の mcp: を読む（ファイルや mcp: が無ければ空）。中身が正しいかは確かめない（Load・Resolve が確かめる）。
func MCPIn(path string) (map[string]MCPServer, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]MCPServer{}, nil
	}
	if err != nil {
		return nil, err
	}
	var v struct {
		MCP map[string]MCPServer `yaml:"mcp"`
	}
	if err := yaml.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if v.MCP == nil {
		v.MCP = map[string]MCPServer{}
	}
	return v.MCP, nil
}

// editYAML は、YAML のファイル path を読み、edit で書き換え、kind として読めることを確かめてから置き換える。
// 途中で止まっても壊れたファイルを残さないよう、同じフォルダの一時ファイルに書いてから置き換える。
// シンボリックリンクには書かない（リンクの先のどこか分からない場所を書き換えない）。
func editYAML(path string, kind MCPFile, edit func(root *yaml.Node) error) error {
	mode := fs.FileMode(0o600)
	var doc yaml.Node
	fi, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case !fi.Mode().IsRegular():
		return fmt.Errorf("%s is not a regular file (a symbolic link?); edit it by hand", path)
	default:
		mode = fi.Mode().Perm()
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := yaml.Unmarshal(b, &doc); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	if doc.Kind == 0 { // 空のファイル
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return fmt.Errorf("%s: the top level must be a mapping", path)
	}
	if err := edit(root); err != nil {
		return err
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return err
	}
	if err := checkYAML(kind, out.Bytes()); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return writeAtomic(path, out.Bytes(), mode)
}

// checkYAML は、書き換えた中身が kind のファイルとして読めるかを確かめる。
func checkYAML(kind MCPFile, b []byte) error {
	if kind == ProfileFile {
		var p Profile
		if err := decodeStrict(bytes.NewReader(b), &p); err != nil {
			return err
		}
		return validateMCP(p.MCP)
	}
	cfg := Default()
	if err := decodeStrict(bytes.NewReader(b), &cfg); err != nil {
		return err
	}
	return cfg.validate()
}

// writeAtomic は、data を path に mode で書く（同じフォルダの一時ファイルに書いてから置き換える）。
func writeAtomic(path string, data []byte, mode fs.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".moatly-*.yaml") // CreateTemp は 0600 で作る
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // 置き換えたあとは何もしない
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func scalar(v string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v} }

// mappingValue は、マッピング m のキー key の値（無ければ nil）。
func mappingValue(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// removeKey は、マッピング m からキー key を消す（あれば true）。
func removeKey(m *yaml.Node, key string) bool {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return true
		}
	}
	return false
}
