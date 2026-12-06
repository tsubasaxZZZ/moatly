package launch

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// imagePrefix は、moatly のイメージの名前の先頭。
const imagePrefix = "localhost/moatly-"

// image は、moatly のイメージ 1 つ（一覧の 1 行）。
type image struct {
	id   string
	name string // 名前の無いイメージなら untagged
}

// ref は、消すときに指す名前（名前が無ければ ID）。
func (i image) ref() string {
	if i.name == untagged {
		return i.id
	}
	return i.name
}

// moatlyImages は、moatly のイメージの一覧。moatly のラベルが付いていて、名前が localhost/moatly- で始まるか名前の無いもの
// （moatly のイメージを土台にしてほかの人が作ったイメージは、ラベルを受け継ぐが名前が違うので入れない）。
func (e Ensurer) moatlyImages() ([]image, error) {
	out, err := e.Eng.Output(e.RT.ImageListArgs(HashLabel)...)
	if err != nil {
		return nil, err
	}
	var imgs []image
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) == 2 && (f[1] == untagged || strings.HasPrefix(f[1], imagePrefix)) {
			imgs = append(imgs, image{id: f[0], name: f[1]})
		}
	}
	return imgs, nil
}

// DownImages は、moatly down --images のイメージの分。r（down の結果）に足して返す。
func (e Ensurer) DownImages(r Report, dryRun bool) (Report, error) {
	r.Images = true
	imgs, err := e.moatlyImages()
	if err != nil {
		return r, err
	}
	// 名前の順（エージェントの重ねたイメージ → 土台）、名前の無いものは最後
	sort.SliceStable(imgs, func(i, j int) bool {
		a, b := imgs[i], imgs[j]
		if (a.name == untagged) != (b.name == untagged) {
			return b.name == untagged
		}
		return a.ref() < b.ref()
	})
	inv, err := e.inventory()
	if err != nil {
		return r, err
	}
	// down で消したコンテナ（--dry-run なら消すはずのもの）が使うイメージは、使われていないとみなす
	var gone []string
	for _, it := range r.Removed {
		if it.Kind == "container" {
			gone = append(gone, it.Name)
		}
	}
	used := inv.usedImages(gone...)
	var errs []error
	for _, img := range imgs {
		it := e.imageItem(img)
		if used.has(img.id) {
			r.Kept = append(r.Kept, it)
			continue
		}
		if dryRun {
			r.Removed = append(r.Removed, it)
			continue
		}
		if _, err := e.Eng.Output("image", "rm", img.ref()); err != nil {
			errs = append(errs, fmt.Errorf("remove image %s: %w", img.ref(), err))
			continue
		}
		r.Removed = append(r.Removed, it)
	}
	return r, errors.Join(errs...)
}

// imageItem は、イメージ img の表示の行。重ねたイメージには、ラベルのプロファイルの名前を添える（表示だけ。
// ラベルの無い前の版のイメージは名前だけ）。
func (e Ensurer) imageItem(img image) Item {
	it := Item{Kind: "image", Name: img.ref()}
	if img.name == untagged {
		it.Note = "(untagged)"
	}
	if isProfileImage(img.name) {
		if out, err := e.Eng.Output(e.RT.ImageLabelArgs(img.name, ProfilesLabel)...); err == nil && strings.TrimSpace(out) != "" {
			it.Note = profilesNote(strings.TrimSpace(out))
		}
	}
	return it
}
