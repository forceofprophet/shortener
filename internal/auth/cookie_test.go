package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIssuedCookieIsSignedAndVerifiable(t *testing.T) {
	manager := NewManager("a-secret-for-tests")
	w := httptest.NewRecorder()
	userID, err := manager.Issue(w)
	if err != nil {
		t.Fatal(err)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected one cookie, got %d", len(cookies))
	}
	if !strings.HasPrefix(cookies[0].Value, userID+":") {
		t.Fatalf("cookie is missing its signed user ID: %q", cookies[0].Value)
	}
	if !cookies[0].HttpOnly {
		t.Fatal("cookie should be HttpOnly")
	}

	r := httptest.NewRequest("GET", "/api/user/urls", nil)
	r.AddCookie(cookies[0])
	gotUserID, status := manager.Inspect(r)
	if status != Valid || gotUserID != userID {
		t.Fatalf("expected valid cookie for %q, got (%q, %v)", userID, gotUserID, status)
	}
}

func TestCookieTamperingIsRejected(t *testing.T) {
	manager := NewManager("a-secret-for-tests")
	w := httptest.NewRecorder()
	_, err := manager.Issue(w)
	if err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	parts := strings.Split(cookie.Value, ":")
	parts[0] = "changed-identity" // Подмена ID, подпись остаётся старой.
	cookie.Value = strings.Join(parts, ":")
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(cookie)
	if id, status := manager.Inspect(r); id != "" || status != InvalidSignature {
		t.Fatalf("tampered cookie accepted: id=%q, status=%v", id, status)
	}
}

func TestMissingAndMalformedCookies(t *testing.T) {
	manager := NewManager("a-secret-for-tests")
	if _, status := manager.Inspect(httptest.NewRequest("GET", "/", nil)); status != Missing {
		t.Fatalf("expected Missing; got %v", status)
	}
	for _, bad := range []string{"", "just-a-user-id", ":abcd", "user:", "user:signature:extra"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.AddCookie(&http.Cookie{Name: "user_id", Value: bad})
		if _, status := manager.Inspect(r); status != Malformed {
			t.Errorf("cookie %q should be malformed; got %v", bad, status)
		}
	}
}
