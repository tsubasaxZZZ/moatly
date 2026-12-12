// echo-otel は、結合テスト（tests/integration）で使う偽物の OTLP/HTTP の受け手。
// どの要求にも 200 と空の本文を返し、-log のファイルに、受けた要求ごとに 1 行を足す:
//
//	<メソッド> <パス> auth=<Authorization（無ければ -）> version=<X-Langfuse-Ingestion-Version（無ければ -）> type=<Content-Type> body=<本文>
//
// 本文は、表示できる ASCII ならそのまま、そうでなければ bytes:<長さ>（goose の protobuf）。中継が何を通し、何を付けたかをホストから見る。
//
//	go build -o /tmp/echo-otel ./tests/echo-otel && /tmp/echo-otel -addr 127.0.0.1:11987 -log /tmp/otel.log
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sync"
)

var (
	logFile string
	mu      sync.Mutex
)

func main() {
	addr := flag.String("addr", "127.0.0.1:11987", "listen address")
	flag.StringVar(&logFile, "log", "", "file to append one line per request to")
	flag.Parse()
	log.Fatal(http.ListenAndServe(*addr, http.HandlerFunc(serve)))
}

func serve(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	record(r, b)
	w.Header().Set("Content-Type", "application/x-protobuf")
	w.WriteHeader(http.StatusOK)
}

func record(r *http.Request, body []byte) {
	if logFile == "" {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	f, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s auth=%s version=%s type=%s body=%s\n", r.Method, r.URL.Path, or(r.Header.Get("Authorization")),
		or(r.Header.Get("X-Langfuse-Ingestion-Version")), or(r.Header.Get("Content-Type")), shown(body))
}

func or(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// shown は、本文が表示できる ASCII（空白を除く）ならそのまま、そうでなければ bytes:<長さ>。
func shown(b []byte) string {
	if len(b) == 0 {
		return "-"
	}
	for _, c := range b {
		if c <= ' ' || c > '~' {
			return fmt.Sprintf("bytes:%d", len(b))
		}
	}
	return string(b)
}
