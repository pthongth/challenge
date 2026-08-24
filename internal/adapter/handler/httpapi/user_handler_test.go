package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	jwtadapter "backend-challenge/internal/adapter/auth/jwt"
	"backend-challenge/internal/core/domain"
	"backend-challenge/internal/core/port"
)

type mockService struct {
	registerFn func(ctx context.Context, in port.RegisterInput) (*domain.User, error)
	loginFn    func(ctx context.Context, email, password string) (*port.LoginResult, error)
	getByIDFn  func(ctx context.Context, id string) (*domain.User, error)
	listFn     func(ctx context.Context) ([]domain.User, error)
	updateFn   func(ctx context.Context, id string, upd domain.UserUpdate) (*domain.User, error)
	deleteFn   func(ctx context.Context, id string) error
}

func (m *mockService) Register(ctx context.Context, in port.RegisterInput) (*domain.User, error) {
	return m.registerFn(ctx, in)
}
func (m *mockService) Login(ctx context.Context, email, password string) (*port.LoginResult, error) {
	return m.loginFn(ctx, email, password)
}
func (m *mockService) GetByID(ctx context.Context, id string) (*domain.User, error) {
	return m.getByIDFn(ctx, id)
}
func (m *mockService) List(ctx context.Context) ([]domain.User, error) { return m.listFn(ctx) }
func (m *mockService) Update(ctx context.Context, id string, upd domain.UserUpdate) (*domain.User, error) {
	return m.updateFn(ctx, id, upd)
}
func (m *mockService) Delete(ctx context.Context, id string) error { return m.deleteFn(ctx, id) }

var testUser = &domain.User{
	ID:        "64f000000000000000000001",
	Name:      "Alice",
	Email:     "alice@example.com",
	CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
}

func newTestServer(t *testing.T, svc port.UserService) (*httptest.Server, string) {
	t.Helper()
	tokens, err := jwtadapter.NewProvider("test-secret", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := httptest.NewServer(NewRouter(NewUserHandler(svc), tokens, logger))
	t.Cleanup(server.Close)

	validToken, _, err := tokens.Generate(testUser.ID, testUser.Email)
	if err != nil {
		t.Fatal(err)
	}
	return server, validToken
}

func doRequest(t *testing.T, method, url, token, body string) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestRegisterEndpoint(t *testing.T) {
	svc := &mockService{
		registerFn: func(_ context.Context, in port.RegisterInput) (*domain.User, error) {
			if in.Name != "Alice" || in.Email != "alice@example.com" || in.Password != "supersecret" {
				t.Errorf("unexpected input: %+v", in)
			}
			return testUser, nil
		},
	}
	server, _ := newTestServer(t, svc)

	resp := doRequest(t, http.MethodPost, server.URL+"/api/v1/auth/register", "",
		`{"name":"Alice","email":"alice@example.com","password":"supersecret"}`)

	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	var got map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got["id"] != testUser.ID || got["email"] != testUser.Email {
		t.Errorf("body = %v", got)
	}
	if _, leaked := got["password"]; leaked {
		t.Error("response must never contain a password field")
	}
}

func TestRegisterEndpointErrors(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		serviceErr error
		wantStatus int
	}{
		{"malformed json", `{"name":`, nil, http.StatusBadRequest},
		{"unknown field", `{"name":"A","hacker":true}`, nil, http.StatusBadRequest},
		{"validation error", `{"name":"","email":"a@b.co","password":"supersecret"}`,
			domain.NewValidationError("name", "is required"), http.StatusBadRequest},
		{"duplicate email", `{"name":"A","email":"a@b.co","password":"supersecret"}`,
			domain.ErrEmailAlreadyExists, http.StatusConflict},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := &mockService{
				registerFn: func(context.Context, port.RegisterInput) (*domain.User, error) {
					return nil, tc.serviceErr
				},
			}
			server, _ := newTestServer(t, svc)
			resp := doRequest(t, http.MethodPost, server.URL+"/api/v1/auth/register", "", tc.body)
			if resp.StatusCode != tc.wantStatus {
				t.Errorf("status = %d, want %d", resp.StatusCode, tc.wantStatus)
			}
		})
	}
}

