# traQ OAuth サンプル

traQ アカウントでログインし、ユーザー名を表示するだけの最小限のアプリです。

- traQ の OAuth2 認可コードフローを、PKCE (S256) 付きの public client として使います (クライアントシークレット不要)。
- ポート `8080` で待ち受けます。

## 設定

- 環境変数 `TRAQ_CLIENT_ID`: traQ で登録した OAuth2 クライアントの ID
- traQ のクライアントには、コールバック URL `https://<デプロイ先のホスト>/callback` とスコープ `read` を登録します

## NeoShowcase での設定

Runtime / Dockerfile でビルドし、URL の転送先ポートを `8080` にします。
