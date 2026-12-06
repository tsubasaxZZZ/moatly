package cli

// テストリスト（端末かどうか）
//   [x] /dev/null は端末ではない（文字デバイスだが端末ではない。-it を付けると podman が 125 で失敗した）

import (
	"os"
	"testing"
)

func TestIsTerminal_devnullは端末ではない(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if IsTerminal(f) {
		t.Error("IsTerminal(/dev/null) = true, want false")
	}
}
