// traQ の OAuth2 (認可コード + PKCE, public client) でログインする簡単なアプリ。
//
// 環境変数:
//
//	TRAQ_CLIENT_ID     traQ で登録した OAuth2 クライアントの ID (必須)
//	TRAQ_REDIRECT_URI  コールバック URL。省略時はリクエストから組み立てる (例: https://example.trap.show/callback)
//	PORT               待ち受けポート (省略時 8080)
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	traqAPI        = "https://q.trap.jp/api/v3"
	sessionCookie  = "session"
	stateCookie    = "oauth_state"
	sessionTTL     = 24 * time.Hour
	pendingAuthTTL = 10 * time.Minute
)

type user struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
}

type session struct {
	user    user
	expires time.Time
}

type pendingAuth struct {
	verifier string
	expires  time.Time
}

type app struct {
	clientID    string
	redirectURI string
	httpClient  *http.Client

	mu       sync.Mutex
	sessions map[string]session     // セッション ID -> ログイン中のユーザー
	pending  map[string]pendingAuth // state -> PKCE の code_verifier
}

func main() {
	a := &app{
		clientID:    os.Getenv("TRAQ_CLIENT_ID"),
		redirectURI: os.Getenv("TRAQ_REDIRECT_URI"),
		httpClient:  &http.Client{Timeout: 10 * time.Second},
		sessions:    map[string]session{},
		pending:     map[string]pendingAuth{},
	}
	if a.clientID == "" {
		log.Print("warning: TRAQ_CLIENT_ID が設定されていません。ログインできません")
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.handleIndex)
	mux.HandleFunc("GET /login", a.handleLogin)
	mux.HandleFunc("GET /callback", a.handleCallback)
	mux.HandleFunc("POST /logout", a.handleLogout)

	log.Printf("listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}

var indexTmpl = template.Must(template.New("index").Parse(`<!DOCTYPE html>
<html lang="ja">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>traQ OAuth サンプル</title>
<style>
  body { font-family: system-ui, sans-serif; max-width: 32rem; margin: 4rem auto; padding: 0 1rem; line-height: 1.6; }
  .user { display: flex; align-items: center; gap: 1rem; }
  .user img { width: 64px; height: 64px; border-radius: 50%; }
  a.button, button { display: inline-block; padding: .5rem 1rem; border: 1px solid #333; border-radius: 4px; background: #fff; color: #333; font: inherit; text-decoration: none; cursor: pointer; }
  .error { color: #b00; }
</style>
</head>
<body>
<h1>traQ OAuth サンプル</h1>
{{if .Error}}<p class="error">{{.Error}}</p>{{end}}
{{if .User}}
  <div class="user">
    <img src="https://q.trap.jp/api/v3/public/icon/{{.User.Name}}" alt="">
    <p>こんにちは、<strong>{{.User.DisplayName}}</strong> (@{{.User.Name}}) さん</p>
  </div>
  <form method="post" action="/logout"><button type="submit">ログアウト</button></form>
{{else}}
  <p>traQ アカウントでログインすると、あなたの名前を表示します。</p>
  <a class="button" href="/login">traQ でログイン</a>
{{end}}
</body>
</html>
`))

type indexData struct {
	User  *user
	Error string
}

func (a *app) render(w http.ResponseWriter, status int, data indexData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := indexTmpl.Execute(w, data); err != nil {
		log.Printf("template: %v", err)
	}
}

func (a *app) handleIndex(w http.ResponseWriter, r *http.Request) {
	var data indexData
	if c, err := r.Cookie(sessionCookie); err == nil {
		a.mu.Lock()
		s, ok := a.sessions[c.Value]
		a.mu.Unlock()
		if ok && time.Now().Before(s.expires) {
			data.User = &s.user
		}
	}
	a.render(w, http.StatusOK, data)
}

// handleLogin は PKCE のパラメータを作って traQ の認可画面へリダイレクトする。
func (a *app) handleLogin(w http.ResponseWriter, r *http.Request) {
	if a.clientID == "" {
		a.render(w, http.StatusInternalServerError, indexData{Error: "TRAQ_CLIENT_ID が設定されていません"})
		return
	}
	state := randomString()
	verifier := randomString()
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	a.mu.Lock()
	a.cleanupLocked()
	a.pending[state] = pendingAuth{verifier: verifier, expires: time.Now().Add(pendingAuthTTL)}
	a.mu.Unlock()

	// state をブラウザにも持たせ、コールバックで一致を確かめる (ログイン CSRF 対策)
	http.SetCookie(w, &http.Cookie{
		Name: stateCookie, Value: state, Path: "/callback",
		MaxAge: int(pendingAuthTTL.Seconds()), HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})

	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {a.clientID},
		"redirect_uri":          {a.callbackURL(r)},
		"scope":                 {"read"},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	http.Redirect(w, r, traqAPI+"/oauth2/authorize?"+q.Encode(), http.StatusFound)
}

// handleCallback は認可コードをトークンに交換し、ユーザー情報を取得してセッションを作る。
func (a *app) handleCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("state")
	c, err := r.Cookie(stateCookie)
	if state == "" || err != nil || c.Value != state {
		a.render(w, http.StatusBadRequest, indexData{Error: "ログイン要求が無効です。もう一度ログインしてください"})
		return
	}
	http.SetCookie(w, &http.Cookie{Name: stateCookie, Value: "", Path: "/callback", MaxAge: -1})

	a.mu.Lock()
	p, ok := a.pending[state]
	delete(a.pending, state)
	a.mu.Unlock()
	if !ok || time.Now().After(p.expires) {
		a.render(w, http.StatusBadRequest, indexData{Error: "ログイン要求の有効期限が切れました。もう一度ログインしてください"})
		return
	}
	if e := q.Get("error"); e != "" {
		a.render(w, http.StatusBadRequest, indexData{Error: "traQ での認可が完了しませんでした: " + e})
		return
	}

	token, err := a.exchangeCode(r, q.Get("code"), p.verifier)
	if err != nil {
		log.Printf("token exchange: %v", err)
		a.render(w, http.StatusBadGateway, indexData{Error: "トークンの取得に失敗しました"})
		return
	}
	u, err := a.fetchMe(token)
	// ユーザー情報を取れたらトークンは不要なので、成否にかかわらず無効化する
	a.revoke(token)
	if err != nil {
		log.Printf("fetch me: %v", err)
		a.render(w, http.StatusBadGateway, indexData{Error: "ユーザー情報の取得に失敗しました"})
		return
	}

	sid := randomString()
	a.mu.Lock()
	a.sessions[sid] = session{user: u, expires: time.Now().Add(sessionTTL)}
	a.mu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: sid, Path: "/",
		MaxAge: int(sessionTTL.Seconds()), HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/", http.StatusFound)
}

func (a *app) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		a.mu.Lock()
		delete(a.sessions, c.Value)
		a.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *app) exchangeCode(r *http.Request, code, verifier string) (string, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {a.clientID},
		"code":          {code},
		"redirect_uri":  {a.callbackURL(r)},
		"code_verifier": {verifier},
	}
	res, err := a.httpClient.PostForm(traqAPI+"/oauth2/token", form)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		return "", fmt.Errorf("status %d: %s", res.StatusCode, body)
	}
	var t struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(res.Body).Decode(&t); err != nil {
		return "", err
	}
	if t.AccessToken == "" {
		return "", fmt.Errorf("access_token が空です")
	}
	return t.AccessToken, nil
}

