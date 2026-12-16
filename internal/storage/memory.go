package storage

import "sync"

// UserURL - запись о сокращённой ссылке в ответе API.
type UserURL struct {
	ShortURL    string `json:"short_url"`
	OriginalURL string `json:"original_url"`
}

type entry struct {
	originalURL string
}

// Memory держит ссылки в памяти, отдельно для каждого пользователя.
type Memory struct {
	mu       sync.RWMutex // Защищает карты от одновременного изменения горутинами.
	byID     map[string]entry
	byUserID map[string][]UserURL
}

func NewMemory() *Memory {
	return &Memory{
		byID:     make(map[string]entry),
		byUserID: make(map[string][]UserURL),
	}
}

func (m *Memory) Put(id, userID, originalURL, shortURL string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.byID[id]; exists { // Старая ссылка не перезаписывается.
		return false
	}
	m.byID[id] = entry{originalURL: originalURL}
	m.byUserID[userID] = append(m.byUserID[userID], UserURL{
		ShortURL: shortURL, OriginalURL: originalURL,
	})
	return true
}

func (m *Memory) Resolve(id string) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	entry, ok := m.byID[id]
	return entry.originalURL, ok
}

func (m *Memory) List(userID string) []UserURL {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]UserURL(nil), m.byUserID[userID]...) // Выдаётся копия, а не сам срез.
}
