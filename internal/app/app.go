package app

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/forceofprophet/shortener/internal/auth"
	"github.com/forceofprophet/shortener/internal/storage"
)

const maxRequestSize = 1 << 20 // Ограничивается тело запроса одним мегабайтом.

//go:embed web/index.html
var indexHTML []byte

// App хранит настройки сервиса, проверку cookie и ссылки.
type App struct {
	baseURL string
	auth    *auth.Manager
	store   *storage.Memory
}

func New(baseURL, secret string) *App {
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}
	return &App{
		baseURL: strings.TrimRight(baseURL, "/"),
		auth:    auth.NewManager(secret),
		store:   storage.NewMemory(),
	}
}

func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.home) // Главная страница.
	mux.HandleFunc("POST /api/shorten", a.shorten)
	mux.HandleFunc("GET /api/user/urls", a.list)
	mux.HandleFunc("GET /{id}", a.redirect)
	return mux
}

func (a *App) home(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(indexHTML)
}

func (a *App) userID(w http.ResponseWriter, r *http.Request, rejectMalformed bool) (string, bool) {
	id, status := a.auth.Inspect(r)
	if status == auth.Valid {
		return id, true
	}
	if status == auth.Malformed && rejectMalformed { // Для списка ссылок это ошибка 401.
		http.Error(w, "malformed user cookie", http.StatusUnauthorized)
		return "", false
	}
	id, err := a.auth.Issue(w) // Нет действующей cookie - выдаётся новая.
	if err != nil {
		http.Error(w, "cannot create user", http.StatusInternalServerError)
		return "", false
	}
	return id, true
}

func validOriginalURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Hostname() != ""
}

func newShortID() (string, error) {
	data := make([]byte, 9) // Получится короткий ID из 12 символов.
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func (a *App) shorten(w http.ResponseWriter, r *http.Request) {
	var request struct {
		URL string `json:"url"`
	}
	body := http.MaxBytesReader(w, r.Body, maxRequestSize) // Не принимается огромный JSON.
	defer body.Close()
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields() // Лишних полей в запросе быть не должно.
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	// Проверка, что после первого JSON-объекта ничего не осталось.
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		http.Error(w, "expected one JSON object", http.StatusBadRequest)
		return
	}
	request.URL = strings.TrimSpace(request.URL)
	if !validOriginalURL(request.URL) {
		http.Error(w, "url must be an absolute HTTP(S) URL", http.StatusBadRequest)
		return
	}

	userID, ok := a.userID(w, r, false) // Сохранение ссылки за этим пользователем.
	if !ok {
		return
	}

	for attempts := 0; attempts < 10; attempts++ { // Повтор, если ID случайно совпал.
		id, err := newShortID()
		if err != nil {
			http.Error(w, "cannot generate link ID", http.StatusInternalServerError)
			return
		}
		shortURL := a.baseURL + "/" + id
		if a.store.Put(id, userID, request.URL, shortURL) { // Занятый ID не перезаписывается.
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(w).Encode(struct {
				Result string `json:"result"`
			}{Result: shortURL})
			return
		}
	}
	http.Error(w, "could not allocate a unique link ID", http.StatusInternalServerError)
}

func (a *App) redirect(w http.ResponseWriter, r *http.Request) {
	original, ok := a.store.Resolve(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, original, http.StatusTemporaryRedirect) // Перенаправление с кодом 307.
}

func (a *App) list(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.userID(w, r, true)
	if !ok {
		return
	}
	links := a.store.List(userID)
	if len(links) == 0 { // Для пустой истории нужен 204, а не пустой JSON.
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(links)
}
