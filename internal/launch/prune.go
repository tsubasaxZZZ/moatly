package launch

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ImageMaxIdle は、使われないまま置いておくエージェントのイメージ（moatly-agent:<hash>）の日数。
// これより長く使っていないものは、エージェントが終わったときに消す。
const ImageMaxIdle = 14 * 24 * time.Hour

// untagged は、一覧で名前の無いイメージ（作り直して名前が外れた古いもの）の名前。
const untagged = "<none>:<none>"

// PruneImages は、溜まった moatly のイメージを片付ける。
func (e Ensurer) PruneImages(dir string, now time.Time) error {
	imgs, err := e.moatlyImages()
	if err != nil {
		return err
	}
	inv, err := e.inventory()
	if err != nil {
		return err
	}
	used := inv.usedImages()
	usage := LoadImageUsage(dir)
	next := ImageUsage{} // 今あるイメージの記録だけを残す
	var errs []error
	remove := func(ref string) bool {
		_, err := e.Eng.Output("image", "rm", ref)
		if err != nil {
			errs = append(errs, fmt.Errorf("remove image %s: %w", ref, err))
		}
		return err == nil
	}
	for _, img := range imgs {
		id, name := img.id, img.name
		if name == untagged {
			if !used.has(id) {
				remove(id)
			}
			continue
		}
		if !isProfileImage(name) {
			continue // 土台のイメージ（:latest）と、moatly の名前でないイメージは自動では消さない
		}
		last, ok := usage[name]
		if !ok {
			// 記録が無い（images.json が無い・壊れている・前の版で作った）なら、今日から数える
			last = now
		}
		next[name] = last
		if !used.has(id) && now.Sub(last) >= ImageMaxIdle {
			if remove(name) {
				delete(next, name)
			}
		}
	}
	return errors.Join(append(errs, next.Save(dir))...)
}

// isProfileImage は、プロファイルで重ねたエージェントのイメージ（moatly-agent:<hash>）の名前か。
func isProfileImage(name string) bool {
	tag, ok := strings.CutPrefix(name, AgentImage+":")
	return ok && tag != "latest"
}

// imageIDs は、イメージの ID の集まり（長い形・短い形、sha256: の有無を問わずに照らす）。
type imageIDs []string

// usedImages は、moatly のコンテナ（skip に名前のあるものを除く）が使っているイメージの ID。
func (inv inventory) usedImages(skip ...string) imageIDs {
	var ids imageIDs
	for _, b := range inv.boxes() {
		if b.image != "" && !slices.Contains(skip, b.name) {
			ids = append(ids, strings.TrimPrefix(b.image, "sha256:"))
		}
	}
	return ids
}

// has は、ID id（一覧の短い形）のイメージが集まりにあるか。
func (s imageIDs) has(id string) bool {
	id = strings.TrimPrefix(id, "sha256:")
	for _, full := range s {
		if id != "" && strings.HasPrefix(full, id) {
			return true
		}
	}
	return false
}
