package config

// テストリスト（llm.url: エージェントがつなぐ OpenAI 互換の API の宛先）
//   [x] http/https・ホスト・ポート・パスに分解できる
//   [x] ポートを省略すると http は 80、https は 443
//   [x] http/https 以外・ユーザー名・クエリ・# は拒否
//   [x] このマシン（localhost / 127.0.0.1 / ::1）か外かを判定できる
//   [x] Origin は scheme://host:port（Ollama の API の土台）
//   [x] 外の宛先は remote_approved が llm.url と一致しないと使えない（人が端末で確認する旨のエラー）
//   [x] パスは ^[A-Za-z0-9/._~-]*$ だけ（中継の環境変数に入り上流の API のパスの先頭になるので、; や { や空白や % を入れさせず予想できる形に限る）
//   [x] ホストは DNS の名前か IP アドレスの形だけ

import (
	"reflect"
	"testing"
)

func TestParseLLMURL_スキームとホストとポートとパスに分解できる(t *testing.T) {
	got, err := ParseLLMURL("http://localhost:11434/v1")
	if err != nil {
		t.Fatalf("ParseLLMURL() error = %v", err)
	}
	want := Endpoint{Scheme: "http", Host: "localhost", Port: 11434, Path: "/v1", Local: true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseLLMURL() = %+v, want %+v", got, want)
	}
}

func TestParseLLMURL_ポートを省略するとhttpは80でhttpsは443(t *testing.T) {
	for s, want := range map[string]int{"http://llm.example.com/v1": 80, "https://llm.example.com/v1": 443} {
		got, err := ParseLLMURL(s)
		if err != nil {
			t.Fatalf("ParseLLMURL(%q) error = %v", s, err)
		}
		if got.Port != want {
			t.Errorf("ParseLLMURL(%q).Port = %d, want %d", s, got.Port, want)
		}
	}
}

func TestParseLLMURL_受け付けない形はエラー(t *testing.T) {
	for _, s := range []string{
		"ftp://llm.example.com/v1",          // http/https 以外
		"llm.example.com/v1",                // スキームなし
		"http://user:pw@llm.example.com/v1", // ユーザー名
		"http://user@llm.example.com/v1",
		"http://llm.example.com/v1?key=x", // クエリ
		"http://llm.example.com/v1?",
		"http://llm.example.com/v1#frag", // #
		"http://llm.example.com/v1#",
		"http:///v1",                  // ホストなし
		"http://llm.example.com:0/v1", // ポートが範囲外
		"http://llm.example.com:70000/v1",
		"",
	} {
		if _, err := ParseLLMURL(s); err == nil {
			t.Errorf("ParseLLMURL(%q) error = nil, want error", s)
		}
	}
}

func TestParseLLMURL_このマシンか外かを判定できる(t *testing.T) {
	for s, want := range map[string]bool{
		"http://localhost:11434/v1":        true,
		"http://LOCALHOST:11434/v1":        true,
		"http://127.0.0.1:11434/v1":        true,
		"http://[::1]:11434/v1":            true,
		"https://api.example.com/v1":       false,
		"http://192.168.1.10:11434/v1":     false,
		"http://localhost.evil.com/v1":     false,
		"http://127.0.0.1.nip.io:11434/v1": false,
	} {
		got, err := ParseLLMURL(s)
		if err != nil {
			t.Fatalf("ParseLLMURL(%q) error = %v", s, err)
		}
		if got.Local != want {
			t.Errorf("ParseLLMURL(%q).Local = %v, want %v", s, got.Local, want)
		}
	}
}

func TestEndpoint_Originはスキームとホストとポートだけを返す(t *testing.T) {
	for _, tc := range []struct{ url, want string }{
		{"http://localhost:11434/v1", "http://localhost:11434"},
		{"https://llm.example.com/v1", "https://llm.example.com:443"},
		{"http://[::1]:8080/v1", "http://[::1]:8080"},
	} {
		ep, err := ParseLLMURL(tc.url)
		if err != nil {
			t.Fatal(err)
		}
		if got := ep.Origin(); got != tc.want {
			t.Errorf("Origin(%s) = %q, want %q", tc.url, got, tc.want)
		}
	}
}

func TestParseLLMURL_パスは英数字と記号の一部だけでほかの記号や空白や符号化はエラー(t *testing.T) {
	for s, ok := range map[string]bool{
		"http://localhost:11434":                 true,
		"http://localhost:11434/":                true,
		"http://localhost:11434/v1":              true,
		"https://llm.example.com/api/v1.2_x~y-z": true,
		"http://localhost:11434/v1;return":       false,
		"http://localhost:11434/v1{x}":           false,
		"http://localhost:11434/v1%20x":          false,
		"http://localhost:11434/v1%3B":           false,
		"http://localhost:11434/v1 x":            false,
		"http://localhost:11434/v1'x":            false,
		"http://localhost:11434/v1$host":         false,
		"http://localhost:11434/v1\\x":           false,
	} {
		_, err := ParseLLMURL(s)
		if (err == nil) != ok {
			t.Errorf("ParseLLMURL(%q) error = %v, want ok=%v", s, err, ok)
		}
	}
}

func TestParseLLMURL_ホストはDNSの名前かIPアドレスの形だけ(t *testing.T) {
	for s, ok := range map[string]bool{
		"http://localhost:11434/v1":       true,
		"http://127.0.0.1:11434/v1":       true,
		"http://[::1]:11434/v1":           true,
		"https://llm-1.example.com/v1":    true,
		"https://LLM.Example.COM/v1":      true,
		"http://192.168.1.10/v1":          true,
		"http://-bad.example.com/v1":      false,
		"http://bad-.example.com/v1":      false,
		"http://a..b/v1":                  false,
		"http://a_b.example.com/v1":       false,
		"http://a%3Bb/v1":                 false,
		"http://[fe80::1%25en0]:11434/v1": false,
		"http://a$b/v1":                   false,
	} {
		_, err := ParseLLMURL(s)
		if (err == nil) != ok {
			t.Errorf("ParseLLMURL(%q) error = %v, want ok=%v", s, err, ok)
		}
	}
}
