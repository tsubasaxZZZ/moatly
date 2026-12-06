package launch

// テストリスト（login・logout・config のための公開の部品）
//   [x] エージェントの名前 login・logout・config は予約された名前として拒む（自作の定義があっても）

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadAgent_loginとlogoutとconfigは予約された名前として拒む(t *testing.T) {
	for _, name := range []string{"login", "logout", "config"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte("name: "+name+"\ncommand: [sh]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := LoadAgent(dir, name)
		if err == nil || !strings.Contains(err.Error(), "reserved name") {
			t.Errorf("LoadAgent(%s) error = %v, want reserved name", name, err)
		}
	}
}