func (a *app) fetchMe(token string) (user, error) {
	req, err := http.NewRequest(http.MethodGet, traqAPI+"/users/me", nil)
	if err != nil {
		return user{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := a.httpClient.Do(req)
	if err != nil {
		return user{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return user{}, fmt.Errorf("status %d", res.StatusCode)
	}
	var u user
	if err := json.NewDecoder(res.Body).Decode(&u); err != nil {
		return user{}, err
	}
	return u, nil
}

func (a *app) revoke(token string) {
	res, err := a.httpClient.PostForm(traqAPI+"/oauth2/revoke", url.Values{"token": {token}})
	if err != nil {
		log.Printf("revoke: %v", err)
		return
	}
	res.Body.Close()
}

// callbackURL は traQ に登録したコールバック URL と完全に一致させる必要がある。
func (a *app) callbackURL(r *http.Request) string {
	if a.redirectURI != "" {
		return a.redirectURI
	}
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/callback"
}

// cleanupLocked は期限切れのセッションとログイン要求を消す。a.mu を持った状態で呼ぶ。
func (a *app) cleanupLocked() {
	now := time.Now()
	for k, s := range a.sessions {
		if now.After(s.expires) {
			delete(a.sessions, k)
		}
	}
	for k, p := range a.pending {
		if now.After(p.expires) {
			delete(a.pending, k)
		}
	}
}

func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	// NeoShowcase ではリバースプロキシの後ろで動くので、転送元のスキームを見る
	return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func randomString() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
