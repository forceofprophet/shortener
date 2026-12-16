package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
)

const cookieName = "user_id"

// Status описывает результат проверки cookie.
type Status uint8

const (
	Missing Status = iota
	Malformed
	InvalidSignature
	Valid
)

// Manager создаёт cookie и проверяет их подписи.
type Manager struct {
	secret []byte
}

func NewManager(secret string) *Manager {
	return &Manager{secret: []byte(secret)}
}

func (m *Manager) signature(userID string) []byte {
	h := hmac.New(sha256.New, m.secret) // Подписание ID секретным ключом сервера.
	_, _ = h.Write([]byte(userID))
	return h.Sum(nil)
}

func (m *Manager) Inspect(r *http.Request) (string, Status) {
	cookie, err := r.Cookie(cookieName)
	if errors.Is(err, http.ErrNoCookie) {
		return "", Missing
	}
	if err != nil {
		return "", Malformed
	}

	parts := strings.Split(cookie.Value, ":") // Ожидаемый формат ID:подпись.
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", Malformed
	}

	actualSignature, err := hex.DecodeString(parts[1]) // Преобразование подписи из hex в байты.
	// hmac.Equal сравнивает подписи безопаснее обычного сравнения строк.
	if err != nil || !hmac.Equal(m.signature(parts[0]), actualSignature) {
		return "", InvalidSignature
	}
	return parts[0], Valid
}

func (m *Manager) Issue(w http.ResponseWriter) (string, error) {
	data := make([]byte, 16) // Новый ID получается из случайных байтов.
	if _, err := rand.Read(data); err != nil {
		return "", err
	}

	userID := hex.EncodeToString(data)
	value := userID + ":" + hex.EncodeToString(m.signature(userID)) // ID и подпись в одной cookie.
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   30 * 24 * 60 * 60,
		HttpOnly: true,                 // JavaScript в браузере не сможет прочитать cookie.
		SameSite: http.SameSiteLaxMode, // Для рабочего HTTPS понадобится также Secure.
	})
	return userID, nil
}
