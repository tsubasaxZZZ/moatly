package runtime

import (
	"fmt"
	"regexp"
	"strconv"
)

// minVersion は、ランタイムの版の下限（major）。
type minVersion struct {
	major int
	label string // 案内に出す名前（Docker Engine など）
}

// minVersions は、ランタイムごとの版の下限。
//   - Docker: 内部のネットワークのゲートウェイを isolated にする（gateway_mode）のは Engine 28 から。
//     それより古い Docker では、柵の中からホストで待ち受けるサービスに届いてしまう。
//   - Podman: 結合テスト（tests/*.sh）が通ったのは 6.2。Podman は互換を崩す変更を major でしか入れないので、その major の始まりを下限にする。
//     5 以前は確かめていない。
var minVersions = map[string]minVersion{
	"docker": {28, "Docker Engine"},
	"podman": {6, "Podman"},
}

// CheckVersion は、ランタイム name の版 v が moatly の求める下限を満たすかを確かめる。
func CheckVersion(name, v string) error {
	m, ok := minVersions[name]
	if !ok {
		return nil
	}
	g := majorRE.FindStringSubmatch(v)
	if g == nil {
		return fmt.Errorf("cannot read the version of %s (%q): moatly needs %s %d.0 or later", name, v, m.label, m.major)
	}
	if major, _ := strconv.Atoi(g[1]); major < m.major {
		return fmt.Errorf("%s %s is too old: moatly needs %s %d.0 or later", name, v, m.label, m.major)
	}
	return nil
}

// majorRE は、版（28.0.1・v28.1.0・6.0.0-dev など）の major の数字。
var majorRE = regexp.MustCompile(`^v?(\d+)(\.|-|$)`)
