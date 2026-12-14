# traQ OAuth サンプル

traQ アカウントでログインし、ユーザー名を表示するだけのアプリ。`https://testing.trap.show/` で公開している。

## 準備

### traQ にクライアントを登録する

traQ には登録画面がない。`q.trap.jp` にログインした状態で、開発者ツールのコンソールから API を呼ぶ。

```js
await fetch('/api/v3/clients', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({
    name: 'NeoShowcase test',
    description: '説明',
    callbackUrl: 'https://testing.trap.show/callback', // 1 文字でも違うと認可が失敗する
    scopes: ['read'],
    confidential: false, // シークレットを使わない (public client)
  }),
}).then(r => r.json())
```

返ってきた `id` がクライアント ID。使い終わったら `DELETE /api/v3/clients/{id}` で削除する。

### NeoShowcase に ID を設定する

環境変数 `TRAQ_CLIENT_ID` にクライアント ID を入れ、Restart App で反映する。

## ログインの流れ

このアプリはクライアントシークレットを持たない。代わりに、ログインのたびに使い捨ての合言葉を作って本人確認する (PKCE)。

- `code_verifier`: 合言葉。ランダムな文字列で、ブラウザの Cookie にだけ保存する。
- `code_challenge`: 合言葉の SHA-256 ハッシュ。最初に traQ へ渡しておく。

1. **ログイン開始** (`/login`): `code_verifier` を作って Cookie に保存し、`code_challenge` を付けて traQ の認可画面へリダイレクトする。
2. **許可**: 利用者が traQ で許可すると、traQ が認可コードを付けて `/callback` に戻す。
3. **トークンに交換** (`/callback`): 認可コードと Cookie の `code_verifier` を traQ に送る。traQ はハッシュが手順 1 の `code_challenge` と一致すれば、アクセストークンを返す。
4. **ユーザー名を取得**: アクセストークンを付けて自分の情報を取得し、`name` を表示する。

各手順で呼ぶ API (`https://q.trap.jp/api/v3` 以下):

| 手順 | API | 送るもの |
| --- | --- | --- |
| 1 | `GET /oauth2/authorize` (リダイレクト) | `response_type=code`, `client_id`, `redirect_uri`, `scope=read`, `code_challenge`, `code_challenge_method=S256` |
| 3 | `POST /oauth2/token` (フォーム形式) | `grant_type=authorization_code`, `client_id`, `code`, `redirect_uri`, `code_verifier` |
| 4 | `GET /users/me` | ヘッダー `Authorization: Bearer <アクセストークン>` |

他人の認可コードを踏まされても、自分の Cookie にはそれに対応する `code_verifier` がないので手順 3 で失敗する。これが CSRF 対策になるので、`state` パラメータは使っていない。

## 制約

- ログイン状態は保存しない。名前を表示するのはログイン直後の 1 回だけ。
- `redirect_uri` は `https://<アクセスしたホスト>/callback` で組み立てるので、`http://localhost` ではそのままでは動かない。
