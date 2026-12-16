package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/forceofprophet/shortener/internal/storage"
)

func testHandler() http.Handler {
	return New("http://localhost:8080", "test-secret").Handler()
}

func createLink(t *testing.T, handler http.Handler, original string, cookie *http.Cookie) (string, *http.Cookie) {
	t.Helper() // При ошибке покажем строку теста, а не этой функции.
	body := `{"url":` + mustJSON(t, original) + `}`
	r := httptest.NewRequest(http.MethodPost, "/api/shorten", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/shorten: %d, body=%s", w.Code, w.Body.String())
	}
	var response struct {
		Result string `json:"result"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(response.Result, "http://localhost:8080/") {
		t.Fatalf("invalid short URL: %q", response.Result)
	}
	cookies := w.Result().Cookies()
	if cookie == nil { // При первом запросе сервер должен выдать cookie.
		if len(cookies) != 1 {
			t.Fatalf("first shorten should issue one cookie, got %d", len(cookies))
		}
		cookie = cookies[0]
	} else if len(cookies) != 0 {
		t.Fatal("valid returning user should not receive a replacement cookie")
	}
	return response.Result, cookie
}

func mustJSON(t *testing.T, value string) string {
	t.Helper()
	v, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(v)
}

func request(t *testing.T, handler http.Handler, method, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, nil)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func TestShortenRedirectAndUserList(t *testing.T) {
	handler := testHandler()
	original := "https://пример.рф/some/long/path?ref=go"
	shortURL, userCookie := createLink(t, handler, original, nil)
	id := strings.TrimPrefix(shortURL, "http://localhost:8080/")
	redirect := request(t, handler, http.MethodGet, "/"+id, nil)
	if redirect.Code != http.StatusTemporaryRedirect {
		t.Fatalf("redirect: got %d, want 307", redirect.Code)
	}
	if location := redirect.Header().Get("Location"); location != original {
		decoded, err := url.PathUnescape(location) // Go экранирует кириллицу в заголовке Location.
		if err != nil || decoded != original {
			t.Fatalf("redirect target: got %q, want %q", location, original)
		}
	}

	list := request(t, handler, http.MethodGet, "/api/user/urls", userCookie)
	if list.Code != http.StatusOK {
		t.Fatalf("list: got %d, body=%s", list.Code, list.Body.String())
	}
	var links []storage.UserURL
	if err := json.Unmarshal(list.Body.Bytes(), &links); err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || links[0].ShortURL != shortURL || links[0].OriginalURL != original {
		t.Fatalf("unexpected user list: %+v", links)
	}
}

func TestUnknownShortURLReturns404(t *testing.T) {
	w := request(t, testHandler(), http.MethodGet, "/does-not-exist", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("got %d, want 404", w.Code)
	}
}

func TestMissingCookieIssuesCookieAndReturns204(t *testing.T) {
	w := request(t, testHandler(), http.MethodGet, "/api/user/urls", nil)
	if w.Code != http.StatusNoContent {
		t.Fatalf("got %d, want 204", w.Code)
	}
	if len(w.Result().Cookies()) != 1 {
		t.Fatal("new user did not receive signed cookie")
	}
	if w.Body.Len() != 0 {
		t.Fatalf("204 must have no body: %q", w.Body.String())
	}
}

func TestMalformedCookieReturns401(t *testing.T) {
	for _, value := range []string{"", "missing-signature", ":abcd", "someone:signature:other"} {
		t.Run(value, func(t *testing.T) {
			cookie := &http.Cookie{Name: "user_id", Value: value}
			w := request(t, testHandler(), http.MethodGet, "/api/user/urls", cookie)
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("got %d for malformed cookie %q, want 401", w.Code, value)
			}
		})
	}
}

func TestTamperedSignatureIssuesNewCookieAndReturns204(t *testing.T) {
	handler := testHandler()
	_, cookie := createLink(t, handler, "https://пример.рф", nil)
	parts := strings.Split(cookie.Value, ":")
	parts[1] = strings.Repeat("0", len(parts[1])) // Меняется подпись, но остаётся ID.
	cookie.Value = strings.Join(parts, ":")
	w := request(t, handler, http.MethodGet, "/api/user/urls", cookie)
	if w.Code != http.StatusNoContent {
		t.Fatalf("got %d, want 204", w.Code)
	}
	newCookies := w.Result().Cookies()
	if len(newCookies) != 1 || newCookies[0].Value == cookie.Value {
		t.Fatal("modified cookie was not replaced")
	}
}

func TestUsersSeeOnlyTheirOwnLinks(t *testing.T) {
	handler := testHandler()
	firstURL, alice := createLink(t, handler, "https://пример.рф/alice", nil)
	secondURL, _ := createLink(t, handler, "https://пример.рф/alice2", alice)
	_, bob := createLink(t, handler, "https://example.org/bob", nil)
	if alice.Value == bob.Value {
		t.Fatal("different users received the same cookie")
	}

	for _, test := range []struct {
		cookie *http.Cookie
		want   int
	}{{alice, 2}, {bob, 1}} {
		w := request(t, handler, http.MethodGet, "/api/user/urls", test.cookie)
		if w.Code != http.StatusOK {
			t.Fatalf("list status: %d", w.Code)
		}
		var links []storage.UserURL
		if err := json.Unmarshal(w.Body.Bytes(), &links); err != nil {
			t.Fatal(err)
		}
		if len(links) != test.want {
			t.Fatalf("got %d links, want %d", len(links), test.want)
		}
		if test.want == 2 && (links[0].ShortURL != firstURL || links[1].ShortURL != secondURL) {
			t.Fatalf("wrong URLs returned to Alice: %+v", links)
		}
	}
}

func TestInvalidRequestDoesNotCrashServer(t *testing.T) {
	handler := testHandler()
	for _, body := range []string{
		`invalid`, `{}`, `{"url":""}`, `{"url":"ftp://пример.рф"}`,
		`{"url":"/relative"}`, `{"url":"http://"}`, `{"url":"https://пример.рф"} {}`,
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/shorten", strings.NewReader(body))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest {
			t.Errorf("body %s: got %d, want 400", body, w.Code)
		}
	}
}

func TestConcurrentShorteningCreatesUniqueLinks(t *testing.T) {
	handler := testHandler()
	const requests = 50 // Столько запросов отправляется одновременно.
	var wg sync.WaitGroup
	ids := make(chan string, requests)
	for i := 0; i < requests; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest(http.MethodPost, "/api/shorten", strings.NewReader(`{"url":"https://пример.рф"}`))
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Errorf("status %d", w.Code)
				return
			}
			var body struct {
				Result string `json:"result"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Error(err)
				return
			}
			ids <- body.Result
		}()
	}
	wg.Wait()
	close(ids)
	seen := map[string]bool{}
	for id := range ids {
		if seen[id] {
			t.Fatalf("duplicate short URL: %s", id)
		}
		seen[id] = true
	}
	if len(seen) != requests {
		t.Fatalf("got %d URLs, want %d", len(seen), requests)
	}
}

func TestHomePageIsAvailable(t *testing.T) {
	w := request(t, testHandler(), http.MethodGet, "/", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /: got %d, want 200", w.Code)
	}
	if contentType := w.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/html") {
		t.Fatalf("GET /: invalid Content-Type: %q", contentType)
	}
	for _, expected := range []string{"Сократить", "/api/shorten", "/api/user/urls", "Мои ссылки"} {
		if !strings.Contains(w.Body.String(), expected) {
			t.Errorf("GET /: missing %q in HTML", expected)
		}
	}
}

func TestHomePageDoesNotChangeAPIRoutes(t *testing.T) {
	handler := testHandler()
	url, userCookie := createLink(t, handler, "https://example.org/hello", nil)
	id := strings.TrimPrefix(url, "http://localhost:8080/")
	if w := request(t, handler, http.MethodGet, "/"+id, nil); w.Code != http.StatusTemporaryRedirect {
		t.Fatalf("redirect status: got %d, want 307", w.Code)
	}
	if w := request(t, handler, http.MethodGet, "/api/user/urls", userCookie); w.Code != http.StatusOK {
		t.Fatalf("user list status: got %d, want 200", w.Code)
	}
}
