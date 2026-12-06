package launch

import (
	"errors"
	"fmt"
	"io"

	"github.com/tsubasaxZZZ/moatly/internal/config"
)

// DownOptions は、moatly down のフラグ。
type DownOptions struct {
	DryRun bool // 一覧だけで何も消さない
	Images bool // 使われていない moatly のイメージも消す
}

// RunDown は moatly down を実行する。動いているエージェント（と起動の途中の moatly）が使っていない
// proxy・内側のネットワーク・llm・egress を消し、結果を out に書く。dryRun なら一覧だけで何も消さない。
// opts.Images なら、そのあとに使われていない moatly のイメージも消す（DownImages）。会話の履歴・設定には触らない。
func RunDown(opts DownOptions, h Host, out io.Writer) error {
	cfgPath, err := config.Path(h.Getenv, h.Home)
	if err != nil {
		return err
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	if cfg, err = config.ApplyEnv(cfg, h.Getenv); err != nil {
		return err
	}
	found, err := h.Find(runtimeName(cfg.Runtime))
	if err != nil {
		return err
	}
	eng := h.Engine(found)
	if _, err := eng.Output("version", "--format", "{{.Server.Version}}"); err != nil {
		return fmt.Errorf("cannot connect to %s: %w\nnext: %s", found.Name, err, StartHint(found.Name))
	}
	stateDir := DataDir(h.Getenv, h.Home)
	unlock, err := LockState(stateDir)
	if err != nil {
		return err
	}
	defer unlock()
	e := Ensurer{RT: found.Runtime, Eng: eng, Cmd: found.Name, Alive: leaseAlive(stateDir), Store: StoreID(stateDir)}
	r, err := e.Down("", LiveLeases(stateDir), opts.DryRun)
	if opts.Images {
		// コンテナを消したあとに、どのコンテナも使っていないイメージを消す
		var ierr error
		r, ierr = e.DownImages(r, opts.DryRun)
		err = errors.Join(err, ierr)
	}
	r.Write(out)
	return err
}
