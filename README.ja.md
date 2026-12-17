<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img src="docs/assets/logo-light.svg" alt="moatly" width="400">
  </picture>
</p>

# moatly

[English](README.md) | 日本語

**moatly は、外部への経路を持たないコンテナで AI エージェントを動かします。コンテナの外と通信できる先は、LLM と、利用者が許可した接続先だけです。**

AI エージェントにセットアップを任せる場合は、このリポジトリの URL を渡し、[docs/setup-for-agents.md](docs/setup-for-agents.md)（英語）を読むよう指示してください。
Claude Code では、セットアップ用のスキルを追加して「moatly をインストールして」と頼めます。
`/plugin marketplace add tsubasaxZZZ/moatly` を実行してから、`/plugin install moatly@moatly` を実行します。

ログ、サポート用の資料、顧客のファイルといった機密データを、AI エージェントに調べさせたい場面があります。
ただし、そのデータはマシンの外に出せず、エージェントの操作でマシンを壊されるわけにもいきません。

私的なデータを読めて、そのデータに隠された指示（プロンプトインジェクション）に従い、外へデータを送れるエージェントは、データを漏らすよう操られます。
moatly はこの 3 つ目を無くします。エージェントのネットワークには外部への経路も外部 DNS もないため、LLM と利用者が許可した接続先以外に送り先がありません。
API キーもエージェントのコンテナには入れず、外側の中継コンテナだけが持ちます。

![プロンプトインジェクション入りのログと、コンテナの内側からの脱出試行。プロキシが攻撃先URLを拒否し、直接接続には経路がなく、鍵はなく、ディレクトリは読み取り専用で、LLM中継は /api/pull を拒否する](demo/demo.gif)

CI で実コンテナに対して録画したものです（Fedora VM の rootless Podman、SELinux enforcing）。詳しくは [demo/](demo/README.md)（英語）を参照してください。
moatly を起動できるよう、Ollama のバージョンとモデルのエンドポイントには代役が応答しています。`--shell` にモデルは関与せず、エージェントとの会話は映していません。

## クイックスタート

