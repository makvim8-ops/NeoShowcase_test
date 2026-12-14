// traQ の OAuth2 (認可コード + PKCE, public client) でログインし、名前を表示する最小限のアプリ。
// 環境変数 TRAQ_CLIENT_ID に traQ で登録したクライアントの ID を設定する。
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
)

const traq = "https://q.trap.jp/api/v3"

var clientID = os.Getenv("TRAQ_CLIENT_ID")

func main() {
	http.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<meta charset="utf-8"><a href="/login">traQ でログイン</a>`)
	})
	http.HandleFunc("GET /login", login)
	http.HandleFunc("GET /callback", callback)
	log.Fatal(http.ListenAndServe(":8080", nil))
}

func redirectURI(r *http.Request) string { return "https://" + r.Host + "/callback" }

// login は PKCE の code_verifier を Cookie に保存して、traQ の認可画面へリダイレクトする。
// Cookie の verifier が無いとトークンを交換できないので、CSRF 対策も兼ねる。
func login(w http.ResponseWriter, r *http.Request) {
	b := make([]byte, 32)
	rand.Read(b)
	verifier := base64.RawURLEncoding.EncodeToString(b)
	challenge := sha256.Sum256([]byte(verifier))
	http.SetCookie(w, &http.Cookie{Name: "verifier", Value: verifier, Path: "/callback", HttpOnly: true, Secure: true})
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {redirectURI(r)},
		"scope":                 {"read"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
	}
	http.Redirect(w, r, traq+"/oauth2/authorize?"+q.Encode(), http.StatusFound)
}

// callback は認可コードをアクセストークンに交換し、そのトークンで取得したユーザー名を表示する。
func callback(w http.ResponseWriter, r *http.Request) {
	verifier, err := r.Cookie("verifier")
	if err != nil {
		http.Error(w, "もう一度ログインしてください", http.StatusBadRequest)
		return
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"code":          {r.URL.Query().Get("code")},
		"redirect_uri":  {redirectURI(r)},
		"code_verifier": {verifier.Value},
	}
	req, _ := http.NewRequest("POST", traq+"/oauth2/token", strings.NewReader(form.Encode()))

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	var token struct {
		AccessToken string `json:"access_token"`
	}
	
	if err := call(req, &token); err != nil {
		http.Error(w, "ログインに失敗しました: "+err.Error(), http.StatusBadGateway)
		return
	}

	req, _ = http.NewRequest("GET", traq+"/users/me", nil)
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	var me struct {
		Name string `json:"name"`
	}
	if err := call(req, &me); err != nil {
		http.Error(w, "ユーザー情報の取得に失敗しました: "+err.Error(), http.StatusBadGateway)
		return
	}
	fmt.Fprintf(w, `<meta charset="utf-8">こんにちは、@%s さん`, html.EscapeString(me.Name))
}

// call はリクエストを送り、200 の JSON レスポンスを v に読み込む。
func call(req *http.Request, v any) error {
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s %s", req.URL.Path, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(v)
}
