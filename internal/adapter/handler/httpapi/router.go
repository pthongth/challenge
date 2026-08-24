package httpapi

import (
	"log/slog"
	"net/http"

	"backend-challenge/internal/core/port"
)

func NewRouter(handler *UserHandler, tokens port.TokenProvider, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /api/v1/auth/register", handler.Register)
	mux.HandleFunc("POST /api/v1/auth/login", handler.Login)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	protected := http.NewServeMux()
	protected.HandleFunc("POST /api/v1/users", handler.Create)
	protected.HandleFunc("GET /api/v1/users", handler.List)
	protected.HandleFunc("GET /api/v1/users/{id}", handler.Get)
	protected.HandleFunc("PUT /api/v1/users/{id}", handler.Update)
	protected.HandleFunc("PATCH /api/v1/users/{id}", handler.Update)
	protected.HandleFunc("DELETE /api/v1/users/{id}", handler.Delete)

	authed := Auth(tokens)(protected)
	mux.Handle("/api/v1/users", authed)
	mux.Handle("/api/v1/users/", authed)

	return Logging(logger)(mux)
}
