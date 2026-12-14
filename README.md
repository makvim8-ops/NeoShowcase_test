# traQ OAuth サンプル

traQ アカウントでログインし、ログインしたユーザーの名前とアイコンを表示するだけの簡単なアプリです。NeoShowcase へのデプロイのテストを兼ねています。

## 仕組み

- traQ の OAuth2 認可コードフローを、PKCE (S256) 付きの public client として使います。クライアントシークレットは使いません。
- コールバックで受け取ったアクセストークンで `GET /users/me` を呼び、名前を取得したらトークンはすぐ無効化します。
- ログイン状態はサーバーのメモリに保存します (再起動で消えます)。

## 環境変数

| 名前 | 必須 | 説明 |
| --- | --- | --- |
| `TRAQ_CLIENT_ID` | はい | traQ で登録した OAuth2 クライアントの ID |
| `TRAQ_REDIRECT_URI` | いいえ | コールバック URL。省略時はリクエストから `https://<ホスト>/callback` を組み立てます |
| `PORT` | いいえ | 待ち受けポート (既定値 `8080`) |

traQ のクライアントには、コールバック URL として `https://<デプロイ先のホスト>/callback`、スコープとして `read` を登録してください。

## ローカルで動かす

```sh
TRAQ_CLIENT_ID=... TRAQ_REDIRECT_URI=http://localhost:8080/callback go run .
```

## NeoShowcase での設定

- Deploy Type: Runtime
- Build Type: Dockerfile (`Dockerfile`)
- 環境変数: `TRAQ_CLIENT_ID`
- URL の転送先ポート: `8080`
