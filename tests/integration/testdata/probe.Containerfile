# テスト専用の検査コンテナ（curl だけ入れる）
FROM docker.io/library/alpine:3.22
RUN apk add --no-cache curl