func TestLoginEndpoint(t *testing.T) {
	t.Run("success returns bearer token", func(t *testing.T) {
		svc := &mockService{
			loginFn: func(_ context.Context, email, password string) (*port.LoginResult, error) {
				return &port.LoginResult{Token: "signed", ExpiresAt: time.Now().Add(time.Minute), User: testUser}, nil
			},
		}
		server, _ := newTestServer(t, svc)
		resp := doRequest(t, http.MethodPost, server.URL+"/api/v1/auth/login", "",
			`{"email":"alice@example.com","password":"supersecret"}`)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		var got loginResponse
		if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got.AccessToken != "signed" || got.TokenType != "Bearer" {
			t.Errorf("body = %+v", got)
		}
	})

	t.Run("bad credentials return 401", func(t *testing.T) {
		svc := &mockService{
			loginFn: func(context.Context, string, string) (*port.LoginResult, error) {
				return nil, domain.ErrInvalidCredentials
			},
		}
		server, _ := newTestServer(t, svc)
		resp := doRequest(t, http.MethodPost, server.URL+"/api/v1/auth/login", "",
			`{"email":"alice@example.com","password":"wrong"}`)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", resp.StatusCode)
		}
	})
}

func TestProtectedEndpointsRequireJWT(t *testing.T) {
	svc := &mockService{
		listFn: func(context.Context) ([]domain.User, error) { return nil, nil },
	}
	server, validToken := newTestServer(t, svc)

	tests := []struct {
		name       string
		token      string
		wantStatus int
	}{
		{"no token", "", http.StatusUnauthorized},
		{"garbage token", "garbage", http.StatusUnauthorized},
		{"valid token", validToken, http.StatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp := doRequest(t, http.MethodGet, server.URL+"/api/v1/users", tc.token, "")
			if resp.StatusCode != tc.wantStatus {
				t.Errorf("status = %d, want %d", resp.StatusCode, tc.wantStatus)
			}
		})
	}
}

func TestUserCRUDEndpoints(t *testing.T) {
	t.Run("get by id", func(t *testing.T) {
		svc := &mockService{
			getByIDFn: func(_ context.Context, id string) (*domain.User, error) {
				if id != testUser.ID {
					return nil, domain.ErrUserNotFound
				}
				return testUser, nil
			},
		}
		server, token := newTestServer(t, svc)

		resp := doRequest(t, http.MethodGet, server.URL+"/api/v1/users/"+testUser.ID, token, "")
		if resp.StatusCode != http.StatusOK {
			t.Errorf("existing user: status = %d, want 200", resp.StatusCode)
		}
		resp = doRequest(t, http.MethodGet, server.URL+"/api/v1/users/64f000000000000000000099", token, "")
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("missing user: status = %d, want 404", resp.StatusCode)
		}
	})

	t.Run("list", func(t *testing.T) {
		svc := &mockService{
			listFn: func(context.Context) ([]domain.User, error) { return []domain.User{*testUser}, nil },
		}
		server, token := newTestServer(t, svc)
		resp := doRequest(t, http.MethodGet, server.URL+"/api/v1/users", token, "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		var got []userResponse
		if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].ID != testUser.ID {
			t.Errorf("body = %+v", got)
		}
	})

	t.Run("update", func(t *testing.T) {
		svc := &mockService{
			updateFn: func(_ context.Context, id string, upd domain.UserUpdate) (*domain.User, error) {
				if upd.Name == nil || *upd.Name != "Bob" || upd.Email != nil {
					t.Errorf("update = %+v, want only name=Bob", upd)
				}
				u := *testUser
				u.Name = "Bob"
				return &u, nil
			},
		}
		server, token := newTestServer(t, svc)
		resp := doRequest(t, http.MethodPatch, server.URL+"/api/v1/users/"+testUser.ID, token, `{"name":"Bob"}`)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
	})

	t.Run("delete", func(t *testing.T) {
		svc := &mockService{
			deleteFn: func(_ context.Context, id string) error {
				if id != testUser.ID {
					return domain.ErrUserNotFound
				}
				return nil
			},
		}
		server, token := newTestServer(t, svc)
		resp := doRequest(t, http.MethodDelete, server.URL+"/api/v1/users/"+testUser.ID, token, "")
		if resp.StatusCode != http.StatusNoContent {
			t.Errorf("status = %d, want 204", resp.StatusCode)
		}
	})

	t.Run("invalid id maps to 400", func(t *testing.T) {
		svc := &mockService{
			getByIDFn: func(context.Context, string) (*domain.User, error) {
				return nil, domain.ErrInvalidUserID
			},
		}
		server, token := newTestServer(t, svc)
		resp := doRequest(t, http.MethodGet, server.URL+"/api/v1/users/not-hex", token, "")
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", resp.StatusCode)
		}
	})
}

func TestHealth(t *testing.T) {
	server, _ := newTestServer(t, &mockService{})
	resp := doRequest(t, http.MethodGet, server.URL+"/health", "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}
