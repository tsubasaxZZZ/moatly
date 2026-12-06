package config

import (
	"fmt"
	"net"
	"regexp"
	"strings"
)

// label は DNS の名前の1区切り（英数字とハイフン。先頭と末尾はハイフンでない）。
var label = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// validateEgress は、柵の外へ出てよい宛先が host:443 の形かを確かめる。
// 柵を広げすぎないよう、ワイルドカード・IP アドレス・範囲・443 以外のポートは受け付けない。
func validateEgress(e string) error {
	host, port, err := net.SplitHostPort(e)
	if err != nil {
		return fmt.Errorf("egress must be host:443: %q", e)
	}
	if port != "443" {
		return fmt.Errorf("egress port must be 443: %q", e)
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return fmt.Errorf("egress host must be a domain name: %q", e)
	}
	for _, l := range labels {
		if !label.MatchString(l) {
			return fmt.Errorf("egress host must be a domain name (no wildcards or addresses): %q", e)
		}
	}
	// 最後の区切りが数字だけなら IP アドレス（1.2.3.4）とみなす
	if isNumeric(labels[len(labels)-1]) {
		return fmt.Errorf("egress host must be a domain name, not an IP address: %q", e)
	}
	return nil
}

func isNumeric(s string) bool {
	return strings.Trim(s, "0123456789") == ""
}
