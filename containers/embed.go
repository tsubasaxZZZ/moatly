// Package containers は、moatly が作るコンテナの定義（Containerfile と設定）をバイナリに埋め込む。
// リポジトリを clone しなくても、moatly のバイナリだけでイメージを作れるようにするため。
package containers

import "embed"

//go:embed all:agent all:llm all:proxy
var FS embed.FS
