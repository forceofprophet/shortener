package main

import (
	"log"
	"net/http"
	"os"

	"github.com/forceofprophet/shortener/internal/app"
)

func main() {
	secret := os.Getenv("SHORTENER_SECRET") // Ключ, которым подписываем cookie.
	if secret == "" {
		secret = "super-secret-key" // Только для учебного запуска.
	}

	baseURL := os.Getenv("SHORTENER_BASE_URL") // Адрес, который будет в коротких ссылках.
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}

	listenAddr := os.Getenv("SHORTENER_ADDR") // Где сервер будет принимать запросы.
	if listenAddr == "" {
		listenAddr = ":8080"
	}

	server := &http.Server{
		Addr:    listenAddr,
		Handler: app.New(baseURL, secret).Handler(),
	}

	log.Printf("Сервис запущен. Откройте %s в браузере", baseURL)
	log.Fatal(server.ListenAndServe())
}
