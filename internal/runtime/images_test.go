package runtime

// テストリスト（イメージの一覧の引数）
//   [x] moatly のラベルの付いたイメージを、ID と名前（リポジトリ:タグ）で一覧する引数。Podman と Docker で同じ
//       （名前の無い中間のイメージは出ない。名前の無いイメージは <none>:<none> と出る。この Mac の Podman で確かめた）

import (
	"slices"
	"testing"
)

func TestImageListArgs_ラベルの付いたイメージをIDと名前で一覧する(t *testing.T) {
	want := []string{"image", "ls", "--filter", "label=moatly.hash", "--format", "{{.ID}} {{.Repository}}:{{.Tag}}"}
	for _, rt := range []Runtime{Podman{}, Docker{}} {
		if got := rt.ImageListArgs("moatly.hash"); !slices.Equal(got, want) {
			t.Errorf("%T.ImageListArgs = %q, want %q", rt, got, want)
		}
	}
}
