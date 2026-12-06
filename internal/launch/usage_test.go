package launch

// テストリスト（images.json: イメージを最後に使った日の記録）
//   [x] 記録した時刻を読み戻せる
//   [x] 記録しても、ほかのイメージの記録は残る
//   [x] ファイルが無い・壊れているときは、空の記録として読む（エラーにしない）

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

var day0 = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

func TestRecordImageUse_記録した時刻を読み戻せる(t *testing.T) {
	dir := t.TempDir()
	if err := RecordImageUse(dir, AgentImage+":aaaa", day0); err != nil {
		t.Fatal(err)
	}
	u := LoadImageUsage(dir)
	if got := u[AgentImage+":aaaa"]; !got.Equal(day0) {
		t.Errorf("記録 = %v, want %v", got, day0)
	}
}

func TestRecordImageUse_ほかのイメージの記録は残る(t *testing.T) {
	dir := t.TempDir()
	_ = RecordImageUse(dir, AgentImage+":aaaa", day0)
	if err := RecordImageUse(dir, AgentImage+":bbbb", day0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if u := LoadImageUsage(dir); len(u) != 2 || !u[AgentImage+":aaaa"].Equal(day0) {
		t.Errorf("記録 = %v, want 2 つ（aaaa は %v のまま）", u, day0)
	}
}

func TestLoadImageUsage_無いか壊れていれば空の記録(t *testing.T) {
	dir := t.TempDir()
	if u := LoadImageUsage(dir); len(u) != 0 {
		t.Errorf("無いとき = %v, want 空", u)
	}
	if err := os.WriteFile(filepath.Join(dir, "images.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if u := LoadImageUsage(dir); len(u) != 0 {
		t.Errorf("壊れているとき = %v, want 空", u)
	}
}
