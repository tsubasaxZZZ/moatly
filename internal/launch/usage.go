package launch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// usageFile は、置き場所の下の、イメージを最後に使った時刻の記録。
const usageFile = "images.json"

// ImageUsage は、イメージの名前ごとの、最後に使った時刻。
type ImageUsage map[string]time.Time

// LoadImageUsage は、dir の images.json を読む。
func LoadImageUsage(dir string) ImageUsage {
	u := ImageUsage{}
	data, err := os.ReadFile(filepath.Join(dir, usageFile))
	if err != nil {
		return u
	}
	_ = json.Unmarshal(data, &u)
	return u
}

// Save は、記録を dir の images.json に書く（一時のファイルに書いてから置き換える）。
func (u ImageUsage) Save(dir string) error {
	data, err := json.MarshalIndent(u, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, usageFile+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, usageFile))
}

// RecordImageUse は、イメージ name を now に使ったと images.json に記録する。
func RecordImageUse(dir, name string, now time.Time) error {
	u := LoadImageUsage(dir)
	u[name] = now
	return u.Save(dir)
}