Podman 6.0 以降（macOS では Docker Desktop でも可）と、Ollama などの LLM が必要です。詳しくは[インストール](#インストール)を参照してください。

```sh
curl -fsSL https://raw.githubusercontent.com/tsubasaxZZZ/moatly/main/install.sh | sh
cd ~/cases/1234    # エージェントに調べさせたいディレクトリ
moatly             # goose、このディレクトリは読み取り専用、通信先はローカル LLM のみ
```

初回実行時はコンテナイメージをビルドするためインターネットが必要ですが、エージェント自体には渡しません。
デフォルトのモデルは `qwen3-coder:30b` でダウンロードが大きいため、始める前に `moatly doctor` で足りないものを確認してください。設定の `llm.model` で、手元にあるモデルを指すこともできます。

### 脱出を試す

上の主張をそのまま信じず、中でシェルを開いて試してください。

```sh
moatly --shell -c 'curl -sSf --max-time 5 https://example.com'   # 外部への経路も外部 DNS もない
moatly --shell -c 'curl -sSf --max-time 5 https://1.1.1.1'       # IP アドレス直打ちでも届かない
moatly --shell -c 'touch /work/x'                                 # ディレクトリは読み取り専用
moatly --shell -c 'curl -s -o /dev/null -w "%{http_code}\n" -X POST http://moatly-llm:11434/api/pull'   # 403。中継が通すのはチャットだけ
```

届くものと届かないものの全一覧は、[エージェントがアクセスできるもの・できないもの](#エージェントがアクセスできるものできないもの)にあります。統合テストでも、実コンテナに対してこれらの境界を確認しています。
そこに書かれていない脱出経路を見つけたら、issue を立ててください。

moatly は、エージェント（デフォルトは goose）をコンテナの中で動かします。コンテナの通信先はローカルの LLM だけで、それ以外の接続先は利用者が許可したときにだけ加わります。
制限するのは、データの持ち出しとマシンへの変更の 2 つです。

- データを外に送れるのは、利用者が許可した接続先だけです。エージェントのコンテナは、外部への経路がないネットワークに置きます。そこから通信できるのは、LLM の中継コンテナと、プロファイルを有効にしたときの許可リスト付きのプロキシだけです。エージェントが読めるデータはこれらの接続先に送られる可能性があるので、データが手元に留まるのは、LLM と許可したすべての接続先を信頼できる場合に限られます。
- エージェントが触れられるのは、カレントディレクトリだけです。ほかのディレクトリはマウントせず、カレントディレクトリもデフォルトでは読み取り専用でマウントします。エージェントは root 以外のユーザーとして、capability なしで、読み取り専用のイメージから動きます。そのコンテナには API キーを渡しません。読み取り専用のままなら、エージェントはファイルを変更できません。`--rw` を付けると、後でマシン上で実行されるファイルも変更できるようになります。ただし、`--rw` を付けても `.git` は読み取り専用のままです。データを書き込み可能にせずにエージェントの結果を残すには、`--out` で結果専用のディレクトリを渡してください。

使い始める前に、[moatly が防がないもの](#moatly-が防がないもの)を確認してください。

### コンテナを使う理由

エージェントは、読んだデータに隠された指示（プロンプトインジェクション）によって操られる可能性があります。moatly はこれを前提に、エージェントを信頼できないものとして扱い、コンテナに隔離します。

## ほかのサンドボックスとの違い

この領域には良いツールが複数あり、moatly より強く隔離するものもあります。
moatly はもっと狭い道具です。機密のディレクトリ 1 つ、デフォルトはローカル LLM、接続先を足さない限りネットワークは無く、エージェントが LLM に何を頼むかまで中継が確認します。
表は各プロジェクトの公式ドキュメントに基づき、2026 年 12 月に確認したものです。「記載なし」は公式ドキュメントに説明がないという意味で、不可能という意味ではありません。

| | デフォルトのネットワーク | サンドボックス内の API キー | LLM リクエスト自体の確認 | デフォルトのファイル範囲 | 実行場所 |
|---|---|---|---|---|---|
| **moatly** | 外部への経路も外部 DNS もなし。接続先はプロファイルで 1 つずつ追加 | なし。中継だけが持つ | あり。チャットとモデル一覧の API だけを通し、モデルは設定値に差し替え、LLM に外を取りに行かせるリクエスト（`image_url`、Web 検索、function 以外のツール）は拒否 | カレントディレクトリのみ、読み取り専用 | このマシン、デフォルトはローカル LLM |
| [Docker Sandboxes](https://docs.docker.com/ai/sandboxes/security/) | ホスト側プロキシでデフォルト拒否。ただし推奨の Balanced は AI プロバイダ、パッケージマネージャ、コードホスト、レジストリを許可 | なし。ホスト側プロキシが付与 | 記載なし | 共有したワークスペース、読み書き可。VM 内は全権限 | ローカルの microVM か Docker のクラウド。`sbx` のサインインが必要 |
| [Anthropic sandbox-runtime](https://github.com/anthropics/sandbox-runtime) | 拒否。ドメインの許可リストで開く | 設定した資格情報はマスク可能。未設定のファイルや変数は読み取りルールに従う | 汎用のホスト／パスルールとライブラリのコールバック。LLM 固有のポリシーは記載なし | 読み取りは全域許可、書き込みは拒否。どちらも設定可能 | このマシン。OS のプロセスサンドボックス（Linux は bubblewrap、macOS は `sandbox-exec`）でコンテナなし |
| [Dev Containers](https://containers.dev/implementors/json_reference/) | Docker のデフォルトネットワーク。組み込みの外向き許可リストは記載なし | 環境変数で渡せば入る。サンドボックスなしのエージェントセッションでは Git／SSH／GPG の資格情報もデフォルトで転送 | 記載なし | ワークスペースかリポジトリのルート、読み書き可 | このマシンか接続先のホスト |
| 素の Docker／Podman | あり。`--network none` や内部ネットワークを使わない限り。ドメイン許可リストは組み込みなし | エージェントが必要なら環境変数かシークレットファイルとして入る | なし。自分で作る | イメージと追加したマウント。言わない限り書き込み可 | このマシン |
| [E2B](https://docs.e2b.dev/network/internet-access) | デフォルトでインターネットあり。無効化や IP／CIDR／ドメイン制限も可能（ドメインルールでは `dnsServers` を変えない限り `8.8.8.8` も許可） | 保存した Secrets ならプレースホルダにできる。素の環境変数は中で読める | ヘッダー変換のみ。LLM の本文ポリシーは記載なし | クラウド上の専用ファイルシステム。手元のディスクではない | クラウドの microVM。データはこのマシンの外に出る |
| VM や別マシン | 設定した通り | 置いたもの次第 | 作らない限りなし | コピーしたものだけ | 置いた場所 |

要するに、最強の境界が欲しいなら microVM（Docker Sandboxes、E2B）や別マシンの方がコンテナより強く、sandbox-runtime はどのコンテナより軽いです。
moatly が向くのは、データをこのマシンから出せず、エージェントにインターネットが要らず、残る 1 つの出口である LLM まで確認したい場合です。URL を取りに行かせたり、モデルを pull させたり、別のモデルとして答えさせたりできる LLM サーバは、それ自体が出口になるからです。
MCP サーバーも同じ扱いで、トークンは中継に留まり、設定したパスだけが通ります。

## 仕組み

```
  current folder ---> /work (read-only; --rw to write)
  --out folder   ---> /out  (writable; only with --out)
                        |
 +----------------------v-------------------------------------------+
 | moatly-internal-<hash>         (no route out, no external DNS)  |
 |                                                                  |
 |   agent (goose)  non-root, no capabilities, read-only image,     |
 |     |      |     no API keys                                     |
 |     |      +-----------------------------+                       |
 |     v                                    v                       |
 |   moatly-llm-<llm>            moatly-proxy-<hash>              |
 |   (front relay)                          |                       |
 +-----|------------------------------------|-----------------------+
       | unix socket in a volume            | moatly-egress
       v                                    v
   moatly-llmup-<llm> (back relay)     only host:443 destinations
   chat and model-list APIs only,       listed in the enabled
   the model fixed; holds the API key   profiles (none by default)
       | moatly-egress (*)
       v
   LLM (Ollama on this machine, or llm.url)
```

(*) Linux の rootless の Podman でこのマシンの LLM を使う場合、後ろの中継コンテナは専用のネットワークで動きます（[Linux（Fedora）](#linuxfedora) を参照）。

`<llm>` は LLM の設定（URL とモデル）を表します。中継コンテナは LLM ごとに分けて作るので、別の LLM の設定で moatly を起動しても、ほかのエージェントのデータの送り先は変わりません。
`<hash>` は、有効なプロファイルの接続先の組み合わせと、中継コンテナと、MCP サーバーと、OpenTelemetry の中継コンテナを表します。内部ネットワークとプロキシはこの組み合わせごとに分けて作るので、違うプロファイルで起動したエージェントは、互いの接続先に通信できません。接続先と LLM が同じエージェントどうしは、これらを共有します。

| コンテナ | 役割 |
|---|---|
| `moatly-agent-<random>` | エージェント。自身の接続先に対応する `moatly-internal-<hash>` にだけ接続されます。起動ごとに 1 つ作られます |
| `moatly-llm-<llm>` | 前の中継コンテナ。エージェントからは `moatly-llm` という名前でアクセスします。内部ネットワークだけにつながり、外部への経路も API キーも持ちません。受けた接続を、unix ソケットを通して後ろの中継コンテナに渡します。LLM ごとに 1 つ作られます |
| `moatly-llmup-<llm>` | LLM への後ろの中継コンテナ（Go で書いた小さなプログラム。イメージは前の中継コンテナと同じ）。チャットとモデル一覧の API だけを通し、`model` を設定値に置き換え、LLM のサーバーに外部のリソースを取得させるリクエストを拒否します。API キーを参照できるのはこのコンテナだけです。待ち受けるのは unix ソケット（ボリューム `moatly-llmsock-<llm>` の中）だけで、TCP のポートは開けず、内部ネットワークにもつながりません。LLM ごとに 1 つ作られます |
| `moatly-proxy-<hash>` | tinyproxy。有効なプロファイルに書かれた `host:443` の接続先だけを通します。プロファイルがなければ何も通しません。接続先の組み合わせごとに 1 つ作られます |
| `moatly-svc-<svc>`、`moatly-svcup-<svc>` | 追加した MCP サーバー（[MCP サーバー](#mcp-サーバー)を参照）または OpenTelemetry の送り先（[OpenTelemetry（Langfuse）](#opentelemetrylangfuse)を参照）への前と後ろの中継コンテナ。イメージも前と後ろの分け方も LLM の中継コンテナと同じで、MCP サーバーのトークンや送り先の認証を参照できるのは後ろの中継コンテナだけです。何を通すかは、種類ごとに moatly のコードで決まっています。MCP サーバーの URL ごとに 1 組、`otel:` を設定したときはもう 1 組作られ、それを使うエージェントが動いているあいだだけ存在します |

moatly は、エージェントの起動時にネットワークと中継コンテナを作成し、エージェントの終了時に、そのうちほかの実行中のエージェントが使っていないものを削除します。イメージ（`localhost/moatly-agent`、`localhost/moatly-llm`、`localhost/moatly-proxy`）は初回の起動時にビルドし、使われなくなったものは削除します（「使い方」を参照）。

## エージェントがアクセスできるもの・できないもの

| サンドボックスの中から | 結果 |
|---|---|
| カレントディレクトリ（`/work`） | ✅ 読み取り可。書き込みは `--rw` のときだけ。`.git` は読み取り専用のまま |
| `--out` で指定したディレクトリ（`/out`） | ✅ 読み書き可。`.git` は読み取り専用のまま。あらかじめ作成済みで、カレントディレクトリの外にあること |
| 親ディレクトリやほかのディレクトリ | ❌ マウントされない |
| ホームディレクトリや `/` を作業ディレクトリにする | ❌ moatly が起動を拒否する。プロジェクトのディレクトリで実行する |
| `moatly-llm` 経由の LLM: `/v1/models`、`/v1/chat/completions`（Ollama の場合は `/api/version`、`/api/tags`、`/api/show`、`/api/chat` も） | ✅ |
| LLM の管理用 API（`/api/pull`、`/api/push`、`/api/create`、`/api/delete`）、許可されていない HTTP メソッド、中継コンテナをプロキシとして使うこと | ❌ 403 |
| 別のモデル: エージェントが送る `model` | `llm.model` に置き換えられる |
| LLM のサーバーに外部のリソースを取得させること: `data:` 以外の `image_url`、`file` などのコンテンツパーツ、`web_search_options`、`plugins`、`models`、type が `function` 以外の `tools` | ❌ 400 |
| インターネット（プロファイルなし） | ❌ |
| 有効なプロファイルにある接続先への HTTPS（443 番ポート） | ✅ |
| `moatly-svc-<svc>` 経由の、追加した MCP サーバー: URL のパスへの `POST`、`GET`、`DELETE` | ✅ |
| MCP の中継コンテナ経由のほかのパスやホスト、MCP の中継コンテナをプロキシとして使うこと | ❌ 403 |
| MCP サーバーのトークンやリフレッシュトークン、MCP サーバーへのサインイン（MCP サーバーが返す 401 は、`moatly mcp login` を案内する 502 に置き換えられる） | ❌ |
| `moatly-svc-<svc>` 経由の、OpenTelemetry の送り先（`otel:`）: `/v1/traces` への `POST` | ✅ |
| OpenTelemetry の中継コンテナ経由のほかのパスやメソッド、送り先の認証 | ❌ |
| ほかのドメイン、似せたドメイン、平文の HTTP、443 以外のポート | ❌ |
| IP アドレスを直接指定した接続、外部の DNS での名前解決 | ❌ 経路がない |
| ホストの Ollama やほかのサービスへの直接の接続 | ❌（macOS の Podman machine の VM については[既知の制限](#セキュリティモデルと既知の制限)を参照） |
| API キー（環境変数・ファイル） | ❌ |
| このディレクトリでの自身の会話履歴 | ✅ 読み書き可。ほかのディレクトリの履歴は見えない |
| 自身の設定ファイル | 読み取り専用（起動のたびに moatly が書き出す） |
| 実行中のツールのインストール（`pip install`、`dnf install`）、イメージへの書き込み | ❌ |
| root、Linux の capability、setuid による権限昇格 | ❌ |
| `/tmp` | ✅ 書き込み可 |

## インストール

インストールスクリプト（macOS と Linux、arm64 と amd64）:

```sh
curl -fsSL https://raw.githubusercontent.com/tsubasaxZZZ/moatly/main/install.sh | sh
```

このスクリプトは、GitHub Releases から最新のリリースをダウンロードし、`checksums.txt`（SHA256）と照合してから、`moatly` を `~/.local/bin` に配置します。`sudo` は使いません。配置先が `PATH` に含まれていない場合や、Podman・Ollama がない場合は、対処方法を表示するだけで、それらをインストールはしません。別のバージョンは `MOATLY_VERSION`（`v0.1.0` など）で、別の配置先は `MOATLY_INSTALL_DIR` で指定します。

```sh
curl -fsSL https://raw.githubusercontent.com/tsubasaxZZZ/moatly/main/install.sh | MOATLY_VERSION=v0.1.0 MOATLY_INSTALL_DIR="$HOME/bin" sh
```

Homebrew（macOS）:

```sh
brew install tsubasaxZZZ/tap/moatly
```

moatly のほかに、サンドボックスを動かすための Podman または Docker と、Ollama などの LLM が必要です。Go はソースからビルドする場合にだけ必要です。

### macOS（Homebrew）

```sh
brew install go podman ollama

# macOS の Podman は、Linux の VM の中でコンテナを動かします。最初に 1 回だけ作成して起動します
podman machine init --rootful
podman machine start

# Ollama を起動し、デフォルトのモデルをダウンロードします
brew services start ollama
ollama pull qwen3-coder:30b
```

Podman の公式インストーラー（[podman.io](https://podman.io/)）でインストールした Podman も使えます。moatly は、`/opt/podman/bin` が `PATH` に含まれていなくても、そこにある Podman を使います。必要なのは Podman 6.0 以降で、`moatly doctor` と毎回の起動時にバージョンを確認します。

Podman の代わりに Docker Desktop（Docker Engine 28 以降）も使えます。moatly は、`docker` が `PATH` に含まれていなくても、`~/.docker/bin` と `/Applications/Docker.app` の中を探します。両方がインストールされている場合、`runtime: auto` では Podman を使います。Docker を使うには `runtime: docker`（または `MOATLY_RUNTIME=docker`）を指定します。

### Linux（Fedora）

> Linux では、rootless の Podman（6.0 以降）に対応しています。Fedora 45（x86_64）で、SELinux を Enforcing のまま動作することを確認しています。arm64 向けにもビルドしていますが、動作は確認していません。
> Linux の Docker には対応しません。rootful の Podman は試していないため、対応していません。
>
> Linux の Docker に対応しない理由は次のとおりです。エージェントのネットワークには外部への経路がありません。エージェントが接続できるのは、同じネットワークにいる前の中継コンテナだけで、LLM に接続するのは後ろの中継コンテナです。Linux の Docker で、ホストの `127.0.0.1` で待ち受けている LLM（Ollama のデフォルト）に後ろの中継コンテナを接続させる方法は、ホストのネットワーク全体を渡す（`--network host`）ことしかありません。これはサンドボックスの制限を緩めるため、moatly では採用しません。Mac の Docker Desktop では、VM が Mac の `127.0.0.1` への接続を転送するので、この問題はありません。

rootless の Podman でこのマシンの LLM を使う場合、後ろの中継コンテナ（`moatly-llmup-<llm>`）は専用のネットワーク（`--map-host-loopback` を付けた `pasta`）で動き、`127.0.0.1` で待ち受けている Ollama に接続できます。このとき後ろの中継コンテナは、Ollama に限らず、ホストの `127.0.0.1` で待ち受けているすべてのサービスに接続できます。エージェントからは接続できません。エージェントが接続できるのは前の中継コンテナだけで、リクエストは必ず後ろの中継コンテナの検査を通ります。このネットワークは後ろの中継コンテナだけに使い、利用者のほかのコンテナに関わる Podman の設定は変えません。

Linux では、moatly はマウントするディレクトリについて次の 2 つを変更します。

- **SELinux のラベル。** SELinux が有効な環境（Fedora、RHEL）では、moatly がマウントするディレクトリとファイル（作業ディレクトリ、moatly のセッションのディレクトリ、API キーのファイル）のラベルを、コンテナ間で共有するラベルに付け替えるよう Podman に指示します（`:z` オプション）。中身は変わりません。moatly は元のラベルに戻さないため、ホストのほかの制限されたプログラムがそれらのファイルにアクセスできなくなる可能性があります。moatly はホームディレクトリそのものでは起動を拒否するので、ホームディレクトリのラベルは付け替えません。Docker にはこのオプションを付けません。
- **コンテナの中でのユーザー ID（rootless の Podman）。** rootless の Podman では、利用者のユーザーをコンテナの中のエージェントのユーザーに対応させます（`--userns=keep-id`）。これにより、エージェントは作業ディレクトリを読み、`--rw` のときは書き込み、会話履歴を保存できます。マウントしたディレクトリの中では、エージェントは利用者と同じユーザーとして扱われます。マウントしていない場所については何も変わりません。SELinux、`--cap-drop ALL`、`no-new-privileges` はそのまま適用されます。中継コンテナと proxy にはこのオプションを付けません。

```sh
sudo dnf install golang podman

# Ollama の公式インストールスクリプト（https://ollama.com/download/linux を参照）
curl -fsSL https://ollama.com/install.sh | sh
ollama pull qwen3-coder:30b
```

Fedora の Go が `go.mod` のバージョンより古い場合でも、`go` コマンドが必要なバージョンを自動でダウンロードします（デフォルトの `GOTOOLCHAIN=auto`）。

### ソースからのビルド

このリポジトリを clone して、その中でビルドします。

```sh
make              # bin/moatly をビルドする（go build -o bin/moatly ./cmd/moatly と同じ）
# または $GOBIN（デフォルトは ~/go/bin）にインストールする
go install ./cmd/moatly
```

moatly は初回の起動時にコンテナイメージをビルドします。このときベースイメージとエージェントのツールをダウンロードするので、インターネット接続が必要です。この接続はビルドのためのもので、エージェント自身はインターネットに接続できません。

## 使い方

エージェントに調べさせたいディレクトリで moatly を実行します。

```sh
cd ~/cases/1234
moatly                         # デフォルトのエージェント（goose）を起動する。/work は読み取り専用
moatly --rw                    # このディレクトリへの書き込みを許可する（.git は読み取り専用のまま）
moatly --out ~/cases/1234-notes  # /work は読み取り専用のまま、結果を /out に書けるようにする（ディレクトリは作成済みであること）
moatly -p docs                 # 「docs」プロファイルの接続先とツールも使う（-p は複数指定できる）
moatly goose --resume          # エージェントに引数を渡す（goose session --resume を実行する）
moatly --shell                 # サンドボックスの中でシェルを開く（確認・デバッグ用）
moatly --shell -c 'ls /work'   # サンドボックスの中でコマンドを 1 つ実行して終了する
moatly doctor                  # moatly に必要なものがそろっているか確認する（何も変更しない。スクリプト向けに --json）
moatly --version               # moatly のバージョンを表示する
moatly down                    # 実行中のエージェントが使っていないプロキシとネットワークを削除する（--dry-run で一覧表示のみ）
moatly down --images           # 実行中のエージェントが使っていない moatly のイメージも削除する（次回の起動時に再ビルドされる）
moatly config                  # 有効な設定値と、それぞれの設定元を表示する（何も変更しない。スクリプト向けに --json）
moatly login llm               # LLM の API キーを保存する（ターミナルで入力する。入力内容は表示されない）
moatly logout llm              # 保存した API キーを削除する
moatly mcp add docs <url>      # moatly の中継コンテナを通して MCP サーバーを使えるようにする（-p <profile> でプロファイルに追加する）
moatly mcp list                # MCP サーバーの一覧と、書かれている場所、トークンやサインインの状態を表示する
moatly mcp login docs          # OAuth を使う MCP サーバーに、ブラウザでサインインする
moatly mcp login docs --token  # MCP サーバーの固定のトークンを保存する（ターミナルで入力する。入力内容は表示されない）
moatly mcp remove docs         # MCP サーバーと、保存したトークンやサインインを削除する
```

フラグはエージェント名より前に書きます。エージェント名より後ろに書いたものは、すべてエージェントに渡されます。
`-c` は `--shell` と一緒にしか使えません。別のエージェントの設定と履歴でシェルを開くには、エージェント名を最後に書きます（`moatly --shell -c 'ls ~/.config' my-agent`）。

`moatly` と `moatly --shell` は、起動する前に `moatly doctor` のうち `runtime`・`machine`・`llm`・`model`・`api key` のチェックを実行します。失敗したチェックがあれば、その内容と対処方法（fix）を表示し、起動せずに終了します（終了コード 1）。

```
$ moatly
  ✗ model     qwen3-coder:30b is not in Ollama
              fix: ollama pull qwen3-coder:30b  (large download; ask the user first)
moatly did not start. Run "moatly doctor" for the full check.
```

会話履歴はディレクトリごとに `~/.local/share/moatly/sessions/<ディレクトリ名>-<id>/` に保存されます。同じディレクトリで再び起動すると、前回の続きから会話できます。

エージェントが終了すると、moatly は、ほかの実行中のエージェントが使っていないものを削除します。対象は、そのエージェントのプロキシとネットワーク、14 日間使われていないプロファイルのイメージ（`localhost/moatly-agent:<hash>`）、moatly のイメージの古いタグなしレイヤーです。

moatly が強制終了やクラッシュで止まると、エージェントやプロキシなどが残ります。`moatly down` は、そのように残ったエージェントを停止し、残ったプロキシ・ネットワーク・LLM の中継コンテナを削除します。次回の `moatly` の起動時にも同じ処理をします。

`moatly down --images` は、これに加えて、実行中のエージェントが使っていない moatly のイメージを、ベースイメージも含めてすべて削除します。`--dry-run` を付けると、一覧を表示するだけで削除はしません。実行中のエージェントが使っているイメージは「Kept」の下に表示され、削除されません。

```
$ moatly down --images
Removed:
  container  moatly-proxy-df90a9a5b76a   (no profile)
  network    moatly-internal-df90a9a5b76a
  container  moatly-llm-46737a2d42af
  image      localhost/moatly-agent:fee146235f0945d6   (profiles: docs)
  image      localhost/moatly-agent:latest
  image      localhost/moatly-llm:latest
  image      localhost/moatly-proxy:latest
Images are rebuilt on the next run (needs the internet).
Conversation history and settings are not touched.
```

## 設定

設定は YAML ファイルに手で書きます。有効な設定値と、それぞれの設定元（`default`、設定ファイル、環境変数）は `moatly config` で確認できます。このコマンドは何も変更しません。

```
$ moatly config
Settings file  ~/.config/moatly/config.yaml   (not found; defaults are used)
Profiles       ~/.config/moatly/profiles/    (available: docs)
Agents         ~/.config/moatly/agents/      (built in: goose)
Data           ~/.local/share/moatly

llm.url                   http://localhost:11434/v1   default
llm.model                 qwen3-coder:30b             MOATLY_LLM_MODEL
llm.context               32768                       default
llm.key                   not set                     ~/.local/share/moatly/llm/key
runtime                   auto (podman)               default
agent                     goose                       default
workdir                   ro                          default
profiles                  (none)                      default
remote_approved           (none)                      default
llm.ca_file               (none)                      default
llm.insecure_skip_verify  false                       default

MCP servers: none (add one with moatly mcp add <name> <url>)

To change a value, edit the settings file. Fields that widen the
sandbox or change whom it trusts (profiles, workdir, remote_approved,
llm.ca_file, llm.insecure_skip_verify) can be set only there.
```

`llm.key` の行には、キーが保存されているかどうか（ほかのユーザーが読める状態なら、そのパーミッションも）だけを表示し、キーそのものは表示しません。すべての起動で使う MCP サーバーは、トークンが保存されているかどうかと一緒に表示します。`moatly config --json` は `{"files": {...}, "values": [{"name", "value", "source"}], "mcp": [{"name", "url", "source", "token"}]}` の形式で出力します。

### `~/.config/moatly/config.yaml`

すべてのフィールドは省略できます。デフォルト値は次のとおりです。

```yaml
workdir: ro            # ro | rw。rw は常に --rw を付けるのと同じ
runtime: auto          # auto | podman | docker（auto は podman を優先する）
agent: goose           # 引数なしの `moatly` で起動するエージェント
profiles: []           # 常に有効にするプロファイル（例: [docs]）
llm:
  url: http://localhost:11434/v1   # LLM の URL（ホストから見たもの）
  model: qwen3-coder:30b
  context: 32768                   # コンテキスト長（トークン数）
  remote_approved: ""              # 後述の「このマシンの外にある LLM」を参照
  ca_file: ""                      # 後述の「中継が信頼しない証明書」を参照
  insecure_skip_verify: false      # 同じ節を参照。最後の手段
```

未知のフィールドがあるとエラーになります。

### プロファイル: `~/.config/moatly/profiles/<name>.yaml`

プロファイルには、エージェントがプロキシ経由で接続できる接続先と、エージェントに追加するツールを書きます。

```yaml
# ~/.config/moatly/profiles/docs.yaml
egress:
  - docs.python.org:443
```

| フィールド | 追加するもの |
|---|---|
| `egress` | 接続先。ドメイン名を使った `host:443` の形式で書きます。ワイルドカード、IP アドレス、443 以外のポートは拒否されます |
| `packages` | Fedora のパッケージ（`dnf` でインストール） |
| `tools` | アーキテクチャごとに URL と SHA256 で固定したバイナリ |
| `containerfile` | 独自の Containerfile（上記以外のものを追加したい場合） |
| `state` | ツールが書き込む `/home/agent` 配下のディレクトリ（作業ディレクトリごとに保持される） |

未知のフィールドは、`tools` の中にあってもエラーになります。
プロファイルは `-p docs` で有効にするか、`config.yaml` に `profiles: [docs]` と書いて常に有効にします。
moatly がプロファイルを読み込むのは利用者の設定ディレクトリからだけで、作業ディレクトリの中にあるものからはプロファイルを有効にできません。

#### ツールの追加

エージェントのイメージ（`localhost/moatly-agent`）には、goose と汎用的なツール（python3、jq、ripgrep、git、less、findutils、tar、bzip2、gzip、file、procps、curl）が入っています。
有効なプロファイルに `packages`・`tools`・`containerfile` のいずれかがあると、moatly はその上にもう 1 つイメージ（`localhost/moatly-agent:<hash>`）をビルドし、プロファイルとベースイメージが変わらない限り再利用します。
**ダウンロードは、moatly がこのイメージをビルドするときだけ、サンドボックスの外で行います。** 実行中のエージェントは、この場合もインターネットに接続できません。

```yaml
# ~/.config/moatly/profiles/mytools.yaml
packages: [nmap, bind-utils]
tools:
  - name: omc                  # /usr/local/bin/omc にインストールされる
    bin: omc                   # アーカイブ内のバイナリのパス
    amd64: { url: https://github.com/gmeghnag/omc/releases/download/v3.20.0/omc_Linux_x86_64.tar.gz, sha256: c1993f1f198538e5e7a46b894f6b6b5a5b960c5eca8dfe938c1b892d3f87eef1 }
    arm64: { url: https://github.com/gmeghnag/omc/releases/download/v3.20.0/omc_Linux_arm64.tar.gz, sha256: 9d6e320e1aa89a56749c183e94a2e2e20b9d156fd5694cefa7e8bed83abd517c }
  - name: yq                   # 単体のバイナリなので bin は不要
    arm64: { url: https://github.com/mikefarah/yq/releases/download/v4.54.3/yq_linux_arm64, sha256: 89f69310b61b68d1245065a1241d1fc843f7a36cd6103ffd77ad987613bd1b67 }
containerfile: mytools/Containerfile   # profiles ディレクトリからの相対パス、または絶対パス
state: [.omc]                          # omc は ~/.omc に書き込むので、作業ディレクトリごとに保持する
```

moatly は、プロファイルを読み込むときに次のルールを確認します。

- `packages`: パッケージ名だけを書きます（英数字と `._+-`。`-` で始まる名前は不可）。
- `tools`: `name` には `a-z`、`0-9`、`._-` を使えます。`url` は `https://` で始まる必要があり、`sha256` は 16 進数 64 桁です。`amd64`、`arm64` のどちらか、または両方を書きます。ビルド対象のアーキテクチャのものがなければ、ツール名を表示してビルドが止まります。
- URL が `.tar.gz`、`.tgz`、`.tar.bz2`、`.tar.xz` で終わる場合はアーカイブとして扱われ、`bin`（`..` を含まない相対パス）が必要です。それ以外の URL は単体のバイナリとして扱われ、`bin` は書けません。
- 有効な 2 つのプロファイルに、同じ名前でダウンロード元の異なるツールがある場合、moatly は停止します。
- `state`: `/home/agent` からの相対パスで、`.`、`..`、特殊な文字は使えません。イメージは読み取り専用なので、自分用のディレクトリに書き込むツール（omc は `~/.omc` に書き込みます）は、ここに書く必要があります。moatly は、プロファイルが有効なときだけ、各パスに `<データディレクトリ>/sessions/<ディレクトリ>/profile-state/<パス>` を書き込み可能な状態でマウントします。内容は、同じ作業ディレクトリでの次回の起動にも引き継がれます。エージェントの設定ディレクトリ（goose なら `.config/goose`）や、エージェント定義の `state` と重なるパスはエラーになります。
- レイヤーは、全プロファイルの `packages`（1 つの `dnf` ステップ）、`tools`、各プロファイルの `containerfile`（プロファイルの順）の順に追加します。

`containerfile` は、次の 2 行で始める必要があります。moatly は、ベースにするイメージを `--build-arg BASE=<image>` で渡し、Containerfile のあるディレクトリをビルドコンテキストにします。

```dockerfile
ARG BASE
FROM ${BASE}
USER root
RUN dnf install -y --setopt=install_weak_deps=False strace && dnf clean all
```

ベースイメージは `agent` ユーザー（uid 1000）で動きます。moatly はエージェントを常に `--user 1000:1000` で起動するので、Containerfile の `USER root` が適用されるのはビルド中だけです。
ハッシュの計算に含まれるのは Containerfile の内容だけで、Containerfile からコピーするほかのファイルは含まれません。それらのファイルを変更したときは、Containerfile も変更すると再ビルドされます。

#### 例: 公開のドキュメントを読む

[`examples/profiles/docs.yaml`](examples/profiles/docs.yaml) は、`docs.python.org:443` と `pkg.go.dev:443` への接続を許可し、yq（YAML・JSON・TOML を読み書きするツール）を追加するプロファイルです。yq は自分用のディレクトリに書き込まないため、このファイルでは `state` の書き方を注釈の中で示すだけにしています。使うときは、次のようにコピーします。

```sh
mkdir -p ~/.config/moatly/profiles
cp examples/profiles/docs.yaml ~/.config/moatly/profiles/
moatly -p docs
```

### 環境変数

| 変数 | 上書きする設定 |
|---|---|
| `MOATLY_LLM_URL` | `llm.url` |
| `MOATLY_LLM_MODEL` | `llm.model` |
| `MOATLY_LLM_CONTEXT` | `llm.context` |
| `MOATLY_RUNTIME` | `runtime` |
| `MOATLY_AGENT` | `agent` |
| `MOATLY_CONFIG` | `config.yaml` の場所（絶対パス）。`profiles/` と `agents/` も同じディレクトリから読み込まれる |
| `XDG_CONFIG_HOME` | `~/.config`（絶対パスの場合） |
| `XDG_DATA_HOME` | `~/.local/share`（絶対パスの場合） |

**サンドボックスの制限を緩めるフィールドと、信頼する相手を変えるフィールド（`profiles`、`workdir`、`llm.remote_approved`、`llm.ca_file`、`llm.insecure_skip_verify`）は、設定ファイルでしか変更できません。** 環境変数では変更できません。

### このマシンの外にある LLM

`llm.url` のホストが `localhost`、`127.0.0.1`、`::1` のいずれでもない場合、データはそのサーバーに送信されます。
そのため moatly は、`config.yaml` の `llm.remote_approved` が `llm.url` と完全に同じ URL でない限り起動しません。この値は人が書く必要があります。

LLM の種類は、その URL の `/api/version` への応答で判別します。問い合わせの時間は 3 秒間です。バージョンが返ってくれば Ollama として、それ以外の応答なら OpenAI 互換の API として扱い、URL に接続できなければ起動しません。

#### 中継が信頼しない証明書

LLM の中継は、`https` の LLM の証明書を、Mac のキーチェーンではなく中継のイメージにある CA の一覧で確かめます。社内の CA が発行した証明書や自己署名の証明書を使うサーバーでは、`moatly doctor` が通っても、エージェントには `502 Bad Gateway` が返り、中継のログ（`podman logs moatly-llmup-<hash>`）に `x509: certificate signed by unknown authority` が出ます。

このようなサーバーを使う方法は 2 つあります。できるかぎり 1 つ目を使ってください。

**1. CA を追加する: `llm.ca_file`。** 証明書を発行した CA の証明書がファイルで手に入る場合（社内の CA など）は、その CA も信頼するよう moatly に指定します。証明書の確認は有効なままです。

```yaml
llm:
  url: https://llm.internal.example.com/v1
  remote_approved: https://llm.internal.example.com/v1
  ca_file: corp-ca.pem   # https のときだけ。このファイルでだけ書ける
```

- ファイルには、PEM 形式（`-----BEGIN CERTIFICATE-----`）の CA の証明書を 1 つ以上入れます。moatly は、通常の CA の一覧に加えて、この CA も信頼します。対象は LLM だけです。
- パスは、絶対パスか、`config.yaml` のあるディレクトリからの相対パスで書きます（上の例は `~/.config/moatly/corp-ca.pem`）。`~` は展開されません。通常のファイルである必要があり、シンボリックリンクは使えません。エージェントに書き換えられないよう、エージェントを動かすディレクトリの外に置いてください。
- 中継、起動時の確認、`moatly doctor` の 3 つが、同じ CA で証明書を確かめます。`moatly doctor` の `llm` の行に CA を追加していることが、`moatly config` にパスが表示されます。
- moatly は起動のたびにこのファイルを読み、コピーを中継にだけ渡します。エージェントのコンテナには渡しません。ファイルを書き換えると、次の起動から新しい内容が使われます。
- ファイルがない場合や、証明書が 1 つも入っていない場合、moatly は起動せず、`moatly doctor` が問題として報告します。
- どの CA を信頼するかで、データを受け取れる相手が決まります。そのため、この行は人が書きます。AI エージェントが書いてはいけません。

**2. 最後の手段: `llm.insecure_skip_verify` で確認を止める。** 自己署名の証明書を使うサーバーなど、CA のファイルが手に入らない場合にだけ使ってください。

```yaml
llm:
  url: https://llm.internal.example.com/v1
  remote_approved: https://llm.internal.example.com/v1
  insecure_skip_verify: true   # https のときだけ。このファイルでだけ書ける
```

- **失うもの:** 承認したサーバーが本物かどうかを、moatly は確かめなくなります。そのサーバーまでの経路に割り込める相手（偽の DNS の応答を返す相手や、経路の途中の機械）が、エージェントの送るデータと API キーを受け取れます。
- moatly は起動のたびに警告を出し、`moatly doctor` の `llm` の行と中継のログにも出ます。この行は AI エージェントが書いてはいけません。
- `ca_file` と同時には書けません。両方を書いた設定ファイルでは、moatly は起動しません。

どちらの設定も対象は LLM だけです。MCP のサーバーには効きません。

#### 例: Claude API（Anthropic）

Claude API には [OpenAI 互換のエンドポイント](https://platform.claude.com/docs/en/cli-sdks-libraries/libraries/openai-sdk)があるため、moatly から OpenAI 互換の API として使えます。

```yaml
# ~/.config/moatly/config.yaml
llm:
  url: https://api.anthropic.com/v1
  model: claude-opus-5-5                         # ほかの Claude のモデルでもよい
  context: 200000                                # コンテキスト長（トークン数）。下の説明を参照
  remote_approved: https://api.anthropic.com/v1  # url と同じ値
```

設定を書いたら、Claude Console で作成した API キーを `moatly login llm` で保存し、`moatly doctor` で確認します。

- エージェントが読んだファイルは Anthropic に送信されます。
- goose は、`context` の 80% と 225,000 トークンのうち先に達したほうで、古い会話の要約を始めます。デフォルトの 32768 のままでは、Claude が扱える長さよりずっと早く要約が始まります。
- Claude Console で作成した API キーが必要です。Claude のサブスクリプションで Claude Code にログインしていても、moatly で使えるキーは得られません。
- Anthropic は、このエンドポイントを主にモデルのテストや比較のためのものと位置づけており、多くの本番用途での長期的な解決策ではないとしています。

## API キー

LLM に API キーが必要な場合は、`moatly login llm` を実行し、ターミナルでキーを入力します。

```
$ moatly login llm
API key for the LLM at https://llm.example.com/v1
(input is hidden; press Enter when done):
Saved to ~/.local/share/moatly/llm/key (mode 0600).
Only the LLM relay reads it. The agent never sees the key.
```

- このコマンドは人がターミナルで実行します。キーがスクリプトやエージェントを経由しないように、入力がターミナルからでない場合（`echo sk-... | moatly login llm`、スクリプト、AI エージェントなど）は、キーを受け付けずに終了コード 1 で終了します。
- キーは `<データディレクトリ>/llm/key` に、パーミッション 0600 で保存されます（データディレクトリは `~/.local/share/moatly`、または `$XDG_DATA_HOME/moatly`）。`<データディレクトリ>/llm` のパーミッションは 0700 で、このディレクトリには LLM のキーだけを置きます。キーの前後の空白と改行は取り除き、空のキーは保存しません。すでにキーが保存されている場合は `Replace it? [y/N]` と確認します。ファイルやディレクトリがシンボリックリンクの場合は、書き込まずに停止します。
- `moatly login` が扱うのは API キーだけです。LLM の URL、モデル、`llm.remote_approved` は設定ファイルに書きます。
- `moatly logout llm` でファイルを削除できます。
- ファイルを自分で作成してもかまいません（エディターで作成して `chmod 600` するなど）。その場合、ファイルはシンボリックリンクではない通常のファイルで、グループやほかのユーザーが読めない状態にする必要があります。読める状態なら、moatly は `chmod 600` を実行するよう案内して停止します。
- `<データディレクトリ>/llm` を読み取り専用でマウントするのは、後ろの中継コンテナ（`moatly-llmup-<llm>`）だけです。後ろの中継コンテナは、エージェントが送った `Authorization` ヘッダーを破棄し、自身で `Bearer <キー>` を付けます。
- 後ろの中継コンテナはリクエストのたびにキーを読みます。そのため、キーを置き換えると、実行中のエージェントからのリクエストも含めて、新しいキーが使われます。コンテナは作り直しません。macOS の Podman machine では、置き換えたファイルが VM から見えるまで 5 秒ほどかかることがあり、そのあいだのリクエストはキーなしで送られます。
- `<データディレクトリ>/llm` がシンボリックリンクの場合、moatly は起動を停止します（リンク先をマウントしてしまうため）。
- エージェントのコンテナには、キーも、キーを含むファイルや環境変数も渡されません。

## MCP サーバー

エージェントは、サンドボックスの外にある、Streamable HTTP の MCP サーバーを使えます。ターミナルで追加します。

```
$ moatly mcp add docs https://mcp.example.com/mcp
Added the MCP server docs (https://mcp.example.com/mcp) to ~/.config/moatly/config.yaml.
The agent reaches it through moatly's relay, in every run. What the agent sends to it leaves this machine.
If it needs a token, save it with: moatly mcp login docs --token
```

- `moatly mcp add` は人がターミナルで実行します。これが、その MCP サーバーにデータを送ることの承認になります。入力がターミナルからでない場合は、受け付けずに終了します。
- デフォルトでは設定ファイルの `mcp:` に追加され、すべての起動で使われます。`-p <profile>` を付けると、そのプロファイルの `mcp:` に追加され（ファイルがなければ作成します）、そのプロファイルを有効にしたときだけ使われます。自分で書いてもかまいません。

  ```yaml
  # ~/.config/moatly/config.yaml、またはプロファイル
  mcp:
    docs:
      url: https://mcp.example.com/mcp
  ```

- 名前に使えるのは `a-z`、`0-9`、`-` です（`developer` は goose が使うので使えません）。同じ名前が、同時に有効な 2 か所に書かれている場合、moatly はどこで重なっているかを表示して起動を停止します。このマシンの外の URL は `https` だけを使えます。ユーザー名、クエリ、`#` は書けません。
- エージェントは MCP サーバーに直接接続しません。moatly は goose の設定に `http://moatly-svc-<svc>:11434<パス>` として MCP サーバーを書き込みます。前の中継コンテナは受けた接続を後ろの中継コンテナ `moatly-svcup-<svc>` に渡し、後ろの中継コンテナは、URL のパスへの `POST`、`GET`、`DELETE` と、MCP に必要なヘッダーだけを MCP サーバーに送ります。Server-Sent Events は届いた順にそのまま渡します。MCP サーバーは、プロファイルの `egress` には追加しません。
- MCP サーバーに固定のトークン（API キーや個人用アクセストークン）が必要な場合は、保存します。

  ```
  $ moatly mcp login docs --token
  Token for the MCP server docs at https://mcp.example.com/mcp
  (input is hidden; press Enter when done):
  Saved to ~/.local/share/moatly/mcp/5c1f0b6a2d3e/token (mode 0600).
  Only the relay for docs reads it. The agent never sees the token.
  ```

  使い方は `moatly login llm` と同じです。ターミナルでだけ受け付け、入力内容は表示せず、パーミッション 0700 のディレクトリに 0600 で保存し、シンボリックリンクには書き込みません。トークンは URL ごとに `<データディレクトリ>/mcp/<hash>/token` に保存されます。そのため、設定の URL を書き換えると、前のトークンは使われません。`<データディレクトリ>/mcp/<hash>/` を読み取り専用でマウントするのは、その MCP サーバーの後ろの中継コンテナだけです。後ろの中継コンテナはリクエストのたびにトークンを読み、エージェントが送った `Authorization` ヘッダーを破棄して、自身で `Bearer <トークン>` を付けます。
- MCP サーバーが OAuth を使う場合は、ブラウザでサインインします。MCP サーバーがサインインを求めた場合（`resource_metadata` 付きの 401 を返した場合）、`moatly mcp add` はそのままサインインに進みます。あとからサインインするには、`--token` を付けずに `moatly mcp login <name>` を実行します。

  ```
  $ moatly mcp login docs
  Sign in to https://mcp.example.com/mcp in your browser. If it does not open, open this URL:
    https://auth.example.com/authorize?...
  Waiting for the sign-in (up to 5m0s)...
  Signed in to the MCP server docs (https://mcp.example.com/mcp).
  moatly renews the access token while it runs. Only the relay for docs reads the access token; the refresh token stays on this machine, outside every container.
  ```

  moatly は MCP の仕様に従います。MCP サーバーのメタデータから認可サーバーを見つけ、認可サーバーが対応していれば moatly の Client ID Metadata Document（`https://tsubasaxzzz.github.io/moatly/oauth/client-metadata.json`）で名乗り、対応していなければ自身を登録し（Dynamic Client Registration）、PKCE（`S256`）でサインインして、結果を `127.0.0.1` で受け取ります。ターミナルでだけ受け付けます。リフレッシュトークンは、どのコンテナからも見えない `<データディレクトリ>/mcp-oauth/<hash>/` に保存され、中継コンテナ用の `<データディレクトリ>/mcp/<hash>/token` にはアクセストークンだけが書かれます。moatly は、起動したときと動いているあいだ、アクセストークンの期限の半分が過ぎたら更新します。moatly を同時にいくつも動かしている場合は、1 つが更新し、ほかはその新しいトークンを使います。更新に失敗すると、もう一度 `moatly mcp login <name>` を実行するよう警告を表示します。認可サーバーが登録を断り、Client ID Metadata Document を一部のドメインからしか受けない場合は、管理者に `tsubasaxzzz.github.io` を許してもらってください。
- MCP サーバーが 401（サインインやトークンが必要）を返した場合、後ろの中継コンテナはそれをエージェントに渡しません。エージェントには、`moatly mcp login <name>` を実行するよう案内する 502 が返り、MCP サーバーの `WWW-Authenticate` ヘッダーは渡されません。そのため、エージェントがサンドボックスの中でサインインを始めることはありません。
- サンドボックスの中で動く MCP サーバー（stdio）には対応していません。
- `moatly mcp list` は、設定ファイルとプロファイルに書かれたすべての MCP サーバーについて、書かれている場所と、トークンが保存されているかどうか、またはサインインのアクセストークンの期限を表示します（トークンそのものは表示しません）。`moatly config` と `moatly doctor` は、すべての起動で使う MCP サーバーを表示します。
- `moatly mcp remove <name>` は、MCP サーバーと、保存したトークンやサインインを削除します（同じ URL をほかの名前が使っている場合は残します）。同じ名前が複数の場所にある場合は `-p <profile>` を付けます。`moatly mcp login <name> --token` はサインインを固定のトークンに置き換え、サインインは固定のトークンを置き換えます。

## OpenTelemetry（Langfuse）

エージェントの OpenTelemetry を、このマシンや外にある OTLP/HTTP の送り先（self-host の [Langfuse](https://langfuse.com) や OpenTelemetry のコレクターなど）に送れます。goose の LLM の呼び出し（モデル、トークン数、かかった時間）とツールの呼び出しを、span として見られます。エージェントは moatly の中継コンテナに送り、中継コンテナが認証を付けます。

このマシンの Langfuse に送る手順:

1. Langfuse を公式の手順で起動します: [Self-host Langfuse](https://langfuse.com/self-hosting)（1 台のマシンなら [Docker Compose](https://langfuse.com/self-hosting/deployment/docker-compose)）。moatly は Langfuse をインストールも起動もしません。プロジェクトと API キー（公開キー `pk-lf-...` と秘密キー `sk-lf-...`）を作ります。
2. 設定ファイルに `otel:` を書きます。

   ```yaml
   # ~/.config/moatly/config.yaml
   otel:
     endpoint: http://localhost:3000/api/public/otel   # OTLP/HTTP の基点。goose が /v1/traces を足す
     capture_content: false                            # 任意。下の注意を参照
   ```

3. ターミナルでキーを保存します。

   ```
   $ moatly login otel
   Public key (user name) for the OpenTelemetry endpoint at http://localhost:3000/api/public/otel: pk-lf-...
   Secret key (password)
   (input is hidden; press Enter when done):
   Saved to ~/.local/share/moatly/otel/auth (mode 0600).
   Only the OpenTelemetry relay reads it. The agent never sees it.
   ```

4. いつもどおり `moatly` を起動します。trace が Langfuse に表示されます（Langfuse が受け付けるものは、Langfuse の [OpenTelemetry](https://langfuse.com/integrations/native/opentelemetry) のページを参照）。

詳細:

- `otel:` は設定ファイルにだけ書けます。プロファイル、フラグ、環境変数では設定できません。設定ファイルに書くことが、その送り先へ trace を送ることの承認になります。`endpoint` がなければ、moatly は何も起動せず、エージェントにも何も渡しません。
- 送り先の決まりは MCP サーバーの URL と同じです。このマシンの外なら `https` が必要で、ユーザー名、クエリ、`#` は使えません。認証は設定ファイルには書かず、`moatly login otel` で保存します。送るのは traces だけで（metrics と logs は送りません）、ほかのヘッダーは付けられません。v0.4.0 の `headers` と `signals` は削除しました。これらが残っている設定ファイルはエラーになります。
- `moatly login otel` は Basic 認証（Langfuse が使う `Basic base64(<公開キー>:<秘密キー>)`）を保存します。Bearer トークンを受け付ける送り先には `moatly login otel --bearer` を使います。認証のいらない送り先（このマシンのコレクターなど）は、login しなくても使えます。どちらも `moatly login llm` と同じく、ターミナルでだけ動きます。`moatly logout otel` で保存した値を削除できます。
- エージェントには `OTEL_EXPORTER_OTLP_ENDPOINT=http://moatly-svc-<svc>:11434`、`OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`、`OTEL_TRACES_EXPORTER=otlp` を渡し、`OTEL_METRICS_EXPORTER` と `OTEL_LOGS_EXPORTER` は `none` にします。後ろの中継コンテナ `moatly-svcup-<svc>` は、`/v1/traces` への `POST` だけを `<endpoint>/v1/traces` に送ります。エージェントの `Authorization` とほかのヘッダーは破棄し、保存した認証を付けます。16 MiB を超える本文は拒否します。OTLP は HTTP だけで、gRPC は使えません。
- **trace はサンドボックスの外へデータを運びます。** `capture_content: true` にすると `OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT=true` を渡し、LLM とのやりとりの中身や、ツールの引数と結果も span に入ります。`false` のままでも、goose は一部の古い項目に、ユーザーの入力（`user_message`、`trace_input`）、応答（`trace_output`）、ツールの引数（`input`）を入れます。エージェントが読むデータを任せてよい送り先にだけ送ってください。
- `moatly config` は、送り先、`capture_content`、認証を保存したかどうかを表示します（認証そのものは表示しません）。`moatly doctor` もこれらを確認します。

## エージェントの追加

エージェントは YAML ファイルで定義します。goose の定義は moatly に組み込まれています。独自の定義は `~/.config/moatly/agents/<name>.yaml` に置きます。組み込みと同じ名前のファイルを置くと、組み込みの定義の代わりにそのファイルを使います。

```yaml
# ~/.config/moatly/agents/my-agent.yaml
name: my-agent
command: [my-agent, chat]        # `moatly my-agent --foo` は my-agent chat --foo を実行する
config:                          # 省略可: 起動のたびに moatly が書き出す設定ファイル（エージェントからは読み取り専用）
  path: /home/agent/.config/my-agent/config.yaml
  template: my-agent-config.yaml.tmpl   # このファイルと同じディレクトリに置く
env:                             # 環境変数。秘密情報は書かない
  MY_AGENT_MODEL: '{{ .Model }}'
state:                           # エージェントが書き込めるディレクトリ。作業ディレクトリごとに保持される
  - /home/agent/.local/share/my-agent
```

```yaml
# ~/.config/moatly/agents/my-agent-config.yaml.tmpl
base_url: {{ .BaseURL }}
model: {{ .Model }}
context: {{ .Context }}
```

テンプレート（Go の `text/template`）では、`.Mode`（`ollama` または `openai`）、`.BaseURL`（`http://moatly-llm:11434`）、`.Model`、`.Context` を使えます。
組み込みの [goose の定義](internal/agent/builtin/goose.yaml) が完全な例です。

**エージェントの定義では、サンドボックスの制限を緩められません。** 定義にはネットワーク・権限・マウントのフィールドがありません。未知のフィールドはどの階層にあってもエラーになり、`config.path` と `state` は `/home/agent/` 配下でなければなりません。
コマンドは moatly のエージェントイメージの中で実行されるので、プログラムはそのイメージに含まれている（[`containers/agent/Containerfile`](containers/agent/Containerfile)）か、プロファイルで追加する必要があります（「ツールの追加」を参照）。

## moatly が防がないもの

- エージェントが LLM と許可した接続先に送るデータ。エージェントが読めるものはすべて送られる可能性があり、moatly はその内容を検査しません。送られたデータの扱いは送り先によって決まります。`remote_approved` で承認した外部の LLM も同じです。
- 許可した接続先の背後にあるほかのサイト。プロキシが確認するのは、エージェントが要求した名前（`host:443`）だけで、暗号化された通信の中身は確認しません。同じアドレスで提供されているほかのサイト（同じ CDN の背後にあるサイトなど）には、許可した名前への接続を通じてアクセスできる可能性があります。
- `--rw` で変更されたファイル。`.git/hooks` と `.git/config` の変更は `git diff` に表示されず、手元のマシンで `git status` や `git commit` を実行しただけで動きます。そのため moatly は、`--rw` のときも、作業ディレクトリの直下にある `.git` を読み取り専用で `/work` の上に重ねてマウントします（`.git` がディレクトリでも、git worktree の `.git` ファイルでも同じです）。エージェントはコミットできないので、コミットはレビューの後に自分で行ってください。`.git` がシンボリックリンクの場合、`--rw` では起動しません。
  それ以外のファイルは、エージェントが変更できます。ソースコード、ビルドスクリプト、`Makefile`、`.envrc`、`package.json` の scripts、`.vscode/tasks.json` などです。これらの変更は `git diff` に表示されますが、後でそのディレクトリでビルドやテストを実行したり、エディターで開いたりしたときに、サンドボックスの外、つまり手元のマシン上で実行されます。作業ディレクトリの下の階層にある `.git`（入れ子のリポジトリ）と、エージェントが新しく作った `.git` も保護しません。これらは、元のリポジトリの `git status` に追跡されていないディレクトリとして表示されます。
  結果を残したいだけなら、`--rw` ではなく結果専用のディレクトリを `--out` で渡してください。データは読み取り専用のままです。それ以外で `--rw` を使うなら、コピーしたディレクトリで使うのが最も安全です。git のリポジトリで使った場合は、`git diff` と `git status` を他人のコードをレビューするときと同じように確認してから使ってください。
- 会話履歴に残るコピー。セッションディレクトリ（`~/.local/share/moatly/sessions/<ディレクトリ名>-<id>/`）には、エージェントが読んだもののコピーが残ります。moatly はこのディレクトリを削除しません（`moatly down` でも削除しません）。不要になったら手で削除してください。
- ビルド時のプロファイル。`tools`、`packages`、`containerfile` の処理は、moatly がエージェントのイメージをビルドするときに、サンドボックスの外で、ネットワークに接続した状態で実行されます。有効にするのは、インストールするプログラムと同じ程度に信頼できるプロファイルだけにしてください。
- コンテナランタイム、カーネル、VM の脆弱性。Podman、Docker、Linux カーネル、またはそれらが動く VM に脆弱性があれば、サンドボックスが破られる可能性があります。macOS の rootful の Podman machine では、エージェントから VM 内のサービスにもアクセスできます（[既知の制限](#セキュリティモデルと既知の制限)を参照）。
- 利用者自身の環境。`MOATLY_CONFIG`、`XDG_CONFIG_HOME`、`XDG_DATA_HOME` などの環境変数を変えると、moatly が設定（`profiles` と `remote_approved` を含む）を読み込む場所とデータの保存先が変わります。moatly は、実行元のシェルと環境変数を信頼できるものとして扱います。

## セキュリティモデルと既知の制限

サンドボックスの構成（ネットワーク・権限・マウント）は moatly 本体が決めます。エージェントの定義、プロファイル、作業ディレクトリの中にあるものからは、サンドボックスの制限を緩められません。接続先を追加する手段は、利用者の設定ディレクトリにあるファイルと `-p` だけです。

| 項目 | 状況 |
|---|---|
| macOS の Podman | 対応。Podman 6.0 以降が必要です。古いバージョンでは `moatly doctor` と起動時のチェックで停止します |
| Podman machine の VM へのアクセス（macOS、rootful） | **既知の制限。** rootful の Podman machine では、各 `moatly-internal-<hash>` のゲートウェイが VM 上にあるため、VM の中で `0.0.0.0` で待ち受けているサービス（VM の sshd など。ログイン用の鍵は Mac 側にあります）にエージェントからアクセスできます |
| macOS の Docker Desktop | 対応。Docker Engine 28 以降が必要です（古いバージョンでは `moatly doctor` と起動時のチェックで停止します）。moatly は各 `moatly-internal-<hash>` をゲートウェイモード `isolated` で作成するため、上記の Podman machine と違い、エージェントから Docker Desktop の VM 内のサービスにはアクセスできません |
| Linux の Podman | rootless の Podman 6.0 以降に対応。マウントするディレクトリの SELinux のラベルを付け替え、利用者のユーザーをエージェントのユーザーに対応させます（[Linux（Fedora）](#linuxfedora) を参照）。rootful の Podman は試していないため、対応していません |
| Linux の Docker | 対応しません。ホストの `127.0.0.1` で待ち受けている LLM に中継コンテナを接続させるには、ホストのネットワーク全体を渡す（`--network host`）必要があり、サンドボックスの制限を緩めるためです（[Linux（Fedora）](#linuxfedora) を参照）。moatly は起動を止めませんが、その場合、`127.0.0.1` だけで待ち受けている LLM に中継コンテナは接続できません。また、Docker ではマウントのラベルを付け替えないため、SELinux が有効な環境ではエージェントが作業ディレクトリを読めない可能性があります |
| Apple container | 対応しません。サンドボックスは構成できますが、サンドボックスを制御するルールがエージェントと同じカーネルの中にあり、seccomp もないため、隔離は Podman や Docker より弱くなります。詳しくは [docs/design.md](docs/design.md#runtimes)（英語）を参照してください |
| 許可した接続先に送られるデータ | 内容は検査しません。プロファイルで接続先を許可したり、`remote_approved` で外部の LLM を承認したりすると、エージェントは読めるものを何でもそこへ送れます |
| エージェントのイメージ | amd64（x86_64）と arm64（Apple silicon の Mac など）でビルドできます。ビルド対象のアーキテクチャに合った goose のバイナリとプロファイルの `tools` を選び、それ以外のアーキテクチャでは停止します。エミュレーションで動かす amd64 のイメージ（Apple silicon の Mac で `--platform linux/amd64` を指定）もビルドはできますが、omc など、一部のツールはその中でクラッシュします |
| プロファイルで追加するツール | ビルド時にサンドボックスの外でダウンロードされ、指定した SHA256 と照合されます。`packages` と `containerfile` は同じようには固定されず、入るものはビルド時の Fedora のミラーや Containerfile の内容によって決まります。`containerfile` に書いたコマンドは、ビルド中にネットワークに接続した状態で実行されます |
| クラッシュ後に残るもの | moatly が強制終了（`kill -9`）されたりクラッシュしたりすると、エージェントのコンテナは操作する moatly のないまま動き続けることがあり、プロキシとネットワークも残ります。moatly は、次回の `moatly` の起動時、または `moatly down` の実行時に、そのようなエージェントを停止し（「orphaned: its moatly is gone」と表示されます）、実行中のエージェントが使っていないものを削除します。停止するのは、同じデータディレクトリ（`XDG_DATA_HOME`）で起動したエージェントだけです。別のデータディレクトリで起動したエージェントや、古いバージョンの moatly で起動したエージェントは停止しません |
| イメージが使うディスク容量 | プロファイルのツールの組み合わせごとに、イメージ（`localhost/moatly-agent:<hash>`）が 1 つ作られます。14 日間使われていないイメージは moatly が削除します（最終使用日は `<データディレクトリ>/images.json` に記録されます）。すぐにすべて削除するには `moatly down --images` を実行します |

## 開発

このプロジェクトはテスト駆動開発で進めます。まず失敗するテストを書き、最小限の変更でテストを通し、その後リファクタリングします。ルールは [AGENTS.md](AGENTS.md)（英語）に、設計上の判断とその理由は [docs/design.md](docs/design.md)（英語）にあります。

```sh
make          # bin/moatly をビルドする
make check    # go vet、単体テスト（go test ./...）、install.sh のテスト（tests/install.sh）
make help     # ターゲットの一覧を表示する
```

`make check` にコンテナランタイムは不要です。CI では、プルリクエストごとに Ubuntu と macOS で実行されます。下記の結合テストも、CI では Linux 上の Fedora 45 の VM で Podman を使って実行します。macOS では CI で実行できないため、サンドボックスを変更したときは Mac で実行してください。変更の送り方は [CONTRIBUTING.md](CONTRIBUTING.md)（英語）を参照してください。

結合テストは、Podman（`MOATLY_RUNTIME=docker` を指定した場合は Docker）で実際のサンドボックスを作成して動かします。一時的な設定ファイル（`MOATLY_CONFIG`）とデータディレクトリ（`XDG_DATA_HOME`）を使うため、利用者自身の設定には影響しません。テストは `tests/integration/` にあります（Go のテストと、`tests/integration/testdata/` の [testscript](https://pkg.go.dev/github.com/rogpeppe/go-internal/testscript) のファイル）。moatly はテストが自分でビルドします。ネットワークのテストは `127.0.0.1:11434` で動く Ollama を前提にしています。Ollama がないマシンでは、`tests/fake-ollama.conf` の代替を参照してください。

```sh
make integration   # 下のすべてをまとめて実行する
make integration-docker  # 同じテストを Docker で実行する（MOATLY_RUNTIME=docker）
make test-net      # net_test.go: エージェントがアクセスできるもの・できないもの
make test-agent    # testdata/agent.txtar: エージェントのコンテナ（ツール、権限、読み取り専用のイメージ）
make test-workdir  # testdata/workdir.txtar: 作業ディレクトリ、会話履歴、エージェントの設定、API キー
make test-mcp      # testdata/mcp.txtar: 中継を経由した外部の MCP サーバー
make test-oauth    # testdata/oauth.txtar: MCP の OAuth のサインインとトークンの更新
make test-tls      # testdata/tls.txtar: プライベート CA や自己署名の証明書を使う LLM
make test-otel     # testdata/otel.txtar: 中継コンテナを通した OpenTelemetry
```

`go test -v` で実行します。チェックはサブテスト、`# item:` の行、`batch add` の行のどれかで、1 つでも失敗すれば `go test` が失敗します。受け入れている既知のリスクは `KNOWN` としてログに出します。

## ライセンス

[Apache License 2.0](LICENSE)
